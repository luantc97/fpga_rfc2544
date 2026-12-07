package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/luantc97/fpga_rfc2544/sw/internal/apiclient"
)

const usage = `tputctl — CLI của máy đo RFC 2544 (client của REST API /api/v1)

Tùy chọn chung (đặt ở đâu cũng được):
  --addr https://máy[:cổng]  nối qua mạng (mặc định: socket Unix /run/tputd.sock trên thiết bị)
  --token <token>            token API (hoặc biến môi trường TPUT_TOKEN)
  --socket <đường dẫn>       socket Unix khác mặc định
  --cacert <file.pem> | --fingerprint <sha256> | --insecure   cách tin chứng chỉ tự ký
  --output text|json         định dạng in (mặc định text)

Lệnh:
  status
  port show | set p1 --ip 10.0.1.10/24 --gw 10.0.1.1 [--ip6 ... --gw6 ...] [--mac ...]
  port speed p1 auto|10g|1g
  port resolve p1 [-6] | apply p1 [-6] [--mac aa:bb:..] | ping p1 <addr> [-c n] | neigh p1
  config list [--q chuỗi] | show <id> | save cfg.json --name <tên> [--desc ...] | rm <id>
  config edit <id> [--name ...] [--desc ...] [--file cfg.json]
  config download <id> [-o file.tput.json] | upload file.tput.json [--on-conflict rename|overwrite]
  config from-result <test_id> --name <tên> [--desc ...]
  test validate cfg.json | run cfg.json|--config <id> [--follow] | list | show [<id>] | abort | rm <id>
  test ack reset_done|skip
  test get <id> [--json r.json] [--csv r.csv] [--summary s.csv]
  calibrate [--sizes 64,512,1500] [--show]
  selftest
  events [--follow] [--since n]
  user list | add <tên> --role viewer|operator|admin [--password-stdin] | passwd <tên> [--password-stdin]
  user role <tên> viewer|operator|admin | rm <tên>
  token list | create --name <tên> --role viewer|operator|admin | rm <id>
  system network [show] | system network set [--address ..] [--gateway ..] [--dhcp] [--https-port n] [--http-port n] [--http on|off]
  system tls [show] | system tls set --cert c.pem --key k.pem | system tls regen
  debug reg read|write <off> [val] | debug counters p1
`

type app struct {
	stdin io.Reader
	out   io.Writer
	errw  io.Writer
	json  bool
	c     *apiclient.Client
	ctx   context.Context
}

// errUsage báo sai cú pháp (mã thoát 2).
type errUsage struct{ msg string }

func (e errUsage) Error() string { return e.msg }

func usageErr(f string, a ...any) error { return errUsage{fmt.Sprintf(f, a...)} }

// exitCode cho phép lệnh trả mã thoát riêng.
type exitCode int

func (e exitCode) Error() string { return "exit " + strconv.Itoa(int(e)) }

// splitGlobal tách tùy chọn chung khỏi args (đặt ở bất kỳ vị trí nào).
func splitGlobal(args []string) (apiclient.Options, string, []string, error) {
	var o apiclient.Options
	output := "text"
	o.Token = os.Getenv("TPUT_TOKEN")
	if v := os.Getenv("TPUT_ADDR"); v != "" {
		o.Addr = v
	}
	var rest []string
	takesVal := map[string]*string{"--addr": &o.Addr, "--token": &o.Token, "--socket": &o.Socket, "--cacert": &o.CACert,
		"--fingerprint": &o.Fingerprint, "--output": &output}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		name, val, hasVal := strings.Cut(a, "=")
		if p, ok := takesVal[name]; ok {
			if !hasVal {
				if i+1 >= len(args) {
					return o, "", nil, usageErr("%s cần giá trị", name)
				}
				i++
				val = args[i]
			}
			*p = val
			continue
		}
		if a == "--insecure" {
			o.Insecure = true
			continue
		}
		rest = append(rest, a)
	}
	if output != "text" && output != "json" {
		return o, "", nil, usageErr("--output phải là text hoặc json")
	}
	return o, output, rest, nil
}

func (a *app) run(ctx context.Context, args []string) int {
	o, output, rest, err := splitGlobal(args)
	if err == nil && (len(rest) == 0 || rest[0] == "help" || rest[0] == "-h" || rest[0] == "--help") {
		fmt.Fprint(a.out, usage)
		if len(rest) == 0 {
			return 2
		}
		return 0
	}
	if err == nil {
		a.json = output == "json"
		a.ctx = ctx
		a.c, err = apiclient.New(o)
	}
	if err == nil {
		err = a.dispatch(rest)
	}
	var eu errUsage
	var ec exitCode
	var ae *apiclient.Error
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ec):
		return int(ec)
	case errors.As(err, &eu):
		fmt.Fprintln(a.errw, "tputctl:", eu.msg)
		fmt.Fprintln(a.errw, "Gõ 'tputctl help' để xem cú pháp.")
		return 2
	case errors.As(err, &ae) && a.json:
		b, _ := json.MarshalIndent(map[string]any{"error": ae}, "", "  ")
		fmt.Fprintln(a.out, string(b))
		return 1
	default:
		fmt.Fprintln(a.errw, "tputctl:", err)
		return 1
	}
}

func (a *app) dispatch(args []string) error {
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "status":
		return a.status(rest)
	case "port":
		return a.port(rest)
	case "config":
		return a.config(rest)
	case "test":
		return a.test(rest)
	case "calibrate":
		return a.calibrate(rest)
	case "selftest":
		return a.simple(http.MethodPost, "/selftest", nil, rest)
	case "events":
		return a.events(rest)
	case "user":
		return a.user(rest)
	case "token":
		return a.token(rest)
	case "system":
		return a.system(rest)
	case "debug":
		return a.debug(rest)
	}
	return usageErr("không có lệnh %q", cmd)
}

// ---------- tiện ích ----------

func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// parse cho phép tham số vị trí xen giữa các cờ (vd "port set p1 --ip ...").
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, usageErr("%v", err)
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		if args[0] == "--" {
			return append(pos, args[1:]...), nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func need(pos []string, n int, what string) error {
	if len(pos) != n {
		return usageErr("cần %s", what)
	}
	return nil
}

func (a *app) printJSON(raw []byte) {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		a.out.Write(raw)
		return
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Fprintln(a.out, string(b))
}

// show in raw nếu --output json, ngược lại gọi text (nil = in JSON thụt lề).
func (a *app) show(raw []byte, text func()) {
	if a.json || text == nil {
		a.printJSON(raw)
		return
	}
	text()
}

func (a *app) table(header string, rows [][]string) {
	tw := tabwriter.NewWriter(a.out, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, header)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

func (a *app) do(method, path string, in, out any) ([]byte, error) {
	return a.c.Do(a.ctx, method, path, in, out)
}

func (a *app) simple(method, path string, in any, args []string) error {
	if len(args) != 0 {
		return usageErr("thừa tham số: %s", strings.Join(args, " "))
	}
	raw, err := a.do(method, path, in, nil)
	if err != nil {
		return err
	}
	a.show(raw, nil)
	return nil
}

func readJSONFile(path string) (json.RawMessage, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	if !json.Valid(b) {
		return nil, fmt.Errorf("%s không phải JSON hợp lệ", path)
	}
	return b, nil
}

func pe(p string) string { return url.PathEscape(p) }

func checkPort(p string) error {
	if p != "p1" && p != "p2" {
		return usageErr("cổng phải là p1 hoặc p2")
	}
	return nil
}

// ---------- status ----------

func (a *app) status(args []string) error {
	if len(args) != 0 {
		return usageErr("status không nhận tham số")
	}
	var st struct {
		APIVersion string `json:"api_version"`
		Device     struct {
			Variant   string `json:"variant"`
			HWVersion string `json:"hw_version"`
			SWVersion string `json:"sw_version"`
			BuildID   uint32 `json:"build_id"`
		} `json:"device"`
		Ports []struct {
			Name, Link, Speed string
			SpeedSetting      string `json:"speed_setting"`
			SpeedSource       string `json:"speed_source"`
			Module            struct {
				Present      bool
				Vendor, Part string
			}
		} `json:"ports"`
		CurrentTest *struct {
			ID, Name, Mode, Status string
		} `json:"current_test"`
		Warnings []string `json:"warnings"`
	}
	raw, err := a.do(http.MethodGet, "/status", nil, &st)
	if err != nil {
		return err
	}
	a.show(raw, func() {
		fmt.Fprintf(a.out, "Bản %s · phần cứng %s · phần mềm %s · build %d · API %s\n", st.Device.Variant,
			st.Device.HWVersion, st.Device.SWVersion, st.Device.BuildID, st.APIVersion)
		rows := [][]string{}
		for _, p := range st.Ports {
			mod := "không có"
			if p.Module.Present {
				mod = strings.TrimSpace(p.Module.Vendor + " " + p.Module.Part)
			}
			rows = append(rows, []string{p.Name, p.Link, p.Speed, p.SpeedSetting + "/" + p.SpeedSource, mod})
		}
		a.table("CỔNG\tLINK\tTỐC ĐỘ\tĐẶT/NGUỒN\tMODULE", rows)
		if st.CurrentTest != nil {
			fmt.Fprintf(a.out, "Bài đo đang chạy: %s (%s, %s) — %s\n", st.CurrentTest.ID, st.CurrentTest.Name,
				st.CurrentTest.Mode, st.CurrentTest.Status)
		} else {
			fmt.Fprintln(a.out, "Không có bài đo đang chạy.")
		}
		for _, w := range st.Warnings {
			fmt.Fprintln(a.out, "Cảnh báo:", w)
		}
	})
	return nil
}

// ---------- port ----------

func (a *app) port(args []string) error {
	if len(args) == 0 {
		return usageErr("port show|set|speed|resolve|apply|ping|neigh")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "show":
		var r struct {
			Ports []map[string]any `json:"ports"`
		}
		if len(args) != 0 {
			return usageErr("port show không nhận tham số")
		}
		raw, err := a.do(http.MethodGet, "/ports", nil, &r)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			rows := [][]string{}
			s := func(m map[string]any, k string) string {
				v, _ := m[k].(string)
				if v == "" {
					return "-"
				}
				return v
			}
			for _, p := range r.Ports {
				rows = append(rows, []string{s(p, "name"), s(p, "mac"), s(p, "ipv4"), s(p, "gw4"), s(p, "ipv6"), s(p, "gw6"),
					s(p, "next_hop_mac4"), s(p, "next_hop_mac6"), s(p, "link"), s(p, "speed")})
			}
			a.table("CỔNG\tMAC\tIPv4\tGW4\tIPv6\tGW6\tNEXT-HOP v4\tNEXT-HOP v6\tLINK\tTỐC ĐỘ", rows)
		})
		return nil
	case "set":
		fs := newFlags("port set")
		ip := fs.String("ip", "", "")
		gw := fs.String("gw", "", "")
		ip6 := fs.String("ip6", "", "")
		gw6 := fs.String("gw6", "", "")
		mac := fs.String("mac", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "port set <p1|p2> [--ip ..] [--gw ..] [--ip6 ..] [--gw6 ..] [--mac ..]"); err != nil {
			return err
		}
		if err := checkPort(pos[0]); err != nil {
			return err
		}
		body := map[string]string{}
		fs.Visit(func(f *flag.Flag) {
			key := map[string]string{"ip": "ipv4", "gw": "gw4", "ip6": "ipv6", "gw6": "gw6", "mac": "mac"}[f.Name]
			body[key] = f.Value.String()
		})
		_, _, _, _, _ = ip, gw, ip6, gw6, mac
		if len(body) == 0 {
			return usageErr("port set cần ít nhất một trong --ip, --gw, --ip6, --gw6, --mac")
		}
		return a.simple(http.MethodPut, "/ports/"+pos[0], body, nil)
	case "speed":
		if err := need(args, 2, "port speed <p1|p2> auto|10g|1g"); err != nil {
			return err
		}
		if err := checkPort(args[0]); err != nil {
			return err
		}
		return a.simple(http.MethodPut, "/ports/"+args[0]+"/speed", map[string]string{"speed": args[1]}, nil)
	case "resolve", "apply":
		fs := newFlags("port " + sub)
		v6 := fs.Bool("6", false, "")
		mac := fs.String("mac", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "port "+sub+" <p1|p2> [-6]"); err != nil {
			return err
		}
		if err := checkPort(pos[0]); err != nil {
			return err
		}
		body := map[string]any{"ip_version": 4}
		if *v6 {
			body["ip_version"] = 6
		}
		if *mac != "" {
			if sub != "apply" {
				return usageErr("--mac chỉ dùng với port apply")
			}
			body["mac"] = *mac
		}
		return a.simple(http.MethodPost, "/ports/"+pos[0]+"/"+sub, body, nil)
	case "ping":
		fs := newFlags("port ping")
		count := fs.Int("c", 3, "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 2, "port ping <p1|p2> <địa chỉ> [-c n]"); err != nil {
			return err
		}
		if err := checkPort(pos[0]); err != nil {
			return err
		}
		var r struct {
			Addr     string    `json:"addr"`
			Sent     int       `json:"sent"`
			Received int       `json:"received"`
			RTTms    []float64 `json:"rtt_ms"`
		}
		raw, err := a.do(http.MethodPost, "/ports/"+pos[0]+"/ping", map[string]any{"addr": pos[1], "count": *count}, &r)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			fmt.Fprintf(a.out, "%s: gửi %d, nhận %d, RTT ms %v\n", r.Addr, r.Sent, r.Received, r.RTTms)
		})
		if r.Received == 0 {
			return exitCode(1)
		}
		return nil
	case "neigh":
		if err := need(args, 1, "port neigh <p1|p2>"); err != nil {
			return err
		}
		if err := checkPort(args[0]); err != nil {
			return err
		}
		var r struct {
			Neighbors []struct{ IP, MAC, State string } `json:"neighbors"`
		}
		raw, err := a.do(http.MethodGet, "/ports/"+args[0]+"/neighbors", nil, &r)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			rows := [][]string{}
			for _, n := range r.Neighbors {
				rows = append(rows, []string{n.IP, n.MAC, n.State})
			}
			a.table("IP\tMAC\tTRẠNG THÁI", rows)
		})
		return nil
	}
	return usageErr("port %s: không có lệnh con này", sub)
}

// ---------- config ----------

type configMeta struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
	UpdatedAt   string `json:"updated_at"`
	Variant     string `json:"variant"`
	Builtin     bool   `json:"builtin"`
}

type configSaved struct {
	Config   configMeta `json:"config"`
	Warnings []string   `json:"warnings"`
}

func (a *app) printSaved(raw []byte, verb string) error {
	var s configSaved
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	a.show(raw, func() {
		fmt.Fprintf(a.out, "%s %s (%s)\n", verb, s.Config.ID, s.Config.Name)
		for _, w := range s.Warnings {
			fmt.Fprintln(a.out, "Cảnh báo:", w)
		}
	})
	return nil
}

func (a *app) config(args []string) error {
	if len(args) == 0 {
		return usageErr("config list|show|save|edit|rm|download|upload|from-result")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "list":
		fs := newFlags("config list")
		q := fs.String("q", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 0 {
			return usageErr("config list [--q chuỗi]")
		}
		path := "/configs"
		if *q != "" {
			path += "?q=" + url.QueryEscape(*q)
		}
		var r struct {
			Configs []configMeta `json:"configs"`
		}
		raw, err := a.do(http.MethodGet, path, nil, &r)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			rows := [][]string{}
			for _, c := range r.Configs {
				kind := ""
				if c.Builtin {
					kind = "mẫu"
				}
				rows = append(rows, []string{c.ID, c.Name, c.Mode, c.UpdatedAt, kind, c.Description})
			}
			a.table("ID\tTÊN\tMODE\tSỬA LÚC\t\tMÔ TẢ", rows)
		})
		return nil
	case "show":
		if err := need(args, 1, "config show <id>"); err != nil {
			return err
		}
		raw, err := a.do(http.MethodGet, "/configs/"+pe(args[0]), nil, nil)
		if err != nil {
			return err
		}
		a.printJSON(raw)
		return nil
	case "save":
		fs := newFlags("config save")
		name := fs.String("name", "", "")
		desc := fs.String("desc", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "config save cfg.json --name <tên> [--desc ...]"); err != nil {
			return err
		}
		if *name == "" {
			return usageErr("config save cần --name")
		}
		cfg, err := readJSONFile(pos[0])
		if err != nil {
			return err
		}
		raw, err := a.do(http.MethodPost, "/configs", map[string]any{"name": *name, "description": *desc, "config": cfg}, nil)
		if err != nil {
			return err
		}
		return a.printSaved(raw, "Đã lưu")
	case "edit":
		fs := newFlags("config edit")
		name := fs.String("name", "", "")
		desc := fs.String("desc", "", "")
		file := fs.String("file", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "config edit <id> [--name ..] [--desc ..] [--file cfg.json]"); err != nil {
			return err
		}
		body := map[string]any{}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "name":
				body["name"] = *name
			case "desc":
				body["description"] = *desc
			}
		})
		if *file != "" {
			cfg, err := readJSONFile(*file)
			if err != nil {
				return err
			}
			body["config"] = cfg
		}
		if len(body) == 0 {
			return usageErr("config edit cần ít nhất một trong --name, --desc, --file")
		}
		raw, err := a.do(http.MethodPut, "/configs/"+pe(pos[0]), body, nil)
		if err != nil {
			return err
		}
		return a.printSaved(raw, "Đã sửa")
	case "rm":
		if err := need(args, 1, "config rm <id>"); err != nil {
			return err
		}
		if _, err := a.do(http.MethodDelete, "/configs/"+pe(args[0]), nil, nil); err != nil {
			return err
		}
		a.done(map[string]any{"deleted": args[0]}, "Đã xóa "+args[0])
		return nil
	case "download":
		fs := newFlags("config download")
		outf := fs.String("o", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "config download <id> [-o file.tput.json]"); err != nil {
			return err
		}
		r, err := a.c.Raw(a.ctx, http.MethodGet, "/configs/"+pe(pos[0])+"/download", "", nil)
		if err != nil {
			return err
		}
		target := *outf
		if target == "" {
			target = filenameFrom(r.Header.Get("Content-Disposition"), pos[0]+".tput.json")
		}
		if target == "-" {
			a.out.Write(r.Body)
			return nil
		}
		if err := os.WriteFile(target, r.Body, 0o644); err != nil {
			return err
		}
		a.done(map[string]any{"id": pos[0], "file": target, "bytes": len(r.Body)}, "Đã ghi "+target)
		return nil
	case "upload":
		fs := newFlags("config upload")
		onc := fs.String("on-conflict", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "config upload file.tput.json [--on-conflict rename|overwrite]"); err != nil {
			return err
		}
		data, err := os.ReadFile(pos[0])
		if err != nil {
			return err
		}
		raw, err := a.c.Upload(a.ctx, filepath.Base(pos[0]), data, *onc)
		if err != nil {
			var ae *apiclient.Error
			if errors.As(err, &ae) && ae.Status == http.StatusConflict && ae.Code == "conflict" && !a.json {
				return fmt.Errorf("%w\nDùng --on-conflict rename (lưu thành tên mới) hoặc --on-conflict overwrite (ghi đè)", err)
			}
			return err
		}
		return a.printSaved(raw, "Đã tải lên")
	case "from-result":
		fs := newFlags("config from-result")
		name := fs.String("name", "", "")
		desc := fs.String("desc", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "config from-result <test_id> --name <tên>"); err != nil {
			return err
		}
		if *name == "" {
			return usageErr("config from-result cần --name")
		}
		var res struct {
			Test struct {
				Config json.RawMessage `json:"config"`
			} `json:"test"`
		}
		if _, err := a.do(http.MethodGet, "/tests/"+pe(pos[0])+"/result.json", nil, &res); err != nil {
			return err
		}
		if len(res.Test.Config) == 0 {
			return fmt.Errorf("kết quả %s không có test.config", pos[0])
		}
		d := *desc
		if d == "" {
			d = "Lưu từ kết quả " + pos[0]
		}
		raw, err := a.do(http.MethodPost, "/configs", map[string]any{"name": *name, "description": d, "config": res.Test.Config}, nil)
		if err != nil {
			return err
		}
		return a.printSaved(raw, "Đã lưu")
	}
	return usageErr("config %s: không có lệnh con này", sub)
}

// done in kết quả của lệnh không có thân trả về.
func (a *app) done(v any, text string) {
	if a.json {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Fprintln(a.out, string(b))
		return
	}
	fmt.Fprintln(a.out, text)
}

func filenameFrom(cd, def string) string {
	for _, part := range strings.Split(cd, ";") {
		part = strings.TrimSpace(part)
		if v, ok := strings.CutPrefix(part, "filename*=UTF-8''"); ok {
			if s, err := url.PathUnescape(v); err == nil {
				return filepath.Base(s)
			}
		}
	}
	for _, part := range strings.Split(cd, ";") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(part), "filename="); ok {
			return filepath.Base(strings.Trim(v, `"`))
		}
	}
	return def
}

// ---------- test ----------

type testInfo struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Mode       string  `json:"mode"`
	Status     string  `json:"status"`
	StartedAt  string  `json:"started_at"`
	FinishedAt string  `json:"finished_at"`
	EstimateS  float64 `json:"estimate_s"`
}

func (a *app) test(args []string) error {
	if len(args) == 0 {
		return usageErr("test validate|run|list|show|abort|rm|ack|get")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "validate":
		if err := need(args, 1, "test validate cfg.json"); err != nil {
			return err
		}
		cfg, err := readJSONFile(args[0])
		if err != nil {
			return err
		}
		var v struct {
			Valid     bool                   `json:"valid"`
			Errors    []apiclient.FieldError `json:"errors"`
			Warnings  []string               `json:"warnings"`
			EstimateS float64                `json:"estimate_s"`
		}
		raw, err := a.do(http.MethodPost, "/tests/validate", cfg, &v)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			if v.Valid {
				fmt.Fprintf(a.out, "Hợp lệ. Ước lượng tối đa %s.\n", dur(v.EstimateS))
			} else {
				fmt.Fprintln(a.out, "Không hợp lệ:")
				for _, e := range v.Errors {
					fmt.Fprintf(a.out, "  %s: %s\n", e.Path, e.Message)
				}
			}
			for _, w := range v.Warnings {
				fmt.Fprintln(a.out, "Cảnh báo:", w)
			}
		})
		if !v.Valid {
			return exitCode(1)
		}
		return nil
	case "run":
		fs := newFlags("test run")
		cid := fs.String("config", "", "")
		follow := fs.Bool("follow", false, "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		var body any
		switch {
		case *cid != "" && len(pos) == 0:
			body = map[string]string{"config_id": *cid}
		case *cid == "" && len(pos) == 1:
			cfg, err := readJSONFile(pos[0])
			if err != nil {
				return err
			}
			body = cfg
		default:
			return usageErr("test run cfg.json | test run --config <id> [--follow]")
		}
		var since uint64
		if *follow {
			var st struct {
				Last uint64 `json:"last_event_seq"`
			}
			if _, err := a.do(http.MethodGet, "/status", nil, &st); err != nil {
				return err
			}
			since = st.Last
		}
		var ti testInfo
		raw, err := a.do(http.MethodPost, "/tests", body, &ti)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			fmt.Fprintf(a.out, "Bắt đầu bài đo %s (%s), ước lượng tối đa %s.\n", ti.ID, ti.Mode, dur(ti.EstimateS))
		})
		if !*follow {
			return nil
		}
		return a.follow(ti.ID, since)
	case "list":
		if len(args) != 0 {
			return usageErr("test list không nhận tham số")
		}
		var r struct {
			Tests []testInfo `json:"tests"`
		}
		raw, err := a.do(http.MethodGet, "/tests", nil, &r)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			rows := [][]string{}
			for _, t := range r.Tests {
				rows = append(rows, []string{t.ID, t.Name, t.Mode, t.Status, t.StartedAt, t.FinishedAt})
			}
			a.table("ID\tTÊN\tMODE\tTRẠNG THÁI\tBẮT ĐẦU\tKẾT THÚC", rows)
		})
		return nil
	case "show":
		id := "current"
		if len(args) == 1 {
			id = args[0]
		} else if len(args) > 1 {
			return usageErr("test show [<id>]")
		}
		raw, err := a.do(http.MethodGet, "/tests/"+pe(id), nil, nil)
		if err != nil {
			return err
		}
		a.printJSON(raw)
		return nil
	case "abort":
		if len(args) != 0 {
			return usageErr("test abort không nhận tham số")
		}
		raw, err := a.do(http.MethodDelete, "/tests/current", nil, nil)
		if err != nil {
			return err
		}
		a.show(raw, func() { fmt.Fprintln(a.out, "Đang dừng bài đo.") })
		return nil
	case "rm":
		if err := need(args, 1, "test rm <id>"); err != nil {
			return err
		}
		r, err := a.c.Raw(a.ctx, http.MethodDelete, "/tests/"+pe(args[0]), "", nil)
		if err != nil {
			return err
		}
		if r.Status == http.StatusAccepted {
			a.done(map[string]any{"id": args[0], "action": "aborting"}, "Bài đang chạy: đang dừng "+args[0])
		} else {
			a.done(map[string]any{"deleted": args[0]}, "Đã xóa "+args[0])
		}
		return nil
	case "ack":
		if err := need(args, 1, "test ack reset_done|skip"); err != nil {
			return err
		}
		if args[0] != "reset_done" && args[0] != "skip" {
			return usageErr("test ack reset_done|skip")
		}
		return a.simple(http.MethodPost, "/tests/current/operator", map[string]string{"ack": args[0]}, nil)
	case "get":
		fs := newFlags("test get")
		jf := fs.String("json", "", "")
		cf := fs.String("csv", "", "")
		sf := fs.String("summary", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "test get <id> [--json r.json] [--csv r.csv] [--summary s.csv]"); err != nil {
			return err
		}
		if *jf == "" && *cf == "" && *sf == "" {
			*jf = pos[0] + "-result.json"
		}
		written := map[string]string{}
		for _, x := range []struct{ name, dst string }{{"result.json", *jf}, {"result.csv", *cf}, {"summary.csv", *sf}} {
			if x.dst == "" {
				continue
			}
			r, err := a.c.Raw(a.ctx, http.MethodGet, "/tests/"+pe(pos[0])+"/"+x.name, "", nil)
			if err != nil {
				return err
			}
			if err := os.WriteFile(x.dst, r.Body, 0o644); err != nil {
				return err
			}
			written[x.name] = x.dst
		}
		keys := make([]string, 0, len(written))
		for k := range written {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var lines []string
		for _, k := range keys {
			lines = append(lines, k+" → "+written[k])
		}
		a.done(map[string]any{"id": pos[0], "files": written}, strings.Join(lines, "\n"))
		return nil
	}
	return usageErr("test %s: không có lệnh con này", sub)
}

func dur(s float64) string {
	if s <= 0 {
		return "?"
	}
	return (time.Duration(s) * time.Second).String()
}

// follow in sự kiện của bài id từ seq since cho tới test_done; mã thoát 3 nếu bài không completed.
func (a *app) follow(id string, since uint64) error {
	final := ""
	err := a.c.Events(a.ctx, since, func(ev apiclient.Event) bool {
		a.printEvent(ev)
		if ev.Type == "operator_action" && !a.json {
			fmt.Fprintln(a.out, "  → Reset DUT rồi chạy: tputctl test ack reset_done   (hoặc: tputctl test ack skip)")
		}
		if ev.Type == "test_done" {
			var d struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			}
			_ = json.Unmarshal(ev.Data, &d)
			if d.ID == "" || d.ID == id {
				final = d.Status
				return false
			}
		}
		return true
	})
	if err != nil && !errors.Is(err, context.Canceled) {
		return err
	}
	if final != "completed" {
		if final == "" {
			return exitCode(130)
		}
		return exitCode(3)
	}
	return nil
}

func (a *app) printEvent(ev apiclient.Event) {
	if a.json {
		b, _ := json.Marshal(ev)
		fmt.Fprintln(a.out, string(b))
		return
	}
	fmt.Fprintf(a.out, "%6d %s %-16s %s\n", ev.Seq, ev.T, ev.Type, string(ev.Data))
}

// ---------- calibrate, events ----------

func (a *app) calibrate(args []string) error {
	fs := newFlags("calibrate")
	sizes := fs.String("sizes", "", "")
	showOnly := fs.Bool("show", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usageErr("calibrate [--sizes 64,512,1500] [--show]")
	}
	if *showOnly {
		return a.simple(http.MethodGet, "/calibration", nil, nil)
	}
	body := map[string]any{}
	if *sizes != "" {
		var list []int
		for _, s := range strings.Split(*sizes, ",") {
			n, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil {
				return usageErr("--sizes: %q không phải số", s)
			}
			list = append(list, n)
		}
		body["ip_sizes"] = list
	}
	return a.simple(http.MethodPost, "/calibration", body, nil)
}

func (a *app) events(args []string) error {
	fs := newFlags("events")
	follow := fs.Bool("follow", false, "")
	since := fs.Uint64("since", 0, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 0 {
		return usageErr("events [--follow] [--since n]")
	}
	if *follow {
		err := a.c.Events(a.ctx, *since, func(ev apiclient.Event) bool { a.printEvent(ev); return true })
		if errors.Is(err, context.Canceled) {
			return nil
		}
		return err
	}
	var page struct {
		Events    []apiclient.Event `json:"events"`
		Truncated bool              `json:"truncated"`
	}
	raw, err := a.do(http.MethodGet, fmt.Sprintf("/events?since=%d", *since), nil, &page)
	if err != nil {
		return err
	}
	a.show(raw, func() {
		if page.Truncated {
			fmt.Fprintln(a.out, "(một số sự kiện cũ đã rơi khỏi vòng đệm)")
		}
		for _, ev := range page.Events {
			a.printEvent(ev)
		}
	})
	return nil
}

// ---------- user, token ----------

func (a *app) readPassword(fromStdin bool) (string, bool, error) {
	if !fromStdin {
		return "", false, nil
	}
	b, err := io.ReadAll(io.LimitReader(a.stdin, 4096))
	if err != nil {
		return "", false, err
	}
	pw := strings.TrimRight(string(b), "\r\n")
	if pw == "" {
		return "", false, usageErr("mật khẩu từ stdin rỗng")
	}
	return pw, true, nil
}

func randomPassword() string {
	f, err := os.Open("/dev/urandom")
	if err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	defer f.Close()
	b := make([]byte, 12)
	io.ReadFull(f, b)
	const al = "abcdefghijkmnpqrstuvwxyz23456789"
	out := make([]byte, len(b))
	for i, x := range b {
		out[i] = al[int(x)%len(al)]
	}
	return string(out)
}

func (a *app) user(args []string) error {
	if len(args) == 0 {
		return usageErr("user list|add|passwd|role|rm")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "list":
		var r struct {
			Users []struct {
				Name       string `json:"name"`
				Role       string `json:"role"`
				MustChange bool   `json:"must_change_password"`
			} `json:"users"`
		}
		if len(args) != 0 {
			return usageErr("user list không nhận tham số")
		}
		raw, err := a.do(http.MethodGet, "/users", nil, &r)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			rows := [][]string{}
			for _, u := range r.Users {
				mc := ""
				if u.MustChange {
					mc = "phải đổi mật khẩu"
				}
				rows = append(rows, []string{u.Name, u.Role, mc})
			}
			a.table("TÊN\tVAI TRÒ\t", rows)
		})
		return nil
	case "add", "passwd":
		fs := newFlags("user " + sub)
		role := fs.String("role", "", "")
		stdin := fs.Bool("password-stdin", false, "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if err := need(pos, 1, "user "+sub+" <tên>"); err != nil {
			return err
		}
		if sub == "add" && *role == "" {
			return usageErr("user add cần --role viewer|operator|admin")
		}
		if sub == "passwd" && *role != "" {
			return usageErr("đổi vai trò bằng: user role <tên> <vai trò>")
		}
		pw, given, err := a.readPassword(*stdin)
		if err != nil {
			return err
		}
		if !given {
			pw = randomPassword()
		}
		body := map[string]any{"password": pw}
		if *role != "" {
			body["role"] = *role
		}
		raw, err := a.do(http.MethodPut, "/users/"+pe(pos[0]), body, nil)
		if err != nil {
			return err
		}
		if a.json {
			var v map[string]any
			_ = json.Unmarshal(raw, &v)
			if !given {
				v["initial_password"] = pw
			}
			b, _ := json.MarshalIndent(v, "", "  ")
			fmt.Fprintln(a.out, string(b))
			return nil
		}
		fmt.Fprintf(a.out, "Đã đặt mật khẩu cho %s (phải đổi ở lần đăng nhập đầu).\n", pos[0])
		if !given {
			fmt.Fprintf(a.out, "Mật khẩu tạm: %s\n", pw)
		}
		return nil
	case "role":
		if err := need(args, 2, "user role <tên> viewer|operator|admin"); err != nil {
			return err
		}
		return a.simple(http.MethodPut, "/users/"+pe(args[0]), map[string]string{"role": args[1]}, nil)
	case "rm":
		if err := need(args, 1, "user rm <tên>"); err != nil {
			return err
		}
		if _, err := a.do(http.MethodDelete, "/users/"+pe(args[0]), nil, nil); err != nil {
			return err
		}
		a.done(map[string]any{"deleted": args[0]}, "Đã xóa tài khoản "+args[0])
		return nil
	}
	return usageErr("user %s: không có lệnh con này", sub)
}

func (a *app) token(args []string) error {
	if len(args) == 0 {
		return usageErr("token list|create|rm")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "list":
		return a.simple(http.MethodGet, "/tokens", nil, args)
	case "create":
		fs := newFlags("token create")
		name := fs.String("name", "", "")
		role := fs.String("role", "", "")
		pos, err := parse(fs, args)
		if err != nil {
			return err
		}
		if len(pos) != 0 || *role == "" {
			return usageErr("token create --name <tên> --role viewer|operator|admin")
		}
		var r struct {
			Token string `json:"token"`
		}
		raw, err := a.do(http.MethodPost, "/tokens", map[string]string{"name": *name, "role": *role}, &r)
		if err != nil {
			return err
		}
		a.show(raw, func() {
			fmt.Fprintln(a.out, r.Token)
			fmt.Fprintln(a.errw, "Lưu token này ngay; máy đo không hiển thị lại. Dùng: tputctl --addr https://<máy> --token <token> ...")
		})
		return nil
	case "rm":
		if err := need(args, 1, "token rm <id>"); err != nil {
			return err
		}
		if _, err := a.do(http.MethodDelete, "/tokens/"+pe(args[0]), nil, nil); err != nil {
			return err
		}
		a.done(map[string]any{"revoked": args[0]}, "Đã thu hồi token "+args[0])
		return nil
	}
	return usageErr("token %s: không có lệnh con này", sub)
}

// ---------- system, debug ----------

func (a *app) system(args []string) error {
	if len(args) == 0 {
		return usageErr("system network|tls")
	}
	sub, args := args[0], args[1:]
	switch sub {
	case "network":
		if len(args) == 0 || args[0] == "show" {
			return a.simple(http.MethodGet, "/system/network", nil, nil)
		}
		if args[0] != "set" {
			return usageErr("system network [show] | system network set ...")
		}
		var cur map[string]any
		if _, err := a.do(http.MethodGet, "/system/network", nil, &cur); err != nil {
			return err
		}
		fs := newFlags("system network set")
		addr := fs.String("address", "", "")
		gw := fs.String("gateway", "", "")
		dhcp := fs.Bool("dhcp", false, "")
		hs := fs.Int("https-port", 0, "")
		hp := fs.Int("http-port", 0, "")
		httpOn := fs.String("http", "", "")
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if len(pos) != 0 {
			return usageErr("system network set: thừa tham số")
		}
		fs.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "address":
				cur["address"] = *addr
				cur["dhcp"] = false
			case "gateway":
				cur["gateway"] = *gw
			case "dhcp":
				cur["dhcp"] = *dhcp
			case "https-port":
				cur["https_port"] = *hs
			case "http-port":
				cur["http_port"] = *hp
			case "http":
				cur["http_enabled"] = *httpOn == "on"
			}
		})
		if *httpOn != "" && *httpOn != "on" && *httpOn != "off" {
			return usageErr("--http on|off")
		}
		return a.simple(http.MethodPut, "/system/network", cur, nil)
	case "tls":
		if len(args) == 0 || args[0] == "show" {
			return a.simple(http.MethodGet, "/system/tls", nil, nil)
		}
		switch args[0] {
		case "regen":
			return a.simple(http.MethodPut, "/system/tls", map[string]string{}, args[1:])
		case "set":
			fs := newFlags("system tls set")
			cert := fs.String("cert", "", "")
			key := fs.String("key", "", "")
			pos, err := parse(fs, args[1:])
			if err != nil {
				return err
			}
			if len(pos) != 0 || *cert == "" || *key == "" {
				return usageErr("system tls set --cert c.pem --key k.pem")
			}
			cb, err := os.ReadFile(*cert)
			if err != nil {
				return err
			}
			kb, err := os.ReadFile(*key)
			if err != nil {
				return err
			}
			return a.simple(http.MethodPut, "/system/tls", map[string]string{"cert_pem": string(cb), "key_pem": string(kb)}, nil)
		}
		return usageErr("system tls [show] | set --cert --key | regen")
	}
	return usageErr("system %s: không có lệnh con này", sub)
}

func (a *app) debug(args []string) error {
	if len(args) == 0 {
		return usageErr("debug reg read|write <off> [val] | debug counters p1")
	}
	switch args[0] {
	case "reg":
		if len(args) == 3 && args[1] == "read" {
			return a.simple(http.MethodGet, "/debug/reg/"+pe(args[2]), nil, nil)
		}
		if len(args) == 4 && args[1] == "write" {
			return a.simple(http.MethodPut, "/debug/reg/"+pe(args[2]), map[string]string{"value": args[3]}, nil)
		}
		return usageErr("debug reg read <off> | debug reg write <off> <val>")
	case "counters":
		if err := need(args[1:], 1, "debug counters <p1|p2>"); err != nil {
			return err
		}
		if err := checkPort(args[1]); err != nil {
			return err
		}
		return a.simple(http.MethodGet, "/ports/"+args[1]+"/counters", nil, nil)
	}
	return usageErr("debug reg|counters")
}
