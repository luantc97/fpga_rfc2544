# 07 — Kế hoạch, chia việc nhiều agent, kiểm thử đầu-cuối

## 1. Cách làm việc

- **Agent quản lý (A0)** giữ kế hoạch, tiến độ, danh sách câu hỏi/rủi ro; chạy **kiểm thử đầu-cuối (E2E)** sau mỗi mốc;
  là người duy nhất ghép phần của các agent vào nhánh chính; báo chủ dự án.
- **Agent thành phần (A1…A8)** mỗi agent một phần việc, làm trên nhánh riêng, tự viết và chạy test của mình, chỉ giao khi
  xanh. Agent chỉ dựa vào **hợp đồng** (§2), không dựa vào mã nội bộ của agent khác.
- Cần thứ gì từ agent khác mà hợp đồng chưa có: báo A0; A0 quyết định là câu hỏi cho chủ dự án hay chỉ là làm rõ.
- **Thay đổi hợp đồng**: agent sở hữu viết ADR (lý do, ai bị ảnh hưởng, cách chuyển) → chủ dự án duyệt → A0 thông báo cho
  mọi agent bị ảnh hưởng → số phiên bản hợp đồng tăng.
- Mỗi việc xong khi: mã + test xanh + cập nhật `PROGRESS.md` của phần mình + PR vào nhánh chính được A0 ghép.
- Các agent chỉ kiểm được bằng mô phỏng và mô hình. Việc cần license Vivado cho chip đích hay cần board (build bitstream,
  chạy trên board, nối DUT) do **chủ dự án** chạy theo script và hướng dẫn agent chuẩn bị, rồi gửi log lại.

## 2. Hợp đồng giao diện

| ID | Hợp đồng | Tài liệu | Bản máy đọc được | Chủ sở hữu | Bên dùng |
|---|---|---|---|---|---|
| C1 | Định dạng gói + vector chuẩn | `03_PACKET_FORMAT.md` | `model/`, `vectors/` (DW = 8 và 32) | A1 | A2, A3, A4, A5 |
| C2 | Bản đồ thanh ghi | `04_REGISTER_MAP.md` | `regs/tp_regs.yaml` + sinh SV/Go/C/MD | A1 (Phase 1), sau đó A4 | A2, A3, A4, A5 |
| C3 | AXI4-Stream lõi ↔ adapter MAC (64 và 256 bit) | `02_ARCHITECTURE.md` §8 | `hw/rtl/core/tp_mac_if.sv` (định nghĩa cổng) + `tp_mac_model.sv` | A4 | A2, A3 |
| C4 | REST API + WebSocket | `06_RESULT_API.md` §4–5 | `schema/openapi.yaml` | A7 | A6, A8 |
| C5 | Cấu hình bài đo, file cấu hình đã lưu, kết quả JSON/CSV | `05` §1, `06_RESULT_API.md` §1–3, §4.1 | `schema/test_config.schema.json`, `schema/saved_config.schema.json`, `schema/result.schema.json`, ví dụ | A6 | A7, A8, công cụ vẽ |
| C6 | Giao diện Go giữa lớp phần cứng và engine | §2.1 | `sw/internal/hw/hw.go` (interface) | A5 | A6, A7 |

C6 không có trong năm hợp đồng ban đầu; thêm vào vì daemon (A5) và engine (A6) làm song song cần một ranh giới rõ.

### 2.1 C6 — các thao tác lớp phần cứng cung cấp cho engine

| Thao tác | Ý nghĩa |
|---|---|
| `Info()` | Bản, `DW`, `TB_FREQ_HZ`, `BUILD_ID`, phiên bản |
| `PortState(p)` | Link, mode, tốc độ dây, clock danh định/đo được, module, MAC next-hop đã apply cho v4/v6 |
| `PrepareTrial(spec)` | Nạp `ip_size`, phiên bản IP, `rate_pct` → `inc`, `PKT_LIMIT`, hai pha, chùm, broadcast, cổng phát |
| `RunLearning(spec)` → `LearnResult` | Learning + snapshot `learn_tx/learn_rx` (`05` §3 bước 3–4) |
| `RunTrial(spec, ctx)` → `TrialCounters` | Bước 6–9 của `05` §3; hủy được qua `ctx`; trả toàn bộ bộ đếm thô hai cổng + `start_tb`, `end_tb` |
| `Progress()` | Số đếm tạm trong lúc trial chạy (cho `trial_progress`) |
| `Events()` | Kênh sự kiện: link, mode, module, neighbor, ICMP PTB |
| `SetSpeed(p, mode)` | Gọi `portmode` (chỉ khi rảnh) |
| `Selftest()` | Loopback PMA + chèn lỗi, trả từng mục PASS/FAIL |

Có hai cài đặt: thật (UIO) và mô phỏng (`internal/sim`, gồm mô hình DUT) để A6/A7/A8 làm việc không cần phần cứng.

## 3. Các agent

| Agent | Phạm vi | Đầu vào | Đầu ra | Tự kiểm (điều kiện xong) |
|---|---|---|---|---|
| **A0 Quản lý** | Kế hoạch, tiến độ, Q/R, ghép nhánh, E2E sau mỗi mốc, báo cáo gate | Mọi tài liệu | `PROGRESS.md`, báo cáo gate, kịch bản E2E | E2E của mốc xanh trước khi báo chủ dự án |
| **A1 Mô hình** | Mô hình Python bit-exact: dựng gói v4/v6, payload, checksum, classifier, checker, shaper, chèn lỗi; bộ sinh vector cho `DW` = 8 và 32; `regs/tp_regs.yaml` + bộ sinh | C1, C2 (tài liệu) | `model/`, `vectors/`, `regs/` | Tái tạo đúng V4-64-A, V6-64-A cả hai `DW`; test ≥ 95 % dòng; `regs/gen.py --check` sạch; vector gồm mọi `ip_size` biên (46…53, 63…72, 127, 128, 1500, 1599, 1600), mọi loại gói lạ, mất/dup/late/late_old, seq quay vòng, latency qua mọi bin, broadcast, chùm |
| **A2 RTL TX** | `tp_gen`, `tp_shaper`, bộ chèn lỗi, `tp_txmux`, `PKT_LIMIT`, hai pha, chùm, broadcast (phía TX) | C1, C2, C3 | `hw/rtl/core/tp_gen*.sv` …, testbench | Bit-exact với vector A1 ở cả hai `DW`; assertion **0 chu kỳ rỗng do generator** ở 100 % mọi kích thước với `tp_mac_model`; sai số shaper ≤ 0,01 % ở 1 / 33,333 / 50 / 99,999 % trên ≥ 10⁶ chu kỳ; synth OOC báo tài nguyên/timing (part proxy nếu chưa có license) |
| **A3 RTL RX** | `tp_classifier`, `tp_slow_rx_buf`, `tp_checker`, histogram, bộ đếm RX, `bcast_rx`, `gap_events`, `loss_last_ts`, `iat_max` | C1, C2, C3 | `hw/rtl/core/tp_cls*.sv`, `tp_checker*.sv`, testbench | Bit-exact bộ đếm với mô hình A1 ở cả hai `DW`; gói nhỏ nhất liền nhau (DW = 32: 1 gói / 2 chu kỳ); `rx_tvalid` ngắt quãng; seq quay vòng; mọi tổ hợp mask; tràn FIFO slow không treo; synth OOC |
| **A4 RTL tích hợp** | `tp_timebase`, `tp_trial`, `tp_regs` (sinh từ YAML), CDC, `tp_freqmeter`, `tp_port`, `tp_top`, wrapper Verilog cho BD; C3 + `tp_mac_model`; adapter `tp_mac_pg292`, `tp_mac_pg211`; cosim top; cầu nối "HAL qua socket" để phần mềm điều khiển RTL mô phỏng; script OOC; về sau thư mục board | C1, C2, C3; RTL của A2, A3 | `hw/rtl/core/`, `hw/rtl/mac_*/`, `hw/tb/`, `scripts/` | Cosim top hai chiều 100 % mọi kích thước biên, v4/v6, cả hai `DW`, khớp mô hình bit-exact; chạy cả Verilator và xsim với XPM thật; `report_cdc` sạch, không cảnh báo 18-540; `regress-quick` < 10 phút |
| **A5 Daemon nền** | `hal`, `macdrv` (pg292, pg211), `portmode` (mode, EEPROM, auto-detect), `port`, `trial`, `slowpath` (TAP/netns, resolve/apply, neighbor, PTB), `sim` (HAL giả + mô hình DUT), cài đặt C6 | C2, C6 | `sw/internal/...` | Unit test với HAL giả; test netns/TAP/ARP/NDP/ping với kernel thật trong user namespace; test `portmode` (EEPROM giả, thử 10G→1G, ghi đè, từ chối khi bận); build tĩnh arm64 |
| **A6 Engine** | `engine` (mọi mode `05`), `result` (JSON/CSV, lưu, kiểm nhất quán), bản tham chiếu Python `tools/ref/`, `tools/plot/`, schema C5 (gồm file cấu hình đã lưu) | C5, C6 | `sw/internal/engine`, `sw/internal/result`, `tools/`, `schema/*.schema.json` | Trùng `tools/ref` trên ≥ 200 cấu hình ngẫu nhiên (seed cố định) gồm mọi trạng thái/cờ; mỗi mode đúng giá trị mô hình DUT; JSON hợp lệ schema; kiểm nhất quán phát hiện kết quả bị sửa |
| **A7 API + CLI** | `api` (REST, WebSocket, đăng nhập, vai trò, HTTPS), `configstore` (lưu, tải về, tải lên cấu hình bài đo, mẫu có sẵn), `tputctl`, OpenAPI | C4, C5, C6 | `sw/internal/api`, `sw/cmd/`, `schema/openapi.yaml` | Test tích hợp mọi endpoint (gồm quyền, 401/403/409); cấu hình lưu → tải về → tải lên lại cho ra cấu hình giống hệt; file lỗi, quá lớn, trùng tên, `schema_version` lạ đều bị từ chối đúng; WebSocket đủ loại sự kiện và lấy bù theo `seq`; mọi lệnh CLI có `--output json`; test bảo mật SEC-01…11 |
| **A8 Web** | Giao diện web `06` §6.2 | C4, C5 | `web/` | Chạy với `tputd -sim`; test trình duyệt tự động (Playwright) cho từng màn hình, gồm hộp thoại người vận hành, mất kết nối WebSocket, lưu/tải về/tải lên cấu hình; không tải tài nguyên ngoài; kiểm ở bề rộng điện thoại |

## 4. Các giai đoạn và mốc

| Mốc | Nội dung | Agent | Cần chủ dự án / board | Gate |
|---|---|---|---|---|
| **M0** | Tài liệu và hợp đồng (bộ này) | A0 | Duyệt | **G0** |
| **M1** | Hợp đồng ở dạng máy đọc được: mô hình + vector + YAML (A1); OpenAPI (A7); JSON Schema (A6); interface C6 + HAL giả khung (A5); `tp_mac_if` + `tp_mac_model` (A4) | A1, A4, A5, A6, A7 | Không | — |
| **M2** | Thành phần song song | A2–A8 | Không | — |
| **M3** | Tích hợp mô phỏng bản 10G **và** lõi `DW` = 32 | A4 dẫn, A0 kiểm | Không | **G1** |
| **M4** | Bản 10G trên board: build bitstream xczu6eg, bring-up, mode 1G/10G, nghiệm thu HW | A4, A5 chuẩn bị; chủ dự án chạy | Có | **G2** |
| **M5** | Bản 40G: adapter PG211, build xczu19eg, bring-up, nghiệm thu HW | A4, A5 chuẩn bị; chủ dự án chạy | Có | **G3** |
| **M6** | Phát hành v1: tài liệu người dùng, changelog, tag | A0 | Duyệt | **G4** |

Lõi được mô phỏng ở cả hai độ rộng ngay từ M2, để bản 40G ở M5 chỉ còn adapter, board và đo thật, không phải viết lại lõi.

## 5. Kiểm thử đầu-cuối do A0 chạy sau mỗi mốc

| Mốc | E2E | Đạt khi |
|---|---|---|
| M1 | **E2E-1**: mô hình dựng V4-64-A/V6-64-A ở hai `DW`; `regs/gen.py --check`; ví dụ cấu hình/kết quả hợp lệ schema; OpenAPI lint; `tp_mac_model` chạy được với một nguồn AXIS mẫu | Tất cả xanh; mọi bản máy đọc được khớp tài liệu (A0 đối chiếu bảng thanh ghi, endpoint, trường) |
| M2 | **E2E-2a** (RTL): khung TX do RTL A2 sinh → mô hình checker A1 → bộ đếm đúng kỳ vọng; vector A1 → RTL A3 → bộ đếm đúng; ở hai `DW` | Khớp tuyệt đối |
| M2 | **E2E-2b** (phần mềm): `tputd -sim` + `tputctl` chạy một bài throughput và một bài mỗi mode RFC với mô hình DUT; web (A8) chạy cùng bài qua trình duyệt tự động | Kết quả hợp lệ schema, trùng `tools/ref`; web hiển thị đúng số liệu từ API |
| M3 | **E2E-3a**: cosim `tp_top` (A2 + A3 + A4) qua mô hình DUT, hai chiều 100 % mọi kích thước biên, v4/v6, chèn lỗi, mọi tính năng RFC, cả `DW` = 8 và 32, Verilator + xsim với XPM thật | Bộ đếm khớp mô hình bit-exact |
| M3 | **E2E-3b**: phần mềm thật (A5 + A6 + A7) điều khiển RTL mô phỏng qua "HAL qua socket": một trial throughput, một back-to-back, một recovery | Kết quả trùng kết quả của cùng bài trên `tputd -sim` (trong sai số lượng tử ghi rõ) |
| M3 | **E2E-3c**: đổi mode 1G↔10G trên mô hình (adapter + `portmode`) giữa hai bài đo; bị từ chối khi đang đo | Đúng trình tự `02` §6, tham số tính lại theo thanh ghi |
| M4 | **E2E-4**: script trên board (chủ dự án chạy): bring-up thanh ghi, loopback, cáp thẳng p1↔p2 ở 10G và 1G, selftest, slow path, một bài đo đầy đủ | AC bản 10G (`08`) đạt |
| M5 | **E2E-5**: như E2E-4 cho bản 40G | AC bản 40G đạt |

Sau mỗi E2E, A0 viết `docs/gates/Gx_REPORT.md`: đã chạy gì, kết quả, những gì chưa kiểm trên phần cứng thật, câu hỏi
cần chủ dự án trả lời.

## 6. Thứ tự và phụ thuộc trong M2

```
A1 (M1) ──► A2, A3 ──► A4 (cosim top) ──┐
A4 (C3, mac_model) ─► A2, A3            ├──► M3
A5 (C6, sim) ──► A6 ──► A7 ──► A8 ──────┘
```

- A2 và A3 song song hoàn toàn (chỉ gặp nhau qua C1/C3).
- A4 làm timebase/trial/regs/CDC/adapter song song với A2/A3, ghép khi A2/A3 xong.
- A6, A7, A8 làm trên HAL giả của A5 ngay từ đầu M2; A8 có thể dùng mock theo OpenAPI trước khi A7 xong.

## 7. Rủi ro chính (chi tiết ở `09`)

- R-01: line rate ở 256 bit (gói nhỏ chỉ 2–3 beat, checksum cần sau 1 chu kỳ, checker một gói mỗi 2 chu kỳ). Giảm thiểu:
  mô phỏng `DW` = 32 từ M2, OOC sớm cho `DW` = 32 ở 156,25 MHz (hoặc tần số thật của PG211, Q-03).
- R-02: chưa rõ điều khiển đổi mode của PG292 và giao diện ở mode 1G (Q-01, Q-02). Giảm thiểu: adapter cô lập; A5 tra
  PG292 ở M1 và viết ADR.
- R-03: board chưa rõ nối chân module (Q-04). Giảm thiểu: auto-detect có phương án thử 10G rồi 1G; ghi đè tay.
- R-04: build bitstream cần license và máy của chủ dự án (Q-06). Giảm thiểu: OOC trên part proxy để có số liệu sớm,
  script build một lệnh.
