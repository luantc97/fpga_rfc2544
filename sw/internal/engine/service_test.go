package engine

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/engine/fakehw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
)

func newService(t *testing.T, m fakehw.Model) (*Service, *fakehw.HW) {
	clk := fakehw.NewClock(time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC))
	h := fakehw.New(m, clk)
	dir := t.TempDir()
	s := NewService(ServiceOptions{HW: h, Store: &result.Store{Root: filepath.Join(dir, "results")}, SWVersion: "1.0.0",
		CalibrationPath: filepath.Join(dir, "calibration.json"), Clock: clk})
	return s, h
}

func TestServiceLifecycle(t *testing.T) {
	s, _ := newService(t, fakehw.Default10G())
	v := s.Validate([]byte(`{"ip_sizes":[64],"rate":{"start":10,"step":10}}`), true)
	if !v.Valid || v.EstimateS <= 0 || len(v.Warnings) == 0 {
		t.Fatalf("%+v", v)
	}
	v = s.Validate([]byte(`{"ip_sizes":[10],"rate":{"start":0,"step":10},"x":1}`), false)
	if v.Valid || len(v.Errors) != 3 {
		t.Fatalf("%+v", v)
	}
	if _, err := s.Start([]byte(`{"ip_sizes":[10]}`)); err == nil {
		t.Fatal("phải lỗi cấu hình")
	}
	if _, err := s.RunCalibration(context.Background(), []int{64, 1500}); err != nil {
		t.Fatal(err)
	}
	cal, _ := s.Calibration()
	if !strings.Contains(string(cal), `"10g"`) {
		t.Fatalf("%s", cal)
	}
	info, err := s.Start([]byte(`{"name":"a","ip_sizes":[64,512],"rate":{"start":10,"step":10}}`))
	if err != nil {
		t.Fatal(err)
	}
	s.Wait()
	if _, running := s.Current(); running {
		t.Fatal("vẫn chạy")
	}
	r, err := s.Result(info.ID)
	if err != nil || r.Test.Status != result.StatusCompleted || !r.Calibration.Valid {
		t.Fatalf("%v %+v", err, r.Test)
	}
	if l := r.Results[0].Directions["p1_to_p2"].Trials[0].LatencyNs.Calibrated; l == nil || l.Min != 0 {
		t.Errorf("latency đã hiệu chuẩn: %+v", l)
	}
	if ms := Check(r); len(ms) > 0 {
		t.Errorf("không nhất quán: %v", ms[0])
	}
	for _, f := range []string{result.FileResultJSON, result.FileResultCSV, result.FileSummaryCSV} {
		b, err := s.ResultFile(info.ID, f)
		if err != nil || len(b) == 0 {
			t.Errorf("%s: %v", f, err)
		}
	}
	list, _ := s.ListResults()
	if len(list) != 1 || list[0].ID != info.ID || list[0].Mode != "throughput" {
		t.Errorf("%+v", list)
	}
	if err := s.DeleteResult(info.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Result(info.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	if err := s.OperatorAck("skip"); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	st, err := s.Selftest(context.Background())
	if err != nil || !json.Valid(st) || !strings.Contains(string(st), `"pass":true`) {
		t.Errorf("%s %v", st, err)
	}
}

func TestServiceRuntimeChecks(t *testing.T) {
	m := fakehw.Default10G()
	m.NoNextHop = true
	s, _ := newService(t, m)
	v := s.Validate([]byte(`{"ip_sizes":[64],"rate":{"start":10,"step":10}}`), true)
	if v.Valid || len(v.Errors) != 2 {
		t.Errorf("%+v", v)
	}
	if v := s.Validate([]byte(`{"ip_sizes":[64],"rate":{"start":10,"step":10}}`), false); !v.Valid {
		t.Errorf("portable: %+v", v)
	}
	m = fakehw.Default10G()
	m.SpeedP2 = "1g"
	s, _ = newService(t, m)
	_, err := s.Start([]byte(`{"ip_sizes":[64],"rate":{"start":10,"step":10}}`))
	var ce result.ConfigErrors
	if !errors.As(err, &ce) || ce[0].Path != "ports" {
		t.Errorf("REQ-078: %v", err)
	}
}

func TestServiceBusyAndAbort(t *testing.T) {
	s, h := newService(t, fakehw.Default10G())
	h.HoldDuration = 300 * time.Second
	info, err := s.Start([]byte(`{"mode":"reset","ip_sizes":[64],"reset":{"throughput_pct":10,"reset_types":["power"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Start([]byte(`{"ip_sizes":[64],"rate":{"start":10,"step":10}}`)); !errors.Is(err, ErrBusy) {
		t.Errorf("busy: %v", err)
	}
	if err := s.DeleteResult(info.ID); !errors.Is(err, ErrBusy) {
		t.Errorf("%v", err)
	}
	if _, err := s.RunCalibration(context.Background(), nil); !errors.Is(err, ErrBusy) {
		t.Errorf("%v", err)
	}
	if err := s.Abort("khac"); !errors.Is(err, ErrNotFound) {
		t.Errorf("%v", err)
	}
	// Chờ bài đo tới bước chờ người vận hành.
	for i := 0; i < 1000; i++ {
		if c, ok := s.Current(); ok && c.Status == result.StatusWaitingOperator {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if c, _ := s.Current(); c.Status != result.StatusWaitingOperator {
		t.Fatalf("status %s", c.Status)
	}
	if err := s.Abort(info.ID); err != nil {
		t.Fatal(err)
	}
	r, err := s.Result(info.ID)
	if err != nil || r.Test.Status != result.StatusAborted {
		t.Fatalf("%v %+v", err, r)
	}
}

// test_done chỉ được phát khi Service đã rảnh và kết quả đã lưu: client bắt đầu bài mới ngay khi nhận test_done
// không được bị ErrBusy.
func TestServiceTestDoneWhenIdle(t *testing.T) {
	clk := fakehw.NewClock(time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC))
	h := fakehw.New(fakehw.Default10G(), clk)
	var s *Service
	var once sync.Once
	got := make(chan error, 1)
	s = NewService(ServiceOptions{HW: h, Store: &result.Store{Root: filepath.Join(t.TempDir(), "results")}, Clock: clk,
		Publish: func(typ string, data any) {
			if typ != EvTestDone {
				return
			}
			// Chỉ bắt đầu lại một lần: bài thứ hai xong thì thôi, để không còn bài nào ghi vào TempDir sau khi test kết thúc.
			first := false
			once.Do(func() { first = true })
			if !first {
				return
			}
			id := data.(map[string]any)["id"].(string)
			if _, running := s.Current(); running {
				got <- errors.New("test_done khi Service còn bận")
				return
			}
			if _, err := s.Result(id); err != nil {
				got <- err
				return
			}
			_, err := s.Start([]byte(`{"ip_sizes":[64],"rate":{"start":10,"step":10}}`))
			got <- err
		}})
	if _, err := s.Start([]byte(`{"ip_sizes":[64],"rate":{"start":10,"step":10}}`)); err != nil {
		t.Fatal(err)
	}
	if err := <-got; err != nil {
		t.Fatalf("bắt đầu bài mới ngay khi nhận test_done: %v", err)
	}
	s.Wait()
}
