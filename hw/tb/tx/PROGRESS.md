# PROGRESS — A2 (RTL TX: generator, shaper, chèn lỗi, TX mux) · M2

Cập nhật 2026-12-04. Công cụ: Verilator 5.020 (Ubuntu 24.04, `apt install verilator`), Python 3.13, mô hình A1 ở
`main` (11cec4f). Lệnh: `python3 hw/tb/tx/run_tx.py` (toàn bộ, 2 phút 49 giây trên 4 nhân).

## Điều kiện xong (`07` §3, A2)

| Điều kiện | Trạng thái | Bằng chứng |
|---|---|---|
| Bit-exact với vector A1 ở cả hai `DW` | **Đạt** (mô phỏng) | bộ `vectors`: 47/47 vector `tx_*` × 2 `DW` — từng byte, thời điểm SOP, kind/seq, bộ đếm `04` §3.1, `end_tb`; bộ `golden`: V4-64-A, V6-64-A trùng từng byte kể cả `tx_ts` = 0x1000 và checksum |
| 0 chu kỳ rỗng do generator ở 100 % mọi kích thước với MAC giữ nhịp line rate (AC-03) | **Đạt** (mô phỏng, MAC giả của A2) | bộ `sizes`: 1 555 kích thước v4 (46…1600) + 1 537 v6 (64…1600), 24 gói mỗi kích thước, × 2 `DW` = 6 184 trial: trùng mô hình từng chu kỳ, `gen_underrun` = 0, `TRIAL_LEAD` = 157 |
| Sai số shaper ≤ 0,01 % ở 1 / 33,333 / 50 / 99,999 % trên ≥ 10⁶ chu kỳ | **Đạt** | bộ `shaper`: 64 B và 1500 B × 4 mức × 2 `DW`, 10⁶ chu kỳ; sai số lớn nhất 0,00017 % (đo từ SOP thứ hai, vì SOP đầu dùng credit khởi tạo); thời điểm từng khung trùng mô hình |
| Synth OOC báo tài nguyên/timing | **Chưa** | Không có Vivado trên máy agent; Yosys 0.33 không đọc được SV của lõi. Script sẵn: `hw/syn/ooc_tx.tcl` (R-11, Q-06) |

## Kiểm thêm

| Nội dung | Kết quả |
|---|---|
| 400 cấu hình ngẫu nhiên mỗi `DW` (seed cố định): kích thước, tốc độ 0,5…100 %, 4 loại chèn lỗi với N nhỏ (2, 3, 5…), broadcast (N = 1…99), chùm, hai pha, `PKT_LIMIT`, `DURATION`, `SEQ_START` gần 2³², learning, MAC lý tưởng hoặc giữ nhịp | Trùng mô hình tuyệt đối (khung, thời điểm, bộ đếm, `end_tb`) |
| AC-10 phía TX: `SEQ_START` = 2³² − 1000, 10⁴ gói, drop/dup/reorder/corrupt (97/89/83/79), v4 128 B và v6 1500 B | Trùng mô hình |
| STOP giữa trial (32–33 trial mỗi `DW`) | Trùng mô hình với `DURATION` = thời điểm STOP − `start_tb` |
| `tready` ngẫu nhiên 30…97 % (cả trong khung) + lưu lượng slow path qua `tp_txmux` (~70 trial mỗi `DW`, ~600 khung slow) | Mỗi khung dựng lại từ `tx_ts` của nó trùng mô hình; thứ tự, bộ đếm trùng; khung slow ra đủ, đúng thứ tự, không bị cắt; `slow_tx_pkts/bytes` đúng; slow ưu tiên ở ranh giới gói; 0 lỗi giao thức AXIS; 0 lần hạ `tvalid` |
| Kiểm giao thức AXIS ở đầu ra mọi trial | `tvalid` liền trong khung, dữ liệu giữ nguyên khi chờ `tready`, `tkeep` đúng dạng |
| Testbench bắt được lỗi | Đổi bit bị lật khi corrupt → `vectors` và `random` báo sai ngay |
| Lint `verilator -Wall` ở `DW` = 8 và 32 | Sạch |

## Chưa kiểm / chờ

- MAC giả là của A2 (giữ nhịp y như mô hình A1). `tp_mac_model` của A4 (C3) chưa có trong `main`; khi có, chạy lại
  bằng mô hình đó.
- Tài nguyên, timing: chờ Vivado (chủ dự án chạy `hw/syn/ooc_tx.tcl`).
- Trên board: chưa (M4).

## Câu hỏi đã nêu (`docs/09` §5)

- Q-39: cổng `tp_gen` ↔ `tp_trial`/`tp_regs` chưa thuộc hợp đồng nào; yêu cầu `TRIAL_LEAD` ≥ ~100 chu kỳ; bit
  `GEN_UNDERRUN` (đã xong 17/12/2026: Q-45, ADR-017, C2 v1.1).
- Q-40: hạ `tvalid` ở SOP khi trial dừng lúc MAC đang chờ (khớp T-8, trái quy ước AXIS).
- R-10: `INJ_DROP_N` = 1; R-11: chưa có số synth.
- ADR-016 (PROPOSED): kiến trúc lập kế hoạch chạy trước, checksum cuối ở chu kỳ SOP.
