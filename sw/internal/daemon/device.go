package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"reflect"
	"strings"
	"unicode"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/slowpath"
)

// DeviceAdapter nối device.Device (A5) vào api.Device (A7): đổi tên cổng, kiểu và lỗi. OnChange (có thể nil) được
// gọi sau mỗi thay đổi cấu hình cổng thành công, để daemon lưu device.State().
type DeviceAdapter struct {
	D         *device.Device
	SWVersion string
	OnChange  func()
}

var _ api.Device = (*DeviceAdapter)(nil)

func parsePort(p string) (hw.PortID, error) {
	switch p {
	case "p1":
		return hw.P1, nil
	case "p2":
		return hw.P2, nil
	}
	return 0, fmt.Errorf("%w: cổng %q", api.ErrNotFound, p)
}

// deviceErr đổi lỗi của lớp phần cứng / slow path sang lỗi chuẩn của API.
func deviceErr(err error) error {
	if err == nil {
		return nil
	}
	var fe *device.FieldError
	switch {
	case errors.As(err, &fe):
		return &api.ValidationError{Fields: []api.FieldError{{Path: "/" + fe.Field, Message: fe.Err.Error()}}}
	case errors.Is(err, device.ErrInvalidConfig), errors.Is(err, hw.ErrUnsupported):
		return &api.ValidationError{Fields: []api.FieldError{{Path: "", Message: err.Error()}}}
	case errors.Is(err, slowpath.ErrNotConfigured), errors.Is(err, slowpath.ErrUnresolved):
		return &api.ValidationError{Fields: []api.FieldError{{Path: "", Message: err.Error()}}}
	case errors.Is(err, hw.ErrBusy):
		return fmt.Errorf("%w: %v", api.ErrBusy, err)
	case errors.Is(err, hw.ErrLinkDown):
		return fmt.Errorf("%w: %v", api.ErrLinkDown, err)
	case errors.Is(err, hw.ErrInvalidPort):
		return fmt.Errorf("%w: %v", api.ErrNotFound, err)
	case errors.Is(err, hw.ErrTimeout), errors.Is(err, hw.ErrRejected):
		return fmt.Errorf("%w: %v", api.ErrHW, err)
	}
	return err
}

func (a *DeviceAdapter) changed() {
	if a.OnChange != nil {
		a.OnChange()
	}
}

func (a *DeviceAdapter) Info(ctx context.Context) (api.DeviceInfo, error) {
	i := a.D.Info()
	return api.DeviceInfo{Variant: string(i.Variant), HWVersion: i.HwVersion, SWVersion: a.SWVersion, BuildID: i.BuildID,
		TBFreqHz: i.TbFreqHz, DatapathBytes: i.DatapathBytes}, nil
}

func prefixStr(p netip.Prefix) string {
	if !p.IsValid() {
		return ""
	}
	return p.String()
}

func addrStr(a netip.Addr) string {
	if !a.IsValid() {
		return ""
	}
	return a.String()
}

func macStr(m net.HardwareAddr) string {
	if len(m) == 0 {
		return ""
	}
	return m.String()
}

func (a *DeviceAdapter) port(p hw.PortID) (api.Port, error) {
	st, err := a.D.PortState(p)
	if err != nil {
		return api.Port{}, deviceErr(err)
	}
	c, err := a.D.PortConfig(p)
	if err != nil {
		return api.Port{}, deviceErr(err)
	}
	link := "down"
	if st.LinkUp {
		link = "up"
	}
	speed := string(st.Speed)
	if !st.LinkUp {
		speed = ""
	}
	return api.Port{
		Name: p.String(), MAC: macStr(c.MAC),
		IPv4: prefixStr(c.IPv4), GW4: addrStr(c.GW4), IPv6: prefixStr(c.IPv6), GW6: addrStr(c.GW6),
		NextHopMAC4: macStr(st.NextHopV4.MAC), NextHopMAC6: macStr(st.NextHopV6.MAC),
		NextHopSrc4: string(st.NextHopV4.Source), NextHopSrc6: string(st.NextHopV6.Source),
		Link: link, SpeedSetting: string(st.SpeedSetting), Speed: speed, SpeedSource: string(st.SpeedSource),
		LineRateMbps: float64(st.LineRateMbps), PortClkHz: uint64(st.PortClkHz), TxClkMeasHz: uint64(st.TxClkMeasHz),
		Module: api.PortModule{Present: st.Module.Present, Vendor: st.Module.Vendor, Part: st.Module.Part},
	}, nil
}

func (a *DeviceAdapter) Ports(ctx context.Context) ([]api.Port, error) {
	out := make([]api.Port, 0, len(hw.Ports))
	for _, p := range hw.Ports {
		pt, err := a.port(p)
		if err != nil {
			return nil, err
		}
		out = append(out, pt)
	}
	return out, nil
}

func (a *DeviceAdapter) SetPort(ctx context.Context, p string, cfg api.PortConfig) (api.Port, error) {
	id, err := parsePort(p)
	if err != nil {
		return api.Port{}, err
	}
	_, err = a.D.SetPortConfig(ctx, id, device.PortUpdate{MAC: cfg.MAC, IPv4: cfg.IPv4, GW4: cfg.GW4, IPv6: cfg.IPv6,
		GW6: cfg.GW6})
	if err != nil {
		return api.Port{}, deviceErr(err)
	}
	a.changed()
	return a.port(id)
}

func (a *DeviceAdapter) SetSpeed(ctx context.Context, p, speed string) (api.Port, error) {
	id, err := parsePort(p)
	if err != nil {
		return api.Port{}, err
	}
	s := hw.SpeedSetting(speed)
	switch s {
	case hw.SpeedAuto, hw.SpeedSet10G, hw.SpeedSet1G, hw.SpeedSet40G:
	default:
		return api.Port{}, &api.ValidationError{Fields: []api.FieldError{{Path: "/speed",
			Message: "một trong auto, 10g, 1g, 40g"}}}
	}
	v := a.D.Info().Variant
	if (v == hw.Variant10G && s == hw.SpeedSet40G) || (v == hw.Variant40G && (s == hw.SpeedSet10G || s == hw.SpeedSet1G)) {
		return api.Port{}, &api.ValidationError{Fields: []api.FieldError{{Path: "/speed",
			Message: fmt.Sprintf("bản %s không có mode %s", v, s)}}}
	}
	if _, err := a.D.SetSpeedResult(ctx, id, s); err != nil {
		var ve *api.ValidationError
		if m := deviceErr(err); errors.As(m, &ve) || errors.Is(m, api.ErrBusy) {
			return api.Port{}, m
		}
		// Link không lên ở mode đã chọn: mode vẫn được ghi, trạng thái cổng cho thấy link down.
	}
	a.changed()
	return a.port(id)
}

func (a *DeviceAdapter) Resolve(ctx context.Context, p string, ipVersion int) (api.ResolveResult, error) {
	id, err := parsePort(p)
	if err != nil {
		return api.ResolveResult{}, err
	}
	r, err := a.D.Resolve(ctx, id, ipVersion)
	if err != nil {
		return api.ResolveResult{}, deviceErr(err)
	}
	return api.ResolveResult{IPVersion: r.IPVersion, Gateway: addrStr(r.Target), MAC: macStr(r.MAC), Source: r.Source,
		AgeS: r.Age.Seconds()}, nil
}

func (a *DeviceAdapter) Apply(ctx context.Context, p string, ipVersion int, mac string) (api.ApplyResult, error) {
	id, err := parsePort(p)
	if err != nil {
		return api.ApplyResult{}, err
	}
	var hm net.HardwareAddr
	if mac != "" {
		hm, err = net.ParseMAC(mac)
		if err != nil || len(hm) != 6 {
			return api.ApplyResult{}, &api.ValidationError{Fields: []api.FieldError{{Path: "/mac",
				Message: fmt.Sprintf("MAC không hợp lệ %q", mac)}}}
		}
	}
	nh, err := a.D.Apply(id, ipVersion, hm)
	if err != nil {
		return api.ApplyResult{}, deviceErr(err)
	}
	return api.ApplyResult{IPVersion: ipVersion, MAC: macStr(nh.MAC), Source: string(nh.Source)}, nil
}

func (a *DeviceAdapter) Ping(ctx context.Context, p string, req api.PingRequest) (api.PingResult, error) {
	id, err := parsePort(p)
	if err != nil {
		return api.PingResult{}, err
	}
	addr, err := netip.ParseAddr(req.Addr)
	if err != nil {
		return api.PingResult{}, &api.ValidationError{Fields: []api.FieldError{{Path: "/addr", Message: err.Error()}}}
	}
	r, err := a.D.Ping(ctx, id, addr, req.Count)
	if err != nil {
		return api.PingResult{}, deviceErr(err)
	}
	rtt := make([]float64, len(r.RTT))
	for i, d := range r.RTT {
		rtt[i] = float64(d.Microseconds()) / 1000
	}
	return api.PingResult{Addr: addrStr(r.Addr), Sent: r.Sent, Received: r.Received, RTTms: rtt}, nil
}

func (a *DeviceAdapter) Neighbors(ctx context.Context, p string) ([]api.Neighbor, error) {
	id, err := parsePort(p)
	if err != nil {
		return nil, err
	}
	l, err := a.D.Neighbors(id)
	if err != nil {
		return nil, deviceErr(err)
	}
	out := make([]api.Neighbor, len(l))
	for i, n := range l {
		out[i] = api.Neighbor{IP: addrStr(n.IP), MAC: macStr(n.MAC), State: n.State}
	}
	return out, nil
}

// Counters trả bộ đếm của cổng dạng {"port": "p1", "tx": {...}, "cls": {...}, "rx": {...}}, tên trường snake_case
// suy từ tên trường Go của hw.PortCounters (C6).
func (a *DeviceAdapter) Counters(ctx context.Context, p string) (json.RawMessage, error) {
	id, err := parsePort(p)
	if err != nil {
		return nil, err
	}
	c, err := a.D.Counters(ctx, id)
	if err != nil {
		return nil, deviceErr(err)
	}
	m := snakeMap(reflect.ValueOf(c)).(map[string]any)
	m["port"] = p
	return json.Marshal(m)
}

// snakeMap đổi struct thành map với khóa snake_case, chỉ đổi kiểu chữ của tên trường (TxFirstTb → tx_first_tb).
func snakeMap(v reflect.Value) any {
	switch v.Kind() {
	case reflect.Struct:
		m := map[string]any{}
		t := v.Type()
		for i := 0; i < t.NumField(); i++ {
			if !t.Field(i).IsExported() {
				continue
			}
			m[snake(t.Field(i).Name)] = snakeMap(v.Field(i))
		}
		return m
	case reflect.Array, reflect.Slice:
		out := make([]any, v.Len())
		for i := range out {
			out[i] = snakeMap(v.Index(i))
		}
		return out
	}
	return v.Interface()
}

func snake(s string) string {
	var b strings.Builder
	r := []rune(s)
	for i, c := range r {
		if unicode.IsUpper(c) {
			if i > 0 && (unicode.IsLower(r[i-1]) || (i+1 < len(r) && unicode.IsLower(r[i+1]) && unicode.IsUpper(r[i-1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(c))
		} else {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func (a *DeviceAdapter) Warnings(ctx context.Context) []string {
	w := a.D.Warnings()
	if w == nil {
		w = []string{}
	}
	return w
}

func (a *DeviceAdapter) ReadReg(ctx context.Context, offset uint32) (uint32, error) {
	v, err := a.D.ReadReg(offset)
	return v, deviceErr(err)
}

func (a *DeviceAdapter) WriteReg(ctx context.Context, offset, value uint32) error {
	return deviceErr(a.D.WriteReg(offset, value))
}
