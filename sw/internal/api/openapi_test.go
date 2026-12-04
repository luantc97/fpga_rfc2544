package api_test

import (
	"bufio"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/luantc97/fpga_rfc2544/sw/internal/api"
)

// openapiOps đọc "METHOD /path" từ schema/openapi.yaml bằng cách dò dòng (file do A7 viết với thụt lề cố định:
// path ở 2 khoảng trắng, method ở 4), không cần thư viện YAML.
func openapiOps(t *testing.T) []string {
	t.Helper()
	f, err := os.Open("../../../schema/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	pathRe := regexp.MustCompile(`^  (/[^:]*):\s*$`)
	opRe := regexp.MustCompile(`^    (get|put|post|delete|patch):\s*$`)
	var cur string
	inPaths := false
	var ops []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := sc.Text()
		if l == "paths:" {
			inPaths = true
			continue
		}
		if inPaths && len(l) > 0 && l[0] != ' ' && l[0] != '#' {
			break
		}
		if m := pathRe.FindStringSubmatch(l); m != nil {
			cur = m[1]
			continue
		}
		if m := opRe.FindStringSubmatch(l); m != nil && cur != "" {
			ops = append(ops, strings.ToUpper(m[1])+" "+cur)
		}
	}
	sort.Strings(ops)
	return ops
}

// Mọi route server đăng ký có trong OpenAPI và ngược lại (C4: bản máy đọc được khớp cài đặt).
func TestOpenAPIMatchesRoutes(t *testing.T) {
	spec := openapiOps(t)
	routes := api.Routes()
	norm := regexp.MustCompile(`\{[a-z]+\}`)
	key := func(s string) string { return norm.ReplaceAllString(s, "{}") }
	have := map[string]bool{}
	for _, r := range routes {
		have[key(r)] = true
	}
	want := map[string]bool{}
	for _, s := range spec {
		want[key(s)] = true
	}
	for k := range have {
		if !want[k] {
			t.Errorf("route %s thiếu trong schema/openapi.yaml", k)
		}
	}
	for k := range want {
		if !have[k] {
			t.Errorf("openapi.yaml có %s nhưng server không có", k)
		}
	}
	if len(spec) < 40 {
		t.Fatalf("dò được quá ít thao tác (%d): kiểm lại định dạng file", len(spec))
	}
}

// Mọi endpoint của bảng 06 §4 đều có route (gồm cả /ws và /events).
func TestDoc06EndpointsImplemented(t *testing.T) {
	doc := []string{
		"POST /auth/login", "POST /auth/logout", "PUT /auth/password", "GET /status", "GET /ports", "PUT /ports/{p}",
		"PUT /ports/{p}/speed", "POST /ports/{p}/resolve", "POST /ports/{p}/apply", "POST /ports/{p}/ping",
		"GET /ports/{p}/neighbors", "GET /ports/{p}/counters", "GET /configs", "POST /configs", "GET /configs/{id}",
		"PUT /configs/{id}", "DELETE /configs/{id}", "GET /configs/{id}/download", "POST /configs/upload",
		"POST /tests/validate", "POST /tests", "GET /tests", "GET /tests/{id}", "GET /tests/{id}/{file}",
		"DELETE /tests/{id}", "POST /tests/current/operator", "GET /calibration", "POST /calibration", "POST /selftest",
		"GET /events", "GET /ws", "GET /users", "GET /users/{name}", "PUT /users/{name}", "GET /system/network",
		"PUT /system/network", "GET /debug/reg/{offset}", "PUT /debug/reg/{offset}",
	}
	have := map[string]bool{}
	for _, r := range api.Routes() {
		have[r] = true
	}
	for _, d := range doc {
		if !have[d] {
			t.Errorf("thiếu endpoint %s của 06 §4", d)
		}
	}
}
