package result

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
)

// Tên file trong thư mục kết quả.
const (
	FileResultJSON = "result.json"
	FileResultCSV  = "result.csv"
	FileSummaryCSV = "summary.csv"
)

// ErrNotFound: không có kết quả với id này.
var ErrNotFound = errors.New("result: not found")

var idRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z_-]{0,63}$`)

// ValidID kiểm id kết quả (dùng làm tên thư mục; chặn "..", "/").
func ValidID(id string) bool { return idRe.MatchString(id) }

// Store lưu kết quả bền vững: <Root>/<test_id>/{result.json,result.csv,summary.csv} (docs/02 §9).
type Store struct {
	Root string
}

// Entry là một dòng danh sách kết quả.
type Entry struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Mode       string  `json:"mode"`
	Status     string  `json:"status"`
	StartedAt  string  `json:"started_at"`
	FinishedAt string  `json:"finished_at,omitempty"`
	EstimateS  float64 `json:"estimate_s,omitempty"`
}

// EntryOf trả dòng danh sách của một kết quả.
func EntryOf(r *Result) Entry {
	e := Entry{ID: r.Test.ID, Name: r.Test.Name, Status: r.Test.Status, StartedAt: r.Test.StartedAt,
		FinishedAt: r.Test.FinishedAt, EstimateS: r.Test.EstimateS}
	if r.Test.Config != nil {
		e.Mode = r.Test.Config.Mode
	}
	return e
}

// Save ghi kết quả và hai file CSV (ghi file tạm rồi đổi tên để không bao giờ để lại file dở).
func (s *Store) Save(r *Result) error {
	if !ValidID(r.Test.ID) {
		return fmt.Errorf("result: id không hợp lệ %q", r.Test.ID)
	}
	dir := filepath.Join(s.Root, r.Test.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	js, err := Marshal(r)
	if err != nil {
		return err
	}
	files := map[string][]byte{FileResultJSON: js, FileResultCSV: ResultCSV(r), FileSummaryCSV: SummaryCSV(r)}
	for _, name := range []string{FileResultCSV, FileSummaryCSV, FileResultJSON} {
		tmp := filepath.Join(dir, "."+name+".tmp")
		if err := os.WriteFile(tmp, files[name], 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// Load đọc một kết quả.
func (s *Store) Load(id string) (*Result, error) {
	data, err := s.File(id, FileResultJSON)
	if err != nil {
		return nil, err
	}
	return Unmarshal(data)
}

// File trả nội dung một file của kết quả (result.json, result.csv, summary.csv).
func (s *Store) File(id, name string) ([]byte, error) {
	if !ValidID(id) || (name != FileResultJSON && name != FileResultCSV && name != FileSummaryCSV) {
		return nil, ErrNotFound
	}
	data, err := os.ReadFile(filepath.Join(s.Root, id, name))
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	return data, err
}

// Delete xóa một kết quả.
func (s *Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	dir := filepath.Join(s.Root, id)
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return ErrNotFound
	}
	return os.RemoveAll(dir)
}

// List liệt kê kết quả, mới nhất trước (theo started_at rồi id). Thư mục hỏng bị bỏ qua.
func (s *Store) List() ([]Entry, error) {
	des, err := os.ReadDir(s.Root)
	if os.IsNotExist(err) {
		return []Entry{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	for _, de := range des {
		if !de.IsDir() || !ValidID(de.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.Root, de.Name(), FileResultJSON))
		if err != nil {
			continue
		}
		var head struct {
			Test struct {
				ID         string  `json:"id"`
				Name       string  `json:"name"`
				Status     string  `json:"status"`
				StartedAt  string  `json:"started_at"`
				FinishedAt string  `json:"finished_at"`
				EstimateS  float64 `json:"estimate_s"`
				Config     struct {
					Mode string `json:"mode"`
				} `json:"config"`
			} `json:"test"`
		}
		if json.Unmarshal(data, &head) != nil {
			continue
		}
		t := head.Test
		out = append(out, Entry{ID: t.ID, Name: t.Name, Mode: t.Config.Mode, Status: t.Status, StartedAt: t.StartedAt,
			FinishedAt: t.FinishedAt, EstimateS: t.EstimateS})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}
