// Package webui nhúng giao diện web (thư mục web/ ở gốc repo) vào tputd bằng go:embed (`06` §6.2).
//
// go:embed không với ra ngoài module sw/, nên `go generate ./internal/webui` chép ../../../web vào dist/ trước khi
// build. dist/ bị git bỏ qua trừ file .keep, để `go build` luôn chạy được; khi chưa có index.html thì trang gốc báo
// cách đóng gói web.
package webui

//go:generate go run ./copyweb ../../../web dist

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
)

//go:embed all:dist
var dist embed.FS

// FS trả cây tài nguyên web nhúng sẵn.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// Handler phục vụ tài nguyên tĩnh từ fsys (nil = bản nhúng; dùng os.DirFS(dir) để chạy thử web khi phát triển).
// Đường dẫn không có file và không có đuôi được trả index.html (ứng dụng một trang).
func Handler(fsys fs.FS) http.Handler {
	if fsys == nil {
		fsys = FS()
	}
	files := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if _, err := fs.Stat(fsys, "index.html"); err != nil && (p == "" || path.Ext(p) == "") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(placeholder))
			return
		}
		if p != "" {
			if _, err := fs.Stat(fsys, p); err != nil && path.Ext(p) == "" {
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/"
				files.ServeHTTP(w, r2)
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

// DirFS là os.DirFS, để daemon chọn thư mục web khi phát triển (`tputd -webdir`).
func DirFS(dir string) fs.FS { return os.DirFS(dir) }

const placeholder = `<!doctype html>
<html lang="vi"><head><meta charset="utf-8"><title>tputd</title></head>
<body><p>Giao diện web chưa được đóng gói vào bản build này. Chạy <code>go generate ./internal/webui</code> trong
thư mục <code>sw/</code> rồi build lại tputd. API vẫn dùng được ở <code>/api/v1</code>.</p></body></html>
`
