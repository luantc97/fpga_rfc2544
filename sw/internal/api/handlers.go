package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
	"github.com/luantc97/fpga_rfc2544/sw/internal/configstore"
)

// ---------- auth ----------

type loginReq struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

// LoginResponse là thân trả về của POST /auth/login và GET /auth/me.
type LoginResponse struct {
	Name         string    `json:"name"`
	Role         auth.Role `json:"role"`
	Kind         string    `json:"kind"`
	MustChange   bool      `json:"must_change_password"`
	IdleTimeoutS int       `json:"idle_timeout_s,omitempty"`
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	ip := remoteIP(r)
	if d := s.cfg.Limiter.Check(ip); d > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.Seconds()+0.999)))
		writeErr(w, http.StatusTooManyRequests, CodeLocked,
			fmt.Sprintf("đăng nhập sai quá nhiều lần, thử lại sau %d giây", int(d.Seconds()+0.999)))
		return
	}
	var req loginReq
	if !readJSON(w, r, &req) {
		return
	}
	u, err := s.cfg.Users.Authenticate(req.Name, req.Password)
	if err != nil {
		locked := s.cfg.Limiter.Fail(ip)
		s.cfg.Audit.Audit(auth.AuditEvent{Action: "login", User: req.Name, Remote: ip, Outcome: "fail",
			Detail: map[string]any{"locked": locked}})
		writeErr(w, http.StatusUnauthorized, CodeUnauthorized, "tên hoặc mật khẩu sai")
		return
	}
	s.cfg.Limiter.Success(ip)
	ss := s.cfg.Sessions.New(u)
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: ss.ID, Path: "/", HttpOnly: true,
		Secure: !s.cfg.InsecureCookie, SameSite: http.SameSiteStrictMode})
	s.cfg.Audit.Audit(auth.AuditEvent{Action: "login", User: u.Name, Remote: ip, Outcome: "ok"})
	writeJSON(w, http.StatusOK, LoginResponse{Name: u.Name, Role: u.Role, Kind: string(kindSession), MustChange: u.MustChange,
		IdleTimeoutS: int(s.cfg.Sessions.Idle().Seconds())})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r)
	if p.sessionID != "" {
		s.cfg.Sessions.Delete(p.sessionID)
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: !s.cfg.InsecureCookie, SameSite: http.SameSiteStrictMode})
	s.audit(r, "logout", "ok", nil)
	w.WriteHeader(http.StatusNoContent)
}

type passwordReq struct {
	OldPassword string `json:"old_password"`
	NewPassword string `json:"new_password"`
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r)
	if p.Kind != kindSession {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "chỉ đổi được mật khẩu của tài khoản đang đăng nhập; dùng PUT /users/{name}")
		return
	}
	var req passwordReq
	if !readJSON(w, r, &req) {
		return
	}
	err := s.cfg.Users.ChangePassword(p.Name, req.OldPassword, req.NewPassword)
	switch {
	case errors.Is(err, auth.ErrBadCredentials):
		s.audit(r, "password_change", "fail", nil)
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "mật khẩu cũ sai",
			FieldError{Path: "/old_password", Message: "mật khẩu cũ sai"})
		return
	case errors.Is(err, auth.ErrWeakPassword):
		writeErr(w, http.StatusBadRequest, CodeBadRequest, err.Error(), FieldError{Path: "/new_password", Message: err.Error()})
		return
	case err != nil:
		s.writeBackendErr(w, err)
		return
	}
	u, _ := s.cfg.Users.Get(p.Name)
	s.cfg.Sessions.DeleteUser(p.Name, p.sessionID) // đăng xuất các phiên khác
	s.cfg.Sessions.Update(u)
	s.audit(r, "password_change", "ok", nil)
	writeJSON(w, http.StatusOK, LoginResponse{Name: u.Name, Role: u.Role, Kind: string(kindSession), MustChange: u.MustChange})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	p := principalOf(r)
	writeJSON(w, http.StatusOK, LoginResponse{Name: p.Name, Role: p.Role, Kind: string(p.Kind), MustChange: p.MustChange})
}

// ---------- status, ports ----------

// PortBrief là phần tóm tắt cổng trong /status.
type PortBrief struct {
	Name         string     `json:"name"`
	Link         string     `json:"link"`
	Speed        string     `json:"speed"`
	SpeedSetting string     `json:"speed_setting"`
	SpeedSource  string     `json:"speed_source"`
	Module       PortModule `json:"module"`
}

// Status là thân GET /status.
type Status struct {
	APIVersion  string      `json:"api_version"`
	Device      DeviceInfo  `json:"device"`
	Ports       []PortBrief `json:"ports"`
	CurrentTest *TestInfo   `json:"current_test"`
	Warnings    []string    `json:"warnings"`
	Debug       bool        `json:"debug"`
	Time        string      `json:"time"`
	UptimeS     float64     `json:"uptime_s"`
	LastEvent   uint64      `json:"last_event_seq"`
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	info, err := s.cfg.Device.Info(ctx)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	ports, err := s.cfg.Device.Ports(ctx)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	st := Status{APIVersion: ContractVersion, Device: info, Ports: []PortBrief{}, Warnings: s.cfg.Device.Warnings(ctx),
		Debug: s.cfg.Debug, Time: time.Now().Format(time.RFC3339), UptimeS: time.Since(s.started).Seconds(),
		LastEvent: s.cfg.Hub.LastSeq()}
	if st.Warnings == nil {
		st.Warnings = []string{}
	}
	for _, p := range ports {
		st.Ports = append(st.Ports, PortBrief{Name: p.Name, Link: p.Link, Speed: p.Speed, SpeedSetting: p.SpeedSetting,
			SpeedSource: p.SpeedSource, Module: p.Module})
	}
	if cur, ok := s.cfg.Engine.Current(); ok {
		st.CurrentTest = &cur
	}
	writeJSON(w, http.StatusOK, st)
}

func portName(w http.ResponseWriter, r *http.Request) (string, bool) {
	p := r.PathValue("p")
	if p != "p1" && p != "p2" {
		writeErr(w, http.StatusNotFound, CodeNotFound, "cổng phải là p1 hoặc p2")
		return "", false
	}
	return p, true
}

func (s *Server) ports(w http.ResponseWriter, r *http.Request) {
	ports, err := s.cfg.Device.Ports(r.Context())
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	if ports == nil {
		ports = []Port{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ports": ports})
}

var macRe = regexp.MustCompile(`^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$`)

func (s *Server) setPort(w http.ResponseWriter, r *http.Request) {
	p, ok := portName(w, r)
	if !ok {
		return
	}
	var cfg PortConfig
	if !readJSON(w, r, &cfg) {
		return
	}
	if cfg.MAC != nil && !macRe.MatchString(*cfg.MAC) {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "MAC sai dạng", FieldError{Path: "/mac", Message: "dạng aa:bb:cc:dd:ee:ff"})
		return
	}
	port, err := s.cfg.Device.SetPort(r.Context(), p, cfg)
	if err != nil {
		s.audit(r, "port_config", "fail", map[string]any{"port": p, "error": err.Error()})
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "port_config", "ok", map[string]any{"port": p, "config": cfg})
	writeJSON(w, http.StatusOK, port)
}

type speedReq struct {
	Speed string `json:"speed"`
}

func (s *Server) setSpeed(w http.ResponseWriter, r *http.Request) {
	p, ok := portName(w, r)
	if !ok {
		return
	}
	var req speedReq
	if !readJSON(w, r, &req) {
		return
	}
	switch req.Speed {
	case "auto", "10g", "1g", "40g":
	default:
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "speed sai", FieldError{Path: "/speed", Message: "auto, 10g, 1g (bản 10G) hoặc 40g (bản 40G)"})
		return
	}
	port, err := s.cfg.Device.SetSpeed(r.Context(), p, req.Speed)
	if err != nil {
		s.audit(r, "port_speed", "fail", map[string]any{"port": p, "speed": req.Speed, "error": err.Error()})
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "port_speed", "ok", map[string]any{"port": p, "speed": req.Speed})
	writeJSON(w, http.StatusOK, port)
}

type ipVerReq struct {
	IPVersion int    `json:"ip_version"`
	MAC       string `json:"mac,omitempty"`
}

func readIPVer(w http.ResponseWriter, r *http.Request, allowMAC bool) (ipVerReq, bool) {
	req := ipVerReq{IPVersion: 4}
	if r.ContentLength != 0 {
		if !readJSON(w, r, &req) {
			return req, false
		}
	}
	if req.IPVersion == 0 {
		req.IPVersion = 4
	}
	if req.IPVersion != 4 && req.IPVersion != 6 {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "ip_version phải là 4 hoặc 6", FieldError{Path: "/ip_version", Message: "4 hoặc 6"})
		return req, false
	}
	if req.MAC != "" && (!allowMAC || !macRe.MatchString(req.MAC)) {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "MAC sai dạng", FieldError{Path: "/mac", Message: "dạng aa:bb:cc:dd:ee:ff"})
		return req, false
	}
	return req, true
}

func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	p, ok := portName(w, r)
	if !ok {
		return
	}
	req, ok := readIPVer(w, r, false)
	if !ok {
		return
	}
	res, err := s.cfg.Device.Resolve(r.Context(), p, req.IPVersion)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) apply(w http.ResponseWriter, r *http.Request) {
	p, ok := portName(w, r)
	if !ok {
		return
	}
	req, ok := readIPVer(w, r, true)
	if !ok {
		return
	}
	res, err := s.cfg.Device.Apply(r.Context(), p, req.IPVersion, strings.ToLower(req.MAC))
	if err != nil {
		s.audit(r, "port_apply", "fail", map[string]any{"port": p, "ip_version": req.IPVersion, "error": err.Error()})
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "port_apply", "ok", map[string]any{"port": p, "ip_version": req.IPVersion, "mac": res.MAC, "source": res.Source})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) ping(w http.ResponseWriter, r *http.Request) {
	p, ok := portName(w, r)
	if !ok {
		return
	}
	var req PingRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Addr == "" {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "thiếu addr", FieldError{Path: "/addr", Message: "bắt buộc"})
		return
	}
	if req.Count == 0 {
		req.Count = 3
	}
	if req.Count < 1 || req.Count > 100 {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "count 1…100", FieldError{Path: "/count", Message: "1…100"})
		return
	}
	res, err := s.cfg.Device.Ping(r.Context(), p, req)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) neighbors(w http.ResponseWriter, r *http.Request) {
	p, ok := portName(w, r)
	if !ok {
		return
	}
	n, err := s.cfg.Device.Neighbors(r.Context(), p)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	if n == nil {
		n = []Neighbor{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"neighbors": n})
}

func (s *Server) counters(w http.ResponseWriter, r *http.Request) {
	p, ok := portName(w, r)
	if !ok {
		return
	}
	c, err := s.cfg.Device.Counters(r.Context(), p)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// ---------- configs ----------

// ConfigSaved là thân trả về khi lưu / sửa / tải lên cấu hình.
type ConfigSaved struct {
	Config   configstore.Meta `json:"config"`
	Warnings []string         `json:"warnings"`
}

func saved(m configstore.Meta, w []string) ConfigSaved {
	if w == nil {
		w = []string{}
	}
	return ConfigSaved{Config: m, Warnings: w}
}

func (s *Server) listConfigs(w http.ResponseWriter, r *http.Request) {
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	list := []configstore.Meta{}
	for _, m := range s.cfg.Configs.List() {
		if q == "" || strings.Contains(strings.ToLower(m.Name), q) {
			list = append(list, m)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"configs": list})
}

type createConfigReq struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Config      json.RawMessage `json:"config"`
}

func (s *Server) createConfig(w http.ResponseWriter, r *http.Request) {
	var req createConfigReq
	if !readJSON(w, r, &req) {
		return
	}
	m, warns, err := s.cfg.Configs.Create(r.Context(), req.Name, req.Description, req.Config)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "config_create", "ok", map[string]any{"id": m.ID, "name": m.Name})
	writeJSON(w, http.StatusCreated, saved(m, warns))
}

func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) {
	f, m, err := s.cfg.Configs.Get(r.PathValue("id"))
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	w.Header().Set("X-Config-Builtin", strconv.FormatBool(m.Builtin))
	writeJSON(w, http.StatusOK, json.RawMessage(configstore.Marshal(f)))
}

func (s *Server) updateConfig(w http.ResponseWriter, r *http.Request) {
	var p configstore.Patch
	if !readJSON(w, r, &p) {
		return
	}
	m, warns, err := s.cfg.Configs.Update(r.Context(), r.PathValue("id"), p)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "config_update", "ok", map[string]any{"id": m.ID, "name": m.Name})
	writeJSON(w, http.StatusOK, saved(m, warns))
}

func (s *Server) deleteConfig(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Configs.Delete(id); err != nil {
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "config_delete", "ok", map[string]any{"id": id})
	w.WriteHeader(http.StatusNoContent)
}

// contentDisposition dựng header tải về với tên file UTF-8 (RFC 6266 / 5987).
func contentDisposition(name string) string {
	ascii := strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' {
			return '_'
		}
		return r
	}, name)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name))
}

func (s *Server) downloadConfig(w http.ResponseWriter, r *http.Request) {
	f, _, err := s.cfg.Configs.Get(r.PathValue("id"))
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", contentDisposition(configstore.DownloadName(f.Name)))
	_, _ = w.Write(configstore.Marshal(f))
}

// uploadOverhead là phần dư cho phép của multipart (header, ranh giới) ngoài 256 KB nội dung file.
const uploadOverhead = 16 * 1024

func (s *Server) uploadConfig(w http.ResponseWriter, r *http.Request) {
	onc := configstore.OnConflict(r.URL.Query().Get("on_conflict"))
	switch onc {
	case configstore.ConflictReject, configstore.ConflictRename, configstore.ConflictOverwrite:
	default:
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "on_conflict phải là rename hoặc overwrite",
			FieldError{Path: "on_conflict", Message: "rename | overwrite"})
		return
	}
	var data []byte
	filename := r.URL.Query().Get("filename")
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt == "multipart/form-data" {
		r.Body = http.MaxBytesReader(w, r.Body, configstore.MaxFileBytes+uploadOverhead)
		mr, err := r.MultipartReader()
		if err != nil || params["boundary"] == "" {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, "multipart sai")
			return
		}
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				if isTooLarge(err) {
					writeErr(w, http.StatusRequestEntityTooLarge, CodeTooLarge, configstore.ErrTooLarge.Error())
					return
				}
				writeErr(w, http.StatusBadRequest, CodeBadRequest, "multipart sai: "+err.Error())
				return
			}
			if part.FormName() != "file" {
				_, _ = io.Copy(io.Discard, part)
				continue
			}
			filename = part.FileName()
			data, err = io.ReadAll(io.LimitReader(part, configstore.MaxFileBytes+1))
			if err != nil {
				if isTooLarge(err) {
					writeErr(w, http.StatusRequestEntityTooLarge, CodeTooLarge, configstore.ErrTooLarge.Error())
					return
				}
				writeErr(w, http.StatusBadRequest, CodeBadRequest, "đọc file lỗi: "+err.Error())
				return
			}
			break
		}
		if data == nil {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, "thiếu phần 'file' trong multipart")
			return
		}
	} else {
		var err error
		data, err = io.ReadAll(io.LimitReader(r.Body, configstore.MaxFileBytes+1))
		if err != nil {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, "đọc thân lỗi: "+err.Error())
			return
		}
	}
	if len(data) > configstore.MaxFileBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, CodeTooLarge, configstore.ErrTooLarge.Error())
		return
	}
	m, warns, err := s.cfg.Configs.Upload(r.Context(), data, filename, onc)
	if err != nil {
		s.audit(r, "config_upload", "fail", map[string]any{"filename": filename, "error": err.Error()})
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "config_upload", "ok", map[string]any{"id": m.ID, "name": m.Name, "on_conflict": string(onc)})
	writeJSON(w, http.StatusCreated, saved(m, warns))
}

func isTooLarge(err error) bool {
	var mbe *http.MaxBytesError
	return errors.As(err, &mbe)
}

// ---------- tests ----------

func (s *Server) validateTest(w http.ResponseWriter, r *http.Request) {
	cfg, ok := readRaw(w, r)
	if !ok {
		return
	}
	v, err := s.cfg.Engine.Validate(r.Context(), cfg, ValidateFull)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	if v.Errors == nil {
		v.Errors = []FieldError{}
	}
	if v.Warnings == nil {
		v.Warnings = []string{}
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) startTest(w http.ResponseWriter, r *http.Request) {
	body, ok := readRaw(w, r)
	if !ok {
		return
	}
	cfg := body
	var ref map[string]json.RawMessage
	_ = json.Unmarshal(body, &ref)
	var configID string
	if raw, ok := ref["config_id"]; ok {
		if len(ref) != 1 || json.Unmarshal(raw, &configID) != nil || configID == "" {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, `dùng {"config_id": "<id>"} hoặc một cấu hình bài đo`,
				FieldError{Path: "/config_id", Message: "chuỗi id, không kèm trường khác"})
			return
		}
		f, _, err := s.cfg.Configs.Get(configID)
		if err != nil {
			s.writeBackendErr(w, err)
			return
		}
		cfg = f.Config
	}
	info, err := s.cfg.Engine.Start(r.Context(), cfg)
	if err != nil {
		s.audit(r, "test_start", "fail", map[string]any{"config_id": configID, "error": err.Error()})
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "test_start", "ok", map[string]any{"test_id": info.ID, "config_id": configID})
	w.Header().Set("Location", Prefix+"/tests/"+url.PathEscape(info.ID))
	writeJSON(w, http.StatusCreated, info)
}

func (s *Server) listTests(w http.ResponseWriter, r *http.Request) {
	l, err := s.cfg.Engine.ListResults(r.Context())
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	if l == nil {
		l = []TestInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tests": l})
}

// testID đổi "current" thành id bài đang chạy.
func (s *Server) testID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if id == "current" {
		cur, ok := s.cfg.Engine.Current()
		if !ok {
			writeErr(w, http.StatusNotFound, CodeNotFound, "không có bài đo đang chạy")
			return "", false
		}
		return cur.ID, true
	}
	return id, true
}

func (s *Server) getTest(w http.ResponseWriter, r *http.Request) {
	id, ok := s.testID(w, r)
	if !ok {
		return
	}
	res, err := s.cfg.Engine.Result(r.Context(), id)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

var resultFiles = map[string]string{
	"result.json": "application/json; charset=utf-8",
	"result.csv":  "text/csv; charset=utf-8",
	"summary.csv": "text/csv; charset=utf-8",
}

func (s *Server) getTestFile(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	ct, ok := resultFiles[file]
	if !ok {
		writeErr(w, http.StatusNotFound, CodeNotFound, "file phải là result.json, result.csv hoặc summary.csv")
		return
	}
	id, ok := s.testID(w, r)
	if !ok {
		return
	}
	b, err := s.cfg.Engine.ResultFile(r.Context(), id, file)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Disposition", contentDisposition(id+"-"+file))
	_, _ = w.Write(b)
}

func (s *Server) deleteTest(w http.ResponseWriter, r *http.Request) {
	id, ok := s.testID(w, r)
	if !ok {
		return
	}
	if cur, running := s.cfg.Engine.Current(); running && cur.ID == id {
		if err := s.cfg.Engine.Abort(r.Context(), id); err != nil {
			s.writeBackendErr(w, err)
			return
		}
		s.audit(r, "test_abort", "ok", map[string]any{"test_id": id})
		writeJSON(w, http.StatusAccepted, map[string]string{"id": id, "action": "aborting"})
		return
	}
	if err := s.cfg.Engine.DeleteResult(r.Context(), id); err != nil {
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "test_delete", "ok", map[string]any{"test_id": id})
	w.WriteHeader(http.StatusNoContent)
}

type ackReq struct {
	Ack string `json:"ack"`
}

func (s *Server) operatorAck(w http.ResponseWriter, r *http.Request) {
	var req ackReq
	if !readJSON(w, r, &req) {
		return
	}
	if req.Ack != "reset_done" && req.Ack != "skip" {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "ack phải là reset_done hoặc skip",
			FieldError{Path: "/ack", Message: "reset_done | skip"})
		return
	}
	if err := s.cfg.Engine.OperatorAck(r.Context(), req.Ack); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeErr(w, http.StatusNotFound, CodeNotFound, "không có bài đo nào đang chờ người vận hành")
			return
		}
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "operator_ack", "ok", map[string]any{"ack": req.Ack})
	writeJSON(w, http.StatusOK, map[string]string{"ack": req.Ack})
}

func (s *Server) getCalibration(w http.ResponseWriter, r *http.Request) {
	c, err := s.cfg.Engine.Calibration(r.Context())
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) runCalibration(w http.ResponseWriter, r *http.Request) {
	var req CalibrationRequest
	if r.ContentLength != 0 && !readJSON(w, r, &req) {
		return
	}
	c, err := s.cfg.Engine.RunCalibration(r.Context(), req)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "calibration", "ok", nil)
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) selftest(w http.ResponseWriter, r *http.Request) {
	c, err := s.cfg.Engine.Selftest(r.Context())
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "selftest", "ok", nil)
	writeJSON(w, http.StatusOK, c)
}

// ---------- users, tokens ----------

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"users": s.cfg.Users.Users()})
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.cfg.Users.Get(r.PathValue("name"))
	if err != nil {
		writeErr(w, http.StatusNotFound, CodeNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

type putUserReq struct {
	Role     auth.Role `json:"role"`
	Password *string   `json:"password"`
}

func userErr(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, auth.ErrBadName):
		writeErr(w, http.StatusBadRequest, CodeBadRequest, err.Error(), FieldError{Path: "name", Message: err.Error()})
	case errors.Is(err, auth.ErrBadRole):
		writeErr(w, http.StatusBadRequest, CodeBadRequest, err.Error(), FieldError{Path: "/role", Message: err.Error()})
	case errors.Is(err, auth.ErrWeakPassword):
		writeErr(w, http.StatusBadRequest, CodeBadRequest, err.Error(), FieldError{Path: "/password", Message: err.Error()})
	case errors.Is(err, auth.ErrLastAdmin):
		writeErr(w, http.StatusConflict, CodeConflict, err.Error())
	case errors.Is(err, auth.ErrNoUser):
		writeErr(w, http.StatusNotFound, CodeNotFound, err.Error())
	default:
		return false
	}
	return true
}

func (s *Server) putUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req putUserReq
	if !readJSON(w, r, &req) {
		return
	}
	u, created, err := s.cfg.Users.PutUser(name, req.Role, req.Password)
	if err != nil {
		s.audit(r, "user_put", "fail", map[string]any{"target": name, "error": err.Error()})
		if !userErr(w, err) {
			s.writeBackendErr(w, err)
		}
		return
	}
	if req.Password != nil {
		s.cfg.Sessions.DeleteUser(name, "")
	} else {
		s.cfg.Sessions.Update(u)
	}
	s.audit(r, "user_put", "ok", map[string]any{"target": name, "role": u.Role, "created": created,
		"password_set": req.Password != nil})
	st := http.StatusOK
	if created {
		st = http.StatusCreated
	}
	writeJSON(w, st, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.cfg.Users.DeleteUser(name); err != nil {
		s.audit(r, "user_delete", "fail", map[string]any{"target": name, "error": err.Error()})
		if !userErr(w, err) {
			s.writeBackendErr(w, err)
		}
		return
	}
	s.cfg.Sessions.DeleteUser(name, "")
	s.audit(r, "user_delete", "ok", map[string]any{"target": name})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listTokens(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tokens": s.cfg.Users.Tokens()})
}

type tokenReq struct {
	Name string    `json:"name"`
	Role auth.Role `json:"role"`
}

// TokenCreated là thân trả về của POST /tokens; Token chỉ hiện một lần.
type TokenCreated struct {
	Token string     `json:"token"`
	Info  auth.Token `json:"info"`
}

func (s *Server) createToken(w http.ResponseWriter, r *http.Request) {
	var req tokenReq
	if !readJSON(w, r, &req) {
		return
	}
	secret, t, err := s.cfg.Users.CreateToken(req.Name, req.Role, principalOf(r).Name)
	if err != nil {
		if !userErr(w, err) {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		}
		return
	}
	s.audit(r, "token_create", "ok", map[string]any{"token_id": t.ID, "role": t.Role, "name": t.Name})
	writeJSON(w, http.StatusCreated, TokenCreated{Token: secret, Info: t})
}

func (s *Server) deleteToken(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.cfg.Users.RevokeToken(id); err != nil {
		writeErr(w, http.StatusNotFound, CodeNotFound, err.Error())
		return
	}
	s.audit(r, "token_revoke", "ok", map[string]any{"token_id": id})
	w.WriteHeader(http.StatusNoContent)
}

// ---------- system ----------

func (s *Server) noNetwork(w http.ResponseWriter) bool {
	if s.cfg.Network == nil {
		writeErr(w, http.StatusNotFound, CodeNotFound, "daemon không quản lý mạng quản trị")
		return true
	}
	return false
}

func (s *Server) getNetwork(w http.ResponseWriter, r *http.Request) {
	if s.noNetwork(w) {
		return
	}
	n, err := s.cfg.Network.Network(r.Context())
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) putNetwork(w http.ResponseWriter, r *http.Request) {
	if s.noNetwork(w) {
		return
	}
	var n NetworkConfig
	if !readJSON(w, r, &n) {
		return
	}
	var fe []FieldError
	if n.HTTPSPort < 1 || n.HTTPSPort > 65535 {
		fe = append(fe, FieldError{Path: "/https_port", Message: "1…65535"})
	}
	if n.HTTPEnabled && (n.HTTPPort < 1 || n.HTTPPort > 65535 || n.HTTPPort == n.HTTPSPort) {
		fe = append(fe, FieldError{Path: "/http_port", Message: "1…65535, khác https_port"})
	}
	if len(fe) > 0 {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "cấu hình mạng sai", fe...)
		return
	}
	res, err := s.cfg.Network.SetNetwork(r.Context(), n)
	if err != nil {
		s.audit(r, "network", "fail", map[string]any{"error": err.Error()})
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "network", "ok", map[string]any{"config": res})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) getTLS(w http.ResponseWriter, r *http.Request) {
	if s.cfg.TLS == nil {
		writeErr(w, http.StatusNotFound, CodeNotFound, "server không chạy HTTPS")
		return
	}
	writeJSON(w, http.StatusOK, s.cfg.TLS.Info())
}

type tlsReq struct {
	CertPEM string `json:"cert_pem"`
	KeyPEM  string `json:"key_pem"`
}

func (s *Server) putTLS(w http.ResponseWriter, r *http.Request) {
	if s.cfg.TLS == nil {
		writeErr(w, http.StatusNotFound, CodeNotFound, "server không chạy HTTPS")
		return
	}
	var req tlsReq
	if !readJSON(w, r, &req) {
		return
	}
	if req.CertPEM == "" && req.KeyPEM == "" {
		if err := s.cfg.TLS.Regenerate(); err != nil {
			s.writeBackendErr(w, err)
			return
		}
	} else if err := s.cfg.TLS.Replace([]byte(req.CertPEM), []byte(req.KeyPEM)); err != nil {
		s.audit(r, "tls_replace", "fail", map[string]any{"error": err.Error()})
		writeErr(w, http.StatusBadRequest, CodeBadRequest, err.Error())
		return
	}
	info := s.cfg.TLS.Info()
	s.audit(r, "tls_replace", "ok", map[string]any{"sha256": info.SHA256})
	writeJSON(w, http.StatusOK, info)
}

// ---------- debug ----------

func parseU32(s string) (uint32, error) {
	v, err := strconv.ParseUint(s, 0, 32)
	return uint32(v), err
}

func (s *Server) regOffset(w http.ResponseWriter, r *http.Request) (uint32, bool) {
	off, err := parseU32(r.PathValue("offset"))
	if err != nil || off%4 != 0 {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "offset phải là số (vd 0x1004), chia hết cho 4")
		return 0, false
	}
	return off, true
}

// RegValue là thân của /debug/reg/{offset}.
type RegValue struct {
	Offset string `json:"offset"`
	Value  string `json:"value"`
	Raw    uint32 `json:"value_u32"`
}

func (s *Server) readReg(w http.ResponseWriter, r *http.Request) {
	off, ok := s.regOffset(w, r)
	if !ok {
		return
	}
	v, err := s.cfg.Device.ReadReg(r.Context(), off)
	if err != nil {
		s.writeBackendErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, RegValue{Offset: fmt.Sprintf("0x%04x", off), Value: fmt.Sprintf("0x%08x", v), Raw: v})
}

func (s *Server) writeReg(w http.ResponseWriter, r *http.Request) {
	off, ok := s.regOffset(w, r)
	if !ok {
		return
	}
	var req struct {
		Value json.RawMessage `json:"value"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	var v uint32
	var str string
	if json.Unmarshal(req.Value, &v) != nil {
		if json.Unmarshal(req.Value, &str) != nil {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, "value phải là số hoặc chuỗi hex")
			return
		}
		var err error
		if v, err = parseU32(str); err != nil {
			writeErr(w, http.StatusBadRequest, CodeBadRequest, "value phải là số 32 bit")
			return
		}
	}
	if err := s.cfg.Device.WriteReg(r.Context(), off, v); err != nil {
		s.writeBackendErr(w, err)
		return
	}
	s.audit(r, "debug_reg_write", "ok", map[string]any{"offset": off, "value": v})
	writeJSON(w, http.StatusOK, RegValue{Offset: fmt.Sprintf("0x%04x", off), Value: fmt.Sprintf("0x%08x", v), Raw: v})
}
