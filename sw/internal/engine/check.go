package engine

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"sort"

	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// Mismatch là một chỗ kết quả không khớp với giá trị tính lại từ số đếm thô.
type Mismatch struct {
	Path string `json:"path"`
	Want string `json:"want"`
	Got  string `json:"got"`
}

func (m Mismatch) String() string {
	return fmt.Sprintf("%s: tính lại %s, file ghi %s", m.Path, m.Want, m.Got)
}

type checker struct {
	r   *result.Result
	out []Mismatch
}

func (c *checker) diff(path string, want, got any) {
	if !reflect.DeepEqual(want, got) {
		c.out = append(c.out, Mismatch{Path: path, Want: show(want), Got: show(got)})
	}
}

func (c *checker) near(path string, want, got float64) {
	if math.Abs(want-got) > 1e-9*math.Max(1, math.Abs(want)) {
		c.out = append(c.out, Mismatch{Path: path, Want: show(want), Got: show(got)})
	}
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// Check tính lại mọi giá trị suy ra và mọi kết luận của một kết quả từ số đếm thô (docs/06 §1: "từ trials tính lại
// được mọi kết luận") và trả các chỗ không khớp. Rỗng = nhất quán. Dùng để phát hiện kết quả bị sửa tay.
func Check(r *result.Result) []Mismatch {
	c := &checker{r: r}
	if r.Test.Config == nil {
		return []Mismatch{{Path: "test.config", Want: "cấu hình", Got: "null"}}
	}
	cfg := r.Test.Config
	tb := r.Device.TBFreqHz
	line := r.Ports.P1.LineRateMbps
	for i := range r.Results {
		sr := &r.Results[i]
		base := fmt.Sprintf("results[%d]", i)
		c.diff(base+".frame_size", result.FrameSize(sr.IPSize), sr.FrameSize)
		dirs := sortedKeys(sr.Directions)
		for _, d := range dirs {
			dir := sr.Directions[d]
			for k, t := range dir.Trials {
				p := fmt.Sprintf("%s.directions.%s.trials[%d]", base, d, k)
				want := result.Derive(&t.Counters, sr.IPSize, tb)
				c.diff(p+".derived", want, t.Derived)
				var limit uint64
				if t.Params != nil {
					limit = t.Params.PktLimit
				}
				c.diff(p+".pass", PassFor(t.Phase, t.Valid, &t.Counters, &want, cfg.LossMaxPct, limit), t.Pass)
				var off *float64
				if r.Calibration.Valid {
					off = result.CalibrationOffset(&r.Calibration, d, sr.IPSize)
				}
				c.diff(p+".latency_ns", result.Latency(&t.Counters, tb, off), t.LatencyNs)
			}
			if measuresThroughput(cfg) {
				c.checkVerdict(base+".directions."+d+".verdict", cfg, sr, dir, line)
			}
		}
		c.checkModeResult(base+".mode_result", cfg, sr, line, tb)
	}
	c.diff("summary", result.BuildSummary(r), r.Summary)
	return c.out
}

func sortedKeys[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// measuresThroughput cho biết bài đo có tìm throughput (kết luận verdict có nghĩa).
func measuresThroughput(c *result.TestConfig) bool {
	switch c.Mode {
	case result.ModeThroughput:
		return true
	case result.ModeLatency:
		return c.Latency.RateFrom == result.RateFromThroughput
	case result.ModeRecovery:
		return c.Recovery.ThroughputPct == nil
	case result.ModeReset:
		return c.Reset.ThroughputPct == nil
	}
	return false
}

// RecomputeVerdict tính lại kết luận throughput một chiều từ chuỗi lần thử (docs/05 §4). given là kết luận đã ghi
// (để giữ trạng thái không suy ra được từ lần thử: no_path, mtu_exceeded, invalid khi bài dừng giữa chừng).
func RecomputeVerdict(cfg *result.TestConfig, trials []*result.TrialRecord, given result.Verdict, th result.Theory,
	ipSize int, line uint32) result.Verdict {
	start, max := result.Milli(cfg.Rate.Start), result.Milli(cfg.Rate.Max)
	v := result.Verdict{Flags: []string{}}
	var counted []*result.TrialRecord
	minFail := int64(-1)
	for _, t := range trials {
		if !isRatePhase(t.Phase) {
			continue
		}
		r := result.Milli(t.RatePct)
		if t.Counted && t.Valid {
			counted = append(counted, t)
			if !t.Pass && (minFail < 0 || r < minFail) {
				minFail = r
			}
		} else if t.Valid && t.Pass && minFail >= 0 && r > minFail {
			v.Flags = result.AddFlag(v.Flags, result.FlagNonMonotonic)
		}
		if result.HasFlag(t.Flags, result.FlagNeighborChanged) {
			v.Flags = result.AddFlag(v.Flags, result.FlagNeighborChanged)
		}
	}
	setMax := func(m int64) {
		x := result.Pct(m)
		v.MaxPassPct = &x
	}
	switch {
	case len(counted) == 0 || given.Status == result.VerdictInvalid:
		v.Status = given.Status
		if given.Status == result.VerdictInvalid || len(counted) == 0 {
			v.MaxPassPct = nil
		}
	case cfg.Throughput.Search == result.SearchBinary:
		var final *int64
		var lastVerifyFail int64 = -1
		atMaxSearch := false
		for _, t := range counted {
			r := result.Milli(t.RatePct)
			switch t.Phase {
			case result.PhaseSearch:
				if r == max && t.Pass {
					atMaxSearch = true
				}
			case result.PhaseVerify:
				if t.Pass {
					rr := r
					final = &rr
				} else {
					lastVerifyFail = r
					v.Flags = result.AddFlag(v.Flags, result.FlagUnstable)
				}
			}
		}
		switch {
		case final != nil && atMaxSearch && *final == max:
			v.Status = result.VerdictAtMax
			setMax(*final)
		case final != nil:
			v.Status = result.VerdictOK
			setMax(*final)
		case lastVerifyFail == start:
			v.Status = result.VerdictBelowStart
		default:
			v.Status = result.VerdictInvalid
		}
	default: // linear
		var lastPass *int64
		coarseFail := false
		for _, t := range counted {
			r := result.Milli(t.RatePct)
			if t.Pass {
				if lastPass == nil || r > *lastPass {
					rr := r
					lastPass = &rr
				}
			} else if t.Phase == result.PhaseCoarse {
				coarseFail = true
			}
		}
		switch {
		case !coarseFail && lastPass != nil:
			v.Status = result.VerdictAtMax
			setMax(*lastPass)
		case lastPass == nil:
			v.Status = result.VerdictBelowStart
		default:
			v.Status = result.VerdictOK
			setMax(*lastPass)
		}
	}
	for _, f := range given.Flags { // cờ chỉ phần engine biết lúc chạy
		if f == result.FlagNeighborChanged && v.Status == result.VerdictInvalid {
			v.Flags = result.AddFlag(v.Flags, f)
		}
	}
	FinishVerdict(&v, trials, th)
	result.VerdictRates(&v, ipSize, line)
	return v
}

func (c *checker) checkVerdict(path string, cfg *result.TestConfig, sr *result.SizeResult, dir *result.Direction, line uint32) {
	want := RecomputeVerdict(cfg, dir.Trials, dir.Verdict, sr.Theory, sr.IPSize, line)
	got := dir.Verdict
	sort.Strings(want.Flags)
	gf := append([]string{}, got.Flags...)
	sort.Strings(gf)
	got.Flags = gf
	if got.Flags == nil {
		got.Flags = []string{}
	}
	c.diff(path, want, got)
}

func (c *checker) checkModeResult(path string, cfg *result.TestConfig, sr *result.SizeResult, line uint32, tb uint64) {
	if len(sr.ModeResult) == 0 {
		return
	}
	switch cfg.Mode {
	case result.ModeFrameLoss:
		var got map[string]*result.FrameLossResult
		if json.Unmarshal(sr.ModeResult, &got) != nil {
			c.diff(path, "frame_loss", string(sr.ModeResult))
			return
		}
		for _, d := range sortedKeys(sr.Directions) {
			want := &result.FrameLossResult{Points: []result.FrameLossPoint{}}
			for _, t := range sr.Directions[d].Trials {
				if t.Phase == result.PhaseFrameLoss && t.Counted && t.Valid {
					want.Points = append(want.Points, result.FrameLossPoint{SeqNo: t.SeqNo, RatePct: t.RatePct, LossPct: t.Derived.LossPct})
				}
			}
			c.diff(path+"."+d, want, got[d])
		}
	case result.ModeBackToBack:
		var got map[string]*result.B2BResult
		if json.Unmarshal(sr.ModeResult, &got) != nil {
			c.diff(path, "back_to_back", string(sr.ModeResult))
			return
		}
		for _, d := range sortedKeys(got) {
			b := got[d]
			want := *b
			want.Repeats = append([]result.B2BRepeat{}, b.Repeats...)
			FinishB2B(&want)
			c.diff(path+"."+d, &want, b)
			// Mỗi lần lặp: số khung = N lớn nhất đã đạt trong các lần thử được chấm (0 nếu không).
			c.checkB2BTrials(path+"."+d, sr.Directions[d], b)
		}
	case result.ModeLatency:
		var got map[string]*result.LatencyResult
		if json.Unmarshal(sr.ModeResult, &got) != nil {
			c.diff(path, "latency", string(sr.ModeResult))
			return
		}
		for _, d := range sortedKeys(got) {
			l := got[d]
			want := *l
			want.Repeats = []result.LatencyRepeat{}
			if dir, ok := sr.Directions[d]; ok {
				for _, t := range dir.Trials {
					if t.Phase == result.PhaseLatency && t.Counted {
						want.Repeats = append(want.Repeats, latencyRepeat(t.SeqNo, t))
					}
				}
			}
			want.Status = result.VerdictNotMeasured
			FinishLatency(&want, sr.IPSize, line)
			c.diff(path+"."+d, &want, l)
		}
	case result.ModeRecovery:
		var got map[string]*result.RecoveryResult
		if json.Unmarshal(sr.ModeResult, &got) != nil {
			c.diff(path, "recovery", string(sr.ModeResult))
			return
		}
		for _, d := range sortedKeys(got) {
			x := got[d]
			want := *x
			want.Repeats = []result.RecoveryRepeat{}
			want.Flags = []string{}
			if dir, ok := sr.Directions[d]; ok {
				for _, t := range dir.Trials {
					if t.Phase == result.PhaseRecovery && t.Counted {
						want.Repeats = append(want.Repeats, RecoveryRepeatOf(t.SeqNo, t, tb))
					}
				}
			}
			want.ATb, want.BTb = 0, 0
			FinishRecovery(&want)
			c.diff(path+"."+d, &want, x)
		}
	case result.ModeBurst:
		var got map[string]*result.BurstResult
		if json.Unmarshal(sr.ModeResult, &got) != nil {
			c.diff(path, "burst", string(sr.ModeResult))
			return
		}
		for _, d := range sortedKeys(got) {
			dir := sr.Directions[d]
			for k, bs := range got[d].Sizes {
				want := BurstFromTrials(dir, bs.BurstSize, int64(bs.BurstTimeNs))
				c.diff(fmt.Sprintf("%s.%s.sizes[%d]", path, d, k), want, bs)
			}
		}
	}
}

func (c *checker) checkB2BTrials(path string, dir *result.Direction, b *result.B2BResult) {
	if dir == nil {
		return
	}
	// Chia các lần thử được chấm thành từng lần lặp: mỗi lần lặp bắt đầu bằng lần thử N_max.
	var reps [][]*result.TrialRecord
	for _, t := range dir.Trials {
		if t.Phase != result.PhaseBackToBack || !t.Counted || !t.Valid {
			continue
		}
		if t.Params != nil && t.Params.PktLimit == b.NMax {
			reps = append(reps, nil)
		}
		if len(reps) == 0 {
			reps = append(reps, nil)
		}
		reps[len(reps)-1] = append(reps[len(reps)-1], t)
	}
	if len(reps) != len(b.Repeats) {
		c.diff(path+".repeats", len(reps), len(b.Repeats))
		return
	}
	for i, ts := range reps {
		var best uint64
		atMax := false
		for _, t := range ts {
			if t.Pass && t.Params != nil && t.Params.PktLimit > best {
				best = t.Params.PktLimit
			}
		}
		atMax = best == b.NMax && best > 0
		c.diff(fmt.Sprintf("%s.repeats[%d]", path, i), result.B2BRepeat{Frames: best, AtMax: atMax, Trials: len(ts)}, b.Repeats[i])
	}
}

// BurstFromTrials tính lại kết quả một cỡ chùm từ các lần thử được chấm của chiều.
func BurstFromTrials(dir *result.Direction, burstSize int, btNs int64) result.BurstSizeResult {
	out := result.BurstSizeResult{BurstSize: burstSize, BurstTimeNs: float64(btNs), Status: result.BurstNotFound}
	if dir == nil {
		return out
	}
	best := int64(-1)
	for _, t := range dir.Trials {
		if t.Phase != result.PhaseBurst || !t.Counted || !t.Pass || t.Params == nil || int(t.Params.BurstN) != burstSize {
			continue
		}
		if best < 0 || t.Params.BurstPeriodNs < best {
			best = t.Params.BurstPeriodNs
		}
	}
	if best < 0 {
		return out
	}
	out.Status = result.BurstOK
	if best <= btNs {
		out.Status = result.BurstLineRate
	}
	mp := float64(best)
	gap := float64(best - btNs)
	out.MinPeriodNs, out.MinGapNs = &mp, &gap
	return out
}
