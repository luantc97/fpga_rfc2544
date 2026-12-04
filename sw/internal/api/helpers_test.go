package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/apitest"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
)

// memAudit giữ nhật ký kiểm toán trong bộ nhớ.
type memAudit struct {
	mu  sync.Mutex
	evs []auth.AuditEvent
}

func (m *memAudit) Audit(ev auth.AuditEvent) { m.mu.Lock(); m.evs = append(m.evs, ev); m.mu.Unlock() }

func (m *memAudit) has(action, outcome string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.evs {
		if e.Action == action && e.Outcome == outcome {
			return true
		}
	}
	return false
}

type fixture struct {
	t     *testing.T
	env   *apitest.Env
	srv   *httptest.Server
	audit *memAudit
}

func newFixture(t *testing.T, o apitest.Options) *fixture {
	t.Helper()
	au := &memAudit{}
	o.Audit = au
	env, err := apitest.NewEnv(t.TempDir(), o)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(env.Server.Handler())
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return &fixture{t: t, env: env, srv: srv, audit: au}
}

// client là một "trình duyệt" có cookie jar.
type client struct {
	f     *fixture
	hc    *http.Client
	token string
	xrw   bool // gửi X-Requested-With
}

func (f *fixture) browser() *client {
	jar, _ := cookiejar.New(nil)
	hc := f.srv.Client()
	hc2 := *hc
	hc2.Jar = jar
	return &client{f: f, hc: &hc2, xrw: true}
}

func (f *fixture) bearer(tok string) *client {
	return &client{f: f, hc: f.srv.Client(), token: tok}
}

type resp struct {
	status int
	header http.Header
	body   []byte
}

func (r resp) json(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("giải mã %s: %v", r.body, err)
	}
}

func (r resp) errCode(t *testing.T) string {
	t.Helper()
	var e struct {
		Error api.APIError `json:"error"`
	}
	if err := json.Unmarshal(r.body, &e); err != nil {
		t.Fatalf("không phải thân lỗi: %s", r.body)
	}
	return e.Error.Code
}

func (r resp) fields(t *testing.T) []api.FieldError {
	t.Helper()
	var e struct {
		Error api.APIError `json:"error"`
	}
	r.json(t, &e)
	return e.Error.Fields
}

func (c *client) req(method, path string, body any, hdr ...string) resp {
	c.f.t.Helper()
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case string:
		rd, ct = strings.NewReader(b), "application/json"
	case []byte:
		rd, ct = bytes.NewReader(b), "application/json"
	default:
		bb, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(bb), "application/json"
	}
	rq, err := http.NewRequest(method, c.f.srv.URL+api.Prefix+path, rd)
	if err != nil {
		c.f.t.Fatal(err)
	}
	if ct != "" {
		rq.Header.Set("Content-Type", ct)
	}
	if c.xrw {
		rq.Header.Set("X-Requested-With", "test")
	}
	if c.token != "" {
		rq.Header.Set("Authorization", "Bearer "+c.token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		rq.Header.Set(hdr[i], hdr[i+1])
	}
	rs, err := c.hc.Do(rq)
	if err != nil {
		c.f.t.Fatal(err)
	}
	defer rs.Body.Close()
	b, _ := io.ReadAll(rs.Body)
	return resp{status: rs.StatusCode, header: rs.Header, body: b}
}

func (c *client) must(status int, method, path string, body any) resp {
	c.f.t.Helper()
	r := c.req(method, path, body)
	if r.status != status {
		c.f.t.Fatalf("%s %s: mã %d, muốn %d: %s", method, path, r.status, status, r.body)
	}
	return r
}

// login đăng nhập; nếu là lần đầu của admin thì đổi mật khẩu sang newPW.
func (c *client) login(name, pw string) resp {
	return c.req(http.MethodPost, "/auth/login", map[string]string{"name": name, "password": pw})
}

// admin trả trình duyệt đã đăng nhập admin và đã đổi mật khẩu mặc định.
func (f *fixture) admin() *client {
	c := f.browser()
	c.must(200, http.MethodPost, "/auth/login", map[string]string{"name": "admin", "password": f.env.AdminPassword})
	c.must(200, http.MethodPut, "/auth/password", map[string]string{"old_password": f.env.AdminPassword, "new_password": "admin-pass-1"})
	return c
}

// user tạo tài khoản role và trả trình duyệt đã đăng nhập (đã đổi mật khẩu tạm).
func (f *fixture) user(adm *client, name string, role auth.Role) *client {
	adm.must(201, http.MethodPut, "/users/"+name, map[string]any{"role": role, "password": "temp-pass-1"})
	c := f.browser()
	c.must(200, http.MethodPost, "/auth/login", map[string]string{"name": name, "password": "temp-pass-1"})
	c.must(200, http.MethodPut, "/auth/password", map[string]string{"old_password": "temp-pass-1", "new_password": name + "-pass-2"})
	return c
}

const goodConfig = `{"name":"t1","mode":"throughput","ip_version":4,"direction":"bidir","ip_sizes":[46,494],
"rate":{"start":10,"step":10,"max":100},"trial_s":30}`

const v6Config = `{"name":"t6","mode":"throughput","ip_version":6,"direction":"bidir","ip_sizes":[64],
"rate":{"start":10,"step":10,"max":100},"trial_s":30}`

const badConfig = `{"name":"bad","mode":"nope","ip_sizes":[46],"rate":{"start":50,"step":0,"max":10}}`

func jsonRaw(s string) json.RawMessage { return json.RawMessage(s) }

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
