package events

import (
	"encoding/json"
	"testing"
	"time"
)

func TestHubSinceAndWrap(t *testing.T) {
	h := NewHub(10) // nhỏ hơn mặc định → dùng 4096
	h.SetClock(func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) })
	if evs, tr := h.Since(0); len(evs) != 0 || tr {
		t.Fatal("hub rỗng")
	}
	e := h.Publish(Warning, map[string]int{"a": 1})
	if e.Seq != 1 || e.T != "2026-12-04T10:00:00Z" || string(e.Data) != `{"a":1}` {
		t.Fatalf("%+v", e)
	}
	h.Publish(Warning, nil)
	h.Publish(Warning, json.RawMessage(`{"x":2}`))
	h.Publish(Warning, func() {}) // không mã hóa được → vẫn có sự kiện
	if evs, _ := h.Since(1); len(evs) != 3 || evs[0].Seq != 2 || string(evs[1].Data) != `{"x":2}` {
		t.Fatalf("since: %+v", evs)
	}
	for i := 0; i < DefaultCapacity; i++ {
		h.Publish(TrialProgress, nil)
	}
	evs, tr := h.Since(0)
	if !tr || len(evs) != DefaultCapacity || evs[0].Seq != 5 || evs[len(evs)-1].Seq != h.LastSeq() {
		t.Fatalf("tràn: tr=%v n=%d first=%d", tr, len(evs), evs[0].Seq)
	}
	if _, tr := h.Since(4); tr {
		t.Fatal("since = oldest-1 không phải mất")
	}
	if evs, tr := h.Since(h.LastSeq()); len(evs) != 0 || tr {
		t.Fatal("since = last")
	}
}

func TestSubscribe(t *testing.T) {
	h := NewHub(0)
	h.Publish(Warning, nil)
	back, _, ch, cancel := h.Subscribe(0, 2)
	if len(back) != 1 {
		t.Fatal(back)
	}
	h.Publish(LinkChange, nil)
	if ev := <-ch; ev.Type != LinkChange || ev.Seq != 2 {
		t.Fatalf("%+v", ev)
	}
	// Thuê bao chậm bị ngắt (kênh đóng) thay vì chặn Publish.
	h.Publish(Warning, nil)
	h.Publish(Warning, nil)
	h.Publish(Warning, nil)
	n := 0
	for range ch {
		n++
	}
	if n != 2 {
		t.Fatalf("nhận %d trước khi bị ngắt", n)
	}
	cancel()
	cancel() // gọi hai lần an toàn
	_, _, ch2, cancel2 := h.Subscribe(h.LastSeq(), 0)
	cancel2()
	if _, ok := <-ch2; ok {
		t.Fatal("kênh phải đóng sau cancel")
	}
	if len(Types) != 15 {
		t.Fatalf("06 §5 có 15 loại sự kiện, có %d", len(Types))
	}
}
