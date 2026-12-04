package auth

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRolesAndNames(t *testing.T) {
	if !Admin.AtLeast(Operator) || !Operator.AtLeast(Viewer) || Viewer.AtLeast(Operator) || Role("x").AtLeast(Viewer) {
		t.Fatal("thứ bậc vai trò")
	}
	s, _, err := Open("", 0)
	if err != nil {
		t.Fatal(err)
	}
	pw := "abcdefgh"
	for _, n := range []string{"", "A", "a b", strings.Repeat("a", 33)} {
		if _, _, err := s.PutUser(n, Viewer, &pw); err != ErrBadName {
			t.Errorf("tên %q: %v", n, err)
		}
	}
	if _, _, err := s.PutUser("u1", Viewer, nil); err == nil {
		t.Error("tài khoản mới không mật khẩu")
	}
	if _, _, err := s.PutUser("u1", "", &pw); err != ErrBadRole {
		t.Errorf("tài khoản mới không vai trò: %v", err)
	}
	u, created, err := s.PutUser("u1", Viewer, &pw)
	if err != nil || !created || !u.MustChange {
		t.Fatal(u, created, err)
	}
	if err := s.ChangePassword("u1", pw, pw); err == nil {
		t.Error("mật khẩu mới trùng cũ")
	}
	if err := s.ChangePassword("u1", pw, "khac-nhau-1"); err != nil {
		t.Fatal(err)
	}
	if u, _ := s.Get("u1"); u.MustChange {
		t.Error("sau khi tự đổi không còn bắt đổi")
	}
	if err := s.DeleteUser("nope"); err != ErrNoUser {
		t.Error(err)
	}
	if _, err := s.Get("nope"); err != ErrNoUser {
		t.Error(err)
	}
	if len(s.Users()) != 2 {
		t.Error(s.Users())
	}
	if _, _, err := s.CreateToken("x", "bad", "a"); err != ErrBadRole {
		t.Error(err)
	}
	if _, _, err := s.CreateToken(strings.Repeat("x", 65), Viewer, "a"); err == nil {
		t.Error("tên token dài")
	}
	if err := s.RevokeToken("nope"); err != ErrNoToken {
		t.Error(err)
	}
	for _, bad := range []string{"", "abc", "tput_", "tput_noUnderscore"} {
		if _, ok := s.CheckToken(bad); ok {
			t.Errorf("token %q", bad)
		}
	}
}

func TestOpenCorrupt(t *testing.T) {
	p := filepath.Join(t.TempDir(), "u.json")
	os.WriteFile(p, []byte("{bad"), 0o600)
	if _, _, err := Open(p, 0); err == nil {
		t.Fatal("file hỏng phải lỗi")
	}
}

func TestJSONLAudit(t *testing.T) {
	var buf bytes.Buffer
	a := NewJSONLAudit(&buf)
	a.Audit(AuditEvent{Action: "login", User: "admin", Outcome: "ok"})
	a.Audit(AuditEvent{Action: "logout", Outcome: "ok", T: "fixed"})
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatal(buf.String())
	}
	var ev AuditEvent
	if json.Unmarshal([]byte(lines[0]), &ev) != nil || ev.T == "" || ev.Action != "login" {
		t.Fatal(lines[0])
	}
	p := filepath.Join(t.TempDir(), "audit.log")
	fa, f, err := OpenAuditFile(p)
	if err != nil {
		t.Fatal(err)
	}
	fa.Audit(AuditEvent{Action: "x", Outcome: "ok"})
	f.Close()
	fi, _ := os.Stat(p)
	if fi.Mode().Perm() != 0o600 || fi.Size() == 0 {
		t.Fatal(fi.Mode(), fi.Size())
	}
}
