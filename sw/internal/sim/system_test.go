package sim

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
)

func newSys(t *testing.T, o Options) *System {
	t.Helper()
	s, err := NewSystem(o, SetupDefault)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func runTrial(t *testing.T, s *System, spec hw.TrialSpec) hw.TrialCounters {
	t.Helper()
	ctx := context.Background()
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	tc, err := s.HW.RunTrial(ctx, spec)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return tc
}

func lost(tc hw.TrialCounters, from, to hw.PortID) int64 {
	rx := tc.Ports[to].Rx
	return int64(tc.Ports[from].Tx.TxPkts) - int64(rx.RxPkts-rx.Dup-rx.PayloadErr)
}

func TestThroughputAroundCapacity(t *testing.T) {
	s := newSys(t, Options{})
	s.Dev.SetDUT(P1toP2, DUT{CapacityPct: 64, BufferFrames: 500, LatencyNs: 3000})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 494, TxPorts: []hw.PortID{hw.P1, hw.P2}, RatePct: 60, Duration: 30 * time.Second}
	tc := runTrial(t, s, spec)
	fps := 0.6 * 10e9 / 8 / float64(494+38)
	wantTx := fps * 30
	if got := float64(tc.Ports[hw.P1].Tx.TxPkts); math.Abs(got-wantTx)/wantTx > 1e-4 {
		t.Errorf("tx_pkts = %v, muốn ≈ %v", got, wantTx)
	}
	if l := lost(tc, hw.P1, hw.P2); l != 0 {
		t.Errorf("60%% < capacity 64%%: lost = %d", l)
	}
	if l := lost(tc, hw.P2, hw.P1); l != 0 {
		t.Errorf("p2→p1 DUT lý tưởng: lost = %d", l)
	}
	rx := tc.Ports[hw.P2].Rx
	if rx.LatCount != rx.RxPkts || rx.LatMin == 0 {
		t.Errorf("lat_count %d rx %d min %d", rx.LatCount, rx.RxPkts, rx.LatMin)
	}
	wantLat := uint32(469) // 3 µs × 156,25 MHz = 468,75
	if d := int(rx.LatMin) - int(wantLat); d < -1 || d > 1 {
		t.Errorf("lat_min = %d tick, muốn %d", rx.LatMin, wantLat)
	}
	var hsum uint64
	for _, h := range rx.Hist {
		hsum += h
	}
	if hsum != rx.LatCount {
		t.Errorf("tổng histogram %d ≠ lat_count %d", hsum, rx.LatCount)
	}
	dur := float64(tc.EndTb-tc.StartTb) / 156.25e6
	if math.Abs(dur-30) > 1e-3 {
		t.Errorf("dur_s = %v", dur)
	}

	spec.RatePct = 70
	tc = runTrial(t, s, spec)
	l := lost(tc, hw.P1, hw.P2)
	want := (0.70-0.64)/0.70*float64(tc.Ports[hw.P1].Tx.TxPkts) - 500
	if math.Abs(float64(l)-want) > want*1e-3+2 {
		t.Errorf("70%%: lost = %d, muốn ≈ %.0f", l, want)
	}
	if tc.Ports[hw.P2].Rx.GapEvents == 0 || tc.Ports[hw.P2].Rx.LossLastTs == 0 {
		t.Errorf("gap_events/loss_last_ts không được đặt")
	}
	if tc.TrialID == 0 {
		t.Error("trial_id = 0")
	}
}

func TestLearningNoPathAndPTB(t *testing.T) {
	s := newSys(t, Options{})
	ev, cancel := s.HW.Events()
	defer cancel()
	s.Dev.SetDUT(P1toP2, DUT{Disconnected: true})
	s.Dev.SetDUT(P2toP1, DUT{CapacityPct: 100, BufferFrames: 100, LatencyNs: 1000, MTU: 1000})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 1500, TxPorts: []hw.PortID{hw.P1, hw.P2}, RatePct: 10, Duration: time.Second}
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatal(err)
	}
	lr, err := s.HW.RunLearning(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if lr.LearnTx[hw.P1] != 1001 || lr.LearnTx[hw.P2] != 1001 {
		t.Errorf("learn_tx = %v, muốn 1001 (1 s ở 1000 pps, gói đầu ở start_tb)", lr.LearnTx)
	}
	if lr.LearnRx[hw.P2] != 0 || lr.LearnRx[hw.P1] != 0 {
		t.Errorf("learn_rx = %v, muốn 0 (no_path / MTU)", lr.LearnRx)
	}
	if !lr.PTBSeen[hw.P2] || lr.PTBSeen[hw.P1] {
		t.Errorf("PTBSeen = %v", lr.PTBSeen)
	}
	deadline := time.After(2 * time.Second)
	for {
		select {
		case e := <-ev:
			if e.Type == hw.EventICMPPTB && e.Port == hw.P2 {
				return
			}
		case <-deadline:
			t.Fatal("không có sự kiện icmp_ptb")
		}
	}
}

func TestLearningCountsAfterTrial(t *testing.T) {
	s := newSys(t, Options{})
	spec := hw.TrialSpec{IPVersion: 6, IPSize: 82, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: 2 * time.Second}
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		lr, err := s.HW.RunLearning(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if lr.LearnRx[hw.P2] != 1001 || lr.LearnTx[hw.P2] != 0 {
			t.Errorf("lần %d: learn = %+v", i, lr)
		}
		runTrial(t, s, spec)
	}
}

func TestBackToBackPktLimit(t *testing.T) {
	s := newSys(t, Options{})
	s.Dev.SetDUT(P1toP2, DUT{CapacityPct: 80, BufferFrames: 1000, LatencyNs: 1000})
	n := uint64(4000)
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 46, TxPorts: []hw.PortID{hw.P1}, RatePct: 100, PktLimit: n, Duration: 3 * time.Second}
	tc := runTrial(t, s, spec)
	if tc.Ports[hw.P1].Tx.TxPkts != n {
		t.Fatalf("tx = %d", tc.Ports[hw.P1].Tx.TxPkts)
	}
	if l := lost(tc, hw.P1, hw.P2); l != 0 { // 4000 × 0,2 = 800 < 1000
		t.Errorf("N=4000 lost = %d", l)
	}
	spec.PktLimit = 10000 // 10000 × 0,2 = 2000 > 1000 → mất ≈ 1000
	tc = runTrial(t, s, spec)
	if l := lost(tc, hw.P1, hw.P2); l < 990 || l > 1010 {
		t.Errorf("N=10000 lost = %d, muốn ≈ 1000", l)
	}
	if end := float64(tc.EndTb-tc.StartTb) / 156.25e6; end > 0.1 {
		t.Errorf("trial chưa dừng khi đủ PKT_LIMIT: %v s", end)
	}
}

func TestRecoveryPhase2(t *testing.T) {
	s := newSys(t, Options{})
	s.Dev.SetDUT(P1toP2, DUT{CapacityPct: 50, BufferFrames: 200, LatencyNs: 1000})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 55, Phase2: 10 * time.Second,
		Rate2Pct: 27.5, Duration: 15 * time.Second}
	tc := runTrial(t, s, spec)
	a := tc.Ports[hw.P1].Tx.Phase2Tb
	b := tc.Ports[hw.P2].Rx.LossLastTs
	if a == 0 || b == 0 {
		t.Fatalf("phase2_tb %d loss_last_ts %d", a, b)
	}
	if want := tc.StartTb + 10*156_250_000; a != want {
		t.Errorf("phase2_tb = %d, muốn %d", a, want)
	}
	if d := int64(b) - int64(a); d > 156 || d < -156 { // ±1 µs: DUT tail-drop hồi phục tức thì (R-08)
		t.Errorf("B − A = %d tick", d)
	}
}

func TestBurstAndBroadcast(t *testing.T) {
	s := newSys(t, Options{})
	s.Dev.SetDUT(P1toP2, DUT{CapacityPct: 50, BufferFrames: 100, LatencyNs: 1000, ForwardBroadcast: true})
	// chùm 64 khung ở 100 %, chu kỳ đủ dài: hàng tăng 32 < 100 → không mất
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 100, BurstN: 64,
		BurstPeriod: 100 * time.Microsecond, Duration: 5 * time.Second}
	tc := runTrial(t, s, spec)
	wantTx := 5.0 / 100e-6 * 64
	if got := float64(tc.Ports[hw.P1].Tx.TxPkts); math.Abs(got-wantTx) > 64 {
		t.Errorf("tx = %v, muốn ≈ %v", got, wantTx)
	}
	if l := lost(tc, hw.P1, hw.P2); l != 0 {
		t.Errorf("burst 64: lost = %d", l)
	}
	spec.BurstN = 400 // hàng tăng 200 > 100 → mất ≈ 100 mỗi chùm
	tc = runTrial(t, s, spec)
	if l := lost(tc, hw.P1, hw.P2); l == 0 {
		t.Error("burst 400: không mất")
	}
	// broadcast mỗi 99 gói test (1 %)
	spec = hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, BcastN: 99, Duration: 2 * time.Second}
	tc = runTrial(t, s, spec)
	tx := tc.Ports[hw.P1].Tx
	if tx.BcastTx != tx.TxPkts/99 || tc.Ports[hw.P2].Rx.BcastRx != tx.BcastTx {
		t.Errorf("bcast_tx %d bcast_rx %d tx %d", tx.BcastTx, tc.Ports[hw.P2].Rx.BcastRx, tx.TxPkts)
	}
}

func TestDUTResetOutage(t *testing.T) {
	s := newSys(t, Options{})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: 20 * time.Second}
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(5 * time.Millisecond) // ≈ 5 s sim
		s.Dev.DUTReset(3 * time.Second)
	}()
	tc, err := s.HW.RunTrial(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	iat := float64(tc.Ports[hw.P2].Rx.IatMax) / 156.25e6
	if math.Abs(iat-3) > 0.01 {
		t.Errorf("iat_max = %v s, muốn ≈ 3 s", iat)
	}
}

func TestAbort(t *testing.T) {
	s := newSys(t, Options{})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1, hw.P2}, RatePct: 50, Duration: 300 * time.Second}
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	tc, err := s.HW.RunTrial(ctx, spec)
	if !errors.Is(err, context.DeadlineExceeded) || !tc.Aborted {
		t.Fatalf("err = %v aborted = %v", err, tc.Aborted)
	}
	if tc.Ports[hw.P1].Tx.TxPkts == 0 || lost(tc, hw.P1, hw.P2) != 0 {
		t.Errorf("snapshot lần thử dở: tx %d lost %d", tc.Ports[hw.P1].Tx.TxPkts, lost(tc, hw.P1, hw.P2))
	}
	if d := float64(tc.EndTb-tc.StartTb) / 156.25e6; d > 100 {
		t.Errorf("không dừng sớm: %v s", d)
	}
}

func TestPrepareErrors(t *testing.T) {
	s, err := NewSystem(Options{}, nil) // chưa cấu hình IP / next-hop
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: time.Second}
	if err := s.HW.PrepareTrial(spec); !errors.Is(err, hw.ErrNoNextHop) {
		t.Errorf("chưa apply: %v", err)
	}
	bad := spec
	bad.IPVersion, bad.IPSize = 6, 60
	if err := s.HW.PrepareTrial(bad); !errors.Is(err, hw.ErrInvalidSpec) {
		t.Errorf("v6 ip_size 60: %v", err)
	}
	s.Dev.SetCable(hw.P2, false)
	if err := s.HW.PrepareTrial(spec); !errors.Is(err, hw.ErrLinkDown) {
		t.Errorf("cáp rút: %v", err)
	}
}

func TestLockAndBusy(t *testing.T) {
	s := newSys(t, Options{})
	unlock, err := s.HW.Lock("test-1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.HW.Lock("test-2"); !errors.Is(err, hw.ErrBusy) {
		t.Errorf("khóa hai lần: %v", err)
	}
	if err := s.HW.SetSpeed(context.Background(), hw.P1, hw.SpeedSet1G); !errors.Is(err, hw.ErrBusy) {
		t.Errorf("SetSpeed khi đang đo: %v", err)
	}
	if _, err := s.HW.Selftest(context.Background()); !errors.Is(err, hw.ErrBusy) {
		t.Errorf("Selftest khi đang đo: %v", err)
	}
	// người giữ khóa vẫn chạy trial được
	runTrial(t, s, hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: time.Second})
	unlock()
	if err := s.HW.SetSpeed(context.Background(), hw.P1, hw.SpeedSet10G); err != nil {
		t.Errorf("SetSpeed khi rảnh: %v", err)
	}
}

func TestNeighborChangedDuringTrial(t *testing.T) {
	s := newSys(t, Options{})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: 10 * time.Second}
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(3 * time.Millisecond)
		s.Slow.ChangeNeighbor(hw.P1, 4, []byte{2, 0xee, 0, 0, 0, 9})
	}()
	tc, err := s.HW.RunTrial(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !tc.NeighborChanged {
		t.Error("NeighborChanged = false")
	}
}

func TestSelftest(t *testing.T) {
	for _, v := range []hw.Variant{hw.Variant10G, hw.Variant40G} {
		s := newSys(t, Options{Variant: v})
		res, err := s.HW.Selftest(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range res.Items {
			t.Logf("%s %s: %v %s", v, it.Name, it.Pass, it.Detail)
		}
		if !res.Pass {
			t.Errorf("%s: selftest FAIL", v)
		}
		// selftest khôi phục cấu hình: trial thường vẫn không mất gói
		tc := runTrial(t, s, hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: time.Second})
		if l := lost(tc, hw.P1, hw.P2); l != 0 || tc.Ports[hw.P1].Tx.InjDrop != 0 {
			t.Errorf("%s sau selftest: lost %d inj_drop %d", v, l, tc.Ports[hw.P1].Tx.InjDrop)
		}
	}
}

func TestProgress(t *testing.T) {
	s := newSys(t, Options{TimeScale: 100})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: 5 * time.Second}
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if _, err := s.HW.RunTrial(context.Background(), spec); err != nil {
			t.Error(err)
		}
	}()
	time.Sleep(25 * time.Millisecond) // ≈ 2,5 s sim
	pr := s.HW.Progress()
	if !pr.Running || pr.TxPkts[hw.P1] == 0 || pr.ElapsedTb == 0 {
		t.Errorf("progress = %+v", pr)
	}
	<-done
	if s.HW.Progress().Running {
		t.Error("vẫn Running sau khi xong")
	}
}

// GEN_UNDERRUN (C2 v1.1, ADR-017): bit dính, W1C; daemon xóa trước lần thử và báo cảnh báo khi bit bật.
func TestGenUnderrunWarning(t *testing.T) {
	s := newSys(t, Options{GenUnderrun: map[hw.PortID]bool{hw.P1: true}})
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P2}, RatePct: 50, Duration: time.Second}
	tc := runTrial(t, s, spec)
	for _, w := range tc.Warnings {
		if strings.Contains(w, "GEN_UNDERRUN") {
			t.Fatalf("p1 không phát mà vẫn có cảnh báo: %q", w)
		}
	}
	spec.TxPorts = []hw.PortID{hw.P1, hw.P2}
	tc = runTrial(t, s, spec)
	var n int
	for _, w := range tc.Warnings {
		if strings.Contains(w, "GEN_UNDERRUN") {
			n++
			if !strings.HasPrefix(w, hw.P1.String()) {
				t.Errorf("cảnh báo sai cổng: %q", w)
			}
		}
	}
	if n != 1 {
		t.Fatalf("muốn đúng 1 cảnh báo GEN_UNDERRUN ở p1, có %d: %q", n, tc.Warnings)
	}
	r := port.Regs(s.Dev.Region(hal.BlockRegs), int(hw.P1))
	if !port.ReadStatus(r).GenUnderrun {
		t.Fatal("bit phải còn dính sau lần thử")
	}
	port.ClearGenUnderrun(r)
	if port.ReadStatus(r).GenUnderrun {
		t.Fatal("W1C không xóa bit")
	}
}
