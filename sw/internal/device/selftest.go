package device

import (
	"context"
	"fmt"
	"net/netip"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

// Bộ thông số selftest (docs/02 §3.3): các N đôi một nguyên tố cùng nhau để cả bốn loại lỗi xảy ra.
var selftestInject = hw.Injection{DropN: 1000, DupN: 5003, ReorderN: 7001, CorruptN: 2999}

const (
	selftestIPSize   = 128
	selftestRatePct  = 10
	selftestDuration = 200 * time.Millisecond
)

// Selftest cài đặt hw.HW: thanh ghi, clock, loopback PMA từng cổng và trial chèn lỗi qua loopback.
func (d *Device) Selftest(ctx context.Context) (hw.SelftestResult, error) {
	if err := d.beginOp("selftest", true); err != nil {
		return hw.SelftestResult{}, err
	}
	res := hw.SelftestResult{Pass: true}
	add := func(name string, ok bool, f string, a ...any) {
		res.Items = append(res.Items, hw.SelftestItem{Name: name, Pass: ok, Detail: fmt.Sprintf(f, a...)})
		if !ok {
			res.Pass = false
		}
	}
	// 1. Thanh ghi
	id := d.top.Read32(regs.GId)
	add("regs.id", id == regs.IdValue, "ID = %#x", id)
	scratchOK := true
	old := d.top.Read32(regs.GScratch)
	for _, v := range []uint32{0, 0xFFFFFFFF, 0xA5A5A5A5, 0x5A5A5A5A, 0x01234567} {
		d.top.Write32(regs.GScratch, v)
		if got := d.top.Read32(regs.GScratch); got != v {
			scratchOK = false
			add("regs.scratch", false, "ghi %#x đọc %#x", v, got)
			break
		}
	}
	d.top.Write32(regs.GScratch, old)
	if scratchOK {
		add("regs.scratch", true, "5 mẫu đọc/ghi đúng")
	}
	dwOK := (d.info.Variant == hw.Variant10G && d.info.DatapathBytes == 8) ||
		(d.info.Variant == hw.Variant40G && d.info.DatapathBytes == 32)
	add("regs.caps", dwOK && d.info.NPorts == 2, "bản %s, DW = %d, %d cổng", d.info.Variant, d.info.DatapathBytes, d.info.NPorts)
	t0 := d.ctrl.TbNow()
	_ = d.clk.Sleep(ctx, 10*time.Millisecond)
	t1 := d.ctrl.TbNow()
	add("timebase", t1 > t0, "TB_NOW %d → %d", t0, t1)
	// 2. Clock cổng
	for _, p := range hw.Ports {
		s := port.ReadStatus(port.Regs(d.top, int(p)))
		add(p.String()+".clock", port.ClockOK(s.TxClkMeasHz, s.PortClkHz, 200) && port.ClockOK(s.RxClkMeasHz, s.PortClkHz, 200),
			"danh định %d Hz, TX %d, RX %d", s.PortClkHz, s.TxClkMeasHz, s.RxClkMeasHz)
	}
	d.endOp()
	if err := ctx.Err(); err != nil {
		return res, err
	}
	// 3. Loopback PMA + chèn lỗi (giữ khóa toàn cục trong lúc chạy)
	unlock, err := d.Lock("selftest")
	if err != nil {
		return res, err
	}
	defer unlock()
	for _, p := range hw.Ports {
		d.selftestLoopback(ctx, p, add)
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
	}
	return res, nil
}

func (d *Device) selftestLoopback(ctx context.Context, p hw.PortID, add func(string, bool, string, ...any)) {
	name := p.String() + ".loopback"
	mac := d.macs[p]
	if mac.Bus == nil {
		add(name, false, "không có AXI-Lite của IP để bật loopback")
		return
	}
	if err := mac.SetLoopback(true); err != nil {
		add(name, false, "%v", err)
		return
	}
	d.mu.Lock()
	saved := d.cfg[p]
	savedNH := d.nh[p][4]
	d.mu.Unlock()
	defer func() {
		_ = mac.SetLoopback(false)
		d.mu.Lock()
		d.cfg[p] = saved
		if savedNH.Applied() {
			d.nh[p][4] = savedNH
		} else {
			delete(d.nh[p], 4)
		}
		d.mu.Unlock()
		d.writeStatic()
	}()
	// Loopback: gói quay về chính cổng, nên MAC/IP đích = của cổng. Dùng 198.18.0.0/15 (RFC 2544) nếu chưa có IPv4.
	tmp := saved
	if !tmp.IPv4.IsValid() {
		tmp.IPv4 = netip.MustParsePrefix(fmt.Sprintf("198.18.%d.1/24", p))
	}
	deadline := d.clk.Now().Add(2 * time.Second)
	for !port.ReadStatus(port.Regs(d.top, int(p))).LinkUp {
		if d.clk.Now().After(deadline) {
			add(name, false, "link không lên khi bật loopback PMA")
			return
		}
		if d.clk.Sleep(ctx, 20*time.Millisecond) != nil {
			return
		}
	}
	add(name, true, "link lên với loopback PMA")
	d.regMu.Lock()
	r := port.Regs(d.top, int(p))
	c := tmp.Normalize()
	port.WriteStatic(r, c, c)
	port.SetCtrl(r, true, 4)
	r.Write32(regs.PIpSize, selftestIPSize)
	r.Write32(regs.PIpv4HdrCsum, uint32(port.IPv4HdrCsum(selftestIPSize, c.TOS, c.TTL, c.IPv4.Addr(), c.IPv4.Addr())))
	port.WriteDstMAC(r, c.MAC)
	st := port.ReadStatus(r)
	inc, err := port.Inc(selftestRatePct, st.LineRateMbps, st.PortClkHz)
	d.regMu.Unlock()
	if err != nil {
		add(p.String()+".inject", false, "%v", err)
		return
	}
	d.regMu.Lock()
	port.WriteRate(r, inc, false)
	port.WriteRate(r, inc, true)
	hal64 := func(off uint32, v uint64) { r.Write32(off, uint32(v)); r.Write32(off+4, uint32(v>>32)) }
	hal64(regs.PPktLimit, 0)
	r.Write32(regs.PBurstN, 0)
	r.Write32(regs.PBcastN, 0)
	r.Write32(regs.PSeqStart, 0)
	inj := selftestInject
	r.Write32(regs.PInjDropN, inj.DropN)
	r.Write32(regs.PInjDupN, inj.DupN)
	r.Write32(regs.PInjReorderN, inj.ReorderN)
	r.Write32(regs.PInjCorruptN, inj.CorruptN)
	r.Write32(regs.PInjCtrl, 1<<31|0xF)
	d.regMu.Unlock()
	defer func() {
		d.regMu.Lock()
		r.Write32(regs.PInjCtrl, 0)
		d.regMu.Unlock()
	}()
	spec := hw.TrialSpec{IPVersion: 4, IPSize: selftestIPSize, TxPorts: []hw.PortID{p}, RatePct: selftestRatePct,
		Duration: selftestDuration}
	tc, err := d.RunTrial(ctx, spec)
	if err != nil {
		add(p.String()+".inject", false, "trial lỗi: %v", err)
		return
	}
	pc := tc.Ports[p]
	tx, rx := pc.Tx, pc.Rx
	good := rx.RxPkts - rx.Dup - rx.PayloadErr
	lost := int64(tx.TxPkts) - int64(good)
	ok := tx.TxPkts > 0 && tx.InjDrop > 0 && tx.InjDup > 0 && tx.InjReorder > 0 && tx.InjCorrupt > 0 &&
		lost == int64(tx.InjDrop+tx.InjCorrupt) && rx.Dup == tx.InjDup && rx.Late == tx.InjReorder &&
		rx.PayloadErr == tx.InjCorrupt && rx.LatCount == good
	add(p.String()+".inject", ok,
		"tx %d, drop %d dup %d reorder %d corrupt %d; rx %d, lost %d, dup %d, late %d, payload_err %d",
		tx.TxPkts, tx.InjDrop, tx.InjDup, tx.InjReorder, tx.InjCorrupt, rx.RxPkts, lost, rx.Dup, rx.Late, rx.PayloadErr)
}
