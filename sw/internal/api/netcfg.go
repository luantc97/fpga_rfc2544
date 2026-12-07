package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"sync"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
)

// DefaultNetwork là cấu hình mạng quản trị mặc định.
var DefaultNetwork = NetworkConfig{Interface: "eth0", DHCP: true, HTTPSPort: 443, HTTPPort: 80, HTTPEnabled: true}

// FileNetwork lưu cấu hình mạng quản trị trong một file JSON. Cổng nghe và bật/tắt HTTP có hiệu lực khi daemon khởi
// động lại. Apply (có thể nil) được gọi để áp địa chỉ eth0 ngay (ví dụ qua netlink); lỗi của nó làm PUT thất bại và
// không lưu.
type FileNetwork struct {
	Path  string
	Apply func(ctx context.Context, cfg NetworkConfig) error
	mu    sync.Mutex
}

// Network đọc cấu hình (DefaultNetwork nếu chưa có file).
func (f *FileNetwork) Network(ctx context.Context) (NetworkConfig, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.load()
}

func (f *FileNetwork) load() (NetworkConfig, error) {
	b, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultNetwork, nil
	}
	if err != nil {
		return NetworkConfig{}, err
	}
	n := DefaultNetwork
	if err := json.Unmarshal(b, &n); err != nil {
		return NetworkConfig{}, err
	}
	return n, nil
}

// SetNetwork kiểm, áp dụng (nếu có Apply) và lưu.
func (f *FileNetwork) SetNetwork(ctx context.Context, n NetworkConfig) (NetworkConfig, error) {
	var fe []FieldError
	if n.Interface == "" {
		n.Interface = DefaultNetwork.Interface
	}
	if !n.DHCP {
		if _, _, err := net.ParseCIDR(n.Address); err != nil {
			fe = append(fe, FieldError{Path: "/address", Message: "dạng CIDR, ví dụ 192.168.1.50/24 (hoặc bật dhcp)"})
		}
		if n.Gateway != "" && net.ParseIP(n.Gateway) == nil {
			fe = append(fe, FieldError{Path: "/gateway", Message: "địa chỉ IP"})
		}
	}
	if len(fe) > 0 {
		return NetworkConfig{}, &ValidationError{Fields: fe}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Apply != nil {
		if err := f.Apply(ctx, n); err != nil {
			return NetworkConfig{}, err
		}
	}
	b, _ := json.MarshalIndent(n, "", "  ")
	if err := auth.WriteFileAtomic(f.Path, b, 0o644); err != nil {
		return NetworkConfig{}, err
	}
	return n, nil
}
