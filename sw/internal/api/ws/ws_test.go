package ws

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func pair(t *testing.T, onServer func(*Conn)) (*Conn, func()) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Accept(w, r, nil)
		if err != nil {
			return
		}
		onServer(c)
	}))
	nc, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Handshake(nc, "x", "/ws", http.Header{"X-Test": {"1"}})
	if err != nil {
		t.Fatal(err)
	}
	return c, srv.Close
}

func TestEchoSizesAndPing(t *testing.T) {
	c, done := pair(t, func(s *Conn) {
		defer s.Close()
		for {
			m, err := s.ReadMessage()
			if err != nil {
				return
			}
			if err := s.Ping(); err != nil {
				return
			}
			s.WriteText(m)
		}
	})
	defer done()
	for _, n := range []int{0, 1, 125, 126, 65535, 65536, 200000} {
		msg := bytes.Repeat([]byte("á"), n/2+1)[:n]
		if err := c.WriteText(msg); err != nil {
			t.Fatal(err)
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		got, err := c.ReadMessage() // ping của server được trả pong tự động và bỏ qua
		if err != nil || !bytes.Equal(got, msg) {
			t.Fatalf("n=%d: %v len=%d", n, err, len(got))
		}
	}
	c.Close()
	if err := c.WriteText([]byte("x")); err != ErrClosed {
		t.Fatalf("sau Close: %v", err)
	}
}

func TestServerCloseEOF(t *testing.T) {
	c, done := pair(t, func(s *Conn) { s.WriteText([]byte("bye")); s.Close() })
	defer done()
	if m, _ := c.ReadMessage(); string(m) != "bye" {
		t.Fatal(string(m))
	}
	if _, err := c.ReadMessage(); err == nil {
		t.Fatal("phải EOF sau close")
	}
}

// Khung thô từ client: phân mảnh, thiếu mask, bit dự trữ, control quá dài.
func TestRawFrames(t *testing.T) {
	got := make(chan string, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := Accept(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		m, err := c.ReadMessage()
		if err != nil {
			got <- "err:" + err.Error()
			return
		}
		got <- string(m)
	}))
	defer srv.Close()
	send := func(frames ...[]byte) string {
		nc, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
		if err != nil {
			t.Fatal(err)
		}
		defer nc.Close()
		if _, err := Handshake(nc, "x", "/", nil); err != nil {
			t.Fatal(err)
		}
		for _, f := range frames {
			nc.Write(f)
		}
		select {
		case s := <-got:
			return s
		case <-time.After(3 * time.Second):
			t.Fatal("timeout")
		}
		return ""
	}
	mask := func(fin bool, op byte, p string) []byte {
		b0 := op
		if fin {
			b0 |= 0x80
		}
		k := []byte{1, 2, 3, 4}
		out := []byte{b0, 0x80 | byte(len(p))}
		out = append(out, k...)
		for i := range p {
			out = append(out, p[i]^k[i&3])
		}
		return out
	}
	if s := send(mask(false, opText, "ab"), mask(true, opPing, ""), mask(true, opCont, "cd")); s != "abcd" {
		t.Fatalf("phân mảnh: %s", s)
	}
	if s := send([]byte{0x81, 0x01, 'a'}); !strings.HasPrefix(s, "err:") {
		t.Fatalf("thiếu mask: %s", s)
	}
	if s := send([]byte{0xC1, 0x80, 0, 0, 0, 0}); !strings.Contains(s, "reserved") {
		t.Fatalf("RSV: %s", s)
	}
	if s := send(mask(false, opPing, "x")); !strings.Contains(s, "control") {
		t.Fatalf("control phân mảnh: %s", s)
	}
	if s := send(mask(true, opCont, "x")); !strings.Contains(s, "continuation") {
		t.Fatalf("cont đầu: %s", s)
	}
	if s := send(mask(true, 0x3, "x")); !strings.Contains(s, "opcode") {
		t.Fatalf("opcode lạ: %s", s)
	}
	if s := send([]byte{0x81, 0xFF, 0, 0, 0, 0, 0x10, 0, 0, 0}); !strings.Contains(s, "too large") {
		t.Fatalf("quá lớn: %s", s)
	}
}

func TestAcceptRejects(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Accept(w, r, func(r *http.Request) bool { return r.Header.Get("Origin") == "" })
	}))
	defer srv.Close()
	do := func(h map[string]string) int {
		rq, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
		for k, v := range h {
			rq.Header.Set(k, v)
		}
		rs, err := http.DefaultClient.Do(rq)
		if err != nil {
			t.Fatal(err)
		}
		rs.Body.Close()
		return rs.StatusCode
	}
	base := map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13",
		"Sec-WebSocket-Key": "dGhlIHNhbXBsZSBub25jZQ=="}
	if c := do(nil); c != http.StatusUpgradeRequired {
		t.Fatalf("không upgrade: %d", c)
	}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}
	if c := do(with("Sec-WebSocket-Version", "8")); c != 400 {
		t.Fatalf("version: %d", c)
	}
	if c := do(with("Sec-WebSocket-Key", "short")); c != 400 {
		t.Fatalf("key: %d", c)
	}
	if c := do(with("Origin", "https://evil.example")); c != 403 {
		t.Fatalf("origin: %d", c)
	}
	// RFC 6455 §1.3: khóa mẫu.
	if acceptKey("dGhlIHNhbXBsZSBub25jZQ==") != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatal("acceptKey sai")
	}
	// Handshake nhận mã khác 101.
	nc, _ := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	defer nc.Close()
	_, err := Handshake(nc, "x", "/", http.Header{"Origin": {"https://evil.example"}})
	if he, ok := err.(*HandshakeError); !ok || he.Status != 403 {
		t.Fatalf("handshake 403: %v", err)
	}
	_ = bufio.NewReader
}
