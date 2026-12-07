# Báo cáo E2E-2b (phần mềm) — `tputd -sim` + `tputctl`

Ngày 07/12/2026 · A0 (tích hợp) · nhánh `claude/project-thread-6d8hx1`

E2E-2b (`07` §5, mốc M2): daemon thật (lớp phần cứng A5 + engine A6 + API A7) chạy trên phần cứng mô phỏng
(`sw/internal/sim`), điều khiển bằng `tputctl` qua socket Unix, mỗi mode RFC một bài, có mô hình DUT. Phần web (A8)
của E2E-2b chưa làm (luồng web đang viết riêng).

## 1. Đã ghép gì

| Phần | Vị trí | Nội dung |
|---|---|---|
| Lớp chuyển engine → API | `sw/internal/daemon/engine.go` | `engine.Service` → `api.Engine`: đổi kiểu `result.Entry` ↔ `api.TestInfo`, lỗi `engine.Err*` / `result.ConfigErrors` → `api.Err*` / `*api.ValidationError` |
| Lớp chuyển thiết bị → API | `sw/internal/daemon/device.go` | `device.Device` → `api.Device`: tên cổng `p1/p2`, `PortUpdate`, resolve/apply/ping/neighbor, bộ đếm (JSON snake_case suy từ `hw.PortCounters`), lỗi `hw.Err*` / `device.FieldError` / `slowpath.Err*` → lỗi API |
| Ghép daemon | `sw/internal/daemon/daemon.go` | hub sự kiện chung (engine + `link/speed/module/neighbor_change` từ phần cứng), đồng hồ chung cho engine và mô phỏng (`EngineClock`), lưu cấu hình cổng vào `tputd.json` sau mỗi thay đổi và khôi phục khi khởi động, kho kết quả/cấu hình/tài khoản/hiệu chuẩn trong thư mục dữ liệu |
| Chương trình | `sw/cmd/tputd` | cờ `-sim`, `-data`, `-config`, `-listen`, `-socket`, `-plain`, `-debug`, `-webdir`, `-reset-admin-password` (SEC-11, Q-53), DUT mô phỏng `-sim-capacity-pct`, `-sim-buffer-frames`, `-sim-latency-ns`, `-sim-time-scale`, `-sim-reset`, `-sim-auto-ack`; trên board mở UIO + FIFO slow path |
| Test | `sw/internal/daemon/*_test.go`, `tools/e2e/`, `.github/workflows/a0-e2e-sim.yml` | E2E trong tiến trình (Go, `-race`), script nhị phân thật `tputd` + `tputctl`, kiểm JSON Schema bằng Python |

Hai sửa nhỏ ngoài phần ghép, do E2E tìm ra:
- `tputctl status` không hiện cột `ĐẶT/NGUỒN` (thiếu tag JSON `speed_setting`, `speed_source`).
- `sim`: các lần reset DUT đã qua vẫn được đưa vào mọi trial sau, làm mất đường tắt tính chùm; bài burst chạy sau bài
  reset chậm đi khoảng 50 lần (18 s thay vì 0,34 s), khi bật `-race` thì treo hơn 2 phút. Giờ chỉ đưa các lần reset còn
  chạm tới trial.

## 2. Đã chạy thật (máy agent, không có board)

Mô hình DUT: 64 % line rate, đệm 500 khung, trễ nền 3 µs, cả hai chiều; bản 10G, thời gian mô phỏng nhanh 1000 lần.

`tools/e2e/sim_e2e.sh` (nhị phân `tputd` + `tputctl` thật): selftest PASS, 9/9 cấu hình mẫu `schema/examples` chạy xong
`completed`, 9/9 `result.json` hợp lệ `schema/result.schema.json`. Cả lượt chạy khoảng 5 s.

| Bài | Kết quả | Kỳ vọng theo mô hình DUT | Đạt |
|---|---|---|---|
| throughput tuyến tính (bước tinh 2 %) | 64 % mọi kích thước, có và không broadcast | 64 % | ✓ |
| throughput nhị phân (độ phân giải 1 %) | 63,438 % | trong [63, 64] | ✓ |
| latency | trung bình 3 000 ns, jitter 0 | 3 000 ns (tải dưới khả năng DUT) | ✓ (xem Q-58) |
| frame loss | 100 % → 36,0 %; 90 % → 28,9 %; 80 % → 20,0 %; 70 % → 8,6 % | 1 − 64/tải | ✓ (± 0,1 %) |
| back-to-back (độ phân giải 100 khung) | 1 362 khung | ≤ 500/0,36 ≈ 1 389, trong 100 khung | ✓ |
| recovery | 0 ns | ≈ 0 (R-08) | ✓ |
| reset (mô phỏng tự reset DUT 500 ms) | 500 000 134 ns cả hai kiểu | 500 ms | ✓ |
| burst | chùm 16: chu kỳ nhỏ nhất 1 685 ns; chùm 4 096: `not_found` | 16: 1 076/0,64 ≈ 1 681 ns; 4 096: luôn mất (4 096 × 0,36 > 500) | ✓ |

Test Go `TestE2ESimAllModes`, `TestE2ESimControl` (trong tiến trình, qua socket Unix bằng client của `tputctl`), xanh cả
khi bật `-race`, kiểm thêm:
- mọi kết quả qua `engine.Check` (kiểm nhất quán của A6) không lệch;
- 7 mẫu có sẵn của kho cấu hình hợp lệ theo engine thật (Q-52) và chạy được qua `{"config_id": ...}`;
- đổi mode 1G khi rảnh: link lên, kết quả ghi `line_rate_mbps` 1000, throughput vẫn 64 %;
- khi đang đo: đổi mode, sửa cổng, bắt đầu bài thứ hai đều bị từ chối `busy`; `DELETE` bài đang chạy thì dừng, kết quả
  `aborted` được giữ;
- đổi IP cổng làm mất MAC next-hop, `validate` báo lỗi cho tới khi resolve + apply lại;
- khởi động lại daemon: cấu hình cổng, kết quả cũ còn nguyên; bài mới ghi IP cổng mới vào kết quả.

Kiểm bằng tay thêm: HTTP qua mạng (đăng nhập admin, bị bắt đổi mật khẩu lần đầu, sau đó `/status` trả đúng), trang web
nhúng trả 200, `tputctl calibrate`, `config save/list`, `port set` với giá trị sai trả `invalid_config` đúng trường.
Build tĩnh `linux/arm64` (`CGO_ENABLED=0`) thành công.

## 3. Chưa kiểm / chỉ phân tích

- Mọi thứ trên board: UIO, FIFO slow path thật, netns (đường mở phần cứng trong `cmd/tputd` chỉ mới biên dịch).
  EEPROM module trên board chưa nối (Q-04), nên ở board mode tự chọn bằng thử link.
- So với `tools/ref`: `tools/ref` dùng mô hình DUT nguyên của `engine/fakehw`, khác mô hình chất lỏng của `sim`, nên
  không so từng lần thử được. AC-14 (engine trùng `tools/ref`) đã đạt ở test của A6; ở đây so với giá trị lý thuyết
  của mô hình `sim` như bảng trên.
- Phần web của E2E-2b (trình duyệt tự động) chờ luồng web.
- `PUT /system/network` chỉ lưu file; áp địa chỉ `eth0` ngay (hook `FileNetwork.Apply`, Q-53) chưa làm.
- E2E-3b (phần mềm điều khiển RTL qua "HAL qua socket") chưa làm, cần cầu nối của A4.

## 4. Điểm mở mới

Ghi ở `09` §12 (§11 dành cho web, PR 9): Q-57 (giờ trong kết quả ở chế độ mô phỏng), Q-58 (ba chi tiết của `sim`), R-12 (`/status` sao chép
toàn bộ kết quả mỗi lần gọi).
