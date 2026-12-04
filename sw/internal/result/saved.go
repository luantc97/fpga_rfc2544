package result

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// SavedConfigKind là giá trị `kind` của file cấu hình đã lưu.
const SavedConfigKind = "tput_test_config"

// SavedConfigMaxBytes là giới hạn kích thước file tải lên (docs/06 §4.1).
const SavedConfigMaxBytes = 256 * 1024

// CreatedBy ghi bản và phiên bản phần mềm đã tạo file.
type CreatedBy struct {
	Variant   string `json:"variant"`
	SWVersion string `json:"sw_version"`
}

// SavedConfig là file cấu hình bài đo đã lưu / tải về / tải lên (docs/06 §4.1, schema/saved_config.schema.json).
type SavedConfig struct {
	Kind          string      `json:"kind"`
	SchemaVersion int         `json:"schema_version"`
	Name          string      `json:"name"`
	Description   string      `json:"description"`
	CreatedAt     string      `json:"created_at"`
	UpdatedAt     string      `json:"updated_at"`
	CreatedBy     CreatedBy   `json:"created_by"`
	Config        *TestConfig `json:"config"`
}

// NewSavedConfig dựng file cấu hình đã lưu từ cấu hình đã chuẩn hóa.
func NewSavedConfig(name, description string, cfg *TestConfig, by CreatedBy, now time.Time) *SavedConfig {
	ts := now.Format(time.RFC3339)
	return &SavedConfig{Kind: SavedConfigKind, SchemaVersion: ConfigSchemaVersion, Name: name, Description: description,
		CreatedAt: ts, UpdatedAt: ts, CreatedBy: by, Config: cfg}
}

// ParsedSaved là kết quả đọc một file tải lên.
type ParsedSaved struct {
	Saved    *SavedConfig
	Bare     bool     // file là cấu hình trần (chỉ phần config)
	Warnings []string // ví dụ: tạo trên bản khác
}

// ParseSavedConfig đọc một file tải lên: dạng file đã lưu hoặc cấu hình trần. Kiểm kích thước, `kind`,
// `schema_version` (mới hơn bản này hiểu → từ chối), schema và ràng buộc chéo của cấu hình (không kiểm ràng buộc
// phụ thuộc thiết bị). filename dùng làm tên khi cấu hình trần không có `name`. variant là bản của thiết bị hiện tại
// (để cảnh báo file tạo trên bản khác). Lỗi trả dạng ConfigErrors với đường dẫn trường đầy đủ (ví dụ "config.rate.start").
func ParseSavedConfig(data []byte, filename, variant string) (*ParsedSaved, error) {
	if len(data) > SavedConfigMaxBytes {
		return nil, ConfigErrors{{Path: "", Message: fmt.Sprintf("file quá lớn (%d byte, tối đa %d)", len(data), SavedConfigMaxBytes)}}
	}
	v, err := decodeJSON(data)
	if err != nil {
		return nil, ConfigErrors{{Path: "", Message: "JSON không đọc được: " + err.Error()}}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, ConfigErrors{{Path: "", Message: "phải là object"}}
	}
	if _, isSaved := m["kind"]; !isSaved {
		cfg, err := ConfigFromValue(v)
		if err != nil {
			return nil, err
		}
		name := cfg.Name
		if name == "" {
			name = nameFromFile(filename)
		}
		if name == "" {
			return nil, ConfigErrors{{Path: "name", Message: "cấu hình trần không có tên và không có tên file"}}
		}
		return &ParsedSaved{Bare: true, Saved: &SavedConfig{Kind: SavedConfigKind, SchemaVersion: ConfigSchemaVersion,
			Name: name, Config: cfg}}, nil
	}

	p := &parser{}
	m, _ = p.object("", v, "kind", "schema_version", "name", "description", "created_at", "updated_at", "created_by", "config")
	s := &SavedConfig{}
	if k, ok := m["kind"].(string); !ok || k != SavedConfigKind {
		p.fail("kind", "phải là %q", SavedConfigKind)
	} else {
		s.Kind = k
	}
	if x, has := m["schema_version"]; !has {
		p.fail("schema_version", "bắt buộc")
	} else if n, ok := p.integer("schema_version", x, 1, 1<<31); ok {
		if n > ConfigSchemaVersion {
			p.fail("schema_version", "phiên bản %d mới hơn phiên bản phần mềm này hiểu (%d); cập nhật phần mềm", n, ConfigSchemaVersion)
		}
		s.SchemaVersion = ConfigSchemaVersion // bản cũ hơn được nâng (hiện chỉ có 1)
	}
	if x, has := m["name"]; !has {
		p.fail("name", "bắt buộc")
	} else if str, ok := p.str("name", x, 64); ok {
		if strings.TrimSpace(str) == "" {
			p.fail("name", "không được rỗng")
		}
		s.Name = str
	}
	if x, has := m["description"]; has {
		if str, ok := p.str("description", x, 1024); ok {
			s.Description = str
		}
	}
	for _, k := range []string{"created_at", "updated_at"} {
		x, has := m[k]
		if !has {
			continue
		}
		str, ok := p.str(k, x, 64)
		if !ok {
			continue
		}
		if _, err := time.Parse(time.RFC3339, str); err != nil {
			p.fail(k, "phải là thời điểm RFC 3339")
			continue
		}
		if k == "created_at" {
			s.CreatedAt = str
		} else {
			s.UpdatedAt = str
		}
	}
	if x, has := m["created_by"]; has {
		if cb, ok := p.object("created_by", x, "variant", "sw_version"); ok {
			if y, has := cb["variant"]; has {
				if str, ok := p.enum("created_by.variant", y, "10g", "40g"); ok {
					s.CreatedBy.Variant = str
				}
			}
			if y, has := cb["sw_version"]; has {
				if str, ok := p.str("created_by.sw_version", y, 64); ok {
					s.CreatedBy.SWVersion = str
				}
			}
		}
	}
	errs := p.errs
	if x, has := m["config"]; !has {
		errs = append(errs, FieldError{Path: "config", Message: "bắt buộc"})
	} else {
		cfg, err := ConfigFromValue(x)
		if ce, ok := err.(ConfigErrors); ok {
			for _, e := range ce {
				errs = append(errs, FieldError{Path: join("config", e.Path), Message: e.Message})
			}
		}
		s.Config = cfg
	}
	if len(errs) > 0 {
		return nil, errs
	}
	out := &ParsedSaved{Saved: s}
	if s.CreatedBy.Variant != "" && variant != "" && s.CreatedBy.Variant != variant {
		out.Warnings = append(out.Warnings, fmt.Sprintf("file tạo trên bản %s, thiết bị này là bản %s", s.CreatedBy.Variant, variant))
	}
	return out, nil
}

func nameFromFile(fn string) string {
	b := filepath.Base(fn)
	if b == "." || b == "/" {
		return ""
	}
	for _, ext := range []string{".tput.json", ".json"} {
		if strings.HasSuffix(b, ext) {
			b = strings.TrimSuffix(b, ext)
			break
		}
	}
	if len([]rune(b)) > 64 {
		b = string([]rune(b)[:64])
	}
	return b
}

// MarshalSaved trả JSON của file cấu hình đã lưu (thụt lề 2).
func MarshalSaved(s *SavedConfig) ([]byte, error) {
	return json.MarshalIndent(s, "", "  ")
}

// DownloadFilename trả tên file tải về `<tên>.tput.json` (ký tự không an toàn đổi thành '_').
func DownloadFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r == '/' || r == '\\' || r == '"' || r < 0x20 || r == ':' || r == '*' || r == '?' || r == '<' || r == '>' || r == '|':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimSpace(b.String())
	if s == "" {
		s = "config"
	}
	return s + ".tput.json"
}
