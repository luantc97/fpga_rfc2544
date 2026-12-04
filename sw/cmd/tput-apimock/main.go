// Lệnh tput-apimock chạy REST API + WebSocket thật (gói api) trên engine và thiết bị GIẢ (gói apitest), để phát triển
// và test web (A8) hay CLI khi chưa có tputd -sim. Không dùng trên thiết bị.
//
//	go run ./cmd/tput-apimock -listen 127.0.0.1:8443 -auto 500ms -webdir ../web
//
// Mặc định HTTPS với chứng chỉ tự ký trong -dir; -plain chạy HTTP thường (cookie không có cờ Secure) cho trình duyệt
// tự động. In mật khẩu admin ban đầu ra stderr (phải đổi ở lần đăng nhập đầu). Socket Unix ở <dir>/tputd.sock cho
// tputctl --socket.
package main

import (
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/apitest"
	"github.com/luantc97/fpga_rfc2544/sw/internal/webui"
)

func main() {
	listen := flag.String("listen", "127.0.0.1:8443", "địa chỉ nghe")
	dir := flag.String("dir", "", "thư mục trạng thái (mặc định: thư mục tạm mới)")
	plain := flag.Bool("plain", false, "HTTP thường thay vì HTTPS (chỉ để test)")
	auto := flag.Duration("auto", 500*time.Millisecond, "nhịp phát sự kiện của bài đo giả (0 = chỉ chạy khi gọi Step)")
	webdir := flag.String("webdir", "", "phục vụ web từ thư mục này thay cho bản nhúng")
	adminPW := flag.String("admin-password", "", "đặt mật khẩu admin (vẫn phải đổi ở lần đăng nhập đầu)")
	debug := flag.Bool("debug", false, "bật /debug/*")
	flag.Parse()

	if *dir == "" {
		d, err := os.MkdirTemp("", "tput-apimock-")
		if err != nil {
			log.Fatal(err)
		}
		*dir = d
	}
	var tm *api.TLSManager
	if !*plain {
		var err error
		host, _, _ := net.SplitHostPort(*listen)
		tm, err = api.LoadOrCreateTLS(filepath.Join(*dir, "tls.crt"), filepath.Join(*dir, "tls.key"), []string{host})
		if err != nil {
			log.Fatal(err)
		}
	}
	env, err := apitest.NewEnv(*dir, apitest.Options{Debug: *debug, InsecureCookie: *plain, TLS: tm})
	if err != nil {
		log.Fatal(err)
	}
	env.Engine.Auto = *auto
	apitest.NoV6 = false
	if *adminPW != "" {
		if err := env.Users.ResetAdmin(*adminPW); err != nil {
			log.Fatal(err)
		}
		env.AdminPassword = *adminPW
	}
	if env.AdminPassword != "" {
		fmt.Fprintf(os.Stderr, "Tài khoản admin, mật khẩu ban đầu: %s\n", env.AdminPassword)
	}
	srv := env.Server
	if *webdir != "" {
		var web fs.FS = webui.DirFS(*webdir)
		env2, err := apitest.NewEnvWith(env, webui.Handler(web))
		if err != nil {
			log.Fatal(err)
		}
		srv = env2
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	l, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatal(err)
	}
	sock := filepath.Join(*dir, "tputd.sock")
	ul, err := api.ListenUnix(sock, os.Getuid())
	if err != nil {
		log.Fatal(err)
	}
	go (&http.Server{Handler: srv.LocalHandler()}).Serve(ul)
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	scheme := "http"
	if tm != nil {
		hs.TLSConfig = tm.TLSConfig()
		scheme = "https"
		fmt.Fprintf(os.Stderr, "Dấu vân tay chứng chỉ: %s\n", tm.Info().SHA256)
	}
	fmt.Fprintf(os.Stderr, "API giả: %s://%s/api/v1 · socket: %s · thư mục: %s\n", scheme, l.Addr(), sock, *dir)
	if err := api.ServeAll(ctx, hs, []net.Listener{l}, tm != nil); err != nil {
		log.Fatal(err)
	}
}
