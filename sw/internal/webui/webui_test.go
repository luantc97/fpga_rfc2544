package webui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func get(t *testing.T, h http.Handler, path string) (int, string) {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	b, _ := io.ReadAll(rec.Body)
	return rec.Code, string(b)
}

func TestPlaceholderWhenNotBuilt(t *testing.T) {
	h := Handler(fstest.MapFS{"x.css": {Data: []byte("a{}")}})
	if c, b := get(t, h, "/"); c != 200 || !strings.Contains(b, "go generate") {
		t.Fatalf("%d %s", c, b)
	}
	if c, b := get(t, h, "/x.css"); c != 200 || b != "a{}" {
		t.Fatalf("%d %s", c, b)
	}
	if c, _ := get(t, Handler(nil), "/"); c != 200 {
		t.Fatal(c)
	}
}

func TestSPAFallbackAndAssets(t *testing.T) {
	fs := fstest.MapFS{"index.html": {Data: []byte("<html>app</html>")}, "js/app.js": {Data: []byte("x=1")}}
	h := Handler(fs)
	if c, b := get(t, h, "/configs/abc"); c != 200 || !strings.Contains(b, "app") {
		t.Fatalf("SPA: %d %s", c, b)
	}
	if c, b := get(t, h, "/js/app.js"); c != 200 || b != "x=1" {
		t.Fatalf("asset: %d %s", c, b)
	}
	if c, _ := get(t, h, "/js/missing.js"); c != 404 {
		t.Fatalf("thiếu asset có đuôi phải 404: %d", c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/", nil))
	if rec.Code != 405 {
		t.Fatal(rec.Code)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("dir"), 0o644)
	if c, b := get(t, Handler(DirFS(dir)), "/"); c != 200 || b != "dir" {
		t.Fatalf("DirFS: %d %s", c, b)
	}
}

// go generate: copyweb chép web/ vào dist, bỏ file ẩn và thư mục test, giữ .keep.
func TestCopyWeb(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(src, "js"), 0o755)
	os.MkdirAll(filepath.Join(src, "tests"), 0o755)
	os.WriteFile(filepath.Join(src, "index.html"), []byte("i"), 0o644)
	os.WriteFile(filepath.Join(src, "js", "a.js"), []byte("a"), 0o644)
	os.WriteFile(filepath.Join(src, "tests", "t.spec.js"), []byte("t"), 0o644)
	os.WriteFile(filepath.Join(src, ".eslintrc"), []byte("e"), 0o644)
	os.WriteFile(filepath.Join(dst, ".keep"), []byte("k"), 0o644)
	os.WriteFile(filepath.Join(dst, "old.js"), []byte("o"), 0o644)
	out, err := exec.Command("go", "run", "./copyweb", src, dst).CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for p, want := range map[string]bool{"index.html": true, "js/a.js": true, ".keep": true, "tests": false, ".eslintrc": false, "old.js": false} {
		_, err := os.Stat(filepath.Join(dst, p))
		if (err == nil) != want {
			t.Errorf("%s: có=%v muốn=%v", p, err == nil, want)
		}
	}
}
