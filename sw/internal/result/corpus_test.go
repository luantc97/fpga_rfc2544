package result

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Bộ kiểm Go phải cho cùng kết luận hợp lệ/không hợp lệ như schema/test_config.schema.json + ràng buộc chéo
// (tools/ref/validate.py) trên bộ cấu hình tools/ref/testdata/config_corpus.json.
func TestConfigCorpusMatchesSchema(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "tools", "ref", "testdata", "config_corpus.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus []struct {
		Name   string          `json:"name"`
		Config json.RawMessage `json:"config"`
		Valid  bool            `json:"valid"`
	}
	if err := json.Unmarshal(data, &corpus); err != nil {
		t.Fatal(err)
	}
	nv := 0
	for _, c := range corpus {
		cfg, err := ParseConfig(c.Config)
		got := err == nil
		if got != c.Valid {
			t.Errorf("%s: Go hợp lệ=%v, schema hợp lệ=%v (%v) %s", c.Name, got, c.Valid, err, c.Config)
			continue
		}
		if got {
			nv++
			// Cấu hình đã chuẩn hóa vẫn hợp lệ và chuẩn hóa lại cho ra chính nó.
			b, _ := MarshalConfig(cfg)
			cfg2, err := ParseConfig(b)
			if err != nil {
				t.Errorf("%s: cấu hình chuẩn hóa không hợp lệ: %v", c.Name, err)
				continue
			}
			b2, _ := MarshalConfig(cfg2)
			if string(b) != string(b2) {
				t.Errorf("%s: chuẩn hóa không ổn định", c.Name)
			}
		}
	}
	if len(corpus) < 500 || nv < 50 {
		t.Errorf("bộ cấu hình quá nhỏ: %d (%d hợp lệ)", len(corpus), nv)
	}
}
