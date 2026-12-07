package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// Luật chấm đạt/rớt của một lần thử.
type passRule int

const (
	ruleLoss     passRule = iota // loss_pct ≤ loss_max_pct (docs/05 §2)
	ruleZeroLoss                 // lost = 0 (burst)
	ruleB2B                      // lost = 0 và nhận đủ PKT_LIMIT (docs/05 §6.3)
)

// trialReq mô tả một lần thử ở mức engine.
type trialReq struct {
	phase    string
	rate     map[string]int64 // chiều phát → mức (milli); chiều có trong map thì phát
	counted  map[string]bool  // chiều được chấm ở lần thử này
	duration time.Duration
	pktLimit uint64
	burstN   uint32
	burstPer time.Duration
	phase2   time.Duration
	rate2    int64 // milli, 0 = tắt hai pha
	rule     passRule
	// allowLinkDown: link rớt là một phần phép đo (bài reset, docs/05 §5).
	allowLinkDown bool
	resetType     string
	// hold, nếu có, điều khiển lần thử đang chạy (bài reset): nhận hàm stop() để dừng trial sớm; trả khi xong.
	hold func(ctx context.Context, stop func(), done <-chan struct{}) holdResult
}

type holdResult struct {
	skipped   bool
	timeout   bool // hết thời gian mà người vận hành chưa xác nhận
	recovered bool // đã thấy rx tăng đủ stable_s lần
}

// trialOut là kết quả một lần thử hợp lệ.
type trialOut struct {
	seq     int
	recs    map[string]*result.TrialRecord
	counted map[string]bool
	tc      hw.TrialCounters
	hold    holdResult
}

func (o *trialOut) pass(d string) bool {
	r, ok := o.recs[d]
	return ok && r.Pass
}

func sortedDirs(m map[string]int64) []string {
	out := make([]string, 0, len(m))
	for d := range m {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// buildSpec dựng TrialSpec C6.
func (e *Engine) buildSpec(sz *sizeRun, req *trialReq) hw.TrialSpec {
	spec := hw.TrialSpec{
		IPVersion: e.cfg.IPVersion, IPSize: sz.ipSize, Duration: req.duration, PktLimit: req.pktLimit,
		BurstN: req.burstN, BurstPeriod: req.burstPer, BcastN: sz.bcastN,
		Settle: time.Duration(e.cfg.SettleS) * time.Second, RatePctByPort: map[hw.PortID]float64{},
	}
	first := true
	for _, d := range sortedDirs(req.rate) {
		tx, _ := dirPorts(d)
		spec.TxPorts = append(spec.TxPorts, tx)
		r := result.Pct(req.rate[d])
		spec.RatePctByPort[tx] = r
		if first {
			spec.RatePct = r
			first = false
		}
	}
	sort.Slice(spec.TxPorts, func(i, j int) bool { return spec.TxPorts[i] < spec.TxPorts[j] })
	if req.rate2 > 0 {
		spec.Phase2 = req.phase2
		spec.Rate2Pct = result.Pct(req.rate2)
	}
	return spec
}

// waitLink chờ cả hai cổng link up, tối đa linkWait. Trả trạng thái cổng mới nhất.
func (e *Engine) waitLink(ctx context.Context) (map[hw.PortID]hw.PortState, bool, error) {
	deadline := e.clk.Now().Add(linkWait)
	for {
		st := map[hw.PortID]hw.PortState{}
		up := true
		for _, p := range hw.Ports {
			s, err := e.hw.PortState(p)
			if err != nil {
				return nil, false, stopf("", err, "đọc trạng thái %s: %v", p, err)
			}
			st[p] = s
			up = up && s.LinkUp
		}
		if up {
			return st, true, nil
		}
		if !e.clk.Now().Before(deadline) {
			return st, false, nil
		}
		if err := e.clk.Sleep(ctx, time.Second); err != nil {
			return nil, false, ErrAborted
		}
	}
}

// runTrial chạy một lần thử (docs/05 §3), gồm thử lại khi link rớt. Trả lỗi dừng bài đo (stopError, ErrAborted)
// hoặc errSkipSize khi thăm dò thấy mọi chiều không có đường.
func (e *Engine) runTrial(ctx context.Context, sz *sizeRun, req *trialReq) (*trialOut, error) {
	failures := 0
	for {
		if ctx.Err() != nil {
			return nil, ErrAborted
		}
		st, up, err := e.waitLink(ctx)
		if err != nil {
			return nil, err
		}
		if !up && !req.allowLinkDown {
			return nil, stopf("", hw.ErrLinkDown, "link down quá %v trước lần thử", linkWait)
		}
		if st[hw.P1].Speed != st[hw.P2].Speed || st[hw.P1].LineRateMbps != e.line || st[hw.P2].LineRateMbps != e.line {
			return nil, stopf("", nil, "mode cổng khác nhau hoặc đã đổi (p1 %s, p2 %s)", st[hw.P1].Speed, st[hw.P2].Speed)
		}
		base := map[hw.PortID]uint16{hw.P1: e.ports[hw.P1].SpeedChanges, hw.P2: e.ports[hw.P2].SpeedChanges}
		for _, p := range hw.Ports {
			if st[p].SpeedChanges != base[p] {
				return nil, stopf("", nil, "mode cổng %s đổi ngoài ý muốn", p)
			}
		}

		spec := e.buildSpec(sz, req)
		if err := e.hw.PrepareTrial(spec); err != nil {
			if errors.Is(err, hw.ErrLinkDown) && !req.allowLinkDown {
				failures++
				if failures > result.LinkRetries {
					return nil, stopf("", err, "link down, đã thử lại %d lần", result.LinkRetries)
				}
				continue
			}
			return nil, stopf("", err, "nạp cấu hình lần thử bị từ chối: %v", err)
		}
		learn, err := e.hw.RunLearning(ctx, spec)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ErrAborted
			}
			if errors.Is(err, hw.ErrLinkDown) && !req.allowLinkDown {
				failures++
				if failures > result.LinkRetries {
					return nil, stopf("", err, "link down trong learning, đã thử lại %d lần", result.LinkRetries)
				}
				continue
			}
			return nil, stopf("", err, "learning lỗi: %v", err)
		}
		counted := map[string]bool{}
		for d, c := range req.counted {
			counted[d] = c
		}
		if !sz.probed {
			sz.probed = true
			if e.probe(sz, req, learn) {
				return nil, errSkipSize
			}
		}
		for d := range counted {
			counted[d] = counted[d] && sz.scorable[d]
		}
		if e.cfg.LearnWaitS > 0 {
			if err := e.clk.Sleep(ctx, time.Duration(e.cfg.LearnWaitS)*time.Second); err != nil {
				return nil, ErrAborted
			}
		}

		e.seqNo++
		seq := e.seqNo
		rates := map[string]float64{}
		for d, r := range req.rate {
			rates[d] = result.Pct(r)
		}
		e.publish(EvTrialStarted, map[string]any{"seq_no": seq, "phase": req.phase, "ip_size": sz.ipSize,
			"broadcast": sz.bcast, "rate_pct": rates, "duration_s": req.duration.Seconds()})

		tc, hres, err := e.execTrial(ctx, spec, req, seq)
		hwEvents := e.drainEvents()

		userAbort := ctx.Err() != nil
		valid := true
		var trialFlags []string
		var stop error
		switch {
		case userAbort:
			valid = false
			stop = ErrAborted
		case err != nil && errors.Is(err, hw.ErrTimeout):
			valid = false
			stop = stopf("", err, "lỗi phần cứng: hết thời gian chờ DONE (%v)", err)
		case err != nil && (errors.Is(err, hw.ErrRejected) || errors.Is(err, hw.ErrInvalidSpec) || errors.Is(err, hw.ErrNoNextHop)):
			valid = false
			stop = stopf("", err, "START bị từ chối: %v", err)
		case err != nil && !errors.Is(err, hw.ErrLinkDown) && !errors.Is(err, context.Canceled):
			valid = false
			stop = stopf("", err, "lần thử lỗi: %v", err)
		}
		linkDown := errors.Is(err, hw.ErrLinkDown)
		for _, p := range hw.Ports {
			if up, ok := tc.LinkUpAtEnd[p]; ok && !up {
				linkDown = true
			}
		}
		if stop == nil && linkDown && !req.allowLinkDown {
			valid = false
		}
		if stop == nil && tc.NeighborChanged {
			valid = false
			trialFlags = append(trialFlags, result.FlagNeighborChanged)
			stop = stopf(result.FlagNeighborChanged, nil, "MAC next-hop đổi trong lần thử %d", seq)
		}
		if stop == nil {
			for _, p := range hw.Ports {
				if c, ok := tc.SpeedChanges[p]; ok && c != base[p] {
					valid = false
					stop = stopf("", nil, "mode cổng %s đổi ngoài ý muốn trong lần thử %d", p, seq)
				}
			}
		}

		out := &trialOut{seq: seq, recs: map[string]*result.TrialRecord{}, counted: counted, tc: tc, hold: hres}
		for _, d := range sortedDirs(req.rate) {
			rec := e.makeRecord(seq, sz, d, req, &tc, &learn, valid, counted[d], hwEvents)
			rec.Aborted = userAbort
			for _, f := range trialFlags {
				rec.Flags = result.AddFlag(rec.Flags, f)
			}
			out.recs[d] = rec
		}
		e.appendRecords(sz, out, hwEvents)
		e.publishTrialDone(sz, out, req)

		if stop != nil {
			return out, stop
		}
		if !valid { // link rớt
			failures++
			if failures > result.LinkRetries {
				return out, stopf("", hw.ErrLinkDown, "link rớt trong lần thử %d, đã thử lại %d lần", seq, result.LinkRetries)
			}
			e.warn(fmt.Sprintf("link rớt trong lần thử %d, thử lại", seq))
			continue
		}
		e.noteMonotonic(sz, out)
		return out, nil
	}
}

// probe áp dụng thăm dò docs/05 §4.1 từ learning của lần thử đầu. Trả true nếu mọi chiều đều lỗi (bỏ kích thước).
func (e *Engine) probe(sz *sizeRun, req *trialReq, learn hw.LearnResult) bool {
	stat := map[string]string{}
	allBad := true
	for _, d := range sz.dirs {
		tx, rx := dirPorts(d)
		s := "ok"
		if _, transmits := req.rate[d]; transmits && learn.LearnRx[rx] == 0 {
			s = result.VerdictNoPath
			if learn.PTBSeen[tx] {
				s = result.VerdictMTUExceeded
			}
			sz.scorable[d] = false
			e.setVerdict(sz, d, func(v *result.Verdict) { v.Status = s; v.MaxPassPct = nil })
		} else {
			allBad = false
		}
		stat[d] = s
	}
	sz.probeStat = stat
	e.publish(EvProbeDone, map[string]any{"ip_size": sz.ipSize, "broadcast": sz.bcast, "directions": stat})
	if allBad {
		e.withRes(func(r *result.Result) {
			r.Results[sz.idx].Events = append(r.Results[sz.idx].Events, result.EventRecord{
				T: e.clk.Now().Format(time.RFC3339), Type: "probe_failed", Detail: "mọi chiều không nhận được gói learning; bỏ kích thước"})
		})
	}
	return allBad
}

// execTrial gọi RunTrial, phát trial_progress mỗi giây; với req.hold thì để hold điều khiển việc dừng sớm.
func (e *Engine) execTrial(ctx context.Context, spec hw.TrialSpec, req *trialReq, seq int) (hw.TrialCounters, holdResult, error) {
	tctx, stop := context.WithCancel(ctx)
	defer stop()
	type res struct {
		tc  hw.TrialCounters
		err error
	}
	done := make(chan struct{})
	var out res
	go func() {
		tc, err := e.hw.RunTrial(tctx, spec)
		out = res{tc, err}
		close(done)
	}()
	var hres holdResult
	if req.hold != nil {
		hres = req.hold(ctx, stop, done)
		<-done
		if ctx.Err() == nil && errors.Is(out.err, context.Canceled) {
			out.err = nil // engine tự dừng (STOP) — không phải abort
			out.tc.Aborted = false
		}
		return out.tc, hres, out.err
	}
	for {
		select {
		case <-done:
			return out.tc, hres, out.err
		case <-e.clk.After(progressInterval):
			pr := e.hw.Progress()
			if pr.Running {
				e.publish(EvTrialProgress, progressData(seq, pr, e.info.TbFreqHz))
			}
		}
	}
}

func progressData(seq int, pr hw.TrialProgress, tb uint64) map[string]any {
	tx := map[string]uint64{}
	rx := map[string]uint64{}
	for p, v := range pr.TxPkts {
		tx[p.String()] = v
	}
	for p, v := range pr.RxPkts {
		rx[p.String()] = v
	}
	el := 0.0
	if tb > 0 {
		el = float64(pr.ElapsedTb) / float64(tb)
	}
	return map[string]any{"seq_no": seq, "elapsed_s": el, "tx_pkts": tx, "rx_pkts": rx}
}

// drainEvents lấy các sự kiện phần cứng đã tới (không chặn).
func (e *Engine) drainEvents() []hw.Event {
	var out []hw.Event
	for {
		select {
		case ev, ok := <-e.evCh:
			if !ok {
				return out
			}
			out = append(out, ev)
		default:
			return out
		}
	}
}

func eventRecord(ev hw.Event) result.EventRecord {
	detail := ""
	if len(ev.Detail) > 0 {
		keys := make([]string, 0, len(ev.Detail))
		for k := range ev.Detail {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			if i > 0 {
				detail += " "
			}
			detail += fmt.Sprintf("%s=%v", k, ev.Detail[k])
		}
	}
	return result.EventRecord{T: ev.Time.Format(time.RFC3339), Type: string(ev.Type), Port: ev.Port.String(), Detail: detail}
}

// makeRecord dựng bản ghi lần thử của một chiều.
func (e *Engine) makeRecord(seq int, sz *sizeRun, d string, req *trialReq, tc *hw.TrialCounters, learn *hw.LearnResult,
	valid, counted bool, hwEvents []hw.Event) *result.TrialRecord {
	tx, rx := dirPorts(d)
	txc := tc.Ports[tx].Tx
	rxp := tc.Ports[rx]
	c := result.Counters{
		TxPkts: txc.TxPkts, TxFirstTb: txc.TxFirstTb, TxLastTb: txc.TxLastTb, BcastTx: txc.BcastTx,
		Phase2Tb: txc.Phase2Tb, InjDrop: txc.InjDrop, InjDup: txc.InjDup, InjReorder: txc.InjReorder,
		InjCorrupt: txc.InjCorrupt,
		RxPkts:     rxp.Rx.RxPkts, Dup: rxp.Rx.Dup, PayloadErr: rxp.Rx.PayloadErr, Late: rxp.Rx.Late,
		LateOld: rxp.Rx.LateOld, Gap: rxp.Rx.Gap, Stale: rxp.Rx.Stale, PauseRx: rxp.Cls.PauseRx,
		BcastRx: rxp.Rx.BcastRx, GapEvents: rxp.Rx.GapEvents, LossLastTs: rxp.Rx.LossLastTs, IatMax: rxp.Rx.IatMax,
		IatMaxEndTb: rxp.Rx.IatMaxEndTb, RxFirstTb: rxp.Rx.RxFirstTb, RxLastTb: rxp.Rx.RxLastTb,
		StartTb: tc.StartTb, EndTb: tc.EndTb, SnapTb: tc.SnapTb,
		LearnTx: learn.LearnTx[tx], LearnRx: learn.LearnRx[rx], RxBytes: rxp.Rx.RxBytes,
		LatCount: rxp.Rx.LatCount, LatSum: rxp.Rx.LatSum, LatMin: rxp.Rx.LatMin, LatMax: rxp.Rx.LatMax,
		JitCount: rxp.Rx.JitCount, JitSum: rxp.Rx.JitSum, JitMax: rxp.Rx.JitMax,
		Cls: result.ClsCounts{RxTotal: rxp.Cls.RxTotal, RxErr: rxp.Cls.RxErr, Test: rxp.Cls.Test, Frag: rxp.Cls.Frag,
			WrongPort: rxp.Cls.WrongPort, BadMagic: rxp.Cls.BadMagic, IPOpt: rxp.Cls.IPOpt,
			MACMismatch: rxp.Cls.MacMismatch, Other: rxp.Cls.Other, Ctrl: rxp.Cls.Ctrl,
			SlowRxOverflow: rxp.Cls.SlowRxOverflow},
	}
	tb := e.info.TbFreqHz
	der := result.Derive(&c, sz.ipSize, tb)
	rec := &result.TrialRecord{
		SeqNo: seq, Phase: req.phase, RatePct: result.Pct(req.rate[d]), Valid: valid, Counted: counted,
		TrialID: int(tc.TrialID), DurationS: c.DurationS(tb), Counters: c, Derived: der,
		LatencyNs: result.Latency(&c, tb, e.calOffset(d, sz.ipSize)),
		Histogram: result.MakeHistogram(rxp.Rx.Hist, rxp.Rx.HistOffsetTb, rxp.Rx.HistShift, tb),
		Flags:     []string{}, Events: []result.EventRecord{},
	}
	rec.Pass = PassFor(req.phase, valid, &c, &der, e.cfg.LossMaxPct, req.pktLimit)
	rec.Params = e.params(sz, req)
	if der.Lost < 0 {
		rec.Flags = result.AddFlag(rec.Flags, result.FlagAnomaly)
	}
	if c.PauseRx > 0 {
		rec.Flags = result.AddFlag(rec.Flags, result.FlagPauseSeen)
	}
	if c.RxPkts > 0 && tc.SnapTb > c.RxLastTb && tb > 0 &&
		float64(tc.SnapTb-c.RxLastTb)/float64(tb) < rxLastNearSnap.Seconds() {
		msg := fmt.Sprintf("lần thử %d chiều %s: gói cuối tới sát lúc snapshot, có thể còn gói đang tới", seq, d)
		rec.Events = append(rec.Events, result.EventRecord{T: e.clk.Now().Format(time.RFC3339), Type: "warning", Detail: msg})
		e.warn(msg)
	}
	for _, w := range tc.Warnings {
		rec.Events = append(rec.Events, result.EventRecord{T: e.clk.Now().Format(time.RFC3339), Type: "warning", Detail: w})
	}
	for _, ev := range hwEvents {
		if ev.Port == tx || ev.Port == rx {
			rec.Events = append(rec.Events, eventRecord(ev))
		}
	}
	return rec
}

// PassFor là luật đạt/rớt theo pha, dùng chung với kiểm nhất quán.
func PassFor(phase string, valid bool, c *result.Counters, d *result.Derived, lossMaxPct float64, pktLimit uint64) bool {
	switch phase {
	case result.PhaseBackToBack:
		return valid && pktLimit > 0 && c.TxPkts == pktLimit && d.Lost == 0 && d.RxGood == pktLimit
	case result.PhaseBurst:
		return valid && c.TxPkts > 0 && d.Lost == 0
	}
	return result.Passes(valid, c, d, lossMaxPct)
}

func (e *Engine) params(sz *sizeRun, req *trialReq) *result.TrialParams {
	p := &result.TrialParams{PktLimit: req.pktLimit, BurstN: req.burstN, BurstPeriodNs: req.burstPer.Nanoseconds(),
		BcastN: sz.bcastN, DurationSetS: req.duration.Seconds(), ResetType: req.resetType}
	if req.rate2 > 0 {
		r2 := result.Pct(req.rate2)
		p.Rate2Pct = &r2
		p.Phase2S = req.phase2.Seconds()
	}
	return p
}

func (e *Engine) appendRecords(sz *sizeRun, out *trialOut, hwEvents []hw.Event) {
	e.withRes(func(r *result.Result) {
		for _, d := range sortedDirsB(out.recs) {
			dir := e.dirLocked(r, sz, d)
			dir.Trials = append(dir.Trials, out.recs[d])
		}
		for _, ev := range hwEvents {
			rec := eventRecord(ev)
			r.Results[sz.idx].Events = append(r.Results[sz.idx].Events, rec)
		}
	})
	e.update()
}

func sortedDirsB(m map[string]*result.TrialRecord) []string {
	out := make([]string, 0, len(m))
	for d := range m {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

func (e *Engine) publishTrialDone(sz *sizeRun, out *trialOut, req *trialReq) {
	dirs := map[string]any{}
	for d, r := range out.recs {
		dirs[d] = map[string]any{"rate_pct": r.RatePct, "valid": r.Valid, "pass": r.Pass, "counted": r.Counted,
			"tx_pkts": r.Counters.TxPkts, "rx_good": r.Derived.RxGood, "lost": r.Derived.Lost, "loss_pct": r.Derived.LossPct}
	}
	e.publish(EvTrialDone, map[string]any{"seq_no": out.seq, "phase": req.phase, "ip_size": sz.ipSize,
		"broadcast": sz.bcast, "directions": dirs})
}

// noteMonotonic gắn cờ non_monotonic khi một chiều đã rớt (counted) lại đạt ở mức cao hơn trong lần thử không chấm.
func (e *Engine) noteMonotonic(sz *sizeRun, out *trialOut) {
	for d, rec := range out.recs {
		if !sz.scorable[d] || !rec.Valid {
			continue
		}
		r := result.Milli(rec.RatePct)
		if out.counted[d] {
			if !rec.Pass {
				if mf, ok := sz.minFail[d]; !ok || r < mf {
					sz.minFail[d] = r
				}
			}
			continue
		}
		if !isRatePhase(rec.Phase) {
			continue
		}
		if mf, ok := sz.minFail[d]; ok && rec.Pass && r > mf {
			e.setVerdict(sz, d, func(v *result.Verdict) { v.Flags = result.AddFlag(v.Flags, result.FlagNonMonotonic) })
		}
	}
}

// isRatePhase: pha thuộc tìm throughput (so sánh mức có nghĩa).
func isRatePhase(phase string) bool {
	switch phase {
	case result.PhaseCoarse, result.PhaseFine, result.PhaseSearch, result.PhaseVerify:
		return true
	}
	return false
}

// calOffset trả offset hiệu chuẩn (ns) cho chiều và kích thước, nil nếu không có hoặc không hợp lệ.
func (e *Engine) calOffset(d string, ipSize int) *float64 {
	cal := e.res.Calibration
	if !cal.Valid {
		return nil
	}
	return result.CalibrationOffset(&cal, d, ipSize)
}
