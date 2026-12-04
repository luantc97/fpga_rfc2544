package sim

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

func sp(s string) *string { return &s }

func TestPortConfigValidation(t *testing.T) {
	s := newSys(t, Options{})
	ctx := context.Background()
	bad := []struct {
		u     device.PortUpdate
		field string
	}{
		{device.PortUpdate{MAC: sp("zz")}, "mac"},
		{device.PortUpdate{MAC: sp("01:00:5e:00:00:01")}, "mac"},
		{device.PortUpdate{IPv4: sp("10.0.1.10")}, "ipv4"},
		{device.PortUpdate{GW4: sp("10.9.9.9")}, "gw4"},
		{device.PortUpdate{IPv4: sp("10.0.2.10/16")}, "ipv4"}, // trùng p2
		{device.PortUpdate{IPv6: sp("fe80::1/64")}, "ipv6"},
	}
	for _, b := range bad {
		_, err := s.HW.SetPortConfig(ctx, hw.P1, b.u)
		var fe *device.FieldError
		if !errors.As(err, &fe) || fe.Field != b.field || !errors.Is(err, device.ErrInvalidConfig) {
			t.Errorf("%+v: %v", b.u, err)
		}
	}
	st, _ := s.HW.PortState(hw.P1)
	if !st.NextHopV4.Applied() {
		t.Fatal("lỗi cấu hình không được làm mất next-hop")
	}
	// đổi gateway → mất next-hop IPv4 (phải resolve/apply lại), IPv6 giữ nguyên
	if _, err := s.HW.SetPortConfig(ctx, hw.P1, device.PortUpdate{GW4: sp("10.0.1.254")}); err != nil {
		t.Fatal(err)
	}
	st, _ = s.HW.PortState(hw.P1)
	if st.NextHopV4.Applied() || !st.NextHopV6.Applied() {
		t.Errorf("v4 %v v6 %v", st.NextHopV4, st.NextHopV6)
	}
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: 1e9}
	if err := s.HW.PrepareTrial(spec); !errors.Is(err, hw.ErrNoNextHop) {
		t.Errorf("%v", err)
	}
	r, err := s.HW.Resolve(ctx, hw.P1, 4)
	if err != nil || r.Target != netip.MustParseAddr("10.0.1.254") {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := s.HW.Apply(hw.P1, 4, nil); err != nil {
		t.Fatal(err)
	}
	// MAC tay
	m, _ := net.ParseMAC("aa:bb:cc:00:00:01")
	nh, err := s.HW.Apply(hw.P1, 4, m)
	if err != nil || nh.Source != hw.NextHopManual {
		t.Fatal(err)
	}
	if v, _ := s.HW.ReadReg(regs.PortBaseP1 + regs.PDstMac + 4); v != 0xaabb {
		t.Errorf("DST_MAC_HI = %#x", v)
	}
	// State lưu được và nạp lại
	st2 := s.HW.State()
	if st2.Ports["p1"].GW4 != "10.0.1.254" || st2.Ports["p2"].IPv6 != "2001:db8:2::10/64" {
		t.Errorf("%+v", st2)
	}
	h2, err := device.New(device.Options{HAL: s.Dev, Clock: s.Dev.Clock(), State: &st2, NoMonitor: true})
	if err != nil {
		t.Fatal(err)
	}
	c, _ := h2.PortConfig(hw.P1)
	if c.GW4 != netip.MustParseAddr("10.0.1.254") {
		t.Errorf("%+v", c)
	}
	h2.Close()
	// ping, neighbors, counters, warnings
	pr, err := s.HW.Ping(ctx, hw.P1, netip.MustParseAddr("10.0.1.254"), 2)
	if err != nil || pr.Received != 2 {
		t.Errorf("%+v %v", pr, err)
	}
	if nb, _ := s.HW.Neighbors(hw.P1); len(nb) == 0 {
		t.Error("neighbors rỗng")
	}
	if _, err := s.HW.Counters(ctx, hw.P2); err != nil {
		t.Error(err)
	}
	if w := s.HW.Warnings(); len(w) != 0 {
		t.Errorf("warnings: %v", w)
	}
	s.Dev.SetCable(hw.P2, false)
	if w := s.HW.Warnings(); len(w) == 0 {
		t.Error("không cảnh báo link down")
	}
	if _, err := s.HW.Resolve(ctx, hw.P2, 4); !errors.Is(err, hw.ErrLinkDown) {
		t.Errorf("resolve khi link down: %v", err)
	}
}

func TestStartRejectedIPv6Small(t *testing.T) {
	s := newSys(t, Options{})
	// ghi thẳng thanh ghi: IPv6 với ip_size 50 → START bị REJECTED
	s.HW.WriteReg(regs.PortBaseP1+regs.PPortCtrl, 1|2|4)
	s.HW.WriteReg(regs.PortBaseP1+regs.PIpSize, 50)
	spec := hw.TrialSpec{IPVersion: 6, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: 1e9}
	_, err := s.HW.RunTrial(context.Background(), spec)
	if !errors.Is(err, hw.ErrRejected) {
		t.Errorf("%v", err)
	}
}
