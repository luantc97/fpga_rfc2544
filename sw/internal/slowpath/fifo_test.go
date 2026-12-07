package slowpath

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/netip"
	"sync"
	"testing"
	"time"
)

// fakeFIFO mô phỏng PG080 ở mức thanh ghi, TX nối vòng về RX.
type fakeFIFO struct {
	mu     sync.Mutex
	tx     []uint32
	rx     [][]byte
	cur    []byte // gói RX đang đọc
	vac    uint32
	isr    uint32
	resets int
}

func (f *fakeFIFO) Read32(off uint32) uint32 {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch off {
	case fifoTDFV:
		return f.vac
	case fifoRDFO:
		if f.cur != nil {
			return uint32((len(f.cur) + 3) / 4)
		}
		if len(f.rx) > 0 {
			return uint32((len(f.rx[0]) + 3) / 4)
		}
		return 0
	case fifoRLR:
		f.cur, f.rx = f.rx[0], f.rx[1:]
		return uint32(len(f.cur))
	case fifoRDFD:
		var w uint32
		for b := 0; b < 4 && len(f.cur) > 0; b++ {
			w |= uint32(f.cur[0]) << (8 * b)
			f.cur = f.cur[1:]
		}
		if len(f.cur) == 0 {
			f.cur = nil
		}
		return w
	case fifoISR:
		return f.isr
	}
	return 0
}

func (f *fakeFIFO) Write32(off, v uint32) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch off {
	case fifoTDFD:
		f.tx = append(f.tx, v)
	case fifoTLR:
		b := make([]byte, 0, len(f.tx)*4)
		for _, w := range f.tx {
			b = binary.LittleEndian.AppendUint32(b, w)
		}
		f.rx = append(f.rx, b[:v])
		f.tx = nil
	case fifoSRR, fifoTDFR, fifoRDFR:
		f.resets++
	case fifoISR:
		f.isr &^= v
	}
}

func TestFIFORoundTrip(t *testing.T) {
	r := &fakeFIFO{vac: 512}
	f := &FIFO{R: r, Poll: func(ctx context.Context) error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Millisecond):
			return nil
		}
	}}
	f.Reset()
	if r.resets != 3 {
		t.Errorf("reset %d", r.resets)
	}
	short := []byte{1, 2, 3, 4, 5, 6, 7}
	long := bytes.Repeat([]byte{0xab, 0xcd, 0xef}, 500) // 1500 B, không chia hết 4
	for _, fr := range [][]byte{short, long} {
		if err := f.Send(fr); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	got, err := f.Recv(ctx)
	if err != nil || len(got) != MinFrame || !bytes.Equal(got[:7], short) {
		t.Errorf("khung ngắn: % x %v", got, err)
	}
	got, err = f.Recv(ctx)
	if err != nil || !bytes.Equal(got, long) {
		t.Errorf("khung dài: %d B %v", len(got), err)
	}
	r.vac = 3
	if err := f.Send(long); err != ErrTxFull {
		t.Errorf("TX đầy: %v", err)
	}
	if err := f.Send(make([]byte, MaxFrame+1)); err == nil {
		t.Error("khung quá dài")
	}
	ctx2, c2 := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer c2()
	if _, err := f.Recv(ctx2); err == nil {
		t.Error("Recv không có gói phải hết giờ")
	}
}

func TestParsePTBv6(t *testing.T) {
	f := make([]byte, 14+40+8+40)
	binary.BigEndian.PutUint16(f[12:], 0x86DD)
	ip := f[14:]
	ip[0] = 0x60
	ip[6] = 58
	icmp := ip[40:]
	icmp[0] = 2
	binary.BigEndian.PutUint32(icmp[4:], 1280)
	dst := netip.MustParseAddr("2001:db8:2::10").As16()
	copy(icmp[8+24:], dst[:])
	p, ok := ParsePTB(f)
	if !ok || p.IPVersion != 6 || p.MTU != 1280 || p.Dst.String() != "2001:db8:2::10" {
		t.Errorf("%+v %v", p, ok)
	}
	icmp[0] = 1
	if _, ok := ParsePTB(f); ok {
		t.Error("type 1 không phải PTB")
	}
	if _, ok := ParsePTB(f[:10]); ok {
		t.Error("cụt")
	}
}

func TestNextHopTarget(t *testing.T) {
	own := cfg("02:00:00:00:00:01", "10.0.1.10/24", "2001:db8:1::10/64")
	peer := cfg("02:00:00:00:00:02", "10.0.2.10/24", "2001:db8:2::10/64")
	if a, _ := NextHopTarget(own, peer, 4); a.String() != "10.0.2.10" {
		t.Error(a)
	}
	own.GW6 = netip.MustParseAddr("2001:db8:1::1")
	if a, _ := NextHopTarget(own, peer, 6); a.String() != "2001:db8:1::1" {
		t.Error(a)
	}
	own.IPv4 = netip.Prefix{}
	if _, err := NextHopTarget(own, peer, 4); err != ErrNotConfigured {
		t.Error(err)
	}
}
