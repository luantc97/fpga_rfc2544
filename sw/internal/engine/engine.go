// Package engine chạy các bài đo RFC 2544 của docs/05 trên lớp phần cứng C6 (internal/hw): lịch lần thử, thăm dò,
// quét tuyến tính / nhị phân, các mode latency, frame_loss, back_to_back, recovery, reset, burst, broadcast; chấm từng
// chiều; dựng kết quả C5 (internal/result).
//
// Engine không giữ khóa toàn cục của daemon; Service (service.go) giữ khóa suốt bài đo.
// Mọi tốc độ bên trong engine là số nguyên đơn vị 0,001 % ("milli") để so sánh chính xác và trùng bản tham chiếu
// Python (tools/ref).
package engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// Loại sự kiện engine phát (docs/06 §5); trùng tên với sw/internal/api/events.
const (
	EvTestStarted    = "test_started"
	EvSizeStarted    = "size_started"
	EvProbeDone      = "probe_done"
	EvTrialStarted   = "trial_started"
	EvTrialProgress  = "trial_progress"
	EvTrialDone      = "trial_done"
	EvSizeDone       = "size_done"
	EvTestDone       = "test_done"
	EvWarning        = "warning"
	EvError          = "error"
	EvOperatorAction = "operator_action"
)

// Xác nhận của người vận hành ở bài reset.
const (
	AckResetDone = "reset_done"
	AckSkip      = "skip"
)

// Thời gian cố định của engine (docs/05 §3, §5, §6.5).
const (
	linkWait          = 10 * time.Second
	progressInterval  = time.Second
	rxLastNearSnap    = 100 * time.Millisecond
	resetPollInterval = time.Second
)

// Clock trừu tượng hóa thời gian để test chạy nhanh và tất định.
type Clock interface {
	Now() time.Time
	// Sleep chờ d hoặc tới khi ctx hủy.
	Sleep(ctx context.Context, d time.Duration) error
	// After như time.After.
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }
func (realClock) Sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RealClock là đồng hồ thật.
var RealClock Clock = realClock{}

// PortInfo là phần cấu hình cổng mà lớp phần cứng (C6) không có (IP, gateway), do daemon cung cấp để chép vào kết quả.
type PortInfo struct {
	IPv4, GW4, IPv6, GW6 string
}

// Options cấu hình một lần chạy.
type Options struct {
	TestID    string
	SWVersion string
	Clock     Clock
	// Publish phát sự kiện (thường là events.Hub.Publish). Có thể nil.
	Publish func(typ string, data any)
	// Calibration là bảng hiệu chuẩn hiện hành (nil = không có).
	Calibration *CalibrationTable
	// PortInfo bổ sung cho khối ports của kết quả.
	PortInfo map[hw.PortID]PortInfo
	// OnUpdate được gọi (đồng bộ) mỗi khi kết quả tạm thay đổi; nhận bản sao sâu.
	OnUpdate func(*result.Result)
}

// Lỗi dừng bài đo.
var (
	ErrAborted = errors.New("engine: aborted")
	ErrNoAck   = errors.New("engine: no operator action pending")
)

// stopError dừng bài đo với test.status = error.
type stopError struct {
	msg  string
	flag string // cờ gắn vào kết luận các chiều chưa xong
	err  error
}

func (e *stopError) Error() string { return e.msg }
func (e *stopError) Unwrap() error { return e.err }

func stopf(flag string, err error, format string, a ...any) error {
	return &stopError{msg: fmt.Sprintf(format, a...), flag: flag, err: err}
}

// Engine chạy một bài đo. Tạo bằng New, gọi Run một lần.
type Engine struct {
	hw   hw.HW
	cfg  *result.TestConfig
	opts Options
	clk  Clock

	info  hw.Info
	ports map[hw.PortID]hw.PortState
	line  uint32 // line_rate_mbps chung hai cổng

	mu        sync.Mutex
	res       *result.Result
	status    string
	ackCh     chan string
	waitingOp bool

	seqNo   int
	evCh    <-chan hw.Event
	evStop  func()
	pending []hw.Event
}

// New tạo engine cho một cấu hình đã chuẩn hóa (result.ParseConfig).
func New(h hw.HW, cfg *result.TestConfig, opts Options) *Engine {
	if opts.Clock == nil {
		opts.Clock = RealClock
	}
	return &Engine{hw: h, cfg: cfg, opts: opts, clk: opts.Clock, ackCh: make(chan string, 1), status: result.StatusRunning}
}

// Status trả trạng thái hiện tại của bài đo.
func (e *Engine) Status() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

// Operator chuyển xác nhận của người vận hành ("reset_done" | "skip"). ErrNoAck nếu không có gì đang chờ.
func (e *Engine) Operator(ack string) error {
	if ack != AckResetDone && ack != AckSkip {
		return fmt.Errorf("engine: ack không hợp lệ %q", ack)
	}
	e.mu.Lock()
	waiting := e.waitingOp
	e.mu.Unlock()
	if !waiting {
		return ErrNoAck
	}
	select {
	case e.ackCh <- ack:
		return nil
	default:
		return ErrNoAck
	}
}

// Snapshot trả bản sao sâu của kết quả tới hiện tại (nil trước khi Run bắt đầu).
func (e *Engine) Snapshot() *result.Result {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.res == nil {
		return nil
	}
	return cloneResult(e.res)
}

func (e *Engine) publish(typ string, data any) {
	if e.opts.Publish != nil {
		e.opts.Publish(typ, data)
	}
}

func (e *Engine) warn(msg string) {
	e.publish(EvWarning, map[string]any{"message": msg})
}

func (e *Engine) setStatus(s string) {
	e.mu.Lock()
	e.status = s
	if e.res != nil {
		e.res.Test.Status = s
	}
	e.mu.Unlock()
	e.update()
}

// update gọi OnUpdate với bản sao kết quả.
func (e *Engine) update() {
	if e.opts.OnUpdate == nil {
		return
	}
	if s := e.Snapshot(); s != nil {
		e.opts.OnUpdate(s)
	}
}

// withRes chạy f với khóa kết quả.
func (e *Engine) withRes(f func(r *result.Result)) {
	e.mu.Lock()
	f(e.res)
	e.mu.Unlock()
}

// Run chạy toàn bộ bài đo và trả kết quả cuối. Lỗi trả về chỉ khi không bắt đầu được (cấu hình không chạy được trên
// thiết bị: result.ConfigErrors; lỗi phần cứng). Các lỗi trong lúc đo được ghi vào kết quả (status error/aborted).
func (e *Engine) Run(ctx context.Context) (*result.Result, error) {
	e.info = e.hw.Info()
	e.ports = map[hw.PortID]hw.PortState{}
	for _, p := range hw.Ports {
		st, err := e.hw.PortState(p)
		if err != nil {
			return nil, fmt.Errorf("engine: đọc trạng thái %s: %w", p, err)
		}
		e.ports[p] = st
	}
	if errs := e.checkRuntime(); len(errs) > 0 {
		return nil, errs
	}
	e.line = e.ports[hw.P1].LineRateMbps

	e.evCh, e.evStop = e.hw.Events()
	defer e.evStop()

	start := e.clk.Now()
	e.mu.Lock()
	e.res = e.newResult(start)
	e.mu.Unlock()
	e.publish(EvTestStarted, map[string]any{"id": e.opts.TestID, "name": e.cfg.Name, "mode": e.cfg.Mode,
		"estimate_s": e.res.Test.EstimateS})
	e.update()

	err := e.runSizes(ctx)

	final := result.StatusCompleted
	msg := ""
	var se *stopError
	switch {
	case err == nil:
	case errors.Is(err, ErrAborted) || errors.Is(err, context.Canceled):
		final = result.StatusAborted
		msg = "người dùng dừng bài đo"
	case errors.As(err, &se):
		final = result.StatusError
		msg = se.msg
	default:
		final = result.StatusError
		msg = err.Error()
	}
	if final == result.StatusError {
		e.publish(EvError, map[string]any{"message": msg})
	}
	e.mu.Lock()
	e.res.Test.Status = final
	e.res.Test.Error = msg
	e.res.Test.FinishedAt = e.clk.Now().Format(time.RFC3339)
	e.res.Summary = result.BuildSummary(e.res)
	e.status = final
	out := cloneResult(e.res)
	e.mu.Unlock()
	e.update()
	e.publish(EvTestDone, map[string]any{"id": e.opts.TestID, "status": final, "error": msg})
	return out, nil
}

func (e *Engine) checkRuntime() result.ConfigErrors {
	rt := func(p hw.PortID) result.PortRuntime {
		st := e.ports[p]
		return result.PortRuntime{Port: p.String(), LinkUp: st.LinkUp, LineRateMbps: st.LineRateMbps,
			NextHopV4: st.NextHopV4.Applied(), NextHopV6: st.NextHopV6.Applied()}
	}
	return result.CheckRuntime(e.cfg, rt(hw.P1), rt(hw.P2))
}

func (e *Engine) newResult(start time.Time) *result.Result {
	r := &result.Result{
		SchemaVersion: result.ConfigSchemaVersion,
		Test: result.TestInfo{
			ID: e.opts.TestID, Name: e.cfg.Name, Status: result.StatusRunning,
			StartedAt: start.Format(time.RFC3339), Config: e.cfg, Fixed: result.DefaultFixed(),
			EstimateS: Estimate(e.cfg),
		},
		Device: result.Device{
			Variant: string(e.info.Variant), HWVersion: e.info.HwVersion, BuildID: e.info.BuildID,
			SWVersion: e.opts.SWVersion, TBFreqHz: e.info.TbFreqHz, DatapathBytes: e.info.DatapathBytes,
			Simulated: e.info.Simulated,
		},
		Results: []result.SizeResult{},
		Summary: []result.SummaryRow{},
		Events:  []result.EventRecord{},
	}
	r.Ports.P1 = e.portBlock(hw.P1)
	r.Ports.P2 = e.portBlock(hw.P2)
	r.Calibration = e.calibrationBlock()
	return r
}

func (e *Engine) portBlock(p hw.PortID) result.Port {
	st := e.ports[p]
	nh := st.NextHop(e.cfg.IPVersion)
	out := result.Port{
		MAC: st.MAC.String(), NextHopSource: string(nh.Source), Link: linkText(st.LinkUp),
		Speed: string(st.Speed), SpeedSource: string(st.SpeedSource), LineRateMbps: st.LineRateMbps,
		PortClkHz: st.PortClkHz, TxClkMeasHz: st.TxClkMeasHz,
		Module: result.Module{Present: st.Module.Present, Vendor: st.Module.Vendor, Part: st.Module.Part},
	}
	if nh.Applied() {
		out.NextHopMAC = nh.MAC.String()
	}
	if pi, ok := e.opts.PortInfo[p]; ok {
		out.IPv4, out.GW4, out.IPv6, out.GW6 = pi.IPv4, pi.GW4, pi.IPv6, pi.GW6
	}
	return out
}

func linkText(up bool) string {
	if up {
		return "up"
	}
	return "down"
}

// --------------------------------------------------------------------------------------------------------------------
// Chiều và cổng

// dirPorts trả (cổng phát, cổng nhận) của một chiều.
func dirPorts(d string) (hw.PortID, hw.PortID) {
	if d == result.DirP2P1 {
		return hw.P2, hw.P1
	}
	return hw.P1, hw.P2
}

// --------------------------------------------------------------------------------------------------------------------
// Vòng kích thước

func (e *Engine) runSizes(ctx context.Context) error {
	sizes := e.cfg.IPSizes
	if e.cfg.Mode == result.ModeReset {
		sizes = []int{e.cfg.MinIPSize()}
	}
	passes := []bool{false}
	if e.cfg.BroadcastPct > 0 {
		passes = []bool{false, true}
	}
	for _, s := range sizes {
		for _, bc := range passes {
			if err := e.runSize(ctx, s, bc); err != nil {
				return err
			}
		}
	}
	return nil
}

// sizeRun là trạng thái chạy một kích thước.
type sizeRun struct {
	ipSize    int
	bcast     bool
	bcastN    uint32
	idx       int             // chỉ số trong res.Results
	scorable  map[string]bool // chiều có đường (sau thăm dò)
	probed    bool
	probeStat map[string]string // no_path / mtu_exceeded
	dirs      []string
	minFail   map[string]int64 // mức rớt (counted) thấp nhất, cho non_monotonic
	theory    result.Theory
}

func (e *Engine) runSize(ctx context.Context, ipSize int, bcast bool) error {
	sz := &sizeRun{ipSize: ipSize, bcast: bcast, dirs: e.cfg.Directions(), scorable: map[string]bool{},
		probeStat: map[string]string{}, minFail: map[string]int64{}}
	if bcast {
		sz.bcastN = BcastN(e.cfg.BroadcastPct)
	}
	sz.theory = result.MakeTheory(ipSize, e.line, e.info.DatapathBytes, e.ports[hw.P1].PortClkHz)
	sr := result.SizeResult{IPSize: ipSize, FrameSize: result.FrameSize(ipSize), Broadcast: bcast,
		Theory: sz.theory, Directions: map[string]*result.Direction{}, Events: []result.EventRecord{}}
	for _, d := range sz.dirs {
		sz.scorable[d] = true
		sr.Directions[d] = &result.Direction{Verdict: result.Verdict{Status: result.VerdictNotMeasured, Flags: []string{}},
			Trials: []*result.TrialRecord{}}
	}
	e.withRes(func(r *result.Result) {
		r.Results = append(r.Results, sr)
		sz.idx = len(r.Results) - 1
	})
	e.publish(EvSizeStarted, map[string]any{"ip_size": ipSize, "frame_size": result.FrameSize(ipSize), "broadcast": bcast})

	var err error
	switch e.cfg.Mode {
	case result.ModeThroughput:
		err = e.throughput(ctx, sz)
	case result.ModeLatency:
		err = e.latency(ctx, sz)
	case result.ModeFrameLoss:
		err = e.frameLoss(ctx, sz)
	case result.ModeBackToBack:
		err = e.backToBack(ctx, sz)
	case result.ModeRecovery:
		err = e.recovery(ctx, sz)
	case result.ModeReset:
		err = e.reset(ctx, sz)
	case result.ModeBurst:
		err = e.burst(ctx, sz)
	default:
		err = fmt.Errorf("mode không hỗ trợ %q", e.cfg.Mode)
	}
	if errors.Is(err, errSkipSize) {
		err = nil
	}
	// Chiều chưa có kết luận khi bài dừng vì lỗi → invalid (+ cờ).
	if err != nil {
		var se *stopError
		flag := ""
		if errors.As(err, &se) {
			flag = se.flag
		}
		e.withRes(func(r *result.Result) {
			for _, d := range sz.dirs {
				v := &r.Results[sz.idx].Directions[d].Verdict
				if e.isThroughputPending(v) {
					v.Status = result.VerdictInvalid
					v.MaxPassPct = nil
					result.VerdictRates(v, ipSize, e.line)
				}
				if flag != "" {
					v.Flags = result.AddFlag(v.Flags, flag)
				}
				if measuresThroughput(e.cfg) {
					dir := r.Results[sz.idx].Directions[d]
					FinishVerdict(v, dir.Trials, sz.theory)
					result.VerdictRates(v, ipSize, e.line)
				}
			}
		})
	}
	e.withRes(func(r *result.Result) {
		dirs := map[string]any{}
		for _, d := range sz.dirs {
			v := r.Results[sz.idx].Directions[d].Verdict
			dirs[d] = map[string]any{"status": v.Status, "max_pass_pct": v.MaxPassPct, "flags": v.Flags}
		}
		e.publishLocked(EvSizeDone, map[string]any{"ip_size": ipSize, "broadcast": bcast, "directions": dirs})
	})
	e.update()
	return err
}

// publishLocked phát sự kiện khi đang giữ khóa kết quả (Publish không gọi ngược vào engine).
func (e *Engine) publishLocked(typ string, data any) { e.publish(typ, data) }

// isThroughputPending: kết luận throughput đang đo dở (mode cần throughput mà chưa xong).
func (e *Engine) isThroughputPending(v *result.Verdict) bool {
	return v.Status == "" || v.Status == statusPending
}

const statusPending = "pending"

var errSkipSize = errors.New("skip size")

// BcastN trả BCAST_N cho broadcast_pct (docs/05 §6.7): round(100 / pct) − 1, tối thiểu 1.
func BcastN(pct float64) uint32 {
	if pct <= 0 {
		return 0
	}
	n := int64(100/pct+0.5) - 1
	if n < 1 {
		n = 1
	}
	return uint32(n)
}

// dirState truy cập Direction của kích thước (gọi khi giữ khóa).
func (e *Engine) dirLocked(r *result.Result, sz *sizeRun, d string) *result.Direction {
	return r.Results[sz.idx].Directions[d]
}

// setVerdict ghi kết luận một chiều.
func (e *Engine) setVerdict(sz *sizeRun, d string, f func(v *result.Verdict)) {
	e.withRes(func(r *result.Result) {
		v := &e.dirLocked(r, sz, d).Verdict
		f(v)
		result.VerdictRates(v, sz.ipSize, e.line)
	})
}

// setModeResult ghi khối mode_result của kích thước.
func (e *Engine) setModeResult(sz *sizeRun, v any) {
	e.withRes(func(r *result.Result) {
		_ = r.Results[sz.idx].SetModeResult(v)
	})
	e.update()
}
