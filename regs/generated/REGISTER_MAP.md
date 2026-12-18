<!-- Generated from regs/tp_regs.yaml by regs/gen.py -- DO NOT EDIT -->

# REGISTER_MAP (sinh tự động)

Hợp đồng C2 v1.1. Khối `tp_regs` 64 KB, gốc mặc định `0xA0000000`. Cổng: p1 = `0x1000`, p2 = `0x2000`. Bản người đọc của hợp đồng là `docs/04_REGISTER_MAP.md`; file này sinh từ YAML để đối chiếu.

## Toàn cục

| Offset | Tên | Kiểu | Bit | Reset | Mô tả |
|---|---|---|---|---|---|
| 0x000 | `ID` | RO | 32 | `0x54505554` | Mã nhận dạng "TPUT" |
| 0x004 | `VERSION` | RO | 32 | `RTL_VERSION` | Phiên bản RTL |
| | ↳ `PATCH` |  | `[7:0]` |  |  |
| | ↳ `MINOR` |  | `[15:8]` |  |  |
| | ↳ `MAJOR` |  | `[23:16]` |  |  |
| 0x008 | `BUILD_ID` | RO | 32 | `BUILD_ID` | Unix time lúc build |
| 0x00C | `CAPS` | RO | 32 |  | Khả năng của bitstream |
| | ↳ `NPORT` |  | `[3:0]` | `2` | Số cổng |
| | ↳ `HIST_BINS` |  | `[11:4]` | `64` | Số bin histogram |
| | ↳ `SEQ_WINDOW` |  | `[19:12]` | `64` | Cửa sổ seq |
| | ↳ `RFC2544` |  | `[20]` | `1` | Có tính năng RFC 2544 |
| | ↳ `MODE_SWITCH` |  | `[21]` |  | Có đổi mode 1G/10G (theo bản) |
| | ↳ `DW` |  | `[29:24]` | `DW` | Độ rộng datapath (8 hoặc 32) |
| 0x010 | `TB_FREQ_HZ` | RO | 32 | `TB_FREQ_HZ` | Tần số danh định tb_clk (Hz) |
| 0x014 | `VARIANT` | RO | 32 |  | Bản sản phẩm |
| | ↳ `VARIANT` |  | `[7:0]` | `VARIANT` | 1 = bản 10G (PG292), 2 = bản 40G (PG211) |
| 0x018 | `TB_NOW` | RO | 64 |  | Timebase hiện tại; đọc _LO chốt _HI |
| 0x020 | `TRIAL_CTRL` | WO | 32 |  | Điều khiển trial |
| | ↳ `START` |  | `[0]` |  |  |
| | ↳ `STOP` |  | `[1]` |  |  |
| | ↳ `LEARN` |  | `[2]` |  |  |
| | ↳ `P1_TX` |  | `[8]` |  | p1 phát |
| | ↳ `P2_TX` |  | `[9]` |  | p2 phát |
| 0x024 | `TRIAL_STATUS` | RO | 32 |  | Trạng thái trial (qua CDC, xem 04 §1 lưu ý phần mềm) |
| | ↳ `BUSY` |  | `[0]` |  |  |
| | ↳ `DONE` |  | `[1]` |  |  |
| | ↳ `ABORTED` |  | `[2]` |  |  |
| | ↳ `LEARN_MODE` |  | `[3]` |  |  |
| | ↳ `REJECTED` |  | `[4]` |  | START bị từ chối do cấu hình sai |
| 0x028 | `TRIAL_ID` | RW | 32 |  | trial_id cho trial kế tiếp (ghi 0 bị bỏ qua) |
| | ↳ `TRIAL_ID` |  | `[7:0]` | `1` |  |
| 0x030 | `TRIAL_DURATION` | RW | 64 | `0x0` | Độ dài trial (tick tb_clk) |
| 0x038 | `TRIAL_LEAD` | RW | 32 | `(TB_FREQ_HZ + 999999) // 1000000` | Từ START tới start_tb (tick), mặc định ≥ 1 µs |
| 0x040 | `TRIAL_START_TB` | RO | 64 |  | start_tb của trial gần nhất |
| 0x048 | `TRIAL_END_TB` | RO | 64 |  | Timebase lúc mọi generator đã dừng |
| 0x050 | `IRQ_STATUS` | W1C | 32 |  | Trạng thái ngắt |
| | ↳ `TRIAL_DONE` |  | `[0]` |  |  |
| | ↳ `LINK_P1` |  | `[1]` |  | link p1 đổi |
| | ↳ `LINK_P2` |  | `[2]` |  | link p2 đổi |
| 0x054 | `IRQ_ENABLE` | RW | 32 |  | Bật ngắt (bit như IRQ_STATUS) |
| | ↳ `TRIAL_DONE` |  | `[0]` |  |  |
| | ↳ `LINK_P1` |  | `[1]` |  |  |
| | ↳ `LINK_P2` |  | `[2]` |  |  |
| 0x058 | `LEARN_INTERVAL` | RW | 32 | `TB_FREQ_HZ // 1000` | Khoảng giữa hai gói learning (tick) |
| 0x060 | `SCRATCH` | RW | 32 | `0x0` | Kiểm đọc/ghi |
| 0x068 | `TRIAL_PHASE2` | RW | 64 | `0x0` | Tick từ start_tb tới lúc chuyển sang RATE2_INC; 0 = tắt |

## Cổng (offset từ gốc cổng)

| Offset | Tên | Kiểu | Bit | Reset | Mô tả |
|---|---|---|---|---|---|
| +0x000 | `PORT_CTRL` | RW | 32 |  | Điều khiển cổng |
| | ↳ `ENABLE` |  | `[0]` | `0` |  |
| | ↳ `IP_VER` |  | `[1]` | `0` | 0 = IPv4, 1 = IPv6 |
| | ↳ `UDP_CSUM_V4` |  | `[2]` | `1` |  |
| | ↳ `DP_RESET` |  | `[3]` | `0` | Giữ datapath cổng ở reset (đổi mode) |
| | ↳ `RSVD_LOOPBACK` |  | `[6:4]` | `0` | Dự trữ |
| +0x004 | `PORT_STATUS` | RO+W1C | 32 |  | Trạng thái cổng |
| | ↳ `LINK_UP` |  | `[0]` |  |  |
| | ↳ `BLOCK_LOCK` |  | `[1]` |  |  |
| | ↳ `CFG_ERR` | W1C | `[2]` |  |  |
| | ↳ `GEN_ACTIVE` |  | `[3]` |  |  |
| | ↳ `MOD_PRESENT` |  | `[4]` |  |  |
| | ↳ `MOD_LOS` |  | `[5]` |  |  |
| | ↳ `MOD_INFO_VALID` |  | `[7:6]` |  | 0 = board không nối chân module, 1 = có |
| | ↳ `GEN_UNDERRUN` | W1C | `[8]` |  | Generator thiếu khung khi MAC sẵn sàng (dính, ADR-017) |
| +0x008 | `IP_SIZE` | RW | 32 |  | Kích thước gói IP 46…1600 (ngoài khoảng → CFG_ERR) |
| | ↳ `IP_SIZE` |  | `[10:0]` | `64` |  |
| +0x00C | `RATE_INC_FRAC` | RW | 32 | `0x0` | Phần lẻ 32 bit của inc (UQ8.32) |
| +0x010 | `RATE_INC_INT` | RW | 32 |  | Phần nguyên của inc |
| | ↳ `RATE_INC_INT` |  | `[7:0]` | `0` |  |
| +0x014 | `UDP_PORTS` | RW | 32 |  | Cổng UDP |
| | ↳ `DST_PORT` |  | `[15:0]` | `50000` | test_port |
| | ↳ `SRC_PORT` |  | `[31:16]` | `50001` |  |
| +0x018 | `PORT_SPEED_REQ` | RW | 32 |  | Mode yêu cầu: 0 = 1G, 1 = 10G, 2 = 40G |
| | ↳ `SPEED_REQ` |  | `[1:0]` | `1 if VARIANT == 1 else 2` |  |
| +0x01C | `PORT_SPEED_ACT` | RO | 32 |  | Mode thực tế và số lần đổi mode |
| | ↳ `SPEED_ACT` |  | `[1:0]` |  |  |
| | ↳ `CHANGE_COUNT` |  | `[31:16]` |  |  |
| +0x020 | `DST_MAC` | RW | 64 | `0x0` | MAC next-hop 48 bit (byte cuối ở bit [7:0] của _LO) |
| +0x028 | `SRC_MAC` | RW | 64 | `0x0` | MAC cổng; cũng dùng cho bộ lọc RX |
| +0x030 | `IPV4_SRC` | RW | 32 | `0x0` | IPv4 cổng; cũng là IP đích classifier kiểm |
| +0x034 | `IPV4_DST` | RW | 32 | `0x0` | IPv4 đầu bên kia |
| +0x038 | `IPV4_HDR_CSUM` | RW | 32 |  | Checksum header IPv4 cho IP_SIZE hiện tại (phần mềm tính) |
| | ↳ `CSUM` |  | `[15:0]` | `0` |  |
| +0x03C | `TOS_TTL` | RW | 32 |  | DSCP/ECN hoặc Traffic Class; TTL hoặc Hop limit |
| | ↳ `TTL` |  | `[7:0]` | `64` |  |
| | ↳ `TOS` |  | `[15:8]` | `0` |  |
| +0x040 | `IPV6_SRC` ×4 (bước 4) | RW | 32 | `0x0` | IPv6 cổng (word 0 = 32 bit cao nhất) |
| +0x050 | `IPV6_DST` ×4 (bước 4) | RW | 32 | `0x0` | IPv6 đầu bên kia |
| +0x060 | `MCAST_MAC` ×4 (bước 8) | RW | 64 | `0x0` | 4 MAC multicast được chấp nhận |
| +0x080 | `MCAST_EN` | RW | 32 |  | Bật từng MAC multicast |
| | ↳ `EN` |  | `[3:0]` | `0` |  |
| +0x084 | `CLS_TO_LINUX` | RW | 32 |  | Mask đưa loại gói lên Linux (mặc định bỏ) |
| | ↳ `MAC_MISMATCH` |  | `[0]` | `0` |  |
| | ↳ `FRAG` |  | `[1]` | `0` |  |
| | ↳ `IP_OPT` |  | `[2]` | `0` |  |
| | ↳ `WRONG_PORT` |  | `[3]` | `0` |  |
| | ↳ `BAD_MAGIC` |  | `[4]` | `0` |  |
| | ↳ `OTHER` |  | `[5]` | `0` |  |
| +0x088 | `LINE_RATE_MBPS` | RO | 32 |  | Tốc độ dây danh định ở mode hiện tại |
| +0x08C | `PORT_CLK_HZ` | RO | 32 |  | Tần số danh định txk_clk ở mode hiện tại |
| +0x090 | `HIST_OFFSET` | RW | 32 | `0x0` | Latency (tick) ứng với mép trái bin 1 |
| +0x094 | `HIST_SHIFT` | RW | 32 |  | Bề rộng bin = 2^shift tick |
| | ↳ `SHIFT` |  | `[4:0]` | `0` |  |
| +0x098 | `TX_CLK_MEAS_HZ` | RO | 32 |  | Tần số txk_clk đo được (0 = không có clock) |
| +0x09C | `RX_CLK_MEAS_HZ` | RO | 32 |  | Tần số rxk_clk đo được |
| +0x0A0 | `INJ_CTRL` | RW | 32 |  | Bộ chèn lỗi (chỉ selftest) |
| | ↳ `DROP` |  | `[0]` | `0` |  |
| | ↳ `DUP` |  | `[1]` | `0` |  |
| | ↳ `REORDER` |  | `[2]` | `0` |  |
| | ↳ `CORRUPT` |  | `[3]` | `0` |  |
| | ↳ `INJ_EN` |  | `[31]` | `0` |  |
| +0x0A4 | `INJ_DROP_N` | RW | 32 | `0x0` | Bỏ 1 gói mỗi N (0 = tắt) |
| +0x0A8 | `INJ_DUP_N` | RW | 32 | `0x0` | Nhân đôi 1 gói mỗi N |
| +0x0AC | `INJ_REORDER_N` | RW | 32 | `0x0` | Đảo 1 cặp mỗi N |
| +0x0B0 | `INJ_CORRUPT_N` | RW | 32 | `0x0` | Lật 1 bit payload mỗi N |
| +0x0B4 | `PKT_LIMIT` | RW | 64 | `0x0` | Số seq tối đa của trial (0 = không giới hạn) |
| +0x0BC | `RATE2_INC_FRAC` | RW | 32 | `0x0` | inc pha 2, phần lẻ |
| +0x0C0 | `RATE2_INC_INT` | RW | 32 |  | inc pha 2, phần nguyên |
| | ↳ `RATE2_INC_INT` |  | `[7:0]` | `0` |  |
| +0x0C4 | `BURST_N` | RW | 32 | `0x0` | Số khung mỗi chùm (0 = tắt) |
| +0x0C8 | `BURST_PERIOD` | RW | 32 | `0x0` | Chu kỳ chùm (tick) tính từ start_tb |
| +0x0CC | `BCAST_N` | RW | 32 | `0x0` | Chèn 1 khung broadcast sau mỗi N gói test (0 = tắt) |
| +0x0D0 | `SEQ_START` | RW | 32 | `0x0` | Seq của gói đầu mỗi trial |
| +0x100 | `SNAP_CTRL` | WO | 32 |  | Chốt bộ đếm vào shadow / xóa bộ đếm |
| | ↳ `SNAPSHOT` |  | `[0]` |  |  |
| | ↳ `CLEAR` |  | `[1]` |  |  |
| +0x104 | `SNAP_STATUS` | RO | 32 |  | Trạng thái snapshot |
| | ↳ `SNAP_DONE` |  | `[0]` |  |  |
| | ↳ `CLEAR_DONE` |  | `[1]` |  |  |
| | ↳ `SNAP_COUNT` |  | `[31:16]` |  |  |
| +0x200 | `TX_PKTS` | RO | 64 |  | Số seq duy nhất đã sinh trong trial |
| +0x208 | `TX_FIRST_TB` | RO | 64 |  | Timebase SOP gói đầu |
| +0x210 | `TX_LAST_TB` | RO | 64 |  | Timebase SOP gói cuối |
| +0x218 | `LEARN_TX` | RO | 64 |  | Gói learning đã phát |
| +0x220 | `SLOW_TX_PKTS` | RO | 64 |  | Gói slow path đã phát |
| +0x228 | `SLOW_TX_BYTES` | RO | 64 |  | Byte AXIS slow path đã phát |
| +0x230 | `INJ_DROP` | RO | 64 |  |  |
| +0x238 | `INJ_DUP` | RO | 64 |  |  |
| +0x240 | `INJ_REORDER` | RO | 64 |  |  |
| +0x248 | `INJ_CORRUPT` | RO | 64 |  |  |
| +0x250 | `BCAST_TX` | RO | 64 |  | Khung broadcast đã phát |
| +0x258 | `PHASE2_TB` | RO | 64 |  | Timebase lúc chuyển sang pha 2 (0 nếu không) |
| +0x300 | `RX_TOTAL` | RO | 64 |  | Mọi khung từ MAC |
| +0x308 | `RX_ERR` | RO | 64 |  |  |
| +0x310 | `PAUSE_RX` | RO | 64 |  |  |
| +0x318 | `CLS_CTRL` | RO | 64 |  |  |
| +0x320 | `CLS_MAC_MISMATCH` | RO | 64 |  |  |
| +0x328 | `CLS_FRAG` | RO | 64 |  |  |
| +0x330 | `CLS_IP_OPT` | RO | 64 |  |  |
| +0x338 | `CLS_WRONG_PORT` | RO | 64 |  |  |
| +0x340 | `CLS_BAD_MAGIC` | RO | 64 |  |  |
| +0x348 | `CLS_OTHER` | RO | 64 |  |  |
| +0x350 | `CLS_TEST` | RO | 64 |  |  |
| +0x358 | `SLOW_RX_PKTS` | RO | 64 |  |  |
| +0x360 | `SLOW_RX_OVERFLOW` | RO | 64 |  |  |
| +0x400 | `RX_PKTS` | RO | 64 |  | Gói test đúng trial_id, không learning, không broadcast |
| +0x408 | `RX_BYTES` | RO | 64 |  | Byte IP của các gói trên |
| +0x410 | `STALE` | RO | 64 |  | Sai trial_id |
| +0x418 | `LEARN_RX` | RO | 64 |  | Gói learning |
| +0x420 | `PAYLOAD_ERR` | RO | 64 |  | Payload hoặc độ dài sai |
| +0x428 | `GAP` | RO | 64 |  | Tổng khoảng hở seq |
| +0x430 | `LATE` | RO | 64 |  |  |
| +0x438 | `LATE_OLD` | RO | 64 |  |  |
| +0x440 | `DUP` | RO | 64 |  |  |
| +0x448 | `LAT_COUNT` | RO | 64 |  | = rx_good |
| +0x450 | `LAT_SUM` | RO | 64 |  | tick |
| +0x458 | `LAT_MIN_MAX` | RO | 64 |  | [31:0] min, [63:32] max (tick, bão hòa 2^32−1) |
| | ↳ `MIN` |  | `[31:0]` |  |  |
| | ↳ `MAX` |  | `[63:32]` |  |  |
| +0x460 | `JIT_COUNT` | RO | 64 |  |  |
| +0x468 | `JIT_SUM` | RO | 64 |  | tick |
| +0x470 | `JIT_MAX` | RO | 64 |  | [31:0] jitter lớn nhất (tick) |
| | ↳ `MAX` |  | `[31:0]` |  |  |
| +0x478 | `RX_FIRST_TB` | RO | 64 |  |  |
| +0x480 | `RX_LAST_TB` | RO | 64 |  |  |
| +0x488 | `BCAST_RX` | RO | 64 |  |  |
| +0x490 | `GAP_EVENTS` | RO | 64 |  | Số lần seq nhảy |
| +0x498 | `LOSS_LAST_TS` | RO | 64 |  | tx_ts của gói nhận ngay sau lần nhảy seq gần nhất |
| +0x4A0 | `IAT_MAX` | RO | 64 |  | Khoảng lớn nhất (tick) giữa SOP hai gói rx_pkts liên tiếp |
| +0x4A8 | `IAT_MAX_END_TB` | RO | 64 |  | SOP của gói kết thúc khoảng iat_max |
| +0x500 | `HIST` ×64 (bước 8) | RO | 64 |  | Bin 0 underflow, 1…62, 63 overflow |
