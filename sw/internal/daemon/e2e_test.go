package daemon

// Kiểm đầu-cuối E2E-2b (docs/07 §5) trong một tiến trình: daemon thật (device + engine + API) trên phần cứng mô
// phỏng, gọi qua socket Unix bằng apiclient (cùng client với tputctl). Mỗi mode RFC chạy với cấu hình mẫu trong
// schema/examples và mô hình DUT có giới hạn (64 % line rate, đệm 500 khung, trễ 3 µs), kết quả được so với giá trị
// mô hình DUT cho ra và kiểm nhất quán bằng engine.Check.
//
// Đặt E2E_OUT=<thư mục> để ghi result.json của từng bài (CI kiểm chúng bằng JSON Schema ở Python).

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/apiclient"
	"github.com/luantc97/fpga_rfc2544/sw/internal/engine"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
	"github.com/luantc97/fpga_rfc2544/sw/internal/sim"
)

const (
	dutCapPct  = 64
	dutBuffer  = 500
	dutLatNs   = 3000
	dutResetMs = 500
)

type env struct {
	t   *testing.T
	d   *Daemon
	c   *apiclient.Client
	cfg string // ConfigPath
	dir string
	srv *http.Server
}

func examplesDir(t *testing.T) string {
	_, f, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(f), "..", "..", "..", "schema", "examples")
}

func simOptions() *SimOptions {
	dut := sim.DUT{CapacityPct: dutCapPct, BufferFrames: dutBuffer, LatencyNs: dutLatNs, ForwardBroadcast: true}
	dual := sim.Module{Speeds: []hw.Speed{hw.Speed10G, hw.Speed1G}, Vendor: "SIM", Part: "SIM-SFP-DUAL"}
	return &SimOptions{
		Device: sim.Options{DUT: map[sim.Direction]sim.DUT{sim.P1toP2: dut, sim.P2toP1: dut},
			Modules: map[hw.PortID]sim.Module{hw.P1: dual, hw.P2: dual}},
		ResetOnOperator: dutResetMs * time.Millisecond, AutoAck: true,
	}
}

// start mở daemon trên dir (giữ dữ liệu giữa các lần mở) và phục vụ LocalHandler trên socket Unix.
func start(t *testing.T, dir string) *env {
	t.Helper()
	cfg := filepath.Join(dir, "etc", "tputd.json")
	d, err := New(Options{ConfigPath: cfg, DataDir: filepath.Join(dir, "data"), Sim: simOptions(), SWVersion: "e2e"})
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "tputd.sock")
	l, err := api.ListenUnix(sock, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: d.Server.LocalHandler()}
	go hs.Serve(l)
	c, err := apiclient.New(apiclient.Options{Socket: sock, Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, d: d, c: c, cfg: cfg, dir: dir, srv: hs}
	t.Cleanup(e.stop)
	return e
}

func (e *env) stop() {
	if e.srv == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = e.srv.Shutdown(ctx)
	_ = e.d.Close(ctx)
	e.srv = nil
}

func (e *env) do(method, path string, in, out any) error {
	_, err := e.c.Do(context.Background(), method, path, in, out)
	return err
}

func apiCode(err error) string {
	var ae *apiclient.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

// run bắt đầu một bài đo và chờ nó xong, trả kết quả đã đọc lại qua API.
func (e *env) run(t *testing.T, cfg json.RawMessage) *result.Result {
	t.Helper()
	var info api.TestInfo
	if err := e.do(http.MethodPost, "/tests", cfg, &info); err != nil {
		t.Fatalf("POST /tests: %v", err)
	}
	r := e.wait(t, info.ID, 2*time.Minute)
	if r.Test.Status != result.StatusCompleted {
		t.Fatalf("bài %s: status %s (%s)", info.ID, r.Test.Status, r.Test.Error)
	}
	return r
}

func (e *env) wait(t *testing.T, id string, max time.Duration) *result.Result {
	t.Helper()
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		var st struct {
			CurrentTest *api.TestInfo `json:"current_test"`
		}
		if err := e.do(http.MethodGet, "/status", nil, &st); err != nil {
			t.Fatal(err)
		}
		if st.CurrentTest == nil || st.CurrentTest.ID != id {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var raw json.RawMessage
	if err := e.do(http.MethodGet, "/tests/"+id, nil, &raw); err != nil {
		t.Fatalf("GET /tests/%s: %v", id, err)
	}
	var r result.Result
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("E2E_OUT"); out != "" {
		_ = os.MkdirAll(out, 0o755)
		_ = os.WriteFile(filepath.Join(out, r.Test.Config.Mode+"-"+id+".json"), raw, 0o644)
	}
	return &r
}

func example(t *testing.T, name string) json.RawMessage {
	b, err := os.ReadFile(filepath.Join(examplesDir(t), "config."+name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func modeResult(t *testing.T, sr result.SizeResult, v any) {
	t.Helper()
	if err := json.Unmarshal(sr.ModeResult, v); err != nil {
		t.Fatalf("mode_result: %v (%s)", err, sr.ModeResult)
	}
}

func TestE2ESimAllModes(t *testing.T) {
	if testing.Short() {
		t.Skip("E2E")
	}
	e := start(t, t.TempDir())

	// Q-52: 7 mẫu cấu hình có sẵn của configstore phải hợp lệ theo engine thật.
	if bad := e.d.Configs.CheckBuiltins(context.Background()); len(bad) > 0 {
		t.Errorf("mẫu có sẵn không hợp lệ: %v", bad)
	}
	// Chạy một mẫu có sẵn qua config_id (đường của web và `tputctl test run --config`).
	t.Run("builtin_throughput", func(t *testing.T) {
		r := e.run(t, json.RawMessage(`{"config_id":"builtin-throughput"}`))
		if len(r.Results) == 0 {
			t.Fatal("không có kết quả")
		}
	})

	check := func(t *testing.T, r *result.Result) {
		t.Helper()
		if ms := engine.Check(r); len(ms) > 0 {
			for _, m := range ms {
				t.Errorf("kiểm nhất quán: %s", m)
			}
		}
		for _, sr := range r.Results {
			for d, dir := range sr.Directions {
				if dir.Verdict.Status == result.VerdictInvalid {
					t.Errorf("%d %s: verdict invalid %v", sr.IPSize, d, dir.Verdict.Flags)
				}
			}
		}
	}

	t.Run("throughput_linear", func(t *testing.T) {
		r := e.run(t, example(t, "throughput_linear"))
		check(t, r)
		for _, sr := range r.Results {
			for d, dir := range sr.Directions {
				v := dir.Verdict
				if v.Status != "ok" || v.MaxPassPct == nil || *v.MaxPassPct != dutCapPct {
					t.Errorf("%d bcast=%v %s: %s max %v, cần ok %d", sr.IPSize, sr.Broadcast, d, v.Status, ptr(v.MaxPassPct), dutCapPct)
				}
			}
		}
	})
	t.Run("throughput_binary", func(t *testing.T) {
		r := e.run(t, example(t, "throughput_binary"))
		check(t, r)
		res := r.Test.Config.Throughput.ResolutionPct
		for _, sr := range r.Results {
			for d, dir := range sr.Directions {
				v := dir.Verdict
				if v.Status != "ok" || v.MaxPassPct == nil || *v.MaxPassPct > dutCapPct || *v.MaxPassPct < dutCapPct-res {
					t.Errorf("%d %s: %s max %v, cần trong [%v, %d]", sr.IPSize, d, v.Status, ptr(v.MaxPassPct), dutCapPct-res, dutCapPct)
				}
			}
		}
	})
	t.Run("latency", func(t *testing.T) {
		r := e.run(t, example(t, "latency"))
		check(t, r)
		var m map[string]struct {
			Status  string `json:"status"`
			Repeats []struct {
				LatAvgNs float64 `json:"lat_avg_ns"`
			} `json:"repeats"`
		}
		modeResult(t, r.Results[0], &m)
		for d, x := range m {
			if x.Status != "ok" || len(x.Repeats) == 0 {
				t.Fatalf("%s: %+v", d, x)
			}
			for _, rp := range x.Repeats {
				// tải ≤ khả năng DUT: không xếp hàng, latency = trễ nền (± một tick 6,4 ns)
				if !near(rp.LatAvgNs, dutLatNs, 7) {
					t.Errorf("%s: lat_avg %v ns, cần ≈ %d", d, rp.LatAvgNs, dutLatNs)
				}
			}
		}
	})
	t.Run("frame_loss", func(t *testing.T) {
		r := e.run(t, example(t, "frame_loss"))
		check(t, r)
		var m map[string]struct {
			Points []struct {
				RatePct float64 `json:"rate_pct"`
				LossPct float64 `json:"loss_pct"`
			} `json:"points"`
		}
		modeResult(t, r.Results[0], &m)
		for d, x := range m {
			if len(x.Points) == 0 {
				t.Fatalf("%s: không có điểm", d)
			}
			for _, p := range x.Points {
				// đệm 500 khung chỉ hấp thụ một phần rất nhỏ của trial: loss ≈ 1 − cap/rate
				want := math.Max(0, 1-dutCapPct/p.RatePct) * 100
				if !near(p.LossPct, want, 0.1) {
					t.Errorf("%s @%v %%: loss %v %%, cần ≈ %v", d, p.RatePct, p.LossPct, want)
				}
			}
		}
	})
	t.Run("back_to_back", func(t *testing.T) {
		r := e.run(t, example(t, "back_to_back"))
		check(t, r)
		var m map[string]struct {
			AvgFrames float64 `json:"avg_frames"`
		}
		modeResult(t, r.Results[0], &m)
		// mất gói khi N × (1 − cap) > đệm → N_max ≈ 500 / 0,36 ≈ 1389; độ phân giải 100 khung
		lim := dutBuffer / (1 - dutCapPct/100.0)
		for d, x := range m {
			if x.AvgFrames > lim || x.AvgFrames < lim-float64(*r.Test.Config.BackToBack.ResolutionFrames) {
				t.Errorf("%s: avg_frames %v, cần trong [%v, %v]", d, x.AvgFrames, lim-float64(*r.Test.Config.BackToBack.ResolutionFrames), lim)
			}
		}
	})
	t.Run("recovery", func(t *testing.T) {
		r := e.run(t, example(t, "recovery"))
		check(t, r)
		var m map[string]struct {
			Status  string `json:"status"`
			Repeats []struct {
				Status     string   `json:"status"`
				RecoveryNs *float64 `json:"recovery_ns"`
			} `json:"repeats"`
		}
		modeResult(t, r.Results[0], &m)
		for d, x := range m {
			if x.Status != "ok" || len(x.Repeats) == 0 {
				t.Fatalf("%s: %+v", d, x)
			}
		}
	})
	t.Run("reset", func(t *testing.T) {
		r := e.run(t, example(t, "reset"))
		check(t, r)
		var m struct {
			Types []struct {
				Type    string   `json:"type"`
				Status  string   `json:"status"`
				ResetNs *float64 `json:"reset_ns"`
			} `json:"types"`
		}
		modeResult(t, r.Results[0], &m)
		if len(m.Types) != 2 {
			t.Fatalf("types: %+v", m.Types)
		}
		for _, x := range m.Types {
			if x.Status != "ok" || x.ResetNs == nil || !near(*x.ResetNs, dutResetMs*1e6, 1e3) {
				t.Errorf("%s: %s reset_ns %v, cần ok ≈ %d ms", x.Type, x.Status, ptr(x.ResetNs), dutResetMs)
			}
		}
	})
	t.Run("burst", func(t *testing.T) {
		cfg := json.RawMessage(`{"mode":"burst","ip_sizes":[46],"trial_s":1,"burst":{"burst_sizes":[16,1024],"resolution_pct":1}}`)
		r := e.run(t, cfg)
		check(t, r)
		var m map[string]struct {
			Sizes []struct {
				BurstSize int    `json:"burst_size"`
				Status    string `json:"status"`
			} `json:"sizes"`
		}
		modeResult(t, r.Results[0], &m)
		for d, x := range m {
			for _, s := range x.Sizes {
				// chùm N ở line rate mất gói khi N × (1 − cap) > đệm: 16 tìm được chu kỳ, 1024 cũng vậy (369 < 500)
				if s.Status != "ok" {
					t.Errorf("%s: chùm %d: %s", d, s.BurstSize, s.Status)
				}
			}
		}
	})
}

func ptr(p *float64) any {
	if p == nil {
		return "null"
	}
	return *p
}

// TestE2ESimControl: bận/abort/đổi mode/lưu bền qua API, như E2E-3c trên mô hình.
func TestE2ESimControl(t *testing.T) {
	if testing.Short() {
		t.Skip("E2E")
	}
	dir := t.TempDir()
	e := start(t, dir)

	// Đường dẫn lỗi trường theo JSON Pointer (C4 `06` §4) ở mọi đường: validate, bắt đầu bài, lưu cấu hình.
	bad := json.RawMessage(`{"mode":"throughput","ip_sizes":[64,10],"rate":{"start":0,"step":10}}`)
	var vb api.Validation
	if err := e.do(http.MethodPost, "/tests/validate", bad, &vb); err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, f := range vb.Errors {
		paths[f.Path] = true
	}
	if !paths["/rate/start"] || !paths["/ip_sizes/1"] {
		t.Errorf("validate: đường dẫn lỗi %v, cần có /rate/start và /ip_sizes/1", vb.Errors)
	}
	var ae *apiclient.Error
	if err := e.do(http.MethodPost, "/tests", bad, nil); !errors.As(err, &ae) || ae.Code != "invalid_config" ||
		len(ae.Fields) == 0 || ae.Fields[0].Path[0] != '/' {
		t.Errorf("POST /tests cấu hình sai: %v", err)
	}
	if err := e.do(http.MethodPost, "/configs", map[string]any{"name": "sai", "config": bad}, nil); !errors.As(err, &ae) ||
		len(ae.Fields) == 0 || ae.Fields[0].Path[:8] != "/config/" || strings.Contains(ae.Fields[0].Path, ".") {
		t.Errorf("POST /configs cấu hình sai: %v", err)
	}

	// Đổi mode khi rảnh: 1G rồi chạy một bài ở 1G, kiểm line rate trong kết quả.
	for _, p := range []string{"p1", "p2"} {
		var pt api.Port
		if err := e.do(http.MethodPut, "/ports/"+p+"/speed", map[string]string{"speed": "1g"}, &pt); err != nil {
			t.Fatal(err)
		}
		if pt.Speed != "1g" || pt.Link != "up" || pt.LineRateMbps != 1000 {
			t.Fatalf("%s sau đổi 1g: %+v", p, pt)
		}
	}
	r := e.run(t, json.RawMessage(`{"mode":"throughput","ip_sizes":[512],"rate":{"start":50,"step":10,"step_fine":2},"trial_s":5}`))
	for d, pr := range map[string]result.Port{"p1": r.Ports.P1, "p2": r.Ports.P2} {
		if pr.LineRateMbps != 1000 {
			t.Errorf("ports.%s.line_rate_mbps = %v, cần 1000", d, pr.LineRateMbps)
		}
	}
	if v := r.Results[0].Directions["p1_to_p2"].Verdict; v.MaxPassPct == nil || *v.MaxPassPct != dutCapPct {
		t.Errorf("1G throughput %v, cần %d", ptr(v.MaxPassPct), dutCapPct)
	}

	// Đang đo: đổi mode, sửa cổng, bài thứ hai đều bị từ chối "busy"; abort dừng bài.
	var info api.TestInfo
	long := json.RawMessage(`{"mode":"frame_loss","ip_sizes":[46,512,1500],"rate":{"start":10,"step":1},"trial_s":60}`)
	if err := e.do(http.MethodPost, "/tests", long, &info); err != nil {
		t.Fatal(err)
	}
	if err := e.do(http.MethodPut, "/ports/p1/speed", map[string]string{"speed": "10g"}, nil); apiCode(err) != "busy" {
		t.Errorf("đổi mode khi đang đo: %v, cần busy", err)
	}
	ip := "10.0.1.99/24"
	if err := e.do(http.MethodPut, "/ports/p1", api.PortConfig{IPv4: &ip}, nil); apiCode(err) != "busy" {
		t.Errorf("sửa cổng khi đang đo: %v, cần busy", err)
	}
	if err := e.do(http.MethodPost, "/tests", long, nil); apiCode(err) != "busy" {
		t.Errorf("bài thứ hai: %v, cần busy", err)
	}
	if err := e.do(http.MethodDelete, "/tests/"+info.ID, nil, nil); err != nil {
		t.Fatalf("DELETE bài đang chạy (abort): %v", err)
	}
	ab := e.wait(t, info.ID, 30*time.Second)
	if ab.Test.Status != result.StatusAborted {
		// API có thể xóa luôn kết quả sau khi abort; khi đó GET trả 404 và wait đã Fatal.
		t.Errorf("sau abort: status %s", ab.Test.Status)
	}

	// Về 10G, đặt IP mới cho p1; cấu hình phải còn sau khi khởi động lại daemon.
	for _, p := range []string{"p1", "p2"} {
		if err := e.do(http.MethodPut, "/ports/"+p+"/speed", map[string]string{"speed": "auto"}, nil); err != nil {
			t.Fatal(err)
		}
	}
	ip, gw := "10.0.1.20/24", "10.0.1.1"
	if err := e.do(http.MethodPut, "/ports/p1", api.PortConfig{IPv4: &ip, GW4: &gw}, nil); err != nil {
		t.Fatal(err)
	}
	var vres api.Validation
	if err := e.do(http.MethodPost, "/tests/validate", example(t, "frame_loss"), &vres); err != nil {
		t.Fatal(err)
	}
	if vres.Valid {
		t.Errorf("chưa apply next-hop IPv4 sau khi đổi IP mà validate vẫn hợp lệ")
	}
	if err := e.do(http.MethodPost, "/ports/p1/resolve", map[string]int{"ip_version": 4}, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.do(http.MethodPost, "/ports/p1/apply", map[string]int{"ip_version": 4}, nil); err != nil {
		t.Fatal(err)
	}
	e.stop()

	e2 := start(t, dir)
	var ports struct {
		Ports []api.Port `json:"ports"`
	}
	if err := e2.do(http.MethodGet, "/ports", nil, &ports); err != nil {
		t.Fatal(err)
	}
	if got := ports.Ports[0]; got.IPv4 != "10.0.1.20/24" || got.NextHopMAC4 == "" || got.Speed != "10g" {
		t.Errorf("sau khởi động lại: %+v", got)
	}
	var list struct {
		Tests []api.TestInfo `json:"tests"`
	}
	if err := e2.do(http.MethodGet, "/tests", nil, &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Tests) < 1 {
		t.Errorf("kết quả cũ không còn sau khởi động lại: %v", list.Tests)
	}
	r2 := e2.run(t, example(t, "frame_loss"))
	if r2.Ports.P1.IPv4 != "10.0.1.20/24" {
		t.Errorf("kết quả ghi IP cổng %q", r2.Ports.P1.IPv4)
	}
}
