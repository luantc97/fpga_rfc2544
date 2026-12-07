package engine

import (
	"math"

	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// DefaultLineRateMbps dùng cho ước lượng khi chưa biết tốc độ cổng.
const DefaultLineRateMbps = 10000

// Estimate trả cận trên thời gian bài đo (s) theo docs/05 §8, với tốc độ dây mặc định.
func Estimate(c *result.TestConfig) float64 { return EstimateLine(c, DefaultLineRateMbps) }

func ceilLog2(x float64) int {
	if x <= 1 {
		return 0
	}
	return int(math.Ceil(math.Log2(x)))
}

// EstimateLine trả cận trên thời gian bài đo (s). Mỗi lần thử ≈ độ dài + learning 1 s + drain 2 s + learn_wait_s +
// settle_s. Bài reset không tính thời gian chờ người vận hành ngoài reset_timeout_s.
func EstimateLine(c *result.TestConfig, lineRateMbps uint32) float64 {
	if lineRateMbps == 0 {
		lineRateMbps = DefaultLineRateMbps
	}
	over := float64(result.LearningS + result.DrainS + c.LearnWaitS + c.SettleS)
	trial := func(dur float64) float64 { return dur + over }
	nd := float64(len(c.Directions()))
	start, step, max := result.Milli(c.Rate.Start), result.Milli(c.Rate.Step), result.Milli(c.Rate.Max)

	tput := func() float64 {
		if c.Throughput.Search == result.SearchBinary {
			res := result.Milli(c.Throughput.ResolutionPct)
			steps := ceilLog2(float64(max-start)/float64(res)) + 1
			n := 1 + nd*float64(steps)
			return n*trial(float64(c.Throughput.SearchTrialS)) + nd*float64(1+maxVerifyRetries)*trial(float64(c.TrialS))
		}
		n := float64(len(LinearGrid(start, step, max)))
		if c.Rate.StepFine != nil {
			f := result.Milli(*c.Rate.StepFine)
			n += nd * float64((step-1)/f)
		}
		return n * trial(float64(c.TrialS))
	}

	perSize := func(ipSize int) float64 {
		switch c.Mode {
		case result.ModeThroughput:
			return tput()
		case result.ModeLatency:
			t := 0.0
			k := 1.0
			if c.Latency.RateFrom == result.RateFromThroughput {
				t = tput()
				k = nd
			}
			return t + k*float64(c.Latency.Repeats)*trial(float64(c.Latency.LatencyS))
		case result.ModeFrameLoss:
			n := 1 + math.Ceil(float64(max-start)/float64(step))
			return n * trial(float64(c.TrialS))
		case result.ModeBackToBack:
			nMax := B2BNMax(ipSize, lineRateMbps, c.BackToBack.B2BMaxS)
			res := B2BResolution(nMax)
			if c.BackToBack.ResolutionFrames != nil {
				res = *c.BackToBack.ResolutionFrames
			}
			n := 1 + nd*float64(ceilLog2(float64(nMax)/float64(res))+1)
			return float64(c.BackToBack.Repeats) * n * trial(float64(c.BackToBack.B2BMaxS+1))
		case result.ModeRecovery:
			t := 0.0
			if c.Recovery.ThroughputPct == nil {
				t = tput()
			}
			return t + nd*float64(c.Recovery.Repeats)*trial(float64(c.Recovery.OverloadS+c.Recovery.RecoverS))
		case result.ModeReset:
			t := 0.0
			if c.Reset.ThroughputPct == nil {
				t = tput()
			}
			return t + float64(len(c.Reset.ResetTypes))*trial(float64(c.Reset.ResetTimeoutS))
		case result.ModeBurst:
			maxNs := int64(c.Burst.BurstMaxPeriodUs) * 1000
			// Cận trên: độ phân giải nhỏ nhất ứng với chu kỳ = thời gian chùm nhỏ nhất.
			minB := c.Burst.BurstSizes[0]
			for _, b := range c.Burst.BurstSizes {
				if b < minB {
					minB = b
				}
			}
			res := BurstResolutionNs(BurstTimeNs(minB, ipSize, lineRateMbps), c.Burst.ResolutionPct)
			n := 2 + nd*float64(ceilLog2(float64(maxNs)/float64(res))+1)
			return float64(len(c.Burst.BurstSizes)) * n * trial(float64(c.TrialS))
		}
		return 0
	}

	sizes := c.IPSizes
	if c.Mode == result.ModeReset {
		sizes = []int{c.MinIPSize()}
	}
	total := 0.0
	for _, s := range sizes {
		total += perSize(s)
	}
	if c.BroadcastPct > 0 {
		total *= 2
	}
	return math.Ceil(total)
}
