# vectors/ — Vector sinh từ mô hình (hợp đồng C1)

**Sinh tự động, không sửa tay.** Sinh lại: `python3 -m model.vectors`. Kiểm: `python3 -m model.vectors --check`
(CI chạy). Mỗi thư mục là một kịch bản, mỗi kịch bản có hai bộ file, một cho `DW` = 8 và một cho `DW` = 32.

## `dw<DW>.axis`

Mỗi dòng một beat: `tdata | tkeep tlast tuser`.

- `tdata`: các byte **hợp lệ** của beat theo thứ tự khung, byte 0 bên trái (byte 0 ở `tdata[7:0]` trên bus). Beat cuối
  chỉ in số byte hợp lệ; testbench đệm 0 cho phần còn lại.
- `tkeep`: hex, bit i = byte i hợp lệ (toàn 1 trừ beat cuối).
- `tlast`, `tuser`: 0/1. `tuser = 1` ở beat cuối = khung lỗi (chỉ dùng cho RX).
- Dòng bắt đầu bằng `#` là chú thích (`# frame i len=…`).

## `dw<DW>.json`

| Khóa | Ý nghĩa |
|---|---|
| `kind` | `frame` (vector chuẩn), `tx` (đầu ra generator kỳ vọng), `rx` (đầu vào classifier/checker) |
| `config.regs` | Giá trị thanh ghi theo tên `04` (`PORT_CTRL.IP_VER`, `IP_SIZE`, `RATE_INC_INT`, …); số hex dạng chuỗi `0x…` |
| `frames[i]` | `sop_beat`, `nbeats`, `len`; TX: `sop_tb`, `tx_ts`, `kind` (`test`/`bcast`/`learn`), `seq`, `inj`; RX: `rx_tb`, `err`, `category`, `dest`, `check` |
| `field_offsets` | Offset byte của checksum UDP, test header, `tx_ts`, payload (để testbench TX che/so riêng) |
| `expected` | TX: bộ đếm `04` §3.1 (`tx`), `end_tb`, số khung ra dây. RX: bộ đếm `04` §3.2 (`cls`), `04` §3.3 (`checker`, gồm `lat_min_max`), `hist` (64 bin), `score` (công thức chấm `02` §4.2) |
| `mask_variants` | (chỉ `rx_foreign_*`) với mỗi giá trị `CLS_TO_LINUX`: bộ đếm phân loại và đích từng khung |

## Cách dùng trong testbench

- **TX (A2)**: so từng khung RTL phát ra với khung trong `.axis`. Thời điểm phát của RTL có thể khác mô hình (mô hình
  dùng MAC lý tưởng giữ nhịp line rate, `txk_clk` = `tb_clk`), nên so theo cách: lấy `tx_ts` RTL ghi trong khung, dựng
  lại khung bằng mô hình với `tx_ts` đó (`model.packet.build_frame`) và so toàn bộ byte; thứ tự `kind`/`seq`/`inj`
  và bộ đếm phải trùng tuyệt đối. Khi testbench ép đúng lịch (`sop_tb`) thì so thẳng byte với `.axis`.
- **RX (A3)**: đưa beat của khung i vào liền nhau, SOP ở timebase = `frames[i].rx_tb` (các khung không chồng nhau);
  nạp thanh ghi theo `config.regs`; CLEAR trước khung đầu; sau khung cuối SNAPSHOT và so với `expected`.

## Danh sách kịch bản

| Kịch bản | Nội dung |
|---|---|
| `golden_v4_64`, `golden_v6_64` | V4-64-A, V6-64-A (`03` §6) |
| `tx_size_v4_NNNN`, `tx_size_v6_NNNN` | 3 gói ở 100 % cho mọi `ip_size` biên: 46…53, 63…72, 127, 128, 1500, 1599, 1600 (v6 từ 64) |
| `tx_udp_csum_off_v4`, `tx_tos_ttl` | `UDP_CSUM_V4` = 0; TOS/TTL/src_port khác mặc định |
| `tx_inject_v4_128`, `tx_inject_v6_64` | Bốn loại chèn lỗi; v6 64 B có payload rỗng (corrupt bị bỏ qua) |
| `tx_bcast`, `tx_burst`, `tx_phase2`, `tx_seq_wrap`, `tx_learning`, `tx_rate_33333` | Broadcast, chùm, hai pha, seq quay vòng có chèn lỗi, learning, tốc độ lẻ |
| `rx_sizes_v4`, `rx_sizes_v6`, `rx_min_back_to_back` | Mọi kích thước biên; gói nhỏ nhất liền nhau |
| `rx_foreign_v4`, `rx_foreign_v6` | Mọi loại gói lạ `02` §4.1, mọi tổ hợp mask |
| `rx_seq_events` | in-order, gap, late, dup, late_old, payload_err, sai độ dài, stale, learning, broadcast |
| `rx_seq_wrap` | `SEQ_START` = 2³² − 10, mất/đảo/trùng qua điểm quay vòng |
| `rx_latency_bins` | Latency qua mọi bin 0…63, latency âm, vượt 2³² |
| `rx_iat`, `rx_fcs_err` | `iat_max`; gói lỗi FCS |
| `e2e_inject_v4_128`, `e2e_inject_v6_1500` | Đầu ra generator có chèn lỗi → kênh trễ → RX; kèm bộ đếm TX |
