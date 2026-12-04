// Package slowpath là đường chậm của máy đo (ADR-007): gói điều khiển (ARP, ICMP, NDP, và loại chọn qua CLS_TO_LINUX)
// đi FIFO ↔ TAP trong netns riêng mỗi cổng (tp1, tp2) để kernel Linux làm host thật; daemon dùng netlink để cấu hình
// địa chỉ/route, resolve MAC next-hop, theo dõi neighbor và bắt ICMP PTB.
//
// Service là interface chung; Manager (manager.go) là cài đặt thật trên FIFO + TAP; internal/sim có cài đặt mô phỏng.
package slowpath

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
)

// Lỗi của slow path.
var (
	ErrNotConfigured = errors.New("slowpath: cổng chưa có địa chỉ cho phiên bản IP này")
	ErrUnresolved    = errors.New("slowpath: không resolve được next-hop")
)

// Neighbor là một dòng bảng neighbor của netns cổng.
type Neighbor struct {
	IP    netip.Addr
	MAC   net.HardwareAddr
	State string // REACHABLE, STALE, DELAY, PROBE, FAILED, INCOMPLETE, PERMANENT, NOARP
}

// ResolveResult là kết quả resolve next-hop.
type ResolveResult struct {
	IPVersion int
	Target    netip.Addr // gateway, hoặc IP cổng kia khi không có gateway
	MAC       net.HardwareAddr
	Source    string // "arp" | "ndp" | "cache"
	Age       time.Duration
}

// PingResult là kết quả ping.
type PingResult struct {
	Addr     netip.Addr
	Sent     int
	Received int
	RTT      []time.Duration
}

// EventType của slow path.
type EventType string

const (
	EventNeighbor EventType = "neighbor_change" // MAC của next-hop đổi / mất
	EventPTB      EventType = "icmp_ptb"        // ICMP frag-needed (v4) / packet-too-big (v6) về cổng
)

// Event là sự kiện slow path.
type Event struct {
	Type      EventType
	Port      hw.PortID
	IPVersion int
	IP        netip.Addr       // neighbor: IP; PTB: IP đích gốc
	MAC       net.HardwareAddr // neighbor: MAC mới (nil = mất)
	MTU       int              // PTB
	Time      time.Time
}

// Service là đường chậm của hai cổng.
type Service interface {
	// Configure đặt MAC, địa chỉ, gateway của cổng p (peer = cấu hình cổng kia, dùng làm next-hop khi không có gateway).
	Configure(p hw.PortID, own, peer port.Config) error
	// Resolve tìm MAC next-hop cho phiên bản IP (ARP / NDP do kernel làm).
	Resolve(ctx context.Context, p hw.PortID, ipVersion int) (ResolveResult, error)
	Ping(ctx context.Context, p hw.PortID, addr netip.Addr, count int) (PingResult, error)
	Neighbors(p hw.PortID) ([]Neighbor, error)
	// Subscribe nhận sự kiện; hủy bằng hàm trả về.
	Subscribe() (<-chan Event, func())
	Close() error
}

// NextHopTarget trả IP cần resolve: gateway nếu có, không thì IP cổng kia.
func NextHopTarget(own, peer port.Config, ipVersion int) (netip.Addr, error) {
	if ipVersion == 6 {
		if !own.IPv6.IsValid() {
			return netip.Addr{}, ErrNotConfigured
		}
		if own.GW6.IsValid() {
			return own.GW6, nil
		}
		if peer.IPv6.IsValid() {
			return peer.IPv6.Addr(), nil
		}
		return netip.Addr{}, ErrNotConfigured
	}
	if !own.IPv4.IsValid() {
		return netip.Addr{}, ErrNotConfigured
	}
	if own.GW4.IsValid() {
		return own.GW4, nil
	}
	if peer.IPv4.IsValid() {
		return peer.IPv4.Addr(), nil
	}
	return netip.Addr{}, ErrNotConfigured
}

// Hub phát sự kiện cho nhiều người đăng ký (không chặn người phát).
type Hub struct {
	subs map[chan Event]struct{}
	mu   chan struct{}
}

// NewHub tạo hub.
func NewHub() *Hub { return &Hub{subs: map[chan Event]struct{}{}, mu: make(chan struct{}, 1)} }

func (h *Hub) lock()   { h.mu <- struct{}{} }
func (h *Hub) unlock() { <-h.mu }

// Subscribe thêm người nhận.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	h.lock()
	h.subs[ch] = struct{}{}
	h.unlock()
	return ch, func() {
		h.lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.unlock()
	}
}

// Publish gửi e cho mọi người nhận; kênh đầy thì bỏ.
func (h *Hub) Publish(e Event) {
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	h.lock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
	h.unlock()
}
