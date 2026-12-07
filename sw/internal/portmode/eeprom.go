package portmode

import (
	"strings"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

// ModuleIO đọc EEPROM module quang qua I2C (địa chỉ 7 bit 0x50 = A0h). Cài đặt theo board (Q-04): i2c-dev của PS,
// AXI IIC trong PL, hoặc không có (NoModuleIO).
type ModuleIO interface {
	ReadEEPROM(p hw.PortID, devAddr uint8, off, n int) ([]byte, error)
}

// NoModuleIO là ModuleIO khi board không nối I2C module.
type NoModuleIO struct{}

func (NoModuleIO) ReadEEPROM(hw.PortID, uint8, int, int) ([]byte, error) { return nil, errNoI2C }

// EEPROMAddr là địa chỉ 7 bit của trang A0h.
const EEPROMAddr = 0x50

// ModuleData là thông tin giải mã từ EEPROM (SFF-8472 cho SFP/SFP+, SFF-8636 cho QSFP).
type ModuleData struct {
	Identifier  byte // 0x03 SFP/SFP+, 0x0D QSFP+, 0x11 QSFP28
	Vendor      string
	Part        string
	Serial      string
	NominalMbps int  // byte 12 (SFP) × 100 MBd; 0 = không rõ
	Eth10G      bool // byte 3 bit 4–7: 10GBASE-SR/LR/LRM/ER
	Eth1G       bool // byte 6 bit 0–3: 1000BASE-SX/LX/CX/T
	Eth40G      bool // QSFP byte 131 bit 0–3
}

func ascii(b []byte) string { return strings.TrimSpace(strings.Trim(string(b), "\x00")) }

// ParseSFF8472 giải mã 96 byte đầu trang A0h của SFP/SFP+.
func ParseSFF8472(b []byte) (ModuleData, bool) {
	if len(b) < 84 || b[0] != 0x03 {
		return ModuleData{}, false
	}
	m := ModuleData{
		Identifier:  b[0],
		Vendor:      ascii(b[20:36]),
		Part:        ascii(b[40:56]),
		Serial:      ascii(b[68:84]),
		NominalMbps: int(b[12]) * 100,
		Eth10G:      b[3]&0xF0 != 0,
		Eth1G:       b[6]&0x0F != 0,
	}
	return m, true
}

// ParseSFF8636 giải mã trang 0 (256 byte, phần trên 128…255) của QSFP+.
func ParseSFF8636(b []byte) (ModuleData, bool) {
	if len(b) < 212 || (b[0] != 0x0D && b[0] != 0x11 && b[0] != 0x0C) {
		return ModuleData{}, false
	}
	return ModuleData{
		Identifier: b[0],
		Vendor:     ascii(b[148:164]),
		Part:       ascii(b[168:184]),
		Serial:     ascii(b[196:212]),
		Eth40G:     b[131]&0x0F != 0,
	}, true
}

// SpeedFromModule chọn mode cho bản 10G theo EEPROM (ADR-005). ok = false khi không quyết định được.
func SpeedFromModule(m ModuleData) (hw.Speed, bool) {
	switch {
	case m.Eth10G || m.NominalMbps >= 9900:
		return hw.Speed10G, true
	case m.Eth1G || (m.NominalMbps >= 1000 && m.NominalMbps <= 2600):
		return hw.Speed1G, true
	}
	return "", false
}

// BuildSFF8472 dựng nội dung EEPROM SFP (cho mô phỏng và test).
func BuildSFF8472(vendor, part, serial string, s hw.Speed) []byte {
	b := make([]byte, 96)
	b[0] = 0x03
	b[2] = 0x07 // LC
	switch s {
	case hw.Speed10G:
		b[3] = 0x10 // 10GBASE-SR
		b[12] = 103
	case hw.Speed1G:
		b[6] = 0x08 // 1000BASE-T
		b[12] = 13
	}
	pad := func(dst []byte, v string) {
		for i := range dst {
			dst[i] = ' '
		}
		copy(dst, v)
	}
	pad(b[20:36], vendor)
	pad(b[40:56], part)
	pad(b[68:84], serial)
	return b
}

// BuildSFF8636 dựng trang 0 QSFP+ 40G.
func BuildSFF8636(vendor, part, serial string) []byte {
	b := make([]byte, 256)
	b[0] = 0x0D
	b[128] = 0x0D
	b[131] = 0x04 // 40GBASE-SR4
	pad := func(dst []byte, v string) {
		for i := range dst {
			dst[i] = ' '
		}
		copy(dst, v)
	}
	pad(b[148:164], vendor)
	pad(b[168:184], part)
	pad(b[196:212], serial)
	return b
}
