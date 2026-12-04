// Package apitest có engine và thiết bị giả theo interface của gói api, để test API/CLI và để chạy thử web (A8)
// khi chưa có engine (A6) và daemon (A5). Kiểm cấu hình ở đây chỉ là bản rút gọn của `05` §1, KHÔNG thay schema C5.
package apitest

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/events"
)

// Engine là engine giả. Bài đo chạy theo kịch bản: Step() phát lần lượt các sự kiện; Auto > 0 thì tự chạy.
type Engine struct {
	Hub  *events.Hub
	Auto time.Duration // > 0: tự phát sự kiện mỗi Auto, bài đo tự xong

	mu       sync.Mutex
	seq      int
	cur      *run
	results  map[string]*stored
	order    []string
	cal      json.RawMessage
	busy     bool // selftest/hiệu chuẩn/đổi mode giả đang chạy
	LinkDown bool // Start trả ErrLinkDown
	HWFail   bool // Start trả ErrHW
	Started  []json.RawMessage
	Acks     []string
}

type run struct {
	info    api.TestInfo
	cfg     json.RawMessage
	step    int
	waiting bool
	stop    chan struct{}
}

type stored struct {
	info api.TestInfo
	cfg  json.RawMessage
}

// NewEngine tạo engine giả gắn với hub.
func NewEngine(hub *events.Hub) *Engine {
	return &Engine{Hub: hub, results: map[string]*stored{},
		cal: json.RawMessage(`{"valid":false,"speed":"","latency_offset_ns":{}}`)}
}

var modes = map[string]bool{"throughput": true, "latency": true, "frame_loss": true, "back_to_back": true,
	"recovery": true, "reset": true, "burst": true}

// Validate kiểm rút gọn: đối tượng JSON, mode hợp lệ, có ip_sizes hoặc frame_sizes, rate.start ≤ rate.max.
// ValidateFull thêm ràng buộc "thiết bị": ip_version 6 bị coi là chưa apply MAC next-hop khi NoV6 = true.
func (e *Engine) Validate(ctx context.Context, cfg json.RawMessage, mode api.ValidateMode) (api.Validation, error) {
	errs := ValidateConfig(cfg)
	v := api.Validation{Errors: errs, Warnings: []string{}}
	if mode == api.ValidateFull {
		var c struct {
			IPVersion int `json:"ip_version"`
		}
		_ = json.Unmarshal(cfg, &c)
		if c.IPVersion == 6 && NoV6 {
			v.Errors = append(v.Errors, api.FieldError{Path: "/ip_version", Message: "cổng phát chưa apply MAC next-hop cho IPv6"})
		}
	}
	v.Valid = len(v.Errors) == 0
	if v.Valid {
		v.EstimateS = 123
	}
	if v.Errors == nil {
		v.Errors = []api.FieldError{}
	}
	return v, nil
}

// NoV6 giả lập "chưa apply MAC next-hop cho IPv6" (ràng buộc phụ thuộc thiết bị).
var NoV6 = true

// ValidateConfig là bộ kiểm rút gọn dùng chung cho engine giả và configstore trong test.
func ValidateConfig(cfg json.RawMessage) []api.FieldError {
	var c map[string]json.RawMessage
	if err := json.Unmarshal(cfg, &c); err != nil || c == nil {
		return []api.FieldError{{Path: "", Message: "phải là đối tượng JSON"}}
	}
	var errs []api.FieldError
	var mode string
	if json.Unmarshal(c["mode"], &mode) != nil || !modes[mode] {
		errs = append(errs, api.FieldError{Path: "/mode", Message: "mode không hợp lệ"})
	}
	_, a := c["ip_sizes"]
	_, b := c["frame_sizes"]
	if a == b {
		errs = append(errs, api.FieldError{Path: "/ip_sizes", Message: "cần đúng một trong ip_sizes, frame_sizes"})
	}
	var name string
	if raw, ok := c["name"]; ok && (json.Unmarshal(raw, &name) != nil || len([]rune(name)) > 64) {
		errs = append(errs, api.FieldError{Path: "/name", Message: "chuỗi ≤ 64 ký tự"})
	}
	var rate struct {
		Start *float64 `json:"start"`
		Step  *float64 `json:"step"`
		Max   *float64 `json:"max"`
	}
	if json.Unmarshal(c["rate"], &rate) != nil || rate.Start == nil || rate.Max == nil || rate.Step == nil {
		errs = append(errs, api.FieldError{Path: "/rate", Message: "cần start, step, max"})
	} else {
		if *rate.Start < 0.001 || *rate.Start > 100 {
			errs = append(errs, api.FieldError{Path: "/rate/start", Message: "0,001…100"})
		}
		if *rate.Max > 100 || *rate.Max < *rate.Start {
			errs = append(errs, api.FieldError{Path: "/rate/max", Message: "start ≤ max ≤ 100"})
		}
		if *rate.Step <= 0 {
			errs = append(errs, api.FieldError{Path: "/rate/step", Message: "> 0"})
		}
	}
	return errs
}

// Start bắt đầu bài đo giả.
func (e *Engine) Start(ctx context.Context, cfg json.RawMessage) (api.TestInfo, error) {
	v, _ := e.Validate(ctx, cfg, api.ValidateFull)
	if !v.Valid {
		return api.TestInfo{}, &api.ValidationError{Fields: v.Errors}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	switch {
	case e.cur != nil || e.busy:
		return api.TestInfo{}, api.ErrBusy
	case e.LinkDown:
		return api.TestInfo{}, fmt.Errorf("p1: %w", api.ErrLinkDown)
	case e.HWFail:
		return api.TestInfo{}, fmt.Errorf("không đọc được thanh ghi: %w", api.ErrHW)
	}
	var c struct {
		Name string `json:"name"`
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(cfg, &c)
	e.seq++
	id := fmt.Sprintf("20261204-%06d-fake", e.seq)
	info := api.TestInfo{ID: id, Name: c.Name, Mode: c.Mode, Status: "running",
		StartedAt: time.Now().Format(time.RFC3339), EstimateS: v.EstimateS}
	e.cur = &run{info: info, cfg: cfg, stop: make(chan struct{})}
	e.results[id] = &stored{info: info, cfg: cfg}
	e.order = append(e.order, id)
	e.Started = append(e.Started, cfg)
	e.Hub.Publish(events.TestStarted, map[string]any{"id": id, "name": c.Name, "mode": c.Mode, "estimate_s": v.EstimateS})
	if e.Auto > 0 {
		go e.autoRun(e.cur)
	}
	return info, nil
}

func (e *Engine) autoRun(r *run) {
	t := time.NewTicker(e.Auto)
	defer t.Stop()
	for {
		select {
		case <-r.stop:
			return
		case <-t.C:
			e.mu.Lock()
			waiting := r.waiting
			e.mu.Unlock()
			if waiting {
				continue
			}
			if !e.Step() {
				return
			}
		}
	}
}

// script là trình tự sự kiện của một bài đo giả (mỗi Step phát một mục).
var script = []struct {
	typ  string
	data map[string]any
}{
	{events.SizeStarted, map[string]any{"ip_size": 494, "frame_size": 512}},
	{events.ProbeDone, map[string]any{"ip_size": 494, "ok": true}},
	{events.TrialStarted, map[string]any{"seq_no": 1, "phase": "coarse", "rate_pct": 10.0}},
	{events.TrialProgress, map[string]any{"seq_no": 1, "elapsed_s": 1, "tx_pkts": 23496, "rx_pkts": 23496}},
	{events.TrialDone, map[string]any{"seq_no": 1, "pass": true, "loss_pct": 0.0}},
	{events.OperatorAction, map[string]any{"action": "reset", "reset_type": "hardware", "timeout_s": 300}},
	{events.SizeDone, map[string]any{"ip_size": 494, "status": "ok", "max_pass_pct": 10.0}},
}

// Step phát sự kiện kế tiếp của bài đang chạy; trả false khi bài đã xong (đã phát test_done).
// Khi tới operator_action, bài chuyển sang waiting_operator cho tới OperatorAck.
func (e *Engine) Step() bool {
	e.mu.Lock()
	r := e.cur
	if r == nil || r.waiting {
		e.mu.Unlock()
		return r != nil
	}
	i := r.step
	r.step++
	if i < len(script) {
		ev := script[i]
		if ev.typ == events.OperatorAction {
			r.waiting = true
			r.info.Status = "waiting_operator"
			e.results[r.info.ID].info = r.info
		}
		e.mu.Unlock()
		e.Hub.Publish(ev.typ, ev.data)
		return true
	}
	e.finishLocked("completed")
	e.mu.Unlock()
	return false
}

func (e *Engine) finishLocked(status string) {
	r := e.cur
	r.info.Status = status
	r.info.FinishedAt = time.Now().Format(time.RFC3339)
	e.results[r.info.ID].info = r.info
	e.cur = nil
	close(r.stop)
	e.Hub.Publish(events.TestDone, map[string]any{"id": r.info.ID, "status": status})
}

// Current trả bài đang chạy.
func (e *Engine) Current() (api.TestInfo, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur == nil {
		return api.TestInfo{}, false
	}
	return e.cur.info, true
}

// Abort dừng bài đang chạy.
func (e *Engine) Abort(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur == nil || e.cur.info.ID != id {
		return api.ErrNotFound
	}
	e.finishLocked("aborted")
	return nil
}

// OperatorAck tiếp tục bài đang chờ người vận hành.
func (e *Engine) OperatorAck(ctx context.Context, ack string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.cur == nil || !e.cur.waiting {
		return api.ErrNotFound
	}
	e.cur.waiting = false
	e.cur.info.Status = "running"
	e.results[e.cur.info.ID].info = e.cur.info
	e.Acks = append(e.Acks, ack)
	return nil
}

// ListResults liệt kê, mới nhất trước.
func (e *Engine) ListResults(ctx context.Context) ([]api.TestInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := []api.TestInfo{}
	for i := len(e.order) - 1; i >= 0; i-- {
		if s, ok := e.results[e.order[i]]; ok {
			out = append(out, s.info)
		}
	}
	return out, nil
}

// Result trả result.json rút gọn (C5): test.{id,name,status,config}.
func (e *Engine) Result(ctx context.Context, id string) (json.RawMessage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.results[id]
	if !ok {
		return nil, api.ErrNotFound
	}
	b, _ := json.Marshal(map[string]any{"schema_version": 1, "test": map[string]any{"id": s.info.ID, "name": s.info.Name,
		"status": s.info.Status, "started_at": s.info.StartedAt, "config": s.cfg}, "results": []any{}, "summary": []any{}})
	return b, nil
}

// ResultFile trả file kết quả giả.
func (e *Engine) ResultFile(ctx context.Context, id, name string) ([]byte, error) {
	if name == "result.json" {
		return e.Result(ctx, id)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.results[id]; !ok {
		return nil, api.ErrNotFound
	}
	switch name {
	case "result.csv":
		return []byte("test_id,variant\n" + id + ",10g\n"), nil
	case "summary.csv":
		return []byte("test_id,status\n" + id + ",ok\n"), nil
	}
	return nil, api.ErrNotFound
}

// DeleteResult xóa kết quả đã xong.
func (e *Engine) DeleteResult(ctx context.Context, id string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.results[id]; !ok {
		return api.ErrNotFound
	}
	if e.cur != nil && e.cur.info.ID == id {
		return api.ErrBusy
	}
	delete(e.results, id)
	return nil
}

// Busy cho biết có bài đo đang chạy (để Device giả từ chối đổi mode).
func (e *Engine) Busy() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.cur != nil || e.busy }

// Calibration trả bảng hiệu chuẩn.
func (e *Engine) Calibration(ctx context.Context) (json.RawMessage, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cal, nil
}

// RunCalibration ghi bảng hiệu chuẩn giả.
func (e *Engine) RunCalibration(ctx context.Context, req api.CalibrationRequest) (json.RawMessage, error) {
	if e.Busy() {
		return nil, api.ErrBusy
	}
	sizes := req.IPSizes
	if len(sizes) == 0 {
		sizes = []int{46, 494, 1482}
	}
	off := map[string]float64{}
	for _, s := range sizes {
		off[fmt.Sprint(s)] = 800 + float64(s)/10
	}
	b, _ := json.Marshal(map[string]any{"valid": true, "speed": "10g", "latency_offset_ns": map[string]any{"p1_to_p2": off, "p2_to_p1": off}})
	e.mu.Lock()
	e.cal = b
	e.mu.Unlock()
	return b, nil
}

// Selftest trả kết quả selftest giả.
func (e *Engine) Selftest(ctx context.Context) (json.RawMessage, error) {
	if e.Busy() {
		return nil, api.ErrBusy
	}
	return json.RawMessage(`{"pass":true,"items":[{"name":"pma_loopback_p1","pass":true},{"name":"pma_loopback_p2","pass":true},{"name":"error_inject","pass":true}]}`), nil
}

// Device là thiết bị giả: hai cổng bản 10G, slow path giả, thanh ghi trong bộ nhớ.
type Device struct {
	Eng *Engine
	Hub *events.Hub

	mu    sync.Mutex
	ports map[string]*api.Port
	net   api.NetworkConfig
	regs  map[uint32]uint32
}

// NewDevice tạo thiết bị giả.
func NewDevice(eng *Engine, hub *events.Hub) *Device {
	d := &Device{Eng: eng, Hub: hub, regs: map[uint32]uint32{0x0000: 0x54505554},
		net: api.NetworkConfig{Interface: "eth0", Address: "192.168.1.50/24", Gateway: "192.168.1.1", HTTPSPort: 443, HTTPPort: 80, HTTPEnabled: true}}
	d.ports = map[string]*api.Port{}
	for i, n := range []string{"p1", "p2"} {
		d.ports[n] = &api.Port{Name: n, MAC: fmt.Sprintf("02:00:00:00:00:0%d", i+1), IPv4: fmt.Sprintf("10.0.%d.10/24", i+1),
			GW4: fmt.Sprintf("10.0.%d.1", i+1), Link: "up", SpeedSetting: "auto", Speed: "10g", SpeedSource: "eeprom",
			LineRateMbps: 10000, PortClkHz: 156250000, TxClkMeasHz: 156250102,
			Module: api.PortModule{Present: true, Vendor: "FAKE", Part: "SFP-10G-SR"}}
	}
	return d
}

// Info trả thông tin thiết bị giả.
func (d *Device) Info(ctx context.Context) (api.DeviceInfo, error) {
	return api.DeviceInfo{Variant: "10g", HWVersion: "1.0.0", SWVersion: "0.0.0-fake", BuildID: 1796000000,
		TBFreqHz: 156250000, DatapathBytes: 8}, nil
}

// Ports trả hai cổng theo thứ tự.
func (d *Device) Ports(ctx context.Context) ([]api.Port, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []api.Port
	keys := []string{}
	for k := range d.ports {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, *d.ports[k])
	}
	return out, nil
}

// SetPort sửa cấu hình cổng.
func (d *Device) SetPort(ctx context.Context, p string, c api.PortConfig) (api.Port, error) {
	if d.Eng.Busy() {
		return api.Port{}, api.ErrBusy
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	pt := d.ports[p]
	if c.IPv4 != nil && *c.IPv4 != "" && !strings.Contains(*c.IPv4, "/") {
		return api.Port{}, &api.ValidationError{Fields: []api.FieldError{{Path: "/ipv4", Message: "dạng CIDR, ví dụ 10.0.1.10/24"}}}
	}
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	set(&pt.MAC, c.MAC)
	set(&pt.IPv4, c.IPv4)
	set(&pt.GW4, c.GW4)
	set(&pt.IPv6, c.IPv6)
	set(&pt.GW6, c.GW6)
	return *pt, nil
}

// SetSpeed đổi mode (từ chối khi đang đo).
func (d *Device) SetSpeed(ctx context.Context, p, speed string) (api.Port, error) {
	if d.Eng.Busy() {
		return api.Port{}, api.ErrBusy
	}
	if speed == "40g" {
		return api.Port{}, &api.ValidationError{Fields: []api.FieldError{{Path: "/speed", Message: "bản 10G không có 40g"}}}
	}
	d.mu.Lock()
	pt := d.ports[p]
	pt.SpeedSetting = speed
	switch speed {
	case "auto":
		pt.Speed, pt.SpeedSource, pt.LineRateMbps = "10g", "eeprom", 10000
	case "10g":
		pt.Speed, pt.SpeedSource, pt.LineRateMbps = "10g", "manual", 10000
	case "1g":
		pt.Speed, pt.SpeedSource, pt.LineRateMbps = "1g", "manual", 1000
	}
	out := *pt
	d.mu.Unlock()
	d.Hub.Publish(events.SpeedChange, map[string]any{"port": p, "speed": out.Speed, "source": out.SpeedSource})
	return out, nil
}

// Resolve trả MAC next-hop giả.
func (d *Device) Resolve(ctx context.Context, p string, v int) (api.ResolveResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	pt := d.ports[p]
	gw, src := pt.GW4, "arp"
	if v == 6 {
		gw, src = pt.GW6, "ndp"
	}
	if gw == "" {
		return api.ResolveResult{}, &api.ValidationError{Fields: []api.FieldError{{Path: fmt.Sprintf("/gw%d", v), Message: "chưa đặt gateway"}}}
	}
	return api.ResolveResult{IPVersion: v, Gateway: gw, MAC: "aa:bb:cc:00:00:0" + p[1:], Source: src, AgeS: 0.5}, nil
}

// Apply ghi MAC next-hop.
func (d *Device) Apply(ctx context.Context, p string, v int, mac string) (api.ApplyResult, error) {
	src := "manual"
	if mac == "" {
		r, err := d.Resolve(ctx, p, v)
		if err != nil {
			return api.ApplyResult{}, err
		}
		mac, src = r.MAC, "resolved"
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	pt := d.ports[p]
	if v == 4 {
		pt.NextHopMAC4, pt.NextHopSrc4 = mac, src
	} else {
		pt.NextHopMAC6, pt.NextHopSrc6 = mac, src
	}
	return api.ApplyResult{IPVersion: v, MAC: mac, Source: src}, nil
}

// Ping giả: luôn trả lời.
func (d *Device) Ping(ctx context.Context, p string, r api.PingRequest) (api.PingResult, error) {
	rtt := make([]float64, r.Count)
	for i := range rtt {
		rtt[i] = 0.2
	}
	return api.PingResult{Addr: r.Addr, Sent: r.Count, Received: r.Count, RTTms: rtt}, nil
}

// Neighbors giả.
func (d *Device) Neighbors(ctx context.Context, p string) ([]api.Neighbor, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	gw := strings.TrimSpace(d.ports[p].GW4)
	return []api.Neighbor{{IP: gw, MAC: "aa:bb:cc:00:00:0" + p[1:], State: "REACHABLE"}}, nil
}

// Counters giả.
func (d *Device) Counters(ctx context.Context, p string) (json.RawMessage, error) {
	return json.RawMessage(`{"port":"` + p + `","tx_pkts":0,"rx_pkts":0}`), nil
}

// Warnings giả.
func (d *Device) Warnings(ctx context.Context) []string { return []string{} }

// Network trả cấu hình mạng quản trị.
func (d *Device) Network(ctx context.Context) (api.NetworkConfig, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.net, nil
}

// SetNetwork lưu cấu hình mạng quản trị.
func (d *Device) SetNetwork(ctx context.Context, n api.NetworkConfig) (api.NetworkConfig, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.net = n
	return n, nil
}

// ReadReg đọc thanh ghi giả.
func (d *Device) ReadReg(ctx context.Context, off uint32) (uint32, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.regs[off], nil
}

// WriteReg ghi thanh ghi giả.
func (d *Device) WriteReg(ctx context.Context, off, v uint32) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.regs[off] = v
	return nil
}
