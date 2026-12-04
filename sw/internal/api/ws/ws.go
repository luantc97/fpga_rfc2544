// Package ws là cài đặt WebSocket tối thiểu (RFC 6455) chỉ dùng thư viện chuẩn, đủ cho kênh sự kiện C4:
// server gửi bản tin văn bản, client (tputctl) đọc bản tin văn bản; ping/pong/close xử lý tự động.
// Không hỗ trợ extension (permessage-deflate) hay subprotocol.
package ws

import (
	"bufio"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const guid = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// Opcode của khung.
const (
	opCont  = 0x0
	opText  = 0x1
	opBin   = 0x2
	opClose = 0x8
	opPing  = 0x9
	opPong  = 0xA
)

// MaxMessage là độ dài tối đa một bản tin nhận (client → server chỉ gửi điều khiển nên nhỏ).
const MaxMessage = 1 << 20

// ErrClosed báo kết nối đã đóng.
var ErrClosed = errors.New("ws: closed")

// Conn là một kết nối WebSocket. WriteText an toàn cho nhiều goroutine; ReadMessage chỉ một goroutine.
type Conn struct {
	nc     net.Conn
	br     *bufio.Reader
	client bool // client phải che (mask) khung gửi đi
	wmu    sync.Mutex
	closed bool
}

func acceptKey(key string) string {
	h := sha1.New()
	h.Write([]byte(key + guid))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

func headerHas(h http.Header, name, token string) bool {
	for _, v := range h.Values(name) {
		for _, p := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(p), token) {
				return true
			}
		}
	}
	return false
}

// Accept nâng cấp yêu cầu HTTP thành WebSocket. checkOrigin (có thể nil) quyết định Origin có được nhận không.
func Accept(w http.ResponseWriter, r *http.Request, checkOrigin func(r *http.Request) bool) (*Conn, error) {
	if r.Method != http.MethodGet || !headerHas(r.Header, "Connection", "upgrade") ||
		!headerHas(r.Header, "Upgrade", "websocket") {
		http.Error(w, "websocket upgrade required", http.StatusUpgradeRequired)
		return nil, errors.New("ws: not an upgrade request")
	}
	if r.Header.Get("Sec-WebSocket-Version") != "13" {
		w.Header().Set("Sec-WebSocket-Version", "13")
		http.Error(w, "unsupported websocket version", http.StatusBadRequest)
		return nil, errors.New("ws: bad version")
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	if k, err := base64.StdEncoding.DecodeString(key); err != nil || len(k) != 16 {
		http.Error(w, "bad Sec-WebSocket-Key", http.StatusBadRequest)
		return nil, errors.New("ws: bad key")
	}
	if checkOrigin != nil && !checkOrigin(r) {
		http.Error(w, "origin not allowed", http.StatusForbidden)
		return nil, errors.New("ws: origin not allowed")
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "hijack not supported", http.StatusInternalServerError)
		return nil, errors.New("ws: hijack not supported")
	}
	nc, brw, err := hj.Hijack()
	if err != nil {
		return nil, err
	}
	resp := "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Accept: " + acceptKey(key) + "\r\n\r\n"
	if _, err := brw.WriteString(resp); err != nil {
		nc.Close()
		return nil, err
	}
	if err := brw.Flush(); err != nil {
		nc.Close()
		return nil, err
	}
	_ = nc.SetDeadline(time.Time{})
	return &Conn{nc: nc, br: brw.Reader}, nil
}

// Handshake thực hiện bắt tay phía client trên một kết nối đã mở (TCP, TLS hay Unix). path gồm cả query.
func Handshake(nc net.Conn, host, path string, header http.Header) (*Conn, error) {
	kb := make([]byte, 16)
	if _, err := rand.Read(kb); err != nil {
		return nil, err
	}
	key := base64.StdEncoding.EncodeToString(kb)
	var sb strings.Builder
	fmt.Fprintf(&sb, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n", path, host)
	fmt.Fprintf(&sb, "Sec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n", key)
	for k, vs := range header {
		for _, v := range vs {
			fmt.Fprintf(&sb, "%s: %s\r\n", k, v)
		}
	}
	sb.WriteString("\r\n")
	if _, err := io.WriteString(nc, sb.String()); err != nil {
		return nil, err
	}
	br := bufio.NewReader(nc)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return nil, &HandshakeError{Status: resp.StatusCode, Body: body}
	}
	if resp.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) {
		return nil, errors.New("ws: bad Sec-WebSocket-Accept")
	}
	return &Conn{nc: nc, br: br, client: true}, nil
}

// HandshakeError là phản hồi HTTP khác 101 khi bắt tay (ví dụ 401).
type HandshakeError struct {
	Status int
	Body   []byte
}

func (e *HandshakeError) Error() string {
	return fmt.Sprintf("ws: handshake status %d: %s", e.Status, strings.TrimSpace(string(e.Body)))
}

func (c *Conn) writeFrame(op byte, payload []byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.closed {
		return ErrClosed
	}
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x80|op)
	mask := byte(0)
	if c.client {
		mask = 0x80
	}
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, mask|byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, mask|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, mask|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	data := payload
	if c.client {
		var mk [4]byte
		if _, err := rand.Read(mk[:]); err != nil {
			return err
		}
		hdr = append(hdr, mk[:]...)
		data = make([]byte, n)
		for i := range payload {
			data[i] = payload[i] ^ mk[i&3]
		}
	}
	_ = c.nc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.nc.Write(append(hdr, data...)); err != nil {
		return err
	}
	if op == opClose {
		c.closed = true
	}
	return nil
}

// WriteText gửi một bản tin văn bản.
func (c *Conn) WriteText(b []byte) error { return c.writeFrame(opText, b) }

// Ping gửi khung ping.
func (c *Conn) Ping() error { return c.writeFrame(opPing, nil) }

// Close gửi khung close (mã 1000) rồi đóng kết nối.
func (c *Conn) Close() error {
	_ = c.writeFrame(opClose, []byte{0x03, 0xE8})
	return c.nc.Close()
}

// SetReadDeadline đặt hạn đọc.
func (c *Conn) SetReadDeadline(t time.Time) error { return c.nc.SetReadDeadline(t) }

// ReadMessage đọc bản tin dữ liệu kế tiếp (văn bản hoặc nhị phân), tự trả lời ping và close.
func (c *Conn) ReadMessage() ([]byte, error) {
	var msg []byte
	var started bool
	for {
		fin, op, payload, err := c.readFrame()
		if err != nil {
			return nil, err
		}
		switch op {
		case opPing:
			_ = c.writeFrame(opPong, payload)
			continue
		case opPong:
			continue
		case opClose:
			_ = c.writeFrame(opClose, payload[:min(len(payload), 2)])
			c.nc.Close()
			return nil, io.EOF
		case opText, opBin:
			if started {
				return nil, errors.New("ws: unexpected data frame in fragmented message")
			}
			started = true
			msg = append(msg[:0], payload...)
		case opCont:
			if !started {
				return nil, errors.New("ws: continuation without start")
			}
			msg = append(msg, payload...)
		default:
			return nil, fmt.Errorf("ws: unknown opcode %d", op)
		}
		if len(msg) > MaxMessage {
			return nil, errors.New("ws: message too large")
		}
		if fin {
			return msg, nil
		}
	}
}

func (c *Conn) readFrame() (fin bool, op byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(c.br, h[:]); err != nil {
		return
	}
	fin = h[0]&0x80 != 0
	if h[0]&0x70 != 0 {
		err = errors.New("ws: reserved bits set")
		return
	}
	op = h[0] & 0x0F
	masked := h[1]&0x80 != 0
	if masked == c.client { // server nhận khung phải có mask; client nhận khung không có mask
		err = errors.New("ws: bad mask bit")
		return
	}
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(c.br, b[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if op >= 0x8 && (n > 125 || !fin) {
		err = errors.New("ws: bad control frame")
		return
	}
	if n > MaxMessage {
		err = errors.New("ws: frame too large")
		return
	}
	var mk [4]byte
	if masked {
		if _, err = io.ReadFull(c.br, mk[:]); err != nil {
			return
		}
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(c.br, payload); err != nil {
		return
	}
	if masked {
		for i := range payload {
			payload[i] ^= mk[i&3]
		}
	}
	return
}
