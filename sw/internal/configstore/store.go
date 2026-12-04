// Package configstore lưu cấu hình bài đo đã đặt tên trên thiết bị: lưu, liệt kê, sửa, xóa, tải về, tải lên, và các
// mẫu chỉ đọc có sẵn (`06` §4.1, REQ-087). Định dạng file thuộc C5 (schema/saved_config.schema.json, A6); nội dung
// `config` được kiểm bằng Validator do engine cung cấp.
package configstore

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Kind là giá trị trường `kind` của file cấu hình đã lưu.
const Kind = "tput_test_config"

// SchemaVersion là phiên bản file mà bản này hiểu.
const SchemaVersion = 1

// MaxFileBytes là giới hạn kích thước file tải lên (256 KB).
const MaxFileBytes = 256 * 1024

// MaxNameLen là độ dài tối đa của tên (ký tự).
const MaxNameLen = 64

// MaxDescLen là độ dài tối đa của mô tả (ký tự).
const MaxDescLen = 1024

// BuiltinPrefix mở đầu id của các mẫu có sẵn.
const BuiltinPrefix = "builtin-"

// Lỗi của Store.
var (
	ErrNotFound = errors.New("không có cấu hình này")
	ErrConflict = errors.New("trùng tên với một cấu hình đã có")
	ErrReadOnly = errors.New("mẫu có sẵn chỉ đọc")
	ErrTooLarge = fmt.Errorf("file lớn hơn %d byte", MaxFileBytes)
)

// FieldError là một lỗi gắn đường dẫn trường (JSON Pointer, ví dụ "/config/rate/start").
type FieldError struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationError chứa mọi lỗi của một file hay cấu hình; file lỗi không được lưu.
type ValidationError struct{ Fields []FieldError }

func (e *ValidationError) Error() string {
	if len(e.Fields) == 0 {
		return "cấu hình không hợp lệ"
	}
	return fmt.Sprintf("cấu hình không hợp lệ: %s: %s", e.Fields[0].Path, e.Fields[0].Message)
}

// Validator kiểm phần `config` (schema + ràng buộc chéo `05` §1, KHÔNG kiểm ràng buộc phụ thuộc thiết bị).
// Trả lỗi theo đường dẫn tương đối trong config (JSON Pointer "/rate/start" hoặc dạng chấm "rate.start"), các cảnh
// báo, và err != nil chỉ khi không kiểm được.
type Validator func(ctx context.Context, config json.RawMessage) (errs []FieldError, warnings []string, err error)

// CreatedBy ghi bản và phiên bản phần mềm đã tạo file.
type CreatedBy struct {
	Variant   string `json:"variant"`
	SWVersion string `json:"sw_version"`
}

// File là dạng file §4.1 (cũng là dạng lưu trên đĩa).
type File struct {
	Kind          string          `json:"kind"`
	SchemaVersion int             `json:"schema_version"`
	Name          string          `json:"name"`
	Description   string          `json:"description"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
	CreatedBy     CreatedBy       `json:"created_by"`
	Config        json.RawMessage `json:"config"`
}

// Meta là một dòng của danh sách GET /configs.
type Meta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
	Variant     string `json:"variant"`
	Builtin     bool   `json:"builtin"`
}

// OnConflict chọn cách xử lý khi tải lên trùng tên.
type OnConflict string

const (
	ConflictReject    OnConflict = ""
	ConflictRename    OnConflict = "rename"
	ConflictOverwrite OnConflict = "overwrite"
)

// Store là kho cấu hình trong một thư mục (`<dir>/<id>.json`). An toàn cho nhiều goroutine.
type Store struct {
	dir      string
	creator  CreatedBy
	validate Validator
	mu       sync.Mutex
	files    map[string]*File
	builtins map[string]*File
	now      func() time.Time
}

//go:embed templates/*.json
var templateFS embed.FS

// Open mở kho ở dir (tạo nếu chưa có). creator ghi vào created_by của cấu hình tạo trên máy này.
func Open(dir string, creator CreatedBy, validate Validator) (*Store, error) {
	if validate == nil {
		return nil, errors.New("configstore: cần Validator")
	}
	s := &Store{dir: dir, creator: creator, validate: validate, files: map[string]*File{}, builtins: map[string]*File{},
		now: time.Now}
	if err := s.loadBuiltins(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || !idRe.MatchString(id) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var f File
		if err := json.Unmarshal(b, &f); err != nil || f.Kind != Kind {
			// File hỏng không làm daemon dừng; bỏ qua và để nguyên trên đĩa cho người dùng xem.
			continue
		}
		s.files[id] = &f
	}
	return s, nil
}

// SetClock thay đồng hồ (cho test).
func (s *Store) SetClock(now func() time.Time) { s.mu.Lock(); s.now = now; s.mu.Unlock() }

var idRe = regexp.MustCompile(`^c-[0-9a-f]{12}$`)

func (s *Store) loadBuiltins() error {
	return fs.WalkDir(templateFS, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := templateFS.ReadFile(p)
		if err != nil {
			return err
		}
		var t struct {
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Config      json.RawMessage `json:"config"`
		}
		if err := json.Unmarshal(b, &t); err != nil {
			return fmt.Errorf("configstore: mẫu %s: %w", p, err)
		}
		id := BuiltinPrefix + strings.TrimSuffix(filepath.Base(p), ".json")
		s.builtins[id] = &File{Kind: Kind, SchemaVersion: SchemaVersion, Name: t.Name, Description: t.Description,
			CreatedAt: "2026-12-04T00:00:00Z", UpdatedAt: "2026-12-04T00:00:00Z", CreatedBy: s.creator,
			Config: compact(t.Config)}
		return nil
	})
}

// CheckBuiltins kiểm mọi mẫu có sẵn bằng Validator; dùng trong test tích hợp và lúc daemon khởi động.
func (s *Store) CheckBuiltins(ctx context.Context) map[string][]FieldError {
	out := map[string][]FieldError{}
	for id, f := range s.builtins {
		errs, _, err := s.validate(ctx, f.Config)
		if err != nil {
			errs = append(errs, FieldError{Path: "", Message: err.Error()})
		}
		if len(errs) > 0 {
			out[id] = errs
		}
	}
	return out
}

func compact(b []byte) json.RawMessage {
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return append(json.RawMessage(nil), b...)
	}
	return buf.Bytes()
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return "c-" + hex.EncodeToString(b)
}

func modeOf(cfg json.RawMessage) string {
	var m struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal(cfg, &m)
	return m.Mode
}

func meta(id string, f *File, builtin bool) Meta {
	return Meta{ID: id, Name: f.Name, Description: f.Description, Mode: modeOf(f.Config), CreatedAt: f.CreatedAt,
		UpdatedAt: f.UpdatedAt, Variant: f.CreatedBy.Variant, Builtin: builtin}
}

// List trả mẫu có sẵn (theo id) rồi cấu hình đã lưu (theo tên).
func (s *Store) List() []Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	var bl, ul []Meta
	for id, f := range s.builtins {
		bl = append(bl, meta(id, f, true))
	}
	for id, f := range s.files {
		ul = append(ul, meta(id, f, false))
	}
	sort.Slice(bl, func(i, j int) bool { return bl[i].ID < bl[j].ID })
	sort.Slice(ul, func(i, j int) bool {
		if ul[i].Name != ul[j].Name {
			return ul[i].Name < ul[j].Name
		}
		return ul[i].ID < ul[j].ID
	})
	return append(append([]Meta{}, bl...), ul...)
}

// Get trả file và thông tin của một cấu hình (kể cả mẫu có sẵn).
func (s *Store) Get(id string) (File, Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.builtins[id]; ok {
		return *f, meta(id, f, true), nil
	}
	if f, ok := s.files[id]; ok {
		return *f, meta(id, f, false), nil
	}
	return File{}, Meta{}, ErrNotFound
}

// Marshal trả dạng JSON của file để tải về (thụt lề 2, kết thúc bằng xuống dòng).
func Marshal(f File) []byte {
	var cfg bytes.Buffer
	if err := json.Indent(&cfg, f.Config, "  ", "  "); err != nil {
		cfg.Reset()
		cfg.Write(f.Config)
	}
	f2 := f
	f2.Config = nil
	b, _ := json.MarshalIndent(struct {
		Kind          string          `json:"kind"`
		SchemaVersion int             `json:"schema_version"`
		Name          string          `json:"name"`
		Description   string          `json:"description"`
		CreatedAt     string          `json:"created_at"`
		UpdatedAt     string          `json:"updated_at"`
		CreatedBy     CreatedBy       `json:"created_by"`
		Config        json.RawMessage `json:"config"`
	}{f.Kind, f.SchemaVersion, f.Name, f.Description, f.CreatedAt, f.UpdatedAt, f.CreatedBy, compact(f.Config)}, "", "  ")
	return append(b, '\n')
}

var unsafeFileChars = regexp.MustCompile(`[\x00-\x1f\x7f/\\:*?"<>|]+`)

// DownloadName trả tên file tải về `<tên>.tput.json` (thay ký tự không dùng được trong tên file trên Windows/Linux).
func DownloadName(name string) string {
	n := strings.TrimSpace(unsafeFileChars.ReplaceAllString(name, "_"))
	n = strings.Trim(n, ". ")
	if n == "" {
		n = "config"
	}
	return n + ".tput.json"
}

func (s *Store) nowStr() string { return s.now().UTC().Format(time.RFC3339) }

func (s *Store) persistLocked(id string, f *File) error {
	if err := writeAtomic(filepath.Join(s.dir, id+".json"), Marshal(*f)); err != nil {
		return err
	}
	s.files[id] = f
	return nil
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// nameTakenLocked trả id đang dùng tên này ("" nếu chưa ai dùng). So sánh không phân biệt hoa thường.
func (s *Store) nameTakenLocked(name string) string {
	for id, f := range s.builtins {
		if strings.EqualFold(f.Name, name) {
			return id
		}
	}
	for id, f := range s.files {
		if strings.EqualFold(f.Name, name) {
			return id
		}
	}
	return ""
}

func checkName(path, name string) []FieldError {
	switch {
	case strings.TrimSpace(name) == "":
		return []FieldError{{path, "tên không được rỗng"}}
	case !utf8.ValidString(name):
		return []FieldError{{path, "tên phải là UTF-8 hợp lệ"}}
	case utf8.RuneCountInString(name) > MaxNameLen:
		return []FieldError{{path, fmt.Sprintf("tên dài tối đa %d ký tự", MaxNameLen)}}
	case strings.ContainsAny(name, "\x00\r\n\t"):
		return []FieldError{{path, "tên không được chứa ký tự điều khiển"}}
	}
	return nil
}

func checkDesc(path, d string) []FieldError {
	if utf8.RuneCountInString(d) > MaxDescLen {
		return []FieldError{{path, fmt.Sprintf("mô tả dài tối đa %d ký tự", MaxDescLen)}}
	}
	return nil
}

func prefixPath(prefix, p string) string {
	switch {
	case p == "":
		return prefix
	case strings.HasPrefix(p, "/"):
		return prefix + p
	default:
		return prefix + "/" + strings.ReplaceAll(p, ".", "/")
	}
}

// validateConfig kiểm config bằng Validator, trả lỗi với đường dẫn có tiền tố prefix.
func (s *Store) validateConfig(ctx context.Context, prefix string, cfg json.RawMessage) ([]FieldError, []string, error) {
	t := bytes.TrimSpace(cfg)
	if len(t) == 0 || t[0] != '{' {
		return []FieldError{{prefix, "config phải là một đối tượng JSON"}}, nil, nil
	}
	errs, warns, err := s.validate(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	out := make([]FieldError, 0, len(errs))
	for _, e := range errs {
		out = append(out, FieldError{Path: prefixPath(prefix, e.Path), Message: e.Message})
	}
	return out, warns, nil
}

// Create lưu cấu hình mới (POST /configs). Lỗi: *ValidationError, ErrConflict.
func (s *Store) Create(ctx context.Context, name, desc string, cfg json.RawMessage) (Meta, []string, error) {
	fe := append(checkName("/name", name), checkDesc("/description", desc)...)
	ve, warns, err := s.validateConfig(ctx, "/config", cfg)
	if err != nil {
		return Meta{}, nil, err
	}
	if fe = append(fe, ve...); len(fe) > 0 {
		return Meta{}, nil, &ValidationError{fe}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nameTakenLocked(name) != "" {
		return Meta{}, nil, ErrConflict
	}
	now := s.nowStr()
	f := &File{Kind: Kind, SchemaVersion: SchemaVersion, Name: name, Description: desc, CreatedAt: now, UpdatedAt: now,
		CreatedBy: s.creator, Config: compact(cfg)}
	id := newID()
	if err := s.persistLocked(id, f); err != nil {
		return Meta{}, nil, err
	}
	return meta(id, f, false), warns, nil
}

// Patch là thân PUT /configs/{id}: trường nil = giữ nguyên.
type Patch struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	Config      json.RawMessage `json:"config"`
}

// Update sửa tên, mô tả, nội dung. Lỗi: ErrNotFound, ErrReadOnly, ErrConflict, *ValidationError.
func (s *Store) Update(ctx context.Context, id string, p Patch) (Meta, []string, error) {
	s.mu.Lock()
	_, builtin := s.builtins[id]
	_, exists := s.files[id]
	s.mu.Unlock()
	if builtin {
		return Meta{}, nil, ErrReadOnly
	}
	if !exists {
		return Meta{}, nil, ErrNotFound
	}
	var fe []FieldError
	var warns []string
	if p.Name != nil {
		fe = append(fe, checkName("/name", *p.Name)...)
	}
	if p.Description != nil {
		fe = append(fe, checkDesc("/description", *p.Description)...)
	}
	if p.Config != nil && string(bytes.TrimSpace(p.Config)) != "null" {
		ve, w, err := s.validateConfig(ctx, "/config", p.Config)
		if err != nil {
			return Meta{}, nil, err
		}
		fe, warns = append(fe, ve...), w
	} else {
		p.Config = nil
	}
	if len(fe) > 0 {
		return Meta{}, nil, &ValidationError{fe}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, ok := s.files[id]
	if !ok {
		return Meta{}, nil, ErrNotFound
	}
	nf := *cur
	if p.Name != nil {
		if other := s.nameTakenLocked(*p.Name); other != "" && other != id {
			return Meta{}, nil, ErrConflict
		}
		nf.Name = *p.Name
	}
	if p.Description != nil {
		nf.Description = *p.Description
	}
	if p.Config != nil {
		nf.Config = compact(p.Config)
	}
	nf.UpdatedAt = s.nowStr()
	if err := s.persistLocked(id, &nf); err != nil {
		return Meta{}, nil, err
	}
	return meta(id, &nf, false), warns, nil
}

// Delete xóa một cấu hình. Lỗi: ErrNotFound, ErrReadOnly.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.builtins[id]; ok {
		return ErrReadOnly
	}
	if _, ok := s.files[id]; !ok {
		return ErrNotFound
	}
	if err := os.Remove(filepath.Join(s.dir, id+".json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(s.files, id)
	return nil
}

// upgrades là các quy tắc nâng schema_version cũ lên mới: upgrades[v] chuyển file bản v lên v+1.
// Bản 1 là bản đầu nên chưa có quy tắc nào.
var upgrades = map[int]func(map[string]json.RawMessage) error{}

var envelopeKeys = map[string]bool{"kind": true, "schema_version": true, "name": true, "description": true,
	"created_at": true, "updated_at": true, "created_by": true, "config": true}

// Parse đọc một file tải lên: dạng file §4.1 hoặc một cấu hình bài đo trần. filename dùng làm tên khi cấu hình trần
// không có `name`. Trả file đã chuẩn hóa (chưa kiểm config) hoặc *ValidationError.
func (s *Store) Parse(data []byte, filename string) (File, error) {
	if len(data) > MaxFileBytes {
		return File{}, ErrTooLarge
	}
	if !utf8.Valid(data) {
		return File{}, &ValidationError{[]FieldError{{"", "file phải là văn bản UTF-8"}}}
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	dec := json.NewDecoder(bytes.NewReader(data))
	var top map[string]json.RawMessage
	if err := dec.Decode(&top); err != nil {
		return File{}, &ValidationError{[]FieldError{{"", "không phải JSON hợp lệ: " + err.Error()}}}
	}
	if dec.More() {
		return File{}, &ValidationError{[]FieldError{{"", "có dữ liệu thừa sau đối tượng JSON"}}}
	}
	if top == nil {
		return File{}, &ValidationError{[]FieldError{{"", "file phải là một đối tượng JSON"}}}
	}
	if _, ok := top["kind"]; !ok {
		// Cấu hình bài đo trần.
		var n struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(data, &n)
		name := strings.TrimSpace(n.Name)
		if name == "" {
			base := filepath.Base(strings.ReplaceAll(filename, "\\", "/"))
			for _, suf := range []string{".tput.json", ".json"} {
				if b, ok := strings.CutSuffix(base, suf); ok {
					base = b
					break
				}
			}
			if base == "." || base == "/" {
				base = ""
			}
			name = base
		}
		if utf8.RuneCountInString(name) > MaxNameLen {
			name = string([]rune(name)[:MaxNameLen])
		}
		now := s.nowStr()
		f := File{Kind: Kind, SchemaVersion: SchemaVersion, Name: name, CreatedAt: now, UpdatedAt: now,
			CreatedBy: s.creator, Config: compact(data)}
		if fe := checkName("/name", name); fe != nil {
			return File{}, &ValidationError{[]FieldError{{"/name", "cấu hình không có tên và không lấy được tên từ tên file"}}}
		}
		return f, nil
	}

	var fe []FieldError
	var kind string
	if err := json.Unmarshal(top["kind"], &kind); err != nil || kind != Kind {
		fe = append(fe, FieldError{"/kind", fmt.Sprintf("phải là %q", Kind)})
	}
	var ver int
	vraw, ok := top["schema_version"]
	switch {
	case !ok:
		fe = append(fe, FieldError{"/schema_version", "thiếu trường bắt buộc"})
	case json.Unmarshal(vraw, &ver) != nil || ver < 1:
		fe = append(fe, FieldError{"/schema_version", "phải là số nguyên ≥ 1"})
	case ver > SchemaVersion:
		fe = append(fe, FieldError{"/schema_version", fmt.Sprintf(
			"file dùng schema_version %d, mới hơn bản phần mềm này hiểu (%d); hãy cập nhật phần mềm máy đo", ver, SchemaVersion)})
	}
	if len(fe) > 0 {
		return File{}, &ValidationError{fe}
	}
	for v := ver; v < SchemaVersion; v++ {
		up, ok := upgrades[v]
		if !ok {
			return File{}, &ValidationError{[]FieldError{{"/schema_version",
				fmt.Sprintf("không có quy tắc nâng từ schema_version %d", v)}}}
		}
		if err := up(top); err != nil {
			return File{}, &ValidationError{[]FieldError{{"/schema_version", err.Error()}}}
		}
	}
	keys := make([]string, 0, len(top))
	for k := range top {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !envelopeKeys[k] {
			fe = append(fe, FieldError{"/" + k, "trường không được phép"})
		}
	}
	var f File
	f.Kind, f.SchemaVersion = Kind, SchemaVersion
	str := func(key string, dst *string, required bool) {
		raw, ok := top[key]
		if !ok {
			if required {
				fe = append(fe, FieldError{"/" + key, "thiếu trường bắt buộc"})
			}
			return
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			fe = append(fe, FieldError{"/" + key, "phải là chuỗi"})
		}
	}
	str("name", &f.Name, true)
	str("description", &f.Description, false)
	str("created_at", &f.CreatedAt, false)
	str("updated_at", &f.UpdatedAt, false)
	fe = append(fe, checkName("/name", f.Name)...)
	fe = append(fe, checkDesc("/description", f.Description)...)
	for _, k := range []string{"created_at", "updated_at"} {
		v := f.CreatedAt
		if k == "updated_at" {
			v = f.UpdatedAt
		}
		if _, ok := top[k]; ok {
			if _, err := time.Parse(time.RFC3339, v); err != nil {
				fe = append(fe, FieldError{"/" + k, "phải là thời điểm RFC 3339"})
			}
		}
	}
	if raw, ok := top["created_by"]; ok {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if err := d.Decode(&f.CreatedBy); err != nil {
			fe = append(fe, FieldError{"/created_by", "phải là {variant, sw_version}"})
		}
	}
	raw, ok := top["config"]
	if !ok {
		fe = append(fe, FieldError{"/config", "thiếu trường bắt buộc"})
	} else {
		f.Config = compact(raw)
	}
	if len(fe) > 0 {
		return File{}, &ValidationError{fe}
	}
	now := s.nowStr()
	if f.CreatedAt == "" {
		f.CreatedAt = now
	}
	if f.UpdatedAt == "" {
		f.UpdatedAt = f.CreatedAt
	}
	return f, nil
}

// Upload kiểm và lưu một file tải lên. Trả thông tin, cảnh báo (ví dụ file tạo trên bản khác) hoặc lỗi:
// ErrTooLarge, *ValidationError, ErrConflict (khi onConflict rỗng), ErrReadOnly (ghi đè mẫu có sẵn).
func (s *Store) Upload(ctx context.Context, data []byte, filename string, onConflict OnConflict) (Meta, []string, error) {
	switch onConflict {
	case ConflictReject, ConflictRename, ConflictOverwrite:
	default:
		return Meta{}, nil, &ValidationError{[]FieldError{{"on_conflict", "phải là rename hoặc overwrite"}}}
	}
	f, err := s.Parse(data, filename)
	if err != nil {
		return Meta{}, nil, err
	}
	ve, warns, err := s.validateConfig(ctx, "/config", f.Config)
	if err != nil {
		return Meta{}, nil, err
	}
	if len(ve) > 0 {
		return Meta{}, nil, &ValidationError{ve}
	}
	if f.CreatedBy.Variant != "" && s.creator.Variant != "" && f.CreatedBy.Variant != s.creator.Variant {
		warns = append(warns, fmt.Sprintf("file tạo trên bản %s, thiết bị này là bản %s; ràng buộc theo thiết bị sẽ được kiểm lúc chạy",
			f.CreatedBy.Variant, s.creator.Variant))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := newID()
	if other := s.nameTakenLocked(f.Name); other != "" {
		switch onConflict {
		case ConflictReject:
			return Meta{}, nil, ErrConflict
		case ConflictOverwrite:
			if _, ok := s.builtins[other]; ok {
				return Meta{}, nil, ErrReadOnly
			}
			id = other
		case ConflictRename:
			f.Name = s.freeNameLocked(f.Name)
		}
	}
	nf := f
	if err := s.persistLocked(id, &nf); err != nil {
		return Meta{}, nil, err
	}
	return meta(id, &nf, false), warns, nil
}

// freeNameLocked trả "<tên> (2)", "<tên> (3)", … chưa ai dùng, cắt bớt để vừa MaxNameLen.
func (s *Store) freeNameLocked(name string) string {
	for i := 2; ; i++ {
		suf := fmt.Sprintf(" (%d)", i)
		base := []rune(name)
		if max := MaxNameLen - utf8.RuneCountInString(suf); len(base) > max {
			base = base[:max]
		}
		cand := string(base) + suf
		if s.nameTakenLocked(cand) == "" {
			return cand
		}
	}
}
