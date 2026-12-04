// Package fakehw là cài đặt giả của hợp đồng C6 (hw.HW) kèm mô hình DUT đơn giản, tất định, để kiểm engine mà không
// cần phần cứng. Mô hình DUT ở đây trùng từng phép tính nguyên với tools/ref/dut.py (bản tham chiếu Python), để kết
// quả engine so được với tools/ref.
//
// Đây không phải mô phỏng thanh ghi (đó là internal/sim của A5): fakehw tính thẳng bộ đếm của một lần thử từ mô hình.
package fakehw

import (
	"context"
	"net"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

// DirModel là hành vi của DUT ở một chiều. Mọi tốc độ là 0,001 % (milli).
type DirModel struct {
	CapMilli     int64            `json:"cap_milli"`       // tốc độ tối đa không mất
	CapBySize    map[string]int64 `json:"cap_by_size"`     // ghi đè theo ip_size
	ExtraPass    []int64          `json:"extra_pass"`      // các mức > cap mà vẫn không mất (không đơn điệu)
	AnomalyAt    []int64          `json:"anomaly_at"`      // ở các mức này rx_pkts = tx_pkts + 3 (lost < 0)
	NoPath       bool             `json:"no_path"`         // learning không tới
	PTB          bool             `json:"ptb"`             // có ICMP PTB (mtu_exceeded)
	Pause        bool             `json:"pause"`           // DUT gửi PAUSE
	LatencyTick  uint32           `json:"latency_tick"`    // latency cơ bản (tick)
	BufferFrames int64            `json:"buffer_frames"`   // bộ đệm (back-to-back, chùm)
	RecoveryNs   int64            `json:"recovery_ns"`     // thời gian hồi phục sau quá tải
	ResetOutage  int64            `json:"reset_outage_ms"` // bài reset: thời gian mất lưu lượng; < 0 = không hồi phục
	LateOnLoss   uint64           `json:"late_on_loss"`    // số gói late khi có mất (reorder_seen)
}

// Fault là một lỗi chèn ở lần thử thứ SeqNo (đếm theo lời gọi RunTrial, trùng seq_no của engine).
type Fault struct {
	SeqNo int    `json:"seq_no"`
	Type  string `json:"type"` // link_down | link_dead | neighbor | mode_change | timeout | rejected
}

// Model là cấu hình của phần cứng giả + DUT.
type Model struct {
	Variant      string              `json:"variant"`
	LineRateMbps uint32              `json:"line_rate_mbps"`
	TbFreqHz     uint64              `json:"tb_freq_hz"`
	DW           int                 `json:"dw"`
	PortClkHz    uint32              `json:"port_clk_hz"`
	BuildID      uint32              `json:"build_id"`
	Dirs         map[string]DirModel `json:"dirs"`
	Faults       []Fault             `json:"faults"`
	NoNextHop    bool                `json:"no_next_hop"`
	SpeedP2      string              `json:"speed_p2"` // khác rỗng: p2 chạy mode này (kiểm REQ-078)
}

// Default10G trả mô hình bản 10G với DUT mất từ 64 %.
func Default10G() Model {
	return Model{Variant: "10g", LineRateMbps: 10000, TbFreqHz: 156250000, DW: 8, PortClkHz: 156250000, BuildID: 1796000000,
		Dirs: map[string]DirModel{
			"p1_to_p2": {CapMilli: 64000, LatencyTick: 200, BufferFrames: 1000, RecoveryNs: 5000, ResetOutage: 3000},
			"p2_to_p1": {CapMilli: 64000, LatencyTick: 210, BufferFrames: 1000, RecoveryNs: 5000, ResetOutage: 3000},
		}}
}

// Clock là đồng hồ ảo: Sleep tiến thời gian ngay lập tức.
type Clock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []waiter
}

type waiter struct {
	t  time.Time
	ch chan time.Time
}

// NewClock tạo đồng hồ ảo bắt đầu ở t0.
func NewClock(t0 time.Time) *Clock { return &Clock{now: t0} }

func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *Clock) Sleep(ctx context.Context, d time.Duration) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	c.Advance(d)
	return nil
}

// Advance tiến thời gian và kích các After đã tới hạn.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	keep := c.waiters[:0]
	var fire []waiter
	for _, w := range c.waiters {
		if !w.t.After(c.now) {
			fire = append(fire, w)
		} else {
			keep = append(keep, w)
		}
	}
	c.waiters = keep
	now := c.now
	c.mu.Unlock()
	for _, w := range fire {
		w.ch <- now
	}
}

func (c *Clock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	defer c.mu.Unlock()
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.waiters = append(c.waiters, waiter{t: c.now.Add(d), ch: ch})
	return ch
}

// HW là phần cứng giả.
type HW struct {
	M     Model
	Clock *Clock

	mu       sync.Mutex
	trialN   int
	dead     bool
	speedChg uint16
	tb       uint64 // timebase ảo khi không theo đồng hồ
	running  *runState
	subs     []chan hw.Event
	Specs    []hw.TrialSpec // mọi spec đã chạy (để test kiểm)
	locked   bool
	// HoldDuration: lần thử có Duration bằng giá trị này thì RunTrial chặn tới hết Duration theo đồng hồ ảo hoặc tới
	// khi ctx hủy (bài reset). 0 = không chặn.
	HoldDuration time.Duration
	trialIDs     uint8
}

type runState struct {
	spec    hw.TrialSpec
	start   time.Time
	startTb uint64
}

// New tạo phần cứng giả.
func New(m Model, clk *Clock) *HW {
	return &HW{M: m, Clock: clk, tb: 1 << 20}
}

func (h *HW) Info() hw.Info {
	return hw.Info{Variant: hw.Variant(h.M.Variant), DatapathBytes: h.M.DW, TbFreqHz: h.M.TbFreqHz, BuildID: h.M.BuildID,
		HwVersion: "1.0.0", RegsContract: "1.0", NPorts: 2, HistBins: 64, SeqWindow: 64, HasRFC2544: true,
		HasModeSwitch: h.M.Variant == "10g", Simulated: true}
}

func speedOf(line uint32) hw.Speed {
	switch line {
	case 1000:
		return hw.Speed1G
	case 40000:
		return hw.Speed40G
	}
	return hw.Speed10G
}

func (h *HW) PortState(p hw.PortID) (hw.PortState, error) {
	if p != hw.P1 && p != hw.P2 {
		return hw.PortState{}, hw.ErrInvalidPort
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	line := h.M.LineRateMbps
	sp := speedOf(line)
	if p == hw.P2 && h.M.SpeedP2 != "" {
		sp = hw.Speed(h.M.SpeedP2)
		switch sp {
		case hw.Speed1G:
			line = 1000
		case hw.Speed40G:
			line = 40000
		default:
			line = 10000
		}
	}
	st := hw.PortState{Port: p, LinkUp: !h.dead, BlockLock: !h.dead, Speed: sp, SpeedSetting: hw.SpeedAuto,
		SpeedSource: hw.SpeedSourceProbe, SpeedChanges: h.speedChg, LineRateMbps: line, PortClkHz: h.M.PortClkHz,
		TxClkMeasHz: h.M.PortClkHz, RxClkMeasHz: h.M.PortClkHz,
		MAC: net.HardwareAddr{0x02, 0, 0, 0, 0, byte(p)}}
	if !h.M.NoNextHop {
		nh := hw.NextHop{MAC: net.HardwareAddr{0xaa, 0xbb, 0xcc, 0, 0, byte(p)}, Source: hw.NextHopResolved}
		st.NextHopV4, st.NextHopV6 = nh, nh
	}
	return st, nil
}

func (h *HW) PrepareTrial(spec hw.TrialSpec) error {
	if spec.IPSize < 46 || spec.IPSize > 1600 || (spec.IPVersion == 6 && spec.IPSize < 64) {
		return hw.ErrInvalidSpec
	}
	return nil
}

func dirName(tx hw.PortID) string {
	if tx == hw.P2 {
		return "p2_to_p1"
	}
	return "p1_to_p2"
}

func other(p hw.PortID) hw.PortID {
	if p == hw.P1 {
		return hw.P2
	}
	return hw.P1
}

func (h *HW) RunLearning(ctx context.Context, spec hw.TrialSpec) (hw.LearnResult, error) {
	lr := hw.LearnResult{LearnTx: map[hw.PortID]uint64{}, LearnRx: map[hw.PortID]uint64{}, PTBSeen: map[hw.PortID]bool{}}
	for _, p := range spec.TxPorts {
		dm := h.M.Dirs[dirName(p)]
		lr.LearnTx[p] = 1000
		if !dm.NoPath {
			lr.LearnRx[other(p)] = 1000
		}
		lr.PTBSeen[p] = dm.PTB
	}
	return lr, nil
}

func contains(xs []int64, x int64) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// Cap trả cap (milli) của chiều cho ip_size.
func (dm DirModel) Cap(ipSize int) int64 {
	if c, ok := dm.CapBySize[strconv.Itoa(ipSize)]; ok {
		return c
	}
	return dm.CapMilli
}

func milli(pct float64) int64 {
	if pct >= 0 {
		return int64(pct*1000 + 0.5)
	}
	return -int64(-pct*1000 + 0.5)
}

// DirCounters là phần tính toán thuần của mô hình (trùng tools/ref/dut.py).
type DirCounters struct {
	TxPkts, BcastTx, Lost, RxExtra, Pause, GapEvents, Late uint64
	Anomaly                                                bool
}

// Compute tính số gói phát và số mất của một chiều. durMs: độ dài trial (ms).
func Compute(m Model, dm DirModel, ipSize int, rateMilli int64, durMs int64, pktLimit uint64, bcastN uint32,
	burstN uint32, burstPeriodNs int64) DirCounters {
	var dc DirCounters
	wireBits := int64(ipSize+38) * 8
	line := int64(m.LineRateMbps)
	F := line * rateMilli * durMs / (100 * wireBits)
	effRate := rateMilli
	burstLossPer := int64(0)
	if burstN > 0 && burstPeriodNs > 0 {
		durNs := durMs * 1000000
		periods := (durNs + burstPeriodNs - 1) / burstPeriodNs
		fb := periods * int64(burstN)
		if fb < F {
			F = fb
		}
		btNs := (int64(burstN)*wireBits*1000 + line - 1) / line
		effRate = btNs * 100000 / burstPeriodNs
		if effRate > 100000 {
			effRate = 100000
		}
		cp := dm.Cap(ipSize)
		if cp < 100000 {
			x := int64(burstN)*(100000-cp)/100000 - dm.BufferFrames
			if x > 0 {
				burstLossPer = x
			}
		}
		if burstLossPer > 0 {
			dc.Lost += uint64(burstLossPer * periods)
		}
	}
	bc := int64(0)
	if bcastN > 0 {
		bc = F / (int64(bcastN) + 1)
	}
	tx := F - bc
	if pktLimit > 0 && uint64(tx) > pktLimit {
		tx = int64(pktLimit)
	}
	dc.TxPkts, dc.BcastTx = uint64(tx), uint64(bc)
	cp := dm.Cap(ipSize)
	switch {
	case pktLimit > 0 && burstN == 0 && rateMilli == 100000:
		// back-to-back: tràn bộ đệm
		if cp < 100000 {
			x := tx*(100000-cp)/100000 - dm.BufferFrames
			if x > 0 {
				dc.Lost = uint64(x)
			}
		}
	case effRate > cp && !contains(dm.ExtraPass, rateMilli):
		dc.Lost += uint64(tx - tx*cp/effRate)
	}
	if dc.Lost > dc.TxPkts {
		dc.Lost = dc.TxPkts
	}
	if contains(dm.AnomalyAt, rateMilli) {
		dc.Anomaly = true
		dc.RxExtra = 3
		dc.Lost = 0
	}
	if dm.Pause {
		dc.Pause = 1
	}
	if dc.Lost > 0 {
		dc.GapEvents = 1
		dc.Late = dm.LateOnLoss
	}
	return dc
}

func (h *HW) nextTrial() (int, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.trialN++
	h.trialIDs++
	if h.trialIDs == 0 {
		h.trialIDs = 1
	}
	for _, f := range h.M.Faults {
		if f.SeqNo == h.trialN {
			return h.trialN, f.Type
		}
	}
	return h.trialN, ""
}

func (h *HW) RunTrial(ctx context.Context, spec hw.TrialSpec) (hw.TrialCounters, error) {
	_, fault := h.nextTrial()
	h.mu.Lock()
	h.Specs = append(h.Specs, spec)
	trialID := h.trialIDs
	h.mu.Unlock()
	switch fault {
	case "timeout":
		return hw.TrialCounters{}, hw.ErrTimeout
	case "rejected":
		return hw.TrialCounters{}, hw.ErrRejected
	}

	tb := h.M.TbFreqHz
	startTb := h.tbNow()
	durMs := spec.Duration.Milliseconds()
	resetMode := h.isResetSpec(spec)
	stopped := false
	if resetMode {
		timer := h.Clock.After(spec.Duration)
		h.mu.Lock()
		h.running = &runState{spec: spec, start: h.Clock.Now(), startTb: startTb}
		h.mu.Unlock()
		select {
		case <-ctx.Done():
			stopped = true
		case <-timer:
		}
		el := h.Clock.Now().Sub(h.running.start)
		if stopped {
			durMs = el.Milliseconds()
		}
		h.mu.Lock()
		h.running = nil
		h.mu.Unlock()
	}

	endTb := startTb + uint64(durMs)*tb/1000
	snapTb := endTb + uint64(2*tb) + uint64(spec.Settle.Seconds()*float64(tb))
	tc := hw.TrialCounters{TrialID: trialID, StartTb: startTb, EndTb: endTb, SnapTb: snapTb,
		Ports: map[hw.PortID]hw.PortCounters{}, LinkUpAtEnd: map[hw.PortID]bool{hw.P1: true, hw.P2: true},
		SpeedChanges: map[hw.PortID]uint16{}}
	h.mu.Lock()
	h.tb = snapTb + 1000
	h.mu.Unlock()
	pcs := map[hw.PortID]*hw.PortCounters{hw.P1: {}, hw.P2: {}}
	for _, p := range spec.TxPorts {
		dm := h.M.Dirs[dirName(p)]
		rate := milli(spec.RateFor(p))
		dc := Compute(h.M, dm, spec.IPSize, rate, durMs, spec.PktLimit, spec.BcastN, spec.BurstN, spec.BurstPeriod.Nanoseconds())
		txc := &pcs[p].Tx
		txc.TxPkts, txc.BcastTx = dc.TxPkts, dc.BcastTx
		txc.TxFirstTb, txc.TxLastTb = startTb, endTb-1
		rxc := &pcs[other(p)].Rx
		good := dc.TxPkts - dc.Lost + dc.RxExtra
		if dm.NoPath {
			good = 0
		}
		rxc.RxPkts = good
		rxc.RxBytes = good * uint64(spec.IPSize)
		rxc.BcastRx = dc.BcastTx
		rxc.Gap = dc.Lost
		rxc.GapEvents = dc.GapEvents
		rxc.Late = dc.Late
		pcs[other(p)].Cls.PauseRx = dc.Pause
		pcs[other(p)].Cls.Test = good + dc.BcastTx
		pcs[other(p)].Cls.RxTotal = good + dc.BcastTx
		lat := dm.LatencyTick
		if dc.Lost > 0 {
			lat += 1000
		}
		if good > 0 {
			rxc.LatCount = good
			rxc.LatMin, rxc.LatMax = lat, lat+50
			rxc.LatSum = good * uint64(lat+20)
			rxc.JitCount = good - 1
			rxc.JitSum = (good - 1) * 3
			rxc.JitMax = 50
			rxc.Hist[10] = good
			rxc.RxFirstTb, rxc.RxLastTb = startTb+uint64(lat), endTb+uint64(lat)
		} else {
			rxc.LatMin = 0xFFFFFFFF
		}
		rxc.HistShift = 4
		if spec.Phase2 > 0 {
			txc.Phase2Tb = startTb + uint64(spec.Phase2.Nanoseconds())*tb/1000000000
			if dc.GapEvents > 0 {
				rxc.LossLastTs = txc.Phase2Tb + uint64(dm.RecoveryNs)*tb/1000000000
			}
		}
		if resetMode {
			out := dm.ResetOutage
			el := durMs
			if out < 0 || out > el {
				out = el
			}
			rxc.IatMax = uint64(out) * tb / 1000
			rxc.IatMaxEndTb = startTb + rxc.IatMax
		}
	}
	for p, pc := range pcs {
		tc.Ports[p] = *pc
	}
	h.mu.Lock()
	switch fault {
	case "link_down":
		tc.LinkUpAtEnd[hw.P2] = false
	case "link_dead":
		tc.LinkUpAtEnd[hw.P2] = false
		h.dead = true
	case "neighbor":
		tc.NeighborChanged = true
	case "mode_change":
		h.speedChg++
	}
	tc.SpeedChanges[hw.P1], tc.SpeedChanges[hw.P2] = h.speedChg, h.speedChg
	h.mu.Unlock()
	if stopped && ctx.Err() != nil {
		tc.Aborted = true
		return tc, ctx.Err()
	}
	if ctx.Err() != nil {
		tc.Aborted = true
		return tc, ctx.Err()
	}
	return tc, nil
}

// isResetSpec: lần thử reset nhận ra theo không giới hạn gói, không chùm, không hai pha và có ResetOutage cấu hình.
// fakehw chỉ chặn (chờ đồng hồ) với lần thử có HoldTrials bật.
func (h *HW) isResetSpec(spec hw.TrialSpec) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.HoldDuration > 0 && spec.Duration == h.HoldDuration
}

func (h *HW) tbNow() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.tb
}

func (h *HW) Progress() hw.TrialProgress {
	h.mu.Lock()
	rs := h.running
	h.mu.Unlock()
	if rs == nil {
		return hw.TrialProgress{}
	}
	el := h.Clock.Now().Sub(rs.start)
	pr := hw.TrialProgress{Running: true, ElapsedTb: uint64(el.Nanoseconds()) * h.M.TbFreqHz / 1000000000,
		TxPkts: map[hw.PortID]uint64{}, RxPkts: map[hw.PortID]uint64{}}
	for _, p := range rs.spec.TxPorts {
		dm := h.M.Dirs[dirName(p)]
		pps := float64(h.M.LineRateMbps) * 1e6 * rs.spec.RateFor(p) / 100 / float64((rs.spec.IPSize+38)*8)
		ms := el.Milliseconds()
		pr.TxPkts[p] = uint64(pps * float64(ms) / 1000)
		active := ms
		if dm.ResetOutage < 0 {
			active = 0
		} else if ms > dm.ResetOutage {
			active = ms - dm.ResetOutage
		} else {
			active = 0
		}
		pr.RxPkts[other(p)] = uint64(pps * float64(active) / 1000)
	}
	return pr
}

func (h *HW) Events() (<-chan hw.Event, func()) {
	ch := make(chan hw.Event, 64)
	h.mu.Lock()
	h.subs = append(h.subs, ch)
	h.mu.Unlock()
	return ch, func() {}
}

// Emit gửi một sự kiện tới mọi người đăng ký.
func (h *HW) Emit(ev hw.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

func (h *HW) SetSpeed(ctx context.Context, p hw.PortID, s hw.SpeedSetting) error { return nil }

func (h *HW) Selftest(ctx context.Context) (hw.SelftestResult, error) {
	return hw.SelftestResult{Pass: true, Items: []hw.SelftestItem{{Name: "loopback p1", Pass: true}, {Name: "loopback p2", Pass: true}}}, nil
}

func (h *HW) Lock(owner string) (func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.locked {
		return nil, hw.ErrBusy
	}
	h.locked = true
	return func() { h.mu.Lock(); h.locked = false; h.mu.Unlock() }, nil
}

// TrialCount trả số lần RunTrial đã gọi.
func (h *HW) TrialCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.trialN
}

// SortedDirs trả tên chiều của mô hình theo thứ tự.
func (m Model) SortedDirs() []string {
	out := make([]string, 0, len(m.Dirs))
	for d := range m.Dirs {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}
