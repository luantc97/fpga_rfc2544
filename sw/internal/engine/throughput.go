package engine

import (
	"context"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// throughput chạy mode throughput cho một kích thước.
func (e *Engine) throughput(ctx context.Context, sz *sizeRun) error {
	return e.measureThroughput(ctx, sz)
}

// measureThroughput chạy thăm dò + tìm throughput (linear hoặc binary) và ghi kết luận từng chiều (docs/05 §4).
func (e *Engine) measureThroughput(ctx context.Context, sz *sizeRun) error {
	for _, d := range sz.dirs {
		if sz.scorable[d] {
			e.setVerdict(sz, d, func(v *result.Verdict) { v.Status = statusPending })
		}
	}
	var err error
	if e.cfg.Throughput.Search == result.SearchBinary {
		err = e.binarySearch(ctx, sz)
	} else {
		err = e.linearScan(ctx, sz)
	}
	if err == nil {
		e.finishVerdicts(sz)
	}
	return err
}

// allRates trả map mọi chiều hoạt động → r (mọi chiều cùng phát, tải đối xứng).
func (e *Engine) allRates(sz *sizeRun, r int64) map[string]int64 {
	m := map[string]int64{}
	for _, d := range sz.dirs {
		m[d] = r
	}
	return m
}

// LinearGrid trả lưới thô R của docs/05 §4.2 (milli).
func LinearGrid(start, step, max int64) []int64 {
	var R []int64
	for r := start; r <= max; r += step {
		R = append(R, r)
	}
	if len(R) == 0 || R[len(R)-1] < max {
		R = append(R, max)
	}
	return R
}

func (e *Engine) linearScan(ctx context.Context, sz *sizeRun) error {
	cfg := e.cfg
	start, step, max := result.Milli(cfg.Rate.Start), result.Milli(cfg.Rate.Step), result.Milli(cfg.Rate.Max)
	trialDur := time.Duration(cfg.TrialS) * time.Second
	lastPass := map[string]*int64{}
	firstFail := map[string]*int64{}

	for _, r := range LinearGrid(start, step, max) {
		counted := map[string]bool{}
		any := false
		for _, d := range sz.dirs {
			if sz.scorable[d] && firstFail[d] == nil {
				counted[d] = true
				any = true
			}
		}
		if !any {
			break
		}
		out, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseCoarse, rate: e.allRates(sz, r), counted: counted,
			duration: trialDur, rule: ruleLoss})
		if err != nil {
			return err
		}
		for _, d := range sz.dirs {
			if !out.counted[d] {
				continue
			}
			rr := r
			if out.pass(d) {
				lastPass[d] = &rr
			} else {
				firstFail[d] = &rr
			}
		}
	}

	if cfg.Rate.StepFine != nil {
		fine := result.Milli(*cfg.Rate.StepFine)
		F := map[string]map[int64]bool{}
		set := map[int64]bool{}
		for _, d := range sz.dirs {
			if !sz.scorable[d] || lastPass[d] == nil || firstFail[d] == nil {
				continue
			}
			F[d] = map[int64]bool{}
			for r := *lastPass[d] + fine; r < *firstFail[d]; r += fine {
				F[d][r] = true
				set[r] = true
			}
		}
		levels := sortedLevels(set)
		fineDone := map[string]bool{}
		for _, r := range levels {
			counted := map[string]bool{}
			any := false
			for _, d := range sz.dirs {
				if F[d][r] && !fineDone[d] {
					counted[d] = true
					any = true
				}
			}
			if !any {
				continue // mọi chiều cần mức này đã chốt
			}
			out, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseFine, rate: e.allRates(sz, r), counted: counted,
				duration: trialDur, rule: ruleLoss})
			if err != nil {
				return err
			}
			for _, d := range sz.dirs {
				if !out.counted[d] {
					continue
				}
				rr := r
				if out.pass(d) {
					lastPass[d] = &rr
				} else {
					fineDone[d] = true
				}
			}
		}
	}

	for _, d := range sz.dirs {
		if !sz.scorable[d] {
			continue
		}
		lp, ff := lastPass[d], firstFail[d]
		e.setVerdict(sz, d, func(v *result.Verdict) {
			switch {
			case ff == nil && lp != nil:
				v.Status = result.VerdictAtMax
				x := result.Pct(*lp)
				v.MaxPassPct = &x
			case lp == nil:
				v.Status = result.VerdictBelowStart
				v.MaxPassPct = nil
			default:
				v.Status = result.VerdictOK
				x := result.Pct(*lp)
				v.MaxPassPct = &x
			}
		})
	}
	return nil
}

func sortedLevels(set map[int64]bool) []int64 {
	out := make([]int64, 0, len(set))
	for r := range set {
		out = append(out, r)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// MidMilli trả (lo + hi) / 2 làm tròn 0,001 (nửa lên).
func MidMilli(lo, hi int64) int64 { return (lo + hi + 1) / 2 }

const maxVerifyRetries = 3

func (e *Engine) binarySearch(ctx context.Context, sz *sizeRun) error {
	cfg := e.cfg
	start, max := result.Milli(cfg.Rate.Start), result.Milli(cfg.Rate.Max)
	res := result.Milli(cfg.Throughput.ResolutionPct)
	searchDur := time.Duration(cfg.Throughput.SearchTrialS) * time.Second
	trialDur := time.Duration(cfg.TrialS) * time.Second

	lo := map[string]*int64{}
	hi := map[string]int64{}
	atMax := map[string]bool{}
	for _, d := range sz.dirs {
		hi[d] = max
	}

	// Thử ở max.
	counted := map[string]bool{}
	for _, d := range sz.dirs {
		counted[d] = true
	}
	out, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseSearch, rate: e.allRates(sz, max), counted: counted,
		duration: searchDur, rule: ruleLoss})
	if err != nil {
		return err
	}
	for _, d := range sz.dirs {
		if out.counted[d] && out.pass(d) {
			atMax[d] = true
			m := max
			lo[d] = &m
		}
	}
	loEff := func(d string) int64 {
		if lo[d] == nil {
			return start
		}
		return *lo[d]
	}

	for {
		best := ""
		var bestW int64
		for _, d := range sz.dirs {
			if !sz.scorable[d] || atMax[d] {
				continue
			}
			w := hi[d] - loEff(d)
			if w > res && w > bestW {
				best, bestW = d, w
			}
		}
		if best == "" {
			break
		}
		r := MidMilli(loEff(best), hi[best])
		counted := map[string]bool{}
		for _, d := range sz.dirs {
			if !sz.scorable[d] || atMax[d] {
				continue
			}
			inLo := (lo[d] == nil && r >= start) || (lo[d] != nil && r > *lo[d])
			if inLo && r < hi[d] {
				counted[d] = true
			}
		}
		out, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseSearch, rate: e.allRates(sz, r), counted: counted,
			duration: searchDur, rule: ruleLoss})
		if err != nil {
			return err
		}
		for _, d := range sz.dirs {
			if !out.counted[d] {
				continue
			}
			rr := r
			if out.pass(d) {
				lo[d] = &rr
			} else {
				hi[d] = r
			}
		}
	}

	// Chốt: chạy lại mỗi lo[d] với trial_s.
	target := map[string]int64{}
	retries := map[string]int{}
	pending := map[string]bool{}
	final := map[string]*int64{}
	status := map[string]string{}
	unstable := map[string]bool{}
	for _, d := range sz.dirs {
		if !sz.scorable[d] {
			continue
		}
		target[d] = loEff(d)
		pending[d] = true
	}
	for len(pending) > 0 {
		set := map[int64]bool{}
		for d := range pending {
			set[target[d]] = true
		}
		for _, r := range sortedLevels(set) {
			counted := map[string]bool{}
			for _, d := range sz.dirs {
				if pending[d] && target[d] == r {
					counted[d] = true
				}
			}
			out, err := e.runTrial(ctx, sz, &trialReq{phase: result.PhaseVerify, rate: e.allRates(sz, r), counted: counted,
				duration: trialDur, rule: ruleLoss})
			if err != nil {
				return err
			}
			for _, d := range sz.dirs {
				if !counted[d] {
					continue
				}
				if !out.counted[d] { // không chấm được (không nên xảy ra sau thăm dò)
					delete(pending, d)
					continue
				}
				if out.pass(d) {
					rr := r
					final[d] = &rr
					delete(pending, d)
					continue
				}
				unstable[d] = true
				if r <= start {
					status[d] = result.VerdictBelowStart
					delete(pending, d)
					continue
				}
				retries[d]++
				if retries[d] > maxVerifyRetries {
					status[d] = result.VerdictInvalid
					delete(pending, d)
					continue
				}
				nt := r - res
				if nt < start {
					nt = start
				}
				target[d] = nt
			}
		}
	}

	for _, d := range sz.dirs {
		if !sz.scorable[d] {
			continue
		}
		f, st, un, am := final[d], status[d], unstable[d], atMax[d]
		e.setVerdict(sz, d, func(v *result.Verdict) {
			v.MaxPassPct = nil
			switch {
			case f != nil && am && *f == max:
				v.Status = result.VerdictAtMax
			case f != nil:
				v.Status = result.VerdictOK
			case st != "":
				v.Status = st
			default:
				v.Status = result.VerdictInvalid
			}
			if f != nil {
				x := result.Pct(*f)
				v.MaxPassPct = &x
			}
			if un {
				v.Flags = result.AddFlag(v.Flags, result.FlagUnstable)
			}
		})
	}
	return nil
}

// finishVerdicts gắn cờ tổng hợp từ các lần thử (anomaly, pause_seen, mac_limited) và latency ở mức đạt cao nhất.
func (e *Engine) finishVerdicts(sz *sizeRun) {
	e.withRes(func(r *result.Result) {
		for _, d := range sz.dirs {
			dir := e.dirLocked(r, sz, d)
			FinishVerdict(&dir.Verdict, dir.Trials, sz.theory)
			result.VerdictRates(&dir.Verdict, sz.ipSize, e.line)
		}
	})
	e.update()
}

// FinishVerdict gắn cờ tổng hợp và latency_ns_at_max cho một kết luận throughput (dùng chung với kiểm nhất quán).
func FinishVerdict(v *result.Verdict, trials []*result.TrialRecord, th result.Theory) {
	for _, t := range trials {
		if !isRatePhase(t.Phase) {
			continue
		}
		if t.Counted && t.Valid && t.Derived.Lost < 0 {
			v.Flags = result.AddFlag(v.Flags, result.FlagAnomaly)
		}
		if t.Counters.PauseRx > 0 {
			v.Flags = result.AddFlag(v.Flags, result.FlagPauseSeen)
		}
	}
	if th.MACLimited {
		v.Flags = result.AddFlag(v.Flags, result.FlagMACLimited)
	}
	v.LatencyNsAtMax = nil
	if v.MaxPassPct == nil {
		return
	}
	for i := len(trials) - 1; i >= 0; i-- {
		t := trials[i]
		if isRatePhase(t.Phase) && t.Counted && t.Pass && t.RatePct == *v.MaxPassPct {
			l := t.LatencyNs.Calibrated
			if l == nil {
				l = t.LatencyNs.Raw
			}
			if l != nil {
				c := *l
				v.LatencyNsAtMax = &c
			}
			return
		}
	}
}
