package device

import (
	"fmt"
	"net"
	"net/netip"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
)

// State là phần cấu hình cổng daemon lưu bền (khối "ports" trong /etc/tputd/tputd.json, docs/02 §9).
// MAC next-hop không lưu: phải resolve/apply lại sau khi khởi động.
type State struct {
	Ports map[string]PortState `json:"ports"`
}

// PortState là cấu hình một cổng ở dạng lưu.
type PortState struct {
	MAC   string `json:"mac"`
	IPv4  string `json:"ipv4,omitempty"` // CIDR
	GW4   string `json:"gw4,omitempty"`
	IPv6  string `json:"ipv6,omitempty"`
	GW6   string `json:"gw6,omitempty"`
	TOS   uint8  `json:"tos,omitempty"`
	TTL   uint8  `json:"ttl,omitempty"`
	Speed string `json:"speed,omitempty"` // auto | 10g | 1g | 40g
}

func (s PortState) toConfig() (port.Config, error) {
	var c port.Config
	var err error
	if s.MAC != "" {
		if c.MAC, err = net.ParseMAC(s.MAC); err != nil {
			return c, err
		}
	}
	if s.IPv4 != "" {
		if c.IPv4, err = netip.ParsePrefix(s.IPv4); err != nil {
			return c, err
		}
	}
	if s.GW4 != "" {
		if c.GW4, err = netip.ParseAddr(s.GW4); err != nil {
			return c, err
		}
	}
	if s.IPv6 != "" {
		if c.IPv6, err = netip.ParsePrefix(s.IPv6); err != nil {
			return c, err
		}
	}
	if s.GW6 != "" {
		if c.GW6, err = netip.ParseAddr(s.GW6); err != nil {
			return c, err
		}
	}
	c.TOS, c.TTL = s.TOS, s.TTL
	return c, validateConfig(c)
}

func fromConfig(c port.Config, speed hw.SpeedSetting) PortState {
	s := PortState{TOS: c.TOS, TTL: c.TTL, Speed: string(speed)}
	if len(c.MAC) == 6 {
		s.MAC = c.MAC.String()
	}
	if c.IPv4.IsValid() {
		s.IPv4 = c.IPv4.String()
	}
	if c.GW4.IsValid() {
		s.GW4 = c.GW4.String()
	}
	if c.IPv6.IsValid() {
		s.IPv6 = c.IPv6.String()
	}
	if c.GW6.IsValid() {
		s.GW6 = c.GW6.String()
	}
	return s
}

// State trả cấu hình hiện tại để daemon lưu.
func (d *Device) State() State {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := State{Ports: map[string]PortState{}}
	for _, p := range hw.Ports {
		st.Ports[p.String()] = fromConfig(d.cfg[p], d.setting[p])
	}
	return st
}

// validateConfig kiểm một cấu hình cổng.
func validateConfig(c port.Config) error {
	if len(c.MAC) != 6 {
		return fmt.Errorf("mac: cần 6 byte")
	}
	if c.MAC[0]&1 == 1 {
		return fmt.Errorf("mac: không được là multicast")
	}
	if c.IPv4.IsValid() {
		if !c.IPv4.Addr().Is4() {
			return fmt.Errorf("ipv4: không phải IPv4")
		}
		if c.IPv4.Bits() < 8 || c.IPv4.Bits() > 30 {
			return fmt.Errorf("ipv4: prefix /%d ngoài /8…/30", c.IPv4.Bits())
		}
	}
	if c.GW4.IsValid() {
		if !c.GW4.Is4() || !c.IPv4.IsValid() || !c.IPv4.Masked().Contains(c.GW4) || c.GW4 == c.IPv4.Addr() {
			return fmt.Errorf("gw4: phải là IPv4 khác IP cổng, cùng subnet")
		}
	}
	if c.IPv6.IsValid() {
		a := c.IPv6.Addr()
		if !a.Is6() || a.Is4In6() || a.IsMulticast() || a.IsLinkLocalUnicast() {
			return fmt.Errorf("ipv6: cần địa chỉ unicast toàn cục / ULA")
		}
	}
	if c.GW6.IsValid() {
		if !c.GW6.Is6() || !c.IPv6.IsValid() || c.GW6 == c.IPv6.Addr() {
			return fmt.Errorf("gw6: phải là IPv6 khác IP cổng")
		}
		if !c.GW6.IsLinkLocalUnicast() && !c.IPv6.Masked().Contains(c.GW6) {
			return fmt.Errorf("gw6: phải cùng prefix hoặc là link-local")
		}
	}
	return nil
}
