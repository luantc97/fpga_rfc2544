// Package trial điều khiển trial engine qua thanh ghi (docs/04 §1, §3.4; docs/05 §3 bước 3–9): START và chờ BUSY rồi
// DONE, STOP, SNAPSHOT/CLEAR từng cổng, đọc toàn bộ shadow.
package trial

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/clock"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/port"
	"github.com/luantc97/fpga_rfc2544/sw/internal/regs"
)

// Thời hạn theo spec.
const (
	StartAckTimeout = 100 * time.Millisecond // chờ BUSY hoặc START_TB đổi (docs/04 §1 lưu ý)
	SnapTimeout     = 100 * time.Millisecond
	pollInterval    = time.Millisecond
)

// Controller điều khiển trial engine.
type Controller struct {
	HAL      hal.HAL
	Clock    clock.Clock
	TbFreqHz uint64
	lastID   uint8
}

func (c *Controller) top() hal.Region { return c.HAL.Region(hal.BlockRegs) }

// Ticks đổi d sang tick timebase (làm tròn xuống, không tràn).
func Ticks(d time.Duration, tbFreqHz uint64) uint64 {
	if d <= 0 {
		return 0
	}
	hi, lo := bits.Mul64(uint64(d), tbFreqHz)
	q, _ := bits.Div64(hi, lo, uint64(time.Second))
	return q
}

// TicksToDuration đổi tick sang thời gian.
func TicksToDuration(t, tbFreqHz uint64) time.Duration {
	if tbFreqHz == 0 {
		return 0
	}
	hi, lo := bits.Mul64(t, uint64(time.Second))
	if hi >= tbFreqHz {
		return time.Duration(1<<63 - 1)
	}
	q, _ := bits.Div64(hi, lo, tbFreqHz)
	return time.Duration(q)
}

// NextTrialID trả id kế tiếp 1…255, bỏ 0 (docs/03 §3).
func (c *Controller) NextTrialID() uint8 {
	c.lastID++
	if c.lastID == 0 {
		c.lastID = 1
	}
	return c.lastID
}

// Status đọc TRIAL_STATUS.
type Status struct{ Busy, Done, Aborted, LearnMode, Rejected bool }

func (c *Controller) Status() Status {
	v := c.top().Read32(regs.GTrialStatus)
	return Status{
		Busy:      hal.Bit(v, regs.GTrialStatusBusyShift),
		Done:      hal.Bit(v, regs.GTrialStatusDoneShift),
		Aborted:   hal.Bit(v, regs.GTrialStatusAbortedShift),
		LearnMode: hal.Bit(v, regs.GTrialStatusLearnModeShift),
		Rejected:  hal.Bit(v, regs.GTrialStatusRejectedShift),
	}
}

func (s Status) String() string {
	return fmt.Sprintf("busy=%t done=%t aborted=%t learn=%t rejected=%t", s.Busy, s.Done, s.Aborted, s.LearnMode, s.Rejected)
}

// TbNow đọc TB_NOW.
func (c *Controller) TbNow() uint64 { return hal.Read64(c.top(), regs.GTbNow) }

// StartParams là tham số một lần START.
type StartParams struct {
	TxPorts  []hw.PortID
	Learn    bool
	Duration uint64 // tick
	Phase2   uint64 // tick, 0 = tắt
	TrialID  uint8  // bỏ qua khi Learn
}

// Start ghi DURATION/PHASE2/TRIAL_ID rồi TRIAL_CTRL, và chờ phần cứng nhận (BUSY = 1 hoặc START_TB đổi).
// Trả START_TB. Từ chối → hw.ErrRejected (kèm trạng thái và CFG_ERR các cổng).
func (c *Controller) Start(ctx context.Context, p StartParams) (uint64, error) {
	top := c.top()
	hal.Write64(top, regs.GTrialDuration, p.Duration)
	hal.Write64(top, regs.GTrialPhase2, p.Phase2)
	if !p.Learn {
		top.Write32(regs.GTrialId, uint32(p.TrialID))
	}
	top.Write32(regs.GIrqStatus, 1) // xóa trial done cũ (W1C)
	prevStart := hal.Read64(top, regs.GTrialStartTb)
	ctrl := uint32(1 << regs.GTrialCtrlStartShift)
	if p.Learn {
		ctrl |= 1 << regs.GTrialCtrlLearnShift
	}
	for _, q := range p.TxPorts {
		switch q {
		case hw.P1:
			ctrl |= 1 << regs.GTrialCtrlP1TxShift
		case hw.P2:
			ctrl |= 1 << regs.GTrialCtrlP2TxShift
		}
	}
	top.Write32(regs.GTrialCtrl, ctrl)
	deadline := c.Clock.Now().Add(StartAckTimeout)
	for {
		st := c.Status()
		if st.Rejected {
			return 0, c.rejectErr(st)
		}
		start := hal.Read64(top, regs.GTrialStartTb)
		if st.Busy || start != prevStart {
			return start, nil
		}
		if c.Clock.Now().After(deadline) {
			// Quá 100 ms mà không thấy BUSY/START_TB đổi: coi START bị từ chối (docs/04 §1).
			return 0, c.rejectErr(st)
		}
		if err := c.Clock.Sleep(ctx, pollInterval); err != nil {
			return 0, err
		}
	}
}

func (c *Controller) rejectErr(st Status) error {
	msg := st.String()
	for _, p := range hw.Ports {
		s := port.ReadStatus(port.Regs(c.top(), int(p)))
		if s.CfgErr {
			msg += fmt.Sprintf(", %s CFG_ERR", p)
		}
	}
	return fmt.Errorf("%w: TRIAL_STATUS %s", hw.ErrRejected, msg)
}

// Stop ghi STOP.
func (c *Controller) Stop() { c.top().Write32(regs.GTrialCtrl, 1<<regs.GTrialCtrlStopShift) }

// WaitDone chờ DONE (ngắt trial done nếu khối có ngắt, kèm hỏi vòng dự phòng). Hết timeout → hw.ErrTimeout.
// ctx bị hủy → trả ctx.Err() (người gọi STOP).
func (c *Controller) WaitDone(ctx context.Context, timeout time.Duration) (Status, error) {
	deadline := c.Clock.Now().Add(timeout)
	for {
		st := c.Status()
		if st.Done && !st.Busy {
			c.top().Write32(regs.GIrqStatus, 1)
			return st, nil
		}
		if err := ctx.Err(); err != nil {
			return st, err
		}
		if c.Clock.Now().After(deadline) {
			return st, fmt.Errorf("%w: TRIAL_STATUS %s", hw.ErrTimeout, st)
		}
		// Chờ ngắt tối đa 20 ms thật, rồi kiểm lại (ngắt có thể đã tới trước khi ta bỏ che).
		wctx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
		err := c.HAL.WaitIRQ(wctx, hal.BlockRegs)
		cancel()
		if err != nil && !errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
			// Không có ngắt (khối không hỗ trợ): hỏi vòng.
			if err := c.Clock.Sleep(ctx, 5*time.Millisecond); err != nil {
				return st, err
			}
		}
	}
}

// snapCtrl ghi SNAP_CTRL cho các cổng và chờ bit done (SNAPSHOT: thêm điều kiện số lần snapshot tăng).
func (c *Controller) snapCtrl(ctx context.Context, ports []hw.PortID, bit uint32, doneShift uint32) error {
	prev := map[hw.PortID]uint32{}
	for _, p := range ports {
		r := port.Regs(c.top(), int(p))
		prev[p] = r.Read32(regs.PSnapStatus) >> 16
		r.Write32(regs.PSnapCtrl, 1<<bit)
	}
	deadline := c.Clock.Now().Add(SnapTimeout)
	for _, p := range ports {
		r := port.Regs(c.top(), int(p))
		for {
			v := r.Read32(regs.PSnapStatus)
			ok := hal.Bit(v, doneShift)
			if bit == regs.PSnapCtrlSnapshotShift {
				ok = ok && v>>16 != prev[p]
			}
			if ok {
				break
			}
			if c.Clock.Now().After(deadline) {
				return fmt.Errorf("%w: SNAP_STATUS %s = %#x", hw.ErrTimeout, p, v)
			}
			if err := c.Clock.Sleep(ctx, pollInterval); err != nil {
				return err
			}
		}
	}
	return nil
}

// Snapshot chốt bộ đếm các cổng vào shadow.
func (c *Controller) Snapshot(ctx context.Context, ports []hw.PortID) error {
	return c.snapCtrl(ctx, ports, regs.PSnapCtrlSnapshotShift, regs.PSnapStatusSnapDoneShift)
}

// Clear xóa bộ đếm và trạng thái checker (chỉ khi trial không chạy).
func (c *Controller) Clear(ctx context.Context, ports []hw.PortID) error {
	return c.snapCtrl(ctx, ports, regs.PSnapCtrlClearShift, regs.PSnapStatusClearDoneShift)
}

// ReadCounters đọc toàn bộ shadow của cổng p.
func (c *Controller) ReadCounters(p hw.PortID) hw.PortCounters {
	return ReadPortCounters(port.Regs(c.top(), int(p)))
}

// ReadPortCounters đọc shadow từ Region của một cổng.
func ReadPortCounters(r hal.Region) hw.PortCounters {
	rd := func(off uint32) uint64 { return hal.Read64(r, off) }
	var pc hw.PortCounters
	pc.Tx = hw.TxCounters{
		TxPkts: rd(regs.PTxPkts), TxFirstTb: rd(regs.PTxFirstTb), TxLastTb: rd(regs.PTxLastTb),
		LearnTx: rd(regs.PLearnTx), SlowTxPkts: rd(regs.PSlowTxPkts), SlowTxBytes: rd(regs.PSlowTxBytes),
		InjDrop: rd(regs.PInjDrop), InjDup: rd(regs.PInjDup), InjReorder: rd(regs.PInjReorder),
		InjCorrupt: rd(regs.PInjCorrupt), BcastTx: rd(regs.PBcastTx), Phase2Tb: rd(regs.PPhase2Tb),
	}
	pc.Cls = hw.ClsCounters{
		RxTotal: rd(regs.PRxTotal), RxErr: rd(regs.PRxErr), PauseRx: rd(regs.PPauseRx), Ctrl: rd(regs.PClsCtrl),
		MacMismatch: rd(regs.PClsMacMismatch), Frag: rd(regs.PClsFrag), IPOpt: rd(regs.PClsIpOpt),
		WrongPort: rd(regs.PClsWrongPort), BadMagic: rd(regs.PClsBadMagic), Other: rd(regs.PClsOther),
		Test: rd(regs.PClsTest), SlowRxPkts: rd(regs.PSlowRxPkts), SlowRxOverflow: rd(regs.PSlowRxOverflow),
	}
	mm := rd(regs.PLatMinMax)
	pc.Rx = hw.RxCounters{
		RxPkts: rd(regs.PRxPkts), RxBytes: rd(regs.PRxBytes), Stale: rd(regs.PStale), LearnRx: rd(regs.PLearnRx),
		PayloadErr: rd(regs.PPayloadErr), Gap: rd(regs.PGap), Late: rd(regs.PLate), LateOld: rd(regs.PLateOld),
		Dup: rd(regs.PDup), LatCount: rd(regs.PLatCount), LatSum: rd(regs.PLatSum),
		LatMin: uint32(mm), LatMax: uint32(mm >> 32),
		JitCount: rd(regs.PJitCount), JitSum: rd(regs.PJitSum), JitMax: uint32(rd(regs.PJitMax)),
		RxFirstTb: rd(regs.PRxFirstTb), RxLastTb: rd(regs.PRxLastTb), BcastRx: rd(regs.PBcastRx),
		GapEvents: rd(regs.PGapEvents), LossLastTs: rd(regs.PLossLastTs), IatMax: rd(regs.PIatMax),
		IatMaxEndTb:  rd(regs.PIatMaxEndTb),
		HistOffsetTb: r.Read32(regs.PHistOffset),
		HistShift:    uint8(r.Read32(regs.PHistShift) & 0x1F),
	}
	for i := 0; i < regs.PHistCount; i++ {
		pc.Rx.Hist[i] = rd(uint32(regs.PHistBase + i*regs.PHistStride))
	}
	return pc
}
