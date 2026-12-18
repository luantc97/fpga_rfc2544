// tp_top.sv — Đỉnh lõi đo (A4): tp_regs + tp_timebase + tp_trial + NPORT × tp_port + đo tần số. docs/02 §1.
// Không chứa adapter MAC (tp_mac_pg292 / tp_mac_pg211 nằm ở mức board, nối vào cổng C3 dưới đây) và không chứa
// FIFO slow path (axi_fifo_mm_s + FIFO async chế độ packet nằm trong BD). Cổng theo cổng đo k ở [k] hoặc lát [k·w +: w].
module tp_top
  import tp_regs_rw_pkg::*;
#(
  parameter int      NP          = 2,
  parameter int      DW          = 8,
  parameter longint  TB_FREQ_HZ  = 156_250_000,
  parameter longint  BUILD_ID    = 0,
  parameter longint  RTL_VERSION = 64'h0001_0000,
  parameter int      VARIANT     = 1,
  parameter longint  CLK_HZ_1G   = 125_000_000,
  parameter longint  CLK_HZ_10G  = 156_250_000,
  parameter longint  CLK_HZ_40G  = 156_250_000,
  parameter int      SLOW_BYTES  = 8192,
  parameter logic [1:0] MOD_INFO_VALID = 2'd0
) (
  input  logic                axil_clk,
  input  logic                axil_rst,
  input  logic [15:0]         s_awaddr,
  input  logic                s_awvalid,
  output logic                s_awready,
  input  logic [31:0]         s_wdata,
  input  logic [3:0]          s_wstrb,
  input  logic                s_wvalid,
  output logic                s_wready,
  output logic [1:0]          s_bresp,
  output logic                s_bvalid,
  input  logic                s_bready,
  input  logic [15:0]         s_araddr,
  input  logic                s_arvalid,
  output logic                s_arready,
  output logic [31:0]         s_rdata,
  output logic [1:0]          s_rresp,
  output logic                s_rvalid,
  input  logic                s_rready,
  output logic                irq,

  input  logic                tb_clk,
  input  logic                tb_rst,

  // C3 mỗi cổng
  input  logic [NP-1:0]       txk_clk,
  output logic [NP*8*DW-1:0]  tx_tdata,
  output logic [NP*DW-1:0]    tx_tkeep,
  output logic [NP-1:0]       tx_tlast,
  output logic [NP-1:0]       tx_tvalid,
  input  logic [NP-1:0]       tx_tready,
  input  logic [NP-1:0]       rxk_clk,
  input  logic [NP*8*DW-1:0]  rx_tdata,
  input  logic [NP*DW-1:0]    rx_tkeep,
  input  logic [NP-1:0]       rx_tlast,
  input  logic [NP-1:0]       rx_tvalid,
  input  logic [NP-1:0]       rx_tuser,
  input  logic [NP-1:0]       link_up,
  input  logic [NP-1:0]       block_lock,
  input  logic [NP*2-1:0]     speed_act,
  output logic [NP*2-1:0]     speed_req,
  output logic [NP-1:0]       dp_reset,
  output logic [NP-1:0]       pma_loopback,
  input  logic [NP-1:0]       mod_present,
  input  logic [NP-1:0]       mod_los,

  // Slow path mỗi cổng (TX ở txk_clk, RX ở rxk_clk)
  input  logic [NP*8*DW-1:0]  slow_tx_tdata,
  input  logic [NP*DW-1:0]    slow_tx_tkeep,
  input  logic [NP-1:0]       slow_tx_tlast,
  input  logic [NP-1:0]       slow_tx_tvalid,
  output logic [NP-1:0]       slow_tx_tready,
  output logic [NP*8*DW-1:0]  slow_rx_tdata,
  output logic [NP*DW-1:0]    slow_rx_tkeep,
  output logic [NP-1:0]       slow_rx_tlast,
  output logic [NP-1:0]       slow_rx_tvalid,
  input  logic [NP-1:0]       slow_rx_tready,

  output logic [NP-1:0]       gen_underrun     // gỡ lỗi (cũng vào PORT_STATUS.GEN_UNDERRUN)
);
  logic [63:0] tb_now;
  tp_timebase u_tb (.tb_clk, .tb_rst, .tb_now);

  logic cmd_start, cmd_stop, cmd_learn;
  logic [NP-1:0] cmd_mask;
  logic [7:0] cmd_id;
  logic [63:0] cmd_dur, cmd_ph2;
  logic [31:0] cmd_lead, cmd_li;
  logic st_busy, st_done, st_ab, st_learn, st_irq;
  logic [63:0] st_stb, st_etb;
  logic [NP-1:0] prt_start, prt_busy, prt_stop, prt_done;
  logic prt_rxid;
  logic tl; logic [7:0] tid; logic [63:0] tstb, tdur, tph2; logic [31:0] tli;
  logic [NP*64-1:0] prt_end;
  logic [NP*32-1:0] tx_hz, rx_hz;

  tp_pcfg_t        pcfg [NP];
  logic [NP-1:0]   pcfg_send, pcfg_busy, snap_req, clear_req, snap_done, clear_done, cnt_hit, gen_active;
  logic [15:0]     cnt_addr;
  logic [NP*64-1:0] cnt_data;

  tp_regs #(.NP(NP), .TB_FREQ_HZ(TB_FREQ_HZ), .DW(DW), .BUILD_ID(BUILD_ID), .RTL_VERSION(RTL_VERSION),
            .VARIANT(VARIANT), .CLK_HZ_1G(CLK_HZ_1G), .CLK_HZ_10G(CLK_HZ_10G), .CLK_HZ_40G(CLK_HZ_40G),
            .MOD_INFO_VALID(MOD_INFO_VALID)) u_regs (
    .axil_clk, .axil_rst, .s_awaddr, .s_awvalid, .s_awready, .s_wdata, .s_wstrb, .s_wvalid, .s_wready, .s_bresp,
    .s_bvalid, .s_bready, .s_araddr, .s_arvalid, .s_arready, .s_rdata, .s_rresp, .s_rvalid, .s_rready, .irq,
    .tb_clk, .tb_now, .cmd_start, .cmd_stop, .cmd_learn, .cmd_mask, .cmd_trial_id(cmd_id), .cmd_duration(cmd_dur),
    .cmd_lead, .cmd_phase2(cmd_ph2), .cmd_learn_interval(cmd_li), .st_busy, .st_done, .st_aborted(st_ab),
    .st_learn_mode(st_learn), .st_start_tb(st_stb), .st_end_tb(st_etb), .st_irq_done(st_irq),
    .tx_meas_hz(tx_hz), .rx_meas_hz(rx_hz),
    .pcfg, .pcfg_send, .pcfg_busy, .dp_reset, .speed_req, .snap_req, .clear_req, .snap_done, .clear_done,
    .cnt_rd_addr(cnt_addr), .cnt_rd_data(cnt_data), .cnt_rd_hit(cnt_hit),
    .link_up, .block_lock, .speed_act, .gen_active, .mod_present, .mod_los, .gen_underrun);

  tp_trial #(.NPORT(NP)) u_trial (
    .tb_clk, .tb_rst, .tb_now, .cmd_start, .cmd_stop, .cmd_learn, .cmd_mask, .cmd_trial_id(cmd_id),
    .cmd_duration(cmd_dur), .cmd_lead, .cmd_phase2(cmd_ph2), .cmd_learn_interval(cmd_li),
    .prt_start, .prt_start_busy(prt_busy), .prt_stop, .prt_rxid, .trial_learn(tl), .trial_id(tid),
    .trial_start_tb(tstb), .trial_duration(tdur), .trial_phase2(tph2), .trial_learn_interval(tli),
    .prt_done, .prt_end_tb(prt_end), .st_busy, .st_done, .st_aborted(st_ab), .st_learn_mode(st_learn),
    .st_start_tb(st_stb), .st_end_tb(st_etb), .irq_done(st_irq));

  assign pma_loopback = '0;   // dự trữ (docs/02 §8.3): loopback điều khiển qua thanh ghi IP từ macdrv

  for (genvar k = 0; k < NP; k++) begin : g_port
    tp_freqmeter #(.TB_FREQ_HZ(TB_FREQ_HZ)) u_ftx (.tb_clk, .tb_rst, .meas_clk(txk_clk[k]), .meas_hz(tx_hz[32*k +: 32]));
    tp_freqmeter #(.TB_FREQ_HZ(TB_FREQ_HZ)) u_frx (.tb_clk, .tb_rst, .meas_clk(rxk_clk[k]), .meas_hz(rx_hz[32*k +: 32]));

    tp_port #(.DW(DW), .SLOW_BYTES(SLOW_BYTES), .PORT_IDX(k[0])) u_port (
      .axil_clk, .axil_rst, .pcfg(pcfg[k]), .pcfg_send(pcfg_send[k]), .pcfg_busy(pcfg_busy[k]), .dp_reset(dp_reset[k]),
      .snap_req(snap_req[k]), .clear_req(clear_req[k]), .snap_done(snap_done[k]), .clear_done(clear_done[k]),
      .cnt_rd_addr(cnt_addr), .cnt_rd_data(cnt_data[64*k +: 64]), .cnt_rd_hit(cnt_hit[k]),
      .tb_clk, .tb_now, .prt_start(prt_start[k]), .prt_start_busy(prt_busy[k]), .prt_stop(prt_stop[k]),
      .prt_rxid, .trial_learn(tl), .trial_id(tid), .trial_start_tb(tstb), .trial_duration(tdur), .trial_phase2(tph2),
      .trial_learn_interval(tli), .prt_done(prt_done[k]), .prt_end_tb(prt_end[64*k +: 64]),
      .txk_clk(txk_clk[k]),
      .tx_tdata(tx_tdata[8*DW*k +: 8*DW]), .tx_tkeep(tx_tkeep[DW*k +: DW]), .tx_tlast(tx_tlast[k]),
      .tx_tvalid(tx_tvalid[k]), .tx_tready(tx_tready[k]),
      .slow_tx_tdata(slow_tx_tdata[8*DW*k +: 8*DW]), .slow_tx_tkeep(slow_tx_tkeep[DW*k +: DW]),
      .slow_tx_tlast(slow_tx_tlast[k]), .slow_tx_tvalid(slow_tx_tvalid[k]), .slow_tx_tready(slow_tx_tready[k]),
      .gen_active(gen_active[k]), .gen_underrun(gen_underrun[k]),
      .rxk_clk(rxk_clk[k]),
      .rx_tdata(rx_tdata[8*DW*k +: 8*DW]), .rx_tkeep(rx_tkeep[DW*k +: DW]), .rx_tlast(rx_tlast[k]),
      .rx_tvalid(rx_tvalid[k]), .rx_tuser(rx_tuser[k]),
      .slow_rx_tdata(slow_rx_tdata[8*DW*k +: 8*DW]), .slow_rx_tkeep(slow_rx_tkeep[DW*k +: DW]),
      .slow_rx_tlast(slow_rx_tlast[k]), .slow_rx_tvalid(slow_rx_tvalid[k]), .slow_rx_tready(slow_rx_tready[k]));
  end
endmodule
