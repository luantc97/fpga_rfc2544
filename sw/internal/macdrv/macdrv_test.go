package macdrv

import (
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

func TestLoopbackMTU(t *testing.T) {
	m := hal.NewMemRegion()
	d := New(hw.Variant10G, m, hw.P1)
	m.Set(PG292.Mode, 0x5)
	if err := d.SetLoopback(true); err != nil || m.Read32(PG292.Mode) != 0x80000005 || !d.Loopback() {
		t.Error("bật loopback phải giữ bit khác")
	}
	if err := d.Init(); err != nil || m.Read32(PG292.Mode) != 5 || m.Read32(PG292.RxMTU) != uint32(MaxFrame)<<16|64 {
		t.Errorf("Init: mode %#x mtu %#x", m.Read32(PG292.Mode), m.Read32(PG292.RxMTU))
	}
	if New(hw.Variant40G, nil, hw.P2).SetLoopback(true) == nil {
		t.Error("không có bus phải lỗi")
	}
	if For(hw.Variant40G).Name != "pg211" {
		t.Error("For")
	}
}
