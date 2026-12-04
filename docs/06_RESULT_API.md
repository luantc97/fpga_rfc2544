# 06 — Kết quả, API, CLI, web, bảo mật (hợp đồng C4, C5)

Phiên bản hợp đồng: **C4 v1.1** (REST + WebSocket, §4–5; v1.1 theo ADR-015), **C5 v1.0** (kết quả và cấu hình, §1–3).
Bản máy đọc được: `schema/openapi.yaml`, `schema/test_config.schema.json`, `schema/saved_config.schema.json`,
`schema/result.schema.json`
(JSON Schema 2020-12, `$id` là URI tuyệt đối, ví dụ `https://tput.local/schema/result.schema.json`). Tạo ở Phase 1,
phải khớp file này.

## 1. Nguyên tắc kết quả

- JSON là định dạng chuẩn và đầy đủ; CSV là bản phẳng sinh từ JSON.
- Kết quả **tự mô tả**: có cấu hình bài đo, cấu hình cổng (gồm mode, tốc độ dây), hiệu chuẩn, phiên bản phần cứng/
  phần mềm, bản (10G/40G), để vẽ lại hay so sánh mà không cần thiết bị.
- Lưu **số đếm thô** cùng giá trị suy ra; từ `trials` tính lại được mọi kết luận.
- Đơn vị nằm trong tên trường.

## 2. JSON

Cấu trúc (giá trị minh họa):

```json
{
  "schema_version": 1,
  "test": {
    "id": "20261204-101500-a1b2", "name": "DUT-L3", "status": "completed",
    "started_at": "2026-12-04T10:15:00+07:00", "finished_at": "2026-12-04T11:02:10+07:00",
    "config": { "...": "chép nguyên cấu hình bài đo" },
    "fixed": { "learning_s": 1, "learning_pps": 1000, "drain_s": 2 },
    "estimate_s": 3150
  },
  "device": {
    "variant": "10g", "hw_version": "1.0.0", "build_id": 1796000000, "sw_version": "1.0.0",
    "tb_freq_hz": 156250000, "datapath_bytes": 8
  },
  "ports": {
    "p1": { "mac": "02:00:00:00:00:01", "ipv4": "10.0.1.10/24", "gw4": "10.0.1.1",
            "next_hop_mac": "aa:bb:cc:00:00:01", "next_hop_source": "resolved",
            "link": "up", "speed": "10g", "speed_source": "eeprom", "line_rate_mbps": 10000,
            "port_clk_hz": 156250000, "tx_clk_meas_hz": 156250102, "module": { "present": true, "vendor": "...", "part": "..." } },
    "p2": { "...": "..." }
  },
  "calibration": { "build_id": 1796000000, "valid": true, "speed": "10g",
                   "latency_offset_ns": { "p1_to_p2": { "64": 812.8 }, "p2_to_p1": { "64": 806.4 } } },
  "results": [
    {
      "ip_size": 494, "frame_size": 512, "broadcast": false,
      "theory": { "max_pps": 2349624, "max_ip_mbps": 9285.7, "mac_limited": false },
      "directions": {
        "p1_to_p2": {
          "verdict": { "status": "ok", "flags": [], "max_pass_pct": 64.0, "l1_mbps": 6400.0,
                       "ip_mbps": 5942.9, "fps": 1503759, "latency_ns_at_max": { "min": 1200.0, "avg": 1350.2, "max": 2100.0 } },
          "trials": [
            { "seq_no": 7, "phase": "coarse", "rate_pct": 60.0, "valid": true, "pass": true, "counted": true,
              "trial_id": 7, "duration_s": 30.000001,
              "counters": { "tx_pkts": 0, "rx_pkts": 0, "dup": 0, "payload_err": 0, "late": 0, "late_old": 0,
                            "gap": 0, "stale": 0, "pause_rx": 0, "bcast_tx": 0, "bcast_rx": 0,
                            "gap_events": 0, "loss_last_ts": 0, "iat_max": 0, "iat_max_end_tb": 0, "phase2_tb": 0,
                            "cls": { "frag": 0, "wrong_port": 0, "bad_magic": 0, "ip_opt": 0, "mac_mismatch": 0,
                                     "other": 0, "ctrl": 0, "slow_rx_overflow": 0 } },
              "derived": { "rx_good": 0, "lost": 0, "loss_pct": 0.0, "tx_l1_mbps": 0.0, "rx_l1_mbps": 0.0,
                           "rx_ip_mbps": 0.0, "rx_fps": 0 },
              "latency_ns": { "raw": { "min": 0, "avg": 0, "max": 0 }, "calibrated": { "min": 0, "avg": 0, "max": 0 },
                              "jitter_avg": 0, "jitter_max": 0 },
              "histogram": { "offset_ns": 0, "bin_ns": 51.2, "underflow": 0, "bins": [0], "overflow": 0 },
              "events": [] }
          ]
        }
      },
      "mode_result": { "...": "khối theo mode, §2.1" },
      "events": [ { "t": "...", "type": "icmp_ptb", "detail": "..." } ]
    }
  ],
  "summary": [ { "ip_size": 494, "frame_size": 512, "direction": "p1_to_p2", "broadcast": false, "status": "ok",
                 "max_pass_pct": 64.0, "l1_mbps": 6400.0, "ip_mbps": 5942.9, "fps": 1503759 } ]
}
```

- `trials` ghi **mọi** lần thử chiều đó tham gia, kể cả khi đã chốt (`counted = false`).
- `seq_no` là số thứ tự lần thử trong bài đo; hai chiều của một lần thử cùng `seq_no`.
- `phase` ∈ `probe`, `coarse`, `fine`, `search`, `verify`, `latency`, `frame_loss`, `back_to_back`, `recovery`, `reset`, `burst`.
- `histogram.bins` có đúng 62 phần tử (bin 1…62).
- `test.status` ∈ `running`, `waiting_operator`, `completed`, `aborted`, `error`.

### 2.1 Khối theo mode (`mode_result`, khóa theo chiều; riêng `reset` một khối chung)

| Mode | Nội dung |
|---|---|
| `throughput` | (dùng `verdict`) |
| `latency` | `repeats[]`, `lat_avg_ns`, `definition`, `bit_forwarding_ns`, `store_and_forward_ns`, `rate_pct` |
| `frame_loss` | `points[]` = {`rate_pct`, `loss_pct`} |
| `back_to_back` | `repeats[]`, `avg_frames`, `stdev_frames`, `min_frames`, `max_frames`, `at_max` |
| `recovery` | `repeats[]`, `recovery_ns`, `a_tb`, `b_tb`, `status`, cờ |
| `reset` | mỗi `type`: `reset_ns`, `a_tb`, `b_tb`, `status` (`ok`, `no_recovery`, `reset_not_observed`, `skipped`) |
| `burst` | mỗi cỡ chùm: `min_period_ns`, `min_gap_ns`, `status` (`ok`, `line_rate`, `not_found`) |

## 3. CSV và biểu đồ

### 3.1 `result.csv`

Mỗi dòng một (lần thử, chiều). Header một dòng, phân cách dấu phẩy, số thập phân dấu chấm, UTF-8, không BOM:

```
test_id,variant,speed,ip_version,ip_size,frame_size,broadcast,direction,seq_no,phase,rate_pct,valid,pass,counted,
tx_pkts,rx_pkts,rx_good,lost,loss_pct,dup,late,late_old,payload_err,stale,pause_rx,bcast_tx,bcast_rx,
tx_l1_mbps,rx_l1_mbps,rx_ip_mbps,rx_fps,lat_min_ns,lat_avg_ns,lat_max_ns,lat_cal_min_ns,lat_cal_avg_ns,lat_cal_max_ns,
jit_avg_ns,jit_max_ns,verdict_status,max_pass_pct
```

(Viết trên một dòng thật.)

### 3.2 `summary.csv`

`test_id,variant,speed,ip_version,ip_size,frame_size,broadcast,direction,status,flags,max_pass_pct,l1_mbps,ip_mbps,fps,lat_avg_ns_at_max`

### 3.3 Biểu đồ chuẩn

`tools/plot/plot_result.py result.json -o outdir/` và trang web vẽ cùng 4 biểu đồ:
1. `max_pass_pct` theo kích thước (mỗi chiều một màu); panel thứ hai chung trục x cho Mb/s IP kèm đường line rate
   (không dùng hai trục y trên một hình).
2. `loss_pct` theo `rate_pct`, mỗi kích thước một đường, mỗi chiều một hình.
3. Latency avg (vùng min–max) theo `rate_pct`.
4. Histogram latency của lần thử đạt cao nhất mỗi (kích thước, chiều).

## 4. REST API (C4)

Gốc `/api/v1`, JSON. Lỗi: `{"error": {"code": "...", "message": "...", "fields": [{"path": "...", "message": "..."}]}}`.
Mã lỗi: `invalid_config`, `busy` (409), `not_found`, `link_down`, `unauthorized` (401), `forbidden` (403), `hw_error`;
từ v1.1 (ADR-015): `bad_request` (400), `conflict` (409, trùng tên, admin cuối), `too_large` (413), `locked` (429 +
`Retry-After`), `password_change_required` (403), `read_only` (403, mẫu có sẵn), `internal` (500). Đường dẫn trong
`fields` là JSON Pointer (`/config/rate/start`).

| Method | Path | Quyền | Mô tả |
|---|---|---|---|
| POST | `/auth/login` | — | Đăng nhập, trả cookie phiên (§7) |
| POST | `/auth/logout` | xem | |
| GET | `/auth/me` | xem | Người đang gọi, vai trò, có phải đổi mật khẩu không (v1.1) |
| PUT | `/auth/password` | xem | Đổi mật khẩu của chính mình |
| GET | `/status` | xem | Phiên bản, bản, link, mode, bài đo hiện tại, cảnh báo, `last_event_seq` |
| GET | `/ports` | xem | Cấu hình và trạng thái 2 cổng (gồm mode, module) |
| PUT | `/ports/{p1\|p2}` | vận hành | MAC, IPv4/IPv6, gateway |
| PUT | `/ports/{p}/speed` | vận hành | `{"speed": "auto" \| "10g" \| "1g"}` (bản 10G); 409 nếu đang bận |
| POST | `/ports/{p}/resolve` | vận hành | Resolve next-hop cho `ip_version`; trả MAC, nguồn, tuổi neighbor |
| POST | `/ports/{p}/apply` | vận hành | Ghi MAC next-hop xuống phần cứng (từ resolve hoặc `{"mac": "..."}`) |
| POST | `/ports/{p}/ping` | vận hành | Ping từ netns của cổng |
| GET | `/ports/{p}/neighbors` | xem | Bảng neighbor của netns |
| GET | `/ports/{p}/counters` | xem | Snapshot bộ đếm ngay (chẩn đoán) |
| GET | `/configs` | xem | Danh sách cấu hình đã lưu (id, tên, mô tả, mode, thời gian sửa) |
| POST | `/configs` | vận hành | Lưu cấu hình mới `{name, description, config}`; kiểm hợp lệ trước khi lưu |
| GET | `/configs/{id}` | xem | Một cấu hình đã lưu (dạng file §4.1) |
| PUT | `/configs/{id}` | vận hành | Sửa nội dung, tên, mô tả |
| DELETE | `/configs/{id}` | vận hành | Xóa |
| GET | `/configs/{id}/download` | xem | Tải về file `<tên>.tput.json` (`Content-Disposition: attachment`) |
| POST | `/configs/upload` | vận hành | Tải lên file (multipart hoặc JSON thô); kiểm hợp lệ; trùng tên thì trả 409 trừ khi `?on_conflict=rename\|overwrite` |
| POST | `/tests/validate` | xem | Kiểm cấu hình, trả mọi lỗi và `estimate_s` |
| POST | `/tests` | vận hành | Bắt đầu bài đo từ cấu hình trong thân yêu cầu hoặc `{"config_id": "..."}`; 409 nếu đang bận |
| GET | `/tests` | xem | Danh sách kết quả đã lưu |
| GET | `/tests/{id}` | xem | Trạng thái + kết quả tới hiện tại (`id` = `current`: bài đang chạy) |
| GET | `/tests/{id}/result.json`, `/result.csv`, `/summary.csv` | xem | Tải file |
| DELETE | `/tests/{id}` | vận hành | Đang chạy thì abort (202); xong thì xóa (204) |
| POST | `/tests/current/operator` | vận hành | `{"ack": "reset_done" \| "skip"}` |
| GET/POST | `/calibration` | xem / vận hành | Xem / chạy hiệu chuẩn |
| POST | `/selftest` | vận hành | Selftest (loopback PMA + chèn lỗi) |
| GET | `/events?since=<n>` | xem | Sự kiện gần nhất có số thứ tự (để lấy bù khi mất WebSocket) |
| GET | `/ws` | xem | WebSocket sự kiện |
| GET/PUT | `/users`, `/users/{name}` | quản trị | Quản lý tài khoản |
| DELETE | `/users/{name}` | quản trị | Xóa tài khoản (không xóa được admin cuối) (v1.1) |
| GET/POST | `/tokens` | quản trị | Liệt kê / tạo token API cho CLI từ xa (SEC-07) (v1.1) |
| DELETE | `/tokens/{id}` | quản trị | Thu hồi token (v1.1) |
| GET/PUT | `/system/tls` | quản trị | Xem chứng chỉ; tải chứng chỉ riêng lên hoặc sinh lại tự ký (SEC-01) (v1.1) |
| GET/PUT | `/system/network` | quản trị | Địa chỉ `eth0`, cổng nghe, bật/tắt HTTP |
| GET/PUT | `/debug/reg/{offset}` | quản trị | Chỉ khi daemon chạy `--debug` |

### 4.1 Cấu hình bài đo đã lưu

File tải về / tải lên (theo `schema/saved_config.schema.json`, thuộc C5):

```json
{
  "kind": "tput_test_config",
  "schema_version": 1,
  "name": "rfc2544-full-v4",
  "description": "Bộ RFC 2544 đầy đủ cho router lab",
  "created_at": "2026-12-04T10:00:00+07:00",
  "updated_at": "2026-12-04T10:05:00+07:00",
  "created_by": { "variant": "10g", "sw_version": "1.0.0" },
  "config": { "...": "đúng schema/test_config.schema.json" }
}
```

- Lưu trên thiết bị ở `/var/lib/tputd/configs/<id>.json`; `id` do daemon sinh, `name` duy nhất (≤ 64 ký tự).
- Tải lên nhận cả file dạng trên lẫn một cấu hình bài đo trần (chỉ phần `config`); khi đó `name` lấy từ `config.name`
  hoặc tên file.
- File tải lên luôn được kiểm theo schema và ràng buộc chéo của `05` §1 như khi chạy, trả **mọi** lỗi kèm đường dẫn
  trường; file lỗi không được lưu. Giới hạn kích thước 256 KB.
- `schema_version` cũ hơn được nâng cấp tự động nếu có quy tắc chuyển; mới hơn bản daemon hiểu → từ chối với lỗi rõ.
- Ràng buộc phụ thuộc thiết bị (tốc độ cổng, MAC next-hop đã apply) **không** kiểm lúc lưu/tải lên, chỉ kiểm lúc chạy,
  để file lưu từ bản 10G vẫn mở được trên bản 40G; nếu file tạo trên bản khác (`created_by.variant`) thì trả cảnh báo.
- Từ một kết quả đã có, người dùng lưu lại cấu hình đã dùng (`test.config`) thành cấu hình mới.
- Có sẵn các mẫu chỉ đọc (một cho mỗi mode RFC 2544), liệt kê cùng `/configs` với `builtin: true`.

## 5. WebSocket (C4)

Bản tin: `{"seq": n, "type": "...", "t": "<RFC 3339>", "data": {...}}`. `seq` tăng dần; vòng đệm ≥ 4096 sự kiện;
client kết nối lại thì gọi `GET /events?since=<seq cuối>` (trả `{events, last_seq, truncated}`) hoặc mở lại
`GET /ws?since=<seq cuối>` để lấy bù; nếu sự kiện cần đã rơi khỏi vòng đệm, bản tin WebSocket đầu tiên là
`{"seq": 0, "type": "resync"}` (v1.1).

`type` ∈ `test_started`, `size_started`, `probe_done`, `trial_started`, `trial_progress` (mỗi 1 s: số đếm tạm),
`trial_done`, `size_done`, `test_done`, `link_change`, `speed_change`, `module_change`, `neighbor_change`, `warning`,
`error`, `operator_action`.

## 6. CLI và web

### 6.1 CLI `tputctl`

Chạy trên thiết bị (qua socket Unix của daemon, chỉ root, không cần đăng nhập) hoặc từ PC (`--addr https://<máy>`,
đăng nhập bằng token). Mọi lệnh có `--output json`.

```
tputctl status
tputctl port show | set p1 --ip 10.0.1.10/24 --gw 10.0.1.1 [--ip6 ... --gw6 ...] [--mac ...]
tputctl port speed p1 auto|10g|1g
tputctl port resolve p1 [-6] | apply p1 [-6] [--mac aa:bb:..] | ping p1 <addr> | neigh p1
tputctl config list | show <id> | save cfg.json --name <tên> [--desc ...] | rm <id>
tputctl config download <id> [-o file.tput.json] | upload file.tput.json [--on-conflict rename|overwrite]
tputctl config from-result <test_id> --name <tên>
tputctl test validate cfg.json | run cfg.json|--config <id> [--follow] | list | show [<id>] | abort | rm <id>
tputctl test ack reset_done|skip
tputctl test get <id> --json r.json --csv r.csv --summary s.csv
tputctl calibrate [--sizes 64,512,1500] [--show]
tputctl selftest
tputctl events [--follow]
tputctl user add|passwd|rm <name> [--role viewer|operator|admin]
tputctl debug reg read|write <off> [val] | counters p1
```

### 6.2 Web

- Nhúng trong `tputd` (`go:embed`), chạy không cần Internet: không CDN; JS/CSS đóng gói sẵn. Không thêm thư viện ngoài
  khi chưa có ADR; ưu tiên JS thuần + SVG cho biểu đồ.
- Web là client của §4–5: không có đường điều khiển riêng; không tự tính lại kết luận.
- Tiếng Việt; đơn vị và định nghĩa giống tài liệu.
- Đóng trình duyệt hay nhiều trình duyệt cùng mở không ảnh hưởng bài đo đang chạy.

| Màn hình | Nội dung |
|---|---|
| Đăng nhập | Tên, mật khẩu; bắt đổi mật khẩu mặc định ở lần đầu |
| Tổng quan | Bản, phiên bản, link/mode/module p1, p2; sơ đồ p1 – DUT – p2; bài đo đang chạy; cảnh báo |
| Cổng | MAC/IP/gateway; mode (auto/10G/1G) và nguồn (EEPROM/thử/tay); resolve, apply, ping, bảng neighbor |
| Tạo bài đo | Chọn profile, mode; form động theo mode; kích thước (gói IP hoặc khung, nút "bộ khung RFC"); lưới tốc độ; kiểm hợp lệ trực tiếp (lỗi gắn đúng trường) và `estimate_s`; nút **Lưu** / **Lưu thành bản mới**; mở từ cấu hình đã lưu hoặc mẫu |
| Cấu hình đã lưu | Danh sách (tên, mô tả, mode, thời gian sửa), tìm theo tên; mở để sửa, **Chạy** ngay, đổi tên, nhân bản, xóa; **Tải về** (file `.tput.json`); **Tải lên** (chọn file hoặc kéo thả) với danh sách lỗi gắn đúng trường nếu file không hợp lệ, hỏi khi trùng tên |
| Đang chạy | Kích thước, mức hiện tại; bảng lần thử cập nhật trực tiếp; số đếm tạm; biểu đồ vẽ dần; nút Dừng |
| Thao tác người vận hành | Hộp thoại nổi trên mọi màn hình khi có `operator_action`: kiểu reset, đồng hồ đếm ngược, nút "Đã reset xong" / "Bỏ qua" |
| Kết quả | Danh sách, lọc, xóa; chi tiết: bảng tóm tắt, khối theo mode, 4 biểu đồ, từng lần thử, histogram, tải JSON/CSV; nút "Lưu cấu hình này" |
| Báo cáo RFC 2544 | Trang in được (PDF qua trình duyệt) theo định dạng RFC, ghi định nghĩa và giới hạn lý thuyết |
| Bảo trì | Selftest, hiệu chuẩn, nhật ký sự kiện, tài khoản, mạng quản trị (quyền quản trị) |

## 7. Bảo mật tối thiểu (ADR-010, chấp nhận 04/12/2026)

Bối cảnh: daemon nghe trên `eth0` để người dùng mở web từ mạng quản trị. Máy đo không nên mở cho bất kỳ ai trong mạng
chạy bài đo hay đổi cấu hình.

| ID | Yêu cầu đề xuất |
|---|---|
| SEC-01 | **HTTPS** trên cổng 443 (cấu hình được). Lần khởi động đầu tự sinh chứng chỉ tự ký (ECDSA P-256), cho phép tải chứng chỉ riêng lên. HTTP (80) mặc định chỉ chuyển hướng sang HTTPS |
| SEC-02 | **Đăng nhập bằng tên + mật khẩu**. Ba vai trò: `viewer` (xem), `operator` (chạy bài đo, cấu hình cổng), `admin` (thêm tài khoản, mạng, debug) |
| SEC-03 | Tài khoản mặc định `admin` với mật khẩu ban đầu in trên nhãn/console lúc cài; **bắt buộc đổi** ở lần đăng nhập đầu |
| SEC-04 | Mật khẩu lưu dạng băm (bcrypt cost ≥ 10, hoặc argon2id); không bao giờ ghi mật khẩu vào log |
| SEC-05 | Phiên bằng cookie `HttpOnly`, `Secure`, `SameSite=Strict`, hết hạn sau 8 giờ không hoạt động. Yêu cầu thay đổi trạng thái phải có header `X-Requested-With` (chống CSRF cùng với SameSite) |
| SEC-06 | Khóa đăng nhập 5 phút sau 5 lần sai liên tiếp từ một địa chỉ |
| SEC-07 | Token API cho CLI từ xa (tạo/thu hồi bởi admin). Trên chính thiết bị, CLI dùng socket Unix chỉ root, không cần đăng nhập |
| SEC-08 | Daemon chỉ nghe trên `eth0` và `127.0.0.1`; **không bao giờ** nghe trên cổng đo p1/p2 hay trong netns `tp1`/`tp2` |
| SEC-09 | Nhật ký kiểm toán: đăng nhập (thành công/thất bại), tạo/xóa bài đo, đổi cấu hình cổng, đổi tài khoản |
| SEC-10 | `/debug/*` chỉ khi daemon chạy `--debug` và chỉ cho `admin` |
| SEC-11 | Console (UART) cho phép đặt lại mật khẩu admin (người có quyền vật lý) |

Ngoài phạm vi v1: LDAP/RADIUS, xác thực hai yếu tố, nhiều người cùng chạy bài đo.
