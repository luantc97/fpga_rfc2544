package engine

import (
	"context"
	"math"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// --------------------------------------------------------------------------------------------------------------------
// latency (docs/05 §6.1)

func (e *Engine) latency(ctx context.Context, sz *sizeRun) error {
	cfg := e.cfg.Latency
	out := map[string]*result.LatencyResult{}
	for _, d := range sz.dirs {
		out[d] = &result.LatencyResult{Status: result.VerdictNotMeasured, Definition: cfg.DUTType, Repeats: []result.LatencyRepeat{}}
	}
	dur := time.Duration(cfg.LatencyS) * time.Second

	runRepeats := func(rates map[string]int64, counted map[string]bool) error {
		for i := 0; i < cfg.Repeats; i++ {
			o, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseLatency, rate: rates, counted: counted,
				duration: dur, rule: ruleLoss})
			if err != nil {
				return err
			}
			for d, rec := range o.recs {
				if !o.counted[d] {
					continue
				}
				out[d].Repeats = append(out[d].Repeats, latencyRepeat(o.seq, rec))
			}
			e.setModeResult(sz, out)
		}
		return nil
	}

	if cfg.RateFrom == result.RateFromManual {
		r := result.Milli(*cfg.RatePct)
		counted := map[string]bool{}
		for _, d := range sz.dirs {
			counted[d] = true
			x := result.Pct(r)
			out[d].RatePct = &x
		}
		if err := runRepeats(e.allRates(sz, r), counted); err != nil {
			return err
		}
	} else {
		if err := e.measureThroughput(ctx, sz); err != nil {
			return err
		}
		for _, d := range sz.dirs {
			t := e.throughputOf(sz, d)
			if t == nil {
				continue
			}
			out[d].RatePct = t
			r := result.Milli(*t)
			if err := runRepeats(map[string]int64{d: r}, map[string]bool{d: true}); err != nil {
				return err
			}
		}
	}
	for _, d := range sz.dirs {
		FinishLatency(out[d], sz.ipSize, e.line)
	}
	e.setModeResult(sz, out)
	return nil
}

func latencyRepeat(seq int, rec *result.TrialRecord) result.LatencyRepeat {
	lr := result.LatencyRepeat{SeqNo: seq, Samples: rec.Counters.LatCount}
	l := rec.LatencyNs.Calibrated
	if l == nil {
		l = rec.LatencyNs.Raw
	}
	if l != nil {
		lr.LatMinNs, lr.LatAvgNs, lr.LatMaxNs = l.Min, l.Avg, l.Max
	}
	if rec.LatencyNs.JitterAvg != nil {
		lr.JitAvgNs, lr.JitMaxNs = *rec.LatencyNs.JitterAvg, *rec.LatencyNs.JitterMax
	}
	return lr
}

// FinishLatency tính lat_avg_ns, bit_forwarding_ns, store_and_forward_ns từ các lần lặp (dùng chung với kiểm nhất
// quán). bit_forwarding = SOP→SOP; store_and_forward = SOP→SOP − (ip_size + 18)·8 / R_L1.
func FinishLatency(l *result.LatencyResult, ipSize int, lineRateMbps uint32) {
	l.LatAvgNs, l.BitForwardingNs, l.StoreAndForwardNs = nil, nil, nil
	n := 0
	sum := 0.0
	for _, r := range l.Repeats {
		if r.Samples == 0 {
			continue
		}
		sum += r.LatAvgNs
		n++
	}
	if n == 0 {
		return
	}
	l.Status = result.VerdictOK
	bf := sum / float64(n)
	snf := bf - SerializationNs(ipSize, lineRateMbps)
	l.BitForwardingNs, l.StoreAndForwardNs = &bf, &snf
	if l.Definition == result.DUTBitForwarding {
		l.LatAvgNs = &bf
	} else {
		l.LatAvgNs = &snf
	}
}

// SerializationNs trả thời gian phát một khung Ethernet (gồm FCS, không preamble/IFG) ở line rate.
func SerializationNs(ipSize int, lineRateMbps uint32) float64 {
	if lineRateMbps == 0 {
		return 0
	}
	return float64(result.FrameSize(ipSize)*8) * 1000 / float64(lineRateMbps)
}

// throughputOf trả max_pass_pct của chiều (nil nếu không có).
func (e *Engine) throughputOf(sz *sizeRun, d string) *float64 {
	var t *float64
	e.withRes(func(r *result.Result) {
		v := e.dirLocked(r, sz, d).Verdict
		if v.MaxPassPct != nil {
			x := *v.MaxPassPct
			t = &x
		}
	})
	return t
}

// --------------------------------------------------------------------------------------------------------------------
// frame_loss (docs/05 §6.2)

func (e *Engine) frameLoss(ctx context.Context, sz *sizeRun) error {
	start, step := result.Milli(e.cfg.Rate.Start), result.Milli(e.cfg.Rate.Step)
	r := result.Milli(e.cfg.Rate.Max)
	dur := time.Duration(e.cfg.TrialS) * time.Second
	out := map[string]*result.FrameLossResult{}
	for _, d := range sz.dirs {
		out[d] = &result.FrameLossResult{Points: []result.FrameLossPoint{}}
	}
	zero := 0
	for {
		counted := map[string]bool{}
		for _, d := range sz.dirs {
			counted[d] = true
		}
		o, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseFrameLoss, rate: e.allRates(sz, r), counted: counted,
			duration: dur, rule: ruleLoss})
		if err != nil {
			return err
		}
		allZero := true
		for _, d := range sz.dirs {
			if !o.counted[d] {
				continue
			}
			rec := o.recs[d]
			out[d].Points = append(out[d].Points, result.FrameLossPoint{SeqNo: o.seq, RatePct: rec.RatePct, LossPct: rec.Derived.LossPct})
			if rec.Derived.Lost != 0 {
				allZero = false
			}
		}
		e.setModeResult(sz, out)
		if allZero {
			zero++
		} else {
			zero = 0
		}
		if zero == 2 || r <= start {
			break
		}
		r -= step
		if r < start {
			r = start
		}
	}
	return nil
}

// --------------------------------------------------------------------------------------------------------------------
// back_to_back (docs/05 §6.3)

// B2BNMax trả N_max = ⌊pps(ip_size, line rate) × b2b_max_s⌋.
func B2BNMax(ipSize int, lineRateMbps uint32, b2bMaxS int) uint64 {
	return uint64(lineRateMbps) * 1000000 * uint64(b2bMaxS) / (uint64(result.WireBytes(ipSize)) * 8)
}

// B2BResolution trả resolution_frames mặc định max(1, ⌊N_max / 1000⌋).
func B2BResolution(nMax uint64) uint64 {
	if nMax/1000 < 1 {
		return 1
	}
	return nMax / 1000
}

func (e *Engine) backToBack(ctx context.Context, sz *sizeRun) error {
	cfg := e.cfg.BackToBack
	nMax := B2BNMax(sz.ipSize, e.line, cfg.B2BMaxS)
	resF := B2BResolution(nMax)
	if cfg.ResolutionFrames != nil {
		resF = *cfg.ResolutionFrames
	}
	dur := time.Duration(cfg.B2BMaxS+1) * time.Second
	out := map[string]*result.B2BResult{}
	for _, d := range sz.dirs {
		out[d] = &result.B2BResult{NMax: nMax, ResolutionFrames: resF, Repeats: []result.B2BRepeat{}}
		if e.cfg.IPVersion == 6 {
			out[d].Note = "IPv6: xem RFC 5180 §7.4"
		}
	}
	run := func(n uint64, counted map[string]bool) (*trialOut, error) {
		return e.runTrial(ctx, sz, &trialReq{phase: result.PhaseBackToBack, rate: e.allRates(sz, 100000), counted: counted,
			duration: dur, pktLimit: n, rule: ruleB2B})
	}
	for rep := 0; rep < cfg.Repeats; rep++ {
		lo := map[string]uint64{}
		hi := map[string]uint64{}
		done := map[string]bool{}
		atMax := map[string]bool{}
		trials := map[string]int{}
		counted := map[string]bool{}
		for _, d := range sz.dirs {
			counted[d] = true
		}
		o, err := run(nMax, counted)
		if err != nil {
			return err
		}
		for _, d := range sz.dirs {
			if !o.counted[d] {
				continue
			}
			trials[d]++
			if o.pass(d) {
				lo[d], done[d], atMax[d] = nMax, true, true
			} else {
				hi[d] = nMax
			}
		}
		for {
			best := ""
			var bestW uint64
			for _, d := range sz.dirs {
				if !sz.scorable[d] || done[d] {
					continue
				}
				w := hi[d] - lo[d]
				if w > resF && w > bestW {
					best, bestW = d, w
				}
			}
			if best == "" {
				break
			}
			n := (lo[best] + hi[best]) / 2
			counted := map[string]bool{}
			for _, d := range sz.dirs {
				if sz.scorable[d] && !done[d] && n > lo[d] && n < hi[d] {
					counted[d] = true
				}
			}
			o, err := run(n, counted)
			if err != nil {
				return err
			}
			for _, d := range sz.dirs {
				if !o.counted[d] {
					continue
				}
				trials[d]++
				if o.pass(d) {
					lo[d] = n
				} else {
					hi[d] = n
				}
			}
		}
		for _, d := range sz.dirs {
			if !sz.scorable[d] {
				continue
			}
			out[d].Repeats = append(out[d].Repeats, result.B2BRepeat{Frames: lo[d], AtMax: atMax[d], Trials: trials[d]})
		}
		e.setModeResult(sz, out)
	}
	for _, d := range sz.dirs {
		FinishB2B(out[d])
	}
	e.setModeResult(sz, out)
	return nil
}

// FinishB2B tính trung bình, độ lệch chuẩn (tổng thể), min, max của các lần lặp.
func FinishB2B(b *result.B2BResult) {
	n := len(b.Repeats)
	b.AvgFrames, b.StdevFrames, b.MinFrames, b.MaxFrames, b.AtMax = 0, 0, 0, 0, false
	if n == 0 {
		return
	}
	sum := 0.0
	b.MinFrames = b.Repeats[0].Frames
	allMax := true
	for _, r := range b.Repeats {
		sum += float64(r.Frames)
		if r.Frames < b.MinFrames {
			b.MinFrames = r.Frames
		}
		if r.Frames > b.MaxFrames {
			b.MaxFrames = r.Frames
		}
		allMax = allMax && r.AtMax
	}
	b.AvgFrames = sum / float64(n)
	v := 0.0
	for _, r := range b.Repeats {
		x := float64(r.Frames) - b.AvgFrames
		v += x * x
	}
	b.StdevFrames = math.Sqrt(v / float64(n))
	b.AtMax = allMax
}

// --------------------------------------------------------------------------------------------------------------------
// recovery (docs/05 §6.4)

// RecoveryRates trả (mức quá tải, mức pha 2) milli từ throughput T (milli).
func RecoveryRates(t int64) (int64, int64) {
	r1 := (t*11 + 5) / 10
	if r1 > 100000 {
		r1 = 100000
	}
	return r1, (r1 + 1) / 2
}

func (e *Engine) recovery(ctx context.Context, sz *sizeRun) error {
	cfg := e.cfg.Recovery
	out := map[string]*result.RecoveryResult{}
	for _, d := range sz.dirs {
		out[d] = &result.RecoveryResult{Status: result.RecoveryNotApplicable, Repeats: []result.RecoveryRepeat{}, Flags: []string{}}
	}
	T := map[string]*float64{}
	if cfg.ThroughputPct != nil {
		for _, d := range sz.dirs {
			x := *cfg.ThroughputPct
			T[d] = &x
		}
	} else {
		if err := e.measureThroughput(ctx, sz); err != nil {
			return err
		}
		for _, d := range sz.dirs {
			T[d] = e.throughputOf(sz, d)
		}
	}
	for _, d := range sz.dirs {
		out[d].ThroughputPct = T[d]
		if T[d] == nil || result.Milli(*T[d]) >= 100000 || !sz.scorable[d] {
			continue
		}
		r1, r2 := RecoveryRates(result.Milli(*T[d]))
		op := result.Pct(r1)
		out[d].OverloadPct = &op
		for i := 0; i < cfg.Repeats; i++ {
			o, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseRecovery, rate: map[string]int64{d: r1},
				counted: map[string]bool{d: true}, duration: time.Duration(cfg.OverloadS+cfg.RecoverS) * time.Second,
				phase2: time.Duration(cfg.OverloadS) * time.Second, rate2: r2, rule: ruleLoss})
			if err != nil {
				return err
			}
			if rec, ok := o.recs[d]; ok && o.counted[d] {
				out[d].Repeats = append(out[d].Repeats, RecoveryRepeatOf(o.seq, rec, e.info.TbFreqHz))
			}
			e.setModeResult(sz, out)
		}
	}
	for _, d := range sz.dirs {
		FinishRecovery(out[d])
	}
	e.setModeResult(sz, out)
	return nil
}

// RecoveryRepeatOf tính một lần lặp recovery từ bản ghi lần thử.
func RecoveryRepeatOf(seq int, rec *result.TrialRecord, tb uint64) result.RecoveryRepeat {
	c := rec.Counters
	rr := result.RecoveryRepeat{SeqNo: seq, ATb: c.Phase2Tb, BTb: c.LossLastTs, Flags: []string{}}
	if c.GapEvents == 0 {
		rr.Status = result.RecoveryNotOverloaded
		return rr
	}
	rr.Status = result.RecoveryOK
	var ticks uint64
	if c.LossLastTs > c.Phase2Tb {
		ticks = c.LossLastTs - c.Phase2Tb
	}
	ns := result.TicksToNs(float64(ticks), tb)
	rr.RecoveryNs = &ns
	if c.Late > 0 {
		rr.Flags = append(rr.Flags, result.FlagReorderSeen)
	}
	return rr
}

// FinishRecovery tổng hợp: recovery_ns = trung bình các lần ok; a_tb/b_tb của lần ok cuối.
func FinishRecovery(r *result.RecoveryResult) {
	r.RecoveryNs = nil
	n, sum := 0, 0.0
	for _, x := range r.Repeats {
		if x.Status != result.RecoveryOK {
			continue
		}
		sum += *x.RecoveryNs
		n++
		r.ATb, r.BTb = x.ATb, x.BTb
		for _, f := range x.Flags {
			r.Flags = result.AddFlag(r.Flags, f)
		}
	}
	switch {
	case n > 0:
		r.Status = result.RecoveryOK
		avg := sum / float64(n)
		r.RecoveryNs = &avg
	case len(r.Repeats) > 0:
		r.Status = result.RecoveryNotOverloaded
	default:
		r.Status = result.RecoveryNotApplicable
	}
}

// --------------------------------------------------------------------------------------------------------------------
// reset (docs/05 §6.5)

func (e *Engine) reset(ctx context.Context, sz *sizeRun) error {
	cfg := e.cfg.Reset
	out := &result.ResetResult{Types: []result.ResetTypeResult{}}
	var t *float64
	if cfg.ThroughputPct != nil {
		x := *cfg.ThroughputPct
		t = &x
	} else {
		if err := e.measureThroughput(ctx, sz); err != nil {
			return err
		}
		for _, d := range sz.dirs {
			if v := e.throughputOf(sz, d); v != nil && (t == nil || *v < *t) {
				t = v
			}
		}
	}
	if t == nil {
		e.setModeResult(sz, out)
		return stopf("", nil, "bài reset cần throughput nhưng không chiều nào đo được")
	}
	out.RatePct = t
	rate := result.Milli(*t)
	pps := result.MaxPPS(sz.ipSize, e.line) * result.Pct(rate) / 100
	for _, typ := range cfg.ResetTypes {
		counted := map[string]bool{}
		for _, d := range sz.dirs {
			counted[d] = sz.scorable[d]
		}
		typ := typ
		o, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseReset, rate: e.allRates(sz, rate), counted: counted,
			duration: time.Duration(cfg.ResetTimeoutS) * time.Second, rule: ruleLoss, allowLinkDown: true,
			resetType: typ, hold: e.resetHold(typ, cfg, sz)})
		if err != nil {
			return err
		}
		out.Types = append(out.Types, ResetTypeOf(typ, o.seq, o.recs, o.counted, o.hold.skipped, o.hold.recovered,
			o.hold.timeout, pps, e.info.TbFreqHz))
		e.setModeResult(sz, out)
	}
	e.setModeResult(sz, out)
	return nil
}

// resetHold điều khiển một lần thử reset: chờ người vận hành, rồi chờ rx ổn định stable_s lần liên tiếp.
func (e *Engine) resetHold(typ string, cfg result.ResetConfig, sz *sizeRun) func(context.Context, func(), <-chan struct{}) holdResult {
	return func(ctx context.Context, stop func(), done <-chan struct{}) holdResult {
		// Bỏ ack cũ.
		select {
		case <-e.ackCh:
		default:
		}
		e.mu.Lock()
		e.waitingOp = true
		e.mu.Unlock()
		e.setStatus(result.StatusWaitingOperator)
		e.publish(EvOperatorAction, map[string]any{"action": "reset", "reset_type": typ, "timeout_s": cfg.ResetTimeoutS,
			"acks": []string{AckResetDone, AckSkip}, "ip_size": sz.ipSize})
		var ack string
		select {
		case ack = <-e.ackCh:
		case <-done:
		case <-ctx.Done():
		}
		e.mu.Lock()
		e.waitingOp = false
		e.mu.Unlock()
		e.setStatus(result.StatusRunning)
		if ctx.Err() != nil {
			return holdResult{}
		}
		if ack == "" {
			return holdResult{timeout: true}
		}
		if ack == AckSkip {
			stop()
			return holdResult{skipped: true}
		}
		// Chờ rx_pkts của mọi cổng nhận tăng trong stable_s lần kiểm liên tiếp.
		rxPorts := map[hw.PortID]bool{}
		for _, d := range sz.dirs {
			if sz.scorable[d] {
				_, rx := dirPorts(d)
				rxPorts[rx] = true
			}
		}
		// Chờ trial thật sự chạy (RunTrial ở goroutine khác; START qua CDC) trước khi lấy mốc. Đây là chờ phần cứng,
		// không phải thời gian đo, nên dùng đồng hồ thật.
		for !e.hw.Progress().Running {
			select {
			case <-done:
				return holdResult{}
			case <-ctx.Done():
				return holdResult{}
			case <-time.After(2 * time.Millisecond):
			}
		}
		last := e.hw.Progress().RxPkts
		streak := 0
		for {
			select {
			case <-done:
				return holdResult{}
			default:
			}
			if err := e.clk.Sleep(ctx, resetPollInterval); err != nil {
				return holdResult{}
			}
			select {
			case <-done:
				return holdResult{}
			default:
			}
			cur := e.hw.Progress().RxPkts
			inc := true
			for p := range rxPorts {
				if cur[p] <= last[p] {
					inc = false
				}
			}
			last = cur
			if inc {
				streak++
			} else {
				streak = 0
			}
			if streak >= cfg.StableS {
				stop()
				return holdResult{recovered: true}
			}
		}
	}
}

// ResetTypeOf tính kết quả một kiểu reset. reset_ns = iat_max lớn nhất của các chiều được chấm.
func ResetTypeOf(typ string, seq int, recs map[string]*result.TrialRecord, counted map[string]bool, skipped, recovered,
	timeout bool, ppsAtRate float64, tb uint64) result.ResetTypeResult {
	rt := result.ResetTypeResult{Type: typ, SeqNo: seq, Flags: []string{}}
	if skipped {
		rt.Status = result.ResetSkipped
		return rt
	}
	var iat, end uint64
	for _, d := range []string{result.DirP1P2, result.DirP2P1} {
		rec, ok := recs[d]
		if !ok || !counted[d] {
			continue
		}
		if rec.Counters.IatMax > iat {
			iat, end = rec.Counters.IatMax, rec.Counters.IatMaxEndTb
		}
	}
	if timeout {
		rt.Flags = append(rt.Flags, result.FlagOperatorTimeout)
	}
	if !recovered {
		rt.Status = result.ResetNoRecovery
		return rt
	}
	ns := result.TicksToNs(float64(iat), tb)
	rt.ResetNs = &ns
	rt.BTb = end
	if end >= iat {
		rt.ATb = end - iat
	}
	interval := 0.0
	if ppsAtRate > 0 {
		interval = float64(tb) / ppsAtRate
	}
	if float64(iat) < 10*interval {
		rt.Status = result.ResetNotObserved
		return rt
	}
	rt.Status = result.ResetOK
	return rt
}

// --------------------------------------------------------------------------------------------------------------------
// burst (docs/05 §6.6)

// BurstTimeNs trả thời gian phát B khung liền nhau ở line rate (ns, làm tròn lên).
func BurstTimeNs(b int, ipSize int, lineRateMbps uint32) int64 {
	bits := int64(b) * int64(result.WireBytes(ipSize)) * 8 * 1000
	l := int64(lineRateMbps)
	return (bits + l - 1) / l
}

// BurstResolutionNs trả độ phân giải tìm chu kỳ khi cận trên hiện tại là hiNs: resolution_pct % của hiNs (sai số tương
// đối trên kết quả), tối thiểu 1 ns.
func BurstResolutionNs(hiNs int64, pct float64) int64 {
	r := int64(math.Floor(float64(hiNs) * pct / 100))
	if r < 1 {
		r = 1
	}
	return r
}

func (e *Engine) burst(ctx context.Context, sz *sizeRun) error {
	cfg := e.cfg.Burst
	dur := time.Duration(e.cfg.TrialS) * time.Second
	maxNs := int64(cfg.BurstMaxPeriodUs) * 1000
	out := map[string]*result.BurstResult{}
	for _, d := range sz.dirs {
		out[d] = &result.BurstResult{Sizes: []result.BurstSizeResult{}}
	}
	for _, b := range cfg.BurstSizes {
		bt := BurstTimeNs(b, sz.ipSize, e.line)
		run := func(period int64, counted map[string]bool) (*trialOut, error) {
			return e.runTrial(ctx, sz, &trialReq{phase: result.PhaseBurst, rate: e.allRates(sz, 100000), counted: counted,
				duration: dur, burstN: uint32(b), burstPer: time.Duration(period), rule: ruleZeroLoss})
		}
		status := map[string]string{}
		lo := map[string]int64{}
		hi := map[string]int64{}
		all := func() map[string]bool {
			m := map[string]bool{}
			for _, d := range sz.dirs {
				m[d] = sz.scorable[d] && status[d] == ""
			}
			return m
		}
		// Chùm liền nhau (chu kỳ = thời gian chùm).
		o, err := run(bt, all())
		if err != nil {
			return err
		}
		for _, d := range sz.dirs {
			if o.counted[d] && o.pass(d) {
				status[d] = result.BurstLineRate
				hi[d] = bt
			}
		}
		if maxNs > bt && anyTrue(all()) {
			o, err := run(maxNs, all())
			if err != nil {
				return err
			}
			for _, d := range sz.dirs {
				if !o.counted[d] {
					continue
				}
				if o.pass(d) {
					lo[d], hi[d] = bt, maxNs
				} else {
					status[d] = result.BurstNotFound
				}
			}
		} else {
			for _, d := range sz.dirs {
				if sz.scorable[d] && status[d] == "" {
					status[d] = result.BurstNotFound
				}
			}
		}
		for {
			best := ""
			var bestW int64
			for _, d := range sz.dirs {
				if !sz.scorable[d] || status[d] != "" {
					continue
				}
				if w := hi[d] - lo[d]; w > BurstResolutionNs(hi[d], cfg.ResolutionPct) && w > bestW {
					best, bestW = d, w
				}
			}
			if best == "" {
				break
			}
			p := (lo[best] + hi[best]) / 2
			counted := map[string]bool{}
			for _, d := range sz.dirs {
				if sz.scorable[d] && status[d] == "" && p > lo[d] && p < hi[d] {
					counted[d] = true
				}
			}
			o, err := run(p, counted)
			if err != nil {
				return err
			}
			for _, d := range sz.dirs {
				if !o.counted[d] {
					continue
				}
				if o.pass(d) {
					hi[d] = p
				} else {
					lo[d] = p
				}
			}
		}
		for _, d := range sz.dirs {
			if !sz.scorable[d] {
				continue
			}
			bs := result.BurstSizeResult{BurstSize: b, BurstTimeNs: float64(bt), Status: status[d]}
			if bs.Status == "" {
				bs.Status = result.BurstOK
			}
			if bs.Status != result.BurstNotFound {
				mp := float64(hi[d])
				gap := float64(hi[d] - bt)
				bs.MinPeriodNs, bs.MinGapNs = &mp, &gap
			}
			out[d].Sizes = append(out[d].Sizes, bs)
		}
		e.setModeResult(sz, out)
	}
	return nil
}

func anyTrue(m map[string]bool) bool {
	for _, v := range m {
		if v {
			return true
		}
	}
	return false
}
