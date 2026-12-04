// Package api cài đặt REST API + WebSocket của hợp đồng C4 (docs/06_RESULT_API.md §4–5).
//
// Gói này không gọi trực tiếp engine hay lớp phần cứng. Nó khai báo các interface phía người dùng (Engine, Device,
// Admin) mà daemon nối vào cài đặt thật (engine A6, slowpath/portmode A5). Hình dạng JSON của kết quả và cấu hình bài
// đo thuộc C5 (A6) nên được giữ nguyên dạng json.RawMessage.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/luantc97/fpga_rfc2544/sw/internal/configstore"
)

// ContractVersion là phiên bản hợp đồng C4 mà gói này cài đặt.
const ContractVersion = "1.0"

// Lỗi chuẩn. Cài đặt của Engine/Device trả (hoặc bọc bằng %w) các lỗi này để API chọn mã HTTP và mã lỗi đúng `06` §4.
var (
	ErrBusy     = errors.New("busy")      // 409 busy: đang có bài đo / selftest / hiệu chuẩn / đổi mode
	ErrNotFound = errors.New("not found") // 404 not_found
	ErrLinkDown = errors.New("link down") // 409 link_down
	ErrHW       = errors.New("hw error")  // 500 hw_error
)

// FieldError là một lỗi gắn với đường dẫn trường (JSON Pointer kiểu "/rate/start" hoặc dạng chấm "rate.start").
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationError chứa mọi lỗi của một cấu hình. API trả 400 invalid_config kèm `fields`.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	if len(e.Fields) == 0 {
		return "invalid config"
	}
	return fmt.Sprintf("invalid config: %s: %s (+%d)", e.Fields[0].Path, e.Fields[0].Message, len(e.Fields)-1)
}

// ValidateMode chọn tập ràng buộc khi kiểm cấu hình bài đo.
type ValidateMode int

const (
	// ValidateFull: schema + ràng buộc chéo `05` §1 + ràng buộc phụ thuộc thiết bị (tốc độ cổng, MAC next-hop đã
	// apply). Dùng cho POST /tests và POST /tests/validate.
	ValidateFull ValidateMode = iota
	// ValidatePortable: schema + ràng buộc chéo, KHÔNG kiểm ràng buộc phụ thuộc thiết bị. Dùng khi lưu/tải lên cấu
	// hình (`06` §4.1), để file từ bản 10G vẫn mở được trên bản 40G.
	ValidatePortable
)

// Validation là kết quả kiểm một cấu hình bài đo.
type Validation struct {
	Valid     bool         `json:"valid"`
	Errors    []FieldError `json:"errors"`
	Warnings  []string     `json:"warnings"`
	EstimateS float64      `json:"estimate_s"` // cận trên, `05` §8; 0 nếu cấu hình không hợp lệ
}

// TestInfo là một dòng trong danh sách kết quả (GET /tests) và phần trạng thái của bài đo đang chạy.
type TestInfo struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Mode       string  `json:"mode"`
	Status     string  `json:"status"` // running, waiting_operator, completed, aborted, error
	StartedAt  string  `json:"started_at"`
	FinishedAt string  `json:"finished_at,omitempty"`
	EstimateS  float64 `json:"estimate_s,omitempty"`
}

// Engine là phần API cần từ engine bài đo (A6) và kho kết quả.
type Engine interface {
	// Validate kiểm một cấu hình bài đo (thân là JSON theo schema/test_config.schema.json).
	// Cấu hình sai không phải lỗi Go: trả Validation{Valid:false, Errors:...}, err = nil.
	Validate(ctx context.Context, config json.RawMessage, mode ValidateMode) (Validation, error)
	// Start kiểm đầy đủ rồi bắt đầu bài đo, trả id. Lỗi: *ValidationError, ErrBusy, ErrLinkDown, ErrHW.
	Start(ctx context.Context, config json.RawMessage) (TestInfo, error)
	// Current trả bài đo đang chạy (ok = false nếu rảnh).
	Current() (info TestInfo, ok bool)
	// Abort dừng bài đo đang chạy có id này. ErrNotFound nếu id không phải bài đang chạy.
	Abort(ctx context.Context, id string) error
	// OperatorAck chuyển xác nhận của người vận hành ("reset_done" | "skip"). ErrNotFound nếu không có gì đang chờ.
	OperatorAck(ctx context.Context, ack string) error

	// ListResults liệt kê kết quả đã lưu (gồm bài đang chạy), mới nhất trước.
	ListResults(ctx context.Context) ([]TestInfo, error)
	// Result trả result.json (C5) của một bài đo; với bài đang chạy là kết quả tới hiện tại.
	Result(ctx context.Context, id string) (json.RawMessage, error)
	// ResultFile trả nội dung file "result.json", "result.csv" hoặc "summary.csv".
	ResultFile(ctx context.Context, id, name string) ([]byte, error)
	// DeleteResult xóa kết quả đã xong. ErrBusy nếu là bài đang chạy (API gọi Abort trong trường hợp đó).
	DeleteResult(ctx context.Context, id string) error

	// Calibration trả bảng hiệu chuẩn hiện tại; RunCalibration chạy hiệu chuẩn (ErrBusy nếu bận).
	Calibration(ctx context.Context) (json.RawMessage, error)
	RunCalibration(ctx context.Context, req CalibrationRequest) (json.RawMessage, error)
	// Selftest chạy loopback PMA + chèn lỗi, trả từng mục PASS/FAIL (ErrBusy nếu bận).
	Selftest(ctx context.Context) (json.RawMessage, error)
}

// CalibrationRequest là thân POST /calibration. IPSizes rỗng = bộ mặc định của engine.
type CalibrationRequest struct {
	IPSizes []int `json:"ip_sizes,omitempty"`
}

// DeviceInfo mô tả thiết bị (cho /status và created_by của cấu hình đã lưu).
type DeviceInfo struct {
	Variant       string `json:"variant"` // "10g" | "40g"
	HWVersion     string `json:"hw_version"`
	SWVersion     string `json:"sw_version"`
	BuildID       uint32 `json:"build_id"`
	TBFreqHz      uint64 `json:"tb_freq_hz"`
	DatapathBytes int    `json:"datapath_bytes"`
}

// PortModule là thông tin module quang đọc từ EEPROM.
type PortModule struct {
	Present bool   `json:"present"`
	Vendor  string `json:"vendor,omitempty"`
	Part    string `json:"part,omitempty"`
}

// Port là cấu hình + trạng thái một cổng đo (GET /ports, PUT /ports/{p}).
type Port struct {
	Name         string     `json:"name"` // "p1" | "p2"
	MAC          string     `json:"mac"`
	IPv4         string     `json:"ipv4"` // dạng CIDR, "" nếu chưa đặt
	GW4          string     `json:"gw4"`
	IPv6         string     `json:"ipv6"`
	GW6          string     `json:"gw6"`
	NextHopMAC4  string     `json:"next_hop_mac4"` // MAC next-hop đã apply xuống phần cứng cho IPv4, "" nếu chưa
	NextHopMAC6  string     `json:"next_hop_mac6"`
	NextHopSrc4  string     `json:"next_hop_source4"` // "resolved" | "manual" | ""
	NextHopSrc6  string     `json:"next_hop_source6"`
	Link         string     `json:"link"`          // "up" | "down"
	SpeedSetting string     `json:"speed_setting"` // "auto" | "10g" | "1g" | "40g"
	Speed        string     `json:"speed"`         // tốc độ đang chạy: "1g" | "10g" | "40g" | ""
	SpeedSource  string     `json:"speed_source"`  // "eeprom" | "probe" | "manual" | "fixed"
	LineRateMbps float64    `json:"line_rate_mbps"`
	PortClkHz    uint64     `json:"port_clk_hz"`
	TxClkMeasHz  uint64     `json:"tx_clk_meas_hz"`
	Module       PortModule `json:"module"`
}

// PortConfig là thân PUT /ports/{p}. Trường nil = giữ nguyên.
type PortConfig struct {
	MAC  *string `json:"mac,omitempty"`
	IPv4 *string `json:"ipv4,omitempty"`
	GW4  *string `json:"gw4,omitempty"`
	IPv6 *string `json:"ipv6,omitempty"`
	GW6  *string `json:"gw6,omitempty"`
}

// ResolveResult là kết quả POST /ports/{p}/resolve.
type ResolveResult struct {
	IPVersion int     `json:"ip_version"`
	Gateway   string  `json:"gateway"`
	MAC       string  `json:"mac"`
	Source    string  `json:"source"` // "arp" | "ndp" | "cache"
	AgeS      float64 `json:"age_s"`
}

// ApplyResult là kết quả POST /ports/{p}/apply.
type ApplyResult struct {
	IPVersion int    `json:"ip_version"`
	MAC       string `json:"mac"`
	Source    string `json:"source"` // "resolved" | "manual"
}

// PingRequest / PingResult cho POST /ports/{p}/ping.
type PingRequest struct {
	Addr  string `json:"addr"`
	Count int    `json:"count,omitempty"` // mặc định 3
}

type PingResult struct {
	Addr     string    `json:"addr"`
	Sent     int       `json:"sent"`
	Received int       `json:"received"`
	RTTms    []float64 `json:"rtt_ms"`
	Output   string    `json:"output,omitempty"`
}

// Neighbor là một dòng bảng neighbor của netns cổng.
type Neighbor struct {
	IP    string `json:"ip"`
	MAC   string `json:"mac"`
	State string `json:"state"`
}

// NetworkConfig là cấu hình mạng quản trị (GET/PUT /system/network).
type NetworkConfig struct {
	Interface   string `json:"interface"` // thường "eth0"
	Address     string `json:"address"`   // CIDR, "" = DHCP
	Gateway     string `json:"gateway"`
	DHCP        bool   `json:"dhcp"`
	HTTPSPort   int    `json:"https_port"`   // mặc định 443
	HTTPPort    int    `json:"http_port"`    // mặc định 80
	HTTPEnabled bool   `json:"http_enabled"` // true = cổng HTTP chỉ chuyển hướng sang HTTPS
}

// Network là cấu hình mạng quản trị (GET/PUT /system/network). Không thuộc lớp phần cứng (A5); cài đặt mặc định là
// FileNetwork (lưu file, daemon áp dụng cổng nghe khi khởi động lại).
type Network interface {
	Network(ctx context.Context) (NetworkConfig, error)
	SetNetwork(ctx context.Context, cfg NetworkConfig) (NetworkConfig, error)
}

// Device là phần API cần từ lớp phần cứng / slow path / mode cổng (A5). Mọi p là "p1" hoặc "p2".
type Device interface {
	Info(ctx context.Context) (DeviceInfo, error)
	Ports(ctx context.Context) ([]Port, error)
	SetPort(ctx context.Context, p string, cfg PortConfig) (Port, error) // *ValidationError nếu giá trị sai; ErrBusy
	SetSpeed(ctx context.Context, p, speed string) (Port, error)         // ErrBusy khi đang đo; *ValidationError
	Resolve(ctx context.Context, p string, ipVersion int) (ResolveResult, error)
	// Apply ghi MAC next-hop: mac rỗng = dùng kết quả resolve gần nhất.
	Apply(ctx context.Context, p string, ipVersion int, mac string) (ApplyResult, error)
	Ping(ctx context.Context, p string, req PingRequest) (PingResult, error)
	Neighbors(ctx context.Context, p string) ([]Neighbor, error)
	Counters(ctx context.Context, p string) (json.RawMessage, error)
	// Warnings là các cảnh báo hiện hành cho /status (clock lệch, module lạ, …).
	Warnings(ctx context.Context) []string

	// ReadReg / WriteReg chỉ dùng cho /debug/reg khi daemon chạy --debug.
	ReadReg(ctx context.Context, offset uint32) (uint32, error)
	WriteReg(ctx context.Context, offset, value uint32) error
}

// ConfigValidator nối Engine.Validate (chế độ ValidatePortable) thành Validator của configstore, dùng khi lưu và tải
// lên cấu hình (`06` §4.1).
func ConfigValidator(e Engine) func(ctx context.Context, cfg json.RawMessage) ([]configstore.FieldError, []string, error) {
	return func(ctx context.Context, cfg json.RawMessage) ([]configstore.FieldError, []string, error) {
		v, err := e.Validate(ctx, cfg, ValidatePortable)
		if err != nil {
			return nil, nil, err
		}
		out := make([]configstore.FieldError, len(v.Errors))
		for i, f := range v.Errors {
			out[i] = configstore.FieldError(f)
		}
		return out, v.Warnings, nil
	}
}
