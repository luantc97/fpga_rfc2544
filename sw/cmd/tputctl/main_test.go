package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/apitest"
)

type harness struct {
	t    *testing.T
	env  *apitest.Env
	sock string
	dir  string
	srv  *httptest.Server
}

func newHarness(t *testing.T, debug bool) *harness {
	t.Helper()
	dir := t.TempDir()
	tm, err := api.LoadOrCreateTLS(filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"), nil)
	if err != nil {
		t.Fatal(err)
	}
	env, err := apitest.NewEnv(dir, apitest.Options{Debug: debug, TLS: tm})
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "tputd.sock")
	l, err := api.ListenUnix(sock, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	us := &http.Server{Handler: env.Server.LocalHandler()}
	go us.Serve(l)
	t.Cleanup(func() { us.Close() })
	srv := httptest.NewUnstartedServer(env.Server.Handler())
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return &harness{t: t, env: env, sock: sock, dir: dir, srv: srv}
}

// run chạy tputctl qua socket Unix; trả mã thoát và stdout.
func (h *harness) run(args ...string) (int, string, string) {
	h.t.Helper()
	return h.runIn("", args...)
}

func (h *harness) runIn(stdin string, args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	code := Run(ctx, append([]string{"--socket", h.sock}, args...), strings.NewReader(stdin), &out, &errw)
	return code, out.String(), errw.String()
}

func (h *harness) ok(args ...string) string {
	h.t.Helper()
	code, out, errs := h.run(args...)
	if code != 0 {
		h.t.Fatalf("tputctl %s: mã %d\n%s%s", strings.Join(args, " "), code, out, errs)
	}
	return out
}

// okJSON chạy với --output json, kiểm đầu ra là JSON hợp lệ và giải mã vào v (nếu khác nil).
func (h *harness) okJSON(v any, args ...string) {
	h.t.Helper()
	out := h.ok(append(args, "--output", "json")...)
	if !json.Valid([]byte(out)) {
		h.t.Fatalf("tputctl %s --output json: không phải JSON:\n%s", strings.Join(args, " "), out)
	}
	if v != nil {
		if err := json.Unmarshal([]byte(out), v); err != nil {
			h.t.Fatal(err)
		}
	}
}

func (h *harness) write(name, content string) string {
	p := filepath.Join(h.dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		h.t.Fatal(err)
	}
	return p
}

const cfg = `{"name":"cli","mode":"throughput","ip_version":4,"direction":"bidir","ip_sizes":[46],"rate":{"start":10,"step":10,"max":100},"trial_s":30}`

// Mọi lệnh CLI chạy được và có --output json (AC-18, REQ-082).
func TestEveryCommandJSON(t *testing.T) {
	h := newHarness(t, true)
	cfgFile := h.write("cfg.json", cfg)
	badFile := h.write("bad.json", `{"mode":"x"}`)

	h.okJSON(nil, "status")
	h.okJSON(nil, "port", "show")
	h.okJSON(nil, "port", "set", "p1", "--ip", "10.0.1.10/24", "--gw", "10.0.1.1", "--ip6", "2001:db8::10/64", "--gw6", "2001:db8::1", "--mac", "02:00:00:00:00:11")
	h.okJSON(nil, "port", "speed", "p2", "1g")
	h.okJSON(nil, "port", "resolve", "p1")
	h.okJSON(nil, "port", "resolve", "p1", "-6")
	h.okJSON(nil, "port", "apply", "p1")
	h.okJSON(nil, "port", "apply", "p1", "-6", "--mac", "aa:bb:cc:dd:ee:ff")
	h.okJSON(nil, "port", "ping", "p1", "10.0.1.1", "-c", "2")
	h.okJSON(nil, "port", "neigh", "p1")

	var saved struct {
		Config struct{ ID, Name string } `json:"config"`
	}
	h.okJSON(&saved, "config", "save", cfgFile, "--name", "Cấu hình CLI", "--desc", "mô tả")
	id := saved.Config.ID
	h.okJSON(nil, "config", "list")
	h.okJSON(nil, "config", "list", "--q", "cli")
	h.okJSON(nil, "config", "show", id)
	h.okJSON(nil, "config", "edit", id, "--name", "Đổi tên", "--desc", "mới", "--file", cfgFile)
	dl := filepath.Join(h.dir, "dl.tput.json")
	h.okJSON(nil, "config", "download", id, "-o", dl)
	h.okJSON(nil, "config", "upload", dl, "--on-conflict", "rename")
	var up struct {
		Config struct{ ID, Name string } `json:"config"`
	}
	h.okJSON(&up, "config", "upload", dl, "--on-conflict", "overwrite")
	if up.Config.ID != id {
		t.Fatalf("overwrite phải giữ id: %+v", up)
	}

	h.okJSON(nil, "test", "validate", cfgFile)
	var ti struct{ ID string }
	h.okJSON(&ti, "test", "run", cfgFile)
	h.okJSON(nil, "test", "show")
	h.okJSON(nil, "test", "show", ti.ID)
	for i := 0; i < 6; i++ {
		h.env.Engine.Step()
	}
	h.okJSON(nil, "test", "ack", "reset_done")
	h.okJSON(nil, "test", "abort")
	h.okJSON(nil, "test", "list")
	h.okJSON(nil, "test", "get", ti.ID, "--json", filepath.Join(h.dir, "r.json"), "--csv", filepath.Join(h.dir, "r.csv"), "--summary", filepath.Join(h.dir, "s.csv"))
	for _, f := range []string{"r.json", "r.csv", "s.csv"} {
		if b, _ := os.ReadFile(filepath.Join(h.dir, f)); len(b) == 0 {
			t.Errorf("test get không ghi %s", f)
		}
	}
	var fr struct {
		Config struct{ ID, Name string } `json:"config"`
	}
	h.okJSON(&fr, "config", "from-result", ti.ID, "--name", "Từ kết quả")
	_, _, fcfg := mustGet(h, fr.Config.ID)
	if canon(fcfg) != canon([]byte(cfg)) {
		t.Fatalf("from-result: %s", fcfg)
	}
	h.okJSON(nil, "test", "rm", ti.ID)
	h.okJSON(nil, "config", "rm", id)
	h.okJSON(nil, "calibrate", "--sizes", "46,494")
	h.okJSON(nil, "calibrate", "--show")
	h.okJSON(nil, "selftest")
	h.okJSON(nil, "events")
	h.okJSON(nil, "events", "--since", "2")

	var u map[string]any
	h.okJSON(&u, "user", "add", "op1", "--role", "operator")
	if u["initial_password"] == nil {
		t.Fatalf("user add không in mật khẩu tạm: %v", u)
	}
	h.okJSON(nil, "user", "list")
	if code, out, _ := h.runIn("mat-khau-moi-1\n", "user", "passwd", "op1", "--password-stdin", "--output", "json"); code != 0 || strings.Contains(out, "initial_password") {
		t.Fatalf("passwd stdin: %d %s", code, out)
	}
	h.okJSON(nil, "user", "role", "op1", "viewer")
	h.okJSON(nil, "user", "rm", "op1")
	var tok struct {
		Token string
		Info  struct{ ID string }
	}
	h.okJSON(&tok, "token", "create", "--name", "pc", "--role", "operator")
	h.okJSON(nil, "token", "list")

	// Từ PC: HTTPS + token + --fingerprint.
	var out, errw bytes.Buffer
	fp := h.env.Server // giữ tham chiếu
	_ = fp
	info := mustTLSInfo(h)
	code := Run(context.Background(), []string{"--addr", h.srv.URL, "--token", tok.Token, "--fingerprint", info, "status", "--output", "json"},
		strings.NewReader(""), &out, &errw)
	if code != 0 || !json.Valid(out.Bytes()) {
		t.Fatalf("qua HTTPS bằng token: %d %s %s", code, out.String(), errw.String())
	}
	h.okJSON(nil, "token", "rm", tok.Info.ID)

	h.okJSON(nil, "system", "network")
	h.okJSON(nil, "system", "network", "set", "--address", "192.168.1.60/24", "--gateway", "192.168.1.1", "--http", "off", "--https-port", "8443")
	h.okJSON(nil, "system", "tls")
	c, k, _ := api.SelfSigned([]string{"cli.lab"}, time.Now())
	h.okJSON(nil, "system", "tls", "set", "--cert", h.write("c2.pem", string(c)), "--key", h.write("k2.pem", string(k)))
	h.okJSON(nil, "system", "tls", "regen")
	h.okJSON(nil, "debug", "reg", "read", "0x0")
	h.okJSON(nil, "debug", "reg", "write", "0x1004", "0x10")
	h.okJSON(nil, "debug", "counters", "p1")

	// Lỗi: JSON lỗi có mã thoát 1 và thân lỗi JSON với đường dẫn trường.
	code, outs, _ := h.run("config", "save", badFile, "--name", "x", "--output", "json")
	if code != 1 || !strings.Contains(outs, "invalid_config") || !strings.Contains(outs, "/config/mode") {
		t.Fatalf("lỗi --output json: %d %s", code, outs)
	}
	code, outs, _ = h.run("test", "validate", badFile, "--output", "json")
	if code != 1 || !strings.Contains(outs, `"valid": false`) {
		t.Fatalf("validate sai: %d %s", code, outs)
	}
}

func mustTLSInfo(h *harness) string {
	// httptest dùng chứng chỉ riêng của nó: lấy dấu vân tay từ kết nối.
	cert := h.srv.Certificate()
	sum := sha256Hex(cert.Raw)
	return sum
}

func mustGet(h *harness, id string) (int, string, []byte) {
	var f struct {
		Config json.RawMessage `json:"config"`
	}
	out := h.ok("config", "show", id, "--output", "json")
	json.Unmarshal([]byte(out), &f)
	return 0, out, f.Config
}

func canon(b []byte) string {
	var v any
	json.Unmarshal(b, &v)
	o, _ := json.Marshal(v)
	return string(o)
}

// Đầu ra dạng chữ cho các lệnh hay dùng, và các lỗi cú pháp.
func TestTextOutputAndUsage(t *testing.T) {
	h := newHarness(t, false)
	if out := h.ok("status"); !strings.Contains(out, "Bản 10g") || !strings.Contains(out, "p1") {
		t.Fatalf("status: %s", out)
	}
	if out := h.ok("port", "show"); !strings.Contains(out, "02:00:00:00:00:01") {
		t.Fatalf("port show: %s", out)
	}
	if out := h.ok("config", "list"); !strings.Contains(out, "builtin-throughput") || !strings.Contains(out, "mẫu") {
		t.Fatalf("config list: %s", out)
	}
	if out := h.ok("test", "validate", h.write("c.json", cfg)); !strings.Contains(out, "Hợp lệ") {
		t.Fatalf("validate: %s", out)
	}
	if out := h.ok("user", "add", "u1", "--role", "viewer"); !strings.Contains(out, "Mật khẩu tạm") {
		t.Fatalf("user add: %s", out)
	}
	// Tải về với tên mặc định từ Content-Disposition.
	wd, _ := os.Getwd()
	os.Chdir(h.dir)
	defer os.Chdir(wd)
	if out := h.ok("config", "download", "builtin-burst"); !strings.Contains(out, ".tput.json") {
		t.Fatalf("download: %s", out)
	}
	if _, err := os.Stat(filepath.Join(h.dir, "Mẫu RFC 2544 — burst.tput.json")); err != nil {
		t.Fatalf("tên file tải về: %v", err)
	}
	// Trùng tên khi upload: gợi ý --on-conflict.
	code, _, errs := h.run("config", "upload", "Mẫu RFC 2544 — burst.tput.json")
	if code != 1 || !strings.Contains(errs, "--on-conflict") {
		t.Fatalf("upload trùng: %d %s", code, errs)
	}
	for _, args := range [][]string{
		{"nope"}, {"port", "speed", "p3", "1g"}, {"config", "save", "x.json"}, {"test", "ack", "maybe"},
		{"--output", "yaml", "status"}, {"port", "set", "p1"}, {"user", "add", "x"}, {"test", "run"},
	} {
		if code, _, _ := h.run(args...); code != 2 {
			t.Errorf("%v: mã %d, muốn 2", args, code)
		}
	}
	if code, out, _ := h.run(); code != 2 || !strings.Contains(out, "tputctl") {
		t.Fatalf("không lệnh: %d", code)
	}
	if code, _, _ := h.run("help"); code != 0 {
		t.Fatal("help")
	}
	// Không nối được daemon.
	var o, e bytes.Buffer
	if code := Run(context.Background(), []string{"--socket", filepath.Join(h.dir, "none.sock"), "status"}, nil, &o, &e); code != 1 {
		t.Fatalf("không có daemon: %d", code)
	}
	// Không có --debug: 404.
	if code, _, _ := h.run("debug", "reg", "read", "0"); code != 1 {
		t.Fatal("debug khi không --debug")
	}
}

// test run --follow theo dõi tới test_done; mã thoát 0 khi completed, 3 khi aborted.
func TestRunFollow(t *testing.T) {
	h := newHarness(t, false)
	h.env.Engine.Auto = 20 * time.Millisecond
	cfgFile := h.write("cfg.json", cfg)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-time.After(10 * time.Millisecond):
			case <-time.After(5 * time.Second):
				return
			}
			if cur, ok := h.env.Engine.Current(); ok && cur.Status == "waiting_operator" {
				h.env.Engine.OperatorAck(context.Background(), "reset_done")
				return
			}
		}
	}()
	code, out, errs := h.run("test", "run", cfgFile, "--follow")
	<-done
	if code != 0 || !strings.Contains(out, "test_done") || !strings.Contains(out, "tputctl test ack reset_done") {
		t.Fatalf("follow: %d\n%s%s", code, out, errs)
	}
	// Bằng config_id, bị dừng giữa chừng → mã 3.
	h.env.Engine.Auto = time.Hour
	go func() {
		for i := 0; i < 200; i++ {
			time.Sleep(10 * time.Millisecond)
			if cur, ok := h.env.Engine.Current(); ok {
				h.env.Engine.Abort(context.Background(), cur.ID)
				return
			}
		}
	}()
	code, out, _ = h.run("test", "run", "--config", "builtin-throughput", "--follow", "--output", "json")
	if code != 3 || !strings.Contains(out, `"aborted"`) {
		t.Fatalf("follow aborted: %d %s", code, out)
	}
}
