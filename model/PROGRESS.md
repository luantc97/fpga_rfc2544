# PROGRESS — A1 (mô hình tham chiếu, vector, YAML thanh ghi) · M1

Cập nhật 2026-12-04.

## Điều kiện xong (`07` §3, A1)

| Điều kiện | Trạng thái | Bằng chứng |
|---|---|---|
| Tái tạo đúng V4-64-A, V6-64-A ở cả hai `DW` | Đạt | `model/tests/test_packet.py::GoldenTest` đọc vector trực tiếp từ `docs/03` §6; `vectors/golden_*` |
| Test ≥ 95 % dòng | Đạt: 99 % (1 377 lệnh, 14 dòng chưa phủ là nhánh in lỗi/CLI) | `coverage report` |
| `regs/gen.py --check` sạch | Đạt | Kiểm cả khớp `docs/04` (106 hàng bảng, 41 trường có tên) |
| Vector mọi `ip_size` biên 46…53, 63…72, 127, 128, 1500, 1599, 1600 | Đạt | `vectors/tx_size_*`, `rx_sizes_*` |
| Mọi loại gói lạ | Đạt | `vectors/rx_foreign_*` (25 khung lạ, 64 tổ hợp mask) |
| Mất/dup/late/late_old | Đạt | `rx_seq_events`, `e2e_inject_*` |
| Seq quay vòng | Đạt | `rx_seq_wrap`, `tx_seq_wrap`; test AC-10 trên mô hình |
| Latency qua mọi bin | Đạt | `rx_latency_bins` (64/64 bin khác 0) |
| Broadcast, chùm | Đạt | `tx_bcast`, `tx_burst` |

Kiểm thêm trên mô hình (không phải RTL): đẳng thức chèn lỗi AC-08 (bộ 1000/5003/7001/2999, 128 và 1500, v4/v6, 30 000
seq); sai số shaper ≤ 0,01 % ở 1/33,333/50/99,999 % trên 10⁶ chu kỳ; generator không tạo chu kỳ rỗng ở 100 % (mọi
kích thước biên, hai `DW`); 343 kích thước R-01 và bảng `03` §7 tính lại khớp tài liệu; header C biên dịch được, mã Go
qua `go vet` và `gofmt`.

## Chưa kiểm

- Package SV chưa được biên dịch (máy agent không có Verilator/xsim); A4 dùng sẽ biên dịch.
- Vector là kết quả của mô hình; khớp RTL là việc của A2/A3 ở M2.

## Câu hỏi đã nêu

- Q-14 (31 điểm diễn giải): đã trả lời, đưa vào `02` §4.3.
- Q-15 (PAUSE và bộ lọc MAC): đã trả lời, spec đổi; classifier xét 0x8808 trước MAC đích, vector sinh lại.
- Q-16 / ADR-014 (PyYAML, coverage): chủ dự án đồng ý 04/12/2026.
