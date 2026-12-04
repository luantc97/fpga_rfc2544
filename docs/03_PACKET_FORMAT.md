# 03 — Định dạng gói test (hợp đồng C1)

Phiên bản hợp đồng: **C1 v1.0**. Đổi nội dung file này = ADR + chủ dự án duyệt.

Mọi trường nhiều byte là **big-endian**. Trên AXI4-Stream (`DW` byte/beat), **byte 0 của khung ở `tdata[7:0]`**, byte
`DW−1` ở bit cao nhất. FCS do MAC thêm (TX) và bỏ (RX): luồng AXIS không chứa FCS.

`ip_size` = tổng độ dài gói IP (gồm header IP). Khung AXIS = `ip_size + 14`. Khung Ethernet gồm FCS = `ip_size + 18`.
Chiếm chỗ trên dây (gồm preamble 8 B + IFG 12 B) = `ip_size + 38`.
Khoảng hợp lệ: IPv4 46…1600 (payload ≥ 2 B), IPv6 64…1600 (payload ≥ 0 B).

## 1. UDP/IPv4

| Offset khung | Độ dài | Trường | Giá trị |
|---|---|---|---|
| 0 | 6 | MAC đích | MAC next-hop (đã apply) |
| 6 | 6 | MAC nguồn | MAC cổng |
| 12 | 2 | EtherType | 0x0800 |
| 14 | 1 | Version/IHL | 0x45 |
| 15 | 1 | DSCP/ECN | cấu hình, mặc định 0x00 |
| 16 | 2 | Total length | `ip_size` |
| 18 | 2 | Identification | 0x0000 |
| 20 | 2 | Flags/Fragment | 0x4000 (DF) |
| 22 | 1 | TTL | cấu hình, mặc định 64 |
| 23 | 1 | Protocol | 17 |
| 24 | 2 | Header checksum | phần mềm tính cho mỗi `ip_size` (header là hằng) |
| 26 | 4 | IP nguồn | IP cổng phát |
| 30 | 4 | IP đích | IP cổng nhận |
| 34 | 2 | UDP src port | cấu hình, mặc định 50001 |
| 36 | 2 | UDP dst port | `test_port`, mặc định 50000 |
| 38 | 2 | UDP length | `ip_size − 20` |
| 40 | 2 | UDP checksum | phần cứng tính (§4) |
| 42 | 16 | Test header | §3 |
| 58 | `ip_size − 44` | Payload | §5 |

## 2. UDP/IPv6

| Offset khung | Độ dài | Trường | Giá trị |
|---|---|---|---|
| 0 | 14 | Ethernet | như IPv4, EtherType 0x86DD |
| 14 | 4 | Ver/TC/Flow | version 6, TC cấu hình (mặc định 0), flow label 0 |
| 18 | 2 | Payload length | `ip_size − 40` |
| 20 | 1 | Next header | 17 |
| 21 | 1 | Hop limit | cấu hình, mặc định 64 |
| 22 | 16 | IP nguồn | IPv6 cổng phát |
| 38 | 16 | IP đích | IPv6 cổng nhận |
| 54 | 2 | UDP src port | 50001 |
| 56 | 2 | UDP dst port | `test_port` |
| 58 | 2 | UDP length | `ip_size − 40` |
| 60 | 2 | UDP checksum | phần cứng tính (§4), bắt buộc |
| 62 | 16 | Test header | §3 |
| 78 | `ip_size − 64` | Payload | §5 |

## 3. Test header (16 B)

| Offset | Độ dài | Trường | Mô tả |
|---|---|---|---|
| 0 | 2 | magic | 0x5450 ("TP") |
| 2 | 2 | info | `[15:12]` hdr_ver = 1; `[11:10]` dự trữ (phát 0, nhận bỏ qua; dành cho `stream_id`); `[9]` src_port (0 = p1, 1 = p2); `[8]` learning; `[7:0]` trial_id |
| 4 | 4 | seq | số thứ tự 32 bit, bắt đầu từ `SEQ_START` (mặc định 0) mỗi trial, tăng 1 mỗi gói duy nhất, **quay vòng mod 2³²** |
| 8 | 8 | tx_ts | timebase tại chu kỳ MAC nhận beat SOP |

- `trial_id` = 0 dành cho learning. Trial dùng 1…255, quay vòng bỏ qua 0.
- Seq quay vòng là bình thường ở 40G: khung 64 B ở 100 % là 59,5 triệu khung/s, 2³² seq hết sau khoảng 72 s. Checker
  dùng số học serial (ADR-013). `SEQ_START` (thanh ghi debug) cho phép mô phỏng kiểm quay vòng mà không cần chạy 72 s.

## 4. UDP checksum

- RFC 768 / RFC 8200: tổng bù một trên pseudo-header + UDP header (checksum = 0) + test header + payload.
- Kết quả 0x0000 thì phát 0xFFFF.
- IPv4: bit `PORT_CTRL.UDP_CSUM_V4` (mặc định 1); bằng 0 thì phát 0x0000.
- Phần cứng: tổng từng phần (gồm pseudo-header) tính ở pha build, **không gồm 8 byte `tx_ts`**; ở pha emit cộng thêm
  4 word 16 bit của `tx_ts` rồi lấy bù (`02` §3.1).
- Phía nhận v1 không kiểm UDP checksum; toàn vẹn dựa vào FCS và kiểm payload.

## 5. Payload

**xorshift64** (Marsaglia, dịch 13, 7, 17), xác định hoàn toàn từ `seq`:

```
state0 = (seq << 32) | (~seq & 0xFFFFFFFF)        // 64 bit, không bao giờ bằng 0
step(x): x ^= x << 13; x ^= x >> 7; x ^= x << 17   // mod 2^64
word[i] = step^(i+1)(state0),  i = 0, 1, 2, ...
payload_byte[k] = byte (k mod 8) của word[k / 8], big-endian (byte 0 = bit 63:56)
```

Payload bắt đầu ở byte 58 (IPv4) / 78 (IPv6) của khung. Vị trí trong beat:

| | `DW` = 8 | `DW` = 32 |
|---|---|---|
| IPv4: beat / lệch | 7 / 2 | 1 / 26 |
| IPv6: beat / lệch | 9 / 6 | 2 / 14 |

Kiểm tra nhanh:
- `seq = 0` → 16 byte đầu: `3f81e3c0c1801fc0 13f04ffefc02efff`
- `seq = 1` → 16 byte đầu: `7f03c78183023f81 27e01ef9f007fbbe`

## 6. Vector chuẩn (golden)

Thông số chung: MAC nguồn `02:00:00:00:00:01`, MAC đích `02:00:00:00:00:02`, src port 50001, dst port 50000,
`seq = 1`, `tx_ts = 0x1000`, `trial_id = 1`, learning = 0, src_port = 0.
Hai vector dưới đây đã được kiểm lại độc lập bằng một script Python ngắn khi viết tài liệu này (04/12/2026).

**V4-64-A**: IPv4 10.0.1.10 → 10.0.2.10, `ip_size = 64` (khung AXIS 78 B). Theo `DW` = 8, mỗi dòng một beat:

```
 0: 02 00 00 00 00 02 02 00
 1: 00 00 00 01 08 00 45 00
 2: 00 40 00 00 40 00 40 11
 3: 23 9a 0a 00 01 0a 0a 00
 4: 02 0a c3 51 c3 50 00 2c
 5: 74 78 54 50 10 01 00 00
 6: 00 01 00 00 00 00 00 00
 7: 10 00 7f 03 c7 81 83 02
 8: 3f 81 27 e0 1e f9 f0 07
 9: fb be 99 06 a4 65
```

Theo `DW` = 32:

```
 0: 02 00 00 00 00 02 02 00 00 00 00 01 08 00 45 00 00 40 00 00 40 00 40 11 23 9a 0a 00 01 0a 0a 00
 1: 02 0a c3 51 c3 50 00 2c 74 78 54 50 10 01 00 00 00 01 00 00 00 00 00 00 10 00 7f 03 c7 81 83 02
 2: 3f 81 27 e0 1e f9 f0 07 fb be 99 06 a4 65
```

**V6-64-A**: IPv6 fd00:1::10 → fd00:2::10, `ip_size = 64` (payload 0 byte). Theo `DW` = 8:

```
 0: 02 00 00 00 00 02 02 00
 1: 00 00 00 01 86 dd 60 00
 2: 00 00 00 18 11 40 fd 00
 3: 00 01 00 00 00 00 00 00
 4: 00 00 00 00 00 10 fd 00
 5: 00 02 00 00 00 00 00 00
 6: 00 00 00 00 00 10 c3 51
 7: c3 50 00 18 0a a5 54 50
 8: 10 01 00 00 00 01 00 00
 9: 00 00 00 00 10 00
```

Theo `DW` = 32:

```
 0: 02 00 00 00 00 02 02 00 00 00 00 01 86 dd 60 00 00 00 00 18 11 40 fd 00 00 01 00 00 00 00 00 00
 1: 00 00 00 00 00 10 fd 00 00 02 00 00 00 00 00 00 00 00 00 00 00 10 c3 51 c3 50 00 18 0a a5 54 50
 2: 10 01 00 00 00 01 00 00 00 00 00 00 10 00
```

Mô hình tham chiếu **phải** tái tạo chính xác các vector này trước khi sinh vector khác. Phát hiện vector ở đây sai:
ghi `Q-xx`, báo agent quản lý, không tự sửa.

Định dạng file vector (do agent mô hình sinh, `vectors/`): mỗi dòng một beat, `tdata` hex (byte 0 bên trái như trên),
`tkeep` hex, `tlast`, `tuser`; kèm file kỳ vọng bộ đếm dạng JSON. Mỗi kịch bản sinh cho cả `DW` = 8 và 32.

## 7. Giới hạn lý thuyết

Công thức: `pps = R_L1 / (8 × (ip_size + 38))`, `R_IP = R_L1 × ip_size / (ip_size + 38)`.

| ip_size | Khung (FCS) | Trên dây | pps @1G | pps @10G | pps @40G | IP Mb/s @10G |
|---|---|---|---|---|---|---|
| 46 (chỉ IPv4) | 64 | 84 | 1 488 095 | 14 880 952 | 59 523 810 | 5 476,2 |
| 64 | 82 | 102 | 1 225 490 | 12 254 902 | 49 019 608 | 6 274,5 |
| 110 | 128 | 148 | 844 595 | 8 445 946 | 33 783 784 | 7 432,4 |
| 238 | 256 | 276 | 452 899 | 4 528 986 | 18 115 942 | 8 623,2 |
| 494 | 512 | 532 | 234 962 | 2 349 624 | 9 398 496 | 9 285,7 |
| 1006 | 1024 | 1044 | 119 732 | 1 197 318 | 4 789 272 | 9 636,0 |
| 1262 | 1280 | 1300 | 96 154 | 961 538 | 3 846 154 | 9 707,7 |
| 1500 | 1518 | 1538 | 81 274 | 812 744 | 3 250 975 | 9 752,9 |
| 1600 | 1618 | 1638 | 76 313 | 763 126 | 3 052 503 | 9 768,0 |

Khung RFC 2544 §9.1 ↔ `ip_size`: 64 ↔ 46 (chỉ IPv4), 128 ↔ 110, 256 ↔ 238, 512 ↔ 494, 1024 ↔ 1006, 1280 ↔ 1262,
1518 ↔ 1500. IPv6 dùng 82 thay cho 64.

### 7.1 Giới hạn của giao diện 256 bit (rủi ro R-01)

Ở `DW` = 32, nếu giao diện MAC chạy đúng 156,25 MHz (32 B × 156,25 MHz = 40 Gb/s) và mỗi beat chỉ chứa một khung, một
khung AXIS `L` byte chiếm `ceil(L/32)` chu kỳ, trong khi thời gian trên dây ứng với `L + 24` byte. Khi
`32 × ceil(L/32) > L + 24` thì giao diện không chở nổi 100 %. Tính cho `ip_size` 46…1600: **343 kích thước** rơi vào
trường hợp này (ví dụ 51…57, 83…89, …). Các kích thước RFC chuẩn (46, 110, 238, 494, 1006, 1262, 1500) và 64 vẫn đạt.
Câu trả lời phụ thuộc tần số và kiểu giao diện thật của PG211 (Q-03). Theo REQ-022, generator không được là bên giới hạn;
nếu MAC giới hạn, phần mềm tính và báo "mức tối đa đạt được" cho kích thước đó.

## 8. Khung broadcast (RFC 2544 §11.1)

- `BCAST_N` ≠ 0: sau mỗi `BCAST_N` gói test, generator chèn **1 khung broadcast** giống gói test kế tiếp (cùng seq,
  trial_id, payload; checksum tính theo `tx_ts` của chính nó), chỉ khác MAC đích = `ff:ff:ff:ff:ff:ff`.
- Phía nhận: gói test có MAC đích broadcast → `bcast_rx`, không vào checker. Gói test thường không bao giờ có MAC đích
  broadcast.
- Khung broadcast chiếm chỗ trên dây như khung test (shaper tính cả nó). RFC 1 % → `BCAST_N` = 99.
