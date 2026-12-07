package sim

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
	"github.com/luantc97/fpga_rfc2544/sw/internal/slowpath"
)

// SlowPath là slow path mô phỏng: không có TAP/netns; resolve trả MAC của DUT (router) hoặc MAC cổng kia khi DUT
// là switch (Options.DUTMAC rỗng cho cổng đó), ping thành công nếu DUT có đường.
type SlowPath struct {
	dev *Device
	hub *slowpath.Hub
	mu  sync.Mutex
	cfg map[hw.PortID][2]port.Config // own, peer
	nb  map[hw.PortID][]slowpath.Neighbor
}

// NewSlowPath gắn slow path mô phỏng vào thiết bị (nhận PTB từ mô hình DUT).
func NewSlowPath(d *Device) *SlowPath {
	s := &SlowPath{dev: d, hub: slowpath.NewHub(), cfg: map[hw.PortID][2]port.Config{}, nb: map[hw.PortID][]slowpath.Neighbor{}}
	d.SetPTBHook(func(p hw.PortID, mtu int) {
		s.hub.Publish(slowpath.Event{Type: slowpath.EventPTB, Port: p, IPVersion: 4, MTU: mtu})
	})
	return s
}

func (s *SlowPath) Configure(p hw.PortID, own, peer port.Config) error {
	s.mu.Lock()
	s.cfg[p] = [2]port.Config{own, peer}
	s.nb[p] = nil
	s.mu.Unlock()
	return nil
}

func (s *SlowPath) dir(p hw.PortID) Direction {
	if p == hw.P1 {
		return P1toP2
	}
	return P2toP1
}

func (s *SlowPath) Resolve(ctx context.Context, p hw.PortID, v int) (slowpath.ResolveResult, error) {
	s.mu.Lock()
	c := s.cfg[p]
	s.mu.Unlock()
	target, err := slowpath.NextHopTarget(c[0], c[1], v)
	if err != nil {
		return slowpath.ResolveResult{}, err
	}
	s.dev.mu.Lock()
	dut := s.dev.opts.DUT[s.dir(p)]
	mac := s.dev.opts.DUTMAC[p]
	s.dev.mu.Unlock()
	if dut.Disconnected {
		return slowpath.ResolveResult{}, fmt.Errorf("%w: %s không trả lời", slowpath.ErrUnresolved, target)
	}
	if mac == nil {
		mac = c[1].MAC // DUT là switch: next-hop là cổng kia
	}
	src := "arp"
	if v == 6 {
		src = "ndp"
	}
	r := slowpath.ResolveResult{IPVersion: v, Target: target, MAC: append(net.HardwareAddr(nil), mac...), Source: src}
	s.mu.Lock()
	s.nb[p] = upsert(s.nb[p], slowpath.Neighbor{IP: target, MAC: r.MAC, State: "REACHABLE"})
	s.mu.Unlock()
	return r, nil
}

func upsert(l []slowpath.Neighbor, n slowpath.Neighbor) []slowpath.Neighbor {
	for i := range l {
		if l[i].IP == n.IP {
			l[i] = n
			return l
		}
	}
	return append(l, n)
}

func (s *SlowPath) Ping(ctx context.Context, p hw.PortID, addr netip.Addr, count int) (slowpath.PingResult, error) {
	s.dev.mu.Lock()
	dut := s.dev.opts.DUT[s.dir(p)]
	s.dev.mu.Unlock()
	r := slowpath.PingResult{Addr: addr, Sent: count}
	if dut.Disconnected {
		return r, nil
	}
	rtt := time.Duration(2*dut.LatencyNs) + 50*time.Microsecond
	for i := 0; i < count; i++ {
		r.Received++
		r.RTT = append(r.RTT, rtt)
	}
	return r, nil
}

func (s *SlowPath) Neighbors(p hw.PortID) ([]slowpath.Neighbor, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]slowpath.Neighbor(nil), s.nb[p]...), nil
}

func (s *SlowPath) Subscribe() (<-chan slowpath.Event, func()) { return s.hub.Subscribe() }

func (s *SlowPath) Close() error { return nil }

// ChangeNeighbor giả lập MAC next-hop của cổng p đổi (sự kiện neighbor_change; cờ neighbor_changed nếu đang đo).
func (s *SlowPath) ChangeNeighbor(p hw.PortID, v int, mac net.HardwareAddr) {
	s.mu.Lock()
	c := s.cfg[p]
	s.mu.Unlock()
	target, err := slowpath.NextHopTarget(c[0], c[1], v)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.nb[p] = upsert(s.nb[p], slowpath.Neighbor{IP: target, MAC: mac, State: "REACHABLE"})
	s.mu.Unlock()
	s.hub.Publish(slowpath.Event{Type: slowpath.EventNeighbor, Port: p, IPVersion: v, IP: target, MAC: mac})
}

var _ slowpath.Service = (*SlowPath)(nil)
