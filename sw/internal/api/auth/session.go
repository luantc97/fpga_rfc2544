package auth

import (
	"encoding/json"
	"io"
	"os"
	"sync"
	"time"
)

// DefaultIdle là thời gian hết hạn phiên khi không hoạt động (SEC-05).
const DefaultIdle = 8 * time.Hour

// Session là một phiên đăng nhập bằng cookie.
type Session struct {
	ID         string
	User       string
	Role       Role
	MustChange bool
	Created    time.Time
	LastSeen   time.Time
}

// Sessions giữ phiên trong bộ nhớ (khởi động lại daemon thì phải đăng nhập lại).
type Sessions struct {
	mu   sync.Mutex
	m    map[string]*Session
	idle time.Duration
	now  func() time.Time
}

// NewSessions tạo bộ phiên; idle ≤ 0 dùng DefaultIdle.
func NewSessions(idle time.Duration) *Sessions {
	if idle <= 0 {
		idle = DefaultIdle
	}
	return &Sessions{m: map[string]*Session{}, idle: idle, now: time.Now}
}

// SetClock thay đồng hồ (cho test).
func (s *Sessions) SetClock(now func() time.Time) { s.mu.Lock(); s.now = now; s.mu.Unlock() }

// Idle trả thời gian hết hạn.
func (s *Sessions) Idle() time.Duration { return s.idle }

// New tạo phiên mới cho u.
func (s *Sessions) New(u User) Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for id, old := range s.m { // dọn phiên đã hết hạn để bộ nhớ không tăng mãi
		if now.Sub(old.LastSeen) > s.idle {
			delete(s.m, id)
		}
	}
	ss := &Session{ID: randHex(32), User: u.Name, Role: u.Role, MustChange: u.MustChange, Created: now, LastSeen: now}
	s.m[ss.ID] = ss
	return *ss
}

// Get tìm phiên còn hạn và gia hạn nó.
func (s *Sessions) Get(id string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ss, ok := s.m[id]
	if !ok {
		return Session{}, false
	}
	now := s.now()
	if now.Sub(ss.LastSeen) > s.idle {
		delete(s.m, id)
		return Session{}, false
	}
	ss.LastSeen = now
	return *ss, true
}

// Delete xóa một phiên.
func (s *Sessions) Delete(id string) { s.mu.Lock(); delete(s.m, id); s.mu.Unlock() }

// DeleteUser xóa mọi phiên của một tài khoản trừ phiên keep (khi đổi mật khẩu, đổi vai trò, xóa tài khoản).
func (s *Sessions) DeleteUser(name, keep string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ss := range s.m {
		if ss.User == name && id != keep {
			delete(s.m, id)
		}
	}
}

// Update sửa vai trò / cờ bắt đổi của mọi phiên thuộc một tài khoản.
func (s *Sessions) Update(u User) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ss := range s.m {
		if ss.User == u.Name {
			ss.Role = u.Role
			ss.MustChange = u.MustChange
		}
	}
}

// Limiter khóa đăng nhập theo địa chỉ sau MaxFails lần sai liên tiếp (SEC-06).
type Limiter struct {
	MaxFails int
	Lock     time.Duration
	mu       sync.Mutex
	m        map[string]*limitRec
	now      func() time.Time
}

type limitRec struct {
	fails int
	last  time.Time
	until time.Time
}

// NewLimiter tạo bộ khóa 5 lần / 5 phút.
func NewLimiter() *Limiter {
	return &Limiter{MaxFails: 5, Lock: 5 * time.Minute, m: map[string]*limitRec{}, now: time.Now}
}

// SetClock thay đồng hồ (cho test).
func (l *Limiter) SetClock(now func() time.Time) { l.mu.Lock(); l.now = now; l.mu.Unlock() }

// Check trả thời gian còn bị khóa (0 = được thử).
func (l *Limiter) Check(addr string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.m[addr]
	if !ok {
		return 0
	}
	if d := r.until.Sub(l.now()); d > 0 {
		return d
	}
	if !r.until.IsZero() { // hết khóa: đếm lại từ đầu
		delete(l.m, addr)
	}
	return 0
}

// Fail ghi một lần sai; trả true nếu lần này làm địa chỉ bị khóa.
func (l *Limiter) Fail(addr string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.m) > 4096 { // dọn địa chỉ lâu không sai và đã hết khóa
		for a, x := range l.m {
			if now.Sub(x.last) > l.Lock && now.After(x.until) {
				delete(l.m, a)
			}
		}
	}
	r, ok := l.m[addr]
	if !ok {
		r = &limitRec{}
		l.m[addr] = r
	}
	r.fails++
	r.last = now
	if r.fails >= l.MaxFails {
		r.until = now.Add(l.Lock)
		return true
	}
	return false
}

// Success xóa bộ đếm sai của địa chỉ.
func (l *Limiter) Success(addr string) { l.mu.Lock(); delete(l.m, addr); l.mu.Unlock() }

// AuditEvent là một dòng nhật ký kiểm toán (SEC-09). Không bao giờ chứa mật khẩu hay token.
type AuditEvent struct {
	T       string         `json:"t"`
	Action  string         `json:"action"` // login_ok, login_fail, logout, password_change, user_put, user_delete, ...
	User    string         `json:"user,omitempty"`
	Remote  string         `json:"remote,omitempty"`
	Outcome string         `json:"outcome"` // ok | fail
	Detail  map[string]any `json:"detail,omitempty"`
}

// Auditor ghi nhật ký kiểm toán.
type Auditor interface {
	Audit(ev AuditEvent)
}

// JSONLAudit ghi mỗi sự kiện một dòng JSON vào w (ví dụ file /var/log/tputd/audit.log).
type JSONLAudit struct {
	mu  sync.Mutex
	w   io.Writer
	now func() time.Time
}

// NewJSONLAudit tạo bộ ghi vào w.
func NewJSONLAudit(w io.Writer) *JSONLAudit { return &JSONLAudit{w: w, now: time.Now} }

// OpenAuditFile mở file nhật ký (nối thêm, quyền 0600).
func OpenAuditFile(path string) (*JSONLAudit, *os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, nil, err
	}
	return NewJSONLAudit(f), f, nil
}

// Audit ghi một sự kiện.
func (a *JSONLAudit) Audit(ev AuditEvent) {
	if ev.T == "" {
		ev.T = a.now().UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(ev)
	if err != nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	_, _ = a.w.Write(append(b, '\n'))
}
