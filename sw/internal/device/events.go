package device

import (
	"sync"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

// eventHub phát hw.Event cho nhiều người đăng ký; kênh đầy thì bỏ sự kiện của người đó.
type eventHub struct {
	mu   sync.Mutex
	subs map[chan hw.Event]struct{}
}

func newEventHub() *eventHub { return &eventHub{subs: map[chan hw.Event]struct{}{}} }

func (h *eventHub) subscribe() (<-chan hw.Event, func()) {
	ch := make(chan hw.Event, 256)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, ch)
			close(ch)
			h.mu.Unlock()
		})
	}
}

func (h *eventHub) publish(e hw.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
