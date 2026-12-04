package result

import (
	"encoding/csv"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func errPaths(t *testing.T, err error) []string {
	t.Helper()
	var ce ConfigErrors
	if !errors.As(err, &ce) {
		t.Fatalf("muốn ConfigErrors, có %v", err)
	}
	var out []string
	for _, e := range ce {
		out = append(out, e.Path)
	}
	return out
}

func TestParseConfigAllErrorsWithPaths(t *testing.T) {
	_, err := ParseConfig([]byte(`{"ip_sizes":[64,10,64],"rate":{"start":0,"step":-1,"max":200},"trial_s":0,"mode":"x","zz":1,"burst":{"burst_sizes":[0]}}`))
	got := strings.Join(errPaths(t, err), ",")
	for _, want := range []string{"zz", "mode", "ip_sizes[1]", "ip_sizes[2]", "rate.start", "rate.step", "rate.max", "trial_s", "burst.burst_sizes[0]"} {
		if !strings.Contains(","+got+",", ","+want+",") {
			t.Errorf("thiếu lỗi %s trong %s", want, got)
		}
	}
	_, err = ParseConfig([]byte(`{"ip_sizes":[64],"rate":{"start":50,"step":10,"max":40,"step_fine":10}}`))
	if p := errPaths(t, err); len(p) != 2 || p[0] != "rate.start" || p[1] != "rate.step_fine" {
		t.Errorf("%v", p)
	}
	_, err = ParseConfig([]byte(`not json`))
	if p := errPaths(t, err); len(p) != 1 {
		t.Errorf("%v", p)
	}
}

func TestConfigDefaultsAndNormalization(t *testing.T) {
	c, err := ParseConfig([]byte(`{"profile":"rfc2544","ip_version":6}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.IPSizes[0] != 64 || c.IPSizes[6] != 1500 || c.TrialS != 60 || c.LearnWaitS != 2 || c.SettleS != 5 ||
		c.Throughput.Search != SearchBinary || c.Rate.Start != 10 || c.Rate.Max != 100 || c.Throughput.SearchTrialS != 60 {
		t.Errorf("%+v", c)
	}
	c, err = ParseConfig([]byte(`{"frame_sizes":[64,1518],"rate":{"start":12.34567,"step":5.0004}}`))
	if err != nil {
		t.Fatal(err)
	}
	if c.IPSizes[0] != 46 || c.IPSizes[1] != 1500 || c.Rate.Start != 12.346 || c.Rate.Step != 5 || c.TrialS != 30 ||
		c.Throughput.Search != SearchLinear || c.Mode != ModeThroughput || c.Direction != DirBidir {
		t.Errorf("%+v", c)
	}
	// rate chỉ bắt buộc khi mode dùng lưới tốc độ.
	if _, err := ParseConfig([]byte(`{"mode":"burst","ip_sizes":[64]}`)); err != nil {
		t.Errorf("burst không cần rate: %v", err)
	}
	if _, err := ParseConfig([]byte(`{"mode":"recovery","ip_sizes":[64]}`)); err == nil {
		t.Errorf("recovery không có throughput_pct cần rate")
	}
	if !(&TestConfig{Mode: ModeReset}).NeedsRate() || (&TestConfig{Mode: ModeBackToBack}).NeedsRate() {
		t.Error("NeedsRate")
	}
}

func TestCheckRuntime(t *testing.T) {
	c, _ := ParseConfig([]byte(`{"ip_version":6,"direction":"p2_to_p1","ip_sizes":[64],"rate":{"start":1,"step":1}}`))
	errs := CheckRuntime(c, PortRuntime{Port: "p1", LinkUp: true, LineRateMbps: 10000},
		PortRuntime{Port: "p2", LinkUp: false, LineRateMbps: 1000, NextHopV4: true})
	if len(errs) != 3 {
		t.Errorf("%v", errs)
	}
}

func TestSavedConfig(t *testing.T) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	c, _ := ParseConfig([]byte(`{"profile":"rfc2544"}`))
	s := NewSavedConfig("rfc-full", "mô tả", c, CreatedBy{Variant: "10g", SWVersion: "1.0.0"}, now)
	b, err := MarshalSaved(s)
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseSavedConfig(b, "x.json", "40g")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := MarshalSaved(p.Saved)
	if string(b) != string(b2) {
		t.Errorf("lưu → tải lên không giống hệt:\n%s\n%s", b, b2)
	}
	if len(p.Warnings) != 1 || p.Bare {
		t.Errorf("%+v", p)
	}
	// Cấu hình trần: tên từ file.
	p, err = ParseSavedConfig([]byte(`{"ip_sizes":[64],"rate":{"start":1,"step":1}}`), "/tmp/lab A.tput.json", "10g")
	if err != nil || !p.Bare || p.Saved.Name != "lab A" {
		t.Fatalf("%v %+v", err, p)
	}
	cases := map[string]string{
		`{"kind":"tput_test_config","schema_version":2,"name":"a","config":{"profile":"rfc2544"}}`:                        "schema_version",
		`{"kind":"other","schema_version":1,"name":"a","config":{"profile":"rfc2544"}}`:                                   "kind",
		`{"kind":"tput_test_config","schema_version":1,"name":"","config":{"profile":"rfc2544"}}`:                         "name",
		`{"kind":"tput_test_config","schema_version":1,"name":"a","config":{"rate":{"start":0}}}`:                         "config.rate.start",
		`{"kind":"tput_test_config","schema_version":1,"name":"a","config":{"profile":"rfc2544"},"extra":1}`:              "extra",
		`{"kind":"tput_test_config","schema_version":1,"name":"a"}`:                                                       "config",
		`{"kind":"tput_test_config","schema_version":1,"name":"a","created_at":"hôm qua","config":{"profile":"rfc2544"}}`: "created_at",
	}
	for in, want := range cases {
		_, err := ParseSavedConfig([]byte(in), "", "10g")
		if err == nil {
			t.Errorf("phải lỗi: %s", in)
			continue
		}
		if !strings.Contains(","+strings.Join(errPaths(t, err), ",")+",", ","+want+",") {
			t.Errorf("%s: muốn lỗi %s, có %v", in, want, err)
		}
	}
	big := `{"name":"` + strings.Repeat("x", SavedConfigMaxBytes) + `"}`
	if _, err := ParseSavedConfig([]byte(big), "", ""); err == nil {
		t.Error("file quá lớn phải bị từ chối")
	}
	if DownloadFilename(`a/b:"c"`) != "a_b__c_.tput.json" || DownloadFilename(" ") != "config.tput.json" {
		t.Error(DownloadFilename(`a/b:"c"`))
	}
}

func TestDeriveFormulas(t *testing.T) {
	c := Counters{TxPkts: 1000, RxPkts: 990, Dup: 5, PayloadErr: 3, InjDrop: 2, InjDup: 1, BcastTx: 10, BcastRx: 9,
		StartTb: 0, EndTb: 156250000}
	d := Derive(&c, 46, 156250000)
	if d.RxGood != 982 || d.Lost != 18 || d.LossPct != 1.8 {
		t.Errorf("%+v", d)
	}
	if math.Abs(d.TxL1Mbps-1009*672/1e6) > 1e-9 || math.Abs(d.RxL1Mbps-991*672/1e6) > 1e-9 || d.RxFPS != 982 {
		t.Errorf("%+v", d)
	}
	if !Passes(true, &c, &d, 1.8) || Passes(true, &c, &d, 1.7) || Passes(false, &c, &d, 5) {
		t.Error("Passes")
	}
	c.RxPkts = 1010
	if d := Derive(&c, 46, 156250000); d.Lost >= 0 || Passes(true, &c, &d, 50) {
		t.Error("lost < 0 không đạt")
	}
	l := Latency(&Counters{LatCount: 2, LatSum: 400, LatMin: 150, LatMax: 250, JitCount: 1, JitSum: 100, JitMax: 100}, 156250000, nil)
	if l.Raw.Avg != 1280 || l.Raw.Min != 960 || *l.JitterAvg != 640 || l.Calibrated != nil {
		t.Errorf("%+v", l)
	}
	if l := Latency(&Counters{}, 156250000, nil); l.Raw != nil {
		t.Error("lat_count = 0 → không có latency")
	}
}

func TestMACLimitAndTheory(t *testing.T) {
	// docs/03 §7.1: 343 kích thước bị giới hạn ở DW = 32, 156,25 MHz, 40G.
	n := 0
	for s := 46; s <= 1600; s++ {
		if MACLimitPct(s, 32, 156250000, 40000) < 100 {
			n++
		}
	}
	if n != 343 {
		t.Errorf("số kích thước bị giới hạn %d, tài liệu ghi 343", n)
	}
	for _, s := range []int{46, 64, 110, 238, 494, 1006, 1262, 1500} {
		if MACLimitPct(s, 32, 156250000, 40000) != 100 || MACLimitPct(s, 8, 156250000, 10000) != 100 {
			t.Errorf("%d không được giới hạn", s)
		}
	}
	th := MakeTheory(46, 10000, 8, 156250000)
	if th.MaxPPS != 14880952.381 || th.MACLimited {
		t.Errorf("%+v", th)
	}
}

func TestCalibrationOffset(t *testing.T) {
	cal := &Calibration{LatencyOffsetNs: map[string]map[string]float64{"p1_to_p2": {"64": 800, "128": 900, "x": 1}}}
	for in, want := range map[int]float64{46: 800, 64: 800, 96: 850, 128: 900, 1600: 900} {
		if got := CalibrationOffset(cal, "p1_to_p2", in); got == nil || *got != want {
			t.Errorf("%d: %v", in, got)
		}
	}
	if CalibrationOffset(cal, "p2_to_p1", 64) != nil {
		t.Error("thiếu chiều → nil")
	}
}

func TestCSV(t *testing.T) {
	c, _ := ParseConfig([]byte(`{"ip_sizes":[64],"rate":{"start":1,"step":1}}`))
	x := 10.0
	r := &Result{Test: TestInfo{ID: "t1", Config: c}, Device: Device{Variant: "10g"}, Ports: Ports{P1: Port{Speed: "10g"}},
		Results: []SizeResult{{IPSize: 64, FrameSize: 82, Directions: map[string]*Direction{
			"p1_to_p2": {Verdict: Verdict{Status: "ok", MaxPassPct: &x, Flags: []string{"pause_seen", "anomaly"}},
				Trials: []*TrialRecord{{SeqNo: 1, Phase: "coarse", RatePct: 1, LatencyNs: LatencyNs{Raw: &MinAvgMax{1, 2, 3}}}}}}}}}
	r.Summary = BuildSummary(r)
	rows, err := csv.NewReader(strings.NewReader(string(ResultCSV(r)))).ReadAll()
	if err != nil || len(rows) != 2 || len(rows[0]) != 41 || len(rows[1]) != 41 {
		t.Fatalf("%v %v", err, rows)
	}
	if strings.Join(rows[0], ",") != "test_id,variant,speed,ip_version,ip_size,frame_size,broadcast,direction,seq_no,phase,rate_pct,valid,pass,counted,tx_pkts,rx_pkts,rx_good,lost,loss_pct,dup,late,late_old,payload_err,stale,pause_rx,bcast_tx,bcast_rx,tx_l1_mbps,rx_l1_mbps,rx_ip_mbps,rx_fps,lat_min_ns,lat_avg_ns,lat_max_ns,lat_cal_min_ns,lat_cal_avg_ns,lat_cal_max_ns,jit_avg_ns,jit_max_ns,verdict_status,max_pass_pct" {
		t.Errorf("header %v", rows[0])
	}
	if rows[1][31] != "1" || rows[1][34] != "" || rows[1][40] != "10" {
		t.Errorf("%v", rows[1])
	}
	rows, _ = csv.NewReader(strings.NewReader(string(SummaryCSV(r)))).ReadAll()
	if len(rows) != 2 || rows[1][9] != "pause_seen;anomaly" || len(rows[0]) != 15 {
		t.Errorf("%v", rows)
	}
	if strings.HasPrefix(string(ResultCSV(r)), "\xef\xbb\xbf") {
		t.Error("không BOM")
	}
}

func TestStore(t *testing.T) {
	s := &Store{Root: t.TempDir()}
	c, _ := ParseConfig([]byte(`{"mode":"burst","ip_sizes":[64]}`))
	for i, id := range []string{"20261204-100000-aaaa", "20261204-110000-bbbb"} {
		r := &Result{SchemaVersion: 1, Test: TestInfo{ID: id, Name: "n", Status: StatusCompleted, Config: c,
			StartedAt: []string{"2026-12-04T10:00:00Z", "2026-12-04T11:00:00Z"}[i]}}
		if err := s.Save(r); err != nil {
			t.Fatal(err)
		}
	}
	l, err := s.List()
	if err != nil || len(l) != 2 || l[0].ID != "20261204-110000-bbbb" || l[0].Mode != "burst" {
		t.Fatalf("%v %+v", err, l)
	}
	if _, err := s.Load("../etc"); !errors.Is(err, ErrNotFound) {
		t.Error("id xấu")
	}
	if _, err := s.File("20261204-100000-aaaa", "../../x"); !errors.Is(err, ErrNotFound) {
		t.Error("tên file xấu")
	}
	r, err := s.Load("20261204-100000-aaaa")
	if err != nil || r.Test.Config.Mode != "burst" {
		t.Fatal(err)
	}
	if err := s.Delete("20261204-100000-aaaa"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete("20261204-100000-aaaa"); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	if err := s.Save(&Result{Test: TestInfo{ID: "../x"}}); err == nil {
		t.Error("id xấu phải lỗi")
	}
	empty := &Store{Root: t.TempDir() + "/none"}
	if l, err := empty.List(); err != nil || len(l) != 0 {
		t.Error(err)
	}
}
