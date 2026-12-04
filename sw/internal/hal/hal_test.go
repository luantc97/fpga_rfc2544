package hal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRead64Offset(t *testing.T) {
	m := NewMemRegion()
	Write64(m, 0x18, 0x1122334455667788)
	if m.Writes[0].Off != 0x18 || m.Writes[1].Off != 0x1c {
		t.Error("thứ tự ghi _LO rồi _HI")
	}
	if Read64(m, 0x18) != 0x1122334455667788 {
		t.Error("Read64")
	}
	o := Offset(m, 0x1000)
	o.Write32(4, 7)
	if m.Read32(0x1004) != 7 || o.Read32(4) != 7 {
		t.Error("Offset")
	}
	if Field(0xABCD, 4, 0xF) != 0xC || !Bit(4, 2) || Bit(4, 1) {
		t.Error("Field/Bit")
	}
	if MACBlock(2) != BlockMAC2 || FIFOBlock(1) != BlockFIFO1 || BlockRegs.String() != "tp_regs" {
		t.Error("Block")
	}
}

// UIO trên sysfs giả: file thường thay cho /dev/uioN (mmap được).
func TestUIOFakeSysfs(t *testing.T) {
	dir := t.TempDir()
	sys, dev := filepath.Join(dir, "sys"), filepath.Join(dir, "dev")
	mk := func(uio, name string, size int) {
		p := filepath.Join(sys, uio, "maps", "map0")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(sys, uio, "name"), []byte(name+"\n"), 0o644)
		os.WriteFile(filepath.Join(p, "size"), []byte("0x10000\n"), 0o644)
		os.MkdirAll(dev, 0o755)
		os.WriteFile(filepath.Join(dev, uio), make([]byte, size), 0o644)
	}
	mk("uio0", "tp_regs", 0x10000)
	mk("uio3", "tp_mac_p1", 0x10000)
	u, err := OpenUIO(UIOConfig{SysRoot: sys, DevRoot: dev})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	r := u.Region(BlockRegs)
	r.Write32(0x60, 0xA5A5A5A5)
	if r.Read32(0x60) != 0xA5A5A5A5 || r.Read32(0x10002) != 0 {
		t.Error("đọc/ghi mmap")
	}
	if u.Region(BlockMAC1) == nil || u.Region(BlockFIFO1) != nil {
		t.Error("khối")
	}
	// file thường luôn "đọc được": WaitIRQ trả ngay (kiểm đường bỏ che + poll)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := u.WaitIRQ(ctx, BlockRegs); err != nil {
		t.Error(err)
	}
	if _, err := OpenUIO(UIOConfig{SysRoot: sys, DevRoot: dev, Names: map[Block]string{BlockRegs: "nope"}}); err == nil {
		t.Error("thiếu tp_regs phải lỗi")
	}
}
