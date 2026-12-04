package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// CalibrationTable là bảng hiệu chuẩn latency lưu bền (docs/05 §7):
// OffsetNs[speed][chiều][ip_size] = lat_min thô (ns) đo với cáp nối thẳng.
type CalibrationTable struct {
	BuildID   uint32                                   `json:"build_id"`
	Variant   string                                   `json:"variant"`
	UpdatedAt string                                   `json:"updated_at"`
	OffsetNs  map[string]map[string]map[string]float64 `json:"offset_ns"`
}

// DefaultCalibrationSizes là bộ kích thước hiệu chuẩn mặc định.
var DefaultCalibrationSizes = []int{64, 128, 256, 512, 1024, 1500, 1600}

// Thông số lần thử hiệu chuẩn.
const (
	calibrationRatePct = 10
	calibrationTrialS  = 5
)

// calibrationBlock dựng khối calibration của kết quả cho mode cổng hiện tại.
func (e *Engine) calibrationBlock() result.Calibration {
	speed := string(e.ports[hw.P1].Speed)
	c := result.Calibration{Speed: speed, LatencyOffsetNs: map[string]map[string]float64{}}
	t := e.opts.Calibration
	if t == nil {
		c.Warning = "chưa hiệu chuẩn latency"
		return c
	}
	c.BuildID = t.BuildID
	m, ok := t.OffsetNs[speed]
	switch {
	case t.BuildID != e.info.BuildID || t.Variant != string(e.info.Variant):
		c.Warning = "hiệu chuẩn cũ (khác BUILD_ID hoặc bản)"
	case !ok || len(m) == 0:
		c.Warning = "thiếu hiệu chuẩn cho mode " + speed
	default:
		c.Valid = true
	}
	for d, sizes := range m {
		c.LatencyOffsetNs[d] = map[string]float64{}
		for s, v := range sizes {
			c.LatencyOffsetNs[d][s] = v
		}
	}
	return c
}

// Calibrate chạy hiệu chuẩn latency (docs/05 §7): mỗi ip_size ở 10 % trong 5 s, bidir; lưu lat_min thô mỗi chiều vào
// bảng (giữ các mode khác của bảng cũ nếu cùng BUILD_ID và bản). sizes rỗng = DefaultCalibrationSizes.
func Calibrate(ctx context.Context, h hw.HW, old *CalibrationTable, sizes []int, ipVersion int, clk Clock) (*CalibrationTable, error) {
	if clk == nil {
		clk = RealClock
	}
	if len(sizes) == 0 {
		sizes = DefaultCalibrationSizes
	}
	if ipVersion == 0 {
		ipVersion = 4
	}
	info := h.Info()
	st, err := h.PortState(hw.P1)
	if err != nil {
		return nil, err
	}
	speed := string(st.Speed)
	t := &CalibrationTable{BuildID: info.BuildID, Variant: string(info.Variant), OffsetNs: map[string]map[string]map[string]float64{}}
	if old != nil && old.BuildID == info.BuildID && old.Variant == string(info.Variant) {
		for sp, m := range old.OffsetNs {
			if sp != speed {
				t.OffsetNs[sp] = m
			}
		}
	}
	cur := map[string]map[string]float64{result.DirP1P2: {}, result.DirP2P1: {}}
	for _, s := range sizes {
		spec := hw.TrialSpec{IPVersion: ipVersion, IPSize: s, TxPorts: []hw.PortID{hw.P1, hw.P2},
			RatePct: calibrationRatePct, Duration: calibrationTrialS * time.Second}
		if err := h.PrepareTrial(spec); err != nil {
			return nil, fmt.Errorf("hiệu chuẩn %d: %w", s, err)
		}
		if _, err := h.RunLearning(ctx, spec); err != nil {
			return nil, fmt.Errorf("hiệu chuẩn %d: %w", s, err)
		}
		tc, err := h.RunTrial(ctx, spec)
		if err != nil {
			return nil, fmt.Errorf("hiệu chuẩn %d: %w", s, err)
		}
		for _, d := range []string{result.DirP1P2, result.DirP2P1} {
			_, rx := dirPorts(d)
			c := tc.Ports[rx].Rx
			if c.LatCount == 0 {
				return nil, fmt.Errorf("hiệu chuẩn %d: chiều %s không nhận gói nào (kiểm cáp nối thẳng p1↔p2)", s, d)
			}
			cur[d][strconv.Itoa(s)] = result.TicksToNs(float64(c.LatMin), info.TbFreqHz)
		}
	}
	t.OffsetNs[speed] = cur
	t.UpdatedAt = clk.Now().Format(time.RFC3339)
	return t, nil
}

// LoadCalibration đọc bảng hiệu chuẩn từ file JSON (nil, nil nếu chưa có file).
func LoadCalibration(path string) (*CalibrationTable, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var t CalibrationTable
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("đọc hiệu chuẩn %s: %w", path, err)
	}
	return &t, nil
}

// SaveCalibration ghi bảng hiệu chuẩn (ghi file tạm rồi đổi tên).
func SaveCalibration(path string, t *CalibrationTable) error {
	data, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// cloneResult trả bản sao sâu (qua JSON) của kết quả.
func cloneResult(r *result.Result) *result.Result {
	data, err := json.Marshal(r)
	if err != nil {
		panic(err)
	}
	out, err := result.Unmarshal(data)
	if err != nil {
		panic(err)
	}
	return out
}
