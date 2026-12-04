# A7 — REST API + WebSocket (C4), kho cấu hình, CLI

Hợp đồng: C4 (`docs/06_RESULT_API.md` §4–5, §7; bản máy đọc `schema/openapi.yaml`); bổ sung v1.1 (đã duyệt) ở
`docs/adr/ADR-015-c4-bo-sung.md` (Q-17).

## Gói

| Gói | Nội dung |
|---|---|
| `sw/internal/api` | Server: route, quyền, CSRF, lỗi, mọi handler `06` §4, WebSocket `/ws`, HTTPS (`TLSManager`), nghe đúng địa chỉ (`ListenAddrs`, `ListenUnix`), `FileNetwork` |
| `sw/internal/api/backend.go` | Interface phía API: `Engine`, `Device`, `Network`, lỗi chuẩn (Q-18) |
| `sw/internal/api/auth` | Tài khoản (bcrypt cost 10), token API, phiên cookie 8 h, khóa 5 lần/5 phút, nhật ký kiểm toán JSONL |
| `sw/internal/api/events` | Vòng đệm sự kiện ≥ 4096 có `seq`, thuê bao WebSocket |
| `sw/internal/api/ws` | WebSocket RFC 6455 tối thiểu, chỉ thư viện chuẩn (Q-20) |
| `sw/internal/api/apitest` | Engine + thiết bị GIẢ để test và chạy thử web |
| `sw/internal/configstore` | Cấu hình đã lưu `06` §4.1: lưu/sửa/xóa/tải về/tải lên, 7 mẫu chỉ đọc |
| `sw/internal/webui` | Nhúng `web/` bằng `go:embed` qua `go generate` (Q-19) |
| `sw/internal/apiclient` | Client Go (socket Unix hoặc HTTPS + token), WebSocket tự nối lại và lấy bù theo `seq` |
| `sw/cmd/tputctl` | CLI `06` §6.1, mọi lệnh có `--output json` |
| `sw/cmd/tput-apimock` | API thật trên backend giả, cho A8 phát triển web khi chưa có `tputd -sim` |

## Nối vào daemon (A5, `cmd/tputd`)

```go
hub := events.NewHub(0)                                   // engine và daemon gọi hub.Publish(type, data)
users, initialPW, _ := auth.Open("/etc/tputd/users.json", 0)
if initialPW != "" { fmt.Println("admin / " + initialPW) } // SEC-03: in lên console lần đầu
cs, _ := configstore.Open("/var/lib/tputd/configs",
        configstore.CreatedBy{Variant: "10g", SWVersion: version}, api.ConfigValidator(engineAdapter))
tm, _ := api.LoadOrCreateTLS("/etc/tputd/tls.crt", "/etc/tputd/tls.key", hostsOfEth0)
audit, f, _ := auth.OpenAuditFile("/var/log/tputd/audit.log")
srv, _ := api.New(api.Config{Engine: engineAdapter, Device: deviceAdapter,
        Network: &api.FileNetwork{Path: "/etc/tputd/network.json"}, Configs: cs, Hub: hub,
        Users: users, Audit: audit, TLS: tm, Debug: *debugFlag})

addrs, _ := api.ListenAddrs("eth0", net.HTTPSPort)  // SEC-08: eth0 + 127.0.0.1, không wildcard
// HTTPS: &http.Server{Handler: srv.Handler(), TLSConfig: tm.TLSConfig()} trên mọi addrs (api.ServeAll(..., true))
// HTTP (nếu http_enabled): api.RedirectHandler(net.HTTPSPort) trên eth0:80 và 127.0.0.1:80
// CLI tại chỗ: l, _ := api.ListenUnix("/run/tputd.sock", 0); http.Server{Handler: srv.LocalHandler()}
```

Adapter: engine thật → `api.Engine`, `device`/`slowpath` → `api.Device`. Lỗi trả về bọc `api.ErrBusy`,
`api.ErrNotFound`, `api.ErrLinkDown`, `api.ErrHW` (dùng `%w`) hoặc `*api.ValidationError{Fields: [{Path: "/ipv4", ...}]}`
để API chọn đúng mã HTTP.

## Bảo mật `06` §7 — test nào kiểm gì

| ID | Cài đặt | Test |
|---|---|---|
| SEC-01 | `TLSManager`: tự ký ECDSA P-256, đổi nóng, `PUT /system/tls`; `RedirectHandler` | `TestHTTPSAndRedirect`, `TestSystemAndDebug` |
| SEC-02 | 3 vai trò, quyền tối thiểu mỗi route (`x-role` trong OpenAPI) | `TestRoles`, `TestTokens` |
| SEC-03 | `admin` mật khẩu ngẫu nhiên, `must_change_password`, mọi route khác trả 403 | `TestLoginMustChangeAndCookie` |
| SEC-04 | bcrypt cost 10, file 0600, không ghi mật khẩu/token vào log | `TestPasswordStorageAndReset`, `TestAuditNoSecrets` |
| SEC-05 | Cookie `HttpOnly; Secure; SameSite=Strict`, hết hạn 8 h không hoạt động, `X-Requested-With` | `TestLoginMustChangeAndCookie`, `TestSessionIdleExpiry`, `TestCSRFHeader` |
| SEC-06 | Khóa 5 phút sau 5 lần sai liên tiếp từ một địa chỉ | `TestLoginLockout` |
| SEC-07 | Token `tput_<id>_<bí mật>` (lưu SHA-256), socket Unix 0600 + kiểm UID bên kia (SO_PEERCRED) | `TestTokens`, `TestUnixSocket` |
| SEC-08 | `ListenAddrs` chỉ trả eth0 + 127.0.0.1 | `TestListenAddrs` (quét cổng từ p1/p2 thì chờ board, AC-20) |
| SEC-09 | Kiểm toán: login ok/fail, logout, đổi mật khẩu, tài khoản, token, cổng, bài đo, cấu hình, mạng, TLS | `TestAuditNoSecrets`, `TestLoginMustChangeAndCookie` |
| SEC-10 | `/debug/*` 404 khi không `--debug`, chỉ admin | `TestSystemAndDebug` |
| SEC-11 | `auth.Store.ResetAdmin`; lệnh console thuộc `cmd/tputd` (Q-22) | `TestPasswordStorageAndReset` |

Thêm: header `Content-Security-Policy`, `X-Frame-Options: DENY`, `nosniff`, `Cache-Control: no-store` cho API
(`TestWebAndHeaders`); Origin của WebSocket phải cùng host.

## Chạy test

```
cd sw
go test ./internal/api/... ./internal/configstore/... ./internal/apiclient/... ./internal/webui/... ./cmd/tputctl/...
go test -race ./internal/api/... ./cmd/tputctl/...     # chậm hơn do bcrypt
```

`TestOpenAPIMatchesRoutes` đối chiếu `schema/openapi.yaml` với các route server đăng ký (hai chiều);
`TestDoc06EndpointsImplemented` kiểm mọi dòng của bảng `06` §4 có route.

## Chạy thử cho web

```
cd sw && go run ./cmd/tput-apimock -plain -listen 127.0.0.1:8080 -admin-password adminadmin -webdir ../web
go run ./cmd/tputctl --socket <thư mục in ra>/tputd.sock test run --config builtin-throughput --follow
```
