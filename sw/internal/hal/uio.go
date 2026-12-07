//go:build linux

package hal

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// UIOConfig chọn thiết bị UIO cho từng khối theo tên trong /sys/class/uio/uioN/name (tên node device tree).
// Tên rỗng = khối không có. Mặc định: Block.String().
type UIOConfig struct {
	Names   map[Block]string
	SysRoot string // mặc định /sys/class/uio (đổi được cho test)
	DevRoot string // mặc định /dev
}

// UIO là HAL trên phần cứng thật: mmap mỗi khối qua /dev/uioN, ngắt qua read() trên fd.
type UIO struct {
	regions [numBlocks]*uioRegion
}

type uioRegion struct {
	f   *os.File
	mem []byte
	irq bool
}

// OpenUIO mở mọi khối có trong cấu hình. Khối bắt buộc: tp_regs.
func OpenUIO(cfg UIOConfig) (*UIO, error) {
	if cfg.SysRoot == "" {
		cfg.SysRoot = "/sys/class/uio"
	}
	if cfg.DevRoot == "" {
		cfg.DevRoot = "/dev"
	}
	names := map[Block]string{}
	for b := Block(0); b < numBlocks; b++ {
		names[b] = b.String()
	}
	for b, n := range cfg.Names {
		names[b] = n
	}
	found, err := scanUIO(cfg.SysRoot)
	if err != nil {
		return nil, err
	}
	u := &UIO{}
	for b := Block(0); b < numBlocks; b++ {
		n := names[b]
		if n == "" {
			continue
		}
		dev, ok := found[n]
		if !ok {
			if b == BlockRegs {
				u.Close()
				return nil, fmt.Errorf("hal: không thấy UIO %q trong %s", n, cfg.SysRoot)
			}
			continue
		}
		r, err := openRegion(cfg, dev)
		if err != nil {
			u.Close()
			return nil, fmt.Errorf("hal: mở %s (%s): %w", n, dev, err)
		}
		u.regions[b] = r
	}
	return u, nil
}

// scanUIO trả map tên → "uioN".
func scanUIO(root string) (map[string]string, error) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("hal: đọc %s: %w (kernel có UIO_PDRV_GENIRQ chưa? Q-07)", root, err)
	}
	m := map[string]string{}
	for _, e := range ents {
		b, err := os.ReadFile(filepath.Join(root, e.Name(), "name"))
		if err != nil {
			continue
		}
		m[strings.TrimSpace(string(b))] = e.Name()
	}
	return m, nil
}

func openRegion(cfg UIOConfig, dev string) (*uioRegion, error) {
	sb, err := os.ReadFile(filepath.Join(cfg.SysRoot, dev, "maps", "map0", "size"))
	if err != nil {
		return nil, err
	}
	size, err := strconv.ParseUint(strings.TrimSpace(string(sb)), 0, 64)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(cfg.DevRoot, dev), os.O_RDWR|os.O_SYNC, 0)
	if err != nil {
		return nil, err
	}
	mem, err := unix.Mmap(int(f.Fd()), 0, int(size), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &uioRegion{f: f, mem: mem, irq: true}, nil
}

func (r *uioRegion) Read32(off uint32) uint32 {
	if int(off)+4 > len(r.mem) || off%4 != 0 {
		return 0
	}
	return atomic.LoadUint32((*uint32)(unsafe.Pointer(&r.mem[off])))
}

func (r *uioRegion) Write32(off uint32, v uint32) {
	if int(off)+4 > len(r.mem) || off%4 != 0 {
		return
	}
	atomic.StoreUint32((*uint32)(unsafe.Pointer(&r.mem[off])), v)
}

// Region trả khối b hoặc nil.
func (u *UIO) Region(b Block) Region {
	if b < 0 || b >= numBlocks || u.regions[b] == nil {
		return nil
	}
	return u.regions[b]
}

// WaitIRQ: ghi 1 để bỏ che ngắt (uio_pdrv_genirq), rồi poll fd tới khi đọc được bộ đếm ngắt.
func (u *UIO) WaitIRQ(ctx context.Context, b Block) error {
	r := u.Region(b)
	if r == nil {
		return fmt.Errorf("hal: khối %s không có", b)
	}
	ur := r.(*uioRegion)
	var one [4]byte
	binary.LittleEndian.PutUint32(one[:], 1)
	if _, err := ur.f.Write(one[:]); err != nil {
		return fmt.Errorf("hal: bỏ che ngắt %s: %w", b, err)
	}
	fd := int(ur.f.Fd())
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		pfd := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(pfd, 100)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return err
		}
		if n > 0 {
			var cnt [4]byte
			_, err := unix.Read(fd, cnt[:])
			return err
		}
	}
}

// Close bỏ map và đóng fd.
func (u *UIO) Close() error {
	for i, r := range u.regions {
		if r == nil {
			continue
		}
		unix.Munmap(r.mem)
		r.f.Close()
		u.regions[i] = nil
	}
	return nil
}

// PollIRQ là WaitIRQ dự phòng khi khối không có ngắt: hỏi vòng cond mỗi interval.
func PollIRQ(ctx context.Context, interval time.Duration, cond func() bool) error {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if cond() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-t.C:
		}
	}
}
