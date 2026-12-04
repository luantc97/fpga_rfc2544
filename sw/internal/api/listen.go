package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"time"
)

// ListenAddrs trả các địa chỉ nghe cho cổng port: mọi địa chỉ IP của giao diện iface (thường "eth0") và 127.0.0.1
// (SEC-08: daemon chỉ nghe trên eth0 và loopback, không bao giờ trên cổng đo hay trong netns tp1/tp2).
// Không dùng địa chỉ wildcard (0.0.0.0, ::).
func ListenAddrs(iface string, port int) ([]string, error) {
	out := []string{net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}
	if iface == "" {
		return out, nil
	}
	ifi, err := net.InterfaceByName(iface)
	if err != nil {
		return nil, fmt.Errorf("giao diện quản trị %s: %w", iface, err)
	}
	addrs, err := ifi.Addrs()
	if err != nil {
		return nil, err
	}
	for _, a := range addrs {
		ipn, ok := a.(*net.IPNet)
		if !ok || ipn.IP.IsLoopback() && ipn.IP.Equal(net.IPv4(127, 0, 0, 1)) {
			continue
		}
		host := ipn.IP.String()
		if ipn.IP.IsLinkLocalUnicast() && ipn.IP.To4() == nil {
			host += "%" + iface
		}
		out = append(out, net.JoinHostPort(host, strconv.Itoa(port)))
	}
	return out, nil
}

// ListenUnix tạo socket Unix cho CLI tại chỗ (SEC-07): quyền 0600, chỉ chủ sở hữu (root) mở được. Mỗi kết nối được
// kiểm thêm UID của bên kia (SO_PEERCRED) phải là allowUID (thường 0); kết nối khác bị đóng ngay.
func ListenUnix(path string, allowUID int) (net.Listener, error) {
	if fi, err := os.Lstat(path); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("%s đã tồn tại và không phải socket", path)
		}
		_ = os.Remove(path)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return &peerCredListener{Listener: l, uid: allowUID}, nil
}

type peerCredListener struct {
	net.Listener
	uid int
}

func (l *peerCredListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uid, err := peerUID(c)
		if err == nil && uid == l.uid {
			return c, nil
		}
		c.Close()
	}
}

// errNoPeerCred báo hệ điều hành không hỗ trợ SO_PEERCRED.
var errNoPeerCred = errors.New("không đọc được UID của bên kết nối")

// ServeAll chạy srv trên mọi listener, dừng khi ctx hủy (tắt êm trong 5 s). Trả lỗi đầu tiên khác ErrServerClosed.
func ServeAll(ctx context.Context, srv *http.Server, ls []net.Listener, useTLS bool) error {
	errc := make(chan error, len(ls))
	for _, l := range ls {
		l := l
		go func() {
			var err error
			if useTLS {
				err = srv.ServeTLS(l, "", "")
			} else {
				err = srv.Serve(l)
			}
			if errors.Is(err, http.ErrServerClosed) {
				err = nil
			}
			errc <- err
		}()
	}
	select {
	case <-ctx.Done():
	case err := <-errc:
		if err != nil {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(sctx)
			return err
		}
	}
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
}
