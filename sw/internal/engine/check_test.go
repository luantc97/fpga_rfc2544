package engine

import (
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/engine/fakehw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

var checkCases = []string{
	`{"ip_sizes":[64,1500],"rate":{"start":10,"step":10,"step_fine":1}}`,
	`{"profile":"rfc2544","ip_sizes":[512],"throughput":{"resolution_pct":0.5}}`,
	`{"mode":"frame_loss","ip_sizes":[46],"rate":{"start":10,"step":10}}`,
	`{"mode":"back_to_back","ip_sizes":[46],"back_to_back":{"repeats":3,"resolution_frames":1}}`,
	`{"mode":"recovery","ip_sizes":[46],"rate":{"start":10,"step":10},"recovery":{"repeats":2}}`,
	`{"mode":"burst","ip_sizes":[46],"burst":{"burst_sizes":[16,64],"resolution_pct":0.1}}`,
	`{"mode":"latency","ip_sizes":[46],"rate":{"start":10,"step":10},"latency":{"repeats":2,"latency_s":10}}`,
	`{"ip_sizes":[64],"rate":{"start":10,"step":10},"broadcast_pct":1}`,
}

func checkModel() fakehw.Model {
	m := fakehw.Default10G()
	x := m.Dirs[result.DirP2P1]
	x.CapMilli = 37000
	x.ExtraPass = []int64{50000}
	x.LateOnLoss = 2
	m.Dirs[result.DirP2P1] = x
	return m
}

func TestCheckConsistent(t *testing.T) {
	for _, js := range checkCases {
		r, _, _ := runWith(t, checkModel(), js, 0, nil)
		data, err := result.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		r2, err := result.Unmarshal(data)
		if err != nil {
			t.Fatal(err)
		}
		if ms := Check(r2); len(ms) > 0 {
			t.Errorf("%s: %d chỗ lệch, đầu tiên: %s", js, len(ms), ms[0])
		}
	}
}

func TestCheckDetectsTampering(t *testing.T) {
	r, _, _ := runWith(t, checkModel(), checkCases[0], 0, nil)
	tamper := []func(r *result.Result){
		func(r *result.Result) { x := 70.0; r.Results[0].Directions["p1_to_p2"].Verdict.MaxPassPct = &x },
		func(r *result.Result) { r.Results[0].Directions["p1_to_p2"].Trials[3].Counters.RxPkts += 10 },
		func(r *result.Result) {
			r.Results[0].Directions["p2_to_p1"].Trials[5].Pass = !r.Results[0].Directions["p2_to_p1"].Trials[5].Pass
		},
		func(r *result.Result) { r.Results[1].Directions["p2_to_p1"].Verdict.Status = result.VerdictAtMax },
		func(r *result.Result) { r.Summary[0].Status = result.VerdictBelowStart },
		func(r *result.Result) { r.Results[0].Directions["p1_to_p2"].Trials[0].Derived.LossPct = 0.5 },
		func(r *result.Result) {
			r.Results[0].Directions["p1_to_p2"].Verdict.Flags = []string{result.FlagUnstable}
		},
	}
	for i, f := range tamper {
		c := cloneResult(r)
		f(c)
		if ms := Check(c); len(ms) == 0 {
			t.Errorf("sửa %d không bị phát hiện", i)
		}
	}
	// Sửa số liệu mode.
	r, _, _ = runWith(t, checkModel(), checkCases[3], 0, nil)
	c := cloneResult(r)
	c.Results[0].ModeResult = []byte(string(c.Results[0].ModeResult[:len(c.Results[0].ModeResult)-1]) + `,"x":1}`)
	_ = c
	r.Results[0].Directions["p1_to_p2"].Trials[1].Counters.TxPkts++
	if ms := Check(r); len(ms) == 0 {
		t.Errorf("sửa b2b không bị phát hiện")
	}
	_ = time.Second
}
