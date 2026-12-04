# 02 — Kiến trúc

## 1. Tổng quan

```
                          PS (Linux ARM64)
  ┌──────────────────────────────────────────────────────────────────┐
  │ tputd (Go)                                                       │
  │  ├ api       REST + WebSocket ◄── web (nhúng) / tputctl          │
  │  ├ engine    bài đo RFC 2544, chấm, kết quả JSON/CSV             │
  │  ├ portmode  mode 1G/10G, EEPROM module, link (MỘT nơi duy nhất) │
  │  ├ macdrv    driver riêng từng IP Ethernet (PG292 / PG211)       │
  │  ├ hal       UIO mmap thanh ghi + ngắt                           │
  │  └ slowpath  FIFO ↔ TAP (netns tp1, tp2)                         │
  └───────┬───────────────────────────────────────────── eth0 (GEM) ─┘
          │ AXI4-Lite + IRQ
  ┌───────▼──────────────────────────────────────────────────────────┐
  │ PL                                                               │
  │  tp_regs ── tp_timebase ── tp_trial ── tp_freqmeter              │
  │                                                                  │
  │  tp_port k (k = 1, 2), tham số DW:                               │
  │   tp_gen ─► tp_txmux ─► [C3] ─► adapter MAC ─► IP Ethernet ─► DUT│
  │               ▲                                                  │
  │   slow TX ────┘                                                  │
  │   tp_checker ◄─ tp_classifier ◄─ [C3] ◄─ adapter MAC ◄─ IP ◄─ DUT│
  │                      └─► slow RX                                 │
  └──────────────────────────────────────────────────────────────────┘
```

- Tiền tố module tự viết: `tp_`. Lõi chung nằm ở `hw/rtl/core/`, không phụ thuộc IP Ethernet nào.
- Adapter MAC (`tp_mac_pg292`, `tp_mac_pg211`) chuyển giao diện riêng của IP sang giao diện chung C3 (§8).
- Tham số build của lõi: `DW` (byte/beat: 8 hoặc 32), `NPORT` (2), `TB_FREQ_HZ` danh định.

## 2. Miền clock

| Miền | Nguồn | Bản 10G | Bản 40G | Dùng cho |
|---|---|---|---|---|
| `axil_clk` | PS `pl_clk0` | 100 MHz | 100 MHz | AXI-Lite, slow path phía PS |
| `tb_clk` | Clock tham chiếu cố định (refclk GT qua BUFG_GT hoặc dao động riêng), **không đổi khi đổi mode** | 156,25 MHz (đề xuất) | theo board (Q-05) | Timebase, trial engine |
| `txk_clk` | Clock người dùng TX của cổng k từ IP | 156,25 MHz ở 10G; 1G: Q-02 | Q-03 | tp_gen, tp_txmux |
| `rxk_clk` | Clock người dùng RX của cổng k (có thể khác TX) | như trên | Q-03 | tp_classifier, tp_checker |

Quy tắc CDC (bài học từ dự án cũ):
- Timebase 64 bit sang miền cổng bằng mã Gray qua `xpm_cdc_array_single` kèm `set_bus_skew` (XPM_CDC_GRAY chỉ tới
  32 bit). Giá trị lấy mẫu lệch ≤ 1 tick; kiểm bằng cosim.
- Thanh ghi cấu hình sang miền cổng: chỉ đổi khi cổng rảnh; chuyển bằng handshake XPM kèm cờ "cấu hình hợp lệ".
- Bộ đếm về miền AXI: snapshot ở miền nguồn vào shadow, handshake báo xong, PS đọc shadow.
- Mọi flip-flop của kênh CDC tự viết có giá trị khởi động (INIT) xác định; mô phỏng phải chạy cả với XPM thật (xsim),
  không chỉ mô hình XPM đơn giản (bài học: lỗi lần truyền đầu chỉ lộ ra với XPM thật).
- XDC: chỉ `set_max_delay -datapath_only` có **cả `-from` và `-to`** cho từng đường CDC; không dùng `set_clock_groups`.
  CI kiểm log không có cảnh báo `Constraints 18-540`.
- Trạng thái trial đi qua CDC về miền AXI nên có độ trễ vài trăm ns sau START: phần mềm phải chờ thấy `BUSY` hoặc
  `START_TB` đổi rồi mới chờ `DONE` (`04` §1).

## 3. Đường TX của một cổng

### 3.1 tp_gen

Hai pha:
1. **Build** (đi trước): ghép template header (PS nạp) + test header (trừ timestamp) + payload xorshift từ seq; tính
   tổng một bù từng phần của UDP checksum, **chưa gồm** 8 byte timestamp.
2. **Emit**: khi shaper cho phép và mux cấp quyền, lấy `ts` = timebase tại chu kỳ handshake beat SOP với MAC; checksum
   cuối = bù của (tổng từng phần + 4 word 16 bit của `ts`). Chèn `ts` và checksum vào luồng.

Yêu cầu theo độ rộng:

| | `DW` = 8 | `DW` = 32 |
|---|---|---|
| Khung nhỏ nhất (60 B AXIS) | 8 beat | 2 beat |
| Vị trí checksum UDP (v4 / v6) | beat 5 / beat 7 | beat 1 / beat 1 |
| Vị trí `tx_ts` (v4 / v6) | beat 6–7 / beat 8–9 | beat 1 / beat 2 |
| Payload cần sinh mỗi chu kỳ | 8 B (1 word xorshift) | 32 B (4 word xorshift) |
| Thời gian từ SOP tới lúc cần checksum | ≥ 5 chu kỳ | **1 chu kỳ** |

- Ở `DW` = 32, checksum phải sẵn sàng ngay chu kỳ sau SOP. Thiết kế cụ thể (cộng một chu kỳ, hay tính trước cho nhiều
  giá trị `ts` ứng viên) do agent RTL TX chọn và ghi ADR; ràng buộc: `tx_ts` trong gói và `ts` dùng tính checksum
  **luôn bằng nhau**, và lệch so với handshake SOP là hằng số ≤ 1 tick (REQ-024).
- xorshift là ánh xạ tuyến tính trên GF(2): word thứ i = Mⁱ·state₀. Có thể tính 4 word song song bằng ma trận nhảy
  thay vì nối 4 bước liên tiếp.
- Payload bắt đầu ở byte 58 (v4) / 78 (v6) của khung; độ lệch trong beat = `58 mod DW`, `78 mod DW`.
- Nguồn TX không có skid buffer giữa generator và MAC: `tready` của MAC đi thẳng về nguồn đang được chọn, để handshake
  SOP của generator chính là chu kỳ MAC nhận SOP (bài học I-13 của dự án cũ).
- Một khi đã phát SOP, `tvalid` giữ liên tục tới `tlast` (MAC yêu cầu không ngắt quãng trong khung).
- Khối tính trước (lookahead) phải theo kịp cả khi chèn lỗi drop dày; nếu không theo kịp ở một cấu hình chèn lỗi thì
  chỉ được phép ở selftest và phải ghi rõ.

### 3.2 Shaper

- Credit tính bằng **byte L1**: `wire_bytes = ip_size + 38` (14 header + 4 FCS + 8 preamble + 12 IFG).
- Mỗi chu kỳ `txk_clk`: `credit += inc`, `inc` dạng UQ8.32. Phần mềm tính
  `inc = rate_pct/100 × LINE_RATE_BPS / 8 / PORT_CLK_HZ`. Ví dụ ở 100 %: 10G/156,25 MHz → 8,0; 40G/156,25 MHz → 32,0.
- `credit ≥ wire_bytes` thì cho SOP, trừ `wire_bytes`. Giới hạn `credit ≤ 2 × wire_bytes`.
- Credit khởi tạo = `wire_bytes + 2·DW` để ở 100 % shaper không chậm hơn MAC một chu kỳ (bài học I-19).
- Ở 100 % shaper luôn cho phép; MAC là bên giới hạn.
- Phần mềm dùng `PORT_CLK_HZ` **đo được** (`04` §2) khi tính tốc độ thực để báo cáo, và `PORT_CLK_HZ` danh định khi
  tính `inc`.

### 3.3 Bộ chèn lỗi (selftest)

Chỉ bật khi `INJ_CTRL.INJ_EN = 1`. Quy tắc (giữ từ dự án cũ, đã kiểm bằng mô hình):
- Mỗi loại có bộ đếm modulo N riêng theo seq; seq bị chèn khi `seq mod N = N − 1`.
- Trùng nhiều loại: chỉ áp dụng loại ưu tiên cao nhất `drop > dup > reorder > corrupt`; loại khác không áp dụng, không đếm.
- Reorder đảo cặp (n, n+1); n+1 không bị chèn loại nào khác. Hết thời gian giữa cặp reorder hay giữa bản gốc/bản dup
  thì phát nốt cho trọn. Không chèn lỗi trong learning. Corrupt bỏ qua gói payload rỗng.
- `tx_pkts` đếm số seq duy nhất được sinh; khung ra dây = `tx_pkts − inj_drop + inj_dup`.
- Kỳ vọng phía nhận: `lost = inj_drop + inj_corrupt`, `dup = inj_dup`, `late = inj_reorder`, `payload_err = inj_corrupt`.
- Bộ thông số selftest dùng các N đôi một nguyên tố cùng nhau (ví dụ 1000, 5003, 7001, 2999) để cả bốn loại xảy ra.

### 3.4 tp_txmux

- Hai nguồn: generator và slow TX. Chuyển ở ranh giới gói, slow path ưu tiên. Đếm `slow_tx_pkts`, `slow_tx_bytes`.
- Không làm mất hay cắt gói. Nguồn slow TX phải đi qua FIFO ở **chế độ packet** để không đứt `tvalid` giữa khung.

## 4. Đường RX của một cổng

### 4.1 tp_classifier

Phân loại có điều kiện theo các byte đầu khung, **chốt ở EOP** (lỗi FCS chỉ biết ở beat cuối). Byte cần xét nằm trong
66 byte đầu (IPv6: `info` ở byte 64–65), tức 9 beat ở `DW` = 8, 3 beat ở `DW` = 32.

| # | Điều kiện | Loại | Đích |
|---|---|---|---|
| 1 | `tuser` báo lỗi ở beat cuối (FCS, khung lỗi) | `rx_err` | Bỏ (luôn) |
| 2 | EtherType 0x8808 (khung điều khiển MAC, gồm PAUSE), **bất kể MAC đích** | `pause` (đếm `pause_rx`) | Bỏ |
| 3 | MAC đích ∉ {MAC cổng, broadcast, 4 multicast} | `mac_mismatch` | Bỏ hoặc Linux theo mask |
| 4 | EtherType 0x0806 (ARP) | `ctrl` | Linux (luôn) |
| 5 | IPv4 proto 1, hoặc IPv6 next header 58 | `ctrl` | Linux (luôn) |
| 6 | IPv4 MF = 1 hoặc offset ≠ 0, hoặc IPv6 next header 44 | `frag` | Bỏ hoặc Linux theo mask |
| 7 | IPv4 IHL ≠ 5, hoặc IPv6 next header là extension (0, 43, 60, …) | `ip_opt` | Bỏ hoặc Linux theo mask |
| 8 | UDP, IP đích = IP cổng (đúng phiên bản bài đo), dst port = `test_port` | → xét 9 | — |
| 8b | UDP tới IP cổng nhưng sai port | `wrong_port` | Bỏ hoặc Linux theo mask |
| 9 | magic = 0x5450 và hdr_ver = 1 | `test` (MAC đích broadcast → `bcast_rx`, không vào checker) | Checker |
| 9b | sai magic hoặc hdr_ver | `bad_magic` | Bỏ hoặc Linux theo mask |
| 10 | Còn lại | `other` | Bỏ hoặc Linux theo mask |

- Mask `CLS_TO_LINUX` mỗi loại "khác" một bit, mặc định bỏ. Bộ đếm theo loại luôn tăng.
- Dữ liệu lên Linux ghi tạm vào bộ đệm có commit/hủy ở EOP (`tp_slow_rx_buf`), vì FIFO memory-mapped của Xilinx không
  hủy được gói ghi dở. Đầy thì bỏ cả gói và tăng `slow_rx_overflow`.
- Gói được nhận diện theo **nội dung**, không theo độ dài (ARP 60 B có cùng độ dài khung test IPv4 46 B).

### 4.2 tp_checker

Với gói `test` (không broadcast), theo thứ tự:
1. Cờ learning → `learn_rx`, không tính gì khác (xét **trước** `trial_id`, vì gói learning luôn có `trial_id` = 0).
2. `trial_id` ≠ trial hiện tại → `stale`.
3. Độ dài khung ≠ `IP total length + 14`, hoặc payload sai → `payload_err` (vẫn tính `rx_pkts`, không "good", không
   tham gia phân tích seq và latency).
4. Seq, với `max_seq` và bitmap cửa sổ W = 64, so sánh serial 32 bit:
   - `seq = max+1` → đúng thứ tự.
   - `seq > max+1` → `gap += seq − max − 1`, `gap_events += 1`, `loss_last_ts = tx_ts`, `max = seq`.
   - `max − W < seq ≤ max`: bit đã set → `dup`; chưa → `late`, set bit.
   - `seq ≤ max − W` → `late_old`.
   - Gói đầu tiên của trial khởi tạo `max = seq − 1` từ giá trị seq bắt đầu (`SEQ_START`, mặc định 0).
5. Latency = `ts_rx − ts_tx` (âm thì kẹp 0, vẫn tính); cập nhật min/max/sum/count, histogram, jitter. Gói `dup` không
   tính latency. Do đó `lat_count = rx_good`.
6. Cập nhật `rx_first_tb`, `rx_last_tb`, `iat_max`, `iat_max_end_tb`.

Ở `DW` = 32 checker phải nhận **một gói mỗi 2 chu kỳ** liên tục: cập nhật bitmap, histogram (đọc-sửa-ghi BRAM có
forwarding khi hai gói liên tiếp cùng bin), min/max/sum phải pipeline theo nhịp này.

**Công thức chấm** (dùng thống nhất trong RTL, mô hình, phần mềm):

```
rx_good  = rx_pkts − dup − payload_err
lost     = tx_pkts − rx_good          (tx_pkts từ cổng phát)
loss_pct = 100 × lost / tx_pkts
```

`lost < 0` → cờ `anomaly`.

### 4.3 Quy tắc chi tiết (chuẩn hóa từ mô hình tham chiếu M1)

Mô hình M1 phải chọn cụ thể các điểm dưới đây; chúng là một phần của spec. RTL và phần mềm làm đúng như vậy. Mã điểm
giữ như `model/README.md` để tra chéo.

Checker:

| # | Quy tắc |
|---|---|
| C-1 | Sau CLEAR: `max_seq = SEQ_START − 1`, bitmap rỗng. Gói đầu mất → `gap`; về muộn sau đó → `late` |
| C-2 | Bit i của bitmap = đã thấy `max_seq − i`, i = 0…63; `seq = max − 64` là `late_old` |
| C-3 | Hiệu serial đúng bằng 2³¹ coi là âm (`late_old`) |
| C-4 | `rx_bytes` = (độ dài khung AXIS − 14) của mọi gói tính vào `rx_pkts` (gồm `dup`, `payload_err`) |
| C-5 | `rx_first_tb`, `rx_last_tb`, `iat_max` tính trên mọi gói tính vào `rx_pkts`; `iat_max` chỉ cập nhật khi lớn hơn hẳn |
| C-6 | Latency âm kẹp 0, vẫn tính vào count/sum/histogram/jitter |
| C-7 | `lat_min`, `lat_max`, `jit_max` bão hòa 2³²−1; `lat_sum`, `jit_sum` 64 bit không bão hòa; jitter tính trên latency chưa bão hòa |
| C-8 | `lat_min` sau CLEAR = 0xFFFF_FFFF; phần mềm dựa vào `lat_count = 0` để biết chưa có mẫu |
| C-9 | Jitter = \|lat(n) − lat(n−1)\| giữa hai gói good liên tiếp theo thứ tự nhận (gồm `late`, `late_old`); `jit_count = lat_count − 1` (khi `lat_count ≥ 1`) |
| C-10 | Độ dài khung AXIS ≠ `IP total length + 14` (v6: `payload length + 54`) → `payload_err`; payload so với xorshift của seq trong gói, độ dài theo header |

Classifier:

| # | Quy tắc |
|---|---|
| L-1 | Hàng 8/8b chỉ áp khi phiên bản IP của khung = `PORT_CTRL.IP_VER` và IP đích = IP cổng; UDP khác → `other` |
| L-2 | ARP, ICMP, ICMPv6 không xét IP đích: luôn `ctrl` → Linux (sau kiểm MAC đích) |
| L-3 | IPv6 next header {0, 43, 50, 51, 60, 135, 139, 140, 253, 254} → `ip_opt`; 44 → `frag`; 58 → `ctrl` |
| L-4 | IPv4 có version ≠ 4, gói IP cụt, khung VLAN, EtherType lạ → `other` |
| L-5 | UDP đúng IP/port nhưng quá ngắn để có test header → `bad_magic` |
| L-6 | `cls_test` đếm cả gói test broadcast (gói đó đồng thời tăng `bcast_rx`) |
| L-7 | Khung EtherType 0x8808 đếm `pause_rx` trước khi kiểm MAC đích (hàng 2), để PAUSE gửi tới `01:80:c2:00:00:01` vẫn được đếm |

TX (shaper, chèn lỗi, generator):

| # | Quy tắc |
|---|---|
| T-1 | `inc` làm tròn gần nhất (nửa lên) |
| T-2 | Mỗi chu kỳ: `credit = min(credit + inc, 2·wire)` rồi xét `credit ≥ wire`; chu kỳ `start_tb` không cộng (SOP đầu đúng ở `start_tb`) |
| T-3 | Chèn lỗi chọn theo giá trị seq (`seq mod N = N − 1`), kể cả khi `SEQ_START ≠ 0` |
| T-4 | Seq bị drop vẫn tính `tx_pkts` và `PKT_LIMIT`, không chiếm thời gian hay credit |
| T-5 | Bản dup phát ngay sau bản gốc, có `tx_ts` và checksum của chính nó |
| T-6 | Reorder (n, n+1) phát n+1 trước; nếu n là seq cuối theo `PKT_LIMIT` thì không đảo, không đếm |
| T-7 | Corrupt lật bit 0 của byte payload đầu tiên, sau khi tính checksum |
| T-8 | Không sinh seq mới sau `start_tb + DURATION`; cặp dup/reorder đang dở thì phát nốt |
| T-9 | Seq chỉ được sinh ở chu kỳ có quyền phát, nên không có seq "đã sinh mà chưa phát" khi trial dừng |
| T-10 | Khung broadcast chèn trước seq có chỉ số k·`BCAST_N` (k ≥ 1, đếm từ đầu trial), mang seq đó; không tính `tx_pkts`/`PKT_LIMIT`; không bị chèn lỗi; dùng credit shaper; tính vào `BURST_N` |
| T-11 | Đầu mỗi `BURST_PERIOD` đặt lại bộ đếm khung của chùm; credit không đặt lại; mọi khung (gồm broadcast, dup) tính vào `BURST_N` |
| T-12 | `phase2_tb` = tick đầu tiên ≥ `start_tb + PHASE2`; từ chu kỳ đó dùng `RATE2_INC` |
| T-13 | Learning: gói đầu ở `start_tb`, sau đó mỗi `LEARN_INTERVAL`; seq từ `SEQ_START`; `trial_id` = 0; không shaper, không chèn lỗi, không broadcast |
| T-14 | `tx_first_tb`, `tx_last_tb` = SOP khung test đầu/cuối (gồm dup, không gồm broadcast, learning) |

## 5. Timebase, trial, đo tần số

- `tp_timebase`: bộ đếm 64 bit ở `tb_clk`; `TB_FREQ_HZ` đọc ở thanh ghi.
- `tp_trial` (miền `tb_clk`): START kèm mask cổng phát, `DURATION`, `PKT_LIMIT`, `PHASE2`, chế độ chùm. Generator chờ tới
  `start_tb` (≥ `TRIAL_LEAD` trong tương lai) để cùng bắt đầu. Hết `duration` hoặc đủ `PKT_LIMIT` → dừng sau gói đang
  phát, DONE, ngắt. STOP dừng sớm.
- Learning dùng trial engine với cờ LEARN: bỏ qua shaper, mỗi `LEARN_INTERVAL` tick một gói, `trial_id` = 0. Phần mềm nạp
  `RATE_INC` của lần thử trước khi learning mà không ảnh hưởng learning.
- `tp_freqmeter`: mỗi cổng đếm số chu kỳ `txk_clk` và `rxk_clk` trong một cửa sổ cố định của `tb_clk`, báo tần số đo
  được (Hz). Dùng để phát hiện mode sai, clock chưa chạy, và để báo cáo tốc độ thực.

## 6. Mode cổng (bản 10G: 1G/10G)

- Thanh ghi `PORT_SPEED_REQ` (ghi) và `PORT_SPEED_ACT` (đọc) mỗi cổng (`04` §2). Bản 40G chỉ có 40G.
- Trình tự đổi mode, do **một mô-đun phần mềm duy nhất** (`portmode`) thực hiện:
  1. Kiểm không có trial/bài đo/selftest trên máy (khóa toàn cục của daemon).
  2. `PORT_CTRL.DP_RESET = 1` (giữ datapath của cổng ở reset).
  3. Ghi `PORT_SPEED_REQ`; adapter MAC và/hoặc driver `macdrv` cấu hình IP sang mode mới (cách cụ thể với PG292: Q-01).
  4. Chờ clock cổng ổn định (`tp_freqmeter` khớp danh định ± 200 ppm) và link up (tối đa 5 s).
  5. `DP_RESET = 0`. Đọc `PORT_SPEED_ACT`, `LINE_RATE_MBPS`, `PORT_CLK_HZ` để tính lại mọi tham số.
- Tự chọn mode (ADR-005): đọc EEPROM module (SFF-8472: byte 3–10 mã chuẩn, byte 12 tốc độ danh định) nếu board có I2C;
  không có thì thử 10G, chờ link 3 s, không lên thì thử 1G; người dùng ghi đè (`auto` / `10g` / `1g`).
- Timebase không đổi khi đổi mode, nên mọi độ dài trial và latency vẫn đúng đơn vị.

## 7. Kênh PS–PL

| Khối | IP | Ghi chú |
|---|---|---|
| Thanh ghi tp | AXI-Lite tự viết (`tp_regs`) | 64 KB |
| MAC cổng 1, 2 | AXI-Lite của IP Ethernet | Theo PG292 / PG211; driver trong `macdrv` |
| Slow path cổng 1, 2 | `axi_fifo_mm_s` (PG080) + FIFO async chế độ packet + chuyển độ rộng | Mỗi chiều ≥ 8 KB |
| Module quang | I2C của PS hoặc AXI IIC; GPIO cho MOD_ABS/LOS/TX_DISABLE nếu có | Theo board (Q-04) |
| Ngắt | `pl_ps_irq0` | trial done, slow RX (× 2), link change |

Bản đồ địa chỉ đề xuất: `04` §4.

## 8. Giao diện lõi ↔ adapter MAC (hợp đồng C3)

Mỗi cổng, mỗi chiều, là AXI4-Stream với độ rộng `DW` byte. Lõi chỉ thấy giao diện này; mọi khác biệt của IP nằm trong
adapter.

### 8.1 TX (lõi → adapter), miền `txk_clk`

| Tín hiệu | Độ rộng | Quy ước |
|---|---|---|
| `tx_tdata` | 8·DW | Byte 0 của khung ở `tdata[7:0]` |
| `tx_tkeep` | DW | Toàn 1 ở mọi beat trừ beat cuối; beat cuối là dãy 1 liên tục từ bit 0 |
| `tx_tlast` | 1 | Beat cuối khung |
| `tx_tvalid` | 1 | Từ SOP tới `tlast` giữ liên tục 1 (lõi bảo đảm) |
| `tx_tready` | 1 | Do adapter/MAC; có thể xuống bất kỳ lúc nào |

- Khung không có FCS (MAC thêm), không có preamble. Độ dài khung AXIS 60…1614 B (lõi không phát khung < 60 B; slow path
  ngắn hơn thì adapter/MAC tự đệm theo cấu hình IP — adapter phải bảo đảm khung ra dây ≥ 64 B).
- **Một khung mỗi beat tối đa** (không xếp hai khung vào một beat). Nếu IP dùng giao diện xếp chồng (straddle) hoặc LBUS,
  adapter chuyển đổi.

### 8.2 RX (adapter → lõi), miền `rxk_clk`

| Tín hiệu | Độ rộng | Quy ước |
|---|---|---|
| `rx_tdata`, `rx_tkeep`, `rx_tlast` | như TX | |
| `rx_tvalid` | 1 | **Có thể ngắt quãng trong khung**; không có `tready` (lõi luôn nhận) |
| `rx_tuser` | 1 | 1 ở beat cuối = khung lỗi (FCS, mã sai, quá dài…) |

### 8.3 Tín hiệu bên cạnh

| Tín hiệu | Hướng | Ý nghĩa |
|---|---|---|
| `link_up`, `block_lock` | adapter → lõi | Trạng thái link (40G: `block_lock` = mọi lane đã khóa và đã căn chỉnh) |
| `speed_act[1:0]` | adapter → lõi | Mode thực tế: 0 = 1G, 1 = 10G, 2 = 40G |
| `speed_req[1:0]` | lõi → adapter | Mode yêu cầu (bản 10G) |
| `dp_reset` | lõi → adapter | Reset datapath cổng khi đổi mode |
| `stat_rx_pause` | adapter → lõi | Xung khi MAC nhận PAUSE (nếu IP cung cấp; không thì 0, lõi đếm theo EtherType) |
| `pma_loopback` | lõi → adapter | Dự trữ; mặc định loopback điều khiển qua thanh ghi của IP từ `macdrv` |

### 8.4 Mô hình adapter cho mô phỏng

Agent tích hợp cung cấp `tp_mac_model` (SystemVerilog, chỉ mô phỏng) cho cả hai `DW`: `tready` theo nhịp IFG/preamble đúng
line rate cấu hình, độ trễ cố định, `rx_tvalid` có thể ngắt quãng ngẫu nhiên, chèn lỗi FCS. Mọi testbench của lõi dùng mô
hình này.

## 9. Phần mềm

```
sw/
  cmd/tputd/          daemon (API, web nhúng)
  cmd/tputctl/        CLI, client của API
  internal/regs/      hằng thanh ghi sinh từ regs/tp_regs.yaml
  internal/hal/       UIO mmap, đọc/ghi 32/64, chờ ngắt; interface có bản giả
  internal/macdrv/    driver IP Ethernet: pg292, pg211 (loopback, MTU, thống kê, mode)
  internal/portmode/  mode cổng, EEPROM module, auto-detect — nơi DUY NHẤT đổi mode
  internal/port/      cấu hình cổng, template, checksum header, inc, link
  internal/trial/     điều khiển một lần thử qua thanh ghi (chờ BUSY rồi DONE, snapshot, đọc)
  internal/slowpath/  TAP + netns, bridge FIFO↔TAP, resolve/apply, neighbor, ICMP PTB
  internal/engine/    các bài đo RFC 2544, lịch, chấm, trạng thái
  internal/result/    mô hình kết quả, JSON, CSV, lưu trữ, kiểm nhất quán
  internal/api/       REST + WebSocket + xác thực
  internal/sim/       HAL giả mô phỏng thanh ghi + mô hình DUT
web/                  tài nguyên tĩnh, nhúng bằng go:embed
```

- `hal` là interface (`Read32/Write32/Read64/WaitIRQ`); engine chỉ dùng qua `port`/`trial`, nên test được bằng `sim`.
- Slow path: mỗi FIFO một goroutine RX (chờ ngắt UIO → `write(tapfd)`) và một goroutine TX (`read(tapfd)` → FIFO).
- TAP tạo ở netns gốc rồi chuyển vào `tp1`/`tp2`; thao tác netns qua netlink handle (`vishvananda/netlink`, `netns`).
- Cấu hình bền vững: `/etc/tputd/tputd.json`. Kết quả: `/var/lib/tputd/results/<test_id>/`.
- Daemon có khóa toàn cục: một thời điểm chỉ một trong {bài đo, selftest, hiệu chuẩn, đổi mode}.
