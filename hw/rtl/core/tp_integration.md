# Tích hợp lõi đo (A4)

Tài liệu cho người ghép `tp_top` vào thiết kế board và cho người kiểm CDC. Hợp đồng gốc: `docs/02` (C3 ở §8),
`docs/04` (C2), `docs/05` §3 (trình tự thanh ghi). Mọi tần số và độ rộng là tham số build, không có giá trị cố định.

## 1. Cây module

```
tp_top                       (NP cổng, DW = 8 bản 10G / 32 bản 40G)
├─ tp_regs                   AXI4-Lite (axil_clk), khóa cấu hình, START/STOP, ảnh chụp, ngắt
├─ tp_timebase               tb_now 64 bit (tb_clk)
├─ tp_trial                  điều phối trial (tb_clk)
├─ tp_freqmeter × 2·NP       đo txk_clk / rxk_clk theo tb_clk
└─ tp_port × NP
   ├─ tp_trial_port          lệnh trial tb ↔ txk
   ├─ tp_gen, tp_txmux       (A2) đường TX, txk_clk
   └─ tp_rx                  (A3) đường RX, rxk_clk
```

Adapter MAC (`hw/rtl/mac_pg292/tp_mac_pg292.sv`, `hw/rtl/mac_pg211/tp_mac_pg211.sv`, phần chung
`tp_mac_axis_bridge.sv`) và FIFO slow path nằm ngoài `tp_top`, nối vào cổng C3. Cấu hình IP bắt buộc khi dựng BD:
chèn FCS ở TX (`ctl_tx_fcs_ins_enable = 1`), bỏ FCS ở RX (`ctl_rx_delete_fcs = 1`); PG211 chọn AXIS 256 bit thường
(Q-26). Tên cổng IP trong adapter là tên theo tài liệu, chưa đối chiếu template Vivado (Q-25, Q-26).

## 2. Miền clock

| Clock | Nguồn | Dùng cho |
|---|---|---|
| `axil_clk` | clock PS (BD) | thanh ghi, ảnh chụp, đọc kết quả |
| `tb_clk` | `TB_FREQ_HZ` (tham số) | timebase, trial, đo tần số |
| `txk_clk[k]` | adapter (clock TX của IP) | generator, `tx_ts` |
| `rxk_clk[k]` | adapter (clock RX của IP) | bộ phân loại, checker, `rx_ts` |

Tín hiệu bên cạnh C3 (`link_up`, `block_lock`, `speed_act`, `mod_*`) coi là bất đồng bộ, lõi tự đồng bộ (Q-20).

## 3. Danh sách CDC

Chỉ dùng bốn khối trong `tp_cdc.sv`; không có đường CDC nào khác trong mã A4.

| Khối | Dùng ở | Ràng buộc |
|---|---|---|
| `tp_cdc_sync` | reset cổng, bit trạng thái độc lập (`tp_regs.u_sync_st`) | XPM `xpm_cdc_single/array_single` tự mang ràng buộc |
| `tp_cdc_pulse` | SNAPSHOT/CLEAR và báo xong, STOP | qua `tp_cdc_sync`; nơi dùng bảo đảm xung cách nhau đủ xa |
| `tp_cdc_gray` | `tb_now` → txk/rxk/axil, bộ đếm đo tần số | `tp_cdc_gray.xdc` (max_delay + bus_skew) |
| `tp_cdc_bus` | cấu hình cổng, lệnh trial, trạng thái trial, tần số đo, trial_id RX, `gen_end_tb` | `tp_cdc_bus.xdc` (max_delay dữ liệu) |

Build Vivado: định nghĩa macro `TP_XPM`, nạp hai file XDC theo module:

```
read_xdc -ref tp_cdc_bus  hw/rtl/core/tp_cdc_bus.xdc
read_xdc -ref tp_cdc_gray hw/rtl/core/tp_cdc_gray.xdc
```

Kiểm sau implement: `report_cdc` không có mục Critical/Unsafe trong `tp_top`, `report_bus_skew` đạt, không có cảnh báo
18-540 (yêu cầu `docs/07` §3, A4). **Chưa chạy**: môi trường A4 không có Vivado.

## 4. Mô phỏng

| Lệnh | Kiểm gì |
|---|---|
| `make -C hw/tb/mac_model` | mô hình MAC C3, DW 8 và 32 |
| `make -C hw/tb/mac_adapter` | adapter `tp_mac_pg292` (DW 8) và `tp_mac_pg211` (DW 32) trước mô hình IP: đệm khung ngắn, giữ beat khi lõi rút `tvalid`, line rate, tín hiệu bên cạnh |
| `make -C hw/tb/int` | lint `-Wall`; `tb_trial` (timebase, CDC, đo tần số, trial); `tb_regs` (AXI-Lite, khóa, START/STOP) |
| `make -C hw/tb/top` (`full` cho bản đầy đủ) | cosim hai chiều tp_top so với mô hình `model/`, DW 8 và 32 |

Cosim cần RTL của A2 và A3 trong `hw/rtl/core`; trước khi ghép, chạy với `EXT=<thư mục chứa nguồn>`.
