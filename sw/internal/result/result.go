package result

import (
	"encoding/json"
	"fmt"
)

// Trạng thái bài đo (`test.status`).
const (
	StatusRunning         = "running"
	StatusWaitingOperator = "waiting_operator"
	StatusCompleted       = "completed"
	StatusAborted         = "aborted"
	StatusError           = "error"
)

// Trạng thái kết luận throughput mỗi chiều (docs/05 §4.4).
const (
	VerdictOK          = "ok"
	VerdictAtMax       = "at_max"
	VerdictBelowStart  = "below_start"
	VerdictNoPath      = "no_path"
	VerdictMTUExceeded = "mtu_exceeded"
	VerdictInvalid     = "invalid"
	VerdictNotMeasured = "not_measured"
)

// Cờ kết luận / lần thử.
const (
	FlagNonMonotonic    = "non_monotonic"
	FlagAnomaly         = "anomaly"
	FlagPauseSeen       = "pause_seen"
	FlagNeighborChanged = "neighbor_changed"
	FlagUnstable        = "unstable"
	FlagMACLimited      = "mac_limited"
	FlagReorderSeen     = "reorder_seen"
	FlagOperatorTimeout = "operator_timeout"
)

// Pha của lần thử (docs/06 §2).
const (
	PhaseProbe      = "probe"
	PhaseCoarse     = "coarse"
	PhaseFine       = "fine"
	PhaseSearch     = "search"
	PhaseVerify     = "verify"
	PhaseLatency    = "latency"
	PhaseFrameLoss  = "frame_loss"
	PhaseBackToBack = "back_to_back"
	PhaseRecovery   = "recovery"
	PhaseReset      = "reset"
	PhaseBurst      = "burst"
)

// Trạng thái riêng của các mode.
const (
	RecoveryOK            = "ok"
	RecoveryNotApplicable = "not_applicable"
	RecoveryNotOverloaded = "not_overloaded"

	ResetOK          = "ok"
	ResetNoRecovery  = "no_recovery"
	ResetNotObserved = "reset_not_observed"
	ResetSkipped     = "skipped"

	BurstOK       = "ok"
	BurstLineRate = "line_rate"
	BurstNotFound = "not_found"
)

// HistBins là số bin histogram (bin 0 underflow, 1…62, 63 overflow); JSON giữ 62 bin giữa.
const HistBins = 64

// Result là tài liệu kết quả (docs/06 §2, schema/result.schema.json).
type Result struct {
	SchemaVersion int           `json:"schema_version"`
	Test          TestInfo      `json:"test"`
	Device        Device        `json:"device"`
	Ports         Ports         `json:"ports"`
	Calibration   Calibration   `json:"calibration"`
	Results       []SizeResult  `json:"results"`
	Summary       []SummaryRow  `json:"summary"`
	Events        []EventRecord `json:"events"`
}

// TestInfo là khối `test`.
type TestInfo struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Status     string      `json:"status"`
	Error      string      `json:"error,omitempty"`
	StartedAt  string      `json:"started_at"`
	FinishedAt string      `json:"finished_at,omitempty"`
	Config     *TestConfig `json:"config"`
	Fixed      Fixed       `json:"fixed"`
	EstimateS  float64     `json:"estimate_s"`
}

// Fixed là hằng số cố định của mọi lần thử.
type Fixed struct {
	LearningS   int `json:"learning_s"`
	LearningPPS int `json:"learning_pps"`
	DrainS      int `json:"drain_s"`
	LinkRetries int `json:"link_retries"`
}

// DefaultFixed trả hằng số cố định của docs/05 §1.1.
func DefaultFixed() Fixed {
	return Fixed{LearningS: LearningS, LearningPPS: LearningPPS, DrainS: DrainS, LinkRetries: LinkRetries}
}

// Device là khối `device`.
type Device struct {
	Variant       string `json:"variant"`
	HWVersion     string `json:"hw_version"`
	BuildID       uint32 `json:"build_id"`
	SWVersion     string `json:"sw_version"`
	TBFreqHz      uint64 `json:"tb_freq_hz"`
	DatapathBytes int    `json:"datapath_bytes"`
	Simulated     bool   `json:"simulated"`
}

// Ports là khối `ports`.
type Ports struct {
	P1 Port `json:"p1"`
	P2 Port `json:"p2"`
}

// Port là cấu hình + trạng thái một cổng lúc bắt đầu bài đo.
type Port struct {
	MAC           string `json:"mac"`
	IPv4          string `json:"ipv4,omitempty"`
	GW4           string `json:"gw4,omitempty"`
	IPv6          string `json:"ipv6,omitempty"`
	GW6           string `json:"gw6,omitempty"`
	NextHopMAC    string `json:"next_hop_mac"`
	NextHopSource string `json:"next_hop_source"`
	Link          string `json:"link"`
	Speed         string `json:"speed"`
	SpeedSource   string `json:"speed_source"`
	LineRateMbps  uint32 `json:"line_rate_mbps"`
	PortClkHz     uint32 `json:"port_clk_hz"`
	TxClkMeasHz   uint32 `json:"tx_clk_meas_hz"`
	Module        Module `json:"module"`
}

// Module là thông tin module quang.
type Module struct {
	Present bool   `json:"present"`
	Vendor  string `json:"vendor,omitempty"`
	Part    string `json:"part,omitempty"`
}

// Calibration là khối `calibration`: offset_ns[chiều][ip_size] (khóa ip_size dạng chuỗi).
type Calibration struct {
	BuildID         uint32                        `json:"build_id"`
	Valid           bool                          `json:"valid"`
	Speed           string                        `json:"speed"`
	LatencyOffsetNs map[string]map[string]float64 `json:"latency_offset_ns"`
	Warning         string                        `json:"warning,omitempty"`
}

// SizeResult là một phần tử của `results`: một kích thước, một lượt (có/không broadcast).
type SizeResult struct {
	IPSize     int                   `json:"ip_size"`
	FrameSize  int                   `json:"frame_size"`
	Broadcast  bool                  `json:"broadcast"`
	Theory     Theory                `json:"theory"`
	Directions map[string]*Direction `json:"directions"`
	ModeResult json.RawMessage       `json:"mode_result,omitempty"`
	Events     []EventRecord         `json:"events"`
}

// Theory là giới hạn lý thuyết ở line rate.
type Theory struct {
	MaxPPS     float64 `json:"max_pps"`
	MaxIPMbps  float64 `json:"max_ip_mbps"`
	MACLimited bool    `json:"mac_limited"`
	MaxPct     float64 `json:"max_pct"` // % tối đa giao diện MAC chở được (100 nếu không bị giới hạn, docs/03 §7.1)
}

// Direction là kết quả một chiều ở một kích thước.
type Direction struct {
	Verdict Verdict        `json:"verdict"`
	Trials  []*TrialRecord `json:"trials"`
}

// Verdict là kết luận throughput một chiều.
type Verdict struct {
	Status         string     `json:"status"`
	Flags          []string   `json:"flags"`
	MaxPassPct     *float64   `json:"max_pass_pct"`
	L1Mbps         *float64   `json:"l1_mbps"`
	IPMbps         *float64   `json:"ip_mbps"`
	FPS            *float64   `json:"fps"`
	LatencyNsAtMax *MinAvgMax `json:"latency_ns_at_max"`
}

// MinAvgMax là bộ ba min/avg/max.
type MinAvgMax struct {
	Min float64 `json:"min"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

// TrialRecord là bản ghi một lần thử ở một chiều.
type TrialRecord struct {
	SeqNo     int           `json:"seq_no"`
	Phase     string        `json:"phase"`
	RatePct   float64       `json:"rate_pct"`
	Valid     bool          `json:"valid"`
	Pass      bool          `json:"pass"`
	Counted   bool          `json:"counted"`
	Aborted   bool          `json:"aborted"`
	TrialID   int           `json:"trial_id"`
	DurationS float64       `json:"duration_s"`
	Params    *TrialParams  `json:"params,omitempty"`
	Counters  Counters      `json:"counters"`
	Derived   Derived       `json:"derived"`
	LatencyNs LatencyNs     `json:"latency_ns"`
	Histogram Histogram     `json:"histogram"`
	Flags     []string      `json:"flags"`
	Events    []EventRecord `json:"events"`
}

// TrialParams ghi tham số riêng của lần thử ngoài rate (PKT_LIMIT, chùm, hai pha, broadcast).
type TrialParams struct {
	PktLimit      uint64   `json:"pkt_limit,omitempty"`
	BurstN        uint32   `json:"burst_n,omitempty"`
	BurstPeriodNs int64    `json:"burst_period_ns,omitempty"`
	Rate2Pct      *float64 `json:"rate2_pct,omitempty"`
	Phase2S       float64  `json:"phase2_s,omitempty"`
	BcastN        uint32   `json:"bcast_n,omitempty"`
	DurationSetS  float64  `json:"duration_set_s,omitempty"`
	ResetType     string   `json:"reset_type,omitempty"`
}

// Counters là số đếm thô của một chiều: tx_* từ cổng phát, còn lại từ cổng nhận.
type Counters struct {
	TxPkts      uint64    `json:"tx_pkts"`
	RxPkts      uint64    `json:"rx_pkts"`
	Dup         uint64    `json:"dup"`
	PayloadErr  uint64    `json:"payload_err"`
	Late        uint64    `json:"late"`
	LateOld     uint64    `json:"late_old"`
	Gap         uint64    `json:"gap"`
	Stale       uint64    `json:"stale"`
	PauseRx     uint64    `json:"pause_rx"`
	BcastTx     uint64    `json:"bcast_tx"`
	BcastRx     uint64    `json:"bcast_rx"`
	GapEvents   uint64    `json:"gap_events"`
	LossLastTs  uint64    `json:"loss_last_ts"`
	IatMax      uint64    `json:"iat_max"`
	IatMaxEndTb uint64    `json:"iat_max_end_tb"`
	Phase2Tb    uint64    `json:"phase2_tb"`
	InjDrop     uint64    `json:"inj_drop"`
	InjDup      uint64    `json:"inj_dup"`
	InjReorder  uint64    `json:"inj_reorder"`
	InjCorrupt  uint64    `json:"inj_corrupt"`
	TxFirstTb   uint64    `json:"tx_first_tb"`
	TxLastTb    uint64    `json:"tx_last_tb"`
	RxFirstTb   uint64    `json:"rx_first_tb"`
	RxLastTb    uint64    `json:"rx_last_tb"`
	StartTb     uint64    `json:"start_tb"`
	EndTb       uint64    `json:"end_tb"`
	SnapTb      uint64    `json:"snap_tb"`
	LearnTx     uint64    `json:"learn_tx"`
	LearnRx     uint64    `json:"learn_rx"`
	RxBytes     uint64    `json:"rx_bytes"`
	LatCount    uint64    `json:"lat_count"`
	LatSum      uint64    `json:"lat_sum"`
	LatMin      uint32    `json:"lat_min"`
	LatMax      uint32    `json:"lat_max"`
	JitCount    uint64    `json:"jit_count"`
	JitSum      uint64    `json:"jit_sum"`
	JitMax      uint32    `json:"jit_max"`
	Cls         ClsCounts `json:"cls"`
}

// ClsCounts là bộ đếm phân loại của cổng nhận.
type ClsCounts struct {
	RxTotal        uint64 `json:"rx_total"`
	RxErr          uint64 `json:"rx_err"`
	Test           uint64 `json:"test"`
	Frag           uint64 `json:"frag"`
	WrongPort      uint64 `json:"wrong_port"`
	BadMagic       uint64 `json:"bad_magic"`
	IPOpt          uint64 `json:"ip_opt"`
	MACMismatch    uint64 `json:"mac_mismatch"`
	Other          uint64 `json:"other"`
	Ctrl           uint64 `json:"ctrl"`
	SlowRxOverflow uint64 `json:"slow_rx_overflow"`
}

// Derived là giá trị suy ra từ Counters (tính lại được bằng Derive).
type Derived struct {
	RxGood   uint64  `json:"rx_good"`
	Lost     int64   `json:"lost"`
	LossPct  float64 `json:"loss_pct"`
	TxL1Mbps float64 `json:"tx_l1_mbps"`
	RxL1Mbps float64 `json:"rx_l1_mbps"`
	RxIPMbps float64 `json:"rx_ip_mbps"`
	RxFPS    float64 `json:"rx_fps"`
}

// LatencyNs là latency của lần thử (ns). Nil khi chưa có mẫu (lat_count = 0).
type LatencyNs struct {
	Raw        *MinAvgMax `json:"raw"`
	Calibrated *MinAvgMax `json:"calibrated"`
	JitterAvg  *float64   `json:"jitter_avg"`
	JitterMax  *float64   `json:"jitter_max"`
}

// Histogram là histogram latency: 62 bin giữa (bin 1…62) cùng underflow/overflow.
type Histogram struct {
	OffsetNs  float64  `json:"offset_ns"`
	BinNs     float64  `json:"bin_ns"`
	Underflow uint64   `json:"underflow"`
	Bins      []uint64 `json:"bins"`
	Overflow  uint64   `json:"overflow"`
}

// EventRecord là một sự kiện ghi vào kết quả.
type EventRecord struct {
	T      string `json:"t"`
	Type   string `json:"type"`
	Port   string `json:"port,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// SummaryRow là một dòng `summary`.
type SummaryRow struct {
	IPSize        int      `json:"ip_size"`
	FrameSize     int      `json:"frame_size"`
	Direction     string   `json:"direction"`
	Broadcast     bool     `json:"broadcast"`
	Status        string   `json:"status"`
	Flags         []string `json:"flags"`
	MaxPassPct    *float64 `json:"max_pass_pct"`
	L1Mbps        *float64 `json:"l1_mbps"`
	IPMbps        *float64 `json:"ip_mbps"`
	FPS           *float64 `json:"fps"`
	LatAvgNsAtMax *float64 `json:"lat_avg_ns_at_max"`
}

// --------------------------------------------------------------------------------------------------------------------
// Khối theo mode (docs/06 §2.1). Với mọi mode trừ reset, mode_result là map chiều → khối.

// LatencyRepeat là một lần lặp latency.
type LatencyRepeat struct {
	SeqNo    int     `json:"seq_no"`
	LatMinNs float64 `json:"lat_min_ns"`
	LatAvgNs float64 `json:"lat_avg_ns"`
	LatMaxNs float64 `json:"lat_max_ns"`
	JitAvgNs float64 `json:"jit_avg_ns"`
	JitMaxNs float64 `json:"jit_max_ns"`
	Samples  uint64  `json:"samples"`
}

// LatencyResult là khối mode latency một chiều.
type LatencyResult struct {
	Status            string          `json:"status"` // ok | not_measured (không có throughput)
	RatePct           *float64        `json:"rate_pct"`
	Repeats           []LatencyRepeat `json:"repeats"`
	LatAvgNs          *float64        `json:"lat_avg_ns"`
	Definition        string          `json:"definition"`
	BitForwardingNs   *float64        `json:"bit_forwarding_ns"`
	StoreAndForwardNs *float64        `json:"store_and_forward_ns"`
}

// FrameLossPoint là một điểm đường cong frame loss.
type FrameLossPoint struct {
	SeqNo   int     `json:"seq_no"`
	RatePct float64 `json:"rate_pct"`
	LossPct float64 `json:"loss_pct"`
}

// FrameLossResult là khối mode frame_loss một chiều.
type FrameLossResult struct {
	Points []FrameLossPoint `json:"points"`
}

// B2BRepeat là một lần lặp back-to-back.
type B2BRepeat struct {
	Frames uint64 `json:"frames"`
	AtMax  bool   `json:"at_max"`
	Trials int    `json:"trials"`
}

// B2BResult là khối mode back_to_back một chiều.
type B2BResult struct {
	NMax             uint64      `json:"n_max"`
	ResolutionFrames uint64      `json:"resolution_frames"`
	Repeats          []B2BRepeat `json:"repeats"`
	AvgFrames        float64     `json:"avg_frames"`
	StdevFrames      float64     `json:"stdev_frames"`
	MinFrames        uint64      `json:"min_frames"`
	MaxFrames        uint64      `json:"max_frames"`
	AtMax            bool        `json:"at_max"`
	Note             string      `json:"note,omitempty"`
}

// RecoveryRepeat là một lần lặp recovery.
type RecoveryRepeat struct {
	SeqNo      int      `json:"seq_no"`
	Status     string   `json:"status"`
	RecoveryNs *float64 `json:"recovery_ns"`
	ATb        uint64   `json:"a_tb"`
	BTb        uint64   `json:"b_tb"`
	Flags      []string `json:"flags"`
}

// RecoveryResult là khối mode recovery một chiều.
type RecoveryResult struct {
	Status        string           `json:"status"`
	ThroughputPct *float64         `json:"throughput_pct"`
	OverloadPct   *float64         `json:"overload_pct"`
	Repeats       []RecoveryRepeat `json:"repeats"`
	RecoveryNs    *float64         `json:"recovery_ns"`
	ATb           uint64           `json:"a_tb"`
	BTb           uint64           `json:"b_tb"`
	Flags         []string         `json:"flags"`
}

// ResetTypeResult là kết quả một kiểu reset.
type ResetTypeResult struct {
	Type    string   `json:"type"`
	SeqNo   int      `json:"seq_no"`
	Status  string   `json:"status"`
	ResetNs *float64 `json:"reset_ns"`
	ATb     uint64   `json:"a_tb"`
	BTb     uint64   `json:"b_tb"`
	Flags   []string `json:"flags"`
}

// ResetResult là khối mode reset (một khối chung cho mọi chiều).
type ResetResult struct {
	RatePct *float64          `json:"rate_pct"`
	Types   []ResetTypeResult `json:"types"`
}

// BurstSizeResult là kết quả một cỡ chùm.
type BurstSizeResult struct {
	BurstSize   int      `json:"burst_size"`
	Status      string   `json:"status"`
	BurstTimeNs float64  `json:"burst_time_ns"`
	MinPeriodNs *float64 `json:"min_period_ns"`
	MinGapNs    *float64 `json:"min_gap_ns"`
}

// BurstResult là khối mode burst một chiều.
type BurstResult struct {
	Sizes []BurstSizeResult `json:"sizes"`
}

// SetModeResult mã hóa khối theo mode vào SizeResult.
func (s *SizeResult) SetModeResult(v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("mode_result: %w", err)
	}
	s.ModeResult = raw
	return nil
}

// Marshal trả JSON của kết quả (thụt lề 2, UTF-8).
func Marshal(r *Result) ([]byte, error) {
	return json.MarshalIndent(r, "", "  ")
}

// Unmarshal đọc một kết quả JSON.
func Unmarshal(data []byte) (*Result, error) {
	var r Result
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	return &r, nil
}
