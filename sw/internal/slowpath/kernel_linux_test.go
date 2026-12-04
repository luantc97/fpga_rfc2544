//go:build linux

package slowpath

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/vishvananda/netlink"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
)

const userNSEnv = "TP_SLOWPATH_IN_USERNS"

// TestKernel chạy TestKernelInNS trong user namespace + network namespace + mount namespace mới (không cần root thật):
// TAP, netns, ARP, NDP, ping với kernel thật.
func TestKernel(t *testing.T) {
	if os.Getenv(userNSEnv) != "" {
		t.Skip("đang ở trong namespace")
	}
	cmd := exec.Command(os.Args[0], "-test.run", "^TestKernelInNS$", "-test.v", "-test.count=1")
	cmd.Env = append(os.Environ(), userNSEnv+"=1")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Cloneflags:  syscall.CLONE_NEWUSER | syscall.CLONE_NEWNET | syscall.CLONE_NEWNS,
		UidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getuid(), Size: 1}},
		GidMappings: []syscall.SysProcIDMap{{ContainerID: 0, HostID: os.Getgid(), Size: 1}},
	}
	out, err := cmd.CombinedOutput()
	if err != nil && strings.Contains(err.Error(), "operation not permitted") {
		t.Skipf("không tạo được user namespace: %v", err)
	}
	t.Logf("\n%s", out)
	if err != nil {
		t.Fatalf("TestKernelInNS: %v", err)
	}
	if !strings.Contains(string(out), "--- PASS: TestKernelInNS") {
		t.Fatal("TestKernelInNS không chạy")
	}
}

func cfg(mac string, v4, v6 string) port.Config {
	m, _ := net.ParseMAC(mac)
	return port.Config{MAC: m, IPv4: netip.MustParsePrefix(v4), IPv6: netip.MustParsePrefix(v6)}
}

func waitEvent(t *testing.T, ch <-chan Event, f func(Event) bool) Event {
	t.Helper()
	to := time.After(3 * time.Second)
	for {
		select {
		case e := <-ch:
			if f(e) {
				return e
			}
		case <-to:
			t.Fatal("hết giờ chờ sự kiện")
		}
	}
}

func TestKernelInNS(t *testing.T) {
	if os.Getenv(userNSEnv) == "" {
		t.Skip("chỉ chạy trong namespace do TestKernel tạo")
	}
	io1, io2 := Pipe() // cáp nối thẳng p1 ↔ p2
	dir := t.TempDir()
	m, err := NewManager(ManagerOptions{IO: map[hw.PortID]FrameIO{hw.P1: io1, hw.P2: io2}, NetnsDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for _, n := range []string{"tp1", "tp2"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			t.Errorf("netns %s không có tên: %v", n, err)
		}
	}
	c1 := cfg("02:00:00:00:00:01", "10.9.0.1/24", "fd00:9::1/64")
	c2 := cfg("02:00:00:00:00:02", "10.9.0.2/24", "fd00:9::2/64")
	_, err = os.Stat("/proc/sys/net/ipv6")
	hasV6 := err == nil
	if !hasV6 {
		t.Log("KERNEL KHÔNG CÓ IPv6: bỏ phần NDP / ping IPv6 (chỉ kiểm IPv4)")
		c1.IPv6, c2.IPv6 = netip.Prefix{}, netip.Prefix{}
	}
	if err := m.Configure(hw.P1, c1, c2); err != nil {
		t.Fatal(err)
	}
	if err := m.Configure(hw.P2, c2, c1); err != nil {
		t.Fatal(err)
	}
	ev, cancel := m.Subscribe()
	defer cancel()
	ctx := context.Background()
	for _, tc := range []struct {
		p    hw.PortID
		v    int
		want string
	}{{hw.P1, 4, "02:00:00:00:00:02"}, {hw.P1, 6, "02:00:00:00:00:02"}, {hw.P2, 4, "02:00:00:00:00:01"}, {hw.P2, 6, "02:00:00:00:00:01"}} {
		if tc.v == 6 && !hasV6 {
			continue
		}
		r, err := m.Resolve(ctx, tc.p, tc.v)
		if err != nil {
			t.Fatalf("resolve %s v%d: %v", tc.p, tc.v, err)
		}
		if r.MAC.String() != tc.want {
			t.Errorf("resolve %s v%d = %s, muốn %s", tc.p, tc.v, r.MAC, tc.want)
		}
		t.Logf("resolve %s v%d → %s (%s, %s)", tc.p, tc.v, r.MAC, r.Target, r.Source)
	}
	for _, a := range []string{"10.9.0.2", "fd00:9::2"} {
		if strings.Contains(a, ":") && !hasV6 {
			continue
		}
		r, err := m.Ping(ctx, hw.P1, netip.MustParseAddr(a), 2)
		if err != nil {
			t.Fatalf("ping %s: %v", a, err)
		}
		if r.Received != 2 {
			t.Errorf("ping %s: %d/%d", a, r.Received, r.Sent)
		}
		t.Logf("ping %s: %d/%d rtt %v", a, r.Received, r.Sent, r.RTT)
	}
	nb, err := m.Neighbors(hw.P1)
	if err != nil || len(nb) == 0 {
		t.Fatalf("neighbors: %v %v", nb, err)
	}
	// neighbor đổi MAC → sự kiện
	mp := m.ports[hw.P1]
	newMAC, _ := net.ParseMAC("02:ee:00:00:00:09")
	if err := mp.h.NeighSet(&netlink.Neigh{LinkIndex: mp.link.Attrs().Index, IP: net.ParseIP("10.9.0.2"),
		HardwareAddr: newMAC, State: netlink.NUD_REACHABLE}); err != nil {
		t.Fatal(err)
	}
	e := waitEvent(t, ev, func(e Event) bool {
		return e.Type == EventNeighbor && e.Port == hw.P1 && e.MAC.String() == newMAC.String()
	})
	t.Logf("neighbor_change: %+v", e)
	// ICMP frag-needed về p1 → sự kiện PTB
	if !Inject(io1, buildFragNeeded(c1, 1400, netip.MustParseAddr("10.9.0.2"))) {
		t.Fatal("inject")
	}
	e = waitEvent(t, ev, func(e Event) bool { return e.Type == EventPTB })
	if e.Port != hw.P1 || e.MTU != 1400 || e.IP.String() != "10.9.0.2" {
		t.Errorf("PTB = %+v", e)
	}
}

// buildFragNeeded dựng khung ICMP type 3 code 4 gửi tới cổng (gói gốc: UDP từ cổng tới dst).
func buildFragNeeded(own port.Config, mtu int, dst netip.Addr) []byte {
	inner := port.IPv4Header(1500, 0, 64, own.IPv4.Addr(), dst)
	icmp := make([]byte, 8, 8+28)
	icmp[0], icmp[1] = 3, 4
	binary.BigEndian.PutUint16(icmp[6:], uint16(mtu))
	icmp = append(icmp, inner...)
	icmp = append(icmp, make([]byte, 8)...)
	binary.BigEndian.PutUint16(icmp[2:], icmpChecksum(icmp))
	ip := port.IPv4Header(20+len(icmp), 0, 64, netip.MustParseAddr("10.9.0.254"), own.IPv4.Addr())
	ip[9] = 1
	ip[10], ip[11] = 0, 0
	binary.BigEndian.PutUint16(ip[10:], icmpChecksum(ip))
	f := append([]byte{}, own.MAC...)
	f = append(f, 0x02, 0xdd, 0, 0, 0, 1, 0x08, 0x00)
	f = append(f, ip...)
	return append(f, icmp...)
}
