// Package portmode là nơi DUY NHẤT đổi mode cổng (ADR-005, docs/02 §6): trình tự DP_RESET → PORT_SPEED_REQ → chờ
// clock và link → bỏ DP_RESET → đọc lại tham số; tự chọn mode theo EEPROM module, nếu không thì thử 10G rồi 1G; người
// dùng ghi đè được.
//
// Khóa "chỉ đổi khi rảnh" do người gọi (device) giữ; package này không biết về bài đo.
package portmode

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/clock"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

var errNoI2C = errors.New("portmode: board không nối I2C module (Q-04)")

// Thời hạn theo docs/02 §6.
const (
	SwitchTimeout = 5 * time.Second // chờ clock + link sau khi đổi mode
	ProbeLinkWait = 3 * time.Second // thử một mode khi tự nhận
	ClockPPM      = 200
	pollEvery     = 20 * time.Millisecond
)

// Manager đổi mode.
type Manager struct {
	Top     hal.Region
	Variant hw.Variant
	Clock   clock.Clock
	IO      ModuleIO
	// SetIPSpeed là móc cho macdrv khi IP cần cấu hình thêm để đổi mode (Q-01); nil = chỉ PORT_SPEED_REQ.
	SetIPSpeed func(p hw.PortID, s hw.Speed) error
}

// Result là kết quả một lần đặt mode.
type Result struct {
	Speed  hw.Speed
	Source hw.SpeedSource
	LinkUp bool
	Tried  []hw.Speed // các mode đã thử (khi probe)
}

func code(s hw.Speed) uint32 {
	switch s {
	case hw.Speed1G:
		return port.SpeedCode1G
	case hw.Speed40G:
		return port.SpeedCode40G
	}
	return port.SpeedCode10G
}

// SpeedOf đổi mã PORT_SPEED_ACT sang Speed.
func SpeedOf(c uint32) hw.Speed {
	switch c {
	case port.SpeedCode1G:
		return hw.Speed1G
	case port.SpeedCode40G:
		return hw.Speed40G
	}
	return hw.Speed10G
}

// ReadModule đọc và giải mã EEPROM module cổng p.
func (m *Manager) ReadModule(p hw.PortID) (ModuleData, error) {
	if m.IO == nil {
		return ModuleData{}, errNoI2C
	}
	n := 96
	if m.Variant == hw.Variant40G {
		n = 256
	}
	b, err := m.IO.ReadEEPROM(p, EEPROMAddr, 0, n)
	if err != nil {
		return ModuleData{}, err
	}
	var md ModuleData
	var ok bool
	if m.Variant == hw.Variant40G {
		md, ok = ParseSFF8636(b)
	} else {
		md, ok = ParseSFF8472(b)
	}
	if !ok {
		return ModuleData{}, fmt.Errorf("portmode: EEPROM %s không đúng định dạng (byte 0 = %#x)", p, b[0])
	}
	return md, nil
}

// Apply đặt mode s cho cổng p theo trình tự docs/02 §6 bước 2–5 và chờ tối đa wait cho clock + link.
// Trả linkUp; lỗi chỉ khi clock không chạy đúng (phần cứng/adapter lỗi) hoặc ctx hủy.
func (m *Manager) Apply(ctx context.Context, p hw.PortID, s hw.Speed, wait time.Duration) (bool, error) {
	r := port.Regs(m.Top, int(p))
	port.SetDPReset(r, true)
	defer port.SetDPReset(r, false)
	port.ClearCfgErr(r)
	r.Write32(regs.PPortSpeedReq, code(s))
	if port.ReadStatus(r).CfgErr {
		return false, fmt.Errorf("%w: PORT_SPEED_REQ %s bị từ chối (CFG_ERR)", hw.ErrRejected, s)
	}
	if m.SetIPSpeed != nil {
		if err := m.SetIPSpeed(p, s); err != nil {
			return false, err
		}
	}
	deadline := m.Clock.Now().Add(wait)
	for {
		st := port.ReadStatus(r)
		clkOK := st.SpeedAct == code(s) && port.ClockOK(st.TxClkMeasHz, st.PortClkHz, ClockPPM) &&
			port.ClockOK(st.RxClkMeasHz, st.PortClkHz, ClockPPM)
		if clkOK && st.LinkUp {
			return true, nil
		}
		if m.Clock.Now().After(deadline) {
			if st.SpeedAct != code(s) {
				return false, fmt.Errorf("portmode: %s PORT_SPEED_ACT = %d, yêu cầu %s", p, st.SpeedAct, s)
			}
			if !clkOK {
				return false, fmt.Errorf("portmode: %s clock cổng sai (danh định %d Hz, đo TX %d, RX %d)", p,
					st.PortClkHz, st.TxClkMeasHz, st.RxClkMeasHz)
			}
			return false, nil // clock đúng, link chưa lên (cáp, module, đầu kia)
		}
		if err := m.Clock.Sleep(ctx, pollEvery); err != nil {
			return false, err
		}
	}
}

// Set thực hiện lựa chọn của người dùng.
func (m *Manager) Set(ctx context.Context, p hw.PortID, setting hw.SpeedSetting) (Result, error) {
	if m.Variant == hw.Variant40G {
		if setting != hw.SpeedAuto && setting != hw.SpeedSet40G {
			return Result{}, fmt.Errorf("%w: bản 40G chỉ có 40g", hw.ErrUnsupported)
		}
		up, err := m.Apply(ctx, p, hw.Speed40G, SwitchTimeout)
		return Result{Speed: hw.Speed40G, Source: hw.SpeedSourceFixed, LinkUp: up}, err
	}
	switch setting {
	case hw.SpeedSet10G, hw.SpeedSet1G:
		s := hw.Speed(setting)
		up, err := m.Apply(ctx, p, s, SwitchTimeout)
		return Result{Speed: s, Source: hw.SpeedSourceManual, LinkUp: up}, err
	case hw.SpeedAuto:
		return m.Auto(ctx, p)
	}
	return Result{}, fmt.Errorf("%w: mode %q", hw.ErrUnsupported, setting)
}

// Auto chọn mode: EEPROM nếu board nối chân module và đọc được; không thì thử 10G (3 s) rồi 1G (3 s).
func (m *Manager) Auto(ctx context.Context, p hw.PortID) (Result, error) {
	st := port.ReadStatus(port.Regs(m.Top, int(p)))
	if st.ModInfoValid && st.ModPresent {
		if md, err := m.ReadModule(p); err == nil {
			if s, ok := SpeedFromModule(md); ok {
				up, err := m.Apply(ctx, p, s, SwitchTimeout)
				return Result{Speed: s, Source: hw.SpeedSourceEEPROM, LinkUp: up}, err
			}
		}
	}
	res := Result{Source: hw.SpeedSourceProbe}
	var lastErr error
	for _, s := range []hw.Speed{hw.Speed10G, hw.Speed1G} {
		res.Tried = append(res.Tried, s)
		up, err := m.Apply(ctx, p, s, ProbeLinkWait)
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		if err == nil && up {
			res.Speed, res.LinkUp = s, true
			return res, nil
		}
		lastErr = err
	}
	// Không mode nào lên link: về 10G (mặc định), link down; không phải lỗi phần cứng trừ khi clock sai.
	if _, err := m.Apply(ctx, p, hw.Speed10G, SwitchTimeout/5); err != nil && lastErr == nil {
		lastErr = err
	}
	res.Speed = hw.Speed10G
	return res, lastErr
}
