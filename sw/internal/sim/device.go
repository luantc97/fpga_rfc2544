// Package sim là phần cứng mô phỏng ở mức thanh ghi: cài đặt hal.HAL với bản đồ thanh ghi C2 (trial engine, cổng,
// snapshot/clear, đổi mode, module quang) và mô hình DUT (dut.go). Lớp điều khiển thật (trial, port, portmode, device)
// chạy nguyên vẹn trên nó, nên `tputd -sim` đi cùng đường mã với phần cứng thật; chỉ HAL khác.
//
// Thời gian: dùng clock.Scaled (mặc định nhanh 1000 lần) để trial 30 s chạy ~30 ms.
//
// Giả định chỉ của mô phỏng (không phải spec): mode 1G có PORT_CLK_HZ = 125 MHz (Q-02 chưa trả lời); slow path không
// qua FIFO mà qua sim.SlowPath; shaper không mô phỏng theo chu kỳ (tốc độ = inc × PORT_CLK_HZ / wire, đúng trung bình).
package sim

import (
	"context"
	"fmt"
	"math"
	"net"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/clock"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/macdrv"
	"github.com/luantc97/fpga_rfc2544/sw/internal/portmode"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

// Module là module quang mô phỏng ở một cổng.
type Module struct {
	Absent   bool
	Speeds   []hw.Speed // tốc độ link lên được; rỗng = theo bản (10G: 10g; 40G: 40g)
	NoEEPROM bool       // EEPROM không đọc được
	Vendor   string
	Part     string
	Serial   string
}

func (m Module) supports(s hw.Speed, v hw.Variant) bool {
	if m.Absent {
		return false
	}
	sp := m.Speeds
	if len(sp) == 0 {
		if v == hw.Variant40G {
			sp = []hw.Speed{hw.Speed40G}
		} else {
			sp = []hw.Speed{hw.Speed10G}
		}
	}
	for _, x := range sp {
		if x == s {
			return true
		}
	}
	return false
}

// Options cấu hình thiết bị mô phỏng.
type Options struct {
	Variant           hw.Variant // mặc định 10g
	TbFreqHz          uint32     // mặc định 156,25 MHz
	TimeScale         float64    // mặc định 1000
	Clock             clock.Clock
	BuildID           uint32
	HwVersion         uint32  // [23:16].[15:8].[7:0], mặc định 1.0.0
	ClockPPM          float64 // lệch clock đo được so với danh định (mặc định 0,8 ppm)
	PinsWired         *bool   // MOD_INFO_VALID; mặc định true
	Modules           map[hw.PortID]Module
	CableDown         map[hw.PortID]bool // rút cáp
	DUT               map[Direction]DUT  // mặc định DUT lý tưởng: 100 %, đệm 1000 khung, 2 µs
	DUTMAC            map[hw.PortID]net.HardwareAddr
	LinkDropOnReset   bool               // khi DUTReset: link hai cổng rớt trong lúc reset (mặc định false)
	LinkTrain         time.Duration      // thời gian link lên lại sau đổi mode / reset datapath (mặc định 300 ms)
	LoopbackLatencyNs float64            // độ trễ khi loopback PMA (mặc định 400 ns)
	GenUnderrun       map[hw.PortID]bool // giả lỗi: generator cổng này thiếu khung ở mọi lần thử phát (PORT_STATUS.GEN_UNDERRUN)
}

// Direction là chiều p_from → p_to qua DUT.
type Direction struct{ From, To hw.PortID }

var (
	P1toP2 = Direction{hw.P1, hw.P2}
	P2toP1 = Direction{hw.P2, hw.P1}
)

// DefaultDUT là DUT mặc định.
var DefaultDUT = DUT{CapacityPct: 100, BufferFrames: 1000, LatencyNs: 2000, ForwardBroadcast: true}

// Device là phần cứng mô phỏng.
type Device struct {
	opts  Options
	clk   clock.Clock
	epoch time.Time

	mu      sync.Mutex
	glob    map[uint32]uint32
	tbHi    uint32 // _HI đã chốt khi đọc TB_NOW_LO
	ports   [3]*simPort
	run     *trialRun // trial hiện tại / gần nhất
	irqCh   chan struct{}
	outages []absInterval // DUT reset (giây theo đồng hồ sim)
	ptbHook func(p hw.PortID, mtu int)
	regs    *regRegion
	macs    [3]*hal.MemRegion
}

type absInterval struct{ a, b float64 }

type simPort struct {
	id           hw.PortID
	cfg          map[uint32]uint32
	cfgErr       bool
	genUnderrun  bool // PORT_STATUS.GEN_UNDERRUN (dính, W1C)
	speedAct     uint32
	speedChanges uint16
	linkAfter    float64 // giây sim: link chỉ lên sau thời điểm này
	base         hw.PortCounters
	shadow       map[uint32]uint32
	snapCount    uint16
	snapDone     bool
	clearDone    bool
}

// New tạo thiết bị mô phỏng.
func New(o Options) *Device {
	if o.Variant == "" {
		o.Variant = hw.Variant10G
	}
	if o.TbFreqHz == 0 {
		o.TbFreqHz = 156_250_000
	}
	if o.TimeScale == 0 {
		o.TimeScale = 1000
	}
	if o.Clock == nil {
		o.Clock = clock.NewScaled(o.TimeScale)
	}
	if o.BuildID == 0 {
		o.BuildID = 1796000000
	}
	if o.HwVersion == 0 {
		o.HwVersion = 1 << 16
	}
	if o.ClockPPM == 0 {
		o.ClockPPM = 0.8
	}
	if o.PinsWired == nil {
		t := true
		o.PinsWired = &t
	}
	if o.LinkTrain == 0 {
		o.LinkTrain = 300 * time.Millisecond
	}
	if o.LoopbackLatencyNs == 0 {
		o.LoopbackLatencyNs = 400
	}
	if o.DUT == nil {
		o.DUT = map[Direction]DUT{P1toP2: DefaultDUT, P2toP1: DefaultDUT}
	}
	if o.DUTMAC == nil {
		o.DUTMAC = map[hw.PortID]net.HardwareAddr{
			hw.P1: {0x02, 0xdd, 0, 0, 0, 1}, hw.P2: {0x02, 0xdd, 0, 0, 0, 2},
		}
	}
	d := &Device{opts: o, clk: o.Clock, epoch: o.Clock.Now(), glob: map[uint32]uint32{}, irqCh: make(chan struct{})}
	tb := float64(o.TbFreqHz)
	d.glob[regs.GTrialId] = 1
	d.glob[regs.GTrialLead] = uint32(math.Ceil(tb * 1e-6))
	d.glob[regs.GLearnInterval] = o.TbFreqHz / 1000
	for _, p := range hw.Ports {
		sp := &simPort{id: p, cfg: map[uint32]uint32{}, shadow: map[uint32]uint32{}}
		sp.cfg[regs.PIpSize] = 64
		sp.cfg[regs.PUdpPorts] = 50001<<16 | 50000
		sp.cfg[regs.PTosTtl] = 64
		sp.cfg[regs.PPortCtrl] = 1 << regs.PPortCtrlUdpCsumV4Shift
		if o.Variant == hw.Variant40G {
			sp.cfg[regs.PPortSpeedReq] = 2
			sp.speedAct = 2
		} else {
			sp.cfg[regs.PPortSpeedReq] = 1
			sp.speedAct = 1
		}
		sp.base = zeroCounters()
		d.ports[p] = sp
		d.macs[p] = hal.NewMemRegion()
	}
	d.regs = &regRegion{d}
	return d
}

// Clock trả đồng hồ của thiết bị (lớp điều khiển phải dùng cùng đồng hồ).
func (d *Device) Clock() clock.Clock { return d.clk }

// Options trả cấu hình (đã điền mặc định).
func (d *Device) Options() Options { return d.opts }

// now trả số giây sim từ lúc tạo.
func (d *Device) now() float64 { return d.clk.Now().Sub(d.epoch).Seconds() }

func (d *Device) tbAt(s float64) uint64 { return uint64(math.Round(s * float64(d.opts.TbFreqHz))) }

// ---- hal.HAL ----

// Region trả khối thanh ghi. FIFO slow path không mô phỏng (nil): slow path mô phỏng dùng sim.SlowPath.
func (d *Device) Region(b hal.Block) hal.Region {
	switch b {
	case hal.BlockRegs:
		return d.regs
	case hal.BlockMAC1:
		return d.macs[1]
	case hal.BlockMAC2:
		return d.macs[2]
	}
	return nil
}

// WaitIRQ chờ trial done (khối tp_regs). Khối khác: không có ngắt.
func (d *Device) WaitIRQ(ctx context.Context, b hal.Block) error {
	if b != hal.BlockRegs {
		return fmt.Errorf("sim: khối %s không có ngắt", b)
	}
	d.mu.Lock()
	ch := d.irqCh
	d.mu.Unlock()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *Device) Close() error { return nil }

// SetPTBHook đặt hàm gọi khi DUT gửi ICMP PTB về cổng phát (sim.SlowPath dùng).
func (d *Device) SetPTBHook(f func(p hw.PortID, mtu int)) {
	d.mu.Lock()
	d.ptbHook = f
	d.mu.Unlock()
}

// SetDUT đổi mô hình DUT một chiều (áp dụng từ trial kế tiếp).
func (d *Device) SetDUT(dir Direction, m DUT) {
	d.mu.Lock()
	d.opts.DUT[dir] = m
	d.mu.Unlock()
}

// SetModule thay module ở cổng p (giả lập cắm/rút).
func (d *Device) SetModule(p hw.PortID, m Module) {
	d.mu.Lock()
	if d.opts.Modules == nil {
		d.opts.Modules = map[hw.PortID]Module{}
	}
	d.opts.Modules[p] = m
	d.mu.Unlock()
}

// SetCable cắm (true) / rút (false) cáp ở cổng p.
func (d *Device) SetCable(p hw.PortID, connected bool) {
	d.mu.Lock()
	if d.opts.CableDown == nil {
		d.opts.CableDown = map[hw.PortID]bool{}
	}
	d.opts.CableDown[p] = !connected
	d.mu.Unlock()
}

// DUTReset giả lập DUT reset trong dur (thời gian sim) bắt đầu từ bây giờ: mọi gói tới DUT bị bỏ (bài reset).
func (d *Device) DUTReset(dur time.Duration) {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.now()
	iv := absInterval{now, now + dur.Seconds()}
	d.outages = append(d.outages, iv)
	if r := d.run; r != nil && !r.learn {
		for _, fl := range r.flows {
			fl.f.outages = append(fl.f.outages, interval{iv.a - r.t0, iv.b - r.t0})
		}
	}
}

// MAC trả MAC của DUT phía cổng p (cho sim.SlowPath).
func (d *Device) DUTMAC(p hw.PortID) net.HardwareAddr { return d.opts.DUTMAC[p] }

// ---- trạng thái cổng ----

func (d *Device) module(p hw.PortID) Module {
	if m, ok := d.opts.Modules[p]; ok {
		return m
	}
	if d.opts.Variant == hw.Variant40G {
		return Module{Vendor: "SIM", Part: "SIM-QSFP-40G-SR4", Serial: fmt.Sprintf("SIMQ%04d", p)}
	}
	return Module{Vendor: "SIM", Part: "SIM-SFP-10G-SR", Serial: fmt.Sprintf("SIMS%04d", p)}
}

func speedOf(code uint32) hw.Speed {
	switch code {
	case 0:
		return hw.Speed1G
	case 2:
		return hw.Speed40G
	}
	return hw.Speed10G
}

func (d *Device) lineRate(sp *simPort) (mbps, clkHz uint32) {
	switch sp.speedAct {
	case 0:
		return 1000, 125_000_000
	case 2:
		return 40000, 156_250_000
	}
	return 10000, 156_250_000
}

func (d *Device) linkUp(sp *simPort, t float64) bool {
	if d.opts.CableDown[sp.id] {
		return false
	}
	if t < sp.linkAfter {
		return false
	}
	if !d.module(sp.id).supports(speedOf(sp.speedAct), d.opts.Variant) {
		return false
	}
	if d.opts.LinkDropOnReset {
		for _, o := range d.outages {
			if t >= o.a && t < o.b {
				return false
			}
		}
	}
	return true
}

func (d *Device) loopback(p hw.PortID) bool {
	r := macdrv.For(d.opts.Variant)
	return hal.Bit(d.macs[p].Read32(r.Mode), r.LoopbackBit)
}

func (d *Device) busy(t float64) bool {
	r := d.run
	return r != nil && !r.stopped && t < r.t0+r.tend
}

// ---- thanh ghi ----

type regRegion struct{ d *Device }

func (r *regRegion) Read32(off uint32) uint32 {
	d := r.d
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.now()
	if off >= regs.PortBaseP1 && off < regs.PortBaseP1+2*regs.PortSize {
		p := hw.PortID(1 + (off-regs.PortBaseP1)/regs.PortSize)
		return d.readPort(d.ports[p], off%regs.PortSize, t)
	}
	switch off {
	case regs.GId:
		return regs.IdValue
	case regs.GVersion:
		return d.opts.HwVersion
	case regs.GBuildId:
		return d.opts.BuildID
	case regs.GCaps:
		dw := uint32(8)
		ms := uint32(1)
		if d.opts.Variant == hw.Variant40G {
			dw, ms = 32, 0
		}
		return regs.Nport | regs.HistBins<<4 | regs.SeqWindow<<12 | 1<<20 | ms<<21 | dw<<24
	case regs.GTbFreqHz:
		return d.opts.TbFreqHz
	case regs.GVariant:
		if d.opts.Variant == hw.Variant40G {
			return 2
		}
		return 1
	case regs.GTbNow:
		v := d.tbAt(t)
		d.tbHi = uint32(v >> 32)
		return uint32(v)
	case regs.GTbNow + 4:
		return d.tbHi
	case regs.GTrialCtrl:
		return 0
	case regs.GTrialStatus:
		return d.trialStatus(t)
	case regs.GTrialStartTb, regs.GTrialStartTb + 4, regs.GTrialEndTb, regs.GTrialEndTb + 4:
		var v uint64
		if d.run != nil {
			v = d.run.startTb
			if off >= regs.GTrialEndTb {
				v = d.run.endTb()
				if d.busy(t) {
					v = 0
				}
			}
		}
		if off%8 == 4 {
			return uint32(v >> 32)
		}
		return uint32(v)
	case regs.GIrqStatus:
		v := d.glob[regs.GIrqStatus]
		if d.run != nil && !d.busy(t) && !d.run.irqAcked {
			v |= 1
		}
		return v
	}
	return d.glob[off]
}

func (d *Device) trialStatus(t float64) uint32 {
	r := d.run
	var v uint32
	if r == nil {
		return 0
	}
	if r.rejected {
		return 1 << regs.GTrialStatusRejectedShift
	}
	if d.busy(t) {
		v |= 1 << regs.GTrialStatusBusyShift
	} else {
		v |= 1 << regs.GTrialStatusDoneShift
	}
	if r.stopped {
		v |= 1 << regs.GTrialStatusAbortedShift
	}
	if r.learn {
		v |= 1 << regs.GTrialStatusLearnModeShift
	}
	return v
}

func (r *regRegion) Write32(off uint32, v uint32) {
	d := r.d
	d.mu.Lock()
	defer d.mu.Unlock()
	t := d.now()
	if off >= regs.PortBaseP1 && off < regs.PortBaseP1+2*regs.PortSize {
		p := hw.PortID(1 + (off-regs.PortBaseP1)/regs.PortSize)
		d.writePort(d.ports[p], off%regs.PortSize, v, t)
		return
	}
	switch off {
	case regs.GTrialCtrl:
		if v&(1<<regs.GTrialCtrlStopShift) != 0 {
			d.stop(t)
		}
		if v&(1<<regs.GTrialCtrlStartShift) != 0 {
			d.start(t, v)
		}
	case regs.GTrialId:
		if v&0xFF != 0 {
			d.glob[off] = v & 0xFF
		}
	case regs.GIrqStatus:
		if v&1 != 0 && d.run != nil && !d.busy(t) {
			d.run.irqAcked = true
		}
		d.glob[off] &^= v
	case regs.GTrialDuration, regs.GTrialDuration + 4, regs.GTrialLead, regs.GIrqEnable, regs.GLearnInterval,
		regs.GScratch, regs.GTrialPhase2, regs.GTrialPhase2 + 4:
		d.glob[off] = v
	}
}

// Thanh ghi cấu hình cổng (ghi khi bận → CFG_ERR).
func isPortCfg(off uint32) bool {
	return off < regs.PSnapCtrl && off != regs.PPortStatus && off != regs.PPortSpeedAct &&
		off != regs.PLineRateMbps && off != regs.PPortClkHz && off != regs.PTxClkMeasHz && off != regs.PRxClkMeasHz
}

func (d *Device) writePort(sp *simPort, off, v uint32, t float64) {
	switch {
	case off == regs.PPortStatus:
		if v&(1<<regs.PPortStatusCfgErrShift) != 0 {
			sp.cfgErr = false
		}
		if v&(1<<regs.PPortStatusGenUnderrunShift) != 0 {
			sp.genUnderrun = false
		}
		return
	case off == regs.PSnapCtrl:
		if v&(1<<regs.PSnapCtrlClearShift) != 0 {
			if d.busy(t) {
				sp.cfgErr = true
			} else {
				sp.base = zeroCounters()
				if d.run != nil {
					d.run.cleared[sp.id] = true
				}
				sp.clearDone = true
			}
		}
		if v&(1<<regs.PSnapCtrlSnapshotShift) != 0 {
			encodeShadow(sp.shadow, d.live(sp, t))
			sp.snapCount++
			sp.snapDone = true
		}
		return
	case isPortCfg(off):
		if d.busy(t) {
			sp.cfgErr = true
			return
		}
		switch off {
		case regs.PIpSize:
			if v < regs.IpSizeMinV4 || v > regs.IpSizeMax {
				sp.cfgErr = true
				return
			}
		case regs.PPortSpeedReq:
			v &= 3
			if d.opts.Variant == hw.Variant40G && v != 2 {
				return
			}
			if d.opts.Variant == hw.Variant10G && v > 1 {
				sp.cfgErr = true
				return
			}
			if v != sp.speedAct {
				sp.speedAct = v
				sp.speedChanges++
				sp.linkAfter = t + d.opts.LinkTrain.Seconds()
			}
		}
		sp.cfg[off] = v
	}
}

func (d *Device) readPort(sp *simPort, off uint32, t float64) uint32 {
	switch off {
	case regs.PPortStatus:
		var v uint32
		up := d.linkUp(sp, t)
		m := d.module(sp.id)
		if up {
			v |= 1<<regs.PPortStatusLinkUpShift | 1<<regs.PPortStatusBlockLockShift
		}
		if sp.cfgErr {
			v |= 1 << regs.PPortStatusCfgErrShift
		}
		if d.busy(t) && d.run.transmits(sp.id) {
			v |= 1 << regs.PPortStatusGenActiveShift
		}
		if sp.genUnderrun {
			v |= 1 << regs.PPortStatusGenUnderrunShift
		}
		if *d.opts.PinsWired {
			v |= 1 << regs.PPortStatusModInfoValidShift
			if !m.Absent {
				v |= 1 << regs.PPortStatusModPresentShift
			}
			if !up && !m.Absent {
				v |= 1 << regs.PPortStatusModLosShift
			}
		}
		return v
	case regs.PPortSpeedAct:
		return uint32(sp.speedChanges)<<16 | sp.speedAct
	case regs.PLineRateMbps:
		m, _ := d.lineRate(sp)
		return m
	case regs.PPortClkHz:
		_, c := d.lineRate(sp)
		return c
	case regs.PTxClkMeasHz, regs.PRxClkMeasHz:
		_, c := d.lineRate(sp)
		return uint32(math.Round(float64(c) * (1 + d.opts.ClockPPM*1e-6)))
	case regs.PSnapCtrl:
		return 0
	case regs.PSnapStatus:
		var v uint32
		if sp.snapDone {
			v |= 1
		}
		if sp.clearDone {
			v |= 2
		}
		return v | uint32(sp.snapCount)<<16
	}
	if off >= regs.PTxPkts {
		return sp.shadow[off]
	}
	return sp.cfg[off]
}

// ReadEEPROM cài đặt portmode.ModuleIO cho module mô phỏng.
func (d *Device) ReadEEPROM(p hw.PortID, devAddr uint8, off, n int) ([]byte, error) {
	d.mu.Lock()
	m := d.module(p)
	wired := *d.opts.PinsWired
	d.mu.Unlock()
	if !wired {
		return nil, fmt.Errorf("sim: board không nối I2C module")
	}
	if m.Absent || m.NoEEPROM || devAddr != portmode.EEPROMAddr {
		return nil, fmt.Errorf("sim: I2C %s addr %#x: NACK", p, devAddr)
	}
	var b []byte
	if d.opts.Variant == hw.Variant40G {
		b = portmode.BuildSFF8636(m.Vendor, m.Part, m.Serial)
	} else {
		s := hw.Speed10G
		if len(m.Speeds) > 0 {
			s = m.Speeds[len(m.Speeds)-1]
			for _, x := range m.Speeds {
				if x == hw.Speed10G {
					s = x
				}
			}
		}
		b = portmode.BuildSFF8472(m.Vendor, m.Part, m.Serial, s)
	}
	if off+n > len(b) {
		return nil, fmt.Errorf("sim: EEPROM đọc quá %d byte", len(b))
	}
	return append([]byte(nil), b[off:off+n]...), nil
}
