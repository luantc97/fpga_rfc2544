// Package hw là hợp đồng C6: giao diện Go giữa lớp phần cứng (A5) và engine/API (A6, A7).
//
// Nguồn: docs/07_PLAN.md §2.1. Phiên bản hợp đồng: xem ContractVersion. Thay đổi file này = thay đổi hợp đồng
// (ADR + chủ dự án duyệt, CLAUDE.md §2).
//
// Có hai cài đặt cùng một mã điều khiển (A5): phần cứng thật qua UIO, và mô phỏng (internal/sim: thanh ghi giả + mô
// hình DUT). Engine và API chỉ thấy interface HW dưới đây.
//
// Quy ước:
//   - Cổng đánh số 1 (p1) và 2 (p2).
//   - Thời gian dài dùng time.Duration; giá trị timebase thô dùng uint64 với hậu tố Tb (tick của TB_FREQ_HZ).
//   - Tốc độ là % line rate L1 của cổng ở mode hiện tại (docs/05 §1.2), tên có hậu tố Pct.
package hw

import (
	"context"
	"errors"
	"net"
	"time"
)

// ContractVersion là phiên bản hợp đồng C6 mà file này cài đặt.
const ContractVersion = "1.0"

// PortID là số thứ tự cổng đo: 1 hoặc 2.
type PortID int

const (
	P1 PortID = 1
	P2 PortID = 2
)

// Ports liệt kê các cổng theo thứ tự.
var Ports = []PortID{P1, P2}

// String trả "p1" / "p2" như trong API và kết quả.
func (p PortID) String() string {
	switch p {
	case P1:
		return "p1"
	case P2:
		return "p2"
	}
	return "p?"
}

// Variant là bản sản phẩm.
type Variant string

const (
	Variant10G Variant = "10g" // xczu6eg, PG292, DW = 8
	Variant40G Variant = "40g" // xczu19eg, PG211, DW = 32
)

// Speed là mode thực tế của cổng (PORT_SPEED_ACT).
type Speed string

const (
	Speed1G  Speed = "1g"
	Speed10G Speed = "10g"
	Speed40G Speed = "40g"
)

// SpeedSetting là lựa chọn của người dùng cho mode cổng (PUT /ports/{p}/speed).
type SpeedSetting string

const (
	SpeedAuto   SpeedSetting = "auto"
	SpeedSet10G SpeedSetting = "10g"
	SpeedSet1G  SpeedSetting = "1g"
	SpeedSet40G SpeedSetting = "40g" // bản 40G chỉ nhận giá trị này hoặc auto
)

// SpeedSource cho biết mode hiện tại được quyết định từ đâu (ADR-005).
type SpeedSource string

const (
	SpeedSourceEEPROM SpeedSource = "eeprom"
	SpeedSourceProbe  SpeedSource = "probe"
	SpeedSourceManual SpeedSource = "manual"
	SpeedSourceFixed  SpeedSource = "fixed" // bản 40G: chỉ có 40G
)

// Info mô tả phần cứng (thanh ghi toàn cục, docs/04 §1).
type Info struct {
	Variant       Variant
	DatapathBytes int    // DW: 8 hoặc 32 (CAPS[29:24])
	TbFreqHz      uint64 // TB_FREQ_HZ
	BuildID       uint32 // BUILD_ID (Unix time)
	HwVersion     string // "major.minor.patch" từ VERSION
	RegsContract  string // phiên bản C2 mà phần mềm được sinh theo
	NPorts        int
	HistBins      int
	SeqWindow     int
	HasRFC2544    bool
	HasModeSwitch bool // bản 10G: đổi được 1G/10G
	Simulated     bool // true khi chạy trên internal/sim
}

// ModuleInfo là thông tin module quang (SFP/QSFP).
type ModuleInfo struct {
	PinsWired   bool // board có nối chân module (PORT_STATUS.MOD_INFO_VALID); false thì các trường dưới không tin được
	Present     bool
	LOS         bool
	EEPROMValid bool // đọc được EEPROM
	Vendor      string
	Part        string
	Serial      string
	NominalMbps int // tốc độ danh định theo EEPROM (0 = không rõ)
}

// NextHopSource là nguồn MAC next-hop đã apply.
type NextHopSource string

const (
	NextHopNone     NextHopSource = ""
	NextHopResolved NextHopSource = "resolved"
	NextHopManual   NextHopSource = "manual"
)

// NextHop là MAC next-hop đã ghi xuống phần cứng cho một phiên bản IP.
type NextHop struct {
	MAC       net.HardwareAddr // nil = chưa apply
	Source    NextHopSource
	AppliedAt time.Time
}

// Applied cho biết đã có MAC next-hop.
func (n NextHop) Applied() bool { return len(n.MAC) == 6 }

// PortState là trạng thái một cổng (docs/07 §2.1 PortState).
type PortState struct {
	Port         PortID
	LinkUp       bool
	BlockLock    bool
	Speed        Speed        // mode thực tế
	SpeedSetting SpeedSetting // lựa chọn của người dùng
	SpeedSource  SpeedSource
	SpeedChanges uint16 // PORT_SPEED_ACT[31:16]: tăng khi mode đổi (phát hiện đổi ngoài ý muốn, docs/05 §5)
	LineRateMbps uint32 // LINE_RATE_MBPS
	PortClkHz    uint32 // PORT_CLK_HZ danh định
	TxClkMeasHz  uint32 // đo được; 0 = không có clock
	RxClkMeasHz  uint32
	Module       ModuleInfo
	MAC          net.HardwareAddr // MAC cổng (SRC_MAC)
	NextHopV4    NextHop
	NextHopV6    NextHop
}

// NextHop trả next-hop đã apply cho phiên bản IP (4 hoặc 6).
func (s PortState) NextHop(ipVersion int) NextHop {
	if ipVersion == 6 {
		return s.NextHopV6
	}
	return s.NextHopV4
}

// Injection là cấu hình chèn lỗi (chỉ selftest; engine để nil).
type Injection struct {
	DropN, DupN, ReorderN, CorruptN uint32 // 0 = tắt loại đó
}

// TrialSpec là mọi thứ một lần thử cần (docs/05 §3 bước 2, §6).
type TrialSpec struct {
	IPVersion int // 4 hoặc 6
	IPSize    int // 46…1600 (IPv6 ≥ 64)

	// TxPorts là các cổng phát (mask TRIAL_CTRL). Cổng không phát vẫn nhận và được snapshot.
	TxPorts []PortID

	// RatePct là tốc độ (% line rate L1) cho mọi cổng phát. RatePctByPort ghi đè cho từng cổng nếu có.
	RatePct       float64
	RatePctByPort map[PortID]float64

	// Hai pha (recovery): sau Phase2 kể từ start_tb mọi cổng chuyển sang Rate2Pct. Phase2 = 0 là tắt.
	Phase2   time.Duration
	Rate2Pct float64

	Duration time.Duration // độ dài trial (TRIAL_DURATION); back-to-back dùng làm timeout
	PktLimit uint64        // số seq tối đa mỗi cổng phát (0 = không giới hạn)

	BurstN      uint32        // khung mỗi chùm (0 = tắt)
	BurstPeriod time.Duration // chu kỳ chùm
	BcastN      uint32        // 1 khung broadcast sau mỗi N gói test (0 = tắt)

	Settle time.Duration // chờ thêm sau drain 2 s (settle_s)

	SeqStart uint32     // seq gói đầu (mặc định 0; chỉ để kiểm quay vòng)
	Inject   *Injection // chỉ selftest
}

// RateFor trả tốc độ của cổng p theo spec.
func (s TrialSpec) RateFor(p PortID) float64 {
	if r, ok := s.RatePctByPort[p]; ok {
		return r
	}
	return s.RatePct
}

// Transmits cho biết cổng p có phát trong spec.
func (s TrialSpec) Transmits(p PortID) bool {
	for _, q := range s.TxPorts {
		if q == p {
			return true
		}
	}
	return false
}

// LearnResult là kết quả learning (docs/05 §3 bước 3–4, §4.1).
type LearnResult struct {
	LearnTx map[PortID]uint64 // learn_tx của từng cổng
	LearnRx map[PortID]uint64 // learn_rx của từng cổng
	// PTBSeen: có ICMP PTB / frag-needed về cổng p trong lúc learning (cho trạng thái mtu_exceeded).
	PTBSeen map[PortID]bool
}

// TxCounters là bộ đếm TX của một cổng (docs/04 §3.1).
type TxCounters struct {
	TxPkts      uint64
	TxFirstTb   uint64
	TxLastTb    uint64
	LearnTx     uint64
	SlowTxPkts  uint64
	SlowTxBytes uint64
	InjDrop     uint64
	InjDup      uint64
	InjReorder  uint64
	InjCorrupt  uint64
	BcastTx     uint64
	Phase2Tb    uint64
}

// ClsCounters là bộ đếm phân loại RX (docs/04 §3.2).
type ClsCounters struct {
	RxTotal        uint64
	RxErr          uint64
	PauseRx        uint64
	Ctrl           uint64
	MacMismatch    uint64
	Frag           uint64
	IPOpt          uint64
	WrongPort      uint64
	BadMagic       uint64
	Other          uint64
	Test           uint64
	SlowRxPkts     uint64
	SlowRxOverflow uint64
}

// RxCounters là bộ đếm checker (docs/04 §3.3). LatMin/LatMax đã tách từ lat_min_max.
type RxCounters struct {
	RxPkts       uint64
	RxBytes      uint64
	Stale        uint64
	LearnRx      uint64
	PayloadErr   uint64
	Gap          uint64
	Late         uint64
	LateOld      uint64
	Dup          uint64
	LatCount     uint64
	LatSum       uint64 // tick
	LatMin       uint32 // tick; 0xFFFFFFFF khi LatCount = 0
	LatMax       uint32 // tick
	JitCount     uint64
	JitSum       uint64 // tick
	JitMax       uint32 // tick
	RxFirstTb    uint64
	RxLastTb     uint64
	BcastRx      uint64
	GapEvents    uint64
	LossLastTs   uint64
	IatMax       uint64 // tick
	IatMaxEndTb  uint64
	Hist         [64]uint64 // bin 0 underflow, 1…62, 63 overflow
	HistOffsetTb uint32     // HIST_OFFSET lúc đo
	HistShift    uint8      // bề rộng bin = 2^HistShift tick
}

// PortCounters là toàn bộ bộ đếm thô của một cổng trong một snapshot.
type PortCounters struct {
	Tx  TxCounters
	Cls ClsCounters
	Rx  RxCounters
}

// TrialCounters là kết quả thô của một lần thử (docs/05 §3 bước 6–9).
type TrialCounters struct {
	TrialID uint8
	StartTb uint64 // TRIAL_START_TB
	EndTb   uint64 // TRIAL_END_TB
	SnapTb  uint64 // TB_NOW lúc snapshot (cảnh báo rx_last_tb quá gần, docs/05 §3 bước 10)
	Aborted bool   // dừng bằng ctx (STOP)
	Ports   map[PortID]PortCounters
	// Trạng thái cổng lúc kết thúc, để engine kiểm link rớt / mode đổi ngoài ý muốn (docs/05 §5).
	LinkUpAtEnd  map[PortID]bool
	SpeedChanges map[PortID]uint16
	// NeighborChanged: neighbor của cổng phát đổi trong lần thử (cờ neighbor_changed).
	NeighborChanged bool
	Warnings        []string
}

// TrialProgress là số đếm tạm trong lúc trial chạy (sự kiện trial_progress).
type TrialProgress struct {
	Running   bool
	Learning  bool
	TrialID   uint8
	ElapsedTb uint64
	TxPkts    map[PortID]uint64
	RxPkts    map[PortID]uint64
}

// EventType là loại sự kiện phần cứng (docs/06 §5; icmp_ptb ghi vào kết quả).
type EventType string

const (
	EventLinkChange     EventType = "link_change"
	EventSpeedChange    EventType = "speed_change"
	EventModuleChange   EventType = "module_change"
	EventNeighborChange EventType = "neighbor_change"
	EventICMPPTB        EventType = "icmp_ptb"
)

// Event là một sự kiện phần cứng.
type Event struct {
	Type   EventType
	Port   PortID
	Time   time.Time
	Detail map[string]any // ví dụ {"link": "up"}, {"speed": "1g", "source": "probe"}, {"ip_version": 4, "mac": "..."}
}

// SelftestItem là một mục selftest.
type SelftestItem struct {
	Name   string
	Pass   bool
	Detail string
}

// SelftestResult là kết quả selftest (loopback PMA + chèn lỗi).
type SelftestResult struct {
	Pass  bool
	Items []SelftestItem
}

// Lỗi chuẩn của lớp phần cứng. Engine/API so bằng errors.Is.
var (
	ErrBusy        = errors.New("hw: busy")                     // đang có trial/selftest/đổi mode (API 409)
	ErrLinkDown    = errors.New("hw: link down")                //
	ErrRejected    = errors.New("hw: start rejected")           // REJECTED hoặc CFG_ERR (lỗi cấu hình)
	ErrTimeout     = errors.New("hw: timeout waiting for done") // lỗi phần cứng
	ErrInvalidSpec = errors.New("hw: invalid trial spec")
	ErrNoNextHop   = errors.New("hw: next-hop MAC not applied")
	ErrUnsupported = errors.New("hw: not supported on this variant")
	ErrInvalidPort = errors.New("hw: invalid port")
)

// HW là các thao tác lớp phần cứng cung cấp cho engine (docs/07 §2.1).
//
// Đồng thời: PrepareTrial/RunLearning/RunTrial/Selftest/SetSpeed không chạy song song với nhau (trả ErrBusy).
// Info/PortState/Progress/Events gọi được bất kỳ lúc nào.
type HW interface {
	Info() Info
	PortState(p PortID) (PortState, error)

	// PrepareTrial nạp IP_SIZE, phiên bản IP, inc từ RatePct, PKT_LIMIT, hai pha, chùm, broadcast, cổng phát
	// (docs/05 §3 bước 2). Kiểm link, cùng mode, MAC next-hop đã apply cho cổng phát.
	PrepareTrial(spec TrialSpec) error

	// RunLearning chạy learning 1 s ở 1000 pps, chờ 10 ms, snapshot, trả learn_tx/learn_rx (bước 3–4).
	RunLearning(ctx context.Context, spec TrialSpec) (LearnResult, error)

	// RunTrial chạy bước 6–9: CLEAR, TRIAL_ID kế tiếp, START, chờ BUSY rồi DONE, drain 2 s + Settle, SNAPSHOT.
	// Hủy ctx → STOP, snapshot lần thử dở, trả bộ đếm với Aborted = true cùng ctx.Err().
	RunTrial(ctx context.Context, spec TrialSpec) (TrialCounters, error)

	// Progress trả số đếm tạm của trial đang chạy (Running = false nếu không có).
	Progress() TrialProgress

	// Events đăng ký nhận sự kiện; gọi hàm trả về để hủy đăng ký. Mỗi người đăng ký có kênh riêng; nếu kênh đầy
	// thì sự kiện của người đó bị bỏ (không chặn phần cứng).
	Events() (<-chan Event, func())

	// SetSpeed đổi mode cổng qua portmode (chỉ khi rảnh, ErrBusy nếu không). Chờ xong trình tự docs/02 §6.
	SetSpeed(ctx context.Context, p PortID, s SpeedSetting) error

	// Selftest chạy loopback PMA + chèn lỗi, trả từng mục PASS/FAIL.
	Selftest(ctx context.Context) (SelftestResult, error)

	// Lock giữ khóa toàn cục của daemon cho một việc dài (một bài đo, hiệu chuẩn) để SetSpeed/Selftest từ chỗ khác
	// nhận ErrBusy giữa các lần thử. Trả ErrBusy nếu đã có người giữ. PrepareTrial/RunLearning/RunTrial không kiểm
	// khóa này (engine giữ khóa suốt bài đo rồi gọi chúng); SetSpeed và Selftest tự lấy khóa (docs/02 §9).
	Lock(owner string) (unlock func(), err error)
}
