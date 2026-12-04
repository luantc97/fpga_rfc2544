// tp_tx_ooc_top — vỏ chỉ dùng cho synth OOC (hw/syn/ooc_tx.tcl): tp_gen + tp_txmux của một cổng.
// Cấu hình được chốt vào thanh ghi từ một cổng nối tiếp đơn giản để tổng hợp không rút gọn logic theo hằng và
// số chân ra vừa phải. Không dùng trong thiết kế thật (A4 viết tp_port/tp_top).

module tp_tx_ooc_top #(
  parameter int DW = 8
) (
  input  logic            clk,
  input  logic            rst,
  input  logic [63:0]     tb_now,
  input  logic            cfg_shift,      // dịch 1 bit cấu hình vào chuỗi thanh ghi
  input  logic            cfg_bit,
  input  logic            trial_start,
  input  logic            trial_stop,
  input  logic            cnt_clear,
  input  logic [8*DW-1:0] s_tdata,
  input  logic [DW-1:0]   s_tkeep,
  input  logic            s_tlast,
  input  logic            s_tvalid,
  output logic            s_tready,
  output logic [8*DW-1:0] m_tdata,
  output logic [DW-1:0]   m_tkeep,
  output logic            m_tlast,
  output logic            m_tvalid,
  input  logic            m_tready,
  output logic            gen_busy,
  output logic            gen_underrun,
  input  logic [3:0]      cnt_sel,
  output logic [63:0]     cnt_out
);

  localparam int CFGW = 1 + 1 + 11 + 40 + 40 + 32 + 48 + 48 + 32 + 32 + 16 + 16 + 128 + 128 + 32 * 5 + 64
                      + 32 * 4 + 1 + 1 + 8 + 64 * 3 + 32;
  logic [CFGW-1:0] cfg;
  always_ff @(posedge clk) if (cfg_shift) cfg <= {cfg[CFGW-2:0], cfg_bit};

  logic [8*DW-1:0] g_tdata;
  logic [DW-1:0]   g_tkeep;
  logic            g_tlast, g_tvalid, g_tready;
  logic [63:0]     c [12];
  logic [63:0]     gen_end_tb;

  tp_gen #(.DW(DW)) u_gen (
    .clk, .rst, .tb_now,
    .cfg_ip_ver        (cfg[0]),
    .cfg_udp_csum_v4   (cfg[1]),
    .cfg_ip_size       (cfg[12:2]),
    .cfg_rate_inc      (cfg[52:13]),
    .cfg_rate2_inc     (cfg[92:53]),
    .cfg_udp_ports     (cfg[124:93]),
    .cfg_dst_mac       (cfg[172:125]),
    .cfg_src_mac       (cfg[220:173]),
    .cfg_ipv4_src      (cfg[252:221]),
    .cfg_ipv4_dst      (cfg[284:253]),
    .cfg_ipv4_hdr_csum (cfg[300:285]),
    .cfg_tos_ttl       (cfg[316:301]),
    .cfg_ipv6_src      (cfg[444:317]),
    .cfg_ipv6_dst      (cfg[572:445]),
    .cfg_inj_ctrl      (cfg[604:573]),
    .cfg_inj_drop_n    (cfg[636:605]),
    .cfg_inj_dup_n     (cfg[668:637]),
    .cfg_inj_reorder_n (cfg[700:669]),
    .cfg_inj_corrupt_n (cfg[732:701]),
    .cfg_pkt_limit     (cfg[796:733]),
    .cfg_burst_n       (cfg[828:797]),
    .cfg_burst_period  (cfg[860:829]),
    .cfg_bcast_n       (cfg[892:861]),
    .cfg_seq_start     (cfg[924:893]),
    .cfg_src_port      (cfg[925]),
    .trial_start, .trial_stop,
    .trial_learn       (cfg[926]),
    .trial_id          (cfg[934:927]),
    .trial_start_tb    (cfg[998:935]),
    .trial_duration    (cfg[1062:999]),
    .trial_phase2      (cfg[1126:1063]),
    .learn_interval    (cfg[1158:1127]),
    .gen_busy, .gen_end_tb, .gen_underrun,
    .tx_tdata (g_tdata), .tx_tkeep (g_tkeep), .tx_tlast (g_tlast), .tx_tvalid (g_tvalid), .tx_tready (g_tready),
    .cnt_clear,
    .tx_pkts (c[0]), .tx_first_tb (c[1]), .tx_last_tb (c[2]), .learn_tx (c[3]), .inj_drop (c[4]), .inj_dup (c[5]),
    .inj_reorder (c[6]), .inj_corrupt (c[7]), .bcast_tx (c[8]), .phase2_tb (c[9])
  );

  tp_txmux #(.DW(DW)) u_mux (
    .clk, .rst,
    .g_tdata, .g_tkeep, .g_tlast, .g_tvalid, .g_tready,
    .s_tdata, .s_tkeep, .s_tlast, .s_tvalid, .s_tready,
    .m_tdata, .m_tkeep, .m_tlast, .m_tvalid, .m_tready,
    .cnt_clear, .slow_tx_pkts (c[10]), .slow_tx_bytes (c[11])
  );

  always_ff @(posedge clk) cnt_out <= (cnt_sel < 12) ? c[cnt_sel] : gen_end_tb;

endmodule
