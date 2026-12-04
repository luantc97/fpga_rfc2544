package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/engine/fakehw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

// AC-14: engine trùng bản tham chiếu Python (tools/ref) trên các cấu hình ngẫu nhiên seed cố định.
// tools/ref/testdata/expected.json do `python3 -m tools.ref.ref tools/ref/testdata/cases.json` sinh ra.

type refCase struct {
	Name   string          `json:"name"`
	Config json.RawMessage `json:"config"`
	Model  fakehw.Model    `json:"model"`
}

type refDir struct {
	Status       string   `json:"status"`
	MaxPassMilli *int64   `json:"max_pass_milli"`
	Flags        []string `json:"flags"`
	Trials       [][]any  `json:"trials"`
	Mode         any      `json:"mode,omitempty"`
}

type refSize struct {
	IPSize     int               `json:"ip_size"`
	Broadcast  bool              `json:"broadcast"`
	Directions map[string]refDir `json:"directions"`
}

type refOut struct {
	Name   string    `json:"name"`
	Status string    `json:"status"`
	Sizes  []refSize `json:"sizes"`
}

func exportRef(r *result.Result) refOut {
	out := refOut{Status: r.Test.Status, Sizes: []refSize{}}
	for _, sr := range r.Results {
		s := refSize{IPSize: sr.IPSize, Broadcast: sr.Broadcast, Directions: map[string]refDir{}}
		var mode map[string]json.RawMessage
		if len(sr.ModeResult) > 0 {
			_ = json.Unmarshal(sr.ModeResult, &mode)
		}
		for d, dir := range sr.Directions {
			v := dir.Verdict
			rd := refDir{Status: v.Status, Flags: append([]string{}, v.Flags...), Trials: [][]any{}}
			sort.Strings(rd.Flags)
			if v.MaxPassPct != nil {
				m := result.Milli(*v.MaxPassPct)
				rd.MaxPassMilli = &m
			}
			for _, t := range dir.Trials {
				var lim uint64
				if t.Params != nil {
					lim = t.Params.PktLimit
				}
				rd.Trials = append(rd.Trials, []any{t.SeqNo, t.Phase, result.Milli(t.RatePct), t.Counted, t.Pass, t.Valid,
					t.Counters.TxPkts, t.Derived.Lost, lim})
			}
			if raw, ok := mode[d]; ok {
				switch r.Test.Config.Mode {
				case result.ModeFrameLoss:
					var fl result.FrameLossResult
					_ = json.Unmarshal(raw, &fl)
					pts := [][]any{}
					for _, p := range fl.Points {
						var lost int64
						for _, t := range dir.Trials {
							if t.SeqNo == p.SeqNo {
								lost = t.Derived.Lost
							}
						}
						pts = append(pts, []any{p.SeqNo, result.Milli(p.RatePct), lost})
					}
					rd.Mode = pts
				case result.ModeBackToBack:
					var b result.B2BResult
					_ = json.Unmarshal(raw, &b)
					reps := [][]any{}
					for _, x := range b.Repeats {
						reps = append(reps, []any{x.Frames, x.AtMax})
					}
					rd.Mode = reps
				}
			}
			s.Directions[d] = rd
		}
		out.Sizes = append(out.Sizes, s)
	}
	return out
}

// normalize đưa giá trị qua JSON để so (số → float64).
func normalize(t *testing.T, v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestMatchesPythonReference(t *testing.T) {
	root := filepath.Join("..", "..", "..", "tools", "ref", "testdata")
	var cases []refCase
	var expected []refOut
	for name, dst := range map[string]any{"cases.json": &cases, "expected.json": &expected} {
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, dst); err != nil {
			t.Fatal(err)
		}
	}
	if len(cases) < 200 || len(cases) != len(expected) {
		t.Fatalf("cần ≥ 200 cấu hình, có %d / %d", len(cases), len(expected))
	}
	statuses := map[string]int{}
	fail := 0
	for i, c := range cases {
		cfg, err := result.ParseConfig(c.Config)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		clk := fakehw.NewClock(time.Unix(1796000000, 0))
		h := fakehw.New(c.Model, clk)
		e := New(h, cfg, Options{TestID: "ref", Clock: clk})
		r, err := e.Run(context.Background())
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		got := exportRef(r)
		got.Name = c.Name
		g, w := normalize(t, got), normalize(t, expected[i])
		if !reflect.DeepEqual(g, w) {
			fail++
			if fail <= 3 {
				gb, _ := json.Marshal(g)
				wb, _ := json.Marshal(w)
				t.Errorf("%s khác tools/ref:\n engine: %s\n ref:    %s", c.Name, trunc(gb), trunc(wb))
			}
		}
		for _, s := range got.Sizes {
			for _, d := range s.Directions {
				statuses[d.Status]++
				for _, f := range d.Flags {
					statuses["flag:"+f]++
				}
			}
		}
		statuses["test:"+got.Status]++
		if ms := Check(r); len(ms) > 0 {
			t.Errorf("%s: kiểm nhất quán: %s", c.Name, ms[0])
		}
	}
	if fail > 0 {
		t.Errorf("%d / %d cấu hình khác tools/ref", fail, len(cases))
	}
	// Bộ ngẫu nhiên phải phủ mọi trạng thái và cờ (AC-14).
	for _, k := range []string{"ok", "at_max", "below_start", "no_path", "mtu_exceeded", "invalid", "flag:non_monotonic",
		"flag:anomaly", "flag:pause_seen", "flag:neighbor_changed", "flag:unstable", "flag:mac_limited", "test:error"} {
		if statuses[k] == 0 {
			t.Errorf("bộ cấu hình không phủ %s", k)
		}
	}
	t.Logf("phủ: %v", fmt.Sprint(statuses))
}

func trunc(b []byte) string {
	if len(b) > 1500 {
		return string(b[:1500]) + "…"
	}
	return string(b)
}
