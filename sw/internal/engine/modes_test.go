package engine

import (
	"context"
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/engine/fakehw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

func modeResult[T any](t *testing.T, sr result.SizeResult) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(sr.ModeResult, &v); err != nil {
		t.Fatalf("mode_result: %v (%s)", err, sr.ModeResult)
	}
	return v
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestFrameLoss(t *testing.T) {
	r, h, _ := runWith(t, fakehw.Default10G(), `{"mode":"frame_loss","ip_sizes":[46],"rate":{"start":10,"step":10}}`, 0, nil)
	mr := modeResult[map[string]result.FrameLossResult](t, r.Results[0])
	pts := mr[result.DirP1P2].Points
	// 100, 90, 80, 70 mất; 60, 50 không mất → dừng.
	if len(pts) != 6 || h.TrialCount() != 6 {
		t.Fatalf("điểm %d, lần thử %d", len(pts), h.TrialCount())
	}
	if pts[0].RatePct != 100 || !near(pts[0].LossPct, 36, 0.001) || pts[5].RatePct != 50 || pts[5].LossPct != 0 {
		t.Errorf("%+v", pts)
	}
	if v := verdict(t, r, 0, result.DirP1P2); v.Status != result.VerdictNotMeasured {
		t.Errorf("verdict %s", v.Status)
	}
	// Dừng ở start.
	m := fakehw.Default10G()
	for _, d := range []string{result.DirP1P2, result.DirP2P1} {
		x := m.Dirs[d]
		x.CapMilli = 1000
		m.Dirs[d] = x
	}
	r, h, _ = runWith(t, m, `{"mode":"frame_loss","ip_sizes":[46],"rate":{"start":15,"step":10}}`, 0, nil)
	pts = modeResult[map[string]result.FrameLossResult](t, r.Results[0])[result.DirP2P1].Points
	if len(pts) != 10 || pts[9].RatePct != 15 {
		t.Errorf("%+v", pts)
	}
}

func TestBackToBack(t *testing.T) {
	m := fakehw.Default10G()
	x := m.Dirs[result.DirP2P1]
	x.BufferFrames = 500
	m.Dirs[result.DirP2P1] = x
	r, h, _ := runWith(t, m, `{"mode":"back_to_back","ip_sizes":[46],"back_to_back":{"repeats":3,"resolution_frames":1}}`, 0, nil)
	mr := modeResult[map[string]result.B2BResult](t, r.Results[0])
	// pass ⇔ ⌊N·36000/100000⌋ ≤ buffer → N ≤ 2780 (buffer 1000), N ≤ 1391 (buffer 500).
	a, b := mr[result.DirP1P2], mr[result.DirP2P1]
	if a.NMax != 29761904 || len(a.Repeats) != 3 || a.AvgFrames != 2780 || a.StdevFrames != 0 || a.MaxFrames != 2780 {
		t.Errorf("p1_to_p2 %+v", a)
	}
	if b.AvgFrames != 1391 || b.MinFrames != 1391 {
		t.Errorf("p2_to_p1 %+v", b)
	}
	for _, s := range h.Specs {
		if s.RatePct != 100 || s.PktLimit == 0 || s.Duration != 3*time.Second {
			t.Fatalf("spec sai %+v", s)
		}
	}
	m = fakehw.Default10G()
	for _, d := range []string{result.DirP1P2, result.DirP2P1} {
		x := m.Dirs[d]
		x.CapMilli = 100000
		m.Dirs[d] = x
	}
	r, h, _ = runWith(t, m, `{"mode":"back_to_back","ip_sizes":[1500],"back_to_back":{"repeats":2}}`, 0, nil)
	mr = modeResult[map[string]result.B2BResult](t, r.Results[0])
	if !mr[result.DirP1P2].AtMax || h.TrialCount() != 2 {
		t.Errorf("at_max %+v %d", mr[result.DirP1P2], h.TrialCount())
	}
}

func TestRecovery(t *testing.T) {
	r, h, _ := runWith(t, fakehw.Default10G(), `{"mode":"recovery","ip_sizes":[46],"recovery":{"throughput_pct":60,"repeats":2}}`, 0, nil)
	mr := modeResult[map[string]result.RecoveryResult](t, r.Results[0])
	a := mr[result.DirP1P2]
	if a.Status != result.RecoveryOK || pct(a.OverloadPct) != 66 || len(a.Repeats) != 2 || !near(pct(a.RecoveryNs), 5000, 6.4) {
		t.Errorf("%+v", a)
	}
	// Mỗi chiều chạy riêng; hai pha đúng tham số.
	for _, s := range h.Specs {
		if len(s.TxPorts) != 1 || s.Rate2Pct != 33 || s.Phase2 != 60*time.Second || s.Duration != 90*time.Second {
			t.Fatalf("spec %+v", s)
		}
	}
	r, _, _ = runWith(t, fakehw.Default10G(), `{"mode":"recovery","ip_sizes":[46],"recovery":{"throughput_pct":50,"repeats":1}}`, 0, nil)
	mr = modeResult[map[string]result.RecoveryResult](t, r.Results[0])
	if mr[result.DirP2P1].Status != result.RecoveryNotOverloaded {
		t.Errorf("%+v", mr[result.DirP2P1])
	}
	// Đo throughput trước; T = 100 → not_applicable.
	m := fakehw.Default10G()
	x := m.Dirs[result.DirP1P2]
	x.CapMilli = 100000
	m.Dirs[result.DirP1P2] = x
	r, _, _ = runWith(t, m, `{"mode":"recovery","ip_sizes":[46],"rate":{"start":10,"step":10},"recovery":{"repeats":1}}`, 0, nil)
	mr = modeResult[map[string]result.RecoveryResult](t, r.Results[0])
	if mr[result.DirP1P2].Status != result.RecoveryNotApplicable || mr[result.DirP2P1].Status != result.RecoveryOK {
		t.Errorf("%+v", mr)
	}
	if v := verdict(t, r, 0, result.DirP2P1); pct(v.MaxPassPct) != 60 {
		t.Errorf("throughput trước: %+v", v)
	}
}

func resetRun(t *testing.T, m fakehw.Model, ack string, cfg string) (*result.Result, *evLog) {
	t.Helper()
	var eng *Engine
	r, _, l := runWith(t, m, cfg, 300*time.Second, func(e *Engine, l *evLog) {
		eng = e
		l.on = func(typ string, data any) {
			if typ == EvOperatorAction && ack != "" {
				if err := eng.Operator(ack); err != nil {
					t.Errorf("ack: %v", err)
				}
			}
			if typ == EvOperatorAction && ack == "" {
				// Không ai xác nhận: cho thời gian trôi tới hết reset_timeout_s.
				clk := eng.clk.(*fakehw.Clock)
				go func() {
					for i := 0; i < 100; i++ {
						time.Sleep(time.Millisecond)
						clk.Advance(10 * time.Second)
					}
				}()
			}
		}
	})
	return r, l
}

func TestReset(t *testing.T) {
	cfg := `{"mode":"reset","ip_sizes":[512,64],"reset":{"throughput_pct":50,"reset_types":["hardware","software"]}}`
	r, l := resetRun(t, fakehw.Default10G(), AckResetDone, cfg)
	if len(r.Results) != 1 || r.Results[0].IPSize != 64 {
		t.Fatalf("reset chạy kích thước nhỏ nhất: %d", len(r.Results))
	}
	mr := modeResult[result.ResetResult](t, r.Results[0])
	if len(mr.Types) != 2 {
		t.Fatalf("%+v", mr)
	}
	for _, x := range mr.Types {
		if x.Status != result.ResetOK || !near(pct(x.ResetNs), 3e9, 1) {
			t.Errorf("%+v", x)
		}
	}
	if !l.has(EvOperatorAction) || r.Test.Status != result.StatusCompleted {
		t.Errorf("status %s", r.Test.Status)
	}

	r, _ = resetRun(t, fakehw.Default10G(), AckSkip, cfg)
	if mr := modeResult[result.ResetResult](t, r.Results[0]); mr.Types[0].Status != result.ResetSkipped {
		t.Errorf("%+v", mr)
	}

	m := fakehw.Default10G()
	for _, d := range []string{result.DirP1P2, result.DirP2P1} {
		x := m.Dirs[d]
		x.ResetOutage = -1
		m.Dirs[d] = x
	}
	r, _ = resetRun(t, m, AckResetDone, cfg)
	if mr := modeResult[result.ResetResult](t, r.Results[0]); mr.Types[0].Status != result.ResetNoRecovery {
		t.Errorf("%+v", mr)
	}
	// Không ai xác nhận → hết giờ.
	r, _ = resetRun(t, fakehw.Default10G(), "", cfg)
	if mr := modeResult[result.ResetResult](t, r.Results[0]); mr.Types[0].Status != result.ResetNoRecovery ||
		!result.HasFlag(mr.Types[0].Flags, result.FlagOperatorTimeout) {
		t.Errorf("%+v", mr)
	}
	// DUT không mất lưu lượng → reset_not_observed.
	m = fakehw.Default10G()
	for _, d := range []string{result.DirP1P2, result.DirP2P1} {
		x := m.Dirs[d]
		x.ResetOutage = 0
		m.Dirs[d] = x
	}
	r, _ = resetRun(t, m, AckResetDone, cfg)
	if mr := modeResult[result.ResetResult](t, r.Results[0]); mr.Types[0].Status != result.ResetNotObserved {
		t.Errorf("%+v", mr)
	}
}

func TestBurst(t *testing.T) {
	r, _, _ := runWith(t, fakehw.Default10G(), `{"mode":"burst","ip_sizes":[46],"burst":{"burst_sizes":[16],"resolution_pct":0.1}}`, 0, nil)
	mr := modeResult[map[string]result.BurstResult](t, r.Results[0])
	s := mr[result.DirP1P2].Sizes[0]
	// thời gian chùm 1076 ns; chu kỳ nhỏ nhất ≈ 1076 / 0,64 = 1682 ns.
	if s.Status != result.BurstOK || s.BurstTimeNs != 1076 || pct(s.MinPeriodNs) < 1682 || pct(s.MinPeriodNs) > 1682*1.001+1 {
		t.Errorf("%+v %v", s, pct(s.MinPeriodNs))
	}
	if pct(s.MinGapNs) != pct(s.MinPeriodNs)-1076 {
		t.Errorf("gap %+v", s)
	}
	m := fakehw.Default10G()
	x := m.Dirs[result.DirP1P2]
	x.CapMilli = 100000
	m.Dirs[result.DirP1P2] = x
	y := m.Dirs[result.DirP2P1]
	y.CapMilli, y.BufferFrames = 50000, 0
	m.Dirs[result.DirP2P1] = y
	r, _, _ = runWith(t, m, `{"mode":"burst","ip_sizes":[46],"burst":{"burst_sizes":[64]}}`, 0, nil)
	mr = modeResult[map[string]result.BurstResult](t, r.Results[0])
	if mr[result.DirP1P2].Sizes[0].Status != result.BurstLineRate || mr[result.DirP2P1].Sizes[0].Status != result.BurstNotFound {
		t.Errorf("%+v", mr)
	}
}

func TestBroadcastTwoPasses(t *testing.T) {
	r, h, _ := runWith(t, fakehw.Default10G(), `{"ip_sizes":[64,128],"rate":{"start":50,"step":10},"broadcast_pct":1}`, 0, nil)
	if len(r.Results) != 4 || r.Results[0].Broadcast || !r.Results[1].Broadcast || r.Results[2].IPSize != 128 {
		t.Fatalf("%d", len(r.Results))
	}
	tr := r.Results[1].Directions[result.DirP1P2].Trials[0]
	if tr.Params.BcastN != 99 || tr.Counters.BcastTx == 0 || tr.Counters.BcastRx != tr.Counters.BcastTx {
		t.Errorf("%+v", tr.Counters)
	}
	if want := (tr.Counters.TxPkts + tr.Counters.BcastTx) / 100; tr.Counters.BcastTx != want {
		t.Errorf("bcast_tx %d, muốn %d", tr.Counters.BcastTx, want)
	}
	for _, s := range h.Specs[:3] {
		if s.BcastN != 0 {
			t.Fatalf("lượt đầu không broadcast")
		}
	}
	if len(r.Summary) != 8 {
		t.Errorf("summary %d", len(r.Summary))
	}
}

func TestLatency(t *testing.T) {
	r, h, _ := runWith(t, fakehw.Default10G(), `{"mode":"latency","ip_sizes":[46],"rate":{"start":10,"step":10},"latency":{"rate_from":"manual","rate_pct":50,"repeats":3,"latency_s":10}}`, 0, nil)
	mr := modeResult[map[string]result.LatencyResult](t, r.Results[0])
	a := mr[result.DirP1P2]
	// lat_avg thô = 220 tick = 1408 ns; store_and_forward trừ 64·8/10 Gb/s = 51,2 ns.
	if len(a.Repeats) != 3 || !near(pct(a.BitForwardingNs), 1408, 1e-6) || !near(pct(a.LatAvgNs), 1356.8, 1e-6) ||
		a.Definition != result.DUTStoreAndForward || pct(a.RatePct) != 50 {
		t.Errorf("%+v", a)
	}
	if h.TrialCount() != 3 {
		t.Errorf("trials %d", h.TrialCount())
	}

	m := fakehw.Default10G()
	x := m.Dirs[result.DirP2P1]
	x.CapMilli = 30000
	m.Dirs[result.DirP2P1] = x
	r, h, _ = runWith(t, m, `{"mode":"latency","ip_sizes":[46],"rate":{"start":10,"step":10},"latency":{"repeats":2,"latency_s":10,"dut_type":"bit_forwarding"}}`, 0, nil)
	mr = modeResult[map[string]result.LatencyResult](t, r.Results[0])
	if pct(mr[result.DirP1P2].RatePct) != 60 || pct(mr[result.DirP2P1].RatePct) != 30 || len(mr[result.DirP2P1].Repeats) != 2 {
		t.Errorf("%+v", mr)
	}
	n := 0
	for _, s := range h.Specs {
		if s.Duration == 10*time.Second {
			n++
			if len(s.TxPorts) != 1 {
				t.Errorf("latency theo throughput: mỗi chiều chạy riêng")
			}
		}
	}
	if n != 4 {
		t.Errorf("số lần latency %d", n)
	}
}

func TestEstimateUpperBound(t *testing.T) {
	cases := []string{
		`{"ip_sizes":[64,1500],"rate":{"start":10,"step":10,"step_fine":1},"trial_s":5}`,
		`{"profile":"rfc2544","ip_sizes":[64],"trial_s":5}`,
		`{"mode":"frame_loss","ip_sizes":[64],"rate":{"start":10,"step":10},"trial_s":5}`,
		`{"mode":"back_to_back","ip_sizes":[64],"back_to_back":{"repeats":2}}`,
		`{"mode":"burst","ip_sizes":[64],"trial_s":2,"burst":{"burst_sizes":[16,64]}}`,
	}
	for _, js := range cases {
		cfg := mustConfig(t, js)
		clk := fakehw.NewClock(time.Unix(0, 0))
		h := fakehw.New(fakehw.Default10G(), clk)
		var total time.Duration
		e := New(h, cfg, Options{Clock: clk})
		if _, err := e.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
		over := time.Duration(result.LearningS+result.DrainS+cfg.LearnWaitS+cfg.SettleS) * time.Second
		for _, s := range h.Specs {
			total += s.Duration + over
		}
		if est := Estimate(cfg); est < total.Seconds() {
			t.Errorf("%s: estimate %v < thực %v", js, est, total.Seconds())
		}
	}
}
