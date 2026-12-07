// Package events giữ vòng đệm sự kiện có số thứ tự của C4 (`06` §5) và phát cho các thuê bao WebSocket.
//
// Engine và daemon gọi Hub.Publish; API đọc qua Since (GET /events?since=n) và Subscribe (GET /ws).
package events

import (
	"encoding/json"
	"sync"
	"time"
)

// Các loại sự kiện của `06` §5.
const (
	TestStarted    = "test_started"
	SizeStarted    = "size_started"
	ProbeDone      = "probe_done"
	TrialStarted   = "trial_started"
	TrialProgress  = "trial_progress"
	TrialDone      = "trial_done"
	SizeDone       = "size_done"
	TestDone       = "test_done"
	LinkChange     = "link_change"
	SpeedChange    = "speed_change"
	ModuleChange   = "module_change"
	NeighborChange = "neighbor_change"
	Warning        = "warning"
	Error          = "error"
	OperatorAction = "operator_action"
)

// Types liệt kê mọi loại hợp lệ, theo thứ tự trong tài liệu.
var Types = []string{TestStarted, SizeStarted, ProbeDone, TrialStarted, TrialProgress, TrialDone, SizeDone, TestDone,
	LinkChange, SpeedChange, ModuleChange, NeighborChange, Warning, Error, OperatorAction}

// DefaultCapacity là kích thước vòng đệm tối thiểu theo `06` §5.
const DefaultCapacity = 4096

// Event là một bản tin: {"seq": n, "type": "...", "t": "<RFC 3339>", "data": {...}}.
type Event struct {
	Seq  uint64          `json:"seq"`
	Type string          `json:"type"`
	T    string          `json:"t"`
	Data json.RawMessage `json:"data"`
}

// Hub là vòng đệm + bộ phát. An toàn cho nhiều goroutine.
type Hub struct {
	mu   sync.Mutex
	buf  []Event
	head int // vị trí ghi kế tiếp
	n    int // số phần tử đang có
	seq  uint64
	subs map[chan Event]struct{}
	now  func() time.Time
}

// NewHub tạo hub với dung lượng capacity (nhỏ hơn DefaultCapacity thì dùng DefaultCapacity).
func NewHub(capacity int) *Hub {
	if capacity < DefaultCapacity {
		capacity = DefaultCapacity
	}
	return &Hub{buf: make([]Event, capacity), subs: map[chan Event]struct{}{}, now: time.Now}
}

// SetClock thay đồng hồ (cho test).
func (h *Hub) SetClock(now func() time.Time) { h.mu.Lock(); h.now = now; h.mu.Unlock() }

// Publish thêm một sự kiện và phát cho mọi thuê bao. data được mã hóa JSON (nil → {}).
// Thuê bao đọc chậm (kênh đầy) bị ngắt; client lấy bù bằng Since.
func (h *Hub) Publish(typ string, data any) Event {
	var raw json.RawMessage
	switch d := data.(type) {
	case nil:
		raw = json.RawMessage(`{}`)
	case json.RawMessage:
		raw = d
	default:
		b, err := json.Marshal(d)
		if err != nil {
			b, _ = json.Marshal(map[string]string{"marshal_error": err.Error()})
		}
		raw = b
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	ev := Event{Seq: h.seq, Type: typ, T: h.now().Format(time.RFC3339Nano), Data: raw}
	h.buf[h.head] = ev
	h.head = (h.head + 1) % len(h.buf)
	if h.n < len(h.buf) {
		h.n++
	}
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
			delete(h.subs, ch)
			close(ch)
		}
	}
	return ev
}

// LastSeq trả seq của sự kiện mới nhất (0 nếu chưa có).
func (h *Hub) LastSeq() uint64 { h.mu.Lock(); defer h.mu.Unlock(); return h.seq }

// Since trả các sự kiện có seq > since còn trong vòng đệm, tăng dần. truncated = true nếu đã mất một số sự kiện
// (since nhỏ hơn sự kiện cũ nhất còn giữ − 1): client nên tải lại trạng thái đầy đủ.
func (h *Hub) Since(since uint64) (evs []Event, truncated bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sinceLocked(since)
}

func (h *Hub) sinceLocked(since uint64) ([]Event, bool) {
	out := []Event{}
	if h.n == 0 {
		return out, false
	}
	oldest := h.seq - uint64(h.n) + 1
	truncated := since+1 < oldest
	start := len(h.buf) + h.head - h.n
	for i := 0; i < h.n; i++ {
		ev := h.buf[(start+i)%len(h.buf)]
		if ev.Seq > since {
			out = append(out, ev)
		}
	}
	return out, truncated
}

// Subscribe trả các sự kiện có seq > since đang có, và một kênh nhận sự kiện mới (không trùng, không hở).
// Gọi cancel khi xong. Kênh bị đóng nếu thuê bao đọc không kịp.
func (h *Hub) Subscribe(since uint64, buffer int) (backlog []Event, truncated bool, ch <-chan Event, cancel func()) {
	if buffer <= 0 {
		buffer = 256
	}
	c := make(chan Event, buffer)
	h.mu.Lock()
	backlog, truncated = h.sinceLocked(since)
	h.subs[c] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	cancel = func() {
		once.Do(func() {
			h.mu.Lock()
			if _, ok := h.subs[c]; ok {
				delete(h.subs, c)
				close(c)
			}
			h.mu.Unlock()
		})
	}
	return backlog, truncated, c, cancel
}
