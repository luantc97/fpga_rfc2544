package daemon

import (
	"errors"
	"fmt"
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/engine"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
	"github.com/luantc97/fpga_rfc2544/sw/internal/slowpath"
)

func TestEngineErr(t *testing.T) {
	for _, c := range []struct {
		in   error
		want error
	}{
		{engine.ErrBusy, api.ErrBusy},
		{fmt.Errorf("%w: ports.p1", engine.ErrLinkDown), api.ErrLinkDown},
		{engine.ErrNotFound, api.ErrNotFound},
		{fmt.Errorf("%w: x", engine.ErrHW), api.ErrHW},
	} {
		if got := engineErr(c.in); !errors.Is(got, c.want) {
			t.Errorf("engineErr(%v) = %v, cần %v", c.in, got, c.want)
		}
	}
	var ve *api.ValidationError
	if got := engineErr(result.ConfigErrors{{Path: "/rate/start", Message: "x"}}); !errors.As(got, &ve) ||
		ve.Fields[0].Path != "/rate/start" {
		t.Errorf("ConfigErrors → %v", got)
	}
	if engineErr(nil) != nil {
		t.Error("nil")
	}
}

func TestDeviceErr(t *testing.T) {
	for _, c := range []struct {
		in   error
		want error
	}{
		{fmt.Errorf("%w: đang chạy", hw.ErrBusy), api.ErrBusy},
		{fmt.Errorf("%w: p1", hw.ErrLinkDown), api.ErrLinkDown},
		{hw.ErrInvalidPort, api.ErrNotFound},
		{hw.ErrTimeout, api.ErrHW},
	} {
		if got := deviceErr(c.in); !errors.Is(got, c.want) {
			t.Errorf("deviceErr(%v) = %v, cần %v", c.in, got, c.want)
		}
	}
	for _, in := range []error{&device.FieldError{Field: "ipv4", Err: errors.New("x")}, device.ErrInvalidConfig,
		hw.ErrUnsupported, slowpath.ErrUnresolved, slowpath.ErrNotConfigured} {
		var ve *api.ValidationError
		if got := deviceErr(in); !errors.As(got, &ve) {
			t.Errorf("deviceErr(%v) = %v, cần ValidationError", in, got)
		}
	}
	var ve *api.ValidationError
	if errors.As(deviceErr(&device.FieldError{Field: "gw4", Err: errors.New("x")}), &ve); ve.Fields[0].Path != "/gw4" {
		t.Errorf("path %q", ve.Fields[0].Path)
	}
}

func TestSnake(t *testing.T) {
	for in, want := range map[string]string{"TxFirstTb": "tx_first_tb", "RxPkts": "rx_pkts", "HistOffsetTb": "hist_offset_tb",
		"IatMaxEndTb": "iat_max_end_tb", "Tx": "tx", "LatSum": "lat_sum"} {
		if got := snake(in); got != want {
			t.Errorf("snake(%s) = %s, cần %s", in, got, want)
		}
	}
}

func TestJSONPointer(t *testing.T) {
	for in, want := range map[string]string{"": "", "rate.start": "/rate/start", "ip_sizes[2]": "/ip_sizes/2",
		"reset.reset_types[0]": "/reset/reset_types/0", "/rate/max": "/rate/max", "mode": "/mode", "ports.p1": "/ports/p1"} {
		if got := jsonPointer(in); got != want {
			t.Errorf("jsonPointer(%q) = %q, cần %q", in, got, want)
		}
	}
}
