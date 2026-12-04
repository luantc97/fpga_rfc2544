package engine

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/engine/fakehw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

type evLog struct {
	mu  sync.Mutex
	evs []string
	on  func(typ string, data any)
}

func (l *evLog) publish(typ string, data any) {
	l.mu.Lock()
	l.evs = append(l.evs, typ)
	on := l.on
	l.mu.Unlock()
	if on != nil {
		on(typ, data)
	}
}

func (l *evLog) has(typ string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, e := range l.evs {
		if e == typ {
			return true
		}
	}
	return false
}

func mustConfig(t *testing.T, js string) *result.TestConfig {
	t.Helper()
	c, err := result.ParseConfig([]byte(js))
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	return c
}

func runWith(t *testing.T, m fakehw.Model, js string, hold time.Duration, setup func(e *Engine, l *evLog)) (*result.Result, *fakehw.HW, *evLog) {
	t.Helper()
	clk := fakehw.NewClock(time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC))
	h := fakehw.New(m, clk)
	h.HoldDuration = hold
	l := &evLog{}
	e := New(h, mustConfig(t, js), Options{TestID: "t1", SWVersion: "test", Clock: clk, Publish: l.publish})
	if setup != nil {
		setup(e, l)
	}
	r, err := e.Run(context.Background())
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return r, h, l
}

func verdict(t *testing.T, r *result.Result, idx int, d string) result.Verdict {
	t.Helper()
	dir, ok := r.Results[idx].Directions[d]
	if !ok {
		t.Fatalf("thiếu chiều %s", d)
	}
	return dir.Verdict
}

func pct(p *float64) float64 {
	if p == nil {
		return -1
	}
	return *p
}

func TestLinearBasic(t *testing.T) {
	r, h, l := runWith(t, fakehw.Default10G(), `{"ip_sizes":[64,1500],"rate":{"start":10,"step":10,"step_fine":1}}`, 0, nil)
	if r.Test.Status != result.StatusCompleted {
		t.Fatalf("status %s %s", r.Test.Status, r.Test.Error)
	}
	for i := range r.Results {
		for _, d := range []string{result.DirP1P2, result.DirP2P1} {
			v := verdict(t, r, i, d)
			if v.Status != result.VerdictOK || pct(v.MaxPassPct) != 64 {
				t.Errorf("size %d %s: %s %v", r.Results[i].IPSize, d, v.Status, pct(v.MaxPassPct))
			}
			if v.LatencyNsAtMax == nil || v.L1Mbps == nil || *v.L1Mbps != 6400 {
				t.Errorf("thiếu latency/l1: %+v", v)
			}
		}
	}
	// coarse 10..70 (7) + fine 61..64 (pass 61,62,63,64; fail 65) = 5 → 12 mỗi size
	if h.TrialCount() != 24 {
		t.Errorf("số lần thử %d", h.TrialCount())
	}
	if len(r.Summary) != 4 {
		t.Errorf("summary %d", len(r.Summary))
	}
	for _, ev := range []string{EvTestStarted, EvSizeStarted, EvProbeDone, EvTrialStarted, EvTrialDone, EvSizeDone, EvTestDone} {
		if !l.has(ev) {
			t.Errorf("thiếu sự kiện %s", ev)
		}
	}
	if _, err := json.Marshal(r); err != nil {
		t.Fatal(err)
	}
}

func TestBinaryBasic(t *testing.T) {
	m := fakehw.Default10G()
	d := m.Dirs["p2_to_p1"]
	d.CapMilli = 37500
	m.Dirs["p2_to_p1"] = d
	r, _, _ := runWith(t, m, `{"profile":"rfc2544","ip_sizes":[512],"throughput":{"resolution_pct":0.5}}`, 0, nil)
	v1 := verdict(t, r, 0, result.DirP1P2)
	v2 := verdict(t, r, 0, result.DirP2P1)
	if v1.Status != result.VerdictOK || pct(v1.MaxPassPct) > 64 || pct(v1.MaxPassPct) < 63.5 {
		t.Errorf("p1_to_p2 %s %v", v1.Status, pct(v1.MaxPassPct))
	}
	if v2.Status != result.VerdictOK || pct(v2.MaxPassPct) > 37.5 || pct(v2.MaxPassPct) < 37 {
		t.Errorf("p2_to_p1 %s %v", v2.Status, pct(v2.MaxPassPct))
	}
}

func TestStatusesAndFlags(t *testing.T) {
	m := fakehw.Default10G()
	a := m.Dirs["p1_to_p2"]
	a.CapMilli = 100000
	m.Dirs["p1_to_p2"] = a
	b := m.Dirs["p2_to_p1"]
	b.CapMilli = 5000
	m.Dirs["p2_to_p1"] = b
	r, _, _ := runWith(t, m, `{"ip_sizes":[128],"rate":{"start":10,"step":30}}`, 0, nil)
	if v := verdict(t, r, 0, result.DirP1P2); v.Status != result.VerdictAtMax || pct(v.MaxPassPct) != 100 {
		t.Errorf("at_max: %+v", v)
	}
	if v := verdict(t, r, 0, result.DirP2P1); v.Status != result.VerdictBelowStart || v.MaxPassPct != nil {
		t.Errorf("below_start: %+v", v)
	}

	m = fakehw.Default10G()
	a = m.Dirs["p1_to_p2"]
	a.NoPath = true
	a.PTB = true
	m.Dirs["p1_to_p2"] = a
	b = m.Dirs["p2_to_p1"]
	b.ExtraPass = []int64{80000}
	m.Dirs["p2_to_p1"] = b
	r, _, _ = runWith(t, m, `{"ip_sizes":[128],"rate":{"start":10,"step":10}}`, 0, nil)
	if v := verdict(t, r, 0, result.DirP1P2); v.Status != result.VerdictMTUExceeded {
		t.Errorf("mtu: %+v", v)
	}
	if v := verdict(t, r, 0, result.DirP2P1); v.Status != result.VerdictOK || result.HasFlag(v.Flags, result.FlagNonMonotonic) {
		t.Errorf("dừng khi mọi chiều chấm được đã rớt: %+v", v)
	}
	for _, tr := range r.Results[0].Directions[result.DirP1P2].Trials {
		if tr.Counted {
			t.Errorf("chiều no_path không được chấm")
		}
	}

	a.NoPath, a.PTB, a.CapMilli = false, false, 100000
	m.Dirs["p1_to_p2"] = a
	r, _, _ = runWith(t, m, `{"ip_sizes":[128],"rate":{"start":10,"step":10}}`, 0, nil)
	if v := verdict(t, r, 0, result.DirP2P1); v.Status != result.VerdictOK || pct(v.MaxPassPct) != 60 ||
		!result.HasFlag(v.Flags, result.FlagNonMonotonic) {
		t.Errorf("non_monotonic: %+v", v)
	}
}

func TestLinkDownRetry(t *testing.T) {
	m := fakehw.Default10G()
	m.Faults = []fakehw.Fault{{SeqNo: 2, Type: "link_down"}}
	r, h, _ := runWith(t, m, `{"ip_sizes":[64],"rate":{"start":50,"step":10}}`, 0, nil)
	if r.Test.Status != result.StatusCompleted {
		t.Fatalf("status %s", r.Test.Status)
	}
	if v := verdict(t, r, 0, result.DirP1P2); pct(v.MaxPassPct) != 60 {
		t.Errorf("%+v", v)
	}
	tr := r.Results[0].Directions[result.DirP1P2].Trials
	if tr[1].Valid || !tr[2].Valid || tr[1].RatePct != tr[2].RatePct {
		t.Errorf("thử lại sai: %+v %+v", tr[1], tr[2])
	}
	if h.TrialCount() != 4 {
		t.Errorf("trials %d", h.TrialCount())
	}

	m.Faults = []fakehw.Fault{{SeqNo: 2, Type: "link_dead"}}
	r, _, _ = runWith(t, m, `{"ip_sizes":[64,128],"rate":{"start":50,"step":10}}`, 0, nil)
	if r.Test.Status != result.StatusError || len(r.Results) != 1 {
		t.Fatalf("link chết: %s %d", r.Test.Status, len(r.Results))
	}
	if v := verdict(t, r, 0, result.DirP1P2); v.Status != result.VerdictInvalid {
		t.Errorf("%+v", v)
	}
}

func TestNeighborStops(t *testing.T) {
	m := fakehw.Default10G()
	m.Faults = []fakehw.Fault{{SeqNo: 3, Type: "neighbor"}}
	r, h, _ := runWith(t, m, `{"ip_sizes":[64],"rate":{"start":10,"step":10}}`, 0, nil)
	if r.Test.Status != result.StatusError || h.TrialCount() != 3 {
		t.Fatalf("%s %d", r.Test.Status, h.TrialCount())
	}
	v := verdict(t, r, 0, result.DirP2P1)
	if v.Status != result.VerdictInvalid || !result.HasFlag(v.Flags, result.FlagNeighborChanged) {
		t.Errorf("%+v", v)
	}
}

func TestAbort(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	clk := fakehw.NewClock(time.Unix(0, 0))
	h := fakehw.New(fakehw.Default10G(), clk)
	n := 0
	pub := func(typ string, data any) {
		if typ == EvTrialDone {
			n++
			if n == 2 {
				cancel()
			}
		}
	}
	e := New(h, mustConfig(t, `{"ip_sizes":[64],"rate":{"start":10,"step":10}}`), Options{Clock: clk, Publish: pub})
	r, err := e.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if r.Test.Status != result.StatusAborted {
		t.Fatalf("%s", r.Test.Status)
	}
}
