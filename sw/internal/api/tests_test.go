package api_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/apitest"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/events"
	"github.com/luantc97/fpga_rfc2544/sw/internal/apiclient"
)

// Bài đo: validate, chạy, 409 khi bận, xem, tải file, người vận hành, dừng, xóa.
func TestTestLifecycle(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var v api.Validation
	adm.must(200, http.MethodPost, "/tests/validate", jsonRaw(goodConfig)).json(t, &v)
	if !v.Valid || v.EstimateS <= 0 {
		t.Fatalf("validate: %+v", v)
	}
	adm.must(200, http.MethodPost, "/tests/validate", jsonRaw(badConfig)).json(t, &v)
	if v.Valid || len(v.Errors) < 3 {
		t.Fatalf("validate sai: %+v", v)
	}
	if r := adm.req(http.MethodPost, "/tests/validate", "[1]"); r.status != 400 {
		t.Fatalf("validate mảng: %d", r.status)
	}
	if r := adm.req(http.MethodPost, "/tests", jsonRaw(badConfig)); r.status != 400 || r.errCode(t) != "invalid_config" {
		t.Fatalf("start sai: %d", r.status)
	}
	if r := adm.req(http.MethodPost, "/tests", map[string]string{"config_id": "c-000000000000"}); r.status != 404 {
		t.Fatalf("config_id lạ: %d", r.status)
	}
	if r := adm.req(http.MethodPost, "/tests", map[string]any{"config_id": "x", "mode": "y"}); r.status != 400 {
		t.Fatalf("config_id kèm trường khác: %d", r.status)
	}
	f.env.Engine.LinkDown = true
	if r := adm.req(http.MethodPost, "/tests", jsonRaw(goodConfig)); r.status != 409 || r.errCode(t) != "link_down" {
		t.Fatalf("link down: %d %s", r.status, r.body)
	}
	f.env.Engine.LinkDown = false
	f.env.Engine.HWFail = true
	if r := adm.req(http.MethodPost, "/tests", jsonRaw(goodConfig)); r.status != 500 || r.errCode(t) != "hw_error" {
		t.Fatalf("hw error: %d %s", r.status, r.body)
	}
	f.env.Engine.HWFail = false

	adm.must(404, http.MethodGet, "/tests/current", nil)
	var ti api.TestInfo
	r := adm.must(201, http.MethodPost, "/tests", jsonRaw(goodConfig))
	r.json(t, &ti)
	if r.header.Get("Location") != "/api/v1/tests/"+ti.ID {
		t.Fatalf("Location: %s", r.header.Get("Location"))
	}
	if r := adm.req(http.MethodPost, "/tests", jsonRaw(goodConfig)); r.status != 409 || r.errCode(t) != "busy" {
		t.Fatalf("đang bận: %d", r.status)
	}
	if r := adm.req(http.MethodPut, "/ports/p1/speed", map[string]string{"speed": "1g"}); r.status != 409 {
		t.Fatalf("đổi mode khi đang đo: %d", r.status)
	}
	if r := adm.req(http.MethodPost, "/selftest", nil); r.status != 409 {
		t.Fatalf("selftest khi đang đo: %d", r.status)
	}
	var st api.Status
	adm.must(200, http.MethodGet, "/status", nil).json(t, &st)
	if st.CurrentTest == nil || st.CurrentTest.ID != ti.ID || len(st.Ports) != 2 || st.Device.Variant != "10g" {
		t.Fatalf("status: %+v", st)
	}
	var res struct {
		Test struct{ ID, Status string } `json:"test"`
	}
	adm.must(200, http.MethodGet, "/tests/current", nil).json(t, &res)
	if res.Test.ID != ti.ID || res.Test.Status != "running" {
		t.Fatalf("current: %+v", res)
	}
	// Chạy tới operator_action.
	if r := adm.req(http.MethodPost, "/tests/current/operator", map[string]string{"ack": "reset_done"}); r.status != 404 {
		t.Fatalf("ack khi không chờ: %d", r.status)
	}
	for i := 0; i < 6; i++ {
		f.env.Engine.Step()
	}
	adm.must(200, http.MethodGet, "/tests/"+ti.ID, nil).json(t, &res)
	if res.Test.Status != "waiting_operator" {
		t.Fatalf("phải chờ người vận hành: %+v", res)
	}
	if r := adm.req(http.MethodPost, "/tests/current/operator", map[string]string{"ack": "ok"}); r.status != 400 {
		t.Fatalf("ack sai: %d", r.status)
	}
	adm.must(200, http.MethodPost, "/tests/current/operator", map[string]string{"ack": "skip"})
	if got := f.env.Engine.Acks; len(got) != 1 || got[0] != "skip" {
		t.Fatalf("ack: %v", got)
	}
	// Đang chạy: DELETE = abort.
	adm.must(202, http.MethodDelete, "/tests/"+ti.ID, nil)
	adm.must(200, http.MethodGet, "/tests/"+ti.ID, nil).json(t, &res)
	if res.Test.Status != "aborted" {
		t.Fatalf("sau abort: %+v", res)
	}
	for file, ct := range map[string]string{"result.json": "application/json", "result.csv": "text/csv", "summary.csv": "text/csv"} {
		r := adm.must(200, http.MethodGet, "/tests/"+ti.ID+"/"+file, nil)
		if !strings.HasPrefix(r.header.Get("Content-Type"), ct) || !strings.Contains(r.header.Get("Content-Disposition"), file) {
			t.Errorf("%s: %v", file, r.header)
		}
	}
	adm.must(404, http.MethodGet, "/tests/"+ti.ID+"/other.txt", nil)
	var lst struct{ Tests []api.TestInfo }
	adm.must(200, http.MethodGet, "/tests", nil).json(t, &lst)
	if len(lst.Tests) != 1 {
		t.Fatalf("list: %+v", lst)
	}
	// Xong: DELETE = xóa.
	adm.must(204, http.MethodDelete, "/tests/"+ti.ID, nil)
	adm.must(404, http.MethodGet, "/tests/"+ti.ID, nil)
	adm.must(404, http.MethodDelete, "/tests/"+ti.ID, nil)
	if !f.audit.has("test_start", "ok") || !f.audit.has("test_abort", "ok") || !f.audit.has("test_delete", "ok") {
		t.Error("thiếu kiểm toán bài đo")
	}
	// Hiệu chuẩn, selftest.
	adm.must(200, http.MethodGet, "/calibration", nil)
	var cal map[string]any
	adm.must(200, http.MethodPost, "/calibration", map[string]any{"ip_sizes": []int{46, 494}}).json(t, &cal)
	if cal["valid"] != true {
		t.Fatalf("calibration: %v", cal)
	}
	adm.must(200, http.MethodPost, "/selftest", nil)
}

func TestPortsEndpoints(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var ps struct{ Ports []api.Port }
	adm.must(200, http.MethodGet, "/ports", nil).json(t, &ps)
	if len(ps.Ports) != 2 || ps.Ports[0].Name != "p1" {
		t.Fatalf("ports: %+v", ps)
	}
	var p api.Port
	adm.must(200, http.MethodPut, "/ports/p1", map[string]string{"ipv4": "10.0.5.10/24", "gw4": "10.0.5.1", "mac": "02:00:00:00:00:aa"}).json(t, &p)
	if p.IPv4 != "10.0.5.10/24" || p.MAC != "02:00:00:00:00:aa" {
		t.Fatalf("set: %+v", p)
	}
	if r := adm.req(http.MethodPut, "/ports/p1", map[string]string{"mac": "zz"}); r.status != 400 {
		t.Fatalf("mac sai: %d", r.status)
	}
	if r := adm.req(http.MethodPut, "/ports/p1", map[string]string{"ipv4": "10.0.0.1"}); r.status != 400 || r.errCode(t) != "invalid_config" {
		t.Fatalf("ipv4 không CIDR: %d %s", r.status, r.body)
	}
	if r := adm.req(http.MethodPut, "/ports/p1", map[string]string{"ipv9": "x"}); r.status != 400 {
		t.Fatalf("trường lạ: %d", r.status)
	}
	adm.must(404, http.MethodGet, "/ports/p3/neighbors", nil)
	adm.must(200, http.MethodPut, "/ports/p2/speed", map[string]string{"speed": "1g"}).json(t, &p)
	if p.Speed != "1g" || p.SpeedSource != "manual" {
		t.Fatalf("speed: %+v", p)
	}
	if r := adm.req(http.MethodPut, "/ports/p2/speed", map[string]string{"speed": "25g"}); r.status != 400 {
		t.Fatalf("speed lạ: %d", r.status)
	}
	if r := adm.req(http.MethodPut, "/ports/p2/speed", map[string]string{"speed": "40g"}); r.status != 400 {
		t.Fatalf("40g trên bản 10G: %d", r.status)
	}
	var rr api.ResolveResult
	adm.must(200, http.MethodPost, "/ports/p1/resolve", nil).json(t, &rr)
	if rr.IPVersion != 4 || rr.MAC == "" {
		t.Fatalf("resolve: %+v", rr)
	}
	if r := adm.req(http.MethodPost, "/ports/p1/resolve", map[string]int{"ip_version": 6}); r.status != 400 {
		t.Fatalf("resolve v6 không có gw6: %d", r.status)
	}
	if r := adm.req(http.MethodPost, "/ports/p1/resolve", map[string]int{"ip_version": 5}); r.status != 400 {
		t.Fatalf("ip_version 5: %d", r.status)
	}
	var ar api.ApplyResult
	adm.must(200, http.MethodPost, "/ports/p1/apply", map[string]any{"ip_version": 4}).json(t, &ar)
	if ar.Source != "resolved" {
		t.Fatalf("apply: %+v", ar)
	}
	adm.must(200, http.MethodPost, "/ports/p1/apply", map[string]any{"ip_version": 6, "mac": "AA:BB:CC:DD:EE:FF"}).json(t, &ar)
	if ar.Source != "manual" || ar.MAC != "aa:bb:cc:dd:ee:ff" {
		t.Fatalf("apply tay: %+v", ar)
	}
	var pr api.PingResult
	adm.must(200, http.MethodPost, "/ports/p1/ping", map[string]any{"addr": "10.0.5.1"}).json(t, &pr)
	if pr.Sent != 3 {
		t.Fatalf("ping: %+v", pr)
	}
	if r := adm.req(http.MethodPost, "/ports/p1/ping", map[string]any{"addr": "x", "count": 1000}); r.status != 400 {
		t.Fatalf("ping count: %d", r.status)
	}
	adm.must(200, http.MethodGet, "/ports/p1/neighbors", nil)
	adm.must(200, http.MethodGet, "/ports/p2/counters", nil)
}

func TestSystemAndDebug(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var n api.NetworkConfig
	adm.must(200, http.MethodGet, "/system/network", nil).json(t, &n)
	n.HTTPSPort = 8443
	adm.must(200, http.MethodPut, "/system/network", n)
	n.HTTPPort = 8443
	if r := adm.req(http.MethodPut, "/system/network", n); r.status != 400 {
		t.Fatalf("http_port = https_port: %d", r.status)
	}
	adm.must(404, http.MethodGet, "/system/tls", nil) // không có TLSManager
	// SEC-10: /debug chỉ khi --debug.
	adm.must(404, http.MethodGet, "/debug/reg/0x0", nil)

	dir := t.TempDir()
	tm, err := api.LoadOrCreateTLS(filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"), []string{"tput.local", "192.168.1.50"})
	if err != nil {
		t.Fatal(err)
	}
	g := newFixture(t, apitest.Options{Debug: true, TLS: tm})
	adm = g.admin()
	op := g.user(adm, "op", "operator")
	if r := op.req(http.MethodGet, "/debug/reg/0x0", nil); r.status != 403 {
		t.Fatalf("debug cho operator: %d", r.status)
	}
	var rv api.RegValue
	adm.must(200, http.MethodGet, "/debug/reg/0x0", nil).json(t, &rv)
	if rv.Raw != 0x54505554 {
		t.Fatalf("reg: %+v", rv)
	}
	adm.must(200, http.MethodPut, "/debug/reg/0x1004", map[string]any{"value": "0xdeadbeef"})
	adm.must(200, http.MethodGet, "/debug/reg/4100", nil).json(t, &rv)
	if rv.Raw != 0xdeadbeef {
		t.Fatalf("reg ghi: %+v", rv)
	}
	if r := adm.req(http.MethodGet, "/debug/reg/0x3", nil); r.status != 400 {
		t.Fatalf("offset lẻ: %d", r.status)
	}
	// TLS: xem, tải chứng chỉ riêng, từ chối cặp sai, sinh lại.
	var ti api.TLSInfo
	adm.must(200, http.MethodGet, "/system/tls", nil).json(t, &ti)
	if !ti.SelfSigned || !contains(ti.DNSNames, "tput.local") || !contains(ti.IPs, "192.168.1.50") {
		t.Fatalf("tls: %+v", ti)
	}
	c2, k2, _ := api.SelfSigned([]string{"custom.lab"}, time.Now())
	var ti2 api.TLSInfo
	adm.must(200, http.MethodPut, "/system/tls", map[string]string{"cert_pem": string(c2), "key_pem": string(k2)}).json(t, &ti2)
	if !contains(ti2.DNSNames, "custom.lab") || ti2.SHA256 == ti.SHA256 {
		t.Fatalf("tls mới: %+v", ti2)
	}
	_, k3, _ := api.SelfSigned(nil, time.Now())
	if r := adm.req(http.MethodPut, "/system/tls", map[string]string{"cert_pem": string(c2), "key_pem": string(k3)}); r.status != 400 {
		t.Fatalf("cặp khóa sai: %d", r.status)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "c.pem"))
	if string(b) != string(c2) {
		t.Fatal("chứng chỉ mới chưa ghi xuống đĩa")
	}
	fi, _ := os.Stat(filepath.Join(dir, "k.pem"))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("quyền khóa: %v", fi.Mode())
	}
	adm.must(200, http.MethodPut, "/system/tls", map[string]string{})
	// Mở lại: đọc lại đúng chứng chỉ đã lưu.
	tm2, err := api.LoadOrCreateTLS(filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"), nil)
	if err != nil || tm2.Info().SHA256 != tm.Info().SHA256 {
		t.Fatalf("mở lại TLS: %v", err)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// SEC-01: HTTPS thật với chứng chỉ ECDSA P-256 tự sinh; HTTP chỉ chuyển hướng.
func TestHTTPSAndRedirect(t *testing.T) {
	dir := t.TempDir()
	tm, err := api.LoadOrCreateTLS(filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem"), nil)
	if err != nil {
		t.Fatal(err)
	}
	env, err := apitest.NewEnv(dir, apitest.Options{TLS: tm})
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", tm.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: env.Server.Handler()}
	go srv.Serve(l)
	defer srv.Close()
	conn, err := tls.Dial("tcp", l.Addr().String(), &tls.Config{InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	cert := conn.ConnectionState().PeerCertificates[0]
	conn.Close()
	if pk, ok := cert.PublicKey.(*ecdsa.PublicKey); !ok || pk.Curve != elliptic.P256() {
		t.Fatalf("khóa: %v %v", cert.PublicKeyAlgorithm, cert.PublicKey)
	}
	// Client dùng --fingerprint.
	c, err := apiclient.New(apiclient.Options{Addr: "https://" + l.Addr().String(), Fingerprint: tm.Info().SHA256})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(context.Background(), http.MethodGet, "/status", nil, nil); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("qua HTTPS phải tới được API (401): %v", err)
	}
	bad, _ := apiclient.New(apiclient.Options{Addr: "https://" + l.Addr().String(), Fingerprint: strings.Repeat("00", 32)})
	if _, err := bad.Do(context.Background(), http.MethodGet, "/status", nil, nil); err == nil || !strings.Contains(err.Error(), "dấu vân tay") {
		t.Fatalf("sai vân tay phải bị từ chối: %v", err)
	}
	strict, _ := apiclient.New(apiclient.Options{Addr: "https://" + l.Addr().String()})
	if _, err := strict.Do(context.Background(), http.MethodGet, "/status", nil, nil); err == nil {
		t.Fatal("chứng chỉ tự ký không được tin mặc định")
	}
	os.WriteFile(filepath.Join(dir, "ca.pem"), mustRead(t, filepath.Join(dir, "c.pem")), 0o644)
	ca, _ := apiclient.New(apiclient.Options{Addr: "https://127.0.0.1:" + portOf(l.Addr()), CACert: filepath.Join(dir, "ca.pem")})
	if _, err := ca.Do(context.Background(), http.MethodGet, "/status", nil, nil); err == nil || !strings.Contains(err.Error(), "unauthorized") {
		t.Fatalf("--cacert: %v", err)
	}

	rs := httptest.NewServer(api.RedirectHandler(8443))
	defer rs.Close()
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	r, err := hc.Get(rs.URL + "/api/v1/status?x=1")
	if err != nil {
		t.Fatal(err)
	}
	if r.StatusCode != http.StatusPermanentRedirect || r.Header.Get("Location") != "https://127.0.0.1:8443/api/v1/status?x=1" {
		t.Fatalf("redirect: %d %s", r.StatusCode, r.Header.Get("Location"))
	}
}

func mustRead(t *testing.T, p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func portOf(a net.Addr) string { _, p, _ := net.SplitHostPort(a.String()); return p }

// SEC-08: địa chỉ nghe chỉ gồm giao diện quản trị và 127.0.0.1, không wildcard.
func TestListenAddrs(t *testing.T) {
	l, err := api.ListenAddrs("lo", 443)
	if err != nil {
		t.Fatal(err)
	}
	if l[0] != "127.0.0.1:443" {
		t.Fatalf("%v", l)
	}
	for _, a := range l {
		if strings.HasPrefix(a, "0.0.0.0") || strings.HasPrefix(a, "[::]") || strings.HasPrefix(a, ":") {
			t.Fatalf("wildcard: %v", l)
		}
	}
	if _, err := api.ListenAddrs("khong-co-iface", 443); err == nil {
		t.Fatal("giao diện lạ phải lỗi")
	}
	l, _ = api.ListenAddrs("", 8443)
	if len(l) != 1 || l[0] != "127.0.0.1:8443" {
		t.Fatalf("%v", l)
	}
}

// SEC-07: socket Unix chỉ cho UID được phép, quyền 0600; qua socket là admin không cần đăng nhập.
func TestUnixSocket(t *testing.T) {
	env, err := apitest.NewEnv(t.TempDir(), apitest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "tputd.sock")
	l, err := api.ListenUnix(sock, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: env.Server.LocalHandler()}
	go srv.Serve(l)
	defer srv.Close()
	fi, _ := os.Stat(sock)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("quyền socket %v", fi.Mode().Perm())
	}
	c, _ := apiclient.New(apiclient.Options{Socket: sock})
	var me api.LoginResponse
	if _, err := c.Do(context.Background(), http.MethodGet, "/auth/me", nil, &me); err != nil || me.Role != "admin" || me.Kind != "local" {
		t.Fatalf("local: %+v %v", me, err)
	}
	if _, err := c.Do(context.Background(), http.MethodGet, "/users", nil, nil); err != nil {
		t.Fatal(err) // admin, kể cả khi admin chưa đổi mật khẩu mặc định
	}
	if _, err := c.Do(context.Background(), http.MethodPut, "/users/op", map[string]string{"role": "operator", "password": "abcdefgh"}, nil); err != nil {
		t.Fatal(err)
	}

	// UID khác bị đóng kết nối ngay.
	sock2 := filepath.Join(t.TempDir(), "s2.sock")
	l2, err := api.ListenUnix(sock2, os.Getuid()+12345)
	if err != nil {
		t.Fatal(err)
	}
	srv2 := &http.Server{Handler: env.Server.LocalHandler()}
	go srv2.Serve(l2)
	defer srv2.Close()
	c2, _ := apiclient.New(apiclient.Options{Socket: sock2, Timeout: 2 * time.Second})
	if _, err := c2.Do(context.Background(), http.MethodGet, "/status", nil, nil); err == nil {
		t.Fatal("UID không được phép vẫn vào được")
	}
	// Socket cũ còn file: tạo lại được; file thường cùng tên: từ chối.
	srv2.Close()
	if _, err := api.ListenUnix(sock2, 0); err != nil {
		t.Fatalf("tạo lại socket: %v", err)
	}
	plain := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(plain, nil, 0o600)
	if _, err := api.ListenUnix(plain, 0); err == nil {
		t.Fatal("không được xóa file thường")
	}
}

// Header bảo mật, 404 JSON dưới /api/v1, web nhúng ở /.
func TestWebAndHeaders(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	b := f.browser()
	r := b.req(http.MethodGet, "/khong-co", nil)
	if r.status != 404 || r.errCode(t) != "not_found" {
		t.Fatalf("404 API: %d %s", r.status, r.body)
	}
	for _, h := range []string{"X-Content-Type-Options", "X-Frame-Options", "Content-Security-Policy", "Cache-Control"} {
		if r.header.Get(h) == "" {
			t.Errorf("thiếu header %s", h)
		}
	}
	rs, err := f.srv.Client().Get(f.srv.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	if rs.StatusCode != 200 || !strings.HasPrefix(rs.Header.Get("Content-Type"), "text/html") || rs.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("web: %d %v", rs.StatusCode, rs.Header)
	}
	rs.Body.Close()
	rs, _ = f.srv.Client().Post(f.srv.URL+"/", "text/plain", nil)
	if rs.StatusCode != 405 {
		t.Fatalf("POST /: %d", rs.StatusCode)
	}
	rs.Body.Close()
	// Thân JSON quá lớn.
	adm := f.admin()
	big := `{"name":"` + strings.Repeat("a", 1<<20) + `"}`
	if r := adm.req(http.MethodPost, "/configs", big); r.status != 413 {
		t.Fatalf("thân lớn: %d", r.status)
	}
	if r := adm.req(http.MethodPost, "/configs", "{bad"); r.status != 400 || r.errCode(t) != "bad_request" {
		t.Fatalf("JSON hỏng: %d %s", r.status, r.body)
	}
}

// WebSocket: mọi loại sự kiện tới client; mất kết nối thì lấy bù theo seq.
func TestEventsWebSocketAllTypesAndCatchUp(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var tc struct{ Token string }
	adm.must(201, http.MethodPost, "/tokens", map[string]string{"name": "ws", "role": "viewer"}).json(t, &tc)
	c, err := apiclient.New(apiclient.Options{Addr: f.srv.URL, Token: tc.Token, Insecure: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got := make(chan apiclient.Event, 100)
	ready := make(chan struct{})
	go c.Events(ctx, f.env.Hub.LastSeq(), func(ev apiclient.Event) bool {
		got <- ev
		return ev.Type != events.TestDone
	})
	// Chờ thuê bao sẵn sàng bằng cách phát một sự kiện mồi tới khi nhận được.
	go func() {
		for {
			select {
			case <-ready:
				return
			case <-time.After(20 * time.Millisecond):
				f.env.Hub.Publish(events.Warning, map[string]string{"msg": "mồi"})
			}
		}
	}()
	first := <-got
	close(ready)
	if first.Type != events.Warning {
		t.Fatalf("đầu tiên: %+v", first)
	}
	// Phát đủ 15 loại.
	adm.must(200, http.MethodPut, "/ports/p1/speed", map[string]string{"speed": "10g"}) // speed_change
	f.env.Hub.Publish(events.LinkChange, map[string]string{"port": "p1", "link": "up"})
	f.env.Hub.Publish(events.ModuleChange, map[string]string{"port": "p1"})
	f.env.Hub.Publish(events.NeighborChange, map[string]string{"port": "p1"})
	f.env.Hub.Publish(events.Error, map[string]string{"msg": "x"})
	adm.must(201, http.MethodPost, "/tests", jsonRaw(goodConfig))
	for f.env.Engine.Step() {
		if cur, _ := f.env.Engine.Current(); cur.Status == "waiting_operator" {
			adm.must(200, http.MethodPost, "/tests/current/operator", map[string]string{"ack": "reset_done"})
		}
	}
	seen := map[string]bool{first.Type: true}
	var last uint64 = first.Seq
	for ev := range got {
		if ev.Seq <= last && ev.Seq != 0 {
			t.Fatalf("seq không tăng: %d sau %d", ev.Seq, last)
		}
		last = ev.Seq
		seen[ev.Type] = true
		if ev.Type == events.TestDone {
			break
		}
	}
	for _, typ := range events.Types {
		if !seen[typ] {
			t.Errorf("WebSocket thiếu loại %s", typ)
		}
	}
	// Lấy bù bằng /events?since.
	var page api.EventsPage
	adm.must(200, http.MethodGet, fmt.Sprintf("/events?since=%d", first.Seq), nil).json(t, &page)
	if len(page.Events) == 0 || page.Events[0].Seq != first.Seq+1 || page.Truncated || page.LastSeq != f.env.Hub.LastSeq() {
		t.Fatalf("since: %+v", page)
	}
	adm.must(400, http.MethodGet, "/events?since=-1", nil)
	// Vòng đệm ≥ 4096: tràn thì báo truncated.
	for i := 0; i < 5000; i++ {
		f.env.Hub.Publish(events.TrialProgress, nil)
	}
	adm.must(200, http.MethodGet, "/events?since=1", nil).json(t, &page)
	if !page.Truncated || len(page.Events) != events.DefaultCapacity {
		t.Fatalf("tràn: truncated=%v n=%d", page.Truncated, len(page.Events))
	}
	// WebSocket với since quá cũ: bản tin đầu là resync.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()
	var firstWS apiclient.Event
	c.Events(ctx2, 1, func(ev apiclient.Event) bool { firstWS = ev; return false })
	if firstWS.Type != "resync" {
		t.Fatalf("since cũ: %+v", firstWS)
	}
	// WebSocket không có quyền: 401 ở bắt tay.
	anon, _ := apiclient.New(apiclient.Options{Addr: f.srv.URL, Insecure: true})
	if err := anon.Events(ctx2, 0, func(apiclient.Event) bool { return false }); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("ws không đăng nhập: %v", err)
	}
}

// Client tự nối lại và lấy bù sự kiện bị lỡ khi server đóng kết nối.
func TestWebSocketReconnect(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var tc struct{ Token string }
	adm.must(201, http.MethodPost, "/tokens", map[string]string{"name": "ws", "role": "viewer"}).json(t, &tc)
	c, _ := apiclient.New(apiclient.Options{Addr: f.srv.URL, Token: tc.Token, Insecure: true})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for i := 0; i < 3; i++ {
		f.env.Hub.Publish(events.Warning, map[string]int{"i": i})
	}
	var seqs []uint64
	dropped := false
	err := c.Events(ctx, 0, func(ev apiclient.Event) bool {
		seqs = append(seqs, ev.Seq)
		if len(seqs) == 3 && !dropped {
			dropped = true
			// Phát thêm trong lúc cắt mọi kết nối: client phải lấy bù 4…6.
			for i := 3; i < 6; i++ {
				f.env.Hub.Publish(events.Warning, map[string]int{"i": i})
			}
			f.srv.CloseClientConnections()
		}
		return len(seqs) < 6
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range seqs {
		if s != uint64(i+1) {
			t.Fatalf("seq sau nối lại: %v", seqs)
		}
	}
	_ = json.Valid
}

func TestFileNetwork(t *testing.T) {
	ctx := context.Background()
	fn := &api.FileNetwork{Path: filepath.Join(t.TempDir(), "net.json")}
	n, err := fn.Network(ctx)
	if err != nil || n != api.DefaultNetwork {
		t.Fatalf("%+v %v", n, err)
	}
	n.DHCP, n.Address = false, "bad"
	var ve *api.ValidationError
	if _, err := fn.SetNetwork(ctx, n); !errors.As(err, &ve) {
		t.Fatalf("địa chỉ sai: %v", err)
	}
	n.Address, n.Gateway, n.HTTPEnabled = "192.168.1.50/24", "192.168.1.1", false
	applied := false
	fn.Apply = func(context.Context, api.NetworkConfig) error { applied = true; return nil }
	if _, err := fn.SetNetwork(ctx, n); err != nil || !applied {
		t.Fatal(err, applied)
	}
	fn2 := &api.FileNetwork{Path: fn.Path}
	if got, _ := fn2.Network(ctx); got != n {
		t.Fatalf("đọc lại: %+v", got)
	}
}
