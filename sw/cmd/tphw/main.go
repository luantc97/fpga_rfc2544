// Lệnh tphw: công cụ bring-up và chẩn đoán lớp phần cứng (A5), chạy trên board không cần tputd.
//
//	tphw [-sim] info            phiên bản, bản, DW, TB_FREQ_HZ
//	tphw [-sim] ports           trạng thái hai cổng (link, mode, clock, module)
//	tphw [-sim] selftest        thanh ghi, clock, loopback PMA + chèn lỗi
//	tphw [-sim] speed p1 auto   đổi mode (auto | 10g | 1g | 40g)
//	tphw [-sim] reg 0x60 [v]    đọc / ghi một thanh ghi tp_regs
//	tphw -sim trial             chạy một lần thử mẫu trên mô phỏng
//
// Mọi lệnh in JSON. Trên board cần quyền root (UIO) và device tree đặt tên UIO như hal.Block.String().
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hal"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/sim"
)

func main() {
	useSim := flag.Bool("sim", false, "dùng phần cứng mô phỏng")
	variant := flag.String("variant", "10g", "bản khi -sim: 10g | 40g")
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	d, closeFn, err := open(*useSim, hw.Variant(*variant))
	if err != nil {
		fail(err)
	}
	defer closeFn()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var out any
	switch args[0] {
	case "info":
		out = d.Info()
	case "ports":
		var ps []hw.PortState
		for _, p := range hw.Ports {
			s, _ := d.PortState(p)
			ps = append(ps, s)
		}
		out = map[string]any{"ports": ps, "warnings": d.Warnings()}
	case "selftest":
		out, err = d.Selftest(ctx)
	case "speed":
		if len(args) != 3 {
			fail(fmt.Errorf("speed p1|p2 auto|10g|1g|40g"))
		}
		p := hw.P1
		if args[1] == "p2" {
			p = hw.P2
		}
		out, err = d.SetSpeedResult(ctx, p, hw.SpeedSetting(args[2]))
	case "reg":
		if len(args) < 2 {
			fail(fmt.Errorf("reg <offset> [value]"))
		}
		off, perr := strconv.ParseUint(args[1], 0, 32)
		if perr != nil {
			fail(perr)
		}
		if len(args) == 3 {
			v, perr := strconv.ParseUint(args[2], 0, 32)
			if perr != nil {
				fail(perr)
			}
			err = d.WriteReg(uint32(off), uint32(v))
		}
		v, rerr := d.ReadReg(uint32(off))
		if err == nil {
			err = rerr
		}
		out = map[string]string{"offset": fmt.Sprintf("%#06x", off), "value": fmt.Sprintf("%#010x", v)}
	case "trial":
		spec := hw.TrialSpec{IPVersion: 4, IPSize: 494, TxPorts: hw.Ports, RatePct: 50, Duration: 5 * time.Second}
		if err = d.PrepareTrial(spec); err == nil {
			out, err = d.RunTrial(ctx, spec)
		}
	default:
		fail(fmt.Errorf("lệnh lạ %q", args[0]))
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(out)
	if err != nil {
		fail(err)
	}
}

func open(useSim bool, v hw.Variant) (*device.Device, func(), error) {
	if useSim {
		s, err := sim.NewSystem(sim.Options{Variant: v}, sim.SetupDefault)
		if err != nil {
			return nil, nil, err
		}
		return s.HW, func() { s.Close() }, nil
	}
	u, err := hal.OpenUIO(hal.UIOConfig{})
	if err != nil {
		return nil, nil, err
	}
	// Slow path và EEPROM module chưa nối ở công cụ này (phụ thuộc board, Q-04).
	d, err := device.New(device.Options{HAL: u, NoMonitor: true})
	if err != nil {
		u.Close()
		return nil, nil, err
	}
	return d, func() { d.Close(); u.Close() }, nil
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "tphw:", err)
	os.Exit(1)
}
