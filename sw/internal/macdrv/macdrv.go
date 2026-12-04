// Package macdrv là driver phần mềm cho IP Ethernet của từng bản (docs/02 §7, §9): loopback PMA near-end, MTU RX,
// trạng thái. PG292 (bản 10G) và PG211 (bản 40G) dùng cùng kiểu bản đồ thanh ghi AXI-Lite.
//
// CẦN KIỂM: offset dưới đây lấy theo ghi chú dự án cũ (docs/04 §4: MODE_REG 0x0008 bit 31 = loopback,
// CONFIGURATION_RX_MTU 0x0018) và bản đồ chung của họ IP này; agent chưa có PG292/PG211 bản trong Vivado của chủ dự
// án để đối chiếu (Q-01, Q-03, Q-17). Đổi offset chỉ cần sửa bảng Regs.
//
// Đổi tốc độ 1G/10G của PG292 (Q-01) chưa rõ cơ chế; hiện chỉ qua PORT_SPEED_REQ (adapter trong PL). Khi có câu trả
// lời, phần ghi thanh ghi IP (nếu cần) thêm vào SetSpeed.
package macdrv

import (
	"fmt"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

// Regs là offset thanh ghi của IP.
type Regs struct {
	Name          string
	Mode          uint32 // MODE_REG
	LoopbackBit   uint32 // bit near-end PMA loopback trong MODE_REG
	RxMTU         uint32 // CONFIGURATION_RX_MTU: [14:0] min, [30:16] max (độ dài khung gồm FCS)
	StatRxStatus  uint32 // STAT_RX_STATUS: bit 0 = rx status (link)
	StatRxBlkLock uint32 // STAT_RX_BLOCK_LOCK
}

// PG292 là 1G/10G/25G Switching Ethernet Subsystem.
var PG292 = Regs{Name: "pg292", Mode: 0x0008, LoopbackBit: 31, RxMTU: 0x0018, StatRxStatus: 0x0404, StatRxBlkLock: 0x040C}

// PG211 là 40G/50G Ethernet Subsystem.
var PG211 = Regs{Name: "pg211", Mode: 0x0008, LoopbackBit: 31, RxMTU: 0x0018, StatRxStatus: 0x0404, StatRxBlkLock: 0x040C}

// For trả bảng thanh ghi cho bản.
func For(v hw.Variant) Regs {
	if v == hw.Variant40G {
		return PG211
	}
	return PG292
}

// Driver điều khiển IP của một cổng.
type Driver struct {
	R    Regs
	Bus  hal.Region // nil = build không có AXI-Lite của IP: mọi thao tác báo lỗi
	Port hw.PortID
}

// New tạo driver; bus có thể nil.
func New(v hw.Variant, bus hal.Region, p hw.PortID) *Driver {
	return &Driver{R: For(v), Bus: bus, Port: p}
}

func (d *Driver) check() error {
	if d.Bus == nil {
		return fmt.Errorf("macdrv %s %s: không có AXI-Lite của IP", d.R.Name, d.Port)
	}
	return nil
}

// SetLoopback bật/tắt loopback near-end PMA.
func (d *Driver) SetLoopback(on bool) error {
	if err := d.check(); err != nil {
		return err
	}
	v := d.Bus.Read32(d.R.Mode)
	if on {
		v |= 1 << d.R.LoopbackBit
	} else {
		v &^= 1 << d.R.LoopbackBit
	}
	d.Bus.Write32(d.R.Mode, v)
	return nil
}

// Loopback đọc trạng thái loopback.
func (d *Driver) Loopback() bool {
	if d.Bus == nil {
		return false
	}
	return hal.Bit(d.Bus.Read32(d.R.Mode), d.R.LoopbackBit)
}

// MaxFrame là độ dài khung lớn nhất (gồm FCS) cần nhận: ip_size 1600 + 18.
const MaxFrame = 1600 + 18

// SetMTU đặt khoảng độ dài khung RX [64, max].
func (d *Driver) SetMTU(max int) error {
	if err := d.check(); err != nil {
		return err
	}
	d.Bus.Write32(d.R.RxMTU, uint32(max&0x7FFF)<<16|64)
	return nil
}

// Init đặt MTU đủ cho khung test lớn nhất và tắt loopback.
func (d *Driver) Init() error {
	if err := d.SetMTU(MaxFrame); err != nil {
		return err
	}
	return d.SetLoopback(false)
}
