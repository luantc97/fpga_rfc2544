package portmode

import (
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

func TestSFF8472(t *testing.T) {
	b := BuildSFF8472("ACME", "SFP-10G-SR", "S123", hw.Speed10G)
	m, ok := ParseSFF8472(b)
	if !ok || m.Vendor != "ACME" || m.Part != "SFP-10G-SR" || m.Serial != "S123" || !m.Eth10G || m.NominalMbps != 10300 {
		t.Fatalf("%+v", m)
	}
	if s, ok := SpeedFromModule(m); !ok || s != hw.Speed10G {
		t.Error(s)
	}
	m, _ = ParseSFF8472(BuildSFF8472("ACME", "SFP-1G-T", "T1", hw.Speed1G))
	if s, ok := SpeedFromModule(m); !ok || s != hw.Speed1G {
		t.Errorf("1G: %v %+v", s, m)
	}
	if _, ok := ParseSFF8472(make([]byte, 96)); ok {
		t.Error("byte 0 = 0 phải từ chối")
	}
	if _, ok := SpeedFromModule(ModuleData{Identifier: 3}); ok {
		t.Error("không có mã chuẩn phải không quyết định")
	}
	q, ok := ParseSFF8636(BuildSFF8636("ACME", "QSFP-40G-SR4", "Q1"))
	if !ok || !q.Eth40G || q.Part != "QSFP-40G-SR4" {
		t.Errorf("%+v", q)
	}
}
