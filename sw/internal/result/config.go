// Package result là hợp đồng C5 phía Go: cấu hình bài đo (docs/05 §1), file cấu hình đã lưu (docs/06 §4.1), mô hình
// kết quả JSON/CSV (docs/06 §1–3), lưu trữ và kiểm nhất quán.
//
// Bản máy đọc được của hợp đồng: schema/test_config.schema.json, schema/saved_config.schema.json,
// schema/result.schema.json. Bộ kiểm trong file này phải cho cùng kết luận hợp lệ/không hợp lệ như schema cộng ràng
// buộc chéo (test chéo với Python jsonschema ở tools/ref).
package result

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// C5Version là phiên bản hợp đồng C5 mà gói này cài đặt.
const C5Version = "1.0"

// ConfigSchemaVersion là schema_version của file cấu hình đã lưu và của kết quả.
const ConfigSchemaVersion = 1

// Giá trị liệt kê của cấu hình.
const (
	ProfileBasic   = "basic"
	ProfileRFC2544 = "rfc2544"

	ModeThroughput = "throughput"
	ModeLatency    = "latency"
	ModeFrameLoss  = "frame_loss"
	ModeBackToBack = "back_to_back"
	ModeRecovery   = "recovery"
	ModeReset      = "reset"
	ModeBurst      = "burst"

	DirBidir = "bidir"
	DirP1P2  = "p1_to_p2"
	DirP2P1  = "p2_to_p1"

	SearchLinear = "linear"
	SearchBinary = "binary"

	RateFromThroughput = "throughput"
	RateFromManual     = "manual"

	DUTStoreAndForward = "store_and_forward"
	DUTBitForwarding   = "bit_forwarding"

	ResetHardware = "hardware"
	ResetSoftware = "software"
	ResetPower    = "power"
)

// Hằng số cố định của một lần thử (docs/05 §1.1), ghi vào kết quả.
const (
	LearningS   = 1
	LearningPPS = 1000
	DrainS      = 2
	LinkRetries = 1
)

// Giới hạn kích thước (docs/03).
const (
	IPSizeMinV4 = 46
	IPSizeMinV6 = 64
	IPSizeMax   = 1600
)

// RFC2544FrameSizes là bộ khung mặc định của profile rfc2544 (IPv6 dùng 82 thay 64).
var RFC2544FrameSizes = []int{64, 128, 256, 512, 1024, 1280, 1518}

// AllModes theo thứ tự trong tài liệu.
var AllModes = []string{ModeThroughput, ModeLatency, ModeFrameLoss, ModeBackToBack, ModeRecovery, ModeReset, ModeBurst}

// RateConfig là lưới tốc độ (% line rate L1, làm tròn 0,001).
type RateConfig struct {
	Start    float64  `json:"start"`
	Step     float64  `json:"step"`
	Max      float64  `json:"max"`
	StepFine *float64 `json:"step_fine"`
}

// ThroughputConfig là khối `throughput`.
type ThroughputConfig struct {
	Search        string  `json:"search"`
	ResolutionPct float64 `json:"resolution_pct"`
	SearchTrialS  int     `json:"search_trial_s"`
}

// LatencyConfig là khối `latency`.
type LatencyConfig struct {
	RateFrom string   `json:"rate_from"`
	RatePct  *float64 `json:"rate_pct"`
	Repeats  int      `json:"repeats"`
	LatencyS int      `json:"latency_s"`
	DUTType  string   `json:"dut_type"`
}

// BackToBackConfig là khối `back_to_back`. ResolutionFrames nil = max(1, ⌊N_max / 1000⌋) theo từng kích thước.
type BackToBackConfig struct {
	B2BMaxS          int     `json:"b2b_max_s"`
	Repeats          int     `json:"repeats"`
	ResolutionFrames *uint64 `json:"resolution_frames"`
}

// RecoveryConfig là khối `recovery`. ThroughputPct nil = đo throughput trước trong cùng bài.
type RecoveryConfig struct {
	ThroughputPct *float64 `json:"throughput_pct"`
	OverloadS     int      `json:"overload_s"`
	RecoverS      int      `json:"recover_s"`
	Repeats       int      `json:"repeats"`
}

// ResetConfig là khối `reset`.
type ResetConfig struct {
	ThroughputPct *float64 `json:"throughput_pct"`
	ResetTypes    []string `json:"reset_types"`
	ResetTimeoutS int      `json:"reset_timeout_s"`
	StableS       int      `json:"stable_s"`
}

// BurstConfig là khối `burst`.
type BurstConfig struct {
	BurstSizes       []int   `json:"burst_sizes"`
	BurstMaxPeriodUs int     `json:"burst_max_period_us"`
	ResolutionPct    float64 `json:"resolution_pct"`
}

// TestConfig là cấu hình bài đo **đã chuẩn hóa**: mọi mặc định đã điền, kích thước luôn ở dạng ip_sizes, tốc độ đã
// làm tròn 0,001. Đây là dạng chép vào kết quả (`test.config`); nó lại là một cấu hình hợp lệ cho ra cùng bài đo.
type TestConfig struct {
	Name         string           `json:"name"`
	Profile      string           `json:"profile"`
	Mode         string           `json:"mode"`
	IPVersion    int              `json:"ip_version"`
	Direction    string           `json:"direction"`
	IPSizes      []int            `json:"ip_sizes"`
	Rate         RateConfig       `json:"rate"`
	TrialS       int              `json:"trial_s"`
	LossMaxPct   float64          `json:"loss_max_pct"`
	LearnWaitS   int              `json:"learn_wait_s"`
	SettleS      int              `json:"settle_s"`
	BroadcastPct float64          `json:"broadcast_pct"`
	Throughput   ThroughputConfig `json:"throughput"`
	Latency      LatencyConfig    `json:"latency"`
	BackToBack   BackToBackConfig `json:"back_to_back"`
	Recovery     RecoveryConfig   `json:"recovery"`
	Reset        ResetConfig      `json:"reset"`
	Burst        BurstConfig      `json:"burst"`
}

// FieldError là một lỗi cấu hình gắn với đường dẫn trường (ví dụ "rate.start", "ip_sizes[2]").
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (e FieldError) Error() string { return e.Path + ": " + e.Message }

// ConfigErrors là tập lỗi cấu hình; luôn trả **tất cả** lỗi cùng lúc (REQ-070).
type ConfigErrors []FieldError

func (es ConfigErrors) Error() string {
	parts := make([]string, len(es))
	for i, e := range es {
		parts[i] = e.Error()
	}
	return "cấu hình không hợp lệ: " + strings.Join(parts, "; ")
}

// FrameSize trả kích thước khung Ethernet (gồm FCS) của ip_size.
func FrameSize(ipSize int) int { return ipSize + 18 }

// WireBytes trả số byte chiếm trên dây (gồm preamble + IFG) của ip_size.
func WireBytes(ipSize int) int { return ipSize + 38 }

// Milli đổi % sang đơn vị 0,001 % (số nguyên), làm tròn gần nhất.
func Milli(pct float64) int64 { return int64(math.Round(pct * 1000)) }

// Pct đổi 0,001 % sang %.
func Pct(milli int64) float64 { return float64(milli) / 1000 }

// Round3 làm tròn tới 0,001.
func Round3(x float64) float64 { return Pct(Milli(x)) }

// Directions trả các chiều hoạt động theo direction.
func (c *TestConfig) Directions() []string {
	switch c.Direction {
	case DirP1P2:
		return []string{DirP1P2}
	case DirP2P1:
		return []string{DirP2P1}
	}
	return []string{DirP1P2, DirP2P1}
}

// NeedsRate cho biết mode có dùng lưới tốc độ rate.* không (để đo throughput hoặc quét frame loss).
func (c *TestConfig) NeedsRate() bool {
	switch c.Mode {
	case ModeThroughput, ModeFrameLoss:
		return true
	case ModeLatency:
		return c.Latency.RateFrom == RateFromThroughput
	case ModeRecovery:
		return c.Recovery.ThroughputPct == nil
	case ModeReset:
		return c.Reset.ThroughputPct == nil
	}
	return false
}

// MinIPSize là kích thước nhỏ nhất của bài đo (bài reset dùng nó).
func (c *TestConfig) MinIPSize() int {
	m := c.IPSizes[0]
	for _, s := range c.IPSizes {
		if s < m {
			m = s
		}
	}
	return m
}

// --------------------------------------------------------------------------------------------------------------------
// Phân tích và kiểm hợp lệ

// ParseConfig phân tích một cấu hình bài đo JSON, kiểm theo schema và ràng buộc chéo không phụ thuộc thiết bị, rồi trả
// cấu hình đã chuẩn hóa. Lỗi trả dạng ConfigErrors (mọi lỗi cùng lúc).
func ParseConfig(data []byte) (*TestConfig, error) {
	v, err := decodeJSON(data)
	if err != nil {
		return nil, ConfigErrors{{Path: "", Message: "JSON không đọc được: " + err.Error()}}
	}
	return ConfigFromValue(v)
}

// ConfigFromValue như ParseConfig nhưng nhận giá trị JSON đã giải mã (map[string]any, số dạng json.Number hoặc float64).
func ConfigFromValue(v any) (*TestConfig, error) {
	p := &parser{}
	cfg := p.config(v)
	if len(p.errs) > 0 {
		return nil, p.errs
	}
	return cfg, nil
}

func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("dữ liệu thừa sau giá trị JSON")
	}
	return v, nil
}

type parser struct {
	errs ConfigErrors
}

func (p *parser) fail(path, format string, a ...any) {
	p.errs = append(p.errs, FieldError{Path: path, Message: fmt.Sprintf(format, a...)})
}

func join(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

// object kiểm v là object và chỉ có các khóa cho phép.
func (p *parser) object(path string, v any, allowed ...string) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		p.fail(path, "phải là object")
		return nil, false
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		found := false
		for _, a := range allowed {
			if a == k {
				found = true
				break
			}
		}
		if !found {
			p.fail(join(path, k), "trường không được phép")
		}
	}
	return m, true
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case float64:
		return n, true
	case int:
		return float64(n), true
	}
	return 0, false
}

// number đọc số trong [lo, hi] (cận theo loOpen/hiOpen). present=false nếu thiếu hoặc null (khi nullable).
func (p *parser) number(path string, v any, lo, hi float64, loOpen, hiOpen bool) (float64, bool) {
	f, ok := toFloat(v)
	if !ok {
		p.fail(path, "phải là số")
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		p.fail(path, "phải là số hữu hạn")
		return 0, false
	}
	bad := (loOpen && f <= lo) || (!loOpen && f < lo) || (hiOpen && f >= hi) || (!hiOpen && f > hi)
	if bad {
		p.fail(path, "phải trong khoảng %s", rangeText(lo, hi, loOpen, hiOpen))
		return f, false
	}
	return f, true
}

func rangeText(lo, hi float64, loOpen, hiOpen bool) string {
	l, r := "[", "]"
	if loOpen {
		l = "("
	}
	if hiOpen {
		r = ")"
	}
	return fmt.Sprintf("%s%s, %s%s", l, fmtNum(lo), fmtNum(hi), r)
}

func fmtNum(f float64) string {
	if f == math.Trunc(f) && math.Abs(f) < 1e15 {
		return fmt.Sprintf("%d", int64(f))
	}
	return fmt.Sprintf("%g", f)
}

func (p *parser) integer(path string, v any, lo, hi int64) (int64, bool) {
	f, ok := toFloat(v)
	if !ok {
		p.fail(path, "phải là số nguyên")
		return 0, false
	}
	if f != math.Trunc(f) || math.Abs(f) > 1<<53 {
		p.fail(path, "phải là số nguyên")
		return 0, false
	}
	n := int64(f)
	if n < lo || n > hi {
		p.fail(path, "phải trong khoảng [%d, %d]", lo, hi)
		return n, false
	}
	return n, true
}

func (p *parser) str(path string, v any, maxLen int) (string, bool) {
	s, ok := v.(string)
	if !ok {
		p.fail(path, "phải là chuỗi")
		return "", false
	}
	if maxLen > 0 && len([]rune(s)) > maxLen {
		p.fail(path, "dài quá %d ký tự", maxLen)
		return s, false
	}
	return s, true
}

func (p *parser) enum(path string, v any, values ...string) (string, bool) {
	s, ok := v.(string)
	if ok {
		for _, e := range values {
			if s == e {
				return s, true
			}
		}
	}
	p.fail(path, "phải là một trong: %s", strings.Join(values, ", "))
	return "", false
}

// rate đọc một giá trị % có làm tròn 0,001.
func (p *parser) rate(path string, v any, lo, hi float64, loOpen, hiOpen bool) (float64, bool) {
	f, ok := p.number(path, v, lo, hi, loOpen, hiOpen)
	if !ok {
		return f, false
	}
	return Round3(f), true
}

// config là bộ kiểm chính. Thứ tự lỗi: theo thứ tự trường trong tài liệu, rồi ràng buộc chéo.
func (p *parser) config(v any) *TestConfig {
	m, ok := p.object("", v, "name", "profile", "mode", "ip_version", "direction", "ip_sizes", "frame_sizes", "rate",
		"trial_s", "loss_max_pct", "learn_wait_s", "settle_s", "broadcast_pct",
		"throughput", "latency", "frame_loss", "back_to_back", "recovery", "reset", "burst")
	if !ok {
		return nil
	}
	c := &TestConfig{}
	okAll := true
	get := func(k string) (any, bool) {
		x, ok := m[k]
		return x, ok
	}

	// profile trước vì mặc định phụ thuộc nó.
	c.Profile = ProfileBasic
	if x, ok := get("profile"); ok {
		if s, ok := p.enum("profile", x, ProfileBasic, ProfileRFC2544); ok {
			c.Profile = s
		} else {
			okAll = false
		}
	}
	rfc := c.Profile == ProfileRFC2544

	if x, ok := get("name"); ok {
		if s, ok := p.str("name", x, 64); ok {
			c.Name = s
		} else {
			okAll = false
		}
	}
	c.Mode = ModeThroughput
	if x, ok := get("mode"); ok {
		if s, ok := p.enum("mode", x, AllModes...); ok {
			c.Mode = s
		} else {
			okAll = false
		}
	}
	c.IPVersion = 4
	if x, ok := get("ip_version"); ok {
		n, ok := p.integer("ip_version", x, 4, 6)
		if ok && (n == 4 || n == 6) {
			c.IPVersion = int(n)
		} else {
			if ok {
				p.fail("ip_version", "phải là 4 hoặc 6")
			}
			okAll = false
		}
	}
	c.Direction = DirBidir
	if x, ok := get("direction"); ok {
		if s, ok := p.enum("direction", x, DirBidir, DirP1P2, DirP2P1); ok {
			c.Direction = s
		} else {
			okAll = false
		}
	}

	// Kích thước.
	xs, hasIP := get("ip_sizes")
	xf, hasFrame := get("frame_sizes")
	minIP := IPSizeMinV4
	if c.IPVersion == 6 {
		minIP = IPSizeMinV6
	}
	switch {
	case hasIP && hasFrame:
		p.fail("frame_sizes", "chỉ dùng một trong ip_sizes hoặc frame_sizes")
		okAll = false
	case hasIP:
		c.IPSizes = p.sizes("ip_sizes", xs, 0, minIP)
	case hasFrame:
		c.IPSizes = p.sizes("frame_sizes", xf, 18, minIP)
	case rfc:
		for _, f := range RFC2544FrameSizes {
			s := f - 18
			if c.IPVersion == 6 && f == 64 {
				s = 64
			}
			c.IPSizes = append(c.IPSizes, s)
		}
	default:
		p.fail("ip_sizes", "bắt buộc (hoặc frame_sizes)")
	}
	if c.IPSizes == nil {
		okAll = false
	}

	// Tốc độ.
	rateOK := true
	missingRate := false
	if x, ok := get("rate"); ok {
		rm, ok := p.object("rate", x, "start", "step", "max", "step_fine")
		if ok {
			c.Rate, rateOK = p.rateBlock(rm, rfc)
		} else {
			rateOK = false
		}
	} else {
		// Thiếu rate: mặc định của rfc2544; profile basic chỉ bắt buộc khi mode dùng lưới tốc độ (kiểm ở dưới).
		c.Rate = RateConfig{Start: 10, Step: 10, Max: 100}
		missingRate = !rfc
	}
	okAll = okAll && rateOK

	intField := func(key string, def int, lo, hi int64) int {
		x, ok := get(key)
		if !ok {
			return def
		}
		n, ok := p.integer(key, x, lo, hi)
		if !ok {
			okAll = false
			return def
		}
		return int(n)
	}
	c.TrialS = intField("trial_s", pick(rfc, 60, 30), 1, 300)
	c.LossMaxPct = 0
	if x, ok := get("loss_max_pct"); ok {
		if f, ok := p.number("loss_max_pct", x, 0, 100, false, true); ok {
			c.LossMaxPct = f
		} else {
			okAll = false
		}
	}
	c.LearnWaitS = intField("learn_wait_s", pick(rfc, 2, 0), 0, 10)
	c.SettleS = intField("settle_s", pick(rfc, 5, 0), 0, 60)
	if x, ok := get("broadcast_pct"); ok {
		if f, ok := p.number("broadcast_pct", x, 0, 50, false, false); ok {
			c.BroadcastPct = Round3(f)
		} else {
			okAll = false
		}
	}

	// Khối theo mode: luôn điền đủ mặc định cho mọi khối.
	c.Throughput = ThroughputConfig{Search: pickS(rfc, SearchBinary, SearchLinear), ResolutionPct: 0.1, SearchTrialS: c.TrialS}
	if x, ok := get("throughput"); ok {
		okAll = p.throughputBlock(x, &c.Throughput) && okAll
	}
	c.Latency = LatencyConfig{RateFrom: RateFromThroughput, Repeats: 20, LatencyS: 120, DUTType: DUTStoreAndForward}
	if x, ok := get("latency"); ok {
		okAll = p.latencyBlock(x, &c.Latency) && okAll
	}
	if x, ok := get("frame_loss"); ok {
		// Mode frame_loss dùng rate.*; khối này chỉ được phép là object rỗng.
		if _, ok := p.object("frame_loss", x); !ok {
			okAll = false
		}
	}
	c.BackToBack = BackToBackConfig{B2BMaxS: 2, Repeats: 50}
	if x, ok := get("back_to_back"); ok {
		okAll = p.b2bBlock(x, &c.BackToBack) && okAll
	}
	c.Recovery = RecoveryConfig{OverloadS: 60, RecoverS: 30, Repeats: 5}
	if x, ok := get("recovery"); ok {
		okAll = p.recoveryBlock(x, &c.Recovery) && okAll
	}
	c.Reset = ResetConfig{ResetTypes: []string{ResetHardware, ResetSoftware, ResetPower}, ResetTimeoutS: 300, StableS: 5}
	if x, ok := get("reset"); ok {
		okAll = p.resetBlock(x, &c.Reset) && okAll
	}
	c.Burst = BurstConfig{BurstSizes: []int{16, 64, 256, 1024}, BurstMaxPeriodUs: 1000, ResolutionPct: 1}
	if x, ok := get("burst"); ok {
		okAll = p.burstBlock(x, &c.Burst) && okAll
	}

	if missingRate && c.NeedsRate() {
		p.fail("rate", "bắt buộc với mode %s ở profile basic", c.Mode)
		rateOK = false
	}

	// Ràng buộc chéo (chỉ khi các trường liên quan tự chúng hợp lệ).
	if rateOK {
		if c.Rate.Start > c.Rate.Max {
			p.fail("rate.start", "phải ≤ rate.max")
		}
		if c.Rate.StepFine != nil && *c.Rate.StepFine >= c.Rate.Step {
			p.fail("rate.step_fine", "phải < rate.step")
		}
		if c.Mode == ModeFrameLoss && c.Rate.Step > 10 {
			p.fail("rate.step", "mode frame_loss cần rate.step ≤ 10")
		}
	}
	if rfc && c.Mode == ModeLatency {
		if c.Latency.Repeats < 20 {
			p.fail("latency.repeats", "profile rfc2544 cần repeats ≥ 20")
		}
		if c.Latency.LatencyS < 120 {
			p.fail("latency.latency_s", "profile rfc2544 cần latency_s ≥ 120")
		}
	}
	if c.Mode == ModeLatency && c.Latency.RateFrom == RateFromManual && c.Latency.RatePct == nil {
		p.fail("latency.rate_pct", "bắt buộc khi rate_from = manual")
	}
	_ = okAll
	if len(p.errs) > 0 {
		return nil
	}
	return c
}

func pick(rfc bool, a, b int) int {
	if rfc {
		return a
	}
	return b
}

func pickS(rfc bool, a, b string) string {
	if rfc {
		return a
	}
	return b
}

// sizes đọc danh sách kích thước; offset = 18 cho frame_sizes (ip = frame − 18).
func (p *parser) sizes(path string, v any, offset int, minIP int) []int {
	arr, ok := v.([]any)
	if !ok {
		p.fail(path, "phải là mảng")
		return nil
	}
	if len(arr) < 1 || len(arr) > 16 {
		p.fail(path, "phải có 1…16 phần tử")
		return nil
	}
	out := make([]int, 0, len(arr))
	seen := map[int]bool{}
	good := true
	for i, x := range arr {
		ip := fmt.Sprintf("%s[%d]", path, i)
		n, ok := p.integer(ip, x, int64(minIP+offset), int64(IPSizeMax+offset))
		if !ok {
			good = false
			continue
		}
		s := int(n) - offset
		if seen[s] {
			p.fail(ip, "trùng kích thước")
			good = false
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	if !good {
		return nil
	}
	return out
}

func (p *parser) rateBlock(m map[string]any, rfc bool) (RateConfig, bool) {
	r := RateConfig{Max: 100}
	ok := true
	if rfc {
		r.Start, r.Step = 10, 10
	}
	if x, has := m["start"]; has {
		f, good := p.rate("rate.start", x, 0.001, 100, false, false)
		r.Start, ok = f, ok && good
	} else if !rfc {
		p.fail("rate.start", "bắt buộc")
		ok = false
	}
	if x, has := m["step"]; has {
		f, good := p.rate("rate.step", x, 0, 100, true, false)
		if good && f <= 0 {
			p.fail("rate.step", "sau khi làm tròn 0,001 phải > 0")
			good = false
		}
		r.Step, ok = f, ok && good
	} else if !rfc {
		p.fail("rate.step", "bắt buộc")
		ok = false
	}
	if x, has := m["max"]; has {
		f, good := p.rate("rate.max", x, 0.001, 100, false, false)
		r.Max, ok = f, ok && good
	}
	if x, has := m["step_fine"]; has && x != nil {
		f, good := p.rate("rate.step_fine", x, 0, 100, true, false)
		if good && f <= 0 {
			p.fail("rate.step_fine", "sau khi làm tròn 0,001 phải > 0")
			good = false
		}
		if good {
			r.StepFine = &f
		}
		ok = ok && good
	}
	return r, ok
}

func (p *parser) throughputBlock(v any, t *ThroughputConfig) bool {
	m, ok := p.object("throughput", v, "search", "resolution_pct", "search_trial_s")
	if !ok {
		return false
	}
	good := true
	if x, has := m["search"]; has {
		s, ok := p.enum("throughput.search", x, SearchLinear, SearchBinary)
		t.Search, good = s, good && ok
	}
	if x, has := m["resolution_pct"]; has {
		f, ok := p.rate("throughput.resolution_pct", x, 0, 100, true, false)
		if ok && f <= 0 {
			p.fail("throughput.resolution_pct", "sau khi làm tròn 0,001 phải > 0")
			ok = false
		}
		t.ResolutionPct, good = f, good && ok
	}
	if x, has := m["search_trial_s"]; has {
		n, ok := p.integer("throughput.search_trial_s", x, 1, 300)
		t.SearchTrialS, good = int(n), good && ok
	}
	return good
}

func (p *parser) latencyBlock(v any, l *LatencyConfig) bool {
	m, ok := p.object("latency", v, "rate_from", "rate_pct", "repeats", "latency_s", "dut_type")
	if !ok {
		return false
	}
	good := true
	if x, has := m["rate_from"]; has {
		s, ok := p.enum("latency.rate_from", x, RateFromThroughput, RateFromManual)
		l.RateFrom, good = s, good && ok
	}
	if x, has := m["rate_pct"]; has && x != nil {
		f, ok := p.rate("latency.rate_pct", x, 0.001, 100, false, false)
		if ok {
			l.RatePct = &f
		}
		good = good && ok
	}
	if x, has := m["repeats"]; has {
		n, ok := p.integer("latency.repeats", x, 1, 1000)
		l.Repeats, good = int(n), good && ok
	}
	if x, has := m["latency_s"]; has {
		n, ok := p.integer("latency.latency_s", x, 1, 3600)
		l.LatencyS, good = int(n), good && ok
	}
	if x, has := m["dut_type"]; has {
		s, ok := p.enum("latency.dut_type", x, DUTStoreAndForward, DUTBitForwarding)
		l.DUTType, good = s, good && ok
	}
	return good
}

func (p *parser) b2bBlock(v any, b *BackToBackConfig) bool {
	m, ok := p.object("back_to_back", v, "b2b_max_s", "repeats", "resolution_frames")
	if !ok {
		return false
	}
	good := true
	if x, has := m["b2b_max_s"]; has {
		n, ok := p.integer("back_to_back.b2b_max_s", x, 2, 60)
		b.B2BMaxS, good = int(n), good && ok
	}
	if x, has := m["repeats"]; has {
		n, ok := p.integer("back_to_back.repeats", x, 1, 1000)
		b.Repeats, good = int(n), good && ok
	}
	if x, has := m["resolution_frames"]; has && x != nil {
		n, ok := p.integer("back_to_back.resolution_frames", x, 1, 1<<40)
		if ok {
			u := uint64(n)
			b.ResolutionFrames = &u
		}
		good = good && ok
	}
	return good
}

func (p *parser) recoveryBlock(v any, r *RecoveryConfig) bool {
	m, ok := p.object("recovery", v, "throughput_pct", "overload_s", "recover_s", "repeats")
	if !ok {
		return false
	}
	good := true
	if x, has := m["throughput_pct"]; has && x != nil {
		f, ok := p.rate("recovery.throughput_pct", x, 0.001, 100, false, false)
		if ok {
			r.ThroughputPct = &f
		}
		good = good && ok
	}
	if x, has := m["overload_s"]; has {
		n, ok := p.integer("recovery.overload_s", x, 1, 300)
		r.OverloadS, good = int(n), good && ok
	}
	if x, has := m["recover_s"]; has {
		n, ok := p.integer("recovery.recover_s", x, 1, 300)
		r.RecoverS, good = int(n), good && ok
	}
	if x, has := m["repeats"]; has {
		n, ok := p.integer("recovery.repeats", x, 1, 100)
		r.Repeats, good = int(n), good && ok
	}
	return good
}

func (p *parser) resetBlock(v any, r *ResetConfig) bool {
	m, ok := p.object("reset", v, "throughput_pct", "reset_types", "reset_timeout_s", "stable_s")
	if !ok {
		return false
	}
	good := true
	if x, has := m["throughput_pct"]; has && x != nil {
		f, ok := p.rate("reset.throughput_pct", x, 0.001, 100, false, false)
		if ok {
			r.ThroughputPct = &f
		}
		good = good && ok
	}
	if x, has := m["reset_types"]; has {
		arr, ok := x.([]any)
		if !ok || len(arr) < 1 || len(arr) > 3 {
			p.fail("reset.reset_types", "phải là mảng 1…3 phần tử")
			good = false
		} else {
			seen := map[string]bool{}
			var out []string
			for i, e := range arr {
				path := fmt.Sprintf("reset.reset_types[%d]", i)
				s, ok := p.enum(path, e, ResetHardware, ResetSoftware, ResetPower)
				if !ok {
					good = false
					continue
				}
				if seen[s] {
					p.fail(path, "trùng kiểu reset")
					good = false
					continue
				}
				seen[s] = true
				out = append(out, s)
			}
			r.ResetTypes = out
		}
	}
	if x, has := m["reset_timeout_s"]; has {
		n, ok := p.integer("reset.reset_timeout_s", x, 10, 3600)
		r.ResetTimeoutS, good = int(n), good && ok
	}
	if x, has := m["stable_s"]; has {
		n, ok := p.integer("reset.stable_s", x, 1, 60)
		r.StableS, good = int(n), good && ok
	}
	return good
}

func (p *parser) burstBlock(v any, b *BurstConfig) bool {
	m, ok := p.object("burst", v, "burst_sizes", "burst_max_period_us", "resolution_pct")
	if !ok {
		return false
	}
	good := true
	if x, has := m["burst_sizes"]; has {
		arr, ok := x.([]any)
		if !ok || len(arr) < 1 || len(arr) > 16 {
			p.fail("burst.burst_sizes", "phải là mảng 1…16 phần tử")
			good = false
		} else {
			seen := map[int]bool{}
			var out []int
			for i, e := range arr {
				path := fmt.Sprintf("burst.burst_sizes[%d]", i)
				n, ok := p.integer(path, e, 1, 1000000)
				if !ok {
					good = false
					continue
				}
				if seen[int(n)] {
					p.fail(path, "trùng cỡ chùm")
					good = false
					continue
				}
				seen[int(n)] = true
				out = append(out, int(n))
			}
			b.BurstSizes = out
		}
	}
	if x, has := m["burst_max_period_us"]; has {
		n, ok := p.integer("burst.burst_max_period_us", x, 1, 10000000)
		b.BurstMaxPeriodUs, good = int(n), good && ok
	}
	if x, has := m["resolution_pct"]; has {
		f, ok := p.rate("burst.resolution_pct", x, 0, 100, true, false)
		if ok && f <= 0 {
			p.fail("burst.resolution_pct", "sau khi làm tròn 0,001 phải > 0")
			ok = false
		}
		b.ResolutionPct, good = f, good && ok
	}
	return good
}

// MarshalConfig trả JSON của cấu hình đã chuẩn hóa (thụt lề 2).
func MarshalConfig(c *TestConfig) ([]byte, error) {
	return json.MarshalIndent(c, "", "  ")
}

// --------------------------------------------------------------------------------------------------------------------
// Ràng buộc phụ thuộc thiết bị (chỉ kiểm lúc chạy, docs/06 §4.1)

// PortRuntime là phần trạng thái cổng mà kiểm lúc chạy cần.
type PortRuntime struct {
	Port         string // "p1" / "p2"
	LinkUp       bool
	LineRateMbps uint32
	NextHopV4    bool
	NextHopV6    bool
}

// CheckRuntime kiểm ràng buộc phụ thuộc thiết bị: hai cổng cùng tốc độ dây (REQ-078), link up, mọi cổng phát đã apply
// MAC next-hop cho ip_version. Trả mọi lỗi.
func CheckRuntime(c *TestConfig, p1, p2 PortRuntime) ConfigErrors {
	var errs ConfigErrors
	if p1.LineRateMbps != p2.LineRateMbps {
		errs = append(errs, FieldError{Path: "ports", Message: fmt.Sprintf("hai cổng khác tốc độ dây (p1 %d Mb/s, p2 %d Mb/s)", p1.LineRateMbps, p2.LineRateMbps)})
	}
	for _, pr := range []PortRuntime{p1, p2} {
		if !pr.LinkUp {
			errs = append(errs, FieldError{Path: "ports." + pr.Port, Message: "link down"})
		}
	}
	for _, d := range c.Directions() {
		tx := p1
		if d == DirP2P1 {
			tx = p2
		}
		has := tx.NextHopV4
		if c.IPVersion == 6 {
			has = tx.NextHopV6
		}
		if !has {
			errs = append(errs, FieldError{Path: "ports." + tx.Port, Message: fmt.Sprintf("chưa apply MAC next-hop IPv%d cho cổng phát", c.IPVersion)})
		}
	}
	return errs
}
