package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// Lỗi của Service; daemon ánh xạ sang lỗi của API (api.ErrBusy, api.ErrNotFound, api.ErrLinkDown, api.ErrHW,
// *api.ValidationError cho result.ConfigErrors).
var (
	ErrBusy     = errors.New("engine: busy")
	ErrNotFound = errors.New("engine: not found")
	ErrLinkDown = errors.New("engine: link down")
	ErrHW       = errors.New("engine: hardware error")
)

// ServiceOptions cấu hình Service.
type ServiceOptions struct {
	HW              hw.HW
	Store           *result.Store
	SWVersion       string
	CalibrationPath string // file bảng hiệu chuẩn; rỗng = chỉ giữ trong bộ nhớ
	Publish         func(typ string, data any)
	Clock           Clock
	PortInfo        func() map[hw.PortID]PortInfo // IP/gateway của cổng (từ slowpath); có thể nil
	// SaveEvery: chu kỳ tối thiểu giữa hai lần ghi kết quả tạm xuống đĩa trong lúc chạy (mặc định 5 s).
	SaveEvery time.Duration
}

// Service quản lý bài đo hiện tại, kho kết quả và hiệu chuẩn. Các phương thức tương ứng 1–1 với api.Engine
// (sw/internal/api/backend.go) để lớp chuyển của daemon mỏng.
type Service struct {
	o ServiceOptions

	mu      sync.Mutex
	cur     *Engine
	curID   string
	cancel  context.CancelFunc
	done    chan struct{}
	cal     *CalibrationTable
	calLoad bool
	lastSav time.Time
}

// NewService tạo Service.
func NewService(o ServiceOptions) *Service {
	if o.Clock == nil {
		o.Clock = RealClock
	}
	if o.SaveEvery == 0 {
		o.SaveEvery = 5 * time.Second
	}
	return &Service{o: o}
}

// Validation là kết quả kiểm cấu hình.
type Validation struct {
	Valid     bool                `json:"valid"`
	Errors    []result.FieldError `json:"errors"`
	Warnings  []string            `json:"warnings"`
	EstimateS float64             `json:"estimate_s"`
	Config    *result.TestConfig  `json:"config,omitempty"` // cấu hình đã chuẩn hóa khi hợp lệ
}

// Validate kiểm cấu hình. full = true kiểm thêm ràng buộc phụ thuộc thiết bị (POST /tests, /tests/validate);
// false chỉ schema + ràng buộc chéo (lưu / tải lên cấu hình).
func (s *Service) Validate(raw []byte, full bool) Validation {
	v := Validation{Errors: []result.FieldError{}, Warnings: []string{}}
	cfg, err := result.ParseConfig(raw)
	if err != nil {
		var ce result.ConfigErrors
		if errors.As(err, &ce) {
			v.Errors = append(v.Errors, ce...)
		} else {
			v.Errors = append(v.Errors, result.FieldError{Message: err.Error()})
		}
		return v
	}
	line := uint32(DefaultLineRateMbps)
	if s.o.HW != nil {
		if st, err := s.o.HW.PortState(hw.P1); err == nil && st.LineRateMbps > 0 {
			line = st.LineRateMbps
		}
	}
	if full {
		if errs := s.runtimeErrors(cfg); len(errs) > 0 {
			v.Errors = append(v.Errors, errs...)
			return v
		}
	}
	v.Valid = true
	v.Config = cfg
	v.EstimateS = EstimateLine(cfg, line)
	if cal := s.calibration(); cal == nil {
		v.Warnings = append(v.Warnings, "chưa hiệu chuẩn latency: latency chỉ có giá trị thô")
	}
	return v
}

func (s *Service) runtimeErrors(cfg *result.TestConfig) result.ConfigErrors {
	if s.o.HW == nil {
		return nil
	}
	var pr [2]result.PortRuntime
	for i, p := range hw.Ports {
		st, err := s.o.HW.PortState(p)
		if err != nil {
			return result.ConfigErrors{{Path: "ports." + p.String(), Message: err.Error()}}
		}
		pr[i] = result.PortRuntime{Port: p.String(), LinkUp: st.LinkUp, LineRateMbps: st.LineRateMbps,
			NextHopV4: st.NextHopV4.Applied(), NextHopV6: st.NextHopV6.Applied()}
	}
	return result.CheckRuntime(cfg, pr[0], pr[1])
}

// NewTestID sinh id bài đo dạng 20261204-101500-a1b2.
func NewTestID(now time.Time) string {
	var b [2]byte
	_, _ = rand.Read(b[:])
	return now.Format("20060102-150405") + "-" + hex.EncodeToString(b[:])
}

// Start kiểm đầy đủ rồi bắt đầu bài đo trong goroutine riêng. Lỗi: result.ConfigErrors, ErrBusy, ErrLinkDown, ErrHW.
func (s *Service) Start(raw []byte) (result.Entry, error) {
	cfg, err := result.ParseConfig(raw)
	if err != nil {
		return result.Entry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur != nil {
		return result.Entry{}, ErrBusy
	}
	if errs := s.runtimeErrors(cfg); len(errs) > 0 {
		for _, e := range errs {
			if e.Message == "link down" {
				return result.Entry{}, fmt.Errorf("%w: %s", ErrLinkDown, e.Path)
			}
		}
		return result.Entry{}, errs
	}
	unlock, err := s.o.HW.Lock("test")
	if err != nil {
		if errors.Is(err, hw.ErrBusy) {
			return result.Entry{}, ErrBusy
		}
		return result.Entry{}, fmt.Errorf("%w: %v", ErrHW, err)
	}
	now := s.o.Clock.Now()
	id := NewTestID(now)
	// test_done được giữ lại tới khi bài đo đã lưu xong và Service rảnh: client nhận test_done rồi bắt đầu bài mới
	// ngay (tputctl test run --follow nối tiếp) không bị "busy".
	var doneMu sync.Mutex
	var doneEv []any
	publish := func(typ string, data any) {
		if typ == EvTestDone {
			doneMu.Lock()
			doneEv = append(doneEv, data)
			doneMu.Unlock()
			return
		}
		if s.o.Publish != nil {
			s.o.Publish(typ, data)
		}
	}
	opts := Options{TestID: id, SWVersion: s.o.SWVersion, Clock: s.o.Clock, Publish: publish,
		Calibration: s.calibrationLocked(), OnUpdate: s.onUpdate}
	if s.o.PortInfo != nil {
		opts.PortInfo = s.o.PortInfo()
	}
	e := New(s.o.HW, cfg, opts)
	ctx, cancel := context.WithCancel(context.Background())
	s.cur, s.curID, s.cancel, s.done = e, id, cancel, make(chan struct{})
	s.lastSav = time.Time{}
	done := s.done
	go func() {
		// Chạy sau cùng (sau khi nhả khóa phần cứng và đóng done).
		defer func() {
			if s.o.Publish == nil {
				return
			}
			doneMu.Lock()
			evs := doneEv
			doneMu.Unlock()
			for _, d := range evs {
				s.o.Publish(EvTestDone, d)
			}
		}()
		defer close(done)
		defer unlock()
		r, err := e.Run(ctx)
		if err != nil {
			// Không bắt đầu được (thiết bị đổi giữa lúc kiểm và lúc chạy): ghi một kết quả lỗi tối thiểu.
			r = &result.Result{SchemaVersion: result.ConfigSchemaVersion, Test: result.TestInfo{ID: id, Name: cfg.Name,
				Status: result.StatusError, Error: err.Error(), StartedAt: now.Format(time.RFC3339),
				FinishedAt: s.o.Clock.Now().Format(time.RFC3339), Config: cfg, Fixed: result.DefaultFixed()},
				Results: []result.SizeResult{}, Summary: []result.SummaryRow{}, Events: []result.EventRecord{}}
			publish(EvError, map[string]any{"message": err.Error()})
			publish(EvTestDone, map[string]any{"id": id, "status": result.StatusError, "error": err.Error()})
		}
		if s.o.Store != nil {
			if err := s.o.Store.Save(r); err != nil && s.o.Publish != nil {
				s.o.Publish(EvError, map[string]any{"message": "lưu kết quả: " + err.Error()})
			}
		}
		s.mu.Lock()
		s.cur, s.curID, s.cancel = nil, "", nil
		s.mu.Unlock()
	}()
	return result.Entry{ID: id, Name: cfg.Name, Mode: cfg.Mode, Status: result.StatusRunning,
		StartedAt: now.Format(time.RFC3339), EstimateS: Estimate(cfg)}, nil
}

// onUpdate ghi kết quả tạm xuống đĩa, tối đa mỗi SaveEvery (để kết quả còn lại nếu daemon chết giữa chừng).
func (s *Service) onUpdate(r *result.Result) {
	if s.o.Store == nil {
		return
	}
	now := s.o.Clock.Now()
	s.mu.Lock()
	due := now.Sub(s.lastSav) >= s.o.SaveEvery
	if due {
		s.lastSav = now
	}
	s.mu.Unlock()
	if due && r.Test.Status != result.StatusCompleted {
		_ = s.o.Store.Save(r)
	}
}

// Wait chờ bài đo hiện tại kết thúc (cho test và lúc tắt daemon).
func (s *Service) Wait() {
	s.mu.Lock()
	d := s.done
	s.mu.Unlock()
	if d != nil {
		<-d
	}
}

// Current trả bài đo đang chạy.
func (s *Service) Current() (result.Entry, bool) {
	s.mu.Lock()
	e := s.cur
	s.mu.Unlock()
	if e == nil {
		return result.Entry{}, false
	}
	r := e.Snapshot()
	if r == nil {
		return result.Entry{ID: s.curID, Status: result.StatusRunning}, true
	}
	return result.EntryOf(r), true
}

// Abort dừng bài đo đang chạy có id này và chờ nó kết thúc.
func (s *Service) Abort(id string) error {
	s.mu.Lock()
	if s.cur == nil || s.curID != id {
		s.mu.Unlock()
		return ErrNotFound
	}
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	cancel()
	<-done
	return nil
}

// OperatorAck chuyển xác nhận của người vận hành. ErrNotFound nếu không có gì đang chờ.
func (s *Service) OperatorAck(ack string) error {
	s.mu.Lock()
	e := s.cur
	s.mu.Unlock()
	if e == nil {
		return ErrNotFound
	}
	if err := e.Operator(ack); err != nil {
		if errors.Is(err, ErrNoAck) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

// ListResults liệt kê kết quả (gồm bài đang chạy), mới nhất trước.
func (s *Service) ListResults() ([]result.Entry, error) {
	var out []result.Entry
	cur, running := s.Current()
	if running {
		out = append(out, cur)
	}
	if s.o.Store == nil {
		return out, nil
	}
	list, err := s.o.Store.List()
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		if running && e.ID == cur.ID {
			continue
		}
		out = append(out, e)
	}
	if out == nil {
		out = []result.Entry{}
	}
	return out, nil
}

// Result trả kết quả JSON; bài đang chạy trả kết quả tới hiện tại.
func (s *Service) Result(id string) (*result.Result, error) {
	s.mu.Lock()
	e, cid := s.cur, s.curID
	s.mu.Unlock()
	if e != nil && cid == id {
		if r := e.Snapshot(); r != nil {
			r.Summary = result.BuildSummary(r)
			return r, nil
		}
	}
	if s.o.Store == nil {
		return nil, ErrNotFound
	}
	r, err := s.o.Store.Load(id)
	if errors.Is(err, result.ErrNotFound) {
		return nil, ErrNotFound
	}
	return r, err
}

// ResultFile trả "result.json", "result.csv" hoặc "summary.csv".
func (s *Service) ResultFile(id, name string) ([]byte, error) {
	s.mu.Lock()
	running := s.cur != nil && s.curID == id
	s.mu.Unlock()
	if running {
		r, err := s.Result(id)
		if err != nil {
			return nil, err
		}
		switch name {
		case result.FileResultJSON:
			return result.Marshal(r)
		case result.FileResultCSV:
			return result.ResultCSV(r), nil
		case result.FileSummaryCSV:
			return result.SummaryCSV(r), nil
		}
		return nil, ErrNotFound
	}
	if s.o.Store == nil {
		return nil, ErrNotFound
	}
	data, err := s.o.Store.File(id, name)
	if errors.Is(err, result.ErrNotFound) {
		return nil, ErrNotFound
	}
	return data, err
}

// DeleteResult xóa kết quả đã xong. ErrBusy nếu là bài đang chạy.
func (s *Service) DeleteResult(id string) error {
	s.mu.Lock()
	running := s.cur != nil && s.curID == id
	s.mu.Unlock()
	if running {
		return ErrBusy
	}
	if s.o.Store == nil {
		return ErrNotFound
	}
	if err := s.o.Store.Delete(id); err != nil {
		if errors.Is(err, result.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (s *Service) calibration() *CalibrationTable {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calibrationLocked()
}

func (s *Service) calibrationLocked() *CalibrationTable {
	if !s.calLoad && s.o.CalibrationPath != "" {
		if t, err := LoadCalibration(s.o.CalibrationPath); err == nil {
			s.cal = t
		}
		s.calLoad = true
	}
	return s.cal
}

// Calibration trả bảng hiệu chuẩn hiện tại (JSON; "null" nếu chưa có).
func (s *Service) Calibration() (json.RawMessage, error) {
	return json.Marshal(s.calibration())
}

// RunCalibration chạy hiệu chuẩn (docs/05 §7). ErrBusy nếu đang bận.
func (s *Service) RunCalibration(ctx context.Context, sizes []int) (json.RawMessage, error) {
	s.mu.Lock()
	if s.cur != nil {
		s.mu.Unlock()
		return nil, ErrBusy
	}
	s.mu.Unlock()
	unlock, err := s.o.HW.Lock("calibration")
	if err != nil {
		if errors.Is(err, hw.ErrBusy) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("%w: %v", ErrHW, err)
	}
	defer unlock()
	t, err := Calibrate(ctx, s.o.HW, s.calibration(), sizes, 4, s.o.Clock)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrHW, err)
	}
	if s.o.CalibrationPath != "" {
		if err := SaveCalibration(s.o.CalibrationPath, t); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	s.cal, s.calLoad = t, true
	s.mu.Unlock()
	return json.Marshal(t)
}

// Selftest chạy selftest của lớp phần cứng (loopback PMA + chèn lỗi). ErrBusy nếu đang bận.
func (s *Service) Selftest(ctx context.Context) (json.RawMessage, error) {
	s.mu.Lock()
	busy := s.cur != nil
	s.mu.Unlock()
	if busy {
		return nil, ErrBusy
	}
	res, err := s.o.HW.Selftest(ctx)
	if err != nil {
		if errors.Is(err, hw.ErrBusy) {
			return nil, ErrBusy
		}
		return nil, fmt.Errorf("%w: %v", ErrHW, err)
	}
	type item struct {
		Name   string `json:"name"`
		Pass   bool   `json:"pass"`
		Detail string `json:"detail,omitempty"`
	}
	out := struct {
		Pass  bool   `json:"pass"`
		Items []item `json:"items"`
	}{Pass: res.Pass, Items: []item{}}
	for _, it := range res.Items {
		out.Items = append(out.Items, item{it.Name, it.Pass, it.Detail})
	}
	return json.Marshal(out)
}
