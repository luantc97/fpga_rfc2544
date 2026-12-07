package slowpath

import (
	"context"
	"errors"
	"fmt"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
)

// FrameIO là một đầu đường chậm phía phần cứng: gửi/nhận một khung Ethernet (không FCS).
type FrameIO interface {
	Send(frame []byte) error
	Recv(ctx context.Context) ([]byte, error)
}

// Thanh ghi AXI4-Stream FIFO (PG080, axi_fifo_mm_s), giao diện dữ liệu AXI4-Lite.
// CẦN KIỂM theo PG080 bản trong BD của board (Q-17).
const (
	fifoISR  = 0x00 // trạng thái ngắt (W1C)
	fifoIER  = 0x04
	fifoTDFR = 0x08 // ghi 0xA5: reset FIFO TX
	fifoTDFV = 0x0C // số word còn trống ở TX
	fifoTDFD = 0x10 // dữ liệu TX
	fifoTLR  = 0x14 // độ dài gói TX (byte): ghi = phát
	fifoRDFR = 0x18 // ghi 0xA5: reset FIFO RX
	fifoRDFO = 0x1C // số word đang có ở RX
	fifoRDFD = 0x20 // dữ liệu RX
	fifoRLR  = 0x24 // độ dài gói RX (byte), đọc trước dữ liệu
	fifoSRR  = 0x28 // ghi 0xA5: reset toàn khối

	fifoResetKey = 0xA5
	isrRC        = 1 << 26 // receive complete
	isrRPURE     = 1 << 31 // lỗi đọc vượt (under-read)
	isrRPORE     = 1 << 30
	isrRPUE      = 1 << 29
	isrTPOE      = 1 << 28
)

// MinFrame là độ dài khung AXIS nhỏ nhất (không FCS); khung ngắn hơn được đệm 0.
const MinFrame = 60

// MaxFrame là khung lớn nhất đi qua slow path (ip_size 1600 + 14).
const MaxFrame = 1614

// FIFO là driver PG080 cho một cổng. Byte 0 của khung ở bit [7:0] của word đầu (giống C3).
type FIFO struct {
	R    hal.Region
	Wait func(ctx context.Context) error // chờ ngắt FIFO (hal.WaitIRQ); nil = hỏi vòng
	Poll func(ctx context.Context) error // chờ khi không có ngắt
}

// ErrTxFull báo FIFO TX không đủ chỗ (gói bị bỏ, như card mạng đầy hàng).
var ErrTxFull = errors.New("slowpath: FIFO TX đầy")

// Reset đặt lại FIFO và bật ngắt receive complete.
func (f *FIFO) Reset() {
	f.R.Write32(fifoSRR, fifoResetKey)
	f.R.Write32(fifoTDFR, fifoResetKey)
	f.R.Write32(fifoRDFR, fifoResetKey)
	f.R.Write32(fifoISR, 0xFFFFFFFF)
	f.R.Write32(fifoIER, isrRC)
}

// Send ghi một khung.
func (f *FIFO) Send(frame []byte) error {
	if len(frame) > MaxFrame {
		return fmt.Errorf("slowpath: khung %d B > %d", len(frame), MaxFrame)
	}
	if len(frame) < MinFrame {
		frame = append(append([]byte(nil), frame...), make([]byte, MinFrame-len(frame))...)
	}
	words := (len(frame) + 3) / 4
	if int(f.R.Read32(fifoTDFV)) < words {
		return ErrTxFull
	}
	for i := 0; i < words; i++ {
		var w uint32
		for b := 0; b < 4; b++ {
			if k := 4*i + b; k < len(frame) {
				w |= uint32(frame[k]) << (8 * b)
			}
		}
		f.R.Write32(fifoTDFD, w)
	}
	f.R.Write32(fifoTLR, uint32(len(frame)))
	return nil
}

// Recv chờ và đọc một khung.
func (f *FIFO) Recv(ctx context.Context) ([]byte, error) {
	for {
		if f.R.Read32(fifoRDFO) > 0 {
			n := int(f.R.Read32(fifoRLR) & 0x7FFFFF)
			words := (n + 3) / 4
			buf := make([]byte, words*4)
			for i := 0; i < words; i++ {
				w := f.R.Read32(fifoRDFD)
				buf[4*i], buf[4*i+1], buf[4*i+2], buf[4*i+3] = byte(w), byte(w>>8), byte(w>>16), byte(w>>24)
			}
			if n == 0 || n > MaxFrame+4 {
				f.R.Write32(fifoRDFR, fifoResetKey)
				continue
			}
			return buf[:n], nil
		}
		f.R.Write32(fifoISR, isrRC)
		if f.R.Read32(fifoRDFO) > 0 { // tới giữa lúc kiểm và xóa ngắt
			continue
		}
		wait := f.Wait
		if wait == nil {
			wait = f.Poll
		}
		if err := wait(ctx); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if f.Poll == nil {
				return nil, err
			}
			if err := f.Poll(ctx); err != nil {
				return nil, err
			}
		}
	}
}

// Pipe là một cặp FrameIO nối chéo trong bộ nhớ (test: cáp nối thẳng hai cổng).
func Pipe() (FrameIO, FrameIO) {
	a, b := make(chan []byte, 256), make(chan []byte, 256)
	return &chanIO{tx: a, rx: b}, &chanIO{tx: b, rx: a}
}

type chanIO struct{ tx, rx chan []byte }

func (c *chanIO) Send(f []byte) error {
	if len(f) < MinFrame {
		f = append(append([]byte(nil), f...), make([]byte, MinFrame-len(f))...)
	}
	select {
	case c.tx <- append([]byte(nil), f...):
		return nil
	default:
		return ErrTxFull
	}
}

func (c *chanIO) Recv(ctx context.Context) ([]byte, error) {
	select {
	case f := <-c.rx:
		return f, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Inject đẩy một khung vào đầu nhận của io (chỉ cho FrameIO từ Pipe; test).
func Inject(io FrameIO, frame []byte) bool {
	c, ok := io.(*chanIO)
	if !ok {
		return false
	}
	select {
	case c.rx <- frame:
		return true
	default:
		return false
	}
}
