// tp_rx — đường nhận của một cổng (A3): tp_cls → tp_slow_rx_buf, tp_cls_cnt, tp_checker.
// Toàn bộ chạy ở miền rxk_clk. Giao diện với tích hợp (A4) mô tả ở hw/rtl/core/tp_rx.md.

module tp_rx
  import tp_rx_pkg::*;
#(
  parameter int DW         = 8,      // byte/beat: 8 (bản 10G) hoặc 32 (bản 40G)
  parameter int SLOW_BYTES = 8192    // dung lượng bộ đệm slow RX (byte, lũy thừa của 2)
) (
  input  logic                 clk,          // rxk_clk
  input  logic                 rst,          // reset đồng bộ (gồm DP_RESET)

  // C3 RX (02 §8.2)
  input  logic [8*DW-1:0]      rx_tdata,
  input  logic [DW-1:0]        rx_tkeep,
  input  logic                 rx_tlast,
  input  logic                 rx_tvalid,
  input  logic                 rx_tuser,

  input  logic [63:0]          tb_now,       // timebase đã qua CDC sang rxk_clk

  // Cấu hình cổng (04 §2), đã qua CDC, chỉ đổi khi cổng rảnh
  input  logic                 cfg_ip_ver,
  input  logic [47:0]          cfg_port_mac,
  input  logic [31:0]          cfg_ipv4,
  input  logic [127:0]         cfg_ipv6,
  input  logic [15:0]          cfg_test_port,
  input  logic [4*48-1:0]      cfg_mcast_mac,
  input  logic [3:0]           cfg_mcast_en,
  input  logic [5:0]           cfg_cls_to_linux,
  input  logic [7:0]           cfg_trial_id,
  input  logic [31:0]          cfg_seq_start,
  input  logic [31:0]          cfg_hist_offset,
  input  logic [4:0]           cfg_hist_shift,

  // SNAP_CTRL (xung một chu kỳ ở miền rxk_clk) và báo xong
  input  logic                 snap_req,
  input  logic                 clear_req,
  output logic                 snap_done,
  output logic                 clear_done,

  // Đọc shadow: offset byte trong khối cổng (0x300 … 0x6F8, căn 8). Tổ hợp từ shadow.
  input  logic [15:0]          rd_addr,
  output logic [63:0]          rd_data,
  output logic                 rd_hit,

  // Slow RX ra Linux (AXI4-Stream có tready, miền rxk_clk)
  output logic [8*DW-1:0]      slow_tdata,
  output logic [DW-1:0]        slow_tkeep,
  output logic                 slow_tlast,
  output logic                 slow_tvalid,
  input  logic                 slow_tready,

  output logic                 err_spacing   // chỉ để mô phỏng/ILA
);

  initial begin
    if (DW != 8 && DW != 32) $error("tp_rx: DW phải là 8 hoặc 32");
  end

  logic            s2_valid, s2_last;
  logic [8*DW-1:0] s2_data;
  logic [DW-1:0]   s2_keep;
  logic            rec_valid, rec_linux, rec_bcast, rec_learning, rec_len_ok, rec_payload_ok;
  cat_e            rec_cat;
  logic [7:0]      rec_trial_id;
  logic [31:0]     rec_seq;
  logic [63:0]     rec_tx_ts, rec_rx_tb;
  logic [15:0]     rec_len;

  tp_cls #(.DW(DW)) u_cls (
    .clk, .rst,
    .rx_tdata, .rx_tkeep, .rx_tlast, .rx_tvalid, .rx_tuser,
    .tb_now,
    .cfg_ip_ver, .cfg_port_mac, .cfg_ipv4, .cfg_ipv6, .cfg_test_port, .cfg_mcast_mac, .cfg_mcast_en,
    .cfg_cls_to_linux,
    .s2_valid, .s2_data, .s2_keep, .s2_last,
    .rec_valid, .rec_cat, .rec_linux, .rec_bcast, .rec_trial_id, .rec_learning, .rec_seq, .rec_tx_ts,
    .rec_len, .rec_len_ok, .rec_payload_ok, .rec_rx_tb
  );

  logic slow_commit, slow_ovf;

  tp_slow_rx_buf #(.DW(DW), .SLOW_BYTES(SLOW_BYTES)) u_slow (
    .clk, .rst,
    .in_valid     (s2_valid),
    .in_data      (s2_data),
    .in_keep      (s2_keep),
    .in_last      (s2_last),
    .eop_linux    (rec_linux),
    .commit_pulse (slow_commit),
    .ovf_pulse    (slow_ovf),
    .m_tdata      (slow_tdata),
    .m_tkeep      (slow_tkeep),
    .m_tlast      (slow_tlast),
    .m_tvalid     (slow_tvalid),
    .m_tready     (slow_tready)
  );

  logic [63:0] cls_rd, chk_rd;
  logic        cls_hit, chk_hit;

  tp_cls_cnt u_cnt (
    .clk, .rst,
    .rec_valid, .rec_cat,
    .slow_commit, .slow_ovf,
    .snap   (snap_req),
    .clear  (clear_req),
    .rd_addr,
    .rd_data (cls_rd),
    .rd_hit  (cls_hit)
  );

  logic chk_snap, chk_clear;

  tp_checker u_chk (
    .clk, .rst,
    .cfg_trial_id, .cfg_seq_start, .cfg_hist_offset, .cfg_hist_shift,
    .rec_valid, .rec_cat, .rec_bcast, .rec_trial_id, .rec_learning, .rec_seq, .rec_tx_ts, .rec_len,
    .rec_len_ok, .rec_payload_ok, .rec_rx_tb,
    .snap_in   (snap_req),
    .clear_in  (clear_req),
    .snap_out  (chk_snap),
    .clear_out (chk_clear),
    .rd_addr,
    .rd_data   (chk_rd),
    .rd_hit    (chk_hit),
    .err_spacing
  );

  always_ff @(posedge clk) begin
    if (rst) begin
      snap_done  <= 1'b0;
      clear_done <= 1'b0;
    end else begin
      snap_done  <= chk_snap;
      clear_done <= chk_clear;
    end
  end

  assign rd_hit  = cls_hit | chk_hit;
  assign rd_data = cls_hit ? cls_rd : chk_rd;

endmodule
