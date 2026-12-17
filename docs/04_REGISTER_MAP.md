# 04 — Bản đồ thanh ghi (hợp đồng C2)

Phiên bản hợp đồng: **C2 v1.1** (v1.1 thêm `PORT_STATUS.GEN_UNDERRUN`, ADR-017). Nguồn máy đọc được: `regs/tp_regs.yaml` (agent mô hình tạo ở Phase 1, **phải khớp file
này**). Hằng Go, header C, package SV và `REGISTER_MAP.md` sinh tự động từ YAML; không sửa tay file sinh ra.

Quy ước:
- Thanh ghi 32 bit, căn 4 byte. Giá trị 64 bit: `_LO` ở offset thấp, `_HI` ở offset + 4.
- Đọc giá trị 64 bit trực tiếp (như `TB_NOW`): đọc `_LO` chốt `_HI`.
- Bộ đếm chỉ đọc từ **shadow** sau snapshot (§3.4): mọi giá trị trong một snapshot nhất quán.
- Kiểu: RO chỉ đọc, RW đọc/ghi, WO chỉ ghi (đọc ra 0), W1C ghi 1 để xóa, RO+W1C thanh ghi RO có vài bit W1C.
- Thanh ghi cấu hình cổng chỉ được ghi khi `TRIAL_STATUS.BUSY = 0`. Ghi khi bận → bỏ qua và set `PORT_STATUS.CFG_ERR`.
- Giá trị reset: như ghi trong bảng; chỗ không ghi thì `IP_SIZE` = 64, `TRIAL_ID` = 1, `PORT_SPEED_REQ` = 10G (bản 10G) /
  40G (bản 40G), `TRIAL_LEAD` = ⌈1 µs⌉ tick, `LEARN_INTERVAL` = `TB_FREQ_HZ / 1000`, `UDP_PORTS` = 50001/50000,
  `TOS_TTL` = TTL 64, `PORT_CTRL.UDP_CSUM_V4` = 1, các thanh ghi cấu hình khác = 0.
- Truy cập offset không có → đọc 0, ghi bỏ qua, không lỗi bus. Miền cổng không trả lời (không có clock) → `SLVERR` sau
  timeout 2048 chu kỳ `axil_clk`, không treo bus.

Khối `tp_regs` 64 KB. Gốc đề xuất `0xA000_0000` (chốt theo từng board).

## 1. Toàn cục (0x0000)

| Offset | Tên | Kiểu | Mô tả |
|---|---|---|---|
| 0x0000 | ID | RO | 0x5450_5554 ("TPUT") |
| 0x0004 | VERSION | RO | `[23:16]` major, `[15:8]` minor, `[7:0]` patch của RTL |
| 0x0008 | BUILD_ID | RO | Unix time lúc build (tham số build) |
| 0x000C | CAPS | RO | `[3:0]` số cổng (2); `[11:4]` số bin histogram (64); `[19:12]` cửa sổ seq (64); `[20]` có tính năng RFC 2544; `[21]` có đổi mode 1G/10G; `[29:24]` `DW` (8 hoặc 32) |
| 0x0010 | TB_FREQ_HZ | RO | Tần số danh định `tb_clk` (Hz) |
| 0x0014 | VARIANT | RO | `[7:0]` 1 = bản 10G (PG292), 2 = bản 40G (PG211) |
| 0x0018 | TB_NOW_LO/HI | RO | Timebase hiện tại |
| 0x0020 | TRIAL_CTRL | WO | `[0]` START, `[1]` STOP, `[2]` LEARN, `[8]` p1 phát, `[9]` p2 phát |
| 0x0024 | TRIAL_STATUS | RO | `[0]` BUSY, `[1]` DONE, `[2]` ABORTED, `[3]` LEARN_MODE, `[4]` REJECTED (START bị từ chối do cấu hình sai) |
| 0x0028 | TRIAL_ID | RW | `[7:0]` trial_id cho trial kế tiếp (ghi 0 bị bỏ qua) |
| 0x0030 | TRIAL_DURATION_LO/HI | RW | Độ dài trial (tick `tb_clk`) |
| 0x0038 | TRIAL_LEAD | RW | Từ START tới `start_tb` (tick), mặc định tương đương ≥ 1 µs |
| 0x0040 | TRIAL_START_TB_LO/HI | RO | `start_tb` của trial gần nhất |
| 0x0048 | TRIAL_END_TB_LO/HI | RO | Timebase lúc mọi generator đã dừng |
| 0x0050 | IRQ_STATUS | W1C | `[0]` trial done, `[1]` link p1 đổi, `[2]` link p2 đổi |
| 0x0054 | IRQ_ENABLE | RW | Như trên |
| 0x0058 | LEARN_INTERVAL | RW | Khoảng giữa hai gói learning (tick), mặc định `TB_FREQ_HZ / 1000` |
| 0x0060 | SCRATCH | RW | Kiểm đọc/ghi |
| 0x0068 | TRIAL_PHASE2_LO/HI | RW | Tick từ `start_tb` tới lúc mọi cổng chuyển sang `RATE2_INC`. 0 = tắt |

**Lưu ý phần mềm:** `TRIAL_STATUS`, `TRIAL_START_TB`, `TRIAL_END_TB` đi qua CDC; ngay sau START vài trăm ns chúng còn
là của trial trước. Phần mềm chờ thấy `BUSY = 1` hoặc `START_TB` đổi (tối đa 100 ms, quá thì coi START bị từ chối),
rồi mới chờ `DONE`.

## 2. Cổng k: cấu hình (p1 = 0x1000, p2 = 0x2000)

| Offset | Tên | Kiểu | Mô tả |
|---|---|---|---|
| +0x000 | PORT_CTRL | RW | `[0]` ENABLE; `[1]` IP_VER (0 = v4, 1 = v6); `[2]` UDP_CSUM_V4 (mặc định 1); `[3]` DP_RESET (giữ datapath cổng ở reset, dùng khi đổi mode); `[6:4]` dự trữ (loopback qua thanh ghi IP) |
| +0x004 | PORT_STATUS | RO+W1C | `[0]` LINK_UP; `[1]` BLOCK_LOCK; `[2]` CFG_ERR (W1C); `[3]` GEN_ACTIVE; `[4]` MOD_PRESENT; `[5]` MOD_LOS; `[7:6]` MOD_INFO_VALID (0 = board không nối chân module, 1 = có); `[8]` GEN_UNDERRUN (W1C, dính: generator không có khung khi MAC sẵn sàng; không được xảy ra, bằng 1 thì số đo tốc độ của lần thử đó không tin được) |
| +0x008 | IP_SIZE | RW | `[10:0]` 46…1600 (ngoài khoảng → CFG_ERR, giữ giá trị cũ). START bị từ chối nếu IPv6 và < 64 |
| +0x00C | RATE_INC_FRAC | RW | Phần lẻ 32 bit của `inc` (UQ8.32) |
| +0x010 | RATE_INC_INT | RW | `[7:0]` phần nguyên của `inc` |
| +0x014 | UDP_PORTS | RW | `[31:16]` src port (50001), `[15:0]` dst port `test_port` (50000) |
| +0x018 | PORT_SPEED_REQ | RW | `[1:0]` mode yêu cầu: 0 = 1G, 1 = 10G, 2 = 40G. Bản 40G bỏ qua giá trị khác 2 |
| +0x01C | PORT_SPEED_ACT | RO | `[1:0]` mode thực tế (từ adapter); `[31:16]` số lần đổi mode (để phát hiện đổi ngoài ý muốn) |
| +0x020 | DST_MAC_LO/HI | RW | MAC next-hop 48 bit (byte cuối của MAC ở bit [7:0] của `_LO`) |
| +0x028 | SRC_MAC_LO/HI | RW | MAC cổng; cũng dùng cho bộ lọc RX |
| +0x030 | IPV4_SRC | RW | IPv4 cổng; cũng là IP đích mà classifier kiểm |
| +0x034 | IPV4_DST | RW | IPv4 cổng đầu bên kia |
| +0x038 | IPV4_HDR_CSUM | RW | `[15:0]` checksum header IPv4 cho `IP_SIZE` hiện tại (phần mềm tính) |
| +0x03C | TOS_TTL | RW | `[15:8]` DSCP/ECN hoặc Traffic Class, `[7:0]` TTL/Hop limit (64) |
| +0x040 | IPV6_SRC0..3 | RW | IPv6 cổng (word 0 = 32 bit cao nhất) |
| +0x050 | IPV6_DST0..3 | RW | IPv6 đầu bên kia |
| +0x060 | MCAST_MAC_LO/HI[0..3] | RW | 4 MAC multicast được chấp nhận (`LO` ở +0x060 + 8i, `HI` ở +0x064 + 8i) |
| +0x080 | MCAST_EN | RW | `[3:0]` bật từng MAC multicast |
| +0x084 | CLS_TO_LINUX | RW | `[0]` mac_mismatch, `[1]` frag, `[2]` ip_opt, `[3]` wrong_port, `[4]` bad_magic, `[5]` other. Mặc định 0 |
| +0x088 | LINE_RATE_MBPS | RO | Tốc độ dây danh định ở mode hiện tại (1000, 10000, 40000) |
| +0x08C | PORT_CLK_HZ | RO | Tần số danh định `txk_clk` ở mode hiện tại |
| +0x090 | HIST_OFFSET | RW | Latency (tick) ứng với mép trái bin 1 |
| +0x094 | HIST_SHIFT | RW | `[4:0]` bề rộng bin = 2^shift tick |
| +0x098 | TX_CLK_MEAS_HZ | RO | Tần số `txk_clk` đo được so với `tb_clk` (cập nhật mỗi ~1 ms; 0 = không có clock) |
| +0x09C | RX_CLK_MEAS_HZ | RO | Tần số `rxk_clk` đo được |
| +0x0A0 | INJ_CTRL | RW | `[0]` DROP, `[1]` DUP, `[2]` REORDER, `[3]` CORRUPT, `[31]` INJ_EN (chỉ selftest) |
| +0x0A4 | INJ_DROP_N | RW | Bỏ 1 gói mỗi N (0 = tắt) |
| +0x0A8 | INJ_DUP_N | RW | Nhân đôi 1 gói mỗi N |
| +0x0AC | INJ_REORDER_N | RW | Đảo 1 cặp mỗi N |
| +0x0B0 | INJ_CORRUPT_N | RW | Lật 1 bit payload mỗi N (bỏ qua gói payload rỗng) |
| +0x0B4 | PKT_LIMIT_LO/HI | RW | Số seq tối đa của trial (0 = không giới hạn) |
| +0x0BC | RATE2_INC_FRAC | RW | `inc` pha 2, phần lẻ |
| +0x0C0 | RATE2_INC_INT | RW | `[7:0]` phần nguyên `inc` pha 2 |
| +0x0C4 | BURST_N | RW | Số khung mỗi chùm (0 = tắt) |
| +0x0C8 | BURST_PERIOD | RW | Chu kỳ chùm (tick) tính từ `start_tb` |
| +0x0CC | BCAST_N | RW | Chèn 1 khung broadcast sau mỗi N gói test (0 = tắt) |
| +0x0D0 | SEQ_START | RW | Seq của gói đầu mỗi trial (mặc định 0; chỉ dùng để kiểm quay vòng) |

## 3. Cổng k: bộ đếm (64 bit, đọc từ shadow)

### 3.1 TX (+0x200)

| Offset | Bộ đếm | Ý nghĩa |
|---|---|---|
| +0x200 | tx_pkts | Số seq duy nhất đã sinh trong trial |
| +0x208 | tx_first_tb | Timebase SOP gói đầu |
| +0x210 | tx_last_tb | Timebase SOP gói cuối |
| +0x218 | learn_tx | Gói learning đã phát |
| +0x220 | slow_tx_pkts | Gói slow path đã phát |
| +0x228 | slow_tx_bytes | Byte AXIS slow path đã phát |
| +0x230 | inj_drop | |
| +0x238 | inj_dup | |
| +0x240 | inj_reorder | |
| +0x248 | inj_corrupt | |
| +0x250 | bcast_tx | Khung broadcast đã phát |
| +0x258 | phase2_tb | Timebase lúc cổng chuyển sang pha 2 (0 nếu không) |

### 3.2 RX phân loại (+0x300)

| Offset | Bộ đếm |
|---|---|
| +0x300 | rx_total (mọi khung từ MAC) |
| +0x308 | rx_err |
| +0x310 | pause_rx |
| +0x318 | cls_ctrl |
| +0x320 | cls_mac_mismatch |
| +0x328 | cls_frag |
| +0x330 | cls_ip_opt |
| +0x338 | cls_wrong_port |
| +0x340 | cls_bad_magic |
| +0x348 | cls_other |
| +0x350 | cls_test |
| +0x358 | slow_rx_pkts |
| +0x360 | slow_rx_overflow |

### 3.3 RX checker (+0x400)

| Offset | Bộ đếm | Ghi chú |
|---|---|---|
| +0x400 | rx_pkts | Gói test đúng trial_id, không learning, không broadcast |
| +0x408 | rx_bytes | Byte IP của các gói trên |
| +0x410 | stale | Sai trial_id |
| +0x418 | learn_rx | Gói learning |
| +0x420 | payload_err | Payload hoặc độ dài sai |
| +0x428 | gap | Tổng khoảng hở seq |
| +0x430 | late | |
| +0x438 | late_old | |
| +0x440 | dup | |
| +0x448 | lat_count | = `rx_good` |
| +0x450 | lat_sum | tick |
| +0x458 | lat_min_max | `[31:0]` min, `[63:32]` max (tick, bão hòa 2³²−1) |
| +0x460 | jit_count | |
| +0x468 | jit_sum | tick |
| +0x470 | jit_max | `[31:0]` |
| +0x478 | rx_first_tb | |
| +0x480 | rx_last_tb | |
| +0x488 | bcast_rx | |
| +0x490 | gap_events | Số lần seq nhảy |
| +0x498 | loss_last_ts | `tx_ts` của gói nhận ngay sau lần nhảy seq gần nhất |
| +0x4A0 | iat_max | Khoảng lớn nhất (tick) giữa SOP hai gói `rx_pkts` liên tiếp |
| +0x4A8 | iat_max_end_tb | SOP của gói kết thúc khoảng `iat_max` |
| +0x500 | HIST[0..63] | 64 × 64 bit, tới +0x6FF. Bin 0 underflow, 1…62, 63 overflow |

### 3.4 Snapshot

| Offset | Tên | Kiểu | Mô tả |
|---|---|---|---|
| +0x100 | SNAP_CTRL | WO | `[0]` SNAPSHOT: chốt mọi bộ đếm vào shadow; `[1]` CLEAR: xóa bộ đếm và trạng thái checker (max_seq, bitmap, min/max) |
| +0x104 | SNAP_STATUS | RO | `[0]` SNAP_DONE, `[1]` CLEAR_DONE, `[31:16]` số lần snapshot |

Quy trình: ghi SNAPSHOT → chờ SNAP_DONE (và số lần snapshot tăng) → đọc shadow. CLEAR chỉ khi trial không chạy.

## 4. Khối khác (địa chỉ đề xuất, chốt theo board)

| Khối | Gốc | Ngắt (`pl_ps_irq0`) |
|---|---|---|
| `tp_regs` | 0xA000_0000 (64 KB) | bit 0 |
| MAC cổng 1 (AXI-Lite của IP) | 0xA001_0000 | — |
| MAC cổng 2 | 0xA002_0000 | — |
| Slow path FIFO p1 (`axi_fifo_mm_s`) | 0xA003_0000 | bit 1 |
| Slow path FIFO p2 | 0xA004_0000 | bit 2 |
| I2C / GPIO module quang (nếu ở PL) | 0xA005_0000 | — |

Ghi chú: với PG292 bật AXI-Lite, loopback near-end PMA và MTU điều khiển qua thanh ghi của IP (dự án cũ đã thấy
`MODE_REG` 0x0008 bit 31 và `CONFIGURATION_RX_MTU` 0x0018); agent phần mềm kiểm lại theo PG292 bản đang dùng. PG211:
kiểm theo PG211 (Q-03).
