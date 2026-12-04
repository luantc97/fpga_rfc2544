package device

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
	"github.com/luantc97/fpga_rfc2544/sw/internal/slowpath"
)

// Các thao tác quản trị cổng cho API (docs/06 §4: /ports...). Tên và nghĩa khớp api.Device của A7 để lớp nối mỏng.

// ErrInvalidConfig bọc lỗi giá trị cấu hình cổng (API trả 400 kèm trường).
var ErrInvalidConfig = errors.New("device: invalid port config")

// FieldError là lỗi gắn với một trường của PUT /ports/{p}.
type FieldError struct {
	Field string
	Err   error
}

func (e *FieldError) Error() string { return e.Field + ": " + e.Err.Error() }
func (e *FieldError) Unwrap() error { return ErrInvalidConfig }

// PortUpdate là thay đổi cấu hình cổng; trường nil = giữ nguyên, chuỗi rỗng = xóa (trừ MAC).
type PortUpdate struct {
	MAC, IPv4, GW4, IPv6, GW6 *string
}

// PortConfig trả cấu hình hiện tại của cổng.
func (d *Device) PortConfig(p hw.PortID) (port.Config, error) {
	if err := validPort(p); err != nil {
		return port.Config{}, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cfg[p], nil
}

// SetPortConfig áp dụng u cho cổng p: kiểm giá trị, ghi thanh ghi, cấu hình slow path. Đổi MAC, IP hay gateway làm
// mất MAC next-hop đã apply của phiên bản IP bị ảnh hưởng (phải resolve/apply lại). ErrBusy nếu đang đo.
func (d *Device) SetPortConfig(ctx context.Context, p hw.PortID, u PortUpdate) (port.Config, error) {
	if err := validPort(p); err != nil {
		return port.Config{}, err
	}
	if err := d.beginOp("port_config", true); err != nil {
		return port.Config{}, err
	}
	defer d.endOp()
	d.mu.Lock()
	old := d.cfg[p]
	d.mu.Unlock()
	c := old
	fe := func(f string, err error) error { return &FieldError{Field: f, Err: err} }
	if u.MAC != nil {
		m, err := net.ParseMAC(*u.MAC)
		if err != nil || len(m) != 6 {
			return old, fe("mac", fmt.Errorf("MAC không hợp lệ %q", *u.MAC))
		}
		c.MAC = m
	}
	parsePfx := func(f string, s *string, dst *netip.Prefix) error {
		if s == nil {
			return nil
		}
		if *s == "" {
			*dst = netip.Prefix{}
			return nil
		}
		v, err := netip.ParsePrefix(*s)
		if err != nil {
			return fe(f, fmt.Errorf("cần dạng địa chỉ/prefix: %v", err))
		}
		*dst = v
		return nil
	}
	parseAddr := func(f string, s *string, dst *netip.Addr) error {
		if s == nil {
			return nil
		}
		if *s == "" {
			*dst = netip.Addr{}
			return nil
		}
		v, err := netip.ParseAddr(*s)
		if err != nil {
			return fe(f, err)
		}
		*dst = v
		return nil
	}
	for _, err := range []error{parsePfx("ipv4", u.IPv4, &c.IPv4), parseAddr("gw4", u.GW4, &c.GW4),
		parsePfx("ipv6", u.IPv6, &c.IPv6), parseAddr("gw6", u.GW6, &c.GW6)} {
		if err != nil {
			return old, err
		}
	}
	if err := validateConfig(c); err != nil {
		return old, fe(fieldOf(err.Error()), err)
	}
	d.mu.Lock()
	peer := d.cfg[other(p)]
	if c.IPv4.IsValid() && peer.IPv4.IsValid() && c.IPv4.Addr() == peer.IPv4.Addr() {
		d.mu.Unlock()
		return old, fe("ipv4", errors.New("trùng IPv4 của cổng kia"))
	}
	if c.IPv6.IsValid() && peer.IPv6.IsValid() && c.IPv6.Addr() == peer.IPv6.Addr() {
		d.mu.Unlock()
		return old, fe("ipv6", errors.New("trùng IPv6 của cổng kia"))
	}
	macChanged := old.MAC.String() != c.MAC.String()
	if macChanged || old.IPv4 != c.IPv4 || old.GW4 != c.GW4 {
		delete(d.nh[p], 4)
		delete(d.resolved[p], 4)
	}
	if macChanged || old.IPv6 != c.IPv6 || old.GW6 != c.GW6 {
		delete(d.nh[p], 6)
		delete(d.resolved[p], 6)
	}
	// cổng kia dùng IP cổng này làm next-hop khi không có gateway
	if old.IPv4 != c.IPv4 && !peer.GW4.IsValid() {
		delete(d.nh[other(p)], 4)
	}
	if old.IPv6 != c.IPv6 && !peer.GW6.IsValid() {
		delete(d.nh[other(p)], 6)
	}
	d.cfg[p] = c
	d.mu.Unlock()
	d.writeStatic()
	if d.sp != nil {
		if err := d.sp.Configure(p, c, peer); err != nil {
			return c, fmt.Errorf("slow path: %w", err)
		}
		if err := d.sp.Configure(other(p), peer, c); err != nil {
			return c, fmt.Errorf("slow path: %w", err)
		}
	}
	return c, nil
}

func fieldOf(msg string) string {
	for i, ch := range msg {
		if ch == ':' {
			return msg[:i]
		}
	}
	return ""
}

// Resolve tìm MAC next-hop (gateway, hoặc IP cổng kia) qua kernel trong netns của cổng.
func (d *Device) Resolve(ctx context.Context, p hw.PortID, ipVersion int) (slowpath.ResolveResult, error) {
	if err := validPort(p); err != nil {
		return slowpath.ResolveResult{}, err
	}
	if ipVersion != 4 && ipVersion != 6 {
		return slowpath.ResolveResult{}, fmt.Errorf("%w: ip_version %d", ErrInvalidConfig, ipVersion)
	}
	if d.sp == nil {
		return slowpath.ResolveResult{}, fmt.Errorf("%w: không có slow path", hw.ErrUnsupported)
	}
	if !port.ReadStatus(port.Regs(d.top, int(p))).LinkUp {
		return slowpath.ResolveResult{}, fmt.Errorf("%w: %s", hw.ErrLinkDown, p)
	}
	r, err := d.sp.Resolve(ctx, p, ipVersion)
	if err != nil {
		return r, err
	}
	d.mu.Lock()
	d.resolved[p][ipVersion] = r
	d.mu.Unlock()
	return r, nil
}

// Apply ghi MAC next-hop xuống phần cứng: mac nil = dùng kết quả resolve gần nhất. ErrBusy khi đang đo.
func (d *Device) Apply(p hw.PortID, ipVersion int, mac net.HardwareAddr) (hw.NextHop, error) {
	if err := validPort(p); err != nil {
		return hw.NextHop{}, err
	}
	if ipVersion != 4 && ipVersion != 6 {
		return hw.NextHop{}, fmt.Errorf("%w: ip_version %d", ErrInvalidConfig, ipVersion)
	}
	if err := d.beginOp("apply", true); err != nil {
		return hw.NextHop{}, err
	}
	defer d.endOp()
	src := hw.NextHopManual
	d.mu.Lock()
	if mac == nil {
		r, ok := d.resolved[p][ipVersion]
		if !ok {
			d.mu.Unlock()
			return hw.NextHop{}, fmt.Errorf("%w: %s IPv%d chưa resolve", slowpath.ErrUnresolved, p, ipVersion)
		}
		mac, src = r.MAC, hw.NextHopResolved
	}
	if len(mac) != 6 || mac[0]&1 == 1 {
		d.mu.Unlock()
		return hw.NextHop{}, &FieldError{Field: "mac", Err: fmt.Errorf("MAC next-hop không hợp lệ %q", mac)}
	}
	nh := hw.NextHop{MAC: append(net.HardwareAddr(nil), mac...), Source: src, AppliedAt: time.Now()}
	d.nh[p][ipVersion] = nh
	d.mu.Unlock()
	d.regMu.Lock()
	port.WriteDstMAC(port.Regs(d.top, int(p)), nh.MAC)
	d.regMu.Unlock()
	return nh, nil
}

// Ping từ netns của cổng.
func (d *Device) Ping(ctx context.Context, p hw.PortID, addr netip.Addr, count int) (slowpath.PingResult, error) {
	if err := validPort(p); err != nil {
		return slowpath.PingResult{}, err
	}
	if d.sp == nil {
		return slowpath.PingResult{}, fmt.Errorf("%w: không có slow path", hw.ErrUnsupported)
	}
	if count <= 0 {
		count = 3
	}
	if count > 100 {
		count = 100
	}
	return d.sp.Ping(ctx, p, addr, count)
}

// Neighbors là bảng neighbor của netns cổng.
func (d *Device) Neighbors(p hw.PortID) ([]slowpath.Neighbor, error) {
	if err := validPort(p); err != nil {
		return nil, err
	}
	if d.sp == nil {
		return nil, fmt.Errorf("%w: không có slow path", hw.ErrUnsupported)
	}
	return d.sp.Neighbors(p)
}

// Counters chụp snapshot ngay và trả bộ đếm của cổng (chẩn đoán). Trong lúc trial chạy vẫn đọc được.
func (d *Device) Counters(ctx context.Context, p hw.PortID) (hw.PortCounters, error) {
	if err := validPort(p); err != nil {
		return hw.PortCounters{}, err
	}
	m, err := d.snapshotAll(ctx)
	if err != nil {
		return hw.PortCounters{}, err
	}
	return m[p], nil
}

// Warnings là cảnh báo hiện hành: link down, clock lệch, mode hai cổng khác nhau, chưa apply next-hop.
func (d *Device) Warnings() []string {
	var w []string
	st := map[hw.PortID]port.Status{}
	for _, p := range hw.Ports {
		s := port.ReadStatus(port.Regs(d.top, int(p)))
		st[p] = s
		if !s.LinkUp {
			w = append(w, fmt.Sprintf("%s: link down", p))
		}
		if s.TxClkMeasHz == 0 {
			w = append(w, fmt.Sprintf("%s: không có clock cổng", p))
		} else if !port.ClockOK(s.TxClkMeasHz, s.PortClkHz, 200) || !port.ClockOK(s.RxClkMeasHz, s.PortClkHz, 200) {
			w = append(w, fmt.Sprintf("%s: clock cổng lệch quá 200 ppm (danh định %d, TX %d, RX %d Hz)", p,
				s.PortClkHz, s.TxClkMeasHz, s.RxClkMeasHz))
		}
		if s.ModInfoValid && !s.ModPresent {
			w = append(w, fmt.Sprintf("%s: không có module quang", p))
		}
	}
	if st[hw.P1].LineRateMbps != st[hw.P2].LineRateMbps {
		w = append(w, fmt.Sprintf("hai cổng khác tốc độ (%d / %d Mb/s)", st[hw.P1].LineRateMbps, st[hw.P2].LineRateMbps))
	}
	d.mu.Lock()
	for _, p := range hw.Ports {
		for _, v := range []int{4, 6} {
			hasIP := (v == 4 && d.cfg[p].IPv4.IsValid()) || (v == 6 && d.cfg[p].IPv6.IsValid())
			if hasIP && !d.nh[p][v].Applied() {
				w = append(w, fmt.Sprintf("%s: chưa apply MAC next-hop IPv%d", p, v))
			}
		}
	}
	d.mu.Unlock()
	return w
}

// ReadReg đọc thanh ghi tp_regs (chỉ chế độ debug).
func (d *Device) ReadReg(off uint32) (uint32, error) {
	if off%4 != 0 || off >= 0x10000 {
		return 0, fmt.Errorf("%w: offset %#x", ErrInvalidConfig, off)
	}
	return d.top.Read32(off), nil
}

// WriteReg ghi thanh ghi tp_regs (chỉ chế độ debug; từ chối khi bận).
func (d *Device) WriteReg(off, v uint32) error {
	if off%4 != 0 || off >= 0x10000 {
		return fmt.Errorf("%w: offset %#x", ErrInvalidConfig, off)
	}
	if d.Busy() {
		return hw.ErrBusy
	}
	d.top.Write32(off, v)
	return nil
}

// HAL trả HAL bên dưới (cho cầu nối mô phỏng / công cụ).
func (d *Device) HAL() hal.HAL { return d.hal }
