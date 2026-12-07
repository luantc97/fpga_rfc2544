# tp_mac_model — testbench tự kiểm (A4, hợp đồng C3)

Kiểm mô hình adapter MAC `hw/rtl/core/tp_mac_model.sv` (chỉ mô phỏng) ở `DW` = 8 và `DW` = 32. Đây cũng là phần
"`tp_mac_model` chạy được với một nguồn AXIS mẫu" của E2E-1 (`docs/07` §5).

```
make -C hw/tb/mac_model          # lint + chạy DW = 8 và 32 (~15 s)
```

Cần Verilator ≥ 5.0 (đã dùng 5.020). Bản build ở `hw/tb/mac_model/build/` (không commit).

Các bước kiểm (chi tiết ở đầu `tb_mac_model.sv`): toàn vẹn dữ liệu mọi kích thước biên 60…1614 B liền nhau; line rate
đúng (lệch ≤ 1 khung trên 4000 chu kỳ, gồm giới hạn một khung mỗi beat ở `DW` = 32); trễ cố định; `rx_tvalid` ngắt
quãng; `tx_tready` rớt giữa khung; rác ngoài `tkeep`; chèn lỗi FCS; phát hiện vi phạm giao thức TX; rút `tvalid` ở SOP
được chấp nhận; link xuống/lên; đổi mode 10G → 1G → 10G qua `dp_reset`; `pma_loopback`; `rx_inject`.

## Dùng `tp_mac_model` trong testbench khác

```systemverilog
tp_mac_model #(.DW(DW)) u_mac (
  .tx_clk, .rx_clk, .rst,
  .tx_tdata, .tx_tkeep, .tx_tlast, .tx_tvalid, .tx_tready,            // từ lõi (C3 §8.1)
  .rx_tdata, .rx_tkeep, .rx_tlast, .rx_tvalid, .rx_tuser,             // tới lõi (C3 §8.2)
  .link_up, .block_lock, .speed_act, .speed_req, .dp_reset, .stat_rx_pause, .pma_loopback,
  .wire_tx_tdata, .wire_tx_tkeep, .wire_tx_tlast, .wire_tx_tvalid,    // ra dây (miền tx_clk)
  .wire_rx_tdata, .wire_rx_tkeep, .wire_rx_tlast, .wire_rx_tvalid, .wire_rx_tuser,  // vào từ dây (miền rx_clk)
  .tx_frames, .tx_wire_frames, .rx_frames, .rx_dropped, .proto_err, .sop_withdraw);
```

- Nối `wire_tx_*` của cổng này vào `wire_rx_*` của cổng kia (cáp thẳng), qua mô hình DUT, hoặc bật `pma_loopback`.
- Đưa khung thẳng vào RX: `void'(u_mac.rx_inject(frame_bytes, err));`. Ép link: `u_mac.set_link(0)`.
- Tham số chính: `BPC_X1000_*` (byte dây mỗi chu kỳ × 1000 theo mode), `TX_LAT`, `RX_LAT`, `RX_GAP_PCT`,
  `TX_STALL_PCT`, `FCS_ERR_N`, `RX_GARBAGE`, `STRICT_AXIS`, `ERR_FATAL`, `SEED`.
- Kiểm "0 chu kỳ rỗng do generator" (A2): ở 100 %, `tx_tready` chỉ = 1 khi dây rảnh, nên mọi chu kỳ `tready && !tvalid`
  ngoài khung là chu kỳ generator bỏ lỡ.
