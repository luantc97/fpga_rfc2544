package sim

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
)

func TestSpeedAutoEEPROM(t *testing.T) {
	s := newSysNoSetup(t, Options{Modules: map[hw.PortID]Module{hw.P1: {Vendor: "ACME", Part: "SFP-1G-T", Speeds: []hw.Speed{hw.Speed1G}}}})
	res, err := s.HW.SetSpeedResult(context.Background(), hw.P1, hw.SpeedAuto)
	if err != nil {
		t.Fatal(err)
	}
	if err := SetupDefault(context.Background(), s); err != nil {
		t.Fatal(err)
	}
	if res.Speed != hw.Speed1G || res.Source != hw.SpeedSourceEEPROM || !res.LinkUp {
		t.Errorf("%+v", res)
	}
	st, _ := s.HW.PortState(hw.P1)
	if st.Speed != hw.Speed1G || st.LineRateMbps != 1000 || st.SpeedSource != hw.SpeedSourceEEPROM ||
		st.SpeedSetting != hw.SpeedAuto || st.SpeedChanges != 1 || st.Module.Part != "SFP-1G-T" {
		t.Errorf("%+v", st)
	}
	// hai cổng khác tốc độ → từ chối chạy (REQ-078)
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 50, Duration: time.Second}
	if err := s.HW.PrepareTrial(spec); !errors.Is(err, hw.ErrInvalidSpec) {
		t.Errorf("khác tốc độ: %v", err)
	}
	// p2 cũng 1G (tay) → chạy được, inc tính theo 1G
	s.Dev.SetModule(hw.P2, Module{Speeds: []hw.Speed{hw.Speed1G, hw.Speed10G}, Vendor: "X", Part: "dual"})
	res, err = s.HW.SetSpeedResult(context.Background(), hw.P2, hw.SpeedSet1G)
	if err != nil || res.Source != hw.SpeedSourceManual || !res.LinkUp {
		t.Fatalf("%+v %v", res, err)
	}
	tc := runTrial(t, s, spec)
	want := 0.5 * 1e9 / 8 / 102 * 1
	if got := float64(tc.Ports[hw.P1].Tx.TxPkts); math.Abs(got-want)/want > 1e-4 {
		t.Errorf("1G 50%%: tx = %v, muốn ≈ %v", got, want)
	}
}

func TestSpeedAutoProbe(t *testing.T) {
	no := false
	s := newSysNoSetup(t, Options{PinsWired: &no, Modules: map[hw.PortID]Module{hw.P1: {Speeds: []hw.Speed{hw.Speed1G}}}})
	res, err := s.HW.SetSpeedResult(context.Background(), hw.P1, hw.SpeedAuto)
	if err != nil {
		t.Fatal(err)
	}
	if res.Speed != hw.Speed1G || res.Source != hw.SpeedSourceProbe || len(res.Tried) != 2 || !res.LinkUp {
		t.Errorf("%+v", res)
	}
	// không mode nào lên: về 10G, link down, không lỗi
	s.Dev.SetCable(hw.P2, false)
	res, err = s.HW.SetSpeedResult(context.Background(), hw.P2, hw.SpeedAuto)
	if err != nil || res.Speed != hw.Speed10G || res.LinkUp {
		t.Errorf("%+v %v", res, err)
	}
}

func TestSpeedManualMismatchAnd40G(t *testing.T) {
	s := newSys(t, Options{})
	res, err := s.HW.SetSpeedResult(context.Background(), hw.P1, hw.SpeedSet1G) // module 10G-SR
	if err != nil || res.LinkUp {
		t.Errorf("module 10G ở 1G: %+v %v", res, err)
	}
	s4 := newSys(t, Options{Variant: hw.Variant40G})
	if err := s4.HW.SetSpeed(context.Background(), hw.P1, hw.SpeedSet1G); !errors.Is(err, hw.ErrUnsupported) {
		t.Errorf("40G nhận 1g: %v", err)
	}
	res, err = s4.HW.SetSpeedResult(context.Background(), hw.P1, hw.SpeedAuto)
	if err != nil || res.Speed != hw.Speed40G || res.Source != hw.SpeedSourceFixed {
		t.Errorf("%+v %v", res, err)
	}
	if s4.HW.Info().DatapathBytes != 32 || s4.HW.Info().Variant != hw.Variant40G {
		t.Errorf("%+v", s4.HW.Info())
	}
}

func TestSpeedChangeEventAndBusyRefusal(t *testing.T) {
	s := newSys(t, Options{})
	ev, cancel := s.HW.Events()
	defer cancel()
	spec := hw.TrialSpec{IPVersion: 4, IPSize: 64, TxPorts: []hw.PortID{hw.P1}, RatePct: 10, Duration: 20 * time.Second}
	if err := s.HW.PrepareTrial(spec); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { _, err := s.HW.RunTrial(context.Background(), spec); done <- err }()
	time.Sleep(3 * time.Millisecond)
	if err := s.HW.SetSpeed(context.Background(), hw.P2, hw.SpeedSet10G); !errors.Is(err, hw.ErrBusy) {
		t.Errorf("SetSpeed khi trial chạy: %v", err)
	}
	if _, err := s.HW.SetPortConfig(context.Background(), hw.P1, device.PortUpdate{}); !errors.Is(err, hw.ErrBusy) {
		t.Errorf("SetPortConfig khi trial chạy: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := s.HW.SetSpeed(context.Background(), hw.P2, hw.SpeedSet1G); err != nil {
		t.Fatal(err)
	}
	to := time.After(2 * time.Second)
	for {
		select {
		case e := <-ev:
			if e.Type == hw.EventSpeedChange && e.Port == hw.P2 {
				return
			}
		case <-to:
			t.Fatal("không có speed_change")
		}
	}
}

func TestLinkEvents(t *testing.T) {
	s := newSys(t, Options{})
	ev, cancel := s.HW.Events()
	defer cancel()
	s.Dev.SetCable(hw.P1, false)
	to := time.After(3 * time.Second)
	for {
		select {
		case e := <-ev:
			if e.Type == hw.EventLinkChange && e.Port == hw.P1 && e.Detail["link"] == "down" {
				return
			}
		case <-to:
			t.Fatal("không có link_change")
		}
	}
}

func newSysNoSetup(t *testing.T, o Options) *System {
	t.Helper()
	s, err := NewSystem(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}
