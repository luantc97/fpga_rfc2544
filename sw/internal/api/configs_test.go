package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api/apitest"
)

type savedResp struct {
	Config struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Mode    string `json:"mode"`
		Builtin bool   `json:"builtin"`
	} `json:"config"`
	Warnings []string `json:"warnings"`
}

func (c *client) upload(query, filename string, data []byte) resp {
	c.f.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filename)
	fw.Write(data)
	mw.Close()
	rq, _ := http.NewRequest(http.MethodPost, c.f.srv.URL+"/api/v1/configs/upload"+query, &buf)
	rq.Header.Set("Content-Type", mw.FormDataContentType())
	rq.Header.Set("X-Requested-With", "t")
	rs, err := c.hc.Do(rq)
	if err != nil {
		c.f.t.Fatal(err)
	}
	defer rs.Body.Close()
	b, _ := io.ReadAll(rs.Body)
	return resp{status: rs.StatusCode, header: rs.Header, body: b}
}

func canon(t *testing.T, b []byte) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	o, _ := json.Marshal(v)
	return string(o)
}

// AC-25 / REQ-087: lưu, liệt kê, sửa, đổi tên, xóa, mẫu chỉ đọc.
func TestConfigCRUD(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var list struct {
		Configs []struct {
			ID, Name, Mode string
			Builtin        bool
		} `json:"configs"`
	}
	adm.must(200, http.MethodGet, "/configs", nil).json(t, &list)
	modes := map[string]bool{}
	for _, c := range list.Configs {
		if !c.Builtin {
			t.Fatalf("kho mới chỉ có mẫu: %+v", c)
		}
		modes[c.Mode] = true
	}
	for _, m := range []string{"throughput", "latency", "frame_loss", "back_to_back", "recovery", "reset", "burst"} {
		if !modes[m] {
			t.Errorf("thiếu mẫu cho mode %s", m)
		}
	}
	if errs := f.env.Configs.CheckBuiltins(context.Background()); len(errs) > 0 {
		t.Fatalf("mẫu có sẵn không qua bộ kiểm: %+v", errs)
	}

	var sv savedResp
	adm.must(201, http.MethodPost, "/configs", map[string]any{"name": "Lab A", "description": "mô tả", "config": jsonRaw(goodConfig)}).json(t, &sv)
	id := sv.Config.ID
	if sv.Config.Mode != "throughput" || sv.Config.Builtin {
		t.Fatalf("meta: %+v", sv)
	}
	// Trùng tên (không phân biệt hoa thường) → 409 conflict.
	if r := adm.req(http.MethodPost, "/configs", map[string]any{"name": "lab a", "config": jsonRaw(goodConfig)}); r.status != 409 || r.errCode(t) != "conflict" {
		t.Fatalf("trùng tên: %d %s", r.status, r.body)
	}
	// Cấu hình sai: trả mọi lỗi, đường dẫn có tiền tố /config, không lưu.
	r := adm.req(http.MethodPost, "/configs", map[string]any{"name": "", "config": jsonRaw(badConfig)})
	if r.status != 400 || r.errCode(t) != "invalid_config" {
		t.Fatalf("cấu hình sai: %d %s", r.status, r.body)
	}
	paths := map[string]bool{}
	for _, fe := range r.fields(t) {
		paths[fe.Path] = true
	}
	for _, p := range []string{"/name", "/config/mode", "/config/rate/max", "/config/rate/step"} {
		if !paths[p] {
			t.Errorf("thiếu lỗi %s trong %v", p, paths)
		}
	}
	// Tên quá 64 ký tự.
	if r := adm.req(http.MethodPost, "/configs", map[string]any{"name": strings.Repeat("ắ", 65), "config": jsonRaw(goodConfig)}); r.status != 400 {
		t.Fatalf("tên dài: %d", r.status)
	}
	// IPv6 chưa apply next-hop là ràng buộc thiết bị: lưu được, chỉ bị từ chối lúc chạy.
	var sv6 savedResp
	adm.must(201, http.MethodPost, "/configs", map[string]any{"name": "v6", "config": jsonRaw(v6Config)}).json(t, &sv6)
	if r := adm.req(http.MethodPost, "/tests", map[string]string{"config_id": sv6.Config.ID}); r.status != 400 {
		t.Fatalf("chạy v6 chưa apply: %d", r.status)
	}

	got := adm.must(200, http.MethodGet, "/configs/"+id, nil)
	var file map[string]json.RawMessage
	got.json(t, &file)
	if string(file["kind"]) != `"tput_test_config"` || string(file["schema_version"]) != "1" || canon(t, file["config"]) != canon(t, []byte(goodConfig)) {
		t.Fatalf("GET /configs/id: %s", got.body)
	}
	// Sửa: đổi tên + mô tả, rồi nội dung.
	adm.must(200, http.MethodPut, "/configs/"+id, map[string]any{"name": "Lab B"})
	if r := adm.req(http.MethodPut, "/configs/"+id, map[string]any{"name": "v6"}); r.status != 409 {
		t.Fatalf("đổi sang tên đã có: %d", r.status)
	}
	newCfg := strings.Replace(goodConfig, `"trial_s":30`, `"trial_s":60`, 1)
	adm.must(200, http.MethodPut, "/configs/"+id, map[string]any{"config": jsonRaw(newCfg)})
	if r := adm.req(http.MethodPut, "/configs/"+id, map[string]any{"config": jsonRaw(badConfig)}); r.status != 400 {
		t.Fatalf("sửa thành cấu hình sai: %d", r.status)
	}
	adm.must(200, http.MethodGet, "/configs/"+id, nil).json(t, &file)
	if string(file["name"]) != `"Lab B"` || canon(t, file["config"]) != canon(t, []byte(newCfg)) {
		t.Fatalf("sau sửa: %s", toJSON(file))
	}
	// Mẫu chỉ đọc.
	for _, m := range []string{http.MethodPut, http.MethodDelete} {
		if r := adm.req(m, "/configs/builtin-throughput", map[string]any{"name": "x"}); r.status != 403 || r.errCode(t) != "read_only" {
			t.Fatalf("%s mẫu: %d %s", m, r.status, r.body)
		}
	}
	adm.must(200, http.MethodGet, "/configs?q=lab", nil).json(t, &list)
	if len(list.Configs) != 1 || list.Configs[0].Name != "Lab B" {
		t.Fatalf("tìm theo tên: %+v", list)
	}
	adm.must(204, http.MethodDelete, "/configs/"+id, nil)
	adm.must(404, http.MethodGet, "/configs/"+id, nil)
	adm.must(404, http.MethodDelete, "/configs/"+id, nil)

	// Kho bền vững: mở lại thư mục thấy cấu hình v6.
	if _, _, err := f.env.Configs.Get(sv6.Config.ID); err != nil {
		t.Fatal(err)
	}
}

// AC-25: tải về rồi tải lên lại cho ra cấu hình giống hệt; on_conflict; file lỗi bị từ chối và không lưu.
func TestConfigDownloadUploadRoundTrip(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	var sv savedResp
	adm.must(201, http.MethodPost, "/configs", map[string]any{"name": "Bộ đo/RFC 1", "description": "d", "config": jsonRaw(goodConfig)}).json(t, &sv)
	dl := adm.must(200, http.MethodGet, "/configs/"+sv.Config.ID+"/download", nil)
	cd := dl.header.Get("Content-Disposition")
	if !strings.HasPrefix(cd, "attachment;") || !strings.Contains(cd, ".tput.json") || !strings.Contains(cd, "filename*=UTF-8''") {
		t.Fatalf("Content-Disposition: %s", cd)
	}
	file := dl.body

	// Trùng tên → 409; rename → tên mới; overwrite → cùng id.
	if r := adm.upload("", "a.tput.json", file); r.status != 409 || r.errCode(t) != "conflict" {
		t.Fatalf("trùng tên: %d %s", r.status, r.body)
	}
	var up savedResp
	adm.upload("?on_conflict=rename", "a.tput.json", file).json(t, &up)
	if up.Config.Name != "Bộ đo/RFC 1 (2)" || up.Config.ID == sv.Config.ID {
		t.Fatalf("rename: %+v", up)
	}
	var ow savedResp
	r := adm.upload("?on_conflict=overwrite", "a.tput.json", file)
	r.json(t, &ow)
	if r.status != 201 || ow.Config.ID != sv.Config.ID {
		t.Fatalf("overwrite: %d %s", r.status, r.body)
	}
	if r := adm.upload("?on_conflict=nope", "a.tput.json", file); r.status != 400 {
		t.Fatalf("on_conflict lạ: %d", r.status)
	}
	// Tải về lại: byte-giống hệt file đầu (tải lên giữ nguyên mọi trường).
	dl2 := adm.must(200, http.MethodGet, "/configs/"+sv.Config.ID+"/download", nil)
	if !bytes.Equal(dl2.body, file) {
		t.Fatalf("round-trip khác:\n%s\n---\n%s", file, dl2.body)
	}
	dl3 := adm.must(200, http.MethodGet, "/configs/"+up.Config.ID+"/download", nil)
	var a, b map[string]json.RawMessage
	json.Unmarshal(file, &a)
	json.Unmarshal(dl3.body, &b)
	if canon(t, a["config"]) != canon(t, b["config"]) {
		t.Fatal("bản rename có config khác")
	}
	// Chạy được bằng config_id.
	adm.must(201, http.MethodPost, "/tests", map[string]string{"config_id": up.Config.ID})

	// Tải lên ở máy khác (kho khác) cho ra cùng file.
	f2 := newFixture(t, apitest.Options{})
	adm2 := f2.admin()
	var up2 savedResp
	adm2.upload("", "x.tput.json", file).json(t, &up2)
	if d := adm2.must(200, http.MethodGet, "/configs/"+up2.Config.ID+"/download", nil); !bytes.Equal(d.body, file) {
		t.Fatal("máy khác: file khác")
	}

	// Thân JSON thô (không multipart) và cấu hình trần lấy tên từ file.
	bare := strings.Replace(goodConfig, `"name":"t1",`, ``, 1)
	rq := adm.req(http.MethodPost, "/configs/upload?filename=tu-file.tput.json", bare)
	var bs savedResp
	rq.json(t, &bs)
	if rq.status != 201 || bs.Config.Name != "tu-file" {
		t.Fatalf("cấu hình trần: %d %s", rq.status, rq.body)
	}
	rq = adm.req(http.MethodPost, "/configs/upload", goodConfig) // tên lấy từ config.name
	rq.json(t, &bs)
	if rq.status != 201 || bs.Config.Name != "t1" {
		t.Fatalf("cấu hình trần có name: %d %s", rq.status, rq.body)
	}
}

func TestConfigUploadRejects(t *testing.T) {
	f := newFixture(t, apitest.Options{})
	adm := f.admin()
	before := len(f.env.Configs.List())
	wrap := func(over map[string]any) []byte {
		m := map[string]any{"kind": "tput_test_config", "schema_version": 1, "name": "x", "description": "",
			"created_at": "2026-12-04T10:00:00+07:00", "updated_at": "2026-12-04T10:05:00+07:00",
			"created_by": map[string]string{"variant": "10g", "sw_version": "1.0.0"}, "config": jsonRaw(goodConfig)}
		for k, v := range over {
			if v == nil {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		b, _ := json.Marshal(m)
		return b
	}
	cases := []struct {
		name   string
		data   []byte
		status int
		path   string
	}{
		{"schema mới hơn", wrap(map[string]any{"schema_version": 2}), 400, "/schema_version"},
		{"schema 0", wrap(map[string]any{"schema_version": 0}), 400, "/schema_version"},
		{"schema chuỗi", wrap(map[string]any{"schema_version": "1"}), 400, "/schema_version"},
		{"kind sai", wrap(map[string]any{"kind": "other"}), 400, "/kind"},
		{"thiếu name", wrap(map[string]any{"name": nil}), 400, "/name"},
		{"thiếu config", wrap(map[string]any{"config": nil}), 400, "/config"},
		{"trường lạ", wrap(map[string]any{"extra": 1}), 400, "/extra"},
		{"ngày sai", wrap(map[string]any{"created_at": "hôm qua"}), 400, "/created_at"},
		{"config sai", wrap(map[string]any{"config": jsonRaw(badConfig)}), 400, "/config/mode"},
		{"config không phải object", wrap(map[string]any{"config": []int{1}}), 400, "/config"},
		{"không phải JSON", []byte("{nope"), 400, ""},
		{"JSON thừa", append(wrap(nil), []byte(" {}")...), 400, ""},
		{"mảng", []byte("[1,2]"), 400, ""},
		{"quá lớn", append(wrap(nil), bytes.Repeat([]byte(" "), 256*1024)...), 413, ""},
		{"không UTF-8", []byte{'{', '"', 0xff, '"', ':', '1', '}'}, 400, ""},
	}
	for _, c := range cases {
		r := adm.upload("", "f.tput.json", c.data)
		if r.status != c.status {
			t.Errorf("%s: mã %d, muốn %d: %s", c.name, r.status, c.status, r.body)
			continue
		}
		if c.path != "" {
			found := false
			for _, fe := range r.fields(t) {
				if fe.Path == c.path {
					found = true
				}
			}
			if !found {
				t.Errorf("%s: thiếu lỗi tại %s: %s", c.name, c.path, r.body)
			}
		}
	}
	// Mọi lỗi cùng lúc.
	r := adm.upload("", "f.tput.json", wrap(map[string]any{"name": "", "extra": 1, "created_at": "x"}))
	if n := len(r.fields(t)); n < 3 {
		t.Errorf("phải trả mọi lỗi, nhận %d: %s", n, r.body)
	}
	if after := len(f.env.Configs.List()); after != before {
		t.Fatalf("file lỗi đã được lưu: %d → %d", before, after)
	}
	// Bản khác: lưu được nhưng có cảnh báo.
	var sv savedResp
	adm.upload("", "f.tput.json", wrap(map[string]any{"name": "tu-40g", "created_by": map[string]string{"variant": "40g", "sw_version": "1.0.0"}})).json(t, &sv)
	if len(sv.Warnings) == 0 || !strings.Contains(sv.Warnings[0], "40g") {
		t.Fatalf("thiếu cảnh báo khác bản: %+v", sv)
	}
	// Ghi đè mẫu có sẵn bị cấm.
	if r := adm.upload("?on_conflict=overwrite", "f.tput.json", wrap(map[string]any{"name": "Mẫu RFC 2544 — throughput"})); r.status != 403 {
		t.Fatalf("ghi đè mẫu: %d", r.status)
	}
}
