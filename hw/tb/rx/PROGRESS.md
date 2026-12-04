# PROGRESS — A3 RTL RX

Cập nhật: 04/12/2026.

## Đã xong (chạy thật, Verilator 5.020)

- RTL `tp_rx` và các khối con (`hw/rtl/core/tp_rx.md`), tham số `DW` = 8 và 32, lint `verilator -Wall` sạch ở cả hai.
- `make -C hw/tb/rx`: mọi kịch bản xanh ở cả hai `DW` — mọi vector `rx`/`e2e`/golden của A1 (bộ đếm phân loại, bộ đếm
  checker, 64 bin histogram, khung ra slow RX), mọi tổ hợp mask, beat liền nhau và `rx_tvalid` ngắt quãng, seq quay vòng,
  6 × 1 200 khung ngẫu nhiên so với mô hình, snapshot giữa dòng gói, CLEAR giữa dòng gói, tràn slow RX.
- Điều kiện xong của A3 trong `07` §3:

| Điều kiện | Trạng thái |
|---|---|
| Bit-exact bộ đếm với mô hình A1 ở cả hai `DW` | Đạt (mô phỏng) |
| Gói nhỏ nhất liền nhau (DW = 32: 1 gói / 2 chu kỳ) | Đạt (`vec_rx_min_back_to_back`, `midclear`) |
| `rx_tvalid` ngắt quãng | Đạt (mọi vector chạy lại với 30 % chu kỳ rỗng) |
| Seq quay vòng | Đạt (`vec_rx_seq_wrap`, ngẫu nhiên với `SEQ_START` gần 2³²) |
| Mọi tổ hợp mask | Đạt (64 tổ hợp `rx_foreign_v4`, mask ngẫu nhiên) |
| Tràn FIFO slow không treo | Đạt (`slow_overflow`) |
| Synth OOC | **Chưa làm**: không có Vivado; ước lượng tài nguyên bằng phân tích ở `tp_rx.md` §5 |

## Chưa làm / chờ

- Synth OOC và timing ở 156,25 MHz (cần Vivado: A4 hoặc chủ dự án, Q-06).
- Chạy với `tp_mac_model` của A4 khi có (Q-17).
- xsim: chưa chạy (không có Vivado); RTL không dùng XPM.
- `stat_rx_pause` (Q-18), dung lượng slow RX theo beat (Q-19).
