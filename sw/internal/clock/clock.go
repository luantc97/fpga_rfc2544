// Package clock trừu tượng hóa thời gian để mô phỏng chạy nhanh hơn thời gian thật.
//
// Lớp điều khiển (trial, portmode, slowpath) chỉ chờ qua Clock. Phần cứng thật dùng Real; internal/sim dùng Scaled để
// một trial 30 s chạy trong vài chục ms mà mọi giá trị timebase vẫn đúng đơn vị.
package clock

import (
	"context"
	"sync"
	"time"
)

// Clock là nguồn thời gian và chờ.
type Clock interface {
	Now() time.Time
	// Sleep chờ d (thời gian của Clock), trả ctx.Err() nếu bị hủy.
	Sleep(ctx context.Context, d time.Duration) error
}

// Real là đồng hồ thật.
type Real struct{}

func (Real) Now() time.Time { return time.Now() }

func (Real) Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Scaled chạy nhanh hơn thời gian thật Factor lần: Now tăng Factor giây mỗi giây thật; Sleep(d) chờ d/Factor thật.
type Scaled struct {
	Factor float64
	mu     sync.Mutex
	base   time.Time // thời gian thật lúc tạo
	epoch  time.Time // giá trị Now lúc tạo
}

// NewScaled tạo đồng hồ nhanh gấp factor (≥ 1).
func NewScaled(factor float64) *Scaled {
	if factor < 1 {
		factor = 1
	}
	now := time.Now()
	return &Scaled{Factor: factor, base: now, epoch: now}
}

func (c *Scaled) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	real := time.Since(c.base)
	return c.epoch.Add(time.Duration(float64(real) * c.Factor))
}

func (c *Scaled) Sleep(ctx context.Context, d time.Duration) error {
	return Real{}.Sleep(ctx, time.Duration(float64(d)/c.Factor))
}
