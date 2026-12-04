// Package apiclient là client Go của REST API + WebSocket C4, dùng cho tputctl (và test).
//
// Hai cách nối: socket Unix của daemon trên chính thiết bị (chỉ root, không cần đăng nhập), hoặc HTTPS từ PC với
// token API (SEC-07). Chứng chỉ tự ký được chấp nhận bằng --cacert, --fingerprint (SHA-256 của chứng chỉ) hoặc
// --insecure.
package apiclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/ws"
)

// DefaultSocket là socket Unix mặc định của tputd.
const DefaultSocket = "/run/tputd.sock"

// Prefix là gốc REST API.
const Prefix = "/api/v1"

// Options cấu hình client.
type Options struct {
	Addr        string // "https://máy[:cổng]" hoặc "http://..." (chỉ test); rỗng = socket Unix
	Socket      string // đường dẫn socket Unix; rỗng = DefaultSocket
	Token       string // token API cho kết nối mạng
	CACert      string // file PEM để tin chứng chỉ server
	Fingerprint string // SHA-256 hex của chứng chỉ server (có thể có dấu ':')
	Insecure    bool   // bỏ kiểm chứng chỉ (không khuyến khích)
	Timeout     time.Duration
}

// Client gọi API.
type Client struct {
	base    string
	host    string
	hc      *http.Client
	token   string
	dial    func(ctx context.Context) (net.Conn, error) // cho WebSocket
	useTLS  bool
	tlsConf *tls.Config
}

// Error là lỗi `{"error": {...}}` của API.
type Error struct {
	Status  int          `json:"-"`
	Code    string       `json:"code"`
	Message string       `json:"message"`
	Fields  []FieldError `json:"fields,omitempty"`
}

// FieldError là lỗi gắn đường dẫn trường.
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s (HTTP %d): %s", e.Code, e.Status, e.Message)
	for _, f := range e.Fields {
		fmt.Fprintf(&sb, "\n  %s: %s", f.Path, f.Message)
	}
	return sb.String()
}

// New tạo client.
func New(o Options) (*Client, error) {
	if o.Timeout == 0 {
		o.Timeout = 10 * time.Minute // hiệu chuẩn, selftest có thể lâu
	}
	c := &Client{token: o.Token}
	if o.Addr == "" {
		sock := o.Socket
		if sock == "" {
			sock = DefaultSocket
		}
		dial := func(ctx context.Context) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}
		c.base, c.host, c.dial = "http://tputd", "tputd", dial
		c.hc = &http.Client{Timeout: o.Timeout, Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) }}}
		return c, nil
	}
	u, err := url.Parse(strings.TrimRight(o.Addr, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("--addr phải dạng https://máy[:cổng], nhận %q", o.Addr)
	}
	c.base, c.host = u.Scheme+"://"+u.Host, u.Host
	tr := &http.Transport{Proxy: nil}
	if u.Scheme == "https" {
		c.useTLS = true
		tc := &tls.Config{MinVersion: tls.VersionTLS12}
		switch {
		case o.Fingerprint != "":
			want := strings.ToLower(strings.ReplaceAll(o.Fingerprint, ":", ""))
			tc.InsecureSkipVerify = true // thay bằng so dấu vân tay ngay dưới
			tc.VerifyConnection = func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return errors.New("server không gửi chứng chỉ")
				}
				sum := sha256.Sum256(cs.PeerCertificates[0].Raw)
				if got := hex.EncodeToString(sum[:]); got != want {
					return fmt.Errorf("dấu vân tay chứng chỉ %s khác --fingerprint", got)
				}
				return nil
			}
		case o.CACert != "":
			pem, err := os.ReadFile(o.CACert)
			if err != nil {
				return nil, err
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				return nil, fmt.Errorf("%s không chứa chứng chỉ PEM", o.CACert)
			}
			tc.RootCAs = pool
		case o.Insecure:
			tc.InsecureSkipVerify = true
		}
		tr.TLSClientConfig = tc
		c.tlsConf = tc
	}
	c.hc = &http.Client{Timeout: o.Timeout, Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	host := u.Host
	if u.Port() == "" {
		if c.useTLS {
			host = net.JoinHostPort(u.Hostname(), "443")
		} else {
			host = net.JoinHostPort(u.Hostname(), "80")
		}
	}
	c.dial = func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		if c.useTLS {
			td := tls.Dialer{NetDialer: &d, Config: c.tlsConf.Clone()}
			return td.DialContext(ctx, "tcp", host)
		}
		return d.DialContext(ctx, "tcp", host)
	}
	return c, nil
}

func (c *Client) header(h http.Header) {
	h.Set("X-Requested-With", "tputctl")
	if c.token != "" {
		h.Set("Authorization", "Bearer "+c.token)
	}
}

// Response là phản hồi thô.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Raw gửi yêu cầu với thân sẵn có; trả *Error nếu mã ≥ 400.
func (c *Client) Raw(ctx context.Context, method, path, contentType string, body io.Reader) (*Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+Prefix+path, body)
	if err != nil {
		return nil, err
	}
	c.header(req.Header)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	r := &Response{Status: resp.StatusCode, Header: resp.Header, Body: b}
	if resp.StatusCode >= 400 {
		var env struct {
			Error *Error `json:"error"`
		}
		if json.Unmarshal(b, &env) == nil && env.Error != nil {
			env.Error.Status = resp.StatusCode
			return r, env.Error
		}
		return r, &Error{Status: resp.StatusCode, Code: "http", Message: strings.TrimSpace(string(b))}
	}
	return r, nil
}

// Do gửi in (nil = không có thân; json.RawMessage gửi nguyên) và giải mã phản hồi vào out (nil = bỏ). Trả thân thô.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) (json.RawMessage, error) {
	var body io.Reader
	ct := ""
	if in != nil {
		var b []byte
		if raw, ok := in.(json.RawMessage); ok {
			b = raw
		} else {
			var err error
			if b, err = json.Marshal(in); err != nil {
				return nil, err
			}
		}
		body, ct = bytes.NewReader(b), "application/json"
	}
	r, err := c.Raw(ctx, method, path, ct, body)
	if err != nil {
		return nil, err
	}
	if out != nil && len(r.Body) > 0 {
		if err := json.Unmarshal(r.Body, out); err != nil {
			return r.Body, fmt.Errorf("giải mã phản hồi %s %s: %w", method, path, err)
		}
	}
	return r.Body, nil
}

// Upload tải lên một file cấu hình bằng multipart.
func (c *Client) Upload(ctx context.Context, filename string, data []byte, onConflict string) (json.RawMessage, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return nil, err
	}
	fw.Write(data)
	mw.Close()
	q := ""
	if onConflict != "" {
		q = "?on_conflict=" + url.QueryEscape(onConflict)
	}
	r, err := c.Raw(ctx, http.MethodPost, "/configs/upload"+q, mw.FormDataContentType(), &buf)
	if err != nil {
		return nil, err
	}
	return r.Body, nil
}

// Event là một bản tin sự kiện.
type Event struct {
	Seq  uint64          `json:"seq"`
	Type string          `json:"type"`
	T    string          `json:"t"`
	Data json.RawMessage `json:"data"`
}

// Events mở WebSocket /ws?since=since và gọi fn cho mỗi sự kiện cho tới khi fn trả false, ctx hủy hoặc lỗi.
// Khi mất kết nối, tự nối lại và lấy bù theo seq (gọi lại /ws?since=<seq cuối>).
func (c *Client) Events(ctx context.Context, since uint64, fn func(Event) bool) error {
	last := since
	backoff := 500 * time.Millisecond
	for {
		cont, err := c.eventsOnce(ctx, &last, fn)
		if !cont || ctx.Err() != nil {
			return ctx.Err()
		}
		var he *ws.HandshakeError
		if errors.As(err, &he) && he.Status < 500 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < 5*time.Second {
			backoff *= 2
		}
	}
}

func (c *Client) eventsOnce(ctx context.Context, last *uint64, fn func(Event) bool) (bool, error) {
	nc, err := c.dial(ctx)
	if err != nil {
		return true, err
	}
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()
	h := http.Header{}
	c.header(h)
	h.Del("X-Requested-With")
	conn, err := ws.Handshake(nc, c.host, fmt.Sprintf("%s/ws?since=%d", Prefix, *last), h)
	if err != nil {
		nc.Close()
		return true, err
	}
	defer conn.Close()
	for {
		msg, err := conn.ReadMessage()
		if err != nil {
			return true, err
		}
		var ev Event
		if json.Unmarshal(msg, &ev) != nil {
			continue
		}
		if ev.Seq > *last {
			*last = ev.Seq
		}
		if !fn(ev) {
			return false, nil
		}
	}
}
