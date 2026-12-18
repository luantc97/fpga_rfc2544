# 05 — Bài đo và thuật toán

Các thuật toán này là chuẩn cho engine phần mềm và cho bản tham chiếu Python (`tools/ref/`) mà engine phải trùng kết quả.

## 1. Cấu hình bài đo

Một bài đo là một tài liệu JSON theo `schema/test_config.schema.json` (hợp đồng C5). Cấu hình có thể lưu trên thiết bị,
tải về và tải lên lại (`06` §4.1). Cấu hình cổng (MAC, IP, gateway,
MAC next-hop, mode) **không** nằm trong cấu hình bài đo; khi chạy được chép vào kết quả.

### 1.1 Trường chung

| Trường | Kiểu / ràng buộc | Mặc định `basic` | Mặc định `rfc2544` |
|---|---|---|---|
| `name` | string ≤ 64 ký tự | "" | "" |
| `profile` | `basic` \| `rfc2544` | `basic` | — |
| `mode` | `throughput`, `latency`, `frame_loss`, `back_to_back`, `recovery`, `reset`, `burst` | `throughput` | `throughput` |
| `ip_version` | 4 \| 6 | 4 | 4 |
| `direction` | `bidir`, `p1_to_p2`, `p2_to_p1` | `bidir` | `bidir` |
| `ip_sizes` hoặc `frame_sizes` | 1…16 phần tử, không trùng, chạy đúng thứ tự nhập; `ip_size = frame_size − 18`; trong khoảng của `03` | bắt buộc | 64, 128, 256, 512, 1024, 1280, 1518 (IPv6: 82 thay 64) |
| `rate.start`, `rate.step`, `rate.max` | % line rate của cổng (`rate_pct`); 0,001 ≤ start ≤ max ≤ 100; step > 0; làm tròn 0,001 | bắt buộc, max = 100 | 10, 10, 100 |
| `rate.step_fine` | null hoặc 0 < x < step | null | null |
| `trial_s` | 1…300 | 30 | 60 |
| `loss_max_pct` | 0 ≤ x < 100 | 0 | 0 |
| `learn_wait_s` | chờ sau learning, 0…10 | 0 | 2 |
| `settle_s` | chờ thêm sau drain (RFC §23), 0…60 | 0 | 5 |
| `broadcast_pct` | 0…50 (0 = tắt; RFC dùng 1) | 0 | 0 |

Hằng số cố định (ghi vào kết quả): learning 1 s ở 1000 pps, drain 2 s, thử lại 1 lần khi link rớt.

Ràng buộc chéo: start ≤ max; step_fine < step; IPv6 `ip_size` ≥ 64; `frame_loss` có step ≤ 10; profile `rfc2544` với
`latency`: repeats ≥ 20 và latency_s ≥ 120; hai cổng phải cùng tốc độ dây (REQ-078); mọi cổng phát phải đã apply MAC
next-hop cho `ip_version`. Lỗi cấu hình trả **tất cả** cùng lúc, mỗi lỗi có đường dẫn trường.

### 1.2 Tham số riêng từng mode

| Khối | Trường | Mặc định |
|---|---|---|
| `throughput` | `search` (`linear` \| `binary`), `resolution_pct`, `search_trial_s` | `linear` (`basic`) / `binary` (`rfc2544`); 0,1; = `trial_s` |
| `latency` | `rate_from` (`throughput` \| `manual`), `rate_pct`, `repeats`, `latency_s`, `dut_type` (`store_and_forward` \| `bit_forwarding`) | `throughput`, —, 20, 120, `store_and_forward` |
| `frame_loss` | dùng `rate.max`, `rate.step` (≤ 10), `rate.start` | — |
| `back_to_back` | `b2b_max_s` (≥ 2), `repeats`, `resolution_frames` | 2, 50, max(1, 0,1 % N_max) |
| `recovery` | `throughput_pct` (null = đo trước), `overload_s`, `recover_s`, `repeats` | null, 60, 30, 5 |
| `reset` | `throughput_pct`, `reset_types` ⊆ {`hardware`, `software`, `power`}, `reset_timeout_s`, `stable_s` | null, cả 3, 300, 5 |
| `burst` | `burst_sizes`, `burst_max_period_us`, `resolution_pct` | 16, 64, 256, 1024; 1000; 1 |

Đơn vị tốc độ: `rate_pct` là % **tốc độ dây L1 của cổng ở mode hiện tại** (1G, 10G hoặc 40G), gồm preamble và IFG.
Kết quả luôn ghi thêm Mb/s L1, Mb/s IP, khung/s và `line_rate_mbps` đã dùng.

## 2. Định nghĩa

- **Lần thử (trial)** ở mức r: các chiều hoạt động cùng phát ở r trong `trial_s`.
- Chiều d **đạt** nếu: lần thử hợp lệ, `tx_pkts > 0`, `lost ≥ 0`, `loss_pct ≤ loss_max_pct` (`lost` theo `02` §4.2).
- **Throughput chiều d** = mức cao nhất trong lưới mà d đạt, **trước lần rớt đầu tiên của d**. Với `bidir`, hai chiều
  kết luận độc lập; chiều đã rớt vẫn phát ở các lần sau (tải đối xứng) nhưng chỉ ghi số liệu (`counted = false`).

## 3. Một lần thử

```
1. Kiểm link cả hai cổng up và cùng mode. Không: lần thử invalid (§5).
2. Nạp IP_SIZE, IPV4_HDR_CSUM, RATE_INC (và các thanh ghi của mode) cho các cổng phát.
3. Learning: TRIAL_CTRL = LEARN | START | mask, DURATION = 1 s. Chờ BUSY rồi DONE.
4. Chờ 10 ms (gói learning cuối về), SNAPSHOT cả hai cổng, đọc learn_tx/learn_rx (cho thăm dò §4.1).
5. Chờ learn_wait_s.
6. CLEAR cả hai cổng. TRIAL_ID = id kế tiếp (1…255, bỏ 0).
7. TRIAL_CTRL = START | mask, DURATION = trial_s × TB_FREQ_HZ. Chờ BUSY rồi ngắt DONE (timeout trial_s + 5 s).
8. Chờ drain 2 s + settle_s.
9. SNAPSHOT cả hai cổng, đọc toàn bộ shadow.
10. Chấm từng chiều: tx của cổng phát, rx của cổng nhận. Nếu rx_last_tb quá gần thời điểm snapshot (< 100 ms) thì cảnh báo
    "có thể còn gói đang tới".
11. Ghi bản ghi trial vào kết quả; phát sự kiện trial_done.
```

Tốc độ đo thực:
- `dur_s = (TRIAL_END_TB − TRIAL_START_TB) / TB_FREQ_HZ`.
- `tx_wire_frames = tx_pkts − inj_drop + inj_dup + bcast_tx`.
- `tx_l1_mbps = tx_wire_frames × (ip_size + 38) × 8 / dur_s / 1e6`; `rx_l1_mbps` tương tự với `rx_good + bcast_rx`.
- `ip_mbps`, `pps` suy ra tương ứng.

Latency báo cáo:
- `lat_ns = tick × 1e9 / TB_FREQ_HZ`. Đã hiệu chuẩn = thô − `offset[mode cổng][ip_size]` (§7).
- Jitter trung bình = `jit_sum / jit_count`.
- `bit_forwarding` = SOP→SOP. `store_and_forward` = SOP→SOP − `(ip_size + 18) × 8 / R_L1`.

## 4. Throughput

### 4.1 Thăm dò (mỗi `ip_size`)

Dùng learning của lần thử đầu: chiều có `learn_rx = 0` là `no_path` (có ICMP PTB / frag-needed thì `mtu_exceeded`),
không quét; nếu `bidir` và chiều kia có đường, chiều lỗi vẫn phát nhưng không chấm. Mọi chiều lỗi → bỏ kích thước này.

### 4.2 Quét tuyến tính (`search = linear`)

```
R = [start, start+step, ...] ∩ [start, max]; phần tử cuối < max thì thêm max
với mỗi r tăng dần:
    chạy lần thử ở r
    mỗi chiều d chưa rớt: đạt → last_pass[d] = r; rớt → first_fail[d] = r
    dừng khi mọi chiều đã rớt hoặc hết R
quét mịn (khi step_fine ≠ null):
    F[d] = { last_pass[d] + k·step_fine | k ≥ 1 } ∩ (last_pass[d], first_fail[d])
    F = hợp các F[d], tăng dần; mỗi r: chạy, chiều d có r ∈ F[d] và chưa rớt mịn: đạt → last_pass[d] = r; rớt → chốt
    bỏ qua mức r mà mọi chiều có r ∈ F[d] đều đã chốt (không chạy lần thử chỉ phục vụ chiều đã có kết luận)
```

### 4.3 Tìm nhị phân (`search = binary`)

```
mỗi chiều d: lo[d] = null, hi[d] = rate.max
thử r = rate.max: đạt → d = at_max
lặp: chọn chiều có (lo, hi) rộng nhất > resolution_pct; r = (lo + hi)/2 (lo = rate.start nếu null), làm tròn 0,001
     chạy ở r (mọi chiều hoạt động cùng phát r) với search_trial_s
     chiều d có r ∈ (lo[d], hi[d]): đạt → lo[d] = r; rớt → hi[d] = r
dừng khi mọi khoảng ≤ resolution_pct
chốt: chạy lại mỗi lo[d] khác nhau với trial_s; rớt → hạ một resolution_pct, chạy lại, tối đa 3 lần, cờ unstable;
      quá 3 lần → invalid
```

`rate.start` coi như "đạt chưa thử"; lần chốt sẽ thử nó.

### 4.4 Kết luận mỗi chiều

| Trạng thái | Điều kiện | `max_pass_pct` |
|---|---|---|
| `ok` | Có lần đạt và lần rớt | `last_pass[d]` |
| `at_max` | Đạt mọi mức tới `max` | `max` |
| `below_start` | Rớt ngay ở `start` | null |
| `no_path` | Thăm dò không nhận gói | null |
| `mtu_exceeded` | Như `no_path` và có ICMP PTB / frag-needed | null |
| `invalid` | Không còn lần thử hợp lệ sau khi thử lại | null |
| `not_measured` | Mode không đo throughput | null |

Cờ: `non_monotonic` (sau lần rớt đầu vẫn có mức cao hơn đạt), `anomaly` (`lost < 0`), `pause_seen`,
`neighbor_changed`, `unstable`, `mac_limited` (100 % bị giới hạn bởi giao diện MAC, `03` §7.1).

## 5. Lỗi và ngoại lệ

| Tình huống | Xử lý |
|---|---|
| Link down trước/trong lần thử | `invalid`. Chờ link up tối đa 10 s rồi thử lại 1 lần. Vẫn lỗi → dừng, `status = error` |
| Mode cổng đổi ngoài ý muốn (số lần đổi trong `PORT_SPEED_ACT` tăng) | `invalid`, dừng bài đo |
| Neighbor đổi trong lần thử | `invalid`, cờ `neighbor_changed`, không thử lại, dừng bài đo |
| Timeout chờ DONE | Dừng với lỗi phần cứng, ghi `TRIAL_STATUS` |
| START bị từ chối (`REJECTED`/`CFG_ERR`) | Dừng với lỗi cấu hình, ghi thanh ghi trạng thái |
| `PORT_STATUS.GEN_UNDERRUN` = 1 sau lần thử (generator không kịp cấp khung) | Cảnh báo (sự kiện `warning` trong bản ghi lần thử): tốc độ phát thật thấp hơn đặt. Phần mềm xóa bit trước mỗi lần thử (ADR-017) |
| Người dùng abort | STOP, đọc snapshot lần thử dở (`aborted`), `status = aborted` |
| Chưa apply MAC next-hop cho chiều hoạt động | Từ chối chạy (lỗi cấu hình) |

Ngoại lệ: ở bài `reset`, link down là một phần của phép đo, không làm trial `invalid`.

## 6. Các mode RFC 2544

### 6.1 `latency` (§26.2)

- Mức: `rate_from = throughput` (chạy throughput trước trong cùng bài đo; **mỗi chiều chạy riêng ở T của nó**) hoặc
  `manual` (các chiều chạy cùng lúc ở `rate_pct`).
- `repeats` lần, mỗi lần `latency_s`; mỗi lần ghi min/avg/max/jitter/histogram của **mọi** gói.
- `lat_avg_ns` = trung bình các `lat_avg`; báo cả `bit_forwarding_ns` và `store_and_forward_ns`; `dut_type` chọn giá trị
  chính; báo cáo ghi rõ định nghĩa.

### 6.2 `frame_loss` (§26.3)

```
r = rate.max; zero_streak = 0
lặp: thử ở r; ghi loss_pct mỗi chiều
     mọi chiều hoạt động lost = 0 → zero_streak += 1, ngược lại 0
     dừng khi zero_streak = 2 hoặc r ≤ rate.start; r = max(r − step, rate.start)
```

### 6.3 `back_to_back` (§26.4)

- 100 %, `PKT_LIMIT = N`, `DURATION = b2b_max_s + 1 s` (làm timeout). `N_max = pps(ip_size, line rate) × b2b_max_s`.
- Đạt nếu `lost = 0` và nhận đủ N (không dùng `loss_max_pct`). Thử `N_max` trước: đạt → `≥ N_max`, cờ `at_max`.
  Rớt → nhị phân trên [0, N_max] tới `resolution_frames`. Hai chiều tìm độc lập (cùng N mỗi lần thử).
- Lặp `repeats` lần; báo trung bình, độ lệch chuẩn, min, max. IPv6: ghi chú RFC 5180 §7.4.

### 6.4 `recovery` (§26.5)

- Cần throughput T mỗi chiều. T ≥ 100 → `not_applicable`. Mỗi chiều chạy riêng.
- `RATE_INC` = min(1,1·T, 100) %, `RATE2_INC` = 50 % của mức đó, `TRIAL_PHASE2 = overload_s × TB_FREQ_HZ`,
  `duration = overload_s + recover_s`.
- A = `phase2_tb` (TX), B = `loss_last_ts` (RX). Pha 1 không mất (`gap_events = 0`) → `not_overloaded`.
  Recovery = max(0, B − A). `late > 0` → cờ `reorder_seen` (B là cận trên). Lặp `repeats`, báo trung bình.

### 6.5 `reset` (§26.6)

- Khung nhỏ nhất của bài đo; mọi chiều cùng phát ở min(T) (T nhập tay hoặc đo trước); `duration = reset_timeout_s`.
- Mỗi kiểu reset: start trial → sự kiện `operator_action` → chờ `POST /tests/current/operator {"ack": "reset_done" | "skip"}`
  → chờ `rx_pkts` của mọi chiều tăng trong `stable_s` lần kiểm liên tiếp (~1 s/lần) → STOP.
- Kết quả `reset_ns` = `iat_max`, A = `iat_max_end_tb − iat_max`, B = `iat_max_end_tb`. Không trở lại → `no_recovery`;
  `iat_max` < 10 × khoảng gói danh định → `reset_not_observed`; người vận hành bỏ qua → `skipped`.

### 6.6 `burst` (§21)

- Mỗi cỡ B trong `burst_sizes`: trong chùm 100 %, nhị phân trên `BURST_PERIOD` từ thời gian phát B khung ở line rate tới
  `burst_max_period_us`, tìm chu kỳ nhỏ nhất mà `lost = 0`. Báo chu kỳ và khoảng nghỉ (chu kỳ − thời gian chùm).
- `line_rate`: chùm liền nhau vẫn không mất; `not_found`: mất cả ở chu kỳ lớn nhất.

### 6.7 Broadcast (§11.1)

`broadcast_pct` > 0: `BCAST_N = round(100 / pct) − 1`. Bài đo chạy hai lượt (không và có broadcast), kết quả để cạnh
nhau (`broadcast` = false/true). `loss` chỉ tính trên gói test; ghi `bcast_tx`, `bcast_rx`.

## 7. Hiệu chuẩn latency

- Cáp nối thẳng p1↔p2, cùng subnet. Chạy mỗi `ip_size` trong danh sách (mặc định 64, 128, 256, 512, 1024, 1500, 1600)
  ở 10 % trong 5 s, `bidir`.
- Lưu `offset_ns[mode][direction][ip_size] = lat_min` thô. `ip_size` không có trong danh sách → nội suy tuyến tính.
- Lưu trong `/etc/tputd/tputd.json`, kèm `BUILD_ID` và `VARIANT`. Khác `BUILD_ID` hoặc thiếu mode hiện tại → cảnh báo
  "hiệu chuẩn cũ / thiếu".

## 8. Ước lượng thời gian

Mỗi lần thử ≈ `trial_s` + 3 s + `learn_wait_s` + `settle_s`. API trả `estimate_s` (**cận trên**) trước khi chạy.
Với `bidir` và quét mịn, hai chiều có thể rớt ở hai mức thô khác nhau, nên số lần quét mịn tối đa là 2 × (step/step_fine − 1).

| Cấu hình (linear, bidir) | Lần thử tối đa / ip_size | t = 30 s |
|---|---|---|
| start 1, step 1, max 100 | 100 | ~55 phút |
| start 10, step 10, max 100, step_fine 1 | 10 + 18 = 28 | ~16 phút |
| start 5, step 5, max 100, step_fine 0,5 | 20 + 18 = 38 | ~21 phút |
