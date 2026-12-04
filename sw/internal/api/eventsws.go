package api

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/events"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/ws"
)

// EventsPage là thân GET /events?since=n.
type EventsPage struct {
	Events    []events.Event `json:"events"`
	LastSeq   uint64         `json:"last_seq"`
	Truncated bool           `json:"truncated"` // true: đã mất sự kiện cũ hơn vòng đệm, nên tải lại trạng thái
}

func parseSince(w http.ResponseWriter, r *http.Request) (uint64, bool) {
	v := r.URL.Query().Get("since")
	if v == "" {
		return 0, true
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil {
		writeErr(w, http.StatusBadRequest, CodeBadRequest, "since phải là số nguyên không âm",
			FieldError{Path: "since", Message: "số nguyên ≥ 0"})
		return 0, false
	}
	return n, true
}

func (s *Server) eventsSince(w http.ResponseWriter, r *http.Request) {
	since, ok := parseSince(w, r)
	if !ok {
		return
	}
	evs, trunc := s.cfg.Hub.Since(since)
	writeJSON(w, http.StatusOK, EventsPage{Events: evs, LastSeq: s.cfg.Hub.LastSeq(), Truncated: trunc})
}

// WSPingInterval là chu kỳ ping giữ kết nối WebSocket.
var WSPingInterval = 30 * time.Second

// sameOrigin chấp nhận yêu cầu không có Origin (CLI) hoặc Origin cùng host (trình duyệt).
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

// websocket phục vụ GET /ws[?since=n]: gửi các sự kiện seq > since còn trong vòng đệm rồi sự kiện mới.
// Nếu since đã rơi khỏi vòng đệm, bản tin đầu có type "resync" để client tải lại trạng thái.
func (s *Server) websocket(w http.ResponseWriter, r *http.Request) {
	since, ok := parseSince(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("since") == "" {
		since = s.cfg.Hub.LastSeq() // không có since: chỉ nhận sự kiện mới
	}
	c, err := ws.Accept(w, r, sameOrigin)
	if err != nil {
		return
	}
	defer c.Close()
	backlog, trunc, ch, cancel := s.cfg.Hub.Subscribe(since, 1024)
	defer cancel()

	// Đọc từ client chỉ để xử lý ping/close và phát hiện mất kết nối.
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			if _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	}()
	send := func(ev events.Event) bool {
		b, _ := json.Marshal(ev)
		return c.WriteText(b) == nil
	}
	if trunc {
		b, _ := json.Marshal(map[string]any{"seq": 0, "type": "resync", "t": time.Now().Format(time.RFC3339Nano),
			"data": map[string]any{"reason": "since đã rơi khỏi vòng đệm", "last_seq": s.cfg.Hub.LastSeq()}})
		if c.WriteText(b) != nil {
			return
		}
	}
	for _, ev := range backlog {
		if !send(ev) {
			return
		}
	}
	tick := time.NewTicker(WSPingInterval)
	defer tick.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok { // đọc không kịp: đóng để client lấy bù bằng /events?since
				return
			}
			if !send(ev) {
				return
			}
		case <-tick.C:
			if c.Ping() != nil {
				return
			}
		case <-gone:
			return
		case <-r.Context().Done():
			return
		}
	}
}
