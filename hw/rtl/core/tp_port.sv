// tp_port.sv — Một cổng đo: ghép đường TX (A2: tp_gen, tp_txmux) và RX (A3: tp_rx) với cấu hình, trial, snapshot,
// timebase và kênh CDC (A4). docs/02 §1, §2, §3, §4; docs/04 §2–§3.
//
// Miền clock: axil_clk (cấu hình, lệnh snapshot, đọc shadow), tb_clk (lệnh trial), txk_clk (TX), rxk_clk (RX).
//  - Cấu hình tp_pcfg_t: tp_regs gửi cả khối mỗi lần đổi; hai kênh tp_cdc_bus sang txk và rxk; pcfg_busy = 1 khi một
//    trong hai đang gửi. Bản ở miền cổng chỉ đổi khi tp_regs không khóa (không có trial).
//  - Reset datapath (TX, RX) = axil_rst hoặc PORT_CTRL.DP_RESET, đồng bộ vào từng miền.
//  - Timebase 64 bit sang txk và rxk bằng mã Gray.
//  - Snapshot: xung axil → txk (chụp bộ đếm TX sống của tp_gen + tp_txmux vào shadow TX) và → rxk (tp_rx.snap_req);
//    SNAP_DONE khi cả hai báo xong. CLEAR tương tự (cnt_clear cho tp_gen/tp_txmux, clear_req cho tp_rx).
//  - Đọc bộ đếm: cnt_rd_addr (axil) → shadow TX (0x200…0x25F) hoặc tp_rx.rd_addr (0x300…0x6FF), tổ hợp; shadow chỉ
//    đổi ở snapshot nên đọc từ miền axil được (đường CDC tĩnh, set_max_delay -datapath_only).
//  - trial_id cho checker: xung prt_rxid (tb) kèm trial_id → rxk.
module tp_port
  import tp_regs_pkg::*;
  import tp_regs_rw_pkg::*;
#(
  parameter int DW         = 8,
  parameter int SLOW_BYTES = 8192,
  parameter bit PORT_IDX   = 1'b0       // 0 = p1, 1 = p2 (info[9] của test header)
) (
  // ---- axil
  input  logic            axil_clk,
  input  logic            axil_rst,
  input  tp_pcfg_t        pcfg,
  input  logic            pcfg_send,
  output logic            pcfg_busy,
  input  logic            dp_reset,
  input  logic            snap_req,
  input  logic            clear_req,
  output logic            snap_done,
  output logic            clear_done,
  input  logic [15:0]     cnt_rd_addr,
  output logic [63:0]     cnt_rd_data,
  output logic            cnt_rd_hit,
  // ---- tb
  input  logic            tb_clk,
  input  logic [63:0]     tb_now,
  input  logic            prt_start,
  output logic            prt_start_busy,
  input  logic            prt_stop,
  input  logic            prt_rxid,
  input  logic            trial_learn,
  input  logic [7:0]      trial_id,
  input  logic [63:0]     trial_start_tb,
  input  logic [63:0]     trial_duration,
  input  logic [63:0]     trial_phase2,
  input  logic [31:0]     trial_learn_interval,
  output logic            prt_done,
  output logic [63:0]     prt_end_tb,
  // ---- TX, miền txk_clk: C3 §8.1 tới adapter; slow TX vào (FIFO chế độ packet)
  input  logic            txk_clk,
  output logic [8*DW-1:0] tx_tdata,
  output logic [DW-1:0]   tx_tkeep,
  output logic            tx_tlast,
  output logic            tx_tvalid,
  input  logic            tx_tready,
  input  logic [8*DW-1:0] slow_tx_tdata,
  input  logic [DW-1:0]   slow_tx_tkeep,
  input  logic            slow_tx_tlast,
  input  logic            slow_tx_tvalid,
  output logic            slow_tx_tready,
  output logic            gen_active,     // gen_busy (txk)
  output logic            gen_underrun,   // dính tới trial_start; tp_regs đưa ra PORT_STATUS.GEN_UNDERRUN (ADR-017)
  // ---- RX, miền rxk_clk: C3 §8.2 từ adapter; slow RX ra
  input  logic            rxk_clk,
  input  logic [8*DW-1:0] rx_tdata,
  input  logic [DW-1:0]   rx_tkeep,
  input  logic            rx_tlast,
  input  logic            rx_tvalid,
  input  logic            rx_tuser,
  output logic [8*DW-1:0] slow_rx_tdata,
  output logic [DW-1:0]   slow_rx_tkeep,
  output logic            slow_rx_tlast,
  output logic            slow_rx_tvalid,
  input  logic            slow_rx_tready
);
  // =================================================================================================================
  // Reset từng miền
  logic rst_ax;
  logic tx_rst, rx_rst;
  assign rst_ax = axil_rst | dp_reset;
  logic rst_ax_q = 1'b1;
  always_ff @(posedge axil_clk) rst_ax_q <= rst_ax;
  tp_cdc_sync #(.W(1), .STAGES(3)) u_sync_txrst (.dst_clk(txk_clk), .src_d(rst_ax_q), .dst_q(tx_rst));
  tp_cdc_sync #(.W(1), .STAGES(3)) u_sync_rxrst (.dst_clk(rxk_clk), .src_d(rst_ax_q), .dst_q(rx_rst));

  // Cấu hình
  /* verilator lint_off UNUSEDSIGNAL */  // mỗi miền chỉ dùng phần cấu hình của mình
  tp_pcfg_t c_tx, c_rx;
  /* verilator lint_on UNUSEDSIGNAL */
  logic     busy_tx, busy_rx, v_tx_unused, v_rx_unused;
  tp_cdc_bus #(.W($bits(tp_pcfg_t))) u_cfg_tx (.src_clk(axil_clk), .src_send(pcfg_send), .src_data(pcfg),
    .src_busy(busy_tx), .dst_clk(txk_clk), .dst_valid(v_tx_unused), .dst_data(c_tx));
  tp_cdc_bus #(.W($bits(tp_pcfg_t))) u_cfg_rx (.src_clk(axil_clk), .src_send(pcfg_send), .src_data(pcfg),
    .src_busy(busy_rx), .dst_clk(rxk_clk), .dst_valid(v_rx_unused), .dst_data(c_rx));
  assign pcfg_busy = busy_tx | busy_rx;

  // Timebase
  logic [63:0] now_tx, now_rx;
  tp_cdc_gray #(.W(64)) u_now_tx (.src_clk(tb_clk), .src_cnt(tb_now), .dst_clk(txk_clk), .dst_cnt(now_tx));
  tp_cdc_gray #(.W(64)) u_now_rx (.src_clk(tb_clk), .src_cnt(tb_now), .dst_clk(rxk_clk), .dst_cnt(now_rx));

  // =================================================================================================================
  // TX
  logic        t_start, t_stop, t_learn;
  logic [7:0]  t_id;
  logic [63:0] t_stb, t_dur, t_ph2, g_end_tb;
  logic [31:0] t_li;
  logic        g_busy;

  tp_trial_port u_trial (
    .tb_clk, .prt_start, .prt_start_busy, .prt_stop,
    .trial_learn_tb(trial_learn), .trial_id_tb(trial_id), .trial_start_tb_tb(trial_start_tb),
    .trial_duration_tb(trial_duration), .trial_phase2_tb(trial_phase2), .learn_interval_tb(trial_learn_interval),
    .prt_done, .prt_end_tb,
    .txk_clk, .txk_rst(tx_rst), .trial_start(t_start), .trial_stop(t_stop), .trial_learn(t_learn), .trial_id(t_id),
    .trial_start_tb(t_stb), .trial_duration(t_dur), .trial_phase2(t_ph2), .learn_interval(t_li),
    .gen_busy(g_busy), .gen_end_tb(g_end_tb));

  logic            tx_snap, tx_clear;
  logic [63:0]     c_tx_pkts, c_tx_first, c_tx_last, c_learn_tx, c_inj_drop, c_inj_dup, c_inj_reo, c_inj_cor;
  logic [63:0]     c_bcast_tx, c_phase2_tb, c_slow_pkts, c_slow_bytes;
  logic [8*DW-1:0] g_tdata;
  logic [DW-1:0]   g_tkeep;
  logic            g_tlast, g_tvalid, g_tready;

  tp_gen #(.DW(DW)) u_gen (
    .clk(txk_clk), .rst(tx_rst), .tb_now(now_tx),
    .cfg_ip_ver(c_tx.port_ctrl[P_PORT_CTRL_IP_VER_LSB]),
    .cfg_udp_csum_v4(c_tx.port_ctrl[P_PORT_CTRL_UDP_CSUM_V4_LSB]),
    .cfg_ip_size(c_tx.ip_size[10:0]),
    .cfg_rate_inc({c_tx.rate_inc_int[7:0], c_tx.rate_inc_frac}),
    .cfg_rate2_inc({c_tx.rate2_inc_int[7:0], c_tx.rate2_inc_frac}),
    .cfg_udp_ports(c_tx.udp_ports),
    .cfg_dst_mac(c_tx.dst_mac[47:0]),
    .cfg_src_mac(c_tx.src_mac[47:0]),
    .cfg_ipv4_src(c_tx.ipv4_src),
    .cfg_ipv4_dst(c_tx.ipv4_dst),
    .cfg_ipv4_hdr_csum(c_tx.ipv4_hdr_csum[15:0]),
    .cfg_tos_ttl(c_tx.tos_ttl[15:0]),
    .cfg_ipv6_src({c_tx.ipv6_src[0], c_tx.ipv6_src[1], c_tx.ipv6_src[2], c_tx.ipv6_src[3]}),
    .cfg_ipv6_dst({c_tx.ipv6_dst[0], c_tx.ipv6_dst[1], c_tx.ipv6_dst[2], c_tx.ipv6_dst[3]}),
    .cfg_inj_ctrl(c_tx.inj_ctrl),
    .cfg_inj_drop_n(c_tx.inj_drop_n),
    .cfg_inj_dup_n(c_tx.inj_dup_n),
    .cfg_inj_reorder_n(c_tx.inj_reorder_n),
    .cfg_inj_corrupt_n(c_tx.inj_corrupt_n),
    .cfg_pkt_limit(c_tx.pkt_limit),
    .cfg_burst_n(c_tx.burst_n),
    .cfg_burst_period(c_tx.burst_period),
    .cfg_bcast_n(c_tx.bcast_n),
    .cfg_seq_start(c_tx.seq_start),
    .cfg_src_port(PORT_IDX),
    .trial_start(t_start), .trial_stop(t_stop), .trial_learn(t_learn), .trial_id(t_id),
    .trial_start_tb(t_stb), .trial_duration(t_dur), .trial_phase2(t_ph2), .learn_interval(t_li),
    .gen_busy(g_busy), .gen_end_tb(g_end_tb), .gen_underrun,
    .tx_tdata(g_tdata), .tx_tkeep(g_tkeep), .tx_tlast(g_tlast), .tx_tvalid(g_tvalid), .tx_tready(g_tready),
    .cnt_clear(tx_clear),
    .tx_pkts(c_tx_pkts), .tx_first_tb(c_tx_first), .tx_last_tb(c_tx_last), .learn_tx(c_learn_tx),
    .inj_drop(c_inj_drop), .inj_dup(c_inj_dup), .inj_reorder(c_inj_reo), .inj_corrupt(c_inj_cor),
    .bcast_tx(c_bcast_tx), .phase2_tb(c_phase2_tb));
  assign gen_active = g_busy;

  tp_txmux #(.DW(DW)) u_mux (
    .clk(txk_clk), .rst(tx_rst),
    .g_tdata, .g_tkeep, .g_tlast, .g_tvalid, .g_tready,
    .s_tdata(slow_tx_tdata), .s_tkeep(slow_tx_tkeep), .s_tlast(slow_tx_tlast), .s_tvalid(slow_tx_tvalid),
    .s_tready(slow_tx_tready),
    .m_tdata(tx_tdata), .m_tkeep(tx_tkeep), .m_tlast(tx_tlast), .m_tvalid(tx_tvalid), .m_tready(tx_tready),
    .cnt_clear(tx_clear), .slow_tx_pkts(c_slow_pkts), .slow_tx_bytes(c_slow_bytes));

  // Shadow TX (04 §3.1), chụp ở xung snapshot miền txk
  logic [63:0] sh_tx [12];
  logic        tx_snap_done, tx_clear_done;
  tp_cdc_pulse u_txs (.src_clk(axil_clk), .src_pulse(snap_req),  .dst_clk(txk_clk), .dst_pulse(tx_snap));
  tp_cdc_pulse u_txc (.src_clk(axil_clk), .src_pulse(clear_req), .dst_clk(txk_clk), .dst_pulse(tx_clear));
  initial for (int i = 0; i < 12; i++) sh_tx[i] = '0;
  always_ff @(posedge txk_clk) begin
    tx_snap_done  <= tx_snap;
    tx_clear_done <= tx_clear;
    if (tx_snap) begin
      sh_tx[0]  <= c_tx_pkts;   sh_tx[1]  <= c_tx_first;  sh_tx[2]  <= c_tx_last;   sh_tx[3]  <= c_learn_tx;
      sh_tx[4]  <= c_slow_pkts; sh_tx[5]  <= c_slow_bytes; sh_tx[6] <= c_inj_drop;  sh_tx[7]  <= c_inj_dup;
      sh_tx[8]  <= c_inj_reo;   sh_tx[9]  <= c_inj_cor;   sh_tx[10] <= c_bcast_tx;  sh_tx[11] <= c_phase2_tb;
    end
  end
  logic tx_sd_ax, tx_cd_ax;
  tp_cdc_pulse u_txsd (.src_clk(txk_clk), .src_pulse(tx_snap_done),  .dst_clk(axil_clk), .dst_pulse(tx_sd_ax));
  tp_cdc_pulse u_txcd (.src_clk(txk_clk), .src_pulse(tx_clear_done), .dst_clk(axil_clk), .dst_pulse(tx_cd_ax));

  // =================================================================================================================
  // RX
  logic       rx_snap, rx_clear, rx_snap_done, rx_clear_done;
  logic [7:0] rx_trial_id;
  logic       rxid_v_unused, rxid_busy_unused;
  logic [63:0] rx_rd_data;
  logic        rx_rd_hit, err_spacing_unused;
  tp_cdc_pulse u_rxs (.src_clk(axil_clk), .src_pulse(snap_req),  .dst_clk(rxk_clk), .dst_pulse(rx_snap));
  tp_cdc_pulse u_rxc (.src_clk(axil_clk), .src_pulse(clear_req), .dst_clk(rxk_clk), .dst_pulse(rx_clear));
  tp_cdc_bus #(.W(8)) u_rxid (.src_clk(tb_clk), .src_send(prt_rxid), .src_data(trial_id), .src_busy(rxid_busy_unused),
                              .dst_clk(rxk_clk), .dst_valid(rxid_v_unused), .dst_data(rx_trial_id));

  tp_rx #(.DW(DW), .SLOW_BYTES(SLOW_BYTES)) u_rx (
    .clk(rxk_clk), .rst(rx_rst),
    .rx_tdata, .rx_tkeep, .rx_tlast, .rx_tvalid, .rx_tuser,
    .tb_now(now_rx),
    .cfg_ip_ver(c_rx.port_ctrl[P_PORT_CTRL_IP_VER_LSB]),
    .cfg_port_mac(c_rx.src_mac[47:0]),
    .cfg_ipv4(c_rx.ipv4_src),
    .cfg_ipv6({c_rx.ipv6_src[0], c_rx.ipv6_src[1], c_rx.ipv6_src[2], c_rx.ipv6_src[3]}),
    .cfg_test_port(c_rx.udp_ports[15:0]),
    .cfg_mcast_mac({c_rx.mcast_mac[3][47:0], c_rx.mcast_mac[2][47:0], c_rx.mcast_mac[1][47:0], c_rx.mcast_mac[0][47:0]}),
    .cfg_mcast_en(c_rx.mcast_en[3:0]),
    .cfg_cls_to_linux(c_rx.cls_to_linux[5:0]),
    .cfg_trial_id(rx_trial_id),
    .cfg_seq_start(c_rx.seq_start),
    .cfg_hist_offset(c_rx.hist_offset),
    .cfg_hist_shift(c_rx.hist_shift[4:0]),
    .snap_req(rx_snap), .clear_req(rx_clear), .snap_done(rx_snap_done), .clear_done(rx_clear_done),
    .rd_addr(cnt_rd_addr), .rd_data(rx_rd_data), .rd_hit(rx_rd_hit),
    .slow_tdata(slow_rx_tdata), .slow_tkeep(slow_rx_tkeep), .slow_tlast(slow_rx_tlast), .slow_tvalid(slow_rx_tvalid),
    .slow_tready(slow_rx_tready),
    .err_spacing(err_spacing_unused));

  logic rx_sd_ax, rx_cd_ax;
  tp_cdc_pulse u_rxsd (.src_clk(rxk_clk), .src_pulse(rx_snap_done),  .dst_clk(axil_clk), .dst_pulse(rx_sd_ax));
  tp_cdc_pulse u_rxcd (.src_clk(rxk_clk), .src_pulse(rx_clear_done), .dst_clk(axil_clk), .dst_pulse(rx_cd_ax));

  // =================================================================================================================
  // Gộp báo xong (axil): xong khi cả TX và RX đã báo
  logic snap_wtx, snap_wrx, clr_wtx, clr_wrx;
  always_ff @(posedge axil_clk) begin
    snap_done  <= 1'b0;
    clear_done <= 1'b0;
    if (axil_rst) begin
      snap_wtx <= 1'b0; snap_wrx <= 1'b0; clr_wtx <= 1'b0; clr_wrx <= 1'b0;
    end else begin
      logic swt, swr, cwt, cwr;
      swt = snap_wtx | snap_req;  swr = snap_wrx | snap_req;
      cwt = clr_wtx  | clear_req; cwr = clr_wrx  | clear_req;
      if (tx_sd_ax) swt = 1'b0;
      if (rx_sd_ax) swr = 1'b0;
      if (tx_cd_ax) cwt = 1'b0;
      if (rx_cd_ax) cwr = 1'b0;
      if ((snap_wtx | snap_wrx) && !swt && !swr) snap_done <= 1'b1;
      if ((clr_wtx | clr_wrx) && !cwt && !cwr)   clear_done <= 1'b1;
      snap_wtx <= swt; snap_wrx <= swr; clr_wtx <= cwt; clr_wrx <= cwr;
    end
  end

  // Đọc bộ đếm: TX shadow 0x200…0x25F, còn lại tp_rx
  always_comb begin
    cnt_rd_hit  = 1'b0;
    cnt_rd_data = '0;
    if (cnt_rd_addr >= 16'h0200 && cnt_rd_addr < 16'h0260) begin
      cnt_rd_hit  = 1'b1;
      cnt_rd_data = sh_tx[4'((cnt_rd_addr - 16'h0200) >> 3)];
    end else if (rx_rd_hit) begin
      cnt_rd_hit  = 1'b1;
      cnt_rd_data = rx_rd_data;
    end
  end

endmodule
