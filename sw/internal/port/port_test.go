package port

import (
	"net"
	"net/netip"
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

func TestInc(t *testing.T) {
	cases := []struct {
		rate      float64
		mbps, clk uint32
		want      uint64
	}{
		{100, 10000, 156_250_000, 8 << 32},
		{100, 40000, 156_250_000, 32 << 32},
		{50, 10000, 156_250_000, 4 << 32},
		{100, 1000, 125_000_000, 1 << 32},
		// giá trị từ model/tx.py rate_to_inc (bản tham chiếu Python)
		{33.333, 10000, 156_250_000, 11453131590},
		{0.001, 10000, 156_250_000, 343597},
		{99.999, 40000, 156_250_000, 137437579082},
		{1, 1000, 125_000_000, 42949673},
	}
	for _, c := range cases {
		got, err := Inc(c.rate, c.mbps, c.clk)
		if err != nil || got != c.want {
			t.Errorf("Inc(%v, %d, %d) = %d, %v; muốn %d", c.rate, c.mbps, c.clk, got, err, c.want)
		}
	}
	if _, err := Inc(101, 10000, 156_250_000); err == nil {
		t.Error("101 % phải lỗi")
	}
	if _, err := Inc(10, 10000, 0); err == nil {
		t.Error("clock 0 phải lỗi")
	}
	i, f := IncRegs(8<<32 | 5)
	if i != 8 || f != 5 {
		t.Error("IncRegs")
	}
}

// Vector chuẩn V4-64-A (docs/03 §6): checksum header 0x239a.
func TestIPv4HdrCsumGolden(t *testing.T) {
	c := IPv4HdrCsum(64, 0, 64, netip.MustParseAddr("10.0.1.10"), netip.MustParseAddr("10.0.2.10"))
	if c != 0x239a {
		t.Errorf("csum = %#x, muốn 0x239a", c)
	}
	h := IPv4Header(64, 0, 64, netip.MustParseAddr("10.0.1.10"), netip.MustParseAddr("10.0.2.10"))
	want := []byte{0x45, 0, 0, 0x40, 0, 0, 0x40, 0, 0x40, 0x11, 0x23, 0x9a, 10, 0, 1, 10, 10, 0, 2, 10}
	if string(h) != string(want) {
		t.Errorf("header = % x", h)
	}
}

func TestMACAndMulticast(t *testing.T) {
	m, _ := net.ParseMAC("02:00:00:00:00:01")
	if v := MACToU64(m); v != 0x020000000001 {
		t.Errorf("%#x", v)
	}
	if U64ToMAC(0x020000000001).String() != m.String() {
		t.Error("U64ToMAC")
	}
	if s := SolicitedNodeMAC(netip.MustParseAddr("2001:db8::1:2:3")).String(); s != "33:33:ff:02:00:03" {
		t.Error(s)
	}
	if ll := LinkLocal(m).String(); ll != "fe80::ff:fe00:1" {
		t.Error(ll)
	}
	r := hal.NewMemRegion()
	c := Config{MAC: m, IPv4: netip.MustParsePrefix("10.0.1.10/24"), IPv6: netip.MustParsePrefix("2001:db8:1::10/64")}
	peer := Config{IPv4: netip.MustParsePrefix("10.0.2.10/24"), IPv6: netip.MustParsePrefix("2001:db8:2::10/64")}
	WriteStatic(r, c, peer)
	if hal.Read64(r, regs.PSrcMac) != 0x020000000001 || r.Read32(regs.PIpv4Src) != 0x0a00010a || r.Read32(regs.PIpv4Dst) != 0x0a00020a {
		t.Error("SRC_MAC / IPV4")
	}
	if r.Read32(regs.PIpv6SrcBase) != 0x20010db8 || r.Read32(regs.PIpv6SrcBase+12) != 0x10 || r.Read32(regs.PIpv6DstBase+4) != 0x00020000 {
		t.Error("IPV6 word order")
	}
	if r.Read32(regs.PTosTtl) != 64 || r.Read32(regs.PUdpPorts) != 50001<<16|50000 || r.Read32(regs.PMcastEn) != 0xF {
		t.Errorf("TOS_TTL %d UDP %#x MCAST_EN %#x", r.Read32(regs.PTosTtl), r.Read32(regs.PUdpPorts), r.Read32(regs.PMcastEn))
	}
	SetCtrl(r, true, 6)
	SetDPReset(r, true)
	if v := r.Read32(regs.PPortCtrl); v != 0b1111 {
		t.Errorf("PORT_CTRL = %#b", v)
	}
	SetCtrl(r, false, 4) // giữ DP_RESET
	if v := r.Read32(regs.PPortCtrl); v != 0b1100 {
		t.Errorf("PORT_CTRL = %#b", v)
	}
}

func TestClockOK(t *testing.T) {
	if !ClockOK(156_250_100, 156_250_000, 200) || ClockOK(156_300_000, 156_250_000, 200) || ClockOK(0, 1, 200) {
		t.Error("ClockOK")
	}
}
