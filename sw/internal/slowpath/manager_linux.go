//go:build linux

package slowpath

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/vishvananda/netlink"
	"github.com/vishvananda/netns"
	"golang.org/x/sys/unix"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
)

// ManagerOptions cấu hình slow path thật.
type ManagerOptions struct {
	// IO là đầu phần cứng của từng cổng (FIFO, hoặc Pipe trong test).
	IO map[hw.PortID]FrameIO
	// NetnsDir là nơi gắn tên netns (mặc định /var/run/netns, để dùng `ip netns exec tp1 …`).
	// "-" = không đặt tên (netns vô danh, chỉ daemon giữ).
	NetnsDir string
	// NamePrefix đặt tên netns và TAP: <prefix>1, <prefix>2 (mặc định "tp").
	NamePrefix string
	// ResolveTimeout (mặc định 3 s).
	ResolveTimeout time.Duration
}

// Manager là slow path thật: TAP trong netns mỗi cổng, cầu FrameIO ↔ TAP, netlink.
type Manager struct {
	o     ManagerOptions
	hub   *Hub
	root  netns.NsHandle
	ports map[hw.PortID]*mport
	stop  chan struct{}
	wg    sync.WaitGroup
	once  sync.Once
}

type mport struct {
	id     hw.PortID
	name   string
	ns     netns.NsHandle
	nsPath string
	h      *netlink.Handle
	tap    *os.File
	link   netlink.Link
	io     FrameIO

	mu      sync.Mutex
	own     port.Config
	peer    port.Config
	lastMAC map[netip.Addr]string // neighbor đã thấy (để chỉ báo khi đổi)
}

// NewManager tạo netns + TAP cho hai cổng và chạy cầu nối. Cần CAP_NET_ADMIN (và CAP_SYS_ADMIN để đặt tên netns).
func NewManager(o ManagerOptions) (*Manager, error) {
	if o.NamePrefix == "" {
		o.NamePrefix = "tp"
	}
	if o.NetnsDir == "" {
		o.NetnsDir = "/var/run/netns"
	}
	if o.ResolveTimeout == 0 {
		o.ResolveTimeout = 3 * time.Second
	}
	root, err := netns.Get()
	if err != nil {
		return nil, fmt.Errorf("slowpath: netns gốc: %w", err)
	}
	m := &Manager{o: o, hub: NewHub(), root: root, ports: map[hw.PortID]*mport{}, stop: make(chan struct{})}
	for _, p := range hw.Ports {
		io := o.IO[p]
		if io == nil {
			m.Close()
			return nil, fmt.Errorf("slowpath: thiếu FrameIO cho %s", p)
		}
		mp, err := m.setupPort(p, io)
		if err != nil {
			m.Close()
			return nil, fmt.Errorf("slowpath %s: %w", p, err)
		}
		m.ports[p] = mp
	}
	for _, mp := range m.ports {
		m.wg.Add(3)
		go m.rxLoop(mp)
		go m.txLoop(mp)
		go m.watchNeigh(mp)
	}
	return m, nil
}

// inNS chạy f với luồng OS hiện tại ở trong ns.
func inNS(ns netns.NsHandle, f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	orig, err := netns.Get()
	if err != nil {
		return err
	}
	defer orig.Close()
	if err := netns.Set(ns); err != nil {
		return err
	}
	defer netns.Set(orig)
	return f()
}

// newNamedNS tạo netns mới (vô danh hoặc gắn tên ở dir/name). Luồng gọi không đổi netns.
func newNamedNS(dir, name string) (netns.NsHandle, string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	orig, err := netns.Get()
	if err != nil {
		return 0, "", err
	}
	defer orig.Close()
	path := ""
	if dir != "-" {
		path = filepath.Join(dir, name)
		if old, err := netns.GetFromPath(path); err == nil {
			// netns cũ (daemon chạy lại): dùng lại, xóa TAP cũ bên trong.
			if h, err := netlink.NewHandleAt(old); err == nil {
				if l, err := h.LinkByName(name); err == nil {
					_ = h.LinkDel(l)
				}
				h.Close()
			}
			return old, path, nil
		}
	}
	ns, err := netns.New() // luồng đã ở ns mới
	if err != nil {
		return 0, "", err
	}
	defer netns.Set(orig)
	if path != "" {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDONLY, 0o444)
			if err == nil {
				f.Close()
				src := fmt.Sprintf("/proc/self/task/%d/ns/net", unix.Gettid())
				if err := unix.Mount(src, path, "none", unix.MS_BIND, ""); err != nil {
					os.Remove(path)
					path = "" // không đặt tên được: vẫn chạy với netns vô danh
				}
			} else {
				path = ""
			}
		} else {
			path = ""
		}
	}
	return ns, path, nil
}

const (
	iffTap  = 0x0002
	iffNoPI = 0x1000
)

type ifreq struct {
	name  [unix.IFNAMSIZ]byte
	flags uint16
	_     [22]byte
}

// openTAP tạo TAP trong netns hiện tại của luồng gọi.
func openTAP(name string) (*os.File, error) {
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("mở /dev/net/tun: %w (kernel có CONFIG_TUN? Q-07)", err)
	}
	var req ifreq
	copy(req.name[:], name)
	req.flags = iffTap | iffNoPI
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TUNSETIFF, uintptr(unsafe.Pointer(&req))); e != 0 {
		unix.Close(fd)
		return nil, fmt.Errorf("TUNSETIFF %s: %w", name, e)
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return os.NewFile(uintptr(fd), "/dev/net/tun:"+name), nil
}

func (m *Manager) setupPort(p hw.PortID, io FrameIO) (*mport, error) {
	name := fmt.Sprintf("%s%d", m.o.NamePrefix, p)
	ns, path, err := newNamedNS(m.o.NetnsDir, name)
	if err != nil {
		return nil, fmt.Errorf("tạo netns: %w", err)
	}
	mp := &mport{id: p, name: name, ns: ns, nsPath: path, io: io, lastMAC: map[netip.Addr]string{}}
	// TAP tạo ở netns gốc rồi chuyển vào netns cổng (docs/02 §9).
	var tap *os.File
	if err := inNS(m.root, func() error {
		var err error
		if tap, err = openTAP(name); err != nil {
			return err
		}
		l, err := netlink.LinkByName(name)
		if err != nil {
			return err
		}
		return netlink.LinkSetNsFd(l, int(ns))
	}); err != nil {
		return nil, err
	}
	mp.tap = tap
	if mp.h, err = netlink.NewHandleAt(ns); err != nil {
		return nil, err
	}
	if mp.link, err = mp.h.LinkByName(name); err != nil {
		return nil, err
	}
	if lo, err := mp.h.LinkByName("lo"); err == nil {
		_ = mp.h.LinkSetUp(lo)
	}
	_ = mp.h.LinkSetMTU(mp.link, 1500)
	// Tắt DAD (máy đo là host duy nhất có IP này) để địa chỉ IPv6 dùng được ngay.
	_ = inNS(ns, func() error {
		for _, k := range []string{"all", "default", name} {
			_ = os.WriteFile("/proc/sys/net/ipv6/conf/"+k+"/accept_dad", []byte("0"), 0o644)
		}
		return nil
	})
	return mp, nil
}

// Configure cài đặt Service: MAC, địa chỉ, route trong netns của cổng.
func (m *Manager) Configure(p hw.PortID, own, peer port.Config) error {
	mp := m.ports[p]
	if mp == nil {
		return fmt.Errorf("%w: %d", hw.ErrInvalidPort, p)
	}
	mp.mu.Lock()
	mp.own, mp.peer = own, peer
	mp.lastMAC = map[netip.Addr]string{}
	mp.mu.Unlock()
	h, l := mp.h, mp.link
	if err := h.LinkSetDown(l); err != nil {
		return err
	}
	if len(own.MAC) == 6 {
		if err := h.LinkSetHardwareAddr(l, own.MAC); err != nil {
			return fmt.Errorf("đặt MAC: %w", err)
		}
	}
	if err := h.LinkSetUp(l); err != nil {
		return err
	}
	// xóa địa chỉ toàn cục cũ
	addrs, err := h.AddrList(l, netlink.FAMILY_ALL)
	if err != nil {
		return err
	}
	for _, a := range addrs {
		if a.IP.IsLinkLocalUnicast() {
			continue
		}
		_ = h.AddrDel(l, &a)
	}
	if ns, err := h.NeighList(l.Attrs().Index, netlink.FAMILY_ALL); err == nil {
		for i := range ns {
			_ = h.NeighDel(&ns[i])
		}
	}
	add := func(pfx netip.Prefix) error {
		ipn := &net.IPNet{IP: net.IP(pfx.Addr().AsSlice()), Mask: net.CIDRMask(pfx.Bits(), pfx.Addr().BitLen())}
		a := &netlink.Addr{IPNet: ipn}
		if pfx.Addr().Is6() {
			a.Flags = unix.IFA_F_NODAD
		}
		return h.AddrAdd(l, a)
	}
	route := func(gw netip.Addr, v6 bool) error {
		r := &netlink.Route{LinkIndex: l.Attrs().Index, Gw: net.IP(gw.AsSlice())}
		if v6 {
			r.Dst = &net.IPNet{IP: net.IPv6zero, Mask: net.CIDRMask(0, 128)}
		} else {
			r.Dst = &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)}
		}
		return h.RouteReplace(r)
	}
	host := func(a netip.Addr) error { // IP cổng kia ngoài subnet, không gateway: route host on-link
		bits := a.BitLen()
		return h.RouteReplace(&netlink.Route{LinkIndex: l.Attrs().Index, Scope: netlink.SCOPE_LINK,
			Dst: &net.IPNet{IP: net.IP(a.AsSlice()), Mask: net.CIDRMask(bits, bits)}})
	}
	if own.IPv4.IsValid() {
		if err := add(own.IPv4); err != nil {
			return fmt.Errorf("IPv4: %w", err)
		}
		if own.GW4.IsValid() {
			if err := route(own.GW4, false); err != nil {
				return fmt.Errorf("gw4: %w", err)
			}
		} else if peer.IPv4.IsValid() && !own.IPv4.Masked().Contains(peer.IPv4.Addr()) {
			if err := host(peer.IPv4.Addr()); err != nil {
				return err
			}
		}
	}
	if own.IPv6.IsValid() {
		if err := add(own.IPv6); err != nil {
			return fmt.Errorf("IPv6: %w", err)
		}
		if own.GW6.IsValid() {
			if err := route(own.GW6, true); err != nil {
				return fmt.Errorf("gw6: %w", err)
			}
		} else if peer.IPv6.IsValid() && !own.IPv6.Masked().Contains(peer.IPv6.Addr()) {
			if err := host(peer.IPv6.Addr()); err != nil {
				return err
			}
		}
	}
	return nil
}

// Resolve cài đặt Service: kích kernel gửi ARP/NS bằng một gói UDP tới next-hop, rồi đọc bảng neighbor.
func (m *Manager) Resolve(ctx context.Context, p hw.PortID, v int) (ResolveResult, error) {
	mp := m.ports[p]
	if mp == nil {
		return ResolveResult{}, fmt.Errorf("%w: %d", hw.ErrInvalidPort, p)
	}
	mp.mu.Lock()
	own, peer := mp.own, mp.peer
	mp.mu.Unlock()
	target, err := NextHopTarget(own, peer, v)
	if err != nil {
		return ResolveResult{}, err
	}
	src := "arp"
	if v == 6 {
		src = "ndp"
	}
	if n, ok := mp.lookup(target); ok && n.State == "REACHABLE" {
		return ResolveResult{IPVersion: v, Target: target, MAC: n.MAC, Source: "cache"}, nil
	}
	if err := mp.poke(target); err != nil {
		return ResolveResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, m.o.ResolveTimeout)
	defer cancel()
	t := time.NewTicker(20 * time.Millisecond)
	defer t.Stop()
	for i := 0; ; i++ {
		if n, ok := mp.lookup(target); ok && len(n.MAC) == 6 && n.State != "INCOMPLETE" && n.State != "FAILED" {
			return ResolveResult{IPVersion: v, Target: target, MAC: n.MAC, Source: src}, nil
		}
		if i%25 == 24 {
			_ = mp.poke(target)
		}
		select {
		case <-ctx.Done():
			return ResolveResult{}, fmt.Errorf("%w: %s không trả lời %s", ErrUnresolved, target, src)
		case <-t.C:
		}
	}
}

// poke gửi một datagram UDP (cổng discard 9) tới target từ trong netns để kernel resolve.
func (mp *mport) poke(target netip.Addr) error {
	return inNS(mp.ns, func() error {
		fam := unix.AF_INET
		if target.Is6() {
			fam = unix.AF_INET6
		}
		fd, err := unix.Socket(fam, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return err
		}
		defer unix.Close(fd)
		var sa unix.Sockaddr
		if target.Is6() {
			sa = &unix.SockaddrInet6{Port: 9, Addr: target.As16()}
		} else {
			sa = &unix.SockaddrInet4{Port: 9, Addr: target.As4()}
		}
		err = unix.Sendto(fd, []byte{0}, unix.MSG_DONTWAIT, sa)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EHOSTUNREACH) {
			return nil
		}
		return err
	})
}

func neighState(s int) string {
	switch {
	case s&netlink.NUD_PERMANENT != 0:
		return "PERMANENT"
	case s&netlink.NUD_REACHABLE != 0:
		return "REACHABLE"
	case s&netlink.NUD_STALE != 0:
		return "STALE"
	case s&netlink.NUD_DELAY != 0:
		return "DELAY"
	case s&netlink.NUD_PROBE != 0:
		return "PROBE"
	case s&netlink.NUD_FAILED != 0:
		return "FAILED"
	case s&netlink.NUD_INCOMPLETE != 0:
		return "INCOMPLETE"
	case s&netlink.NUD_NOARP != 0:
		return "NOARP"
	}
	return "NONE"
}

func toNeighbor(n netlink.Neigh) (Neighbor, bool) {
	a, ok := netip.AddrFromSlice(n.IP)
	if !ok {
		return Neighbor{}, false
	}
	return Neighbor{IP: a.Unmap(), MAC: n.HardwareAddr, State: neighState(n.State)}, true
}

func (mp *mport) lookup(target netip.Addr) (Neighbor, bool) {
	l, err := mp.list()
	if err != nil {
		return Neighbor{}, false
	}
	for _, n := range l {
		if n.IP == target {
			return n, true
		}
	}
	return Neighbor{}, false
}

func (mp *mport) list() ([]Neighbor, error) {
	ns, err := mp.h.NeighList(mp.link.Attrs().Index, netlink.FAMILY_ALL)
	if err != nil {
		return nil, err
	}
	var out []Neighbor
	for _, n := range ns {
		if x, ok := toNeighbor(n); ok && !x.IP.IsMulticast() {
			out = append(out, x)
		}
	}
	return out, nil
}

// Neighbors cài đặt Service.
func (m *Manager) Neighbors(p hw.PortID) ([]Neighbor, error) {
	mp := m.ports[p]
	if mp == nil {
		return nil, fmt.Errorf("%w: %d", hw.ErrInvalidPort, p)
	}
	return mp.list()
}

// Ping cài đặt Service: ICMP echo qua socket raw trong netns cổng, mỗi gói chờ tối đa 1 s.
func (m *Manager) Ping(ctx context.Context, p hw.PortID, addr netip.Addr, count int) (PingResult, error) {
	mp := m.ports[p]
	if mp == nil {
		return PingResult{}, fmt.Errorf("%w: %d", hw.ErrInvalidPort, p)
	}
	res := PingResult{Addr: addr}
	var fd int
	err := inNS(mp.ns, func() error {
		var err error
		if addr.Is4() {
			fd, err = unix.Socket(unix.AF_INET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_ICMP)
		} else {
			fd, err = unix.Socket(unix.AF_INET6, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.IPPROTO_ICMPV6)
		}
		return err
	})
	if err != nil {
		return res, fmt.Errorf("slowpath: socket ICMP: %w", err)
	}
	defer unix.Close(fd)
	_ = unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Usec: 100_000})
	var sa unix.Sockaddr
	reqType, repType := byte(8), byte(0)
	if addr.Is4() {
		sa = &unix.SockaddrInet4{Addr: addr.As4()}
	} else {
		sa = &unix.SockaddrInet6{Addr: addr.As16()}
		reqType, repType = 128, 129
	}
	id := uint16(os.Getpid()) ^ uint16(p)<<8
	buf := make([]byte, 1600)
	for seq := 1; seq <= count; seq++ {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		pkt := make([]byte, 8+32)
		pkt[0] = reqType
		binary.BigEndian.PutUint16(pkt[4:], id)
		binary.BigEndian.PutUint16(pkt[6:], uint16(seq))
		if addr.Is4() {
			binary.BigEndian.PutUint16(pkt[2:], icmpChecksum(pkt))
		}
		sent := time.Now()
		if err := unix.Sendto(fd, pkt, 0, sa); err != nil {
			res.Sent++
			continue
		}
		res.Sent++
		deadline := sent.Add(time.Second)
		for time.Now().Before(deadline) && ctx.Err() == nil {
			n, _, err := unix.Recvfrom(fd, buf, 0)
			if err != nil {
				continue
			}
			b := buf[:n]
			if addr.Is4() && n > 20 {
				b = b[int(b[0]&0xF)*4:]
			}
			if len(b) >= 8 && b[0] == repType && binary.BigEndian.Uint16(b[4:]) == id &&
				binary.BigEndian.Uint16(b[6:]) == uint16(seq) {
				res.Received++
				res.RTT = append(res.RTT, time.Since(sent))
				break
			}
		}
	}
	return res, nil
}

func icmpChecksum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(b[i])<<8 | uint32(b[i+1])
	}
	for s>>16 != 0 {
		s = s&0xFFFF + s>>16
	}
	return ^uint16(s)
}

// Subscribe cài đặt Service.
func (m *Manager) Subscribe() (<-chan Event, func()) { return m.hub.Subscribe() }

// rxLoop: FIFO → TAP; bắt ICMP PTB.
func (m *Manager) rxLoop(mp *mport) {
	defer m.wg.Done()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-m.stop; cancel() }()
	for {
		f, err := mp.io.Recv(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if ptb, ok := ParsePTB(f); ok {
			m.hub.Publish(Event{Type: EventPTB, Port: mp.id, IPVersion: ptb.IPVersion, IP: ptb.Dst, MTU: ptb.MTU})
		}
		_, _ = mp.tap.Write(f)
	}
}

// txLoop: TAP → FIFO.
func (m *Manager) txLoop(mp *mport) {
	defer m.wg.Done()
	buf := make([]byte, 65536)
	for {
		n, err := mp.tap.Read(buf)
		if err != nil {
			select {
			case <-m.stop:
				return
			default:
			}
			if errors.Is(err, os.ErrClosed) {
				return
			}
			continue
		}
		if n > MaxFrame {
			continue // kernel không gửi khung lớn hơn MTU 1500; phòng hờ
		}
		_ = mp.io.Send(append([]byte(nil), buf[:n]...))
	}
}

// watchNeigh theo dõi neighbor của netns cổng; báo khi MAC của một IP đổi hoặc mất.
func (m *Manager) watchNeigh(mp *mport) {
	defer m.wg.Done()
	ch := make(chan netlink.NeighUpdate, 64)
	done := make(chan struct{})
	defer close(done)
	if err := netlink.NeighSubscribeAt(mp.ns, ch, done); err != nil {
		return
	}
	for {
		select {
		case <-m.stop:
			return
		case u, ok := <-ch:
			if !ok {
				return
			}
			n, ok := toNeighbor(u.Neigh)
			if !ok || n.IP.IsMulticast() || u.LinkIndex != mp.link.Attrs().Index {
				continue
			}
			mac := ""
			if u.Type == unix.RTM_NEWNEIGH && len(n.MAC) == 6 && n.State != "FAILED" && n.State != "INCOMPLETE" {
				mac = n.MAC.String()
			}
			mp.mu.Lock()
			old, seen := mp.lastMAC[n.IP]
			if mac == "" && !seen {
				mp.mu.Unlock()
				continue
			}
			if seen && old == mac {
				mp.mu.Unlock()
				continue
			}
			mp.lastMAC[n.IP] = mac
			mp.mu.Unlock()
			v := 4
			if n.IP.Is6() {
				v = 6
			}
			var hw net.HardwareAddr
			if mac != "" {
				hw = n.MAC
			}
			m.hub.Publish(Event{Type: EventNeighbor, Port: mp.id, IPVersion: v, IP: n.IP, MAC: hw})
		}
	}
}

// Close dừng cầu nối, đóng TAP, bỏ tên netns.
func (m *Manager) Close() error {
	m.once.Do(func() {
		close(m.stop)
		for _, mp := range m.ports {
			if mp.tap != nil {
				mp.tap.Close()
			}
		}
		m.wg.Wait()
		for _, mp := range m.ports {
			if mp.h != nil {
				mp.h.Close()
			}
			if mp.nsPath != "" {
				_ = unix.Unmount(mp.nsPath, unix.MNT_DETACH)
				_ = os.Remove(mp.nsPath)
			}
			mp.ns.Close()
		}
		m.root.Close()
	})
	return nil
}

var _ Service = (*Manager)(nil)
