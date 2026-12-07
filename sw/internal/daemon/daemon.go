// Package daemon ghép các phần của tputd: lớp phần cứng (A5: device, sim), engine bài đo (A6) và REST API +
// WebSocket (A7), qua các lớp chuyển mỏng EngineAdapter và DeviceAdapter. cmd/tputd chỉ đọc cờ dòng lệnh, mở
// listener và gọi gói này.
package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/auth"
	"github.com/luantc97/fpga_rfc2544/sw/internal/api/events"
	"github.com/luantc97/fpga_rfc2544/sw/internal/clock"
	"github.com/luantc97/fpga_rfc2544/sw/internal/configstore"
	"github.com/luantc97/fpga_rfc2544/sw/internal/device"
	"github.com/luantc97/fpga_rfc2544/sw/internal/engine"
	"github.com/luantc97/fpga_rfc2544/sw/internal/hw"
	"github.com/luantc97/fpga_rfc2544/sw/internal/result"
	"github.com/luantc97/fpga_rfc2544/sw/internal/sim"
)

// SimOptions cấu hình chế độ mô phỏng (`tputd -sim`).
type SimOptions struct {
	Device sim.Options
	// ResetOnOperator: khi engine xin người vận hành reset DUT (bài reset), mô phỏng tự reset DUT trong khoảng này
	// (thay cho thao tác tay trên DUT thật). 0 = không tự reset.
	ResetOnOperator time.Duration
	// AutoAck: sau khi tự reset, tự gửi "reset_done" (cho script / test không có người). false = chờ người bấm.
	AutoAck bool
}

// Options cấu hình daemon.
type Options struct {
	// ConfigPath là file cấu hình bền vững (mặc định /etc/tputd/tputd.json): khối "ports" của device.State.
	ConfigPath string
	// DataDir chứa results/, configs/, calibration.json, users.json, network.json, tls.* (mặc định /var/lib/tputd).
	DataDir string
	// Sim != nil: chạy trên phần cứng mô phỏng thay cho UIO.
	Sim *SimOptions
	// HW dùng một lớp phần cứng có sẵn (phần cứng thật do cmd/tputd mở). Bỏ qua khi Sim != nil.
	HW *device.Device

	SWVersion      string
	Debug          bool
	InsecureCookie bool
	TLS            *api.TLSManager
	BcryptCost     int
	Logger         *log.Logger
	Audit          auth.Auditor
}

// Daemon là tputd đã ghép xong.
type Daemon struct {
	Server  *api.Server
	Hub     *events.Hub
	Engine  *engine.Service
	Device  *device.Device
	Sim     *sim.System // nil khi chạy phần cứng thật
	Users   *auth.Store
	Configs *configstore.Store
	// AdminPassword là mật khẩu admin ban đầu khi users.json vừa được tạo ("" nếu đã có).
	AdminPassword string

	o       Options
	log     *log.Logger
	stateMu sync.Mutex
	stopEv  func()
	wg      sync.WaitGroup
	closeMu sync.Once
}

// New ghép daemon. Khi trả lỗi, không có gì cần đóng.
func New(o Options) (*Daemon, error) {
	if o.ConfigPath == "" {
		o.ConfigPath = "/etc/tputd/tputd.json"
	}
	if o.DataDir == "" {
		o.DataDir = "/var/lib/tputd"
	}
	if o.SWVersion == "" {
		o.SWVersion = "0.0.0-dev"
	}
	if o.Logger == nil {
		o.Logger = log.New(io.Discard, "", 0)
	}
	if err := os.MkdirAll(o.DataDir, 0o700); err != nil {
		return nil, err
	}
	d := &Daemon{o: o, log: o.Logger, Hub: events.NewHub(0)}
	st, err := loadState(o.ConfigPath)
	if err != nil {
		return nil, err
	}
	var clk clock.Clock = clock.Real{}
	switch {
	case o.Sim != nil:
		so := o.Sim.Device
		s, err := sim.NewSystem(so, nil)
		if err != nil {
			return nil, err
		}
		if err := restoreSim(s, st); err != nil {
			s.Close()
			return nil, err
		}
		d.Sim, d.Device, clk = s, s.HW, s.Dev.Clock()
	case o.HW != nil:
		d.Device = o.HW
	default:
		return nil, errors.New("daemon: cần Sim hoặc HW")
	}
	ok := false
	defer func() {
		if !ok {
			d.closeHW()
		}
	}()

	store := &result.Store{Root: filepath.Join(o.DataDir, "results")}
	if err := os.MkdirAll(store.Root, 0o700); err != nil {
		return nil, err
	}
	d.Engine = engine.NewService(engine.ServiceOptions{
		HW: d.Device, Store: store, SWVersion: o.SWVersion,
		CalibrationPath: filepath.Join(o.DataDir, "calibration.json"),
		Publish:         d.publish, Clock: EngineClock{clk}, PortInfo: d.portInfo,
	})
	eng := EngineAdapter{S: d.Engine}
	users, pw, err := auth.Open(filepath.Join(o.DataDir, "users.json"), o.BcryptCost)
	if err != nil {
		return nil, err
	}
	d.Users, d.AdminPassword = users, pw
	info := d.Device.Info()
	cs, err := configstore.Open(filepath.Join(o.DataDir, "configs"),
		configstore.CreatedBy{Variant: string(info.Variant), SWVersion: o.SWVersion}, api.ConfigValidator(eng))
	if err != nil {
		return nil, err
	}
	d.Configs = cs
	dev := &DeviceAdapter{D: d.Device, SWVersion: o.SWVersion, OnChange: d.saveState}
	srv, err := api.New(api.Config{Engine: eng, Device: dev, Network: &api.FileNetwork{Path: filepath.Join(o.DataDir, "network.json")},
		Configs: cs, Hub: d.Hub, Users: users, Audit: o.Audit, TLS: o.TLS, Debug: o.Debug,
		InsecureCookie: o.InsecureCookie, Logger: o.Logger})
	if err != nil {
		return nil, err
	}
	d.Server = srv
	ch, cancel := d.Device.Events()
	d.stopEv = cancel
	d.wg.Add(1)
	go d.forwardHW(ch)
	ok = true
	return d, nil
}

func (d *Daemon) closeHW() {
	if d.Sim != nil {
		d.Sim.Close()
	}
}

// Close chờ bài đo đang chạy dừng (hủy nó trước nếu ctx hết hạn) rồi dừng lớp phần cứng mô phỏng. Phần cứng thật
// (Options.HW) do người gọi đóng.
func (d *Daemon) Close(ctx context.Context) error {
	d.closeMu.Do(func() {
		if cur, ok := d.Engine.Current(); ok {
			done := make(chan struct{})
			go func() { d.Engine.Wait(); close(done) }()
			select {
			case <-done:
			case <-ctx.Done():
				_ = d.Engine.Abort(cur.ID)
			}
		}
		d.Engine.Wait()
		d.stopEv()
		d.wg.Wait()
		d.closeHW()
	})
	return nil
}

// publish nhận sự kiện của engine: đẩy vào hub và, ở chế độ mô phỏng, đóng vai người vận hành reset DUT.
func (d *Daemon) publish(typ string, data any) {
	d.Hub.Publish(typ, data)
	if typ != engine.EvOperatorAction || d.Sim == nil || d.o.Sim.ResetOnOperator <= 0 {
		return
	}
	if m, ok := data.(map[string]any); !ok || m["action"] != "reset" {
		return
	}
	dur := d.o.Sim.ResetOnOperator
	// Như người vận hành thật: chờ lưu lượng đang chạy (engine phát yêu cầu trước khi trial thật sự bắt đầu), để
	// một lúc rồi mới reset DUT, sau đó (nếu AutoAck) báo reset_done. Chạy ngoài goroutine của engine.
	go func() {
		clk := d.Sim.Dev.Clock()
		for i := 0; i < 2000 && !d.Device.Progress().Running; i++ {
			time.Sleep(time.Millisecond)
		}
		_ = clk.Sleep(context.Background(), 200*time.Millisecond)
		d.Sim.Dev.DUTReset(dur)
		d.log.Printf("sim: tự reset DUT %v theo yêu cầu người vận hành", dur)
		if !d.o.Sim.AutoAck {
			return
		}
		for i := 0; i < 2000; i++ {
			if err := d.Engine.OperatorAck(engine.AckResetDone); err == nil || !errors.Is(err, engine.ErrNotFound) {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
}

// forwardHW chuyển sự kiện phần cứng (link/mode/module/neighbor) sang hub của API. icmp_ptb không phải sự kiện C4
// (engine ghi nó vào kết quả).
func (d *Daemon) forwardHW(ch <-chan hw.Event) {
	defer d.wg.Done()
	for e := range ch {
		var typ string
		switch e.Type {
		case hw.EventLinkChange:
			typ = events.LinkChange
		case hw.EventSpeedChange:
			typ = events.SpeedChange
		case hw.EventModuleChange:
			typ = events.ModuleChange
		case hw.EventNeighborChange:
			typ = events.NeighborChange
		default:
			continue
		}
		data := map[string]any{"port": e.Port.String()}
		for k, v := range e.Detail {
			data[k] = v
		}
		d.Hub.Publish(typ, data)
	}
}

// portInfo trả IP/gateway của hai cổng để engine chép vào kết quả.
func (d *Daemon) portInfo() map[hw.PortID]engine.PortInfo {
	out := map[hw.PortID]engine.PortInfo{}
	for _, p := range hw.Ports {
		c, err := d.Device.PortConfig(p)
		if err != nil {
			continue
		}
		out[p] = engine.PortInfo{IPv4: prefixStr(c.IPv4), GW4: addrStr(c.GW4), IPv6: prefixStr(c.IPv6), GW6: addrStr(c.GW6)}
	}
	return out
}

// ---- cấu hình bền vững ----

func loadState(path string) (*device.State, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var st device.State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, fmt.Errorf("đọc %s: %w", path, err)
	}
	return &st, nil
}

// LoadState đọc khối cổng đã lưu (nil nếu chưa có file), để cmd/tputd truyền vào device.Options.State khi mở phần
// cứng thật.
func LoadState(path string) (*device.State, error) { return loadState(path) }

// restoreSim áp cấu hình đã lưu lên hệ mô phỏng; chưa có file thì dùng địa chỉ mặc định của sim (SetupDefault).
// Ở mô phỏng resolve/apply luôn thành công nên làm luôn, để bài đo chạy được ngay.
func restoreSim(s *sim.System, st *device.State) error {
	ctx := context.Background()
	if st == nil {
		return sim.SetupDefault(ctx, s)
	}
	str := func(v string) *string { return &v }
	for _, p := range hw.Ports {
		ps, ok := st.Ports[p.String()]
		if !ok {
			continue
		}
		u := device.PortUpdate{IPv4: str(ps.IPv4), GW4: str(ps.GW4), IPv6: str(ps.IPv6), GW6: str(ps.GW6)}
		if ps.MAC != "" {
			u.MAC = str(ps.MAC)
		}
		if _, err := s.HW.SetPortConfig(ctx, p, u); err != nil {
			return fmt.Errorf("khôi phục cấu hình %s: %w", p, err)
		}
		if ps.Speed != "" && ps.Speed != string(hw.SpeedAuto) {
			_ = s.HW.SetSpeed(ctx, p, hw.SpeedSetting(ps.Speed))
		}
	}
	for _, p := range hw.Ports {
		c, _ := s.HW.PortConfig(p)
		for _, v := range []int{4, 6} {
			if (v == 4 && !c.IPv4.IsValid()) || (v == 6 && !c.IPv6.IsValid()) {
				continue
			}
			if _, err := s.HW.Resolve(ctx, p, v); err == nil {
				_, _ = s.HW.Apply(p, v, nil)
			}
		}
	}
	return nil
}

// saveState ghi device.State() vào ConfigPath (ghi file tạm rồi đổi tên).
func (d *Daemon) saveState() {
	d.stateMu.Lock()
	defer d.stateMu.Unlock()
	b, err := json.MarshalIndent(d.Device.State(), "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(d.o.ConfigPath), 0o755); err != nil {
		d.log.Printf("lưu %s: %v", d.o.ConfigPath, err)
		return
	}
	tmp := d.o.ConfigPath + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		d.log.Printf("lưu %s: %v", d.o.ConfigPath, err)
		return
	}
	if err := os.Rename(tmp, d.o.ConfigPath); err != nil {
		d.log.Printf("lưu %s: %v", d.o.ConfigPath, err)
	}
}

// ---- đồng hồ ----

// EngineClock cho clock.Clock của lớp phần cứng (Real hoặc Scaled của sim) thêm After mà engine.Clock cần, để engine
// và phần cứng mô phỏng chạy cùng một thang thời gian.
type EngineClock struct{ C clock.Clock }

func (c EngineClock) Now() time.Time { return c.C.Now() }

func (c EngineClock) Sleep(ctx context.Context, d time.Duration) error { return c.C.Sleep(ctx, d) }

func (c EngineClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	go func() {
		_ = c.C.Sleep(context.Background(), d)
		ch <- c.C.Now()
	}()
	return ch
}

var _ engine.Clock = EngineClock{}

// WithWeb dựng lại server API dùng handler web khác (ví dụ thư mục web/ khi phát triển).
func (d *Daemon) WithWeb(web http.Handler) (*api.Server, error) {
	return api.New(api.Config{Engine: EngineAdapter{S: d.Engine}, Device: &DeviceAdapter{D: d.Device,
		SWVersion: d.o.SWVersion, OnChange: d.saveState},
		Network: &api.FileNetwork{Path: filepath.Join(d.o.DataDir, "network.json")}, Configs: d.Configs, Hub: d.Hub,
		Users: d.Users, Audit: d.o.Audit, TLS: d.o.TLS, Debug: d.o.Debug, InsecureCookie: d.o.InsecureCookie,
		Web: web, Logger: d.log})
}
