package engine

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/engine/fakehw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// Ví dụ kết quả cho schema/examples (python kiểm theo schema ở tools/ref/tests). Chạy với UPDATE_EXAMPLES=1 để ghi
// lại; bình thường test kiểm file đã commit trùng với kết quả engine hiện tại.
var exampleCases = []struct {
	name, cfg string
	model     func() fakehw.Model
	hold      time.Duration
	ack       string
}{
	{"throughput_linear", `{"name":"DUT-L3","ip_sizes":[64,1500],"rate":{"start":50,"step":10,"step_fine":2},"trial_s":10,"broadcast_pct":1}`, checkModel, 0, ""},
	{"throughput_binary", `{"name":"rfc-v6","profile":"rfc2544","ip_version":6,"frame_sizes":[82,1518],"trial_s":10,"throughput":{"resolution_pct":1,"search_trial_s":5}}`, checkModel, 0, ""},
	{"latency", `{"mode":"latency","ip_sizes":[494],"rate":{"start":50,"step":10},"latency":{"repeats":2,"latency_s":10}}`, checkModel, 0, ""},
	{"frame_loss", `{"mode":"frame_loss","ip_sizes":[46],"rate":{"start":10,"step":10},"trial_s":10}`, checkModel, 0, ""},
	{"back_to_back", `{"mode":"back_to_back","direction":"p1_to_p2","ip_sizes":[46],"back_to_back":{"repeats":2,"resolution_frames":100}}`, checkModel, 0, ""},
	{"recovery", `{"mode":"recovery","ip_sizes":[46],"recovery":{"throughput_pct":60,"repeats":2,"overload_s":10,"recover_s":10}}`, checkModel, 0, ""},
	{"reset", `{"mode":"reset","ip_sizes":[46],"reset":{"throughput_pct":50,"reset_types":["hardware","power"]}}`, checkModel, 300 * time.Second, AckResetDone},
	{"burst", `{"mode":"burst","ip_sizes":[46],"trial_s":5,"burst":{"burst_sizes":[16,4096],"resolution_pct":1}}`, checkModel, 0, ""},
	{"error_neighbor", `{"ip_sizes":[64],"rate":{"start":10,"step":10}}`, func() fakehw.Model {
		m := checkModel()
		m.Faults = []fakehw.Fault{{SeqNo: 2, Type: "link_down"}, {SeqNo: 4, Type: "neighbor"}}
		return m
	}, 0, ""},
}

func TestExamples(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "schema", "examples")
	update := os.Getenv("UPDATE_EXAMPLES") == "1"
	for _, ex := range exampleCases {
		var eng *Engine
		r, _, _ := runWith(t, ex.model(), ex.cfg, ex.hold, func(e *Engine, l *evLog) {
			eng = e
			l.on = func(typ string, data any) {
				if typ == EvOperatorAction {
					_ = eng.Operator(ex.ack)
				}
			}
		})
		r.Test.ID = "20261204-100000-" + ex.name
		r.Test.ID = r.Test.ID[:min(len(r.Test.ID), 64)]
		data, err := result.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, '\n')
		path := filepath.Join(dir, "result."+ex.name+".json")
		if update {
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, _ := result.MarshalConfig(r.Test.Config)
			saved := result.NewSavedConfig("mẫu "+ex.name, "Ví dụ sinh từ test engine", r.Test.Config,
				result.CreatedBy{Variant: "10g", SWVersion: "1.0.0"}, time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC))
			sb, _ := result.MarshalSaved(saved)
			_ = os.WriteFile(filepath.Join(dir, "config."+ex.name+".json"), append([]byte(ex.cfg), '\n'), 0o644)
			_ = os.WriteFile(filepath.Join(dir, "config_normalized."+ex.name+".json"), append(cfg, '\n'), 0o644)
			_ = os.WriteFile(filepath.Join(dir, "saved_config."+ex.name+".json"), append(sb, '\n'), 0o644)
			_ = os.WriteFile(filepath.Join(dir, "result."+ex.name+".csv"), result.ResultCSV(r), 0o644)
			_ = os.WriteFile(filepath.Join(dir, "summary."+ex.name+".csv"), result.SummaryCSV(r), 0o644)
			continue
		}
		old, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (chạy UPDATE_EXAMPLES=1 go test ./internal/engine -run TestExamples)", err)
		}
		if !bytes.Equal(old, data) {
			t.Errorf("%s khác kết quả engine hiện tại; chạy UPDATE_EXAMPLES=1 để cập nhật", path)
		}
		var back result.Result
		if err := json.Unmarshal(old, &back); err != nil {
			t.Fatal(err)
		}
		if ms := Check(&back); len(ms) > 0 {
			t.Errorf("%s: %s", ex.name, ms[0])
		}
	}
}
