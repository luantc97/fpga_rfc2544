package configstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func okValidator(ctx context.Context, cfg json.RawMessage) ([]FieldError, []string, error) {
	var m map[string]any
	json.Unmarshal(cfg, &m)
	if m["mode"] == "bad" {
		return []FieldError{{Path: "rate.start", Message: "x"}, {Path: "", Message: "y"}}, nil, nil
	}
	if m["mode"] == "boom" {
		return nil, nil, errors.New("validator hỏng")
	}
	return nil, []string{"w"}, nil
}

func TestOpenReloadAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(dir, CreatedBy{}, nil); err == nil {
		t.Fatal("thiếu validator")
	}
	s, err := Open(dir, CreatedBy{Variant: "10g", SWVersion: "1"}, okValidator)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	s.SetClock(func() time.Time { return now })
	m, w, err := s.Create(context.Background(), "a", "", json.RawMessage(`{"mode":"throughput"}`))
	if err != nil || len(w) != 1 || m.CreatedAt != "2026-12-04T03:00:00Z" {
		t.Fatal(m, w, err)
	}
	os.WriteFile(filepath.Join(dir, "c-000000000000.json"), []byte("{hỏng"), 0o644)
	os.WriteFile(filepath.Join(dir, "ghichu.txt"), []byte("x"), 0o644)
	s2, err := Open(dir, CreatedBy{}, okValidator)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s2.Get(m.ID); err != nil {
		t.Fatal("không đọc lại được", err)
	}
	if n := len(s2.List()); n != 8 {
		t.Fatalf("7 mẫu + 1: %d", n)
	}
	// Đường dẫn dạng chấm và rỗng được đổi sang JSON Pointer có tiền tố.
	_, _, err = s.Create(context.Background(), "b", "", json.RawMessage(`{"mode":"bad"}`))
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Fields[0].Path != "/config/rate/start" || ve.Fields[1].Path != "/config" || ve.Error() == "" {
		t.Fatalf("%v", err)
	}
	if _, _, err := s.Create(context.Background(), "b", "", json.RawMessage(`{"mode":"boom"}`)); err == nil || errors.As(err, &ve) {
		t.Fatalf("lỗi validator phải đi ra nguyên: %v", err)
	}
	if _, _, err := s.Create(context.Background(), "b", strings.Repeat("d", 1025), json.RawMessage(`{}`)); !errors.As(err, &ve) {
		t.Fatal("mô tả dài")
	}
	if _, _, err := s.Create(context.Background(), "a\nb", "", json.RawMessage(`{}`)); !errors.As(err, &ve) {
		t.Fatal("tên có xuống dòng")
	}
	if _, _, err := s.Update(context.Background(), "c-ffffffffffff", Patch{}); err != ErrNotFound {
		t.Fatal(err)
	}
	if (&ValidationError{}).Error() == "" {
		t.Fatal()
	}
}

func TestParseBareAndRename(t *testing.T) {
	s, _ := Open(t.TempDir(), CreatedBy{Variant: "10g"}, okValidator)
	f, err := s.Parse([]byte(`{"mode":"throughput"}`), `C:\Users\x\Bộ đo.tput.json`)
	if err != nil || f.Name != "Bộ đo" || f.CreatedBy.Variant != "10g" {
		t.Fatal(f, err)
	}
	if _, err := s.Parse([]byte(`{"mode":"throughput"}`), ""); err == nil {
		t.Fatal("cấu hình trần không tên, không tên file")
	}
	f, _ = s.Parse([]byte("\xef\xbb\xbf"+`{"name":"`+strings.Repeat("x", 70)+`"}`), "")
	if len([]rune(f.Name)) != MaxNameLen {
		t.Fatalf("cắt tên: %d", len(f.Name))
	}
	long := strings.Repeat("n", 64)
	s.Create(context.Background(), long, "", json.RawMessage(`{}`))
	m, _, err := s.Upload(context.Background(), []byte(`{"name":"`+long+`"}`), "", ConflictRename)
	if err != nil || len(m.Name) != 64 || !strings.HasSuffix(m.Name, " (2)") {
		t.Fatalf("rename vừa 64: %q %v", m.Name, err)
	}
	if DownloadName(" .. ") != "config.tput.json" || DownloadName(`a/b:c`) != "a_b_c.tput.json" {
		t.Fatal(DownloadName(" .. "), DownloadName(`a/b:c`))
	}
	if errs := s.CheckBuiltins(context.Background()); len(errs) != 0 {
		t.Fatal(errs)
	}
}
