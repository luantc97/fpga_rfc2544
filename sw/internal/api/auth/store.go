// Package auth giữ tài khoản, token API, phiên đăng nhập, khóa đăng nhập và nhật ký kiểm toán cho C4
// (`06` §7, SEC-02…SEC-07, SEC-09, SEC-11).
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Role là vai trò của tài khoản hoặc token.
type Role string

const (
	Viewer   Role = "viewer"
	Operator Role = "operator"
	Admin    Role = "admin"
)

func (r Role) level() int {
	switch r {
	case Viewer:
		return 1
	case Operator:
		return 2
	case Admin:
		return 3
	}
	return 0
}

// Valid cho biết r là một trong ba vai trò.
func (r Role) Valid() bool { return r.level() > 0 }

// AtLeast cho biết r có đủ quyền của need không (admin ⊃ operator ⊃ viewer).
func (r Role) AtLeast(need Role) bool { return r.level() >= need.level() && r.Valid() }

// Lỗi của Store.
var (
	ErrBadCredentials = errors.New("tên hoặc mật khẩu sai")
	ErrNoUser         = errors.New("không có tài khoản này")
	ErrLastAdmin      = errors.New("không được xóa hoặc hạ quyền tài khoản admin cuối cùng")
	ErrWeakPassword   = errors.New("mật khẩu phải dài ít nhất 8 ký tự")
	ErrBadName        = errors.New("tên tài khoản chỉ gồm a-z, 0-9, '.', '_', '-', dài 1…32")
	ErrBadRole        = errors.New("vai trò phải là viewer, operator hoặc admin")
	ErrNoToken        = errors.New("không có token này")
)

// MinPasswordLen là độ dài mật khẩu tối thiểu.
const MinPasswordLen = 8

// DefaultBcryptCost thỏa SEC-04 (≥ 10).
const DefaultBcryptCost = 10

var nameRe = regexp.MustCompile(`^[a-z0-9._-]{1,32}$`)

type userRec struct {
	Name       string    `json:"name"`
	Role       Role      `json:"role"`
	Hash       string    `json:"hash"`
	MustChange bool      `json:"must_change_password"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type tokenRec struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Role      Role      `json:"role"`
	Hash      string    `json:"hash"` // sha256 hex của phần bí mật
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

type fileData struct {
	Users  []userRec  `json:"users"`
	Tokens []tokenRec `json:"tokens"`
}

// User là thông tin công khai của một tài khoản (không có băm).
type User struct {
	Name       string    `json:"name"`
	Role       Role      `json:"role"`
	MustChange bool      `json:"must_change_password"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Token là thông tin công khai của một token API.
type Token struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Role      Role      `json:"role"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// Store lưu tài khoản và token trong một file JSON (quyền 0600). An toàn cho nhiều goroutine.
type Store struct {
	path   string
	cost   int
	mu     sync.Mutex
	users  map[string]*userRec
	tokens map[string]*tokenRec
	now    func() time.Time
}

// Open mở (hoặc tạo) kho tài khoản ở path. Nếu file chưa có, tạo tài khoản "admin" với mật khẩu ngẫu nhiên, bắt
// buộc đổi ở lần đăng nhập đầu (SEC-03), và trả mật khẩu đó để daemon in ra console. path rỗng = chỉ trong bộ nhớ.
func Open(path string, cost int) (s *Store, initialAdminPassword string, err error) {
	if cost < DefaultBcryptCost {
		cost = DefaultBcryptCost
	}
	s = &Store{path: path, cost: cost, users: map[string]*userRec{}, tokens: map[string]*tokenRec{}, now: time.Now}
	if path != "" {
		b, rerr := os.ReadFile(path)
		switch {
		case rerr == nil:
			var fd fileData
			if err := json.Unmarshal(b, &fd); err != nil {
				return nil, "", fmt.Errorf("auth: đọc %s: %w", path, err)
			}
			for i := range fd.Users {
				u := fd.Users[i]
				s.users[u.Name] = &u
			}
			for i := range fd.Tokens {
				t := fd.Tokens[i]
				s.tokens[t.ID] = &t
			}
		case !errors.Is(rerr, os.ErrNotExist):
			return nil, "", rerr
		}
	}
	if len(s.users) == 0 {
		pw := RandomPassword()
		if err := s.putUserLocked("admin", Admin, &pw, true); err != nil {
			return nil, "", err
		}
		if err := s.saveLocked(); err != nil {
			return nil, "", err
		}
		initialAdminPassword = pw
	}
	return s, initialAdminPassword, nil
}

// RandomPassword sinh mật khẩu ngẫu nhiên dễ gõ (16 ký tự base32 chữ thường).
func RandomPassword() string {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	fd := fileData{Users: []userRec{}, Tokens: []tokenRec{}}
	for _, u := range s.users {
		fd.Users = append(fd.Users, *u)
	}
	for _, t := range s.tokens {
		fd.Tokens = append(fd.Tokens, *t)
	}
	sort.Slice(fd.Users, func(i, j int) bool { return fd.Users[i].Name < fd.Users[j].Name })
	sort.Slice(fd.Tokens, func(i, j int) bool { return fd.Tokens[i].ID < fd.Tokens[j].ID })
	b, err := json.MarshalIndent(fd, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(s.path, b, 0o600)
}

// WriteFileAtomic ghi file qua file tạm rồi đổi tên.
func WriteFileAtomic(path string, b []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func pub(u *userRec) User {
	return User{Name: u.Name, Role: u.Role, MustChange: u.MustChange, CreatedAt: u.CreatedAt, UpdatedAt: u.UpdatedAt}
}

// dummyHash dùng để so sánh khi tên không tồn tại, để thời gian trả lời không lộ tên nào có thật.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password"), DefaultBcryptCost)

// Authenticate kiểm tên + mật khẩu.
func (s *Store) Authenticate(name, password string) (User, error) {
	s.mu.Lock()
	u, ok := s.users[name]
	var hash []byte
	if ok {
		hash = []byte(u.Hash)
	}
	s.mu.Unlock()
	if !ok {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return User{}, ErrBadCredentials
	}
	if bcrypt.CompareHashAndPassword(hash, []byte(password)) != nil {
		return User{}, ErrBadCredentials
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if u2, ok := s.users[name]; ok {
		return pub(u2), nil
	}
	return User{}, ErrBadCredentials
}

// Get trả một tài khoản.
func (s *Store) Get(name string) (User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[name]
	if !ok {
		return User{}, ErrNoUser
	}
	return pub(u), nil
}

// Users liệt kê tài khoản theo tên.
func (s *Store) Users() []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]User, 0, len(s.users))
	for _, u := range s.users {
		out = append(out, pub(u))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Store) adminCountLocked() int {
	n := 0
	for _, u := range s.users {
		if u.Role == Admin {
			n++
		}
	}
	return n
}

func (s *Store) putUserLocked(name string, role Role, password *string, mustChange bool) error {
	if !nameRe.MatchString(name) {
		return ErrBadName
	}
	now := s.now().UTC()
	u, exists := s.users[name]
	if !exists {
		if password == nil {
			return fmt.Errorf("tài khoản mới cần mật khẩu: %w", ErrWeakPassword)
		}
		if !role.Valid() {
			return ErrBadRole
		}
		u = &userRec{Name: name, CreatedAt: now}
	}
	if role != "" {
		if !role.Valid() {
			return ErrBadRole
		}
		if exists && u.Role == Admin && role != Admin && s.adminCountLocked() == 1 {
			return ErrLastAdmin
		}
	}
	var hash string
	if password != nil {
		if len(*password) < MinPasswordLen {
			return ErrWeakPassword
		}
		h, err := bcrypt.GenerateFromPassword([]byte(*password), s.cost)
		if err != nil {
			return err
		}
		hash = string(h)
	}
	if role != "" {
		u.Role = role
	}
	if hash != "" {
		u.Hash = hash
		u.MustChange = mustChange
	}
	u.UpdatedAt = now
	s.users[name] = u
	return nil
}

// PutUser tạo hoặc sửa tài khoản (quản trị). role rỗng = giữ nguyên; password nil = giữ nguyên. Mật khẩu do admin
// đặt cho người khác luôn bắt đổi ở lần đăng nhập kế tiếp. created = true nếu là tài khoản mới.
func (s *Store) PutUser(name string, role Role, password *string) (u User, created bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exists := s.users[name]
	if err := s.putUserLocked(name, role, password, true); err != nil {
		return User{}, false, err
	}
	if err := s.saveLocked(); err != nil {
		return User{}, false, err
	}
	return pub(s.users[name]), !exists, nil
}

// ChangePassword đổi mật khẩu của chính mình sau khi kiểm mật khẩu cũ; xóa cờ bắt đổi.
func (s *Store) ChangePassword(name, oldPassword, newPassword string) error {
	if _, err := s.Authenticate(name, oldPassword); err != nil {
		return err
	}
	if oldPassword == newPassword {
		return fmt.Errorf("mật khẩu mới phải khác mật khẩu cũ: %w", ErrWeakPassword)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.putUserLocked(name, "", &newPassword, false); err != nil {
		return err
	}
	return s.saveLocked()
}

// ResetAdmin đặt lại mật khẩu tài khoản admin (tạo lại nếu đã bị xóa) cho người có quyền vật lý (SEC-11).
// Mật khẩu mới bắt đổi ở lần đăng nhập đầu.
func (s *Store) ResetAdmin(newPassword string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.putUserLocked("admin", Admin, &newPassword, true); err != nil {
		return err
	}
	return s.saveLocked()
}

// DeleteUser xóa tài khoản (không xóa được admin cuối cùng).
func (s *Store) DeleteUser(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[name]
	if !ok {
		return ErrNoUser
	}
	if u.Role == Admin && s.adminCountLocked() == 1 {
		return ErrLastAdmin
	}
	delete(s.users, name)
	return s.saveLocked()
}

// TokenPrefix mở đầu mọi token API.
const TokenPrefix = "tput_"

func hashSecret(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// CreateToken tạo token API (SEC-07). Trả chuỗi token đầy đủ (chỉ hiển thị một lần) và thông tin công khai.
func (s *Store) CreateToken(name string, role Role, createdBy string) (string, Token, error) {
	if !role.Valid() {
		return "", Token{}, ErrBadRole
	}
	if len(name) > 64 {
		return "", Token{}, errors.New("tên token dài tối đa 64 ký tự")
	}
	id := randHex(6)
	secret := randHex(24)
	t := &tokenRec{ID: id, Name: name, Role: role, Hash: hashSecret(secret), CreatedBy: createdBy, CreatedAt: s.now().UTC()}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[id] = t
	if err := s.saveLocked(); err != nil {
		delete(s.tokens, id)
		return "", Token{}, err
	}
	return TokenPrefix + id + "_" + secret, pubTok(t), nil
}

func pubTok(t *tokenRec) Token {
	return Token{ID: t.ID, Name: t.Name, Role: t.Role, CreatedBy: t.CreatedBy, CreatedAt: t.CreatedAt}
}

// Tokens liệt kê token (không có bí mật).
func (s *Store) Tokens() []Token {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Token, 0, len(s.tokens))
	for _, t := range s.tokens {
		out = append(out, pubTok(t))
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.Before(out[j].CreatedAt) || (out[i].CreatedAt.Equal(out[j].CreatedAt) && out[i].ID < out[j].ID)
	})
	return out
}

// RevokeToken thu hồi token.
func (s *Store) RevokeToken(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.tokens[id]; !ok {
		return ErrNoToken
	}
	delete(s.tokens, id)
	return s.saveLocked()
}

// CheckToken kiểm một token API, trả thông tin của nó.
func (s *Store) CheckToken(token string) (Token, bool) {
	rest, ok := strings.CutPrefix(token, TokenPrefix)
	if !ok {
		return Token{}, false
	}
	id, secret, ok := strings.Cut(rest, "_")
	if !ok {
		return Token{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[id]
	if !ok {
		return Token{}, false
	}
	if subtle.ConstantTimeCompare([]byte(t.Hash), []byte(hashSecret(secret))) != 1 {
		return Token{}, false
	}
	return pubTok(t), true
}
