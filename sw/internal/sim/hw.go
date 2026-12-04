package sim

// Tiện ích dựng lớp phần cứng mô phỏng đầy đủ (cho `tputd -sim`, engine và API test).
//
// Ví dụ:
//
//	sys, err := sim.NewSystem(sim.Options{}, sim.SetupDefault)
//	defer sys.Close()
//	var h hw.HW = sys.HW // engine chỉ dùng hw.HW
//	sys.Dev.SetDUT(sim.P1toP2, sim.DUT{CapacityPct: 64, BufferFrames: 500, LatencyNs: 3000})

import (
	"context"
	"fmt"

	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

// System là thiết bị mô phỏng + slow path mô phỏng + lớp phần cứng thật (device) chạy trên chúng.
type System struct {
	Dev  *Device        // phần cứng mô phỏng: đổi DUT, rút cáp, reset DUT…
	Slow *SlowPath      // slow path mô phỏng
	HW   *device.Device // cài đặt C6 (hw.HW) + thao tác quản trị cổng
}

// Setup là bước chuẩn bị sau khi tạo (đặt IP, resolve, apply).
type Setup func(ctx context.Context, s *System) error

// SetupDefault đặt IPv4/IPv6 mặc định cho hai cổng (cùng subnet qua DUT router 10.0.k.1, 2001:db8:k::1),
// resolve và apply next-hop cho cả hai phiên bản IP, để engine chạy bài đo được ngay.
func SetupDefault(ctx context.Context, s *System) error {
	str := func(v string) *string { return &v }
	cfgs := map[hw.PortID]device.PortUpdate{
		hw.P1: {IPv4: str("10.0.1.10/24"), GW4: str("10.0.1.1"), IPv6: str("2001:db8:1::10/64"), GW6: str("2001:db8:1::1")},
		hw.P2: {IPv4: str("10.0.2.10/24"), GW4: str("10.0.2.1"), IPv6: str("2001:db8:2::10/64"), GW6: str("2001:db8:2::1")},
	}
	for _, p := range hw.Ports {
		if _, err := s.HW.SetPortConfig(ctx, p, cfgs[p]); err != nil {
			return fmt.Errorf("sim setup %s: %w", p, err)
		}
	}
	for _, p := range hw.Ports {
		for _, v := range []int{4, 6} {
			if _, err := s.HW.Resolve(ctx, p, v); err != nil {
				return fmt.Errorf("sim setup resolve %s v%d: %w", p, v, err)
			}
			if _, err := s.HW.Apply(p, v, nil); err != nil {
				return fmt.Errorf("sim setup apply %s v%d: %w", p, v, err)
			}
		}
	}
	return nil
}

// NewSystem tạo hệ mô phỏng. setup có thể nil.
func NewSystem(o Options, setup Setup) (*System, error) {
	dev := New(o)
	slow := NewSlowPath(dev)
	h, err := device.New(device.Options{HAL: dev, Clock: dev.Clock(), SlowPath: slow, ModuleIO: dev, Simulated: true})
	if err != nil {
		return nil, err
	}
	s := &System{Dev: dev, Slow: slow, HW: h}
	if setup != nil {
		if err := setup(context.Background(), s); err != nil {
			h.Close()
			return nil, err
		}
	}
	return s, nil
}

// Close dừng lớp phần cứng.
func (s *System) Close() error { return s.HW.Close() }

var _ hw.HW = (*device.Device)(nil)
