package result

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"
)

// BuildSummary dựng `summary` từ kết luận các chiều (một dòng mỗi kích thước × lượt × chiều).
func BuildSummary(r *Result) []SummaryRow {
	rows := []SummaryRow{}
	for _, sr := range r.Results {
		for _, d := range []string{DirP1P2, DirP2P1} {
			dir, ok := sr.Directions[d]
			if !ok {
				continue
			}
			v := dir.Verdict
			row := SummaryRow{IPSize: sr.IPSize, FrameSize: sr.FrameSize, Direction: d, Broadcast: sr.Broadcast,
				Status: v.Status, Flags: append([]string{}, v.Flags...), MaxPassPct: v.MaxPassPct, L1Mbps: v.L1Mbps,
				IPMbps: v.IPMbps, FPS: v.FPS}
			if v.LatencyNsAtMax != nil {
				a := v.LatencyNsAtMax.Avg
				row.LatAvgNsAtMax = &a
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// ResultCSVHeader là cột của result.csv (docs/06 §3.1).
var ResultCSVHeader = []string{"test_id", "variant", "speed", "ip_version", "ip_size", "frame_size", "broadcast",
	"direction", "seq_no", "phase", "rate_pct", "valid", "pass", "counted",
	"tx_pkts", "rx_pkts", "rx_good", "lost", "loss_pct", "dup", "late", "late_old", "payload_err", "stale", "pause_rx",
	"bcast_tx", "bcast_rx",
	"tx_l1_mbps", "rx_l1_mbps", "rx_ip_mbps", "rx_fps", "lat_min_ns", "lat_avg_ns", "lat_max_ns", "lat_cal_min_ns",
	"lat_cal_avg_ns", "lat_cal_max_ns", "jit_avg_ns", "jit_max_ns", "verdict_status", "max_pass_pct"}

// SummaryCSVHeader là cột của summary.csv (docs/06 §3.2).
var SummaryCSVHeader = []string{"test_id", "variant", "speed", "ip_version", "ip_size", "frame_size", "broadcast",
	"direction", "status", "flags", "max_pass_pct", "l1_mbps", "ip_mbps", "fps", "lat_avg_ns_at_max"}

func f64(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

func pf(x *float64) string {
	if x == nil {
		return ""
	}
	return f64(*x)
}

func u64(x uint64) string { return strconv.FormatUint(x, 10) }

func bstr(b bool) string { return strconv.FormatBool(b) }

func ipVersion(r *Result) string {
	if r.Test.Config == nil {
		return ""
	}
	return strconv.Itoa(r.Test.Config.IPVersion)
}

func writeCSV(rows [][]string) []byte {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.WriteAll(rows) // ghi vào bộ đệm không lỗi
	return buf.Bytes()
}

// ResultCSV sinh result.csv: một dòng mỗi (lần thử, chiều), UTF-8, không BOM, dấu chấm thập phân.
func ResultCSV(r *Result) []byte {
	rows := [][]string{ResultCSVHeader}
	speed := r.Ports.P1.Speed
	for _, sr := range r.Results {
		for _, d := range []string{DirP1P2, DirP2P1} {
			dir, ok := sr.Directions[d]
			if !ok {
				continue
			}
			for _, t := range dir.Trials {
				var lr, lc MinAvgMax
				hasR, hasC := t.LatencyNs.Raw != nil, t.LatencyNs.Calibrated != nil
				if hasR {
					lr = *t.LatencyNs.Raw
				}
				if hasC {
					lc = *t.LatencyNs.Calibrated
				}
				opt := func(has bool, x float64) string {
					if !has {
						return ""
					}
					return f64(x)
				}
				rows = append(rows, []string{
					r.Test.ID, r.Device.Variant, speed, ipVersion(r), strconv.Itoa(sr.IPSize), strconv.Itoa(sr.FrameSize),
					bstr(sr.Broadcast), d, strconv.Itoa(t.SeqNo), t.Phase, f64(t.RatePct), bstr(t.Valid), bstr(t.Pass),
					bstr(t.Counted),
					u64(t.Counters.TxPkts), u64(t.Counters.RxPkts), u64(t.Derived.RxGood),
					strconv.FormatInt(t.Derived.Lost, 10), f64(t.Derived.LossPct), u64(t.Counters.Dup),
					u64(t.Counters.Late), u64(t.Counters.LateOld), u64(t.Counters.PayloadErr), u64(t.Counters.Stale),
					u64(t.Counters.PauseRx), u64(t.Counters.BcastTx), u64(t.Counters.BcastRx),
					f64(t.Derived.TxL1Mbps), f64(t.Derived.RxL1Mbps), f64(t.Derived.RxIPMbps), f64(t.Derived.RxFPS),
					opt(hasR, lr.Min), opt(hasR, lr.Avg), opt(hasR, lr.Max), opt(hasC, lc.Min), opt(hasC, lc.Avg),
					opt(hasC, lc.Max), pf(t.LatencyNs.JitterAvg), pf(t.LatencyNs.JitterMax),
					dir.Verdict.Status, pf(dir.Verdict.MaxPassPct),
				})
			}
		}
	}
	return writeCSV(rows)
}

// SummaryCSV sinh summary.csv. Cờ nối bằng ';'.
func SummaryCSV(r *Result) []byte {
	rows := [][]string{SummaryCSVHeader}
	speed := r.Ports.P1.Speed
	for _, s := range r.Summary {
		rows = append(rows, []string{r.Test.ID, r.Device.Variant, speed, ipVersion(r), strconv.Itoa(s.IPSize),
			strconv.Itoa(s.FrameSize), bstr(s.Broadcast), s.Direction, s.Status, strings.Join(s.Flags, ";"),
			pf(s.MaxPassPct), pf(s.L1Mbps), pf(s.IPMbps), pf(s.FPS), pf(s.LatAvgNsAtMax)})
	}
	return writeCSV(rows)
}
