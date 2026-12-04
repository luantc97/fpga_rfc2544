package result

import (
	"math"
	"sort"
	"strconv"
)

// Các công thức chấm dùng chung cho engine, kiểm nhất quán và bản tham chiếu (docs/02 §4.2, docs/05 §3).

// DurationS trả độ dài đo được của lần thử (s).
func (c *Counters) DurationS(tbFreqHz uint64) float64 {
	if tbFreqHz == 0 || c.EndTb <= c.StartTb {
		return 0
	}
	return float64(c.EndTb-c.StartTb) / float64(tbFreqHz)
}

// Derive tính giá trị suy ra của một chiều từ số đếm thô.
func Derive(c *Counters, ipSize int, tbFreqHz uint64) Derived {
	var d Derived
	sub := c.Dup + c.PayloadErr
	if c.RxPkts >= sub {
		d.RxGood = c.RxPkts - sub
	}
	d.Lost = int64(c.TxPkts) - int64(d.RxGood)
	if c.TxPkts > 0 {
		d.LossPct = 100 * float64(d.Lost) / float64(c.TxPkts)
	}
	dur := c.DurationS(tbFreqHz)
	if dur > 0 {
		wire := float64(WireBytes(ipSize)) * 8
		txWire := float64(c.TxPkts) - float64(c.InjDrop) + float64(c.InjDup) + float64(c.BcastTx)
		d.TxL1Mbps = txWire * wire / dur / 1e6
		d.RxL1Mbps = (float64(d.RxGood) + float64(c.BcastRx)) * wire / dur / 1e6
		d.RxIPMbps = float64(d.RxGood) * float64(ipSize) * 8 / dur / 1e6
		d.RxFPS = float64(d.RxGood) / dur
	}
	return d
}

// Passes cho biết chiều đạt ở lần thử (docs/05 §2): hợp lệ, tx_pkts > 0, lost ≥ 0, loss_pct ≤ loss_max_pct.
func Passes(valid bool, c *Counters, d *Derived, lossMaxPct float64) bool {
	return valid && c.TxPkts > 0 && d.Lost >= 0 && d.LossPct <= lossMaxPct
}

// TicksToNs đổi tick timebase sang ns.
func TicksToNs(ticks float64, tbFreqHz uint64) float64 {
	if tbFreqHz == 0 {
		return 0
	}
	return ticks * 1e9 / float64(tbFreqHz)
}

// Latency tính latency thô / đã hiệu chuẩn (ns) và jitter. offsetNs nil = không có hiệu chuẩn.
func Latency(c *Counters, tbFreqHz uint64, offsetNs *float64) LatencyNs {
	var l LatencyNs
	if c.LatCount == 0 {
		return l
	}
	raw := MinAvgMax{
		Min: TicksToNs(float64(c.LatMin), tbFreqHz),
		Avg: TicksToNs(float64(c.LatSum)/float64(c.LatCount), tbFreqHz),
		Max: TicksToNs(float64(c.LatMax), tbFreqHz),
	}
	l.Raw = &raw
	if offsetNs != nil {
		cal := MinAvgMax{Min: raw.Min - *offsetNs, Avg: raw.Avg - *offsetNs, Max: raw.Max - *offsetNs}
		l.Calibrated = &cal
	}
	if c.JitCount > 0 {
		ja := TicksToNs(float64(c.JitSum)/float64(c.JitCount), tbFreqHz)
		jm := TicksToNs(float64(c.JitMax), tbFreqHz)
		l.JitterAvg, l.JitterMax = &ja, &jm
	}
	return l
}

// MakeHistogram dựng khối histogram từ 64 bin thô.
func MakeHistogram(bins [HistBins]uint64, offsetTb uint32, shift uint8, tbFreqHz uint64) Histogram {
	h := Histogram{
		OffsetNs:  TicksToNs(float64(offsetTb), tbFreqHz),
		BinNs:     TicksToNs(float64(uint64(1)<<shift), tbFreqHz),
		Underflow: bins[0],
		Overflow:  bins[HistBins-1],
		Bins:      make([]uint64, HistBins-2),
	}
	copy(h.Bins, bins[1:HistBins-1])
	return h
}

// CalibrationOffset trả offset (ns) cho chiều và ip_size: đúng kích thước nếu có, không thì nội suy tuyến tính giữa
// hai kích thước gần nhất, ngoài khoảng thì lấy kích thước biên (docs/05 §7). nil nếu không có số liệu.
func CalibrationOffset(cal *Calibration, dir string, ipSize int) *float64 {
	if cal == nil || cal.LatencyOffsetNs == nil {
		return nil
	}
	m := cal.LatencyOffsetNs[dir]
	if len(m) == 0 {
		return nil
	}
	type pt struct {
		s int
		v float64
	}
	pts := make([]pt, 0, len(m))
	for k, v := range m {
		s, err := strconv.Atoi(k)
		if err != nil {
			continue
		}
		pts = append(pts, pt{s, v})
	}
	if len(pts) == 0 {
		return nil
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i].s < pts[j].s })
	var v float64
	switch {
	case ipSize <= pts[0].s:
		v = pts[0].v
	case ipSize >= pts[len(pts)-1].s:
		v = pts[len(pts)-1].v
	default:
		for i := 1; i < len(pts); i++ {
			if ipSize <= pts[i].s {
				a, b := pts[i-1], pts[i]
				v = a.v + (b.v-a.v)*float64(ipSize-a.s)/float64(b.s-a.s)
				break
			}
		}
	}
	return &v
}

// MaxPPS trả số khung/s tối đa ở line rate (L1).
func MaxPPS(ipSize int, lineRateMbps uint32) float64 {
	return float64(lineRateMbps) * 1e6 / (float64(WireBytes(ipSize)) * 8)
}

// MACLimitPct trả % line rate tối đa mà giao diện AXIS DW byte ở portClkHz chở được với một khung mỗi beat
// (docs/03 §7.1). 100 nếu không bị giới hạn hoặc thiếu số liệu.
func MACLimitPct(ipSize int, dw int, portClkHz uint32, lineRateMbps uint32) float64 {
	if dw <= 0 || portClkHz == 0 || lineRateMbps == 0 {
		return 100
	}
	l := ipSize + 14
	beats := uint64((l + dw - 1) / dw)
	wireBits := uint64(WireBytes(ipSize)) * 8
	// Giới hạn khi số khung/s giao diện chở được (clk / beats) < số khung/s ở line rate; so bằng số nguyên.
	if uint64(portClkHz)*wireBits >= uint64(lineRateMbps)*1000000*beats {
		return 100
	}
	p := 100 * float64(portClkHz) * float64(wireBits) / (float64(lineRateMbps) * 1e6 * float64(beats))
	return math.Floor(p*1000) / 1000
}

// MakeTheory dựng khối theory cho một kích thước.
func MakeTheory(ipSize int, lineRateMbps uint32, dw int, portClkHz uint32) Theory {
	pps := MaxPPS(ipSize, lineRateMbps)
	lim := MACLimitPct(ipSize, dw, portClkHz, lineRateMbps)
	return Theory{
		MaxPPS:     math.Round(pps*1000) / 1000,
		MaxIPMbps:  math.Round(pps*float64(ipSize)*8/1e6*1000) / 1000,
		MACLimited: lim < 100,
		MaxPct:     lim,
	}
}

// VerdictRates điền l1_mbps, ip_mbps, fps của kết luận từ max_pass_pct (theo tốc độ đặt, không theo số đo).
func VerdictRates(v *Verdict, ipSize int, lineRateMbps uint32) {
	v.L1Mbps, v.IPMbps, v.FPS = nil, nil, nil
	if v.MaxPassPct == nil {
		return
	}
	p := *v.MaxPassPct / 100
	l1 := round3(float64(lineRateMbps) * p)
	fps := round3(MaxPPS(ipSize, lineRateMbps) * p)
	ip := round3(MaxPPS(ipSize, lineRateMbps) * p * float64(ipSize) * 8 / 1e6)
	v.L1Mbps, v.IPMbps, v.FPS = &l1, &ip, &fps
}

func round3(x float64) float64 { return math.Round(x*1000) / 1000 }

// AddFlag thêm cờ nếu chưa có (giữ thứ tự thêm).
func AddFlag(flags []string, f string) []string {
	for _, x := range flags {
		if x == f {
			return flags
		}
	}
	return append(flags, f)
}

// HasFlag cho biết có cờ f.
func HasFlag(flags []string, f string) bool {
	for _, x := range flags {
		if x == f {
			return true
		}
	}
	return false
}
