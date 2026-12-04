# model/ — Mô hình tham chiếu Python (A1)

Chuẩn bit-exact cho gói test, classifier, checker, shaper, bộ chèn lỗi và generator (ADR-009, hợp đồng C1 v1.0).
Chỉ dùng thư viện chuẩn Python 3.10+. Bộ sinh thanh ghi (`regs/gen.py`) dùng thêm PyYAML (ADR-014).

| File | Nội dung | Tài liệu |
|---|---|---|
| `packet.py` | Dựng khung UDP/IPv4, UDP/IPv6, test header, payload xorshift64, checksum IPv4, UDP checksum hai pha | `03` §1–§5, §8 |
| `axis.py` | Khung ↔ beat AXIS (`DW` = 8, 32), đọc/ghi file `.axis` | `03` §6, `02` §8 |
| `classifier.py` | `tp_classifier`: phân loại, đích, bộ đếm, bộ đệm slow RX có tràn | `02` §4.1, `04` §3.2 |
| `checker.py` | `tp_checker`: learning, stale, payload/độ dài, seq serial + bitmap W = 64, latency, jitter, histogram, iat; công thức chấm | `02` §4.2, `04` §3.3, ADR-013 |
| `tx.py` | `inc` UQ8.32, shaper credit L1, chèn lỗi, generator theo chu kỳ (PKT_LIMIT, hai pha, chùm, broadcast, learning) | `02` §3, §5 |
| `foreign.py` | Dựng các loại gói lạ để kiểm classifier | `02` §4.1 |
| `vectors.py` | Bộ sinh `vectors/` cho cả hai `DW` (`python3 -m model.vectors [--check]`) | `03` §6 |

## Chạy

```
python3 -m model.vectors --check          # vectors/ khớp mô hình
python3 regs/gen.py --check               # YAML hợp lệ, khớp docs/04, file sinh ra mới nhất
python3 -m unittest discover -s . -p 'test_*.py' -t .              # toàn bộ test (~1 phút)
python3 -m coverage run --source=model,regs --omit='*/tests/*' -m unittest discover -s . -p 'test_*.py' -t .
python3 -m coverage report
```

## Diễn giải của mô hình (chỗ tài liệu chưa nói rõ)

Các điểm dưới đây mô hình phải chọn một cách cụ thể để có kết quả bit-exact. Chúng không đổi định dạng gói hay bản đồ
thanh ghi, nhưng RTL (A2, A3) phải làm giống. Ghi thành **Q-14** trong `docs/09_OPEN_QUESTIONS.md` để A0 xác nhận; đến
khi có trả lời, các agent làm theo đúng như dưới đây.

### Checker (A3)

| # | Điểm | Mô hình chọn |
|---|---|---|
| C-1 | Trạng thái sau CLEAR | `max_seq = SEQ_START − 1`, bitmap rỗng (chưa thấy seq nào). Gói đầu bị mất → `gap`; gói về muộn sau đó → `late` |
| C-2 | Bitmap | Bit i = đã thấy `max_seq − i`, i = 0…63; cửa sổ là `max − 63 … max`. `seq = max − 64` là `late_old` |
| C-3 | Hiệu serial đúng bằng 2³¹ | Coi là âm (`late_old`) |
| C-4 | `rx_bytes` | Độ dài khung AXIS − 14 của mọi gói tính vào `rx_pkts` (gồm `dup`, `payload_err`) |
| C-5 | `rx_first_tb`, `rx_last_tb`, `iat_max` | Tính trên mọi gói tính vào `rx_pkts` (gồm `dup`, `payload_err`); `iat_max` chỉ cập nhật khi lớn hơn hẳn |
| C-6 | Latency âm | Kẹp 0, vẫn tính vào count/sum/hist/jitter |
| C-7 | Bão hòa | `lat_min`, `lat_max`, `jit_max` bão hòa 2³²−1; `lat_sum`, `jit_sum` 64 bit không bão hòa; jitter tính trên latency chưa bão hòa |
| C-8 | `lat_min` khi chưa có gói | 0xFFFF_FFFF (giá trị sau CLEAR); phần mềm dựa vào `lat_count = 0` |
| C-9 | Jitter | `|lat(n) − lat(n−1)|` giữa hai gói good liên tiếp (gồm `late`, `late_old`), `jit_count = lat_count − 1` |
| C-10 | Kiểm độ dài | Độ dài khung AXIS ≠ `IP total length + 14` (v6: `payload length + 54`) → `payload_err`; payload so với xorshift của seq trong gói, dài theo header |

### Classifier (A3)

| # | Điểm | Mô hình chọn |
|---|---|---|
| L-1 | Hàng 8/8b | Chỉ khi phiên bản IP của khung = `PORT_CTRL.IP_VER` **và** IP đích = IP cổng; UDP khác (sai IP hoặc sai phiên bản) → `other` |
| L-2 | ICMP, ARP | Không xét IP đích; luôn `ctrl` → Linux (sau kiểm MAC đích) |
| L-3 | Extension header IPv6 | {0, 43, 50, 51, 60, 135, 139, 140, 253, 254} → `ip_opt`; 44 → `frag`; 58 → `ctrl` |
| L-4 | IPv4 có version ≠ 4, IPv4/IPv6 cụt, VLAN, EtherType lạ | `other` |
| L-5 | UDP đúng IP/port nhưng quá ngắn để có test header | `bad_magic` |
| L-6 | `cls_test` | Đếm cả gói test broadcast (cũng đếm `bcast_rx`) |
| L-7 | `PAUSE` | Phải qua kiểm MAC đích trước (hàng 2); PAUSE tới 01:80:c2:00:00:01 mà MAC đó không được bật multicast → `mac_mismatch` |

### TX: shaper, chèn lỗi, generator (A2)

| # | Điểm | Mô hình chọn |
|---|---|---|
| T-1 | Làm tròn `inc` | Gần nhất (nửa lên) |
| T-2 | Thứ tự trong một chu kỳ | `credit = min(credit + inc, 2·wire)` rồi xét `credit ≥ wire`; chu kỳ `start_tb` không cộng (SOP đầu tiên đúng ở `start_tb`) |
| T-3 | Chèn lỗi: chọn seq | Theo **giá trị seq** (`seq mod N = N − 1`, như dự án cũ), kể cả khi `SEQ_START ≠ 0` |
| T-4 | Drop | Seq bị bỏ vẫn tính `tx_pkts` và `PKT_LIMIT`, không chiếm thời gian hay credit |
| T-5 | Dup | Bản sao phát ngay sau bản gốc, có `tx_ts` và checksum của chính nó |
| T-6 | Reorder | Cặp (n, n+1) phát n+1 trước; n+1 không bị chèn loại khác (không đếm); nếu n là seq cuối theo `PKT_LIMIT` thì không đảo, không đếm |
| T-7 | Corrupt | Lật bit 0 của byte payload đầu tiên, **sau** khi tính checksum |
| T-8 | Hết thời gian giữa cặp dup/reorder | Phát nốt (theo `02` §3.3); seq mới không được sinh sau `start_tb + DURATION` |
| T-9 | Thời điểm sinh seq | Seq chỉ được sinh tại chu kỳ có quyền phát; nên một seq không bao giờ "đã sinh mà chưa phát" khi trial dừng |
| T-10 | Broadcast | Chèn trước seq có chỉ số k·`BCAST_N` (k ≥ 1, đếm từ đầu trial), mang seq của gói đó; không tính vào `tx_pkts`/`PKT_LIMIT`; không bị chèn lỗi; dùng credit shaper; tính vào `BURST_N` |
| T-11 | Chùm | Đầu mỗi `BURST_PERIOD` đặt lại bộ đếm khung; trong chùm phát theo shaper; credit không đặt lại; mọi khung (gồm broadcast, bản dup) tính vào `BURST_N` |
| T-12 | `phase2_tb` | Tick đầu tiên ≥ `start_tb + PHASE2`; từ chu kỳ đó dùng `RATE2_INC` |
| T-13 | Learning | Gói đầu ở `start_tb`, sau đó mỗi `LEARN_INTERVAL`; seq bắt đầu từ `SEQ_START`; `trial_id` = 0; không qua shaper, không chèn lỗi, không broadcast |
| T-14 | `tx_first_tb`, `tx_last_tb` | SOP của khung test đầu/cuối (gồm bản dup, không gồm broadcast, learning) |

### Giả định chỉ của mô hình (không áp cho RTL)

- Một chu kỳ `txk_clk` = một tick `tb_clk`; RX: khung i có SOP tại `rx_tb` ghi trong vector.
- MAC trong mô hình: `tready = 1`, giữ nhịp line rate bằng một bộ đếm credit riêng (`mac_pace_inc`); giao diện bận
  `ceil(L/DW)` chu kỳ mỗi khung. Đây chỉ là cách mô hình tạo lịch phát hợp lý; `tp_mac_model` của A4 là chuẩn cho RTL.

### Giá trị reset không có trong `04`

YAML đặt (có thể đổi nếu A0/A4 thấy khác): `IP_SIZE` = 64, `TRIAL_ID` = 1, `PORT_SPEED_REQ` = 10G (bản 10G) / 40G
(bản 40G), `TRIAL_LEAD` = ⌈1 µs⌉ tick, `HIST_OFFSET` = `HIST_SHIFT` = 0, các thanh ghi cấu hình khác = 0.
