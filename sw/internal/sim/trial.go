package sim

import (
	"math"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/clock"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

// trialRun là một lần START (learning hoặc trial).
type trialRun struct {
	learn    bool
	rejected bool
	stopped  bool
	irqAcked bool
	t0       float64 // giây sim của start_tb
	tend     float64 // giây từ t0 tới lúc mọi generator dừng
	startTb  uint64
	tbHz     float64
	trialID  uint8
	tx       []hw.PortID
	flows    map[hw.PortID]*flowRun
	cleared  map[hw.PortID]bool // cổng đã CLEAR sau trial này: không cộng phần của trial nữa
	folded   bool
}

// flowRun là luồng của một cổng phát.
type flowRun struct {
	src, dst hw.PortID
	f        *flow
	ipSize   int
	bcastN   uint32
	fwdBcast bool
	path     bool // có đường (DUT nối, không vượt MTU) hoặc loopback
	learnN   float64
	learnIvl float64
	inj      injCounts
	injOn    bool
	seqStart uint32
	pktLimit uint64
}

func (r *trialRun) transmits(p hw.PortID) bool {
	for _, q := range r.tx {
		if q == p {
			return true
		}
	}
	return false
}

func (r *trialRun) endTb() uint64 { return r.startTb + uint64(math.Round(r.tend*r.tbHz)) }

func (d *Device) start(t float64, ctrl uint32) {
	if d.busy(t) {
		return
	}
	d.foldRun()
	tbHz := float64(d.opts.TbFreqHz)
	lead := float64(d.glob[regs.GTrialLead]) / tbHz
	dur := float64(uint64(d.glob[regs.GTrialDuration+4])<<32|uint64(d.glob[regs.GTrialDuration])) / tbHz
	ph2 := float64(uint64(d.glob[regs.GTrialPhase2+4])<<32|uint64(d.glob[regs.GTrialPhase2])) / tbHz
	r := &trialRun{
		learn:   ctrl&(1<<regs.GTrialCtrlLearnShift) != 0,
		t0:      t + lead,
		tbHz:    tbHz,
		flows:   map[hw.PortID]*flowRun{},
		cleared: map[hw.PortID]bool{},
		trialID: uint8(d.glob[regs.GTrialId]),
	}
	r.startTb = d.tbAt(r.t0)
	if ctrl&(1<<regs.GTrialCtrlP1TxShift) != 0 {
		r.tx = append(r.tx, hw.P1)
	}
	if ctrl&(1<<regs.GTrialCtrlP2TxShift) != 0 {
		r.tx = append(r.tx, hw.P2)
	}
	d.run = r
	// Từ chối: không có cổng phát, IPv6 với ip_size < 64.
	if len(r.tx) == 0 {
		r.rejected = true
		return
	}
	for _, p := range r.tx {
		sp := d.ports[p]
		if sp.cfg[regs.PPortCtrl]&(1<<regs.PPortCtrlIpVerShift) != 0 && sp.cfg[regs.PIpSize] < regs.IpSizeMinV6 {
			r.rejected = true
			return
		}
	}
	r.tend = dur
	for _, p := range r.tx {
		fr := d.buildFlow(r, p, dur, ph2)
		r.flows[p] = fr
		if d.opts.GenUnderrun[p] {
			d.ports[p].genUnderrun = true
		}
	}
	if !r.learn {
		mx := 0.0
		for _, fr := range r.flows {
			mx = math.Max(mx, fr.f.tend)
		}
		if mx < r.tend {
			r.tend = mx // đủ PKT_LIMIT trước DURATION
		}
	}
	d.scheduleIRQ(r)
}

// scheduleIRQ mở kênh ngắt mới và đóng nó khi trial xong.
func (d *Device) scheduleIRQ(r *trialRun) {
	ch := make(chan struct{})
	d.irqCh = ch
	if r.rejected {
		return
	}
	wait := r.t0 + r.tend - d.now()
	scale := 1.0
	if sc, ok := d.clk.(*clock.Scaled); ok {
		scale = sc.Factor
	}
	real := time.Duration(math.Max(wait, 0) / scale * float64(time.Second))
	time.AfterFunc(real+time.Millisecond, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.irqCh == ch {
			close(ch)
			d.irqCh = make(chan struct{})
		}
	})
}

func (d *Device) stop(t float64) {
	r := d.run
	if r == nil || !d.busy(t) {
		return
	}
	el := math.Max(t-r.t0, 0)
	r.stopped = true
	r.tend = el
	for _, fr := range r.flows {
		if fr.f.tend > el {
			fr.f.tend = el
		}
	}
	close(d.irqCh)
	d.irqCh = make(chan struct{})
}

func (d *Device) buildFlow(r *trialRun, p hw.PortID, dur, ph2 float64) *flowRun {
	sp := d.ports[p]
	ipSize := int(sp.cfg[regs.PIpSize])
	mbps, clk := d.lineRate(sp)
	wire := float64(ipSize + 38)
	lineFps := float64(mbps) * 1e6 / 8 / wire
	incOf := func(i, f uint32) float64 { return float64(i&0xFF) + float64(f)/math.Ldexp(1, 32) }
	rate := func(inc float64) float64 { return math.Min(inc*float64(clk)/wire, lineFps) }
	rate1 := rate(incOf(sp.cfg[regs.PRateIncInt], sp.cfg[regs.PRateIncFrac]))
	rate2 := rate(incOf(sp.cfg[regs.PRate2IncInt], sp.cfg[regs.PRate2IncFrac]))
	dst := hw.P2
	if p == hw.P2 {
		dst = hw.P1
	}
	loop := d.loopback(p)
	if loop {
		dst = p
	}
	dut := d.opts.DUT[Direction{p, dst}]
	fr := &flowRun{src: p, dst: dst, ipSize: ipSize, bcastN: sp.cfg[regs.PBcastN], fwdBcast: dut.ForwardBroadcast || loop}
	fr.seqStart = sp.cfg[regs.PSeqStart]
	fr.pktLimit = uint64(sp.cfg[regs.PPktLimit+4])<<32 | uint64(sp.cfg[regs.PPktLimit])
	fr.path = loop || (!dut.Disconnected && (dut.MTU == 0 || ipSize <= dut.MTU))
	if !loop && !dut.Disconnected && dut.MTU > 0 && ipSize > dut.MTU && d.ptbHook != nil {
		hook, mtu := d.ptbHook, dut.MTU
		go hook(p, mtu)
	}
	f := &flow{tb: r.tbHz, histOff: float64(sp.cfgDst(d, dst, regs.PHistOffset)), histShift: uint(sp.cfgDst(d, dst, regs.PHistShift) & 0x1F)}
	if loop {
		f.mu = lineFps
		f.buffer = math.Inf(1)
		f.base = d.opts.LoopbackLatencyNs * 1e-9
	} else {
		f.mu = dut.mu(lineFps)
		f.buffer = dut.BufferFrames
		f.base = dut.LatencyNs * 1e-9
	}
	if r.learn {
		ivl := float64(d.glob[regs.GLearnInterval]) / r.tbHz
		if ivl <= 0 {
			ivl = 1e-3
		}
		fr.learnIvl = ivl
		fr.learnN = math.Floor(dur/ivl) + 1
		f.tend = dur
		fr.f = f
		return fr
	}
	// Tốc độ tới gồm khung broadcast (T-10: dùng credit shaper).
	f.rate1, f.rate2 = rate1, rate2
	f.phase2 = ph2
	f.tend = dur
	if bn := sp.cfg[regs.PBurstN]; bn > 0 {
		f.burstN = float64(bn)
		f.period = float64(sp.cfg[regs.PBurstPeriod]) / r.tbHz
	}
	if fr.pktLimit > 0 && rate1 > 0 {
		// thời điểm phát xong N seq (bỏ qua chùm/hai pha cho đơn giản: b2b không dùng chúng)
		total := float64(fr.pktLimit) * fr.testToAll()
		if t := total / rate1; t < f.tend {
			f.tend = t
		}
	}
	if !fr.path {
		f.outages = append(f.outages, interval{0, math.Inf(1)})
	}
	for _, o := range d.outages {
		// Bỏ các lần reset đã xong trước trial: chúng không ảnh hưởng và làm mất đường tắt "trạng thái lặp" của chùm
		// trong flow.evaluate (bài burst sau một bài reset chậm đi hàng trăm lần).
		if o.b <= r.t0 {
			continue
		}
		f.outages = append(f.outages, interval{o.a - r.t0, o.b - r.t0})
	}
	inj := sp.cfg[regs.PInjCtrl]
	if inj&(1<<31) != 0 {
		fr.injOn = true
		fr.inj.n = [4]uint32{}
		for i, off := range []uint32{regs.PInjDropN, regs.PInjDupN, regs.PInjReorderN, regs.PInjCorruptN} {
			if inj&(1<<i) != 0 {
				fr.inj.n[i] = sp.cfg[off]
			}
		}
	}
	fr.f = f
	return fr
}

// cfgDst đọc thanh ghi cấu hình của cổng nhận (histogram thuộc cổng nhận).
func (sp *simPort) cfgDst(d *Device, dst hw.PortID, off uint32) uint32 { return d.ports[dst].cfg[off] }

// testToAll là tỉ lệ (khung test + broadcast)/khung test.
func (fr *flowRun) testToAll() float64 {
	if fr.bcastN == 0 {
		return 1
	}
	return float64(fr.bcastN+1) / float64(fr.bcastN)
}

// foldRun cộng kết quả cuối của trial trước vào base của các cổng chưa CLEAR.
func (d *Device) foldRun() {
	r := d.run
	if r == nil || r.folded || r.rejected {
		return
	}
	r.folded = true
	for _, p := range hw.Ports {
		if r.cleared[p] {
			continue
		}
		c := d.contrib(r, p, math.Inf(1))
		d.ports[p].base = mergeCounters(d.ports[p].base, c)
	}
}

// live là bộ đếm hiện thời của cổng (base + phần của trial gần nhất).
func (d *Device) live(sp *simPort, t float64) hw.PortCounters {
	r := d.run
	if r == nil || r.folded || r.rejected || r.cleared[sp.id] {
		return sp.base
	}
	return mergeCounters(sp.base, d.contrib(r, sp.id, t-r.t0))
}

// contrib là phần bộ đếm cổng p do trial r tạo ra tới h giây sau start_tb.
func (d *Device) contrib(r *trialRun, p hw.PortID, h float64) hw.PortCounters {
	c := zeroCounters()
	if h < 0 {
		return c
	}
	tb := r.tbHz
	toTb := func(s float64) uint64 { return r.startTb + uint64(math.Round(s*tb)) }
	for _, fr := range r.flows {
		if r.learn {
			n := math.Min(fr.learnN, math.Floor(math.Min(h, fr.f.tend)/fr.learnIvl)+1)
			if fr.src == p {
				c.Tx.LearnTx += uint64(n)
			}
			if fr.dst == p && fr.path {
				// gói learning tới sau độ trễ nền
				nr := math.Min(fr.learnN, math.Floor(math.Max(math.Min(h, fr.f.tend+fr.f.base)-fr.f.base, -1)/fr.learnIvl)+1)
				if nr > 0 {
					c.Rx.LearnRx += uint64(nr)
					c.Cls.Test += uint64(nr)
					c.Cls.RxTotal += uint64(nr)
				}
			}
			continue
		}
		st := fr.f.evaluate(h)
		all := st.a.arr
		ratio := 1 / fr.testToAll()
		txTest := math.Round(all * ratio)
		if fr.pktLimit > 0 && txTest > float64(fr.pktLimit) {
			txTest = float64(fr.pktLimit)
		}
		bcast := 0.0
		if fr.bcastN > 0 {
			bcast = math.Floor(txTest / float64(fr.bcastN))
		}
		if fr.src == p {
			c.Tx.TxPkts += uint64(txTest)
			c.Tx.BcastTx += uint64(bcast)
			if txTest > 0 {
				c.Tx.TxFirstTb = toTb(0)
				last := 0.0
				if all > 1 {
					last = math.Min(h, fr.f.tend) - 1/math.Max(fr.f.rate1, 1e-9)
				}
				c.Tx.TxLastTb = toTb(math.Max(last, 0))
			}
			if fr.f.phase2 > 0 && h >= fr.f.phase2 && fr.f.phase2 < fr.f.tend {
				c.Tx.Phase2Tb = toTb(fr.f.phase2)
			}
		}
		if fr.dst != p {
			continue
		}
		lostAll := st.a.lost
		inFlight := st.q
		if !fr.path {
			lostAll = all
			inFlight = 0
		}
		lostTest := math.Round(lostAll * ratio)
		qTest := math.Round(inFlight * ratio)
		good := txTest - lostTest - qTest
		if good < 0 {
			good = 0
		}
		bcastRx := 0.0
		if fr.fwdBcast && bcast > 0 && fr.path {
			bcastRx = math.Max(0, bcast-math.Round(lostAll*(1-ratio))-math.Round(inFlight*(1-ratio)))
		}
		rx := &c.Rx
		var dup, late, perr, gapExtra float64
		if fr.injOn {
			ic := injectCounts(fr.inj.n, fr.seqStart, uint64(txTest))
			if fr.src == p {
				c.Tx.InjDrop += ic.drop
				c.Tx.InjDup += ic.dup
				c.Tx.InjReorder += ic.reorder
				c.Tx.InjCorrupt += ic.corrupt
			}
			good -= float64(ic.drop + ic.corrupt)
			dup, late, perr = float64(ic.dup), float64(ic.reorder), float64(ic.corrupt)
			gapExtra = float64(ic.drop + ic.reorder + ic.corrupt)
		}
		if good < 0 {
			good = 0
		}
		rxPkts := good + dup + perr
		rx.RxPkts += uint64(rxPkts)
		rx.RxBytes += uint64(rxPkts) * uint64(fr.ipSize)
		rx.Dup += uint64(dup)
		rx.Late += uint64(late)
		rx.PayloadErr += uint64(perr)
		rx.Gap += uint64(lostTest + gapExtra)
		rx.GapEvents += uint64(math.Round(st.a.gapEvents*ratio) + gapExtra)
		if st.a.lastLoss >= 0 && lostTest > 0 {
			rx.LossLastTs = toTb(st.a.lastLoss)
		}
		rx.BcastRx += uint64(bcastRx)
		c.Cls.Test += uint64(rxPkts + bcastRx)
		c.Cls.RxTotal += uint64(rxPkts + bcastRx)
		n := uint64(good)
		rx.LatCount += n
		if n > 0 {
			out := st.a.out
			if out <= 0 {
				out = 1
			}
			avg := st.a.latSum / math.Max(st.a.out+inFlight, 1)
			if fr.f.mu > 0 {
				avg = st.a.latSum / math.Max(all-lostAll, 1)
			}
			rx.LatSum += uint64(math.Round(avg * tb * float64(n)))
			mn := uint32(math.Min(math.Round(st.a.latMin*tb), math.MaxUint32))
			mx := uint32(math.Min(math.Round(st.a.latMax*tb), math.MaxUint32))
			if mn < rx.LatMin {
				rx.LatMin = mn
			}
			if mx > rx.LatMax {
				rx.LatMax = mx
			}
			if n > 1 {
				rx.JitCount += n - 1
				rx.JitSum += uint64(math.Round(st.a.jitSum * tb * ratio))
				jm := uint32(math.Min(math.Round(st.a.jitMax*tb), math.MaxUint32))
				if jm > rx.JitMax {
					rx.JitMax = jm
				}
			}
			distributeHist(&rx.Hist, st.a.hist, n)
			rx.RxFirstTb = toTb(st.a.firstOut)
			rx.RxLastTb = toTb(math.Max(st.a.lastOut-1/math.Max(fr.f.mu, 1), st.a.firstOut))
			if iat := uint64(math.Round(st.a.iatMax * tb)); iat > rx.IatMax {
				rx.IatMax = iat
				rx.IatMaxEndTb = toTb(st.a.iatMaxEnd)
			}
		}
	}
	return c
}

// distributeHist làm tròn histogram liên tục về số nguyên có tổng đúng n.
func distributeHist(dst *[64]uint64, h [64]float64, n uint64) {
	var tot float64
	for _, v := range h {
		tot += v
	}
	if tot <= 0 {
		dst[1] += n
		return
	}
	var sum uint64
	best := 0
	var r [64]uint64
	for i, v := range h {
		r[i] = uint64(math.Floor(v / tot * float64(n)))
		sum += r[i]
		if h[i] > h[best] {
			best = i
		}
	}
	r[best] += n - sum
	for i := range r {
		dst[i] += r[i]
	}
}

// injCounts là bộ đếm chèn lỗi.
type injCounts struct {
	n                           [4]uint32 // drop, dup, reorder, corrupt
	drop, dup, reorder, corrupt uint64
}

// injectCounts đếm seq bị chèn lỗi theo luật 02 §3.3 / T-3, T-6 cho count seq từ seqStart.
func injectCounts(n [4]uint32, seqStart uint32, count uint64) injCounts {
	ic := injCounts{n: n}
	hit := func(i int, s uint32) bool { return n[i] > 0 && s%n[i] == n[i]-1 }
	const exactMax = 20_000_000
	if count > exactMax {
		// xấp xỉ theo tỉ lệ khi quá dài (chỉ selftest dùng chèn lỗi, trial ngắn)
		sub := injectCounts(n, seqStart, exactMax)
		k := float64(count) / exactMax
		return injCounts{n: n, drop: uint64(float64(sub.drop) * k), dup: uint64(float64(sub.dup) * k),
			reorder: uint64(float64(sub.reorder) * k), corrupt: uint64(float64(sub.corrupt) * k)}
	}
	skipNext := false
	for i := uint64(0); i < count; i++ {
		s := seqStart + uint32(i)
		if skipNext {
			skipNext = false
			continue
		}
		switch {
		case hit(0, s):
			ic.drop++
		case hit(1, s):
			ic.dup++
		case hit(2, s):
			if i+1 < count {
				ic.reorder++
				skipNext = true
			}
		case hit(3, s):
			ic.corrupt++
		}
	}
	return ic
}

func zeroCounters() hw.PortCounters {
	var c hw.PortCounters
	c.Rx.LatMin = math.MaxUint32
	return c
}

// mergeCounters cộng b vào a (tổng, min/max, mốc thời gian lấy giá trị mới nhất khác 0).
func mergeCounters(a, b hw.PortCounters) hw.PortCounters {
	t, u := &a.Tx, b.Tx
	t.TxPkts += u.TxPkts
	t.LearnTx += u.LearnTx
	t.SlowTxPkts += u.SlowTxPkts
	t.SlowTxBytes += u.SlowTxBytes
	t.InjDrop += u.InjDrop
	t.InjDup += u.InjDup
	t.InjReorder += u.InjReorder
	t.InjCorrupt += u.InjCorrupt
	t.BcastTx += u.BcastTx
	if u.TxFirstTb != 0 && (t.TxFirstTb == 0 || u.TxFirstTb < t.TxFirstTb) {
		t.TxFirstTb = u.TxFirstTb
	}
	t.TxLastTb = maxU(t.TxLastTb, u.TxLastTb)
	t.Phase2Tb = maxU(t.Phase2Tb, u.Phase2Tb)
	cl, v := &a.Cls, b.Cls
	cl.RxTotal += v.RxTotal
	cl.RxErr += v.RxErr
	cl.PauseRx += v.PauseRx
	cl.Ctrl += v.Ctrl
	cl.MacMismatch += v.MacMismatch
	cl.Frag += v.Frag
	cl.IPOpt += v.IPOpt
	cl.WrongPort += v.WrongPort
	cl.BadMagic += v.BadMagic
	cl.Other += v.Other
	cl.Test += v.Test
	cl.SlowRxPkts += v.SlowRxPkts
	cl.SlowRxOverflow += v.SlowRxOverflow
	r, w := &a.Rx, b.Rx
	r.RxPkts += w.RxPkts
	r.RxBytes += w.RxBytes
	r.Stale += w.Stale
	r.LearnRx += w.LearnRx
	r.PayloadErr += w.PayloadErr
	r.Gap += w.Gap
	r.Late += w.Late
	r.LateOld += w.LateOld
	r.Dup += w.Dup
	r.LatCount += w.LatCount
	r.LatSum += w.LatSum
	if w.LatMin < r.LatMin {
		r.LatMin = w.LatMin
	}
	if w.LatMax > r.LatMax {
		r.LatMax = w.LatMax
	}
	r.JitCount += w.JitCount
	r.JitSum += w.JitSum
	if w.JitMax > r.JitMax {
		r.JitMax = w.JitMax
	}
	if w.RxFirstTb != 0 && (r.RxFirstTb == 0 || w.RxFirstTb < r.RxFirstTb) {
		r.RxFirstTb = w.RxFirstTb
	}
	r.RxLastTb = maxU(r.RxLastTb, w.RxLastTb)
	r.BcastRx += w.BcastRx
	r.GapEvents += w.GapEvents
	r.LossLastTs = maxU(r.LossLastTs, w.LossLastTs)
	if w.IatMax > r.IatMax {
		r.IatMax, r.IatMaxEndTb = w.IatMax, w.IatMaxEndTb
	}
	for i := range r.Hist {
		r.Hist[i] += w.Hist[i]
	}
	return a
}

func maxU(a, b uint64) uint64 {
	if b > a {
		return b
	}
	return a
}

// encodeShadow ghi bộ đếm vào bản đồ shadow theo offset C2.
func encodeShadow(m map[uint32]uint32, c hw.PortCounters) {
	put := func(off uint32, v uint64) {
		m[off] = uint32(v)
		m[off+4] = uint32(v >> 32)
	}
	t := c.Tx
	put(regs.PTxPkts, t.TxPkts)
	put(regs.PTxFirstTb, t.TxFirstTb)
	put(regs.PTxLastTb, t.TxLastTb)
	put(regs.PLearnTx, t.LearnTx)
	put(regs.PSlowTxPkts, t.SlowTxPkts)
	put(regs.PSlowTxBytes, t.SlowTxBytes)
	put(regs.PInjDrop, t.InjDrop)
	put(regs.PInjDup, t.InjDup)
	put(regs.PInjReorder, t.InjReorder)
	put(regs.PInjCorrupt, t.InjCorrupt)
	put(regs.PBcastTx, t.BcastTx)
	put(regs.PPhase2Tb, t.Phase2Tb)
	l := c.Cls
	put(regs.PRxTotal, l.RxTotal)
	put(regs.PRxErr, l.RxErr)
	put(regs.PPauseRx, l.PauseRx)
	put(regs.PClsCtrl, l.Ctrl)
	put(regs.PClsMacMismatch, l.MacMismatch)
	put(regs.PClsFrag, l.Frag)
	put(regs.PClsIpOpt, l.IPOpt)
	put(regs.PClsWrongPort, l.WrongPort)
	put(regs.PClsBadMagic, l.BadMagic)
	put(regs.PClsOther, l.Other)
	put(regs.PClsTest, l.Test)
	put(regs.PSlowRxPkts, l.SlowRxPkts)
	put(regs.PSlowRxOverflow, l.SlowRxOverflow)
	r := c.Rx
	put(regs.PRxPkts, r.RxPkts)
	put(regs.PRxBytes, r.RxBytes)
	put(regs.PStale, r.Stale)
	put(regs.PLearnRx, r.LearnRx)
	put(regs.PPayloadErr, r.PayloadErr)
	put(regs.PGap, r.Gap)
	put(regs.PLate, r.Late)
	put(regs.PLateOld, r.LateOld)
	put(regs.PDup, r.Dup)
	put(regs.PLatCount, r.LatCount)
	put(regs.PLatSum, r.LatSum)
	put(regs.PLatMinMax, uint64(r.LatMax)<<32|uint64(r.LatMin))
	put(regs.PJitCount, r.JitCount)
	put(regs.PJitSum, r.JitSum)
	put(regs.PJitMax, uint64(r.JitMax))
	put(regs.PRxFirstTb, r.RxFirstTb)
	put(regs.PRxLastTb, r.RxLastTb)
	put(regs.PBcastRx, r.BcastRx)
	put(regs.PGapEvents, r.GapEvents)
	put(regs.PLossLastTs, r.LossLastTs)
	put(regs.PIatMax, r.IatMax)
	put(regs.PIatMaxEndTb, r.IatMaxEndTb)
	for i := 0; i < regs.PHistCount; i++ {
		put(uint32(regs.PHistBase+i*regs.PHistStride), r.Hist[i])
	}
}

var _ hal.HAL = (*Device)(nil)
