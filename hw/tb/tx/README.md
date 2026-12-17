# Đường TX (A2) — RTL, testbench, cách chạy

Phần việc A2 theo `docs/07_PLAN.md` §3: generator gói test, shaper, bộ chèn lỗi, TX mux, `PKT_LIMIT`, hai pha, chùm,
broadcast (phía TX). Lõi dùng chung cho `DW` = 8 (bản 10G) và `DW` = 32 (bản 40G).

## File

| File | Nội dung |
|---|---|
| `hw/rtl/core/tp_gen_pkg.sv` | Hằng, kiểu mục kế hoạch, hàm xorshift64 và gập checksum |
| `hw/rtl/core/tp_gen_plan.sv` | Kế hoạch seq chạy trước + bộ chèn lỗi (drop/dup/reorder/corrupt) + chèn broadcast |
| `hw/rtl/core/tp_gen_build.sv` | Pha build: checksum UDP từng phần (không gồm `tx_ts`), 32 B payload/chu kỳ, FIFO 8 mục |
| `hw/rtl/core/tp_shaper.sv` | Shaper credit L1 (`02` §3.2, T-1, T-2) |
| `hw/rtl/core/tp_gen.sv` | Generator một cổng: emitter (shaper, chùm, hai pha, learning, `PKT_LIMIT`, `DURATION`, STOP), pha emit (chèn `tx_ts` + checksum cuối), payload DW byte/chu kỳ, bộ đếm `04` §3.1 |
| `hw/rtl/core/tp_txmux.sv` | Chọn generator / slow path ở ranh giới gói, slow ưu tiên, `slow_tx_pkts`, `slow_tx_bytes` |
| `hw/tb/tx/tb_tx.sv` | Testbench Verilator: `tp_gen` → `tp_txmux` → MAC giả, nguồn slow path giả, kiểm AXIS |
| `hw/tb/tx/run_tx.py` | Chạy testbench, so với mô hình A1 và `vectors/` |
| `hw/syn/ooc_tx.tcl`, `hw/syn/tp_tx_ooc_top.sv` | Synth + P&R out-of-context bằng Vivado (chủ dự án chạy) |

## Chạy

Cần Verilator ≥ 5.0 (`apt install verilator`; đã dùng 5.020) và Python 3.10+ (chỉ thư viện chuẩn + `model/`).

```
python3 hw/tb/tx/run_tx.py              # toàn bộ, DW = 8 và 32 (~4 phút)
python3 hw/tb/tx/run_tx.py --quick      # bộ rút gọn (~1 phút), CI chạy bộ này
python3 hw/tb/tx/run_tx.py --dw 32 --suite vectors sizes
```

Bản build để ở `build/tb_tx/` (không commit). Danh sách bộ test và cách so: docstring đầu `run_tx.py`.

Synth OOC (máy có Vivado):

```
vivado -mode batch -source hw/syn/ooc_tx.tcl -tclargs xczu6eg-ffvb1156-2-i 156.25
```

## Giao diện `tp_gen` cho A4 (tp_port / tp_trial)

Không có hợp đồng nào trong C1–C6 mô tả ranh giới giữa generator và `tp_trial`/`tp_regs` (Q-39 trong `docs/09`).
Đề xuất dưới đây là cổng của `tp_gen.sv`; A4 nối theo đó.

- Mọi tín hiệu ở miền `txk_clk`. `tb_now` là timebase đã qua CDC sang miền này.
- `cfg_*`: giá trị thanh ghi cấu hình cổng `04` §2, tên giữ như thanh ghi. Phải ổn định từ trước `trial_start` tới khi
  `gen_busy` = 0 (thanh ghi cổng chỉ được ghi khi `BUSY` = 0 nên điều này có sẵn). `cfg_src_port` = info[9]
  (0 = p1, 1 = p2), hằng theo cổng.
- `trial_start` (xung 1 chu kỳ) kèm `trial_learn`, `trial_id`, `trial_start_tb`, `trial_duration`, `trial_phase2`,
  `learn_interval`. Generator phát SOP đầu đúng ở chu kỳ `tb_now` = `start_tb`.
  **Yêu cầu**: `start_tb − tb_now` lúc xung ≥ 100 chu kỳ `txk_clk` (32 chu kỳ chia `SEQ_START mod N` + tối đa 49 chu
  kỳ build gói 1600 B + đường ống). `TRIAL_LEAD` mặc định ⌈1 µs⌉ (157 tick ở 156,25 MHz) là đủ; testbench chạy mọi
  trial với 157.
- `trial_stop`: STOP. Từ chu kỳ đó không sinh seq mới; cặp dup/reorder đang dở được phát nốt (T-8).
- `gen_busy` = 1 từ `trial_start` tới hết khung cuối. `gen_end_tb` = `tb_now` của chu kỳ đầu tiên generator đã dừng,
  trùng `end_tb` của mô hình; `TRIAL_END_TB` = lớn nhất trên các cổng phát.
- `gen_underrun` (dính, xóa ở `trial_start`): có chu kỳ MAC sẵn sàng mà generator chưa có khung. Không được xảy ra; A4 đưa
  ra `PORT_STATUS.GEN_UNDERRUN` (C2 v1.1, ADR-017).
- `cnt_clear`: xóa bộ đếm TX (`SNAP_CTRL.CLEAR`). Bộ đếm là giá trị sống 64 bit; snapshot/shadow là việc của A4.
- `rst`: reset đồng bộ, gồm `PORT_CTRL.DP_RESET`.
- `tp_txmux`: đầu `g_*` nối thẳng `tx_*` của `tp_gen`, đầu `s_*` từ FIFO slow TX (chế độ packet), đầu `m_*` ra adapter
  MAC (C3 §8.1).

## Thiết kế (tóm tắt, chi tiết ADR-016)

```
tp_gen_plan ──mục──► tp_gen_build ──FIFO 8──► emitter ──► tp_txmux ──► C3
 (seq, chèn lỗi,      (checksum từng phần,     (shaper, chùm, hai pha,
  broadcast)           32 B payload/chu kỳ)     chèn tx_ts + checksum cuối)
```

- Mỗi "nhóm" là đúng một lần mô hình gọi `emit_one_seq`: [broadcast] [seq bị drop → [broadcast]] + gói chính (thường /
  dup = 2 khung / reorder = 2 khung / corrupt). Nhóm được lập trước nhưng chỉ **chốt** (đếm `tx_pkts`, `inj_*`) ở chu kỳ
  có quyền phát, nên khi trial dừng không có seq "đã sinh mà chưa phát" (T-9).
- Seq bị drop không tốn chu kỳ: kế hoạch xét hai seq một lúc, nên drop dày (N = 2) vẫn không tạo chu kỳ rỗng.
- Checksum ở `DW` = 32 nằm ở beat 1: checksum cuối = bù(partial + 4 word của `tb_now`) tính ngay ở chu kỳ handshake SOP
  và ghi vào thanh ghi; `tx_ts` ghi cùng lúc từ cùng `tb_now`, nên luôn bằng nhau, lệch 0 tick.
- Payload: emitter giữ trạng thái xorshift, mỗi beat tính `DW/8` bước nối tiếp, ghép với phần dư của beat trước theo
  độ lệch cố định `58 mod DW` (v4) / `78 mod DW` (v6).
- Không có skid buffer từ generator tới MAC (I-13).

## Khác biệt có chủ ý so với mô hình

| Trường hợp | Mô hình | RTL | Ghi chú |
|---|---|---|---|
| `INJ_DROP_N` = 1 (mọi seq bị drop) | Lặp vô hạn trong một chu kỳ | Bỏ 2 seq mỗi lần có quyền phát, không treo | Cấu hình vô nghĩa; phần mềm nên từ chối (R-10) |
| Learning khi MAC chưa nhận | Phát đúng `start_tb + k·LEARN_INTERVAL` | Phát ngay khi MAC nhận (trễ vài chu kỳ), giữ lưới thời gian cho gói sau | Mô hình không mô phỏng MAC trong learning |
| `LEARN_INTERVAL` = 0 | Lỗi | Phát 1 gói rồi dừng | |
| `BURST_PERIOD` = 0 khi `BURST_N` ≠ 0 | Lỗi chia 0 | Không bao giờ đặt lại chùm: phát `BURST_N` khung rồi chờ hết trial | |
| Trial dừng (DURATION/STOP) khi SOP đang chờ MAC | Không phát | Hạ `tvalid` trước handshake (Q-40) | Đúng T-8, nhưng trái quy ước AXI4-Stream |
