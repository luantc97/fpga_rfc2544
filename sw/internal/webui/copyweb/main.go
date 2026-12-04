// Lệnh copyweb chép cây tài nguyên web vào thư mục dist của gói webui (dùng qua go generate).
package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "dùng: copyweb <web-src> <dist>")
		os.Exit(2)
	}
	src, dst := os.Args[1], os.Args[2]
	if _, err := os.Stat(src); err != nil {
		fmt.Fprintf(os.Stderr, "copyweb: không có %s, giữ bản giữ chỗ\n", src)
		return
	}
	old, _ := os.ReadDir(dst)
	for _, e := range old {
		if e.Name() != ".keep" {
			if err := os.RemoveAll(filepath.Join(dst, e.Name())); err != nil {
				fail(err)
			}
		}
	}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if strings.HasPrefix(d.Name(), ".") && rel != "." {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		// Bỏ mã test và cấu hình build của web, chỉ nhúng tài nguyên chạy.
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == "tests" || d.Name() == "test") {
			return filepath.SkipDir
		}
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		o, err := os.Create(out)
		if err != nil {
			return err
		}
		if _, err := io.Copy(o, in); err != nil {
			o.Close()
			return err
		}
		return o.Close()
	})
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "copyweb:", err)
	os.Exit(1)
}
