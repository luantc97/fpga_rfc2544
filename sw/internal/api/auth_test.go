package api_test

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/apitest"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
)

// SEC-02, SEC-03, SEC-05: đăng nhập, bắt đổi mật khẩu mặc định, cookie an toàn.
func TestLoginMustChangeAndCookie(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	b := f.browser()
	if r := b.req(http.MethodGet, "/status", nil); r.status != 401 || r.errCode(t) != "unauthorized" {
		t.Fatalf("chưa đăng nhập: %d %s", r.status, r.body)
	}
	if r := b.login("admin", "sai-mat-khau"); r.status != 401 {
		t.Fatalf("sai mật khẩu: %d", r.status)
	}
	if r := b.login("khong-co", "x"); r.status != 401 {
		t.Fatalf("tên lạ: %d", r.status)
	}
	r := b.login("admin", f.env.AdminPassword)
	if r.status != 200 {
		t.Fatalf("login: %d %s", r.status, r.body)
	}
	var lr struct {
		MustChange bool `json:"must_change_password"`
		Role       string
	}
	r.json(t, &lr)
	if !lr.MustChange || lr.Role != "admin" {
		t.Fatalf("lần đầu phải bắt đổi mật khẩu: %+v", lr)
	}
	sc := r.header.Get("Set-Cookie")
	for _, want := range []string{"tput_session=", "HttpOnly", "Secure", "SameSite=Strict", "Path=/"} {
		if !strings.Contains(sc, want) {
			t.Errorf("Set-Cookie thiếu %q: %s", want, sc)
		}
	}
	if r := b.req(http.MethodGet, "/status", nil); r.status != 403 || r.errCode(t) != "password_change_required" {
		t.Fatalf("chưa đổi mật khẩu vẫn vào được: %d %s", r.status, r.body)
	}
	b.must(200, http.MethodGet, "/auth/me", nil)
	if r := b.req(http.MethodPut, "/auth/password", map[string]string{"old_password": "sai", "new_password": "abcdefgh1"}); r.status != 400 {
		t.Fatalf("mật khẩu cũ sai: %d", r.status)
	}
	if r := b.req(http.MethodPut, "/auth/password", map[string]string{"old_password": f.env.AdminPassword, "new_password": "ngan"}); r.status != 400 {
		t.Fatalf("mật khẩu ngắn: %d", r.status)
	}
	b.must(200, http.MethodPut, "/auth/password", map[string]string{"old_password": f.env.AdminPassword, "new_password": "mat-khau-moi"})
	b.must(200, http.MethodGet, "/status", nil)
	if !f.audit.has("login", "ok") || !f.audit.has("login", "fail") || !f.audit.has("password_change", "ok") {
		t.Errorf("thiếu nhật ký kiểm toán: %+v", f.audit.evs)
	}
	// Đăng xuất: cookie cũ hết dùng được.
	b.must(204, http.MethodPost, "/auth/logout", nil)
	if r := b.req(http.MethodGet, "/status", nil); r.status != 401 {
		t.Fatalf("sau logout: %d", r.status)
	}
	// Đăng nhập lại với mật khẩu mới, không còn bắt đổi.
	r = b.login("admin", "mat-khau-moi")
	r.json(t, &lr)
	if r.status != 200 || lr.MustChange {
		t.Fatalf("login lại: %d %+v", r.status, lr)
	}
}

// SEC-05: yêu cầu thay đổi trạng thái bằng cookie phải có X-Requested-With.
func TestCSRFHeader(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	adm.xrw = false
	if r := adm.req(http.MethodPost, "/configs", map[string]any{"name": "x", "config": goodConfig}); r.status != 403 {
		t.Fatalf("thiếu X-Requested-With phải 403, nhận %d", r.status)
	}
	if r := adm.login("admin", "admin-pass-1"); r.status != 403 {
		t.Fatalf("login thiếu X-Requested-With phải 403, nhận %d", r.status)
	}
	adm.must(200, http.MethodGet, "/status", nil) // GET không cần
	adm.xrw = true
	adm.must(201, http.MethodPost, "/configs", map[string]any{"name": "x", "config": jsonRaw(goodConfig)})
}

// SEC-06: khóa 5 phút sau 5 lần sai liên tiếp từ một địa chỉ.
func TestLoginLockout(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	now := time.Now()
	f.env.Limiter.SetClock(func() time.Time { return now })
	b := f.browser()
	for i := 0; i < 5; i++ {
		if r := b.login("admin", "sai"); r.status != 401 {
			t.Fatalf("lần sai %d: %d", i+1, r.status)
		}
	}
	r := b.login("admin", f.env.AdminPassword)
	if r.status != 429 || r.errCode(t) != "locked" || r.header.Get("Retry-After") == "" {
		t.Fatalf("lần 6 phải bị khóa: %d %s", r.status, r.body)
	}
	now = now.Add(4 * time.Minute)
	if r := b.login("admin", f.env.AdminPassword); r.status != 429 {
		t.Fatalf("sau 4 phút vẫn phải khóa: %d", r.status)
	}
	now = now.Add(61 * time.Second)
	if r := b.login("admin", f.env.AdminPassword); r.status != 200 {
		t.Fatalf("sau 5 phút phải mở: %d %s", r.status, r.body)
	}
	// Đăng nhập đúng xóa bộ đếm: 4 lần sai tiếp theo chưa khóa.
	for i := 0; i < 4; i++ {
		b.login("admin", "sai")
	}
	if r := b.login("admin", f.env.AdminPassword); r.status != 200 {
		t.Fatalf("4 lần sai chưa được khóa: %d", r.status)
	}
}

// SEC-05: phiên hết hạn sau 8 giờ không hoạt động; hoạt động thì gia hạn.
func TestSessionIdleExpiry(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	now := time.Now()
	f.env.Sessions.SetClock(func() time.Time { return now })
	adm := f.admin()
	now = now.Add(7 * time.Hour)
	adm.must(200, http.MethodGet, "/status", nil)
	now = now.Add(7 * time.Hour) // 14 h từ đầu nhưng chỉ 7 h từ lần cuối
	adm.must(200, http.MethodGet, "/status", nil)
	now = now.Add(8*time.Hour + time.Second)
	if r := adm.req(http.MethodGet, "/status", nil); r.status != 401 {
		t.Fatalf("hết hạn phải 401: %d", r.status)
	}
}

// SEC-02: ba vai trò.
func TestRoles(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	view := f.user(adm, "xem", auth.Viewer)
	op := f.user(adm, "vanhanh", auth.Operator)

	view.must(200, http.MethodGet, "/status", nil)
	view.must(200, http.MethodGet, "/configs", nil)
	view.must(200, http.MethodPost, "/tests/validate", jsonRaw(goodConfig)) // validate chỉ cần quyền xem
	for _, c := range []struct{ m, p string }{
		{http.MethodPost, "/tests"}, {http.MethodPut, "/ports/p1"}, {http.MethodPost, "/configs"},
		{http.MethodPost, "/selftest"}, {http.MethodPost, "/tests/current/operator"}, {http.MethodPut, "/ports/p1/speed"},
	} {
		if r := view.req(c.m, c.p, "{}"); r.status != 403 || r.errCode(t) != "forbidden" {
			t.Errorf("viewer %s %s: %d %s", c.m, c.p, r.status, r.body)
		}
	}
	for _, c := range []struct{ m, p string }{
		{http.MethodGet, "/users"}, {http.MethodPut, "/users/abc"}, {http.MethodGet, "/system/network"},
		{http.MethodPost, "/tokens"}, {http.MethodGet, "/system/tls"},
	} {
		if r := op.req(c.m, c.p, "{}"); r.status != 403 {
			t.Errorf("operator %s %s: %d", c.m, c.p, r.status)
		}
	}
	op.must(201, http.MethodPost, "/tests", jsonRaw(goodConfig))
	adm.must(200, http.MethodGet, "/users", nil)

	// Hạ quyền: phiên đang mở nhận vai trò mới ngay.
	adm.must(200, http.MethodPut, "/users/vanhanh", map[string]any{"role": "viewer"})
	if r := op.req(http.MethodPost, "/selftest", nil); r.status != 403 {
		t.Fatalf("sau khi hạ quyền: %d", r.status)
	}
	// Đặt lại mật khẩu bởi admin: phiên cũ bị đăng xuất, lần sau phải đổi.
	adm.must(200, http.MethodPut, "/users/xem", map[string]any{"password": "reset-pass-1"})
	if r := view.req(http.MethodGet, "/status", nil); r.status != 401 {
		t.Fatalf("phiên cũ sau đặt lại mật khẩu: %d", r.status)
	}
	// Không xóa / hạ quyền được admin cuối cùng.
	if r := adm.req(http.MethodDelete, "/users/admin", nil); r.status != 409 {
		t.Fatalf("xóa admin cuối: %d", r.status)
	}
	if r := adm.req(http.MethodPut, "/users/admin", map[string]any{"role": "viewer"}); r.status != 409 {
		t.Fatalf("hạ quyền admin cuối: %d", r.status)
	}
	adm.must(204, http.MethodDelete, "/users/xem", nil)
	adm.must(404, http.MethodGet, "/users/xem", nil)
	if r := adm.req(http.MethodPut, "/users/Bad%20Name", map[string]any{"role": "viewer", "password": "abcdefgh"}); r.status != 400 {
		t.Fatalf("tên sai: %d", r.status)
	}
	if r := adm.req(http.MethodPut, "/users/newu", map[string]any{"role": "root", "password": "abcdefgh"}); r.status != 400 {
		t.Fatalf("vai trò sai: %d", r.status)
	}
}

// SEC-07: token API do admin tạo/thu hồi; không cần X-Requested-With.
func TestTokens(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var tc struct {
		Token string              `json:"token"`
		Info  struct{ ID string } `json:"info"`
	}
	adm.must(201, http.MethodPost, "/tokens", map[string]string{"name": "pc-lab", "role": "operator"}).json(t, &tc)
	if !strings.HasPrefix(tc.Token, "tput_") {
		t.Fatalf("token: %q", tc.Token)
	}
	tok := f.bearer(tc.Token)
	tok.must(200, http.MethodGet, "/status", nil)
	tok.must(201, http.MethodPost, "/configs", map[string]any{"name": "tok", "config": jsonRaw(goodConfig)})
	if r := tok.req(http.MethodGet, "/users", nil); r.status != 403 {
		t.Fatalf("token operator đọc /users: %d", r.status)
	}
	var list struct {
		Tokens []map[string]any `json:"tokens"`
	}
	adm.must(200, http.MethodGet, "/tokens", nil).json(t, &list)
	if len(list.Tokens) != 1 || list.Tokens[0]["hash"] != nil {
		t.Fatalf("danh sách token lộ băm hoặc sai: %+v", list)
	}
	adm.must(204, http.MethodDelete, "/tokens/"+tc.Info.ID, nil)
	if r := tok.req(http.MethodGet, "/status", nil); r.status != 401 {
		t.Fatalf("token đã thu hồi: %d", r.status)
	}
	if r := f.bearer("tput_abc_def").req(http.MethodGet, "/status", nil); r.status != 401 {
		t.Fatalf("token giả: %d", r.status)
	}
	if r := f.bearer(tc.Token[:len(tc.Token)-1]+"0").req(http.MethodGet, "/status", nil); r.status != 401 {
		t.Fatalf("token sửa: %d", r.status)
	}
}

// SEC-04: mật khẩu lưu dạng bcrypt cost ≥ 10, không có bản rõ trong file; SEC-11: đặt lại mật khẩu admin.
func TestPasswordStorageAndReset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "users.json")
	s, pw, err := auth.Open(path, 0)
	if err != nil || pw == "" {
		t.Fatal(err, pw)
	}
	if _, _, err := s.PutUser("op1", auth.Operator, ptr("plaintext-secret")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), pw) || strings.Contains(string(b), "plaintext-secret") {
		t.Fatal("file tài khoản chứa mật khẩu rõ")
	}
	if !strings.Contains(string(b), `"$2a$10$`) {
		t.Fatalf("không thấy bcrypt cost 10: %s", b)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("quyền file %v", fi.Mode().Perm())
	}
	// Mở lại: không sinh admin mới, mật khẩu cũ vẫn đúng.
	s2, pw2, err := auth.Open(path, 0)
	if err != nil || pw2 != "" {
		t.Fatal(err, pw2)
	}
	if _, err := s2.Authenticate("admin", pw); err != nil {
		t.Fatal(err)
	}
	// SEC-11: người có quyền vật lý đặt lại mật khẩu admin (kể cả khi đã bị đổi), phải đổi ở lần đầu.
	if err := s2.ResetAdmin("console-pass-1"); err != nil {
		t.Fatal(err)
	}
	u, err := s2.Authenticate("admin", "console-pass-1")
	if err != nil || !u.MustChange {
		t.Fatalf("sau reset: %+v %v", u, err)
	}
}

// Nhật ký kiểm toán không bao giờ chứa mật khẩu hay token (SEC-04, SEC-09).
func TestAuditNoSecrets(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	f.user(adm, "abc", auth.Operator)
	var tc struct {
		Token string `json:"token"`
	}
	adm.must(201, http.MethodPost, "/tokens", map[string]string{"name": "x", "role": "viewer"}).json(t, &tc)
	f.browser().login("admin", "wrong-pass-xyz")
	adm.must(200, http.MethodPut, "/ports/p1", map[string]string{"ipv4": "10.9.9.9/24"})
	adm.must(201, http.MethodPost, "/tests", jsonRaw(goodConfig))
	f.audit.mu.Lock()
	defer f.audit.mu.Unlock()
	all := ""
	for _, e := range f.audit.evs {
		all += e.Action + " " + e.User + " " + e.Outcome + " " + toJSON(e.Detail) + "\n"
	}
	for _, secret := range []string{f.env.AdminPassword, "admin-pass-1", "temp-pass-1", "abc-pass-2", "wrong-pass-xyz", tc.Token} {
		if strings.Contains(all, secret) {
			t.Fatalf("nhật ký chứa bí mật %q:\n%s", secret, all)
		}
	}
	for _, a := range []string{"login", "password_change", "user_put", "token_create", "port_config", "test_start"} {
		found := false
		for _, e := range f.audit.evs {
			if e.Action == a {
				found = true
			}
		}
		if !found {
			t.Errorf("thiếu sự kiện kiểm toán %s", a)
		}
	}
}

func ptr[T any](v T) *T { return &v }
