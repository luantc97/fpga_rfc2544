# tp_rx — đường nhận của một cổng (A3)

Phạm vi theo `docs/07_PLAN.md` §3 (A3): `tp_classifier`, `tp_slow_rx_buf`, `tp_checker`, histogram, bộ đếm RX, `bcast_rx`,
`gap_events`, `loss_last_ts`, `iat_max`. Spec: `docs/02_ARCHITECTURE.md` §4 (gồm §4.3 C-1…C-10, L-1…L-7), `docs/03` (C1),
`docs/04` §3.2–3.4 (C2), `02` §8.2 (C3 RX). Chuẩn bit-exact: mô hình `model/` và `vectors/` của A1.

## 1. File

| File | Nội dung |
|---|---|
| `tp_rx_pkg.sv` | Hằng offset, EtherType, mã loại, `xs_step` (xorshift64), `is_v6_ext` |
| `tp_rx.sv` | Khối bọc một cổng: nối các khối dưới, xung xong snapshot/clear, mux đọc shadow |
| `tp_cls.sv` | Classifier: thu 78 byte đầu khung, phân loại ở EOP (`02` §4.1), tách trường test header cho checker |
| `tp_checker_payload.sv` | So payload theo luồng với xorshift64 của seq (C-10), cả DW = 8 và 32 |
| `tp_slow_rx_buf.sv` | Bộ đệm khung lên Linux, ghi tạm rồi commit/hủy ở EOP, tràn thì bỏ cả khung |
| `tp_cls_cnt.sv` | 13 bộ đếm `04` §3.2 + shadow |
| `tp_checker.sv` | Seq serial 32 bit + bitmap W = 64, latency, jitter, histogram 64 bin, iat, 22 bộ đếm `04` §3.3 + shadow |

Testbench và cách chạy: `hw/tb/rx/README.md`.

## 2. Giao diện `tp_rx` (cho A4 khi ghép vào `tp_port`)

Tham số: `DW` ∈ {8, 32}; `SLOW_BYTES` (mặc định 8192, lũy thừa của 2) = dung lượng bộ đệm slow RX.
Mọi cổng ở miền `rxk_clk`; reset đồng bộ `rst` (nối cả `PORT_CTRL.DP_RESET`).

| Cổng | Hướng | Ý nghĩa |
|---|---|---|
| `rx_tdata/tkeep/tlast/tvalid/tuser` | vào | C3 RX đúng như `02` §8.2: không có `tready`, `tvalid` được ngắt quãng trong khung, `tuser` ở beat cuối = khung lỗi |
| `tb_now[63:0]` | vào | Timebase đã qua CDC sang `rxk_clk`. `rx_tb` của khung = `tb_now` ở chu kỳ beat SOP có `tvalid` |
| `cfg_ip_ver` | vào | `PORT_CTRL.IP_VER` |
| `cfg_port_mac[47:0]` | vào | `SRC_MAC` |
| `cfg_ipv4[31:0]`, `cfg_ipv6[127:0]` | vào | `IPV4_SRC`, `IPV6_SRC0..3` (word 0 ở bit 127:96) |
| `cfg_test_port[15:0]` | vào | `UDP_PORTS[15:0]` |
| `cfg_mcast_mac[4*48-1:0]`, `cfg_mcast_en[3:0]` | vào | `MCAST_MAC[i]` ở `[48*i +: 48]`, `MCAST_EN` |
| `cfg_cls_to_linux[5:0]` | vào | `CLS_TO_LINUX` |
| `cfg_trial_id[7:0]` | vào | `trial_id` của trial đang chạy |
| `cfg_seq_start[31:0]` | vào | `SEQ_START` |
| `cfg_hist_offset[31:0]`, `cfg_hist_shift[4:0]` | vào | `HIST_OFFSET`, `HIST_SHIFT` |
| `snap_req`, `clear_req` | vào | Xung một chu kỳ (SNAP_CTRL đã qua CDC) |
| `snap_done`, `clear_done` | ra | Xung một chu kỳ, 3 chu kỳ sau xung yêu cầu (shadow đã ổn định). A4 dùng để set `SNAP_DONE`/`CLEAR_DONE`, đếm số lần snapshot |
| `rd_addr[15:0]` → `rd_data[63:0]`, `rd_hit` | vào/ra | Đọc shadow theo offset byte trong khối cổng (0x300…0x360, 0x400…0x4A8, 0x500…0x6F8, căn 8). Tổ hợp từ thanh ghi shadow; shadow chỉ đổi khi snapshot nên A4 đọc từ miền AXI được (dữ liệu tĩnh sau `snap_done`, cần ràng buộc `set_max_delay -datapath_only` như mọi đường CDC). `rd_hit` = 0 với offset khác |
| `slow_tdata/tkeep/tlast/tvalid/tready` | ra/vào | Khung lên Linux, AXI4-Stream có `tready`, chỉ chứa khung đã commit (không đứt `tvalid` giữa khung). A4 nối sang FIFO async chế độ packet và `axi_fifo_mm_s` |
| `err_spacing` | ra | Chỉ để kiểm: hai bản ghi test liền nhau (không xảy ra vì gói test luôn ≥ 2 beat) |

Cấu hình phải ổn định trong lúc nhận gói test (A4 chỉ đổi khi cổng rảnh, `02` §2).

## 3. Pipeline và thời gian

```
s0  beat vào ─► s1 (đăng ký; kiểm payload; beat cuối: phân loại) ─► s2 (beat → slow RX; bản ghi khung; bộ đếm phân loại)
                                                                        └► C1 ─► C2 ─► C3 (bộ đếm checker, histogram)
```

- Nhận 1 beat mỗi chu kỳ không giới hạn thời gian; `tvalid` ngắt quãng chỉ làm pipeline có bọt.
- Bản ghi khung (một mỗi khung) có ở s2, đúng chu kỳ beat cuối của khung tới bộ đệm slow RX.
- Checker là pipeline 3 tầng. Vòng phụ thuộc `max_seq`/bitmap dài 2 chu kỳ (C1 tính `d`, C2 cập nhật), nên checker cần
  các gói test cách nhau ≥ 2 chu kỳ. Điều này luôn đúng: gói test ≥ 60 B nên ở DW = 32 chiếm ≥ 2 beat (`02` §4.2 yêu cầu
  1 gói mỗi 2 chu kỳ). Gói không phải test không vào checker, nên khung lạ 1 beat liền nhau vẫn được phân loại đúng.
- Mọi bộ đếm của một khung cập nhật trong cùng một chu kỳ (s2 cho bộ đếm phân loại, C3 cho checker).

### Snapshot và CLEAR nguyên tử (REQ-046)

`snap_req`/`clear_req` đi qua checker như một token đi cùng dòng bản ghi:
- bộ đếm phân loại chụp/xóa ở chu kỳ của xung; bộ đếm checker chụp/xóa khi token tới C3 (2 chu kỳ sau), đúng lúc các bản
  ghi trước nó đã cập nhật xong. Một khung hoặc có mặt ở cả hai nhóm bộ đếm, hoặc không ở nhóm nào;
- trạng thái seq (`max_seq`, bitmap, latency trước cho jitter) xóa khi token ở C2; C1 thấy giá trị đã xóa qua forwarding;
- shadow chụp giá trị **sau** cập nhật của chu kỳ chụp. CLEAR thắng cập nhật cùng chu kỳ.

Testbench kiểm điều này bằng cách chụp liên tục giữa dòng gói và kiểm các bất biến chỉ đúng khi nguyên tử
(`rx_total` = tổng các loại; `cls_test` = `rx_pkts + stale + learn_rx + bcast_rx`; `lat_count` = `rx_pkts − dup −
payload_err` = tổng histogram; `jit_count` = `lat_count − 1`), và bằng CLEAR rơi vào giữa dòng gói nhỏ nhất liền nhau.

## 4. Các lựa chọn thiết kế

| Điểm | Chọn | Lý do |
|---|---|---|
| Thời điểm `rx_tb` | `tb_now` ở chu kỳ beat SOP trên C3 | Đúng "ts_rx(SOP)"; độ trễ cố định của MAC/adapter nằm trong latency thô, phần mềm trừ bằng hiệu chuẩn (`05` §7, AC-21) |
| Byte ngoài `tkeep` | Bị bỏ (coi như 0) | Adapter có thể để rác |
| Thứ tự phân loại | Đúng bảng `02` §4.1, PAUSE trước bộ lọc MAC (L-7) | Spec |
| Khung < 14 B | `other` | Như mô hình |
| Kiểm payload | Theo luồng, mỗi beat cần DW/8 + 1 word xorshift; beat đầu payload tính từ `state0`, các beat sau nối từ word cuối của beat trước | Không cần đệm khung; tính được ngay cả khi seq và payload cùng beat (DW = 32) |
| Histogram | 64 thanh ghi 64 bit + shadow 64 bit, một bộ cộng dùng chung | Snapshot 64 bin nguyên tử trong một chu kỳ; không cần BRAM đọc-sửa-ghi có forwarding vì nhịp ≥ 2 chu kỳ/gói |
| Slow RX | Dung lượng theo beat (`SLOW_BYTES/DW` mục); một khung `L` byte chiếm `ceil(L/DW)` mục; đầu ra có một thanh ghi | Đơn giản, BRAM suy ra được. Mô hình tính theo byte; chỉ khác ở biên tràn (Q-19) |
| `stat_rx_pause` (`02` §8.3) | Chưa dùng; `pause_rx` đếm theo EtherType như mô hình | Q-18 |

## 5. Ước lượng tài nguyên (chưa synth, chỉ phân tích)

Không có Vivado trên máy agent và không tải được công cụ chuyển SV cho Yosys, nên **chưa chạy synth OOC**. Ước lượng thô
mỗi cổng: FF ≈ 13 000 (≈ 8 200 cho histogram + shadow, ≈ 4 500 cho 35 bộ đếm 64 bit + shadow, ≈ 800 thu header);
LUT ≈ 6 000–12 000 ở DW = 32 (mux đọc shadow, mux 64:1 của histogram, ≈ 25 bộ cộng 64 bit, chuỗi xorshift 2 × 5 word,
so 32 byte); BRAM: slow RX 8 KB. Đường có thể chặt ở 156,25 MHz: C2 (trừ 64 bit + dịch 64 bit + so) và s1 (chuỗi ưu
tiên phân loại). Cần A4/chủ dự án chạy OOC ở xczu19eg (DW = 32) để xác nhận; nếu không đạt, chèn thêm một tầng ở s1
hoặc C2 không đổi giao diện.

## 6. Trạng thái

Xem `hw/tb/rx/PROGRESS.md`.
