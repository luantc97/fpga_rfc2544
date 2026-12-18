# CLAUDE.md — Quy tắc cho mọi agent làm việc trong repo này

## 1. Đọc trước khi làm

1. `docs/00_GOALS.md` (ý định của chủ dự án), rồi `docs/07_PLAN.md` để biết phần việc của mình.
2. Các tài liệu hợp đồng liên quan tới phần việc (`docs/07_PLAN.md` §2 liệt kê).
3. `docs/09_OPEN_QUESTIONS.md` và các ADR liên quan.

## 2. Hợp đồng giao diện

Có sáu hợp đồng (C1–C6, `docs/07_PLAN.md` §2). Mỗi agent **chỉ dùng** hợp đồng, không đọc mã nội bộ của agent khác để
suy ra giao diện.

- Phát hiện hợp đồng sai, thiếu hay mâu thuẫn: **không tự sửa**. Ghi một mục `Q-xx` (câu hỏi) hoặc `R-xx` (rủi ro)
  vào `docs/09_OPEN_QUESTIONS.md`, báo agent quản lý, làm tiếp theo phương án đề xuất nếu không bị chặn.
- Thay đổi hợp đồng = một ADR mới, ghi rõ ai bị ảnh hưởng, và **chủ dự án duyệt** trước khi áp dụng.
- Mỗi hợp đồng có số phiên bản. Bản dịch máy đọc được (YAML thanh ghi, JSON Schema, OpenAPI, vector) phải khớp tài liệu;
  CI kiểm tra điều này.

## 3. Bố cục repo

```
docs/                 tài liệu 00–09, ADR (docs/adr/), báo cáo cổng mốc (docs/gates/)
regs/                 tp_regs.yaml (nguồn duy nhất) + gen.py sinh SV/Go/tài liệu
model/                mô hình tham chiếu Python (chuẩn bit-exact)
vectors/              vector sinh từ mô hình (DW = 8 và DW = 32)
schema/               JSON Schema (cấu hình, kết quả), OpenAPI, examples/ (cấu hình mẫu mỗi mode RFC)
hw/rtl/core/          lõi chung, tham số theo độ rộng (tp_top, tp_port, tp_gen, tp_rx, tp_trial, tp_regs, CDC…)
hw/rtl/mac_pg292/     adapter MAC bản 10G (tp_mac_pg292.sv)
hw/rtl/mac_pg211/     adapter MAC bản 40G (tp_mac_pg211.sv)
hw/tb/                testbench Verilator: tx, rx, int, mac_model, mac_adapter, top (cosim)
hw/syn/               script Vivado OOC (ooc_tx.tcl)
hw/boards/<board>/    phần riêng từng board (BD, XDC, bring-up) — CHƯA CÓ, việc của M4
sw/                   Go module github.com/luantc97/fpga_rfc2544/sw (go.mod ở sw/, phụ thuộc vendor trong sw/vendor)
  cmd/tputd           daemon: phần cứng (A5) + engine (A6) + REST/WebSocket/web (A7, A8); `-sim` = phần cứng mô phỏng
  cmd/tputctl         CLI (qua socket Unix hoặc HTTPS)
  cmd/tphw            công cụ thanh ghi/lớp phần cứng cho bring-up
  cmd/tput-apimock    API giả để phát triển web
  internal/           hw (C6), hal, port, portmode, macdrv, slowpath, device, sim, engine, result, api, configstore,
                      apiclient, webui (nhúng web/ bằng go generate)
web/                  giao diện web JS thuần (không thư viện), test trong web/tests
tools/                e2e/ (sim_e2e.sh, check_results.py), ref/ (tính kết quả tham chiếu), plot/
```

## 4. Tự kiểm tra

- Mỗi agent tự viết và chạy test cho phần của mình; không giao phần chưa xanh.
- Mọi thứ kiểm được không cần board đều phải có test tự động.
- Báo cáo thẳng thắn: cái gì đã chạy thật, cái gì chỉ phân tích, cái gì chờ board.

## 5. Quy ước

- Tài liệu, chú thích người đọc, báo cáo: tiếng Việt có dấu. Tên định danh trong mã: tiếng Anh.
- Đơn vị nằm trong tên trường (`_pct`, `_mbps`, `_ns`, `_s`, `_pkts`, `_tick`, `_hz`).
- Không thêm thư viện ngoài (Go, Python, JS) khi chưa được ghi trong ADR.
- Không giả định tốc độ cổng, tần số clock hay độ rộng bus: đọc từ tham số build hoặc thanh ghi.
- Không đoán thông tin board (chân, clock, preset PS): hỏi qua `Q-xx`.

## 6. Trạng thái (cập nhật 18/12/2026)

Phần mềm chạy trọn vẹn ở chế độ mô phỏng; **chưa có gì chạy trên board thật**.

| Mốc (`docs/07` §4–5) | Trạng thái |
|---|---|
| M0 tài liệu, hợp đồng C1–C6 | Xong |
| M1 mô hình, thanh ghi, vector, schema (E2E-1) | Xong |
| M2 RTL TX (A2), RTL RX (A3), tích hợp RTL (A4), daemon (A5), engine (A6), API + CLI (A7), web (A8), `tputd` (A0) | Xong; E2E-2a, E2E-2b xanh (`docs/gates/E2E-2b_REPORT.md`) |
| M3 cosim `tp_top` + phần mềm thật trên RTL mô phỏng | Một phần: cosim Verilator `hw/tb/top` xanh; chưa chạy xsim với XPM thật, chưa có E2E-3b (HAL qua socket), E2E-3c |
| M4 bring-up bản 10G trên board 6EG | Chưa bắt đầu, cần board và Vivado |
| M5 bản 40G trên 19EG | Chưa bắt đầu, làm sau khi 10G chạy trên board |

Hợp đồng hiện hành: C2 v1.1 (ADR-017, bit `PORT_STATUS.GEN_UNDERRUN`), C4 v1.1 (ADR-015). ADR-001…017 đều ACCEPTED.

## 7. Lệnh build và test (đã chạy thử, tất cả xanh)

Cần: Go ≥ 1.22, Python ≥ 3.10 với `pyyaml`, `jsonschema`, `coverage` (ADR-014), Node ≥ 22, Verilator ≥ 5.0
(`sudo apt-get install -y verilator`), Playwright chỉ cho test trình duyệt (Q-55). CI ở `.github/workflows/` chạy đúng
các lệnh dưới; khi sửa phần nào, chạy nhóm lệnh tương ứng trước khi mở PR.

```sh
# Mô hình, thanh ghi, vector (A1). Sửa regs/tp_regs.yaml thì chạy `python3 regs/gen.py` để sinh lại.
python3 regs/gen.py --check
python3 -m model.vectors --check
python3 -m unittest discover -s . -p 'test_*.py' -t .
python3 -m unittest discover -s tools -t .

# Go (từ sw/)
(cd sw && go vet ./... && go build ./... && go test -race -count=1 ./...)
# Test slow path cần user namespace; trên Ubuntu mới: sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0
gofmt -l $(find sw -name '*.go' -not -path 'sw/vendor/*')   # phải rỗng (chạy từ gốc repo)
(cd sw && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/tputd ./cmd/tputd)   # bản cho board (ARM64)

# Đầu-cuối phần mềm trong mô phỏng (E2E-2b): tputd -sim + tputctl, một bài mỗi mode RFC, kiểm schema
tools/e2e/sim_e2e.sh /tmp/e2e-cli

# RTL (Verilator)
python3 hw/tb/tx/run_tx.py --quick              # TX; bỏ --quick để chạy đủ (~4 phút)
make -C hw/tb/rx && make -C hw/tb/mac_model && make -C hw/tb/int && make -C hw/tb/top && make -C hw/tb/mac_adapter

# Web
node --test web/tests/unit/*.test.mjs
(cd sw && go generate ./internal/webui)         # chép web/ vào bản nhúng của tputd
NODE_PATH=<node_modules có playwright> node web/tests/e2e/run.mjs              # với tput-apimock
NODE_PATH=<node_modules có playwright> SERVER=tputd node web/tests/e2e/run.mjs # với tputd -sim
```

Chạy thử bằng tay cả hệ thống trong mô phỏng:

```sh
cd sw && go run ./cmd/tputd -sim -data /tmp/t -config /tmp/t/tputd.json -plain -listen 127.0.0.1:8080 \
  -socket /tmp/t/tputd.sock -webdir ../web
# Mật khẩu admin ban đầu in ra stderr; mở http://127.0.0.1:8080, đăng nhập admin, đổi mật khẩu.
# -webdir phục vụ thẳng web/ (sửa file rồi tải lại trang). Mô hình DUT: -sim-capacity-pct, -sim-buffer-frames, -sim-latency-ns.
go run ./cmd/tputctl --socket /tmp/t/tputd.sock status
```

Synth OOC đường TX (máy có Vivado): `vivado -mode batch -source hw/syn/ooc_tx.tcl -tclargs <part> 156.25`, kết quả ở
`build/ooc_tx/`. Mã chip đầy đủ chưa được chủ dự án xác nhận (Q-11): hỏi trước, đừng tự chọn.

## 8. Việc còn lại (theo thứ tự)

1. **Template `.veo` của hai IP Xilinx** (Q-46 cho PG292 bản 10G, Q-47 cho PG211 bản 40G): chủ dự án tạo IP trong Vivado
   của mình rồi lấy file `.veo`; đối chiếu tên cổng với `hw/rtl/mac_pg292/`, `hw/rtl/mac_pg211/` và sửa adapter.
2. **Vivado synth/timing**: OOC đường TX (R-11), rồi cả `tp_top` ở tần số thật; mô phỏng xsim với XPM thật (R-05).
3. **Thiết kế board 6EG** (`hw/boards/`, M4): block design, XDC, device tree, Linux. Cần chủ dự án trả lời Q-04, Q-05,
   Q-07, Q-09, Q-11 (chân GT, clock tham chiếu, khe SFP, bản Linux, mã chip). Không đoán thông tin board.
4. **Bring-up bản 10G** (E2E-4): thanh ghi, loopback, cáp p1↔p2 ở 10G và 1G, selftest, slow path, một bài đo đầy đủ;
   các Q "trước M4" trong `docs/09` (Q-21, Q-22, Q-30…Q-37, Q-53).
5. **Bản 40G trên 19EG** (M5), sau khi bản 10G đạt nghiệm thu.

Các Q/R còn mở khác: xem `docs/09_OPEN_QUESTIONS.md` (mục có "→ ĐÃ TRẢ LỜI" là đã đóng).

## 9. Làm việc với chủ dự án

- Chủ dự án viết tiếng Việt, trả lời bằng tiếng Việt. Chủ dự án không chuyên phần cứng: giải thích phần cứng đơn giản,
  nói rõ cần họ làm gì trong Vivado hay trên board (từng bước, tên menu, file cần gửi lại).
- Merge PR chỉ khi chủ dự án nói đồng ý cho PR đó.
- Trên máy chủ dự án, agent có thể chạy Vivado và board tại chỗ: báo rõ bản Vivado, mã chip đã dùng, và lưu báo cáo
  synth/timing hay log bring-up vào `docs/gates/` cùng PR.
