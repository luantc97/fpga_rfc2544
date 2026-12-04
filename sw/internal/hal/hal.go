// Package hal là lớp truy cập thanh ghi: đọc/ghi 32/64 bit trên các khối AXI-Lite và chờ ngắt.
//
// Có ba cài đặt: UIO (phần cứng thật, uio.go), internal/sim (thanh ghi mô phỏng) và MemRegion (bộ nhớ thuần cho unit
// test). Mọi lớp trên (port, trial, portmode, macdrv, slowpath) chỉ dùng interface ở đây.
package hal

import (
	"context"
	"sync"
)

// Region là một khối thanh ghi 32 bit (offset tính bằng byte, căn 4).
type Region interface {
	Read32(off uint32) uint32
	Write32(off uint32, v uint32)
}

// Block định danh các khối của docs/04 §4.
type Block int

const (
	BlockRegs Block = iota // tp_regs (ngắt bit 0)
	BlockMAC1              // AXI-Lite của IP Ethernet cổng 1
	BlockMAC2
	BlockFIFO1 // axi_fifo_mm_s slow path cổng 1 (ngắt bit 1)
	BlockFIFO2
	numBlocks
)

// String trả tên khối (cũng là tên UIO mặc định).
func (b Block) String() string {
	switch b {
	case BlockRegs:
		return "tp_regs"
	case BlockMAC1:
		return "tp_mac_p1"
	case BlockMAC2:
		return "tp_mac_p2"
	case BlockFIFO1:
		return "tp_fifo_p1"
	case BlockFIFO2:
		return "tp_fifo_p2"
	}
	return "unknown"
}

// MACBlock trả khối MAC của cổng p (1 hoặc 2).
func MACBlock(p int) Block { return BlockMAC1 + Block(p-1) }

// FIFOBlock trả khối FIFO slow path của cổng p.
func FIFOBlock(p int) Block { return BlockFIFO1 + Block(p-1) }

// HAL là toàn bộ đường PS–PL.
type HAL interface {
	// Region trả khối thanh ghi; nil nếu khối không có trên build này.
	Region(b Block) Region
	// WaitIRQ chờ một ngắt của khối b (tp_regs hoặc FIFO). Trả ctx.Err() khi bị hủy.
	// Người gọi tự đọc/xóa nguồn ngắt; WaitIRQ chỉ báo "có ngắt".
	WaitIRQ(ctx context.Context, b Block) error
	Close() error
}

// Read64 đọc giá trị 64 bit: _LO trước (chốt _HI), rồi _HI (docs/04 quy ước).
func Read64(r Region, off uint32) uint64 {
	lo := r.Read32(off)
	hi := r.Read32(off + 4)
	return uint64(hi)<<32 | uint64(lo)
}

// Write64 ghi _LO rồi _HI.
func Write64(r Region, off uint32, v uint64) {
	r.Write32(off, uint32(v))
	r.Write32(off+4, uint32(v>>32))
}

// Field đọc trường [shift +: width] theo mask đã dịch về bit 0.
func Field(v uint32, shift, mask uint32) uint32 { return (v >> shift) & mask }

// Bit trả true nếu bit shift của v là 1.
func Bit(v uint32, shift uint32) bool { return (v>>shift)&1 == 1 }

// Offset trả một Region nhìn vào r từ base (dùng cho khối cổng: p1 = 0x1000, p2 = 0x2000).
func Offset(r Region, base uint32) Region { return offRegion{r, base} }

type offRegion struct {
	r    Region
	base uint32
}

func (o offRegion) Read32(off uint32) uint32     { return o.r.Read32(o.base + off) }
func (o offRegion) Write32(off uint32, v uint32) { o.r.Write32(o.base+off, v) }

// MemRegion là Region trên bộ nhớ thường (chỉ cho test). Hook tùy chọn cho ghi/đọc.
type MemRegion struct {
	mu      sync.Mutex
	m       map[uint32]uint32
	OnWrite func(off, v uint32)
	Writes  []RegWrite // nhật ký ghi theo thứ tự
}

// RegWrite là một lần ghi trong nhật ký.
type RegWrite struct{ Off, V uint32 }

// NewMemRegion tạo vùng rỗng.
func NewMemRegion() *MemRegion { return &MemRegion{m: map[uint32]uint32{}} }

func (m *MemRegion) Read32(off uint32) uint32 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.m[off]
}

func (m *MemRegion) Write32(off uint32, v uint32) {
	m.mu.Lock()
	m.m[off] = v
	m.Writes = append(m.Writes, RegWrite{off, v})
	hook := m.OnWrite
	m.mu.Unlock()
	if hook != nil {
		hook(off, v)
	}
}

// Set đặt giá trị không ghi nhật ký (dựng trạng thái cho test).
func (m *MemRegion) Set(off, v uint32) {
	m.mu.Lock()
	m.m[off] = v
	m.mu.Unlock()
}
