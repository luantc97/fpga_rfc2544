// Package device ghép hal, port, trial, portmode, macdrv, slowpath thành lớp phần cứng hoàn chỉnh: cài đặt hợp đồng
// C6 (hw.HW) cho engine, và các thao tác quản trị cổng cho API (cấu hình MAC/IP, resolve, apply, ping, neighbor, bộ
// đếm, đọc/ghi thanh ghi debug).
//
// Cùng một mã chạy trên phần cứng thật (hal.UIO + slowpath.Manager) và mô phỏng (sim.Device + sim.SlowPath).
package device

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/clock"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/macdrv"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
	"github.com/luantc97/fpga_rfc2544/sw/internal/portmode"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
	"github.com/luantc97/fpga_rfc2544/sw/internal/slowpath"
	"github.com/luantc97/fpga_rfc2544/sw/internal/trial"
)

// Hằng cố định của một lần thử (docs/05 §1.1, §3).
const (
	LearnDuration = time.Second
	LearnSettle   = 10 * time.Millisecond
	Drain         = 2 * time.Second
	DoneSlack     = 5 * time.Second
	monitorEvery  = 100 * time.Millisecond
)

// Options tạo Device.
type Options struct {
	HAL       hal.HAL
	Clock     clock.Clock       // nil = clock.Real
	SlowPath  slowpath.Service  // nil = không có slow path (resolve/ping báo lỗi)
	ModuleIO  portmode.ModuleIO // nil = không đọc EEPROM
	Simulated bool
	// State khôi phục cấu hình cổng đã lưu (nil = mặc định).
	State *State
	// NoMonitor tắt goroutine theo dõi link/mode/module (test).
	NoMonitor bool
}

// Device là lớp phần cứng.
type Device struct {
	hal   hal.HAL
	top   hal.Region
	clk   clock.Clock
	info  hw.Info
	ctrl  *trial.Controller
	pm    *portmode.Manager
	sp    slowpath.Service
	macs  map[hw.PortID]*macdrv.Driver
	hub   *eventHub
	spSub func()

	mu       sync.Mutex // bảo vệ trạng thái phần mềm dưới đây
	cfg      map[hw.PortID]port.Config
	setting  map[hw.PortID]hw.SpeedSetting
	source   map[hw.PortID]hw.SpeedSource
	nh       map[hw.PortID]map[int]hw.NextHop
	resolved map[hw.PortID]map[int]slowpath.ResolveResult
	module   map[hw.PortID]hw.ModuleInfo
	owner    string // khóa toàn cục (Lock)
	op       string // thao tác phần cứng đang chạy: "trial", "learning", "selftest", "speed"
	cur      *curTrial
	ptb      map[hw.PortID]bool // PTB thấy từ lúc bắt đầu learning/trial
	nbChange bool

	regMu sync.Mutex // tuần tự các chuỗi thanh ghi snapshot/clear/start

	stop   chan struct{}
	closed sync.Once
	wg     sync.WaitGroup
}

type curTrial struct {
	learning bool
	id       uint8
	startTb  uint64
	tx       []hw.PortID
}

// New khởi tạo: kiểm ID, đọc Info, khởi tạo MAC, nạp cấu hình cổng, bật theo dõi.
func New(o Options) (*Device, error) {
	if o.HAL == nil {
		return nil, errors.New("device: thiếu HAL")
	}
	top := o.HAL.Region(hal.BlockRegs)
	if top == nil {
		return nil, errors.New("device: không có khối tp_regs")
	}
	if id := top.Read32(regs.GId); id != regs.IdValue {
		return nil, fmt.Errorf("device: ID = %#x, cần %#x (sai địa chỉ tp_regs hoặc bitstream?)", id, regs.IdValue)
	}
	clk := o.Clock
	if clk == nil {
		clk = clock.Real{}
	}
	d := &Device{
		hal: o.HAL, top: top, clk: clk, sp: o.SlowPath, hub: newEventHub(),
		macs: map[hw.PortID]*macdrv.Driver{}, cfg: map[hw.PortID]port.Config{},
		setting: map[hw.PortID]hw.SpeedSetting{}, source: map[hw.PortID]hw.SpeedSource{},
		nh: map[hw.PortID]map[int]hw.NextHop{}, resolved: map[hw.PortID]map[int]slowpath.ResolveResult{},
		module: map[hw.PortID]hw.ModuleInfo{}, ptb: map[hw.PortID]bool{}, stop: make(chan struct{}),
	}
	d.info = readInfo(top, o.Simulated)
	if d.info.TbFreqHz == 0 {
		return nil, errors.New("device: TB_FREQ_HZ = 0")
	}
	d.ctrl = &trial.Controller{HAL: o.HAL, Clock: clk, TbFreqHz: d.info.TbFreqHz}
	d.pm = &portmode.Manager{Top: top, Variant: d.info.Variant, Clock: clk, IO: o.ModuleIO}
	st := o.State
	if st == nil {
		st = &State{}
	}
	for _, p := range hw.Ports {
		d.macs[p] = macdrv.New(d.info.Variant, o.HAL.Region(hal.MACBlock(int(p))), p)
		if d.macs[p].Bus != nil {
			_ = d.macs[p].Init()
		}
		d.nh[p] = map[int]hw.NextHop{}
		d.resolved[p] = map[int]slowpath.ResolveResult{}
		d.setting[p] = hw.SpeedAuto
		d.source[p] = hw.SpeedSourceProbe
		if d.info.Variant == hw.Variant40G {
			d.setting[p], d.source[p] = hw.SpeedSet40G, hw.SpeedSourceFixed
		}
		c := port.Config{MAC: port.DefaultMAC(int(p))}
		if ps, ok := st.Ports[p.String()]; ok {
			pc, err := ps.toConfig()
			if err != nil {
				return nil, fmt.Errorf("device: cấu hình lưu của %s: %w", p, err)
			}
			c = pc
			if ps.Speed != "" {
				d.setting[p] = hw.SpeedSetting(ps.Speed)
			}
		}
		d.cfg[p] = c.Normalize()
		d.module[p] = d.readModule(p)
	}
	d.writeStatic()
	if d.sp != nil {
		for _, p := range hw.Ports {
			if err := d.sp.Configure(p, d.cfg[p], d.cfg[other(p)]); err != nil {
				return nil, fmt.Errorf("device: slow path %s: %w", p, err)
			}
		}
		ch, cancel := d.sp.Subscribe()
		d.spSub = cancel
		d.wg.Add(1)
		go d.slowEvents(ch)
	}
	if !o.NoMonitor {
		d.wg.Add(1)
		go d.monitor(d.linkSnapshot())
	}
	return d, nil
}

// Close dừng goroutine (không đóng HAL/slow path của người gọi).
func (d *Device) Close() error {
	d.closed.Do(func() {
		close(d.stop)
		if d.spSub != nil {
			d.spSub()
		}
	})
	d.wg.Wait()
	return nil
}

func other(p hw.PortID) hw.PortID {
	if p == hw.P1 {
		return hw.P2
	}
	return hw.P1
}

func validPort(p hw.PortID) error {
	if p != hw.P1 && p != hw.P2 {
		return fmt.Errorf("%w: %d", hw.ErrInvalidPort, p)
	}
	return nil
}

func readInfo(top hal.Region, simulated bool) hw.Info {
	caps := top.Read32(regs.GCaps)
	ver := top.Read32(regs.GVersion)
	v := hw.Variant10G
	if top.Read32(regs.GVariant)&0xFF == 2 {
		v = hw.Variant40G
	}
	return hw.Info{
		Variant:       v,
		DatapathBytes: int(hal.Field(caps, regs.GCapsDwShift, regs.GCapsDwMask)),
		TbFreqHz:      uint64(top.Read32(regs.GTbFreqHz)),
		BuildID:       top.Read32(regs.GBuildId),
		HwVersion: fmt.Sprintf("%d.%d.%d", hal.Field(ver, regs.GVersionMajorShift, regs.GVersionMajorMask),
			hal.Field(ver, regs.GVersionMinorShift, regs.GVersionMinorMask),
			hal.Field(ver, regs.GVersionPatchShift, regs.GVersionPatchMask)),
		RegsContract:  regs.ContractVersion,
		NPorts:        int(hal.Field(caps, regs.GCapsNportShift, regs.GCapsNportMask)),
		HistBins:      int(hal.Field(caps, regs.GCapsHistBinsShift, regs.GCapsHistBinsMask)),
		SeqWindow:     int(hal.Field(caps, regs.GCapsSeqWindowShift, regs.GCapsSeqWindowMask)),
		HasRFC2544:    hal.Bit(caps, regs.GCapsRfc2544Shift),
		HasModeSwitch: hal.Bit(caps, regs.GCapsModeSwitchShift),
		Simulated:     simulated,
	}
}

// writeStatic ghi cấu hình tĩnh hai cổng (gọi khi rảnh; d.mu không cần giữ vì chỉ đọc cfg đã chốt).
func (d *Device) writeStatic() {
	d.mu.Lock()
	cfg := map[hw.PortID]port.Config{hw.P1: d.cfg[hw.P1], hw.P2: d.cfg[hw.P2]}
	d.mu.Unlock()
	d.regMu.Lock()
	defer d.regMu.Unlock()
	for _, p := range hw.Ports {
		r := port.Regs(d.top, int(p))
		port.WriteStatic(r, cfg[p], cfg[other(p)])
		r.Write32(regs.PHistShift, DefaultHistShift)
	}
}

// DefaultHistShift: bin 2^3 tick (51,2 ns ở 156,25 MHz), HIST_OFFSET = 0.
const DefaultHistShift = 3

func (d *Device) readModule(p hw.PortID) hw.ModuleInfo {
	st := port.ReadStatus(port.Regs(d.top, int(p)))
	mi := hw.ModuleInfo{PinsWired: st.ModInfoValid, Present: st.ModPresent, LOS: st.ModLOS}
	if st.ModInfoValid && !st.ModPresent {
		return mi
	}
	if md, err := d.pm.ReadModule(p); err == nil {
		mi.EEPROMValid = true
		mi.Present = true
		mi.Vendor, mi.Part, mi.Serial, mi.NominalMbps = md.Vendor, md.Part, md.Serial, md.NominalMbps
	}
	return mi
}

// ---- C6 ----

// Info cài đặt hw.HW.
func (d *Device) Info() hw.Info { return d.info }

// PortState cài đặt hw.HW.
func (d *Device) PortState(p hw.PortID) (hw.PortState, error) {
	if err := validPort(p); err != nil {
		return hw.PortState{}, err
	}
	st := port.ReadStatus(port.Regs(d.top, int(p)))
	d.mu.Lock()
	defer d.mu.Unlock()
	mod := d.module[p]
	mod.PinsWired, mod.LOS = st.ModInfoValid, st.ModLOS
	if st.ModInfoValid {
		mod.Present = st.ModPresent
	}
	return hw.PortState{
		Port: p, LinkUp: st.LinkUp, BlockLock: st.BlockLock,
		Speed: portmode.SpeedOf(st.SpeedAct), SpeedSetting: d.setting[p], SpeedSource: d.source[p],
		SpeedChanges: st.SpeedChanges, LineRateMbps: st.LineRateMbps, PortClkHz: st.PortClkHz,
		TxClkMeasHz: st.TxClkMeasHz, RxClkMeasHz: st.RxClkMeasHz, Module: mod,
		MAC: append(net.HardwareAddr(nil), d.cfg[p].MAC...), NextHopV4: d.nh[p][4], NextHopV6: d.nh[p][6],
	}, nil
}

// Lock cài đặt hw.HW.
func (d *Device) Lock(owner string) (func(), error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.owner != "" || d.op == "selftest" || d.op == "speed" {
		return nil, fmt.Errorf("%w: đang giữ bởi %q %s", hw.ErrBusy, d.owner, d.op)
	}
	if owner == "" {
		owner = "?"
	}
	d.owner = owner
	var once sync.Once
	return func() {
		once.Do(func() {
			d.mu.Lock()
			if d.owner == owner {
				d.owner = ""
			}
			d.mu.Unlock()
		})
	}, nil
}

// beginOp đánh dấu thao tác phần cứng; needFree = true thì cũng từ chối khi có người giữ khóa toàn cục.
func (d *Device) beginOp(op string, needFree bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.op != "" {
		return fmt.Errorf("%w: đang %s", hw.ErrBusy, d.op)
	}
	if needFree && d.owner != "" {
		return fmt.Errorf("%w: đang chạy %q", hw.ErrBusy, d.owner)
	}
	d.op = op
	return nil
}

func (d *Device) endOp() {
	d.mu.Lock()
	d.op = ""
	d.cur = nil
	d.mu.Unlock()
}

// Busy cho biết có khóa toàn cục hoặc thao tác phần cứng đang chạy.
func (d *Device) Busy() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.owner != "" || d.op != ""
}

func (d *Device) checkSpec(s hw.TrialSpec) error {
	bad := func(f string, a ...any) error { return fmt.Errorf("%w: %s", hw.ErrInvalidSpec, fmt.Sprintf(f, a...)) }
	if s.IPVersion != 4 && s.IPVersion != 6 {
		return bad("ip_version %d", s.IPVersion)
	}
	min := regs.IpSizeMinV4
	if s.IPVersion == 6 {
		min = regs.IpSizeMinV6
	}
	if s.IPSize < min || s.IPSize > regs.IpSizeMax {
		return bad("ip_size %d ngoài [%d, %d]", s.IPSize, min, regs.IpSizeMax)
	}
	if len(s.TxPorts) == 0 {
		return bad("không có cổng phát")
	}
	for _, p := range s.TxPorts {
		if err := validPort(p); err != nil {
			return err
		}
		if r := s.RateFor(p); !(r > 0 && r <= 100) {
			return bad("rate_pct %v của %s ngoài (0, 100]", r, p)
		}
	}
	if s.Phase2 > 0 && !(s.Rate2Pct > 0 && s.Rate2Pct <= 100) {
		return bad("rate2_pct %v", s.Rate2Pct)
	}
	if s.Duration <= 0 {
		return bad("duration %v", s.Duration)
	}
	if s.BurstN > 0 && s.BurstPeriod <= 0 {
		return bad("burst_period %v", s.BurstPeriod)
	}
	return nil
}

// PrepareTrial cài đặt hw.HW (docs/05 §3 bước 1–2).
func (d *Device) PrepareTrial(s hw.TrialSpec) error {
	if err := d.checkSpec(s); err != nil {
		return err
	}
	if err := d.beginOp("prepare", false); err != nil {
		return err
	}
	defer d.endOp()
	st := map[hw.PortID]port.Status{}
	for _, p := range hw.Ports {
		st[p] = port.ReadStatus(port.Regs(d.top, int(p)))
		if !st[p].LinkUp {
			return fmt.Errorf("%w: %s", hw.ErrLinkDown, p)
		}
	}
	if st[hw.P1].LineRateMbps != st[hw.P2].LineRateMbps || st[hw.P1].SpeedAct != st[hw.P2].SpeedAct {
		return fmt.Errorf("%w: hai cổng khác tốc độ (%d / %d Mb/s)", hw.ErrInvalidSpec,
			st[hw.P1].LineRateMbps, st[hw.P2].LineRateMbps)
	}
	d.mu.Lock()
	cfg := map[hw.PortID]port.Config{hw.P1: d.cfg[hw.P1], hw.P2: d.cfg[hw.P2]}
	nh := map[hw.PortID]hw.NextHop{hw.P1: d.nh[hw.P1][s.IPVersion], hw.P2: d.nh[hw.P2][s.IPVersion]}
	d.mu.Unlock()
	for _, p := range s.TxPorts {
		if !nh[p].Applied() {
			return fmt.Errorf("%w: %s IPv%d", hw.ErrNoNextHop, p, s.IPVersion)
		}
		own, peer := cfg[p], cfg[other(p)]
		if s.IPVersion == 4 && (!own.IPv4.IsValid() || !peer.IPv4.IsValid()) {
			return fmt.Errorf("%w: %s hoặc cổng kia chưa có IPv4", hw.ErrInvalidSpec, p)
		}
		if s.IPVersion == 6 && (!own.IPv6.IsValid() || !peer.IPv6.IsValid()) {
			return fmt.Errorf("%w: %s hoặc cổng kia chưa có IPv6", hw.ErrInvalidSpec, p)
		}
	}
	tb := d.info.TbFreqHz
	d.regMu.Lock()
	defer d.regMu.Unlock()
	for _, p := range hw.Ports {
		r := port.Regs(d.top, int(p))
		c := cfg[p].Normalize()
		port.ClearCfgErr(r)
		port.WriteStatic(r, c, cfg[other(p)])
		port.SetCtrl(r, true, s.IPVersion)
		r.Write32(regs.PIpSize, uint32(s.IPSize))
		if s.IPVersion == 4 {
			r.Write32(regs.PIpv4HdrCsum, uint32(port.IPv4HdrCsum(s.IPSize, c.TOS, c.TTL, c.IPv4.Addr(),
				cfg[other(p)].IPv4.Addr())))
		}
		if nh[p].Applied() {
			port.WriteDstMAC(r, nh[p].MAC)
		}
		rate := s.RateFor(p)
		if !s.Transmits(p) {
			rate = s.RatePct
			if rate <= 0 || rate > 100 {
				rate = 100
			}
		}
		inc, err := port.Inc(rate, st[p].LineRateMbps, st[p].PortClkHz)
		if err != nil {
			return fmt.Errorf("%w: %v", hw.ErrInvalidSpec, err)
		}
		port.WriteRate(r, inc, false)
		inc2 := inc
		if s.Phase2 > 0 {
			if inc2, err = port.Inc(s.Rate2Pct, st[p].LineRateMbps, st[p].PortClkHz); err != nil {
				return fmt.Errorf("%w: %v", hw.ErrInvalidSpec, err)
			}
		}
		port.WriteRate(r, inc2, true)
		hal.Write64(r, regs.PPktLimit, s.PktLimit)
		r.Write32(regs.PBurstN, s.BurstN)
		r.Write32(regs.PBurstPeriod, uint32(min64(trial.Ticks(s.BurstPeriod, tb), 0xFFFFFFFF)))
		r.Write32(regs.PBcastN, s.BcastN)
		r.Write32(regs.PSeqStart, s.SeqStart)
		var injCtrl uint32
		var n [4]uint32
		if s.Inject != nil {
			n = [4]uint32{s.Inject.DropN, s.Inject.DupN, s.Inject.ReorderN, s.Inject.CorruptN}
			injCtrl = 1 << 31
			for i, v := range n {
				if v > 0 {
					injCtrl |= 1 << i
				}
			}
		}
		r.Write32(regs.PInjDropN, n[0])
		r.Write32(regs.PInjDupN, n[1])
		r.Write32(regs.PInjReorderN, n[2])
		r.Write32(regs.PInjCorruptN, n[3])
		r.Write32(regs.PInjCtrl, injCtrl)
		if port.ReadStatus(r).CfgErr {
			return fmt.Errorf("%w: %s CFG_ERR sau khi nạp cấu hình", hw.ErrRejected, p)
		}
	}
	return nil
}

func min64(a, b uint64) uint64 {
	if a < b {
		return a
	}
	return b
}

// RunLearning cài đặt hw.HW (docs/05 §3 bước 3–4).
func (d *Device) RunLearning(ctx context.Context, s hw.TrialSpec) (hw.LearnResult, error) {
	if err := d.checkSpec(s); err != nil {
		return hw.LearnResult{}, err
	}
	if err := d.beginOp("learning", false); err != nil {
		return hw.LearnResult{}, err
	}
	defer d.endOp()
	d.mu.Lock()
	d.ptb = map[hw.PortID]bool{}
	d.mu.Unlock()
	res := hw.LearnResult{LearnTx: map[hw.PortID]uint64{}, LearnRx: map[hw.PortID]uint64{}, PTBSeen: map[hw.PortID]bool{}}
	before, err := d.snapshotAll(ctx)
	if err != nil {
		return res, err
	}
	d.regMu.Lock()
	start, err := d.ctrl.Start(ctx, trial.StartParams{TxPorts: s.TxPorts, Learn: true,
		Duration: trial.Ticks(LearnDuration, d.info.TbFreqHz)})
	d.regMu.Unlock()
	if err != nil {
		return res, err
	}
	d.setCur(&curTrial{learning: true, startTb: start, tx: s.TxPorts})
	if _, err := d.ctrl.WaitDone(ctx, LearnDuration+DoneSlack); err != nil {
		if ctx.Err() != nil {
			d.ctrl.Stop()
		}
		return res, err
	}
	if err := d.clk.Sleep(ctx, LearnSettle); err != nil {
		return res, err
	}
	after, err := d.snapshotAll(ctx)
	if err != nil {
		return res, err
	}
	for _, p := range hw.Ports {
		res.LearnTx[p] = after[p].Tx.LearnTx - before[p].Tx.LearnTx
		res.LearnRx[p] = after[p].Rx.LearnRx - before[p].Rx.LearnRx
	}
	d.mu.Lock()
	for p, v := range d.ptb {
		res.PTBSeen[p] = v
	}
	d.mu.Unlock()
	return res, nil
}

func (d *Device) setCur(c *curTrial) {
	d.mu.Lock()
	d.cur = c
	d.mu.Unlock()
}

func (d *Device) snapshotAll(ctx context.Context) (map[hw.PortID]hw.PortCounters, error) {
	d.regMu.Lock()
	defer d.regMu.Unlock()
	if err := d.ctrl.Snapshot(ctx, hw.Ports); err != nil {
		return nil, err
	}
	out := map[hw.PortID]hw.PortCounters{}
	for _, p := range hw.Ports {
		out[p] = d.ctrl.ReadCounters(p)
	}
	return out, nil
}

// RunTrial cài đặt hw.HW (docs/05 §3 bước 6–9).
// WarnGenUnderrun là cảnh báo khi PORT_STATUS.GEN_UNDERRUN = 1 sau lần thử (ADR-017): generator không kịp cấp khung
// cho MAC, tốc độ phát thật thấp hơn tốc độ đặt nên số đo tốc độ của lần thử này không tin được.
const WarnGenUnderrun = "generator thiếu khung khi MAC sẵn sàng (GEN_UNDERRUN), tốc độ phát thật thấp hơn đặt, số đo không tin được"

func (d *Device) RunTrial(ctx context.Context, s hw.TrialSpec) (hw.TrialCounters, error) {
	tc := hw.TrialCounters{Ports: map[hw.PortID]hw.PortCounters{}, LinkUpAtEnd: map[hw.PortID]bool{},
		SpeedChanges: map[hw.PortID]uint16{}}
	if err := d.checkSpec(s); err != nil {
		return tc, err
	}
	if err := d.beginOp("trial", false); err != nil {
		return tc, err
	}
	defer d.endOp()
	d.mu.Lock()
	d.nbChange = false
	d.ptb = map[hw.PortID]bool{}
	d.mu.Unlock()

	tb := d.info.TbFreqHz
	d.regMu.Lock()
	for _, p := range hw.Ports {
		port.ClearGenUnderrun(port.Regs(d.top, int(p)))
	}
	if err := d.ctrl.Clear(ctx, hw.Ports); err != nil {
		d.regMu.Unlock()
		return tc, err
	}
	tc.TrialID = d.ctrl.NextTrialID()
	start, err := d.ctrl.Start(ctx, trial.StartParams{TxPorts: s.TxPorts, Duration: trial.Ticks(s.Duration, tb),
		Phase2: trial.Ticks(s.Phase2, tb), TrialID: tc.TrialID})
	d.regMu.Unlock()
	if err != nil {
		return tc, err
	}
	tc.StartTb = start
	d.setCur(&curTrial{id: tc.TrialID, startTb: start, tx: s.TxPorts})

	var runErr error
	if _, err := d.ctrl.WaitDone(ctx, s.Duration+DoneSlack); err != nil {
		if ctx.Err() != nil {
			// Hủy: STOP, chờ dừng, rồi snapshot lần thử dở.
			tc.Aborted = true
			runErr = ctx.Err()
			d.ctrl.Stop()
			_, _ = d.ctrl.WaitDone(context.Background(), time.Second)
		} else {
			return tc, err
		}
	}
	// Drain 2 s + settle (vẫn chờ khi đã hủy để gói đang bay về; hủy lần nữa thì bỏ qua chờ).
	if !tc.Aborted {
		if err := d.clk.Sleep(ctx, Drain+s.Settle); err != nil {
			tc.Aborted, runErr = true, err
		}
	}
	snap, err := d.snapshotAll(context.Background())
	if err != nil {
		return tc, err
	}
	tc.Ports = snap
	tc.SnapTb = d.ctrl.TbNow()
	tc.EndTb = hal.Read64(d.top, regs.GTrialEndTb)
	for _, p := range hw.Ports {
		st := port.ReadStatus(port.Regs(d.top, int(p)))
		tc.LinkUpAtEnd[p] = st.LinkUp
		tc.SpeedChanges[p] = st.SpeedChanges
		if !st.LinkUp {
			tc.Warnings = append(tc.Warnings, fmt.Sprintf("%s link down lúc kết thúc", p))
		}
		if st.GenUnderrun {
			tc.Warnings = append(tc.Warnings, fmt.Sprintf("%s: %s", p, WarnGenUnderrun))
		}
		rx := snap[p].Rx
		if rx.RxPkts > 0 && tc.SnapTb > rx.RxLastTb && tc.SnapTb-rx.RxLastTb < tb/10 {
			tc.Warnings = append(tc.Warnings, fmt.Sprintf("%s: gói cuối tới < 100 ms trước snapshot, có thể còn gói đang tới", p))
		}
	}
	d.mu.Lock()
	tc.NeighborChanged = d.nbChange
	d.mu.Unlock()
	return tc, runErr
}

// Progress cài đặt hw.HW.
func (d *Device) Progress() hw.TrialProgress {
	d.mu.Lock()
	cur := d.cur
	d.mu.Unlock()
	if cur == nil {
		return hw.TrialProgress{}
	}
	pr := hw.TrialProgress{Running: true, Learning: cur.learning, TrialID: cur.id,
		TxPkts: map[hw.PortID]uint64{}, RxPkts: map[hw.PortID]uint64{}}
	if !d.regMu.TryLock() {
		return pr
	}
	defer d.regMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := d.ctrl.Snapshot(ctx, hw.Ports); err != nil {
		return pr
	}
	now := d.ctrl.TbNow()
	if now > cur.startTb {
		pr.ElapsedTb = now - cur.startTb
	}
	for _, p := range hw.Ports {
		c := d.ctrl.ReadCounters(p)
		pr.TxPkts[p] = c.Tx.TxPkts
		pr.RxPkts[p] = c.Rx.RxPkts
		if cur.learning {
			pr.TxPkts[p], pr.RxPkts[p] = c.Tx.LearnTx, c.Rx.LearnRx
		}
	}
	return pr
}

// Events cài đặt hw.HW.
func (d *Device) Events() (<-chan hw.Event, func()) { return d.hub.subscribe() }

// SetSpeed cài đặt hw.HW: chỉ khi rảnh (không ai giữ khóa, không thao tác nào chạy).
func (d *Device) SetSpeed(ctx context.Context, p hw.PortID, s hw.SpeedSetting) error {
	_, err := d.SetSpeedResult(ctx, p, s)
	return err
}

// SetSpeedResult như SetSpeed, trả thêm kết quả của portmode.
func (d *Device) SetSpeedResult(ctx context.Context, p hw.PortID, s hw.SpeedSetting) (portmode.Result, error) {
	if err := validPort(p); err != nil {
		return portmode.Result{}, err
	}
	switch s {
	case hw.SpeedAuto, hw.SpeedSet10G, hw.SpeedSet1G, hw.SpeedSet40G:
	default:
		return portmode.Result{}, fmt.Errorf("%w: mode %q", hw.ErrUnsupported, s)
	}
	if err := d.beginOp("speed", true); err != nil {
		return portmode.Result{}, err
	}
	defer d.endOp()
	d.regMu.Lock()
	res, err := d.pm.Set(ctx, p, s)
	d.regMu.Unlock()
	if err != nil && errors.Is(err, hw.ErrUnsupported) {
		return res, err
	}
	d.mu.Lock()
	d.setting[p] = s
	if d.info.Variant == hw.Variant40G {
		d.setting[p] = hw.SpeedSet40G
	}
	d.source[p] = res.Source
	d.mu.Unlock()
	d.hub.publish(hw.Event{Type: hw.EventSpeedChange, Port: p, Time: time.Now(),
		Detail: map[string]any{"speed": string(res.Speed), "source": string(res.Source), "setting": string(s),
			"link": linkStr(res.LinkUp)}})
	return res, err
}

func linkStr(up bool) string {
	if up {
		return "up"
	}
	return "down"
}

// ---- theo dõi ----

type linkSnap struct {
	link    bool
	changes uint16
	present bool
}

// linkSnapshot chụp trạng thái ban đầu (đồng bộ, trước khi goroutine chạy, để không lỡ thay đổi đầu tiên).
func (d *Device) linkSnapshot() map[hw.PortID]linkSnap {
	last := map[hw.PortID]linkSnap{}
	for _, p := range hw.Ports {
		st := port.ReadStatus(port.Regs(d.top, int(p)))
		last[p] = linkSnap{st.LinkUp, st.SpeedChanges, st.ModPresent}
	}
	return last
}

func (d *Device) monitor(last map[hw.PortID]linkSnap) {
	defer d.wg.Done()
	t := time.NewTicker(monitorEvery)
	defer t.Stop()
	for {
		select {
		case <-d.stop:
			return
		case <-t.C:
		}
		for _, p := range hw.Ports {
			st := port.ReadStatus(port.Regs(d.top, int(p)))
			old := last[p]
			now := linkSnap{st.LinkUp, st.SpeedChanges, st.ModPresent}
			if now.link != old.link {
				d.hub.publish(hw.Event{Type: hw.EventLinkChange, Port: p, Time: time.Now(),
					Detail: map[string]any{"link": linkStr(now.link)}})
			}
			if now.changes != old.changes {
				d.hub.publish(hw.Event{Type: hw.EventSpeedChange, Port: p, Time: time.Now(),
					Detail: map[string]any{"speed": string(portmode.SpeedOf(st.SpeedAct)), "changes": int(now.changes)}})
			}
			if st.ModInfoValid && now.present != old.present {
				mi := d.readModule(p)
				d.mu.Lock()
				d.module[p] = mi
				d.mu.Unlock()
				d.hub.publish(hw.Event{Type: hw.EventModuleChange, Port: p, Time: time.Now(),
					Detail: map[string]any{"present": mi.Present, "vendor": mi.Vendor, "part": mi.Part}})
			}
			last[p] = now
		}
	}
}

func (d *Device) slowEvents(ch <-chan slowpath.Event) {
	defer d.wg.Done()
	for {
		select {
		case <-d.stop:
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			switch e.Type {
			case slowpath.EventPTB:
				d.mu.Lock()
				d.ptb[e.Port] = true
				d.mu.Unlock()
				d.hub.publish(hw.Event{Type: hw.EventICMPPTB, Port: e.Port, Time: e.Time,
					Detail: map[string]any{"ip_version": e.IPVersion, "mtu": e.MTU, "dst": addrStr(e.IP)}})
			case slowpath.EventNeighbor:
				d.mu.Lock()
				applied := d.nh[e.Port][e.IPVersion]
				target, _ := slowpath.NextHopTarget(d.cfg[e.Port], d.cfg[other(e.Port)], e.IPVersion)
				changed := applied.Applied() && target == e.IP && e.MAC.String() != applied.MAC.String()
				if changed && d.cur != nil && !d.cur.learning {
					for _, q := range d.cur.tx {
						if q == e.Port {
							d.nbChange = true
						}
					}
				}
				d.mu.Unlock()
				mac := ""
				if e.MAC != nil {
					mac = e.MAC.String()
				}
				d.hub.publish(hw.Event{Type: hw.EventNeighborChange, Port: e.Port, Time: e.Time,
					Detail: map[string]any{"ip_version": e.IPVersion, "ip": addrStr(e.IP), "mac": mac,
						"applied_differs": changed}})
			}
		}
	}
}

func addrStr(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

var _ hw.HW = (*Device)(nil)
