package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/events"
	"github.com/luantc97/fpga_rfc2544/sw/internal/configstore"
	"github.com/luantc97/fpga_rfc2544/sw/internal/webui"
)

// Prefix là gốc của REST API.
const Prefix = "/api/v1"

// SessionCookie là tên cookie phiên.
const SessionCookie = "tput_session"

// MaxJSONBody giới hạn thân yêu cầu JSON (trừ tải lên cấu hình, giới hạn riêng 256 KB).
const MaxJSONBody = 1 << 20

// Config gom các phần server cần. Engine, Device, Configs, Hub, Users là bắt buộc.
type Config struct {
	Engine   Engine
	Device   Device
	Network  Network // nil = /system/network trả 404
	Configs  *configstore.Store
	Hub      *events.Hub
	Users    *auth.Store
	Sessions *auth.Sessions // nil = auth.NewSessions(8 h)
	Limiter  *auth.Limiter  // nil = auth.NewLimiter() (5 lần / 5 phút)
	Audit    auth.Auditor   // nil = bỏ nhật ký
	TLS      *TLSManager    // nil = không có /system/tls
	Debug    bool           // daemon chạy --debug: bật /debug/* (SEC-10)
	Web      http.Handler   // nil = webui.Handler(nil) (bản nhúng)
	Logger   *log.Logger    // nil = log.Default()
	// InsecureCookie bỏ cờ Secure của cookie: CHỈ dùng trong test qua HTTP thường.
	InsecureCookie bool
}

// Server là REST API + WebSocket của C4.
type Server struct {
	cfg      Config
	mux      *http.ServeMux
	patterns []string
	log      *log.Logger
	started  time.Time
}

type principalKind string

const (
	kindSession principalKind = "session"
	kindToken   principalKind = "token"
	kindLocal   principalKind = "local" // socket Unix chỉ root (SEC-07)
)

// Principal là người đang gọi API.
type Principal struct {
	Name       string        `json:"name"`
	Role       auth.Role     `json:"role"`
	Kind       principalKind `json:"kind"`
	MustChange bool          `json:"must_change_password"`
	sessionID  string
}

type ctxKey int

const (
	keyPrincipal ctxKey = iota
	keyLocal
)

// New tạo server.
func New(cfg Config) (*Server, error) {
	if cfg.Engine == nil || cfg.Device == nil || cfg.Configs == nil || cfg.Hub == nil || cfg.Users == nil {
		return nil, errors.New("api: thiếu Engine, Device, Configs, Hub hoặc Users")
	}
	if cfg.Sessions == nil {
		cfg.Sessions = auth.NewSessions(0)
	}
	if cfg.Limiter == nil {
		cfg.Limiter = auth.NewLimiter()
	}
	if cfg.Audit == nil {
		cfg.Audit = nopAudit{}
	}
	if cfg.Web == nil {
		cfg.Web = webui.Handler(nil)
	}
	if cfg.Logger == nil {
		cfg.Logger = log.Default()
	}
	s := &Server{cfg: cfg, mux: http.NewServeMux(), log: cfg.Logger, started: time.Now()}
	s.routes()
	return s, nil
}

type nopAudit struct{}

func (nopAudit) Audit(auth.AuditEvent) {}

// Handler trả handler cho kết nối mạng (HTTPS trên eth0 / 127.0.0.1): cần đăng nhập hoặc token.
func (s *Server) Handler() http.Handler { return s.secure(s.mux) }

// LocalHandler trả handler cho socket Unix chỉ root: mọi yêu cầu được coi là admin, không cần đăng nhập (SEC-07).
// Chỉ phục vụ handler này trên listener do ListenUnix tạo.
func (s *Server) LocalHandler() http.Handler {
	h := s.secure(s.mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), keyLocal, true)))
	})
}

func (s *Server) secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; connect-src 'self'; "+
			"frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, Prefix+"/") || r.URL.Path == Prefix {
			hd.Set("Cache-Control", "no-store")
		}
		h.ServeHTTP(w, r)
	})
}

// ---------- lỗi ----------

// APIError là thân lỗi `{"error": {...}}` của `06` §4.
type APIError struct {
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Fields  []FieldError `json:"fields,omitempty"`
}

// Mã lỗi. Bảy mã đầu có trong `06` §4; các mã sau là phần bổ sung đề xuất (docs/09 Q-17).
const (
	CodeInvalidConfig  = "invalid_config"
	CodeBusy           = "busy"
	CodeNotFound       = "not_found"
	CodeLinkDown       = "link_down"
	CodeUnauthorized   = "unauthorized"
	CodeForbidden      = "forbidden"
	CodeHWError        = "hw_error"
	CodeBadRequest     = "bad_request"
	CodeConflict       = "conflict"
	CodeTooLarge       = "too_large"
	CodeLocked         = "locked"
	CodeMustChange     = "password_change_required"
	CodeReadOnly       = "read_only"
	CodeInternal       = "internal"
	CodeMethodNotAllow = "method_not_allowed"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if raw, ok := v.(json.RawMessage); ok {
		_, _ = w.Write(raw)
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, msg string, fields ...FieldError) {
	writeJSON(w, status, map[string]APIError{"error": {Code: code, Message: msg, Fields: fields}})
}

// writeBackendErr chuyển lỗi của engine/device/configstore thành mã HTTP và mã lỗi.
func (s *Server) writeBackendErr(w http.ResponseWriter, err error) {
	var ve *ValidationError
	var cve *configstore.ValidationError
	switch {
	case errors.As(err, &ve):
		writeErr(w, http.StatusBadRequest, CodeInvalidConfig, "cấu hình không hợp lệ", ve.Fields...)
	case errors.As(err, &cve):
		fs := make([]FieldError, len(cve.Fields))
		for i, f := range cve.Fields {
			fs[i] = FieldError(f)
		}
		writeErr(w, http.StatusBadRequest, CodeInvalidConfig, "cấu hình không hợp lệ", fs...)
	case errors.Is(err, ErrBusy):
		writeErr(w, http.StatusConflict, CodeBusy, "thiết bị đang bận (bài đo, selftest, hiệu chuẩn hoặc đổi mode)")
	case errors.Is(err, ErrLinkDown):
		writeErr(w, http.StatusConflict, CodeLinkDown, err.Error())
	case errors.Is(err, ErrNotFound), errors.Is(err, configstore.ErrNotFound):
		writeErr(w, http.StatusNotFound, CodeNotFound, "không tìm thấy")
	case errors.Is(err, configstore.ErrConflict):
		writeErr(w, http.StatusConflict, CodeConflict, err.Error())
	case errors.Is(err, configstore.ErrReadOnly):
		writeErr(w, http.StatusForbidden, CodeReadOnly, err.Error())
	case errors.Is(err, configstore.ErrTooLarge):
		writeErr(w, http.StatusRequestEntityTooLarge, CodeTooLarge, err.Error())
	case errors.Is(err, ErrHW):
		writeErr(w, http.StatusInternalServerError, CodeHWError, err.Error())
	default:
		s.log.Printf("api: lỗi nội bộ: %v", err)
		writeErr(w, http.StatusInternalServerError, CodeInternal, "lỗi nội bộ")
	}
}

// readJSON đọc thân JSON vào v; trả false (đã ghi lỗi) nếu sai.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, MaxJSONBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, CodeTooLarge, "thân yêu cầu quá lớn")
			return false
		}
		if errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, "thiếu thân yêu cầu JSON")
			return false
		}
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "JSON không hợp lệ: "+err.Error())
		return false
	}
	if dec.More() {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "có dữ liệu thừa sau đối tượng JSON")
		return false
	}
	return true
}

// readRaw đọc thân là một đối tượng JSON nguyên dạng.
func readRaw(w http.ResponseWriter, r *http.Request) (json.RawMessage, bool) {
	var raw json.RawMessage
	if !readJSON(w, r, &raw) {
		return nil, false
	}
	t := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(t, "{") {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "thân phải là một đối tượng JSON")
		return nil, false
	}
	return raw, true
}

// ---------- xác thực, quyền ----------

func remoteIP(r *http.Request) string {
	if r.Context().Value(keyLocal) != nil {
		return "unix"
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) principal(r *http.Request) (Principal, bool) {
	if r.Context().Value(keyLocal) != nil {
		return Principal{Name: "root", Role: auth.Admin, Kind: kindLocal}, true
	}
	if h := r.Header.Get("Authorization"); h != "" {
		tok, ok := strings.CutPrefix(h, "Bearer ")
		if !ok {
			return Principal{}, false
		}
		t, ok := s.cfg.Users.CheckToken(strings.TrimSpace(tok))
		if !ok {
			return Principal{}, false
		}
		return Principal{Name: "token:" + t.ID, Role: t.Role, Kind: kindToken}, true
	}
	c, err := r.Cookie(SessionCookie)
	if err != nil || c.Value == "" {
		return Principal{}, false
	}
	ss, ok := s.cfg.Sessions.Get(c.Value)
	if !ok {
		return Principal{}, false
	}
	return Principal{Name: ss.User, Role: ss.Role, Kind: kindSession, MustChange: ss.MustChange, sessionID: ss.ID}, true
}

func principalOf(r *http.Request) Principal {
	p, _ := r.Context().Value(keyPrincipal).(Principal)
	return p
}

func stateChanging(m string) bool {
	return m != http.MethodGet && m != http.MethodHead && m != http.MethodOptions
}

// routeOpts mô tả yêu cầu quyền của một route.
type routeOpts struct {
	role       auth.Role // "" = không cần đăng nhập
	allowStale bool      // cho phép khi phiên còn phải đổi mật khẩu
	debugOnly  bool
}

func (s *Server) handle(pattern string, o routeOpts, h http.HandlerFunc) {
	method, path, _ := strings.Cut(pattern, " ")
	s.patterns = append(s.patterns, pattern)
	s.mux.HandleFunc(method+" "+Prefix+path, func(w http.ResponseWriter, r *http.Request) {
		if o.debugOnly && !s.cfg.Debug {
			writeErr(w, http.StatusNotFound, CodeNotFound, "chỉ có khi daemon chạy --debug")
			return
		}
		local := r.Context().Value(keyLocal) != nil
		bearer := r.Header.Get("Authorization") != ""
		// Chống CSRF (SEC-05): yêu cầu thay đổi trạng thái từ trình duyệt phải có X-Requested-With.
		if stateChanging(r.Method) && !local && !bearer && r.Header.Get("X-Requested-With") == "" {
			writeErr(w, http.StatusForbidden, CodeForbidden, "thiếu header X-Requested-With")
			return
		}
		if o.role == "" {
			h(w, r)
			return
		}
		p, ok := s.principal(r)
		if !ok {
			writeErr(w, http.StatusUnauthorized, CodeUnauthorized, "cần đăng nhập hoặc token hợp lệ")
			return
		}
		if p.MustChange && !o.allowStale {
			writeErr(w, http.StatusForbidden, CodeMustChange, "phải đổi mật khẩu mặc định trước (PUT /api/v1/auth/password)")
			return
		}
		if !p.Role.AtLeast(o.role) {
			writeErr(w, http.StatusForbidden, CodeForbidden, fmt.Sprintf("cần quyền %s", o.role))
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), keyPrincipal, p)))
	})
}

func (s *Server) audit(r *http.Request, action, outcome string, detail map[string]any) {
	p := principalOf(r)
	s.cfg.Audit.Audit(auth.AuditEvent{Action: action, User: p.Name, Remote: remoteIP(r), Outcome: outcome, Detail: detail})
}

var (
	anyone   = routeOpts{}
	viewer   = routeOpts{role: auth.Viewer}
	operator = routeOpts{role: auth.Operator}
	admin    = routeOpts{role: auth.Admin}
)

func (s *Server) routes() {
	h := s.handle
	h("POST /auth/login", anyone, s.login)
	h("POST /auth/logout", routeOpts{role: auth.Viewer, allowStale: true}, s.logout)
	h("PUT /auth/password", routeOpts{role: auth.Viewer, allowStale: true}, s.changePassword)
	h("GET /auth/me", routeOpts{role: auth.Viewer, allowStale: true}, s.me)

	h("GET /status", viewer, s.status)

	h("GET /ports", viewer, s.ports)
	h("PUT /ports/{p}", operator, s.setPort)
	h("PUT /ports/{p}/speed", operator, s.setSpeed)
	h("POST /ports/{p}/resolve", operator, s.resolve)
	h("POST /ports/{p}/apply", operator, s.apply)
	h("POST /ports/{p}/ping", operator, s.ping)
	h("GET /ports/{p}/neighbors", viewer, s.neighbors)
	h("GET /ports/{p}/counters", viewer, s.counters)

	h("GET /configs", viewer, s.listConfigs)
	h("POST /configs", operator, s.createConfig)
	h("POST /configs/upload", operator, s.uploadConfig)
	h("GET /configs/{id}", viewer, s.getConfig)
	h("PUT /configs/{id}", operator, s.updateConfig)
	h("DELETE /configs/{id}", operator, s.deleteConfig)
	h("GET /configs/{id}/download", viewer, s.downloadConfig)

	h("POST /tests/validate", viewer, s.validateTest)
	h("POST /tests", operator, s.startTest)
	h("GET /tests", viewer, s.listTests)
	h("GET /tests/{id}", viewer, s.getTest)
	h("GET /tests/{id}/{file}", viewer, s.getTestFile)
	h("DELETE /tests/{id}", operator, s.deleteTest)
	h("POST /tests/current/operator", operator, s.operatorAck)

	h("GET /calibration", viewer, s.getCalibration)
	h("POST /calibration", operator, s.runCalibration)
	h("POST /selftest", operator, s.selftest)

	h("GET /events", viewer, s.eventsSince)
	h("GET /ws", viewer, s.websocket)

	h("GET /users", admin, s.listUsers)
	h("GET /users/{name}", admin, s.getUser)
	h("PUT /users/{name}", admin, s.putUser)
	h("DELETE /users/{name}", admin, s.deleteUser)
	h("GET /tokens", admin, s.listTokens)
	h("POST /tokens", admin, s.createToken)
	h("DELETE /tokens/{id}", admin, s.deleteToken)

	h("GET /system/network", admin, s.getNetwork)
	h("PUT /system/network", admin, s.putNetwork)
	h("GET /system/tls", admin, s.getTLS)
	h("PUT /system/tls", admin, s.putTLS)

	h("GET /debug/reg/{offset}", routeOpts{role: auth.Admin, debugOnly: true}, s.readReg)
	h("PUT /debug/reg/{offset}", routeOpts{role: auth.Admin, debugOnly: true}, s.writeReg)

	// Mọi đường dẫn khác dưới /api/v1: 404 JSON (không rơi xuống web).
	s.mux.HandleFunc(Prefix+"/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, CodeNotFound, "không có endpoint này")
	})
	s.mux.Handle("/", s.cfg.Web)
}

// Routes liệt kê "METHOD /path" (không có tiền tố /api/v1) của mọi endpoint, theo thứ tự đăng ký; dùng để đối chiếu
// với schema/openapi.yaml.
func Routes() []string {
	s := &Server{mux: http.NewServeMux(), cfg: Config{Web: http.NotFoundHandler()}}
	s.routes()
	return s.patterns
}
