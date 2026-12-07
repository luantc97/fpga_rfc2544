// Lệnh tputd là daemon của máy đo RFC 2544: lớp phần cứng (A5) + engine bài đo (A6) + REST API, WebSocket và web
// (A7, A8) trong một tiến trình (docs/02 §9).
//
//	tputd                                  chạy trên board (UIO, slow path, /etc/tputd, /var/lib/tputd)
//	tputd -sim -data /tmp/t -plain -listen 127.0.0.1:8080 -socket /tmp/t/tputd.sock
//	tputd -reset-admin-password            đặt lại mật khẩu admin (in ra console, phải đổi ở lần đăng nhập đầu)
//
// Chế độ -sim dùng phần cứng mô phỏng (sw/internal/sim, thời gian nhanh 1000 lần) với mô hình DUT chỉnh bằng cờ
// -sim-capacity-pct, -sim-buffer-frames, -sim-latency-ns; mọi phần còn lại (engine, API, lưu trữ) là mã thật.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
	"github.com/luantc97/fpga_rfc2544/sw/internal/apiclient"
	"github.com/luantc97/fpga_rfc2544/sw/internal/daemon"
	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/sim"
	"github.com/luantc97/fpga_rfc2544/sw/internal/slowpath"
	"github.com/luantc97/fpga_rfc2544/sw/internal/webui"
)

// version được đặt lúc build: -ldflags "-X main.version=1.0.0".
var version = "0.0.0-dev"

func main() {
	useSim := flag.Bool("sim", false, "chạy trên phần cứng mô phỏng (không cần board)")
	variant := flag.String("variant", "10g", "bản khi -sim: 10g | 40g")
	configPath := flag.String("config", "/etc/tputd/tputd.json", "file cấu hình bền vững (cổng, mode)")
	dataDir := flag.String("data", "/var/lib/tputd", "thư mục dữ liệu (kết quả, cấu hình đã lưu, tài khoản, TLS)")
	listen := flag.String("listen", "", "địa chỉ HTTPS (mặc định: theo network.json, eth0 + 127.0.0.1)")
	socket := flag.String("socket", apiclient.DefaultSocket, "socket Unix cho tputctl tại chỗ (rỗng = tắt)")
	plain := flag.Bool("plain", false, "HTTP thường thay vì HTTPS (chỉ để test, cookie không có cờ Secure)")
	debug := flag.Bool("debug", false, "bật /debug/* (đọc/ghi thanh ghi)")
	webdir := flag.String("webdir", "", "phục vụ web từ thư mục này thay cho bản nhúng (phát triển)")
	resetAdmin := flag.Bool("reset-admin-password", false, "đặt lại mật khẩu admin rồi thoát (SEC-11)")
	simCap := flag.Float64("sim-capacity-pct", 100, "-sim: DUT chuyển tối đa bao nhiêu % line rate")
	simBuf := flag.Float64("sim-buffer-frames", 1000, "-sim: bộ đệm DUT (khung)")
	simLat := flag.Float64("sim-latency-ns", 2000, "-sim: độ trễ nền DUT (ns)")
	simScale := flag.Float64("sim-time-scale", 1000, "-sim: thời gian mô phỏng nhanh gấp bao nhiêu lần")
	simReset := flag.Duration("sim-reset", 500*time.Millisecond, "-sim: bài reset tự reset DUT trong khoảng này khi xin người vận hành (0 = không)")
	simAck := flag.Bool("sim-auto-ack", false, "-sim: tự gửi reset_done sau khi tự reset DUT")
	flag.Parse()

	logger := log.New(os.Stderr, "tputd: ", log.LstdFlags)
	if *resetAdmin {
		if err := resetAdminPassword(*dataDir); err != nil {
			logger.Fatal(err)
		}
		return
	}

	o := daemon.Options{ConfigPath: *configPath, DataDir: *dataDir, SWVersion: version, Debug: *debug,
		InsecureCookie: *plain, Logger: logger}
	var closeHW func()
	if *useSim {
		dut := sim.DUT{CapacityPct: *simCap, BufferFrames: *simBuf, LatencyNs: *simLat, ForwardBroadcast: true}
		o.Sim = &daemon.SimOptions{
			Device: sim.Options{Variant: hw.Variant(*variant), TimeScale: *simScale,
				DUT: map[sim.Direction]sim.DUT{sim.P1toP2: dut, sim.P2toP1: dut}},
			ResetOnOperator: *simReset, AutoAck: *simAck,
		}
	} else {
		d, c, err := openHW(*configPath)
		if err != nil {
			logger.Fatal(err)
		}
		o.HW, closeHW = d, c
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		logger.Fatal(err)
	}

	netCfg, _ := (&api.FileNetwork{Path: filepath.Join(*dataDir, "network.json")}).Network(context.Background())
	var addrs []string
	if *listen != "" {
		addrs = []string{*listen}
	} else {
		var err error
		if addrs, err = api.ListenAddrs(netCfg.Interface, netCfg.HTTPSPort); err != nil {
			logger.Printf("%v; chỉ nghe trên 127.0.0.1", err)
			addrs, _ = api.ListenAddrs("", netCfg.HTTPSPort)
		}
	}
	if !*plain {
		var hosts []string
		for _, a := range addrs {
			h, _, _ := net.SplitHostPort(a)
			hosts = append(hosts, h)
		}
		tm, err := api.LoadOrCreateTLS(filepath.Join(*dataDir, "tls.crt"), filepath.Join(*dataDir, "tls.key"), hosts)
		if err != nil {
			logger.Fatal(err)
		}
		o.TLS = tm
	}
	audit, af, err := auth.OpenAuditFile(filepath.Join(*dataDir, "audit.log"))
	if err != nil {
		logger.Fatal(err)
	}
	defer af.Close()
	o.Audit = audit

	d, err := daemon.New(o)
	if err != nil {
		logger.Fatal(err)
	}
	if d.AdminPassword != "" {
		fmt.Fprintf(os.Stderr, "Tài khoản admin, mật khẩu ban đầu (phải đổi ở lần đăng nhập đầu): %s\n", d.AdminPassword)
	}
	srv := d.Server
	if *webdir != "" {
		var web fs.FS = webui.DirFS(*webdir)
		if srv, err = d.WithWeb(webui.Handler(web)); err != nil {
			logger.Fatal(err)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var ls []net.Listener
	for _, a := range addrs {
		l, err := net.Listen("tcp", a)
		if err != nil {
			logger.Fatal(err)
		}
		ls = append(ls, l)
	}
	if *socket != "" {
		ul, err := api.ListenUnix(*socket, os.Getuid())
		if err != nil {
			logger.Fatal(err)
		}
		go (&http.Server{Handler: srv.LocalHandler(), ReadHeaderTimeout: 10 * time.Second}).Serve(ul)
		defer os.Remove(*socket)
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	scheme := "http"
	if o.TLS != nil {
		hs.TLSConfig = o.TLS.TLSConfig()
		scheme = "https"
		if *listen == "" && netCfg.HTTPEnabled {
			startRedirect(logger, netCfg)
		}
	}
	mode := "phần cứng"
	if *useSim {
		mode = "MÔ PHỎNG"
	}
	for _, l := range ls {
		logger.Printf("%s · %s://%s/api/v1 · socket %s · dữ liệu %s", mode, scheme, l.Addr(), *socket, *dataDir)
	}
	serveErr := api.ServeAll(ctx, hs, ls, o.TLS != nil)
	cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = d.Close(cctx)
	if closeHW != nil {
		closeHW()
	}
	if serveErr != nil {
		logger.Fatal(serveErr)
	}
}

// openHW mở phần cứng thật: UIO, FIFO slow path, cấu hình cổng đã lưu. EEPROM module (ModuleIO) chưa nối vì còn chờ
// sơ đồ board (Q-04): mode tự chọn bằng cách thử link.
func openHW(configPath string) (*device.Device, func(), error) {
	u, err := hal.OpenUIO(hal.UIOConfig{})
	if err != nil {
		return nil, nil, err
	}
	io := map[hw.PortID]slowpath.FrameIO{}
	for _, p := range hw.Ports {
		b := hal.FIFOBlock(int(p))
		f := &slowpath.FIFO{R: u.Region(b), Wait: func(ctx context.Context) error { return u.WaitIRQ(ctx, b) }}
		f.Reset()
		io[p] = f
	}
	sp, err := slowpath.NewManager(slowpath.ManagerOptions{IO: io})
	if err != nil {
		u.Close()
		return nil, nil, err
	}
	st, err := daemon.LoadState(configPath)
	if err != nil {
		sp.Close()
		u.Close()
		return nil, nil, err
	}
	d, err := device.New(device.Options{HAL: u, SlowPath: sp, State: st})
	if err != nil {
		sp.Close()
		u.Close()
		return nil, nil, err
	}
	return d, func() { d.Close(); sp.Close(); u.Close() }, nil
}

// startRedirect mở cổng HTTP chỉ để chuyển hướng sang HTTPS (network.json: http_enabled).
func startRedirect(logger *log.Logger, n api.NetworkConfig) {
	addrs, err := api.ListenAddrs(n.Interface, n.HTTPPort)
	if err != nil {
		addrs, _ = api.ListenAddrs("", n.HTTPPort)
	}
	h := api.RedirectHandler(n.HTTPSPort)
	for _, a := range addrs {
		l, err := net.Listen("tcp", a)
		if err != nil {
			logger.Printf("cổng chuyển hướng HTTP %s: %v", a, err)
			continue
		}
		go (&http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}).Serve(l)
	}
}

func resetAdminPassword(dataDir string) error {
	users, _, err := auth.Open(filepath.Join(dataDir, "users.json"), 0)
	if err != nil {
		return err
	}
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return err
	}
	pw := base64.RawURLEncoding.EncodeToString(b[:])
	if err := users.ResetAdmin(pw); err != nil {
		return err
	}
	fmt.Printf("Mật khẩu admin mới (phải đổi ở lần đăng nhập đầu): %s\n", pw)
	fmt.Println("Khởi động lại tputd để các phiên đăng nhập cũ hết hiệu lực.")
	return nil
}
