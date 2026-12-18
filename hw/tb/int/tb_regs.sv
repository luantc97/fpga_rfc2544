// tb_regs.sv — Kiểm tp_regs (AXI-Lite, C2) cùng tp_trial, tp_trial_port, generator và cổng giả (A4).
// Clock: axil 100 MHz, tb 156,25 MHz, cổng 1 156,25 MHz (lệch pha), cổng 2 161,13 MHz (có thể tắt).
// Mô hình kỳ vọng cho thanh ghi RW lấy từ tp_regs_rw_pkg (sinh từ YAML), nên mọi thanh ghi RW trong YAML đều được quét.
module tb_regs;
  import tp_regs_pkg::*;
  import tp_regs_rw_pkg::*;

  localparam longint TBF = 156_250_000;
  localparam int NP = 2;
  logic ax = 0, tb = 0, c1 = 0, c2 = 0;
  bit   c2_en = 1;
  always #5.0 ax = ~ax;
  always #3.2 tb = ~tb;
  initial begin #0.7; forever #3.2 c1 = ~c1; end
  always #3.103 if (c2_en) c2 = ~c2;
  logic ax_rst = 1, tb_rst = 1;

  int fails = 0;
  task automatic check(input bit ok, input string what);
    if (ok) $display("PASS  %s", what); else begin $display("FAIL  %s", what); fails++; end
  endtask

  // ---------------------------------------------------------------------------------------------------------------
  logic [15:0] awaddr, araddr; logic awvalid = 0, awready, wvalid = 0, wready, bvalid, bready = 1;
  logic [31:0] wdata, rdata; logic [3:0] wstrb; logic [1:0] bresp, rresp;
  logic arvalid = 0, arready, rvalid, rready = 1, irq;

  logic [63:0] tb_now;
  tp_timebase u_tbase (.tb_clk(tb), .tb_rst, .tb_now);

  logic cmd_start, cmd_stop, cmd_learn; logic [NP-1:0] cmd_mask; logic [7:0] cmd_id;
  logic [63:0] cmd_dur, cmd_ph2; logic [31:0] cmd_lead, cmd_li;
  logic st_busy, st_done, st_ab, st_learn, st_irq; logic [63:0] st_stb, st_etb;
  logic [NP-1:0] prt_start, prt_busy, prt_stop, prt_done; logic prt_rxid;
  logic tl; logic [7:0] tid; logic [63:0] tstb, tdur, tph2; logic [31:0] tli; logic [127:0] prt_end;
  logic [63:0] tx_hz, rx_hz;

  tp_pcfg_t pcfg [NP];
  logic [NP-1:0] pcfg_send, pcfg_busy, dp_reset, snap_req, clear_req, snap_done, clear_done, cnt_hit;
  logic [NP*2-1:0] speed_req, speed_act = 4'b0101;
  logic [15:0] cnt_addr; logic [127:0] cnt_data;
  logic [NP-1:0] link_up = 2'b11, gen_active = 0, gen_ur = 0;

  tp_regs #(.NP(NP), .TB_FREQ_HZ(TBF), .DW(8), .BUILD_ID(1234), .RTL_VERSION(64'h0001_0203), .VARIANT(1)) dut (
    .axil_clk(ax), .axil_rst(ax_rst),
    .s_awaddr(awaddr), .s_awvalid(awvalid), .s_awready(awready), .s_wdata(wdata), .s_wstrb(wstrb), .s_wvalid(wvalid),
    .s_wready(wready), .s_bresp(bresp), .s_bvalid(bvalid), .s_bready(bready), .s_araddr(araddr), .s_arvalid(arvalid),
    .s_arready(arready), .s_rdata(rdata), .s_rresp(rresp), .s_rvalid(rvalid), .s_rready(rready), .irq,
    .tb_clk(tb), .tb_now, .cmd_start, .cmd_stop, .cmd_learn, .cmd_mask, .cmd_trial_id(cmd_id), .cmd_duration(cmd_dur),
    .cmd_lead, .cmd_phase2(cmd_ph2), .cmd_learn_interval(cmd_li), .st_busy, .st_done, .st_aborted(st_ab),
    .st_learn_mode(st_learn), .st_start_tb(st_stb), .st_end_tb(st_etb), .st_irq_done(st_irq),
    .tx_meas_hz(tx_hz), .rx_meas_hz(rx_hz),
    .pcfg, .pcfg_send, .pcfg_busy, .dp_reset, .speed_req, .snap_req, .clear_req, .snap_done, .clear_done,
    .cnt_rd_addr(cnt_addr), .cnt_rd_data(cnt_data), .cnt_rd_hit(cnt_hit),
    .link_up, .block_lock(link_up), .speed_act, .gen_active, .mod_present(2'b00), .mod_los(2'b00),
    .gen_underrun(gen_ur));

  tp_trial #(.NPORT(NP), .STOP_TIMEOUT(3000)) u_trial (
    .tb_clk(tb), .tb_rst, .tb_now, .cmd_start, .cmd_stop, .cmd_learn, .cmd_mask, .cmd_trial_id(cmd_id),
    .cmd_duration(cmd_dur), .cmd_lead, .cmd_phase2(cmd_ph2), .cmd_learn_interval(cmd_li),
    .prt_start, .prt_start_busy(prt_busy), .prt_stop, .prt_rxid, .trial_learn(tl), .trial_id(tid),
    .trial_start_tb(tstb), .trial_duration(tdur), .trial_phase2(tph2), .trial_learn_interval(tli),
    .prt_done, .prt_end_tb(prt_end), .st_busy, .st_done, .st_aborted(st_ab), .st_learn_mode(st_learn),
    .st_start_tb(st_stb), .st_end_tb(st_etb), .irq_done(st_irq));

  tp_freqmeter #(.TB_FREQ_HZ(TBF)) u_f1t (.tb_clk(tb), .tb_rst, .meas_clk(c1), .meas_hz(tx_hz[31:0]));
  tp_freqmeter #(.TB_FREQ_HZ(TBF)) u_f2t (.tb_clk(tb), .tb_rst, .meas_clk(c2), .meas_hz(tx_hz[63:32]));
  assign rx_hz = tx_hz;

  // ---- cổng giả: nhận cấu hình, generator giả, snapshot giả, shadow giả
  tp_pcfg_t pc_port [NP];
  logic [NP-1:0] pc_valid;
  logic g_start [NP], g_stop [NP], g_learn [NP]; logic [7:0] g_id [NP];
  logic [63:0] g_stb [NP], g_dur [NP], g_ph2 [NP]; logic [31:0] g_li [NP];
  logic g_busy [NP] = '{0, 0}; logic [63:0] g_end [NP] = '{0, 0};
  logic [63:0] now_p [NP];

  for (genvar k = 0; k < NP; k++) begin : g_port
    wire ck = (k == 0) ? c1 : c2;
    tp_cdc_bus #(.W($bits(tp_pcfg_t))) u_cfg (.src_clk(ax), .src_send(pcfg_send[k]), .src_data(pcfg[k]),
      .src_busy(pcfg_busy[k]), .dst_clk(ck), .dst_valid(pc_valid[k]), .dst_data(pc_port[k]));
    tp_cdc_gray #(.W(64)) u_now (.src_clk(tb), .src_cnt(tb_now), .dst_clk(ck), .dst_cnt(now_p[k]));
    tp_trial_port u_tp (
      .tb_clk(tb), .prt_start(prt_start[k]), .prt_start_busy(prt_busy[k]), .prt_stop(prt_stop[k]),
      .trial_learn_tb(tl), .trial_id_tb(tid), .trial_start_tb_tb(tstb), .trial_duration_tb(tdur),
      .trial_phase2_tb(tph2), .learn_interval_tb(tli), .prt_done(prt_done[k]), .prt_end_tb(prt_end[64*k +: 64]),
      .txk_clk(ck), .txk_rst(1'b0), .trial_start(g_start[k]), .trial_stop(g_stop[k]), .trial_learn(g_learn[k]),
      .trial_id(g_id[k]), .trial_start_tb(g_stb[k]), .trial_duration(g_dur[k]), .trial_phase2(g_ph2[k]),
      .learn_interval(g_li[k]), .gen_busy(g_busy[k]), .gen_end_tb(g_end[k]));
    always @(posedge ck) begin
      if (g_start[k]) g_busy[k] <= 1;
      else if (g_busy[k] && (g_stop[k] || now_p[k] >= g_stb[k] + g_dur[k])) begin g_busy[k] <= 0; g_end[k] <= now_p[k]; end
    end
    // snapshot/clear: axil → cổng → axil
    logic s_p, c_p, s_back, c_back;
    tp_cdc_pulse u_s (.src_clk(ax), .src_pulse(snap_req[k]), .dst_clk(ck), .dst_pulse(s_p));
    tp_cdc_pulse u_c (.src_clk(ax), .src_pulse(clear_req[k]), .dst_clk(ck), .dst_pulse(c_p));
    logic s_d1 = 0, s_d2 = 0, c_d1 = 0, c_d2 = 0;
    always @(posedge ck) begin s_d1 <= s_p; s_d2 <= s_d1; c_d1 <= c_p; c_d2 <= c_d1; end
    tp_cdc_pulse u_sb (.src_clk(ck), .src_pulse(s_d2), .dst_clk(ax), .dst_pulse(snap_done[k]));
    tp_cdc_pulse u_cb (.src_clk(ck), .src_pulse(c_d2), .dst_clk(ax), .dst_pulse(clear_done[k]));
    // shadow giả: giá trị = {k, offset} lặp
    assign cnt_data[64*k +: 64] = {16'hC0DE, 8'(k), 8'h00, 16'h0000, cnt_addr};
    assign cnt_hit[k] = (cnt_addr >= 16'h0200 && cnt_addr < 16'h0700);
  end

  // ---------------------------------------------------------------------------------------------------------------
  // BFM AXI-Lite
  // Lái ở sườn xuống, xét handshake ở sườn xuống trước sườn lên (tránh đua với logic sườn lên).
  task automatic axw(input logic [15:0] a, input logic [31:0] d, input logic [3:0] s = 4'hF);
    bit aw_done = 0, w_done = 0;
    @(negedge ax);
    awaddr = a; awvalid = 1; wdata = d; wstrb = s; wvalid = 1;
    while (!(aw_done && w_done)) begin
      bit aw_hs = awvalid && awready, w_hs = wvalid && wready;
      @(negedge ax);
      if (aw_hs) begin awvalid = 0; aw_done = 1; end
      if (w_hs)  begin wvalid = 0;  w_done = 1; end
    end
    while (!bvalid) @(negedge ax);
    @(negedge ax);
  endtask
  task automatic axr(input logic [15:0] a, output logic [31:0] d);
    bit hs = 0;
    @(negedge ax);
    araddr = a; arvalid = 1;
    while (!hs) begin
      hs = arvalid && arready;
      @(negedge ax);
    end
    arvalid = 0;
    while (!rvalid) @(negedge ax);
    d = rdata;
    @(negedge ax);
  endtask
  function automatic logic [31:0] rnd();
    return $urandom();
  endfunction

  localparam logic [15:0] P1 = 16'h1000, P2 = 16'h2000;

  task automatic wait_status(input logic [31:0] mask, input logic [31:0] val, input int maxc, output int took);
    logic [31:0] d;
    took = 0;
    do begin axr(G_TRIAL_STATUS, d); took++; end while ((d & mask) != val && took < maxc);
  endtask

  initial begin
    logic [31:0] d, d2;
    tp_gcfg_t gm; tp_pcfg_t pm;
    int bad, n, took;
    void'($urandom(7));
    repeat (5) @(posedge ax);
    ax_rst = 0; tb_rst = 0;
    repeat (20) @(posedge ax);

    // 1. hằng + reset
    axr(G_ID, d);           check(d == 32'h5450_5554, $sformatf("1 ID = %08h", d));
    axr(G_VERSION, d);      check(d == 32'h0001_0203, "1 VERSION");
    axr(G_BUILD_ID, d);     check(d == 1234, "1 BUILD_ID");
    axr(G_CAPS, d);         check(d == ((8 << 24) | (1 << 21) | (1 << 20) | (64 << 12) | (64 << 4) | 2), $sformatf("1 CAPS = %08h", d));
    axr(G_TB_FREQ_HZ, d);   check(d == TBF, "1 TB_FREQ_HZ");
    axr(G_VARIANT, d);      check(d == 1, "1 VARIANT");
    gm = tp_gcfg_reset(TBF, 8, 1234, 64'h10203, 1);
    pm = tp_pcfg_reset(TBF, 8, 1234, 64'h10203, 1);
    bad = 0;
    for (int a = 0; a < 16'h1000; a += 4) begin
      logic [31:0] e;
      if (tp_gcfg_read(gm, 16'(a), e)) begin axr(16'(a), d); if (d != e) bad++; end
      if (tp_pcfg_read(pm, 16'(a), e)) begin
        axr(P1 | 16'(a), d); if (d != e) bad++;
        axr(P2 | 16'(a), d); if (d != e) bad++;
      end
    end
    check(bad == 0, $sformatf("1 giá trị reset mọi thanh ghi RW khớp YAML (%0d sai)", bad));
    axr(G_TRIAL_LEAD, d); axr(G_LEARN_INTERVAL, d2);
    check(d == 157 && d2 == 156250, $sformatf("1 TRIAL_LEAD = %0d, LEARN_INTERVAL = %0d", d, d2));
    axr(P1 | P_IP_SIZE, d); axr(P1 | P_UDP_PORTS, d2);
    check(d == 64 && d2 == {16'd50001, 16'd50000}, "1 IP_SIZE = 64, UDP_PORTS = 50001/50000");

    // 2. quét ghi/đọc mọi offset (gồm offset không có) với dữ liệu và byte enable ngẫu nhiên
    bad = 0; n = 0;
    for (int a = 0; a < 16'h1000; a += 4) begin
      logic [31:0] v, e; logic [3:0] s;
      v = rnd(); s = 4'(rnd()) | 4'b0001;
      if (a == G_TRIAL_CTRL || a == G_IRQ_STATUS) continue;          // lệnh/W1C: kiểm riêng
      if (a == G_TRIAL_ID) v[7:0] = v[7:0] | 8'h01;
      if (a == G_TRIAL_LEAD) v = 32'd200;                            // giữ hợp lệ cho bước sau
      axw(16'(a), v, s);
      if (tp_gcfg_write(gm, 16'(a), v, s)) begin
        void'(tp_gcfg_read(gm, 16'(a), e)); axr(16'(a), d); n++;
        if (d != e) begin bad++; if (bad < 4) $display("  0x%04h: đọc %08h, kỳ vọng %08h", a, d, e); end
      end
    end
    for (int a = 0; a < 16'h1000; a += 4) begin
      logic [31:0] v, e; logic [3:0] s;
      v = rnd(); s = 4'(rnd()) | 4'b0001;
      if (a == P_PORT_STATUS || a == P_SNAP_CTRL) continue;
      if (a == P_IP_SIZE) v = (v % 1555) + 46;
      if (a == P_PORT_CTRL) v[3] = 1'b0;                              // không giữ DP_RESET
      axw(P2 | 16'(a), v, s);
      if (tp_pcfg_write(pm, 16'(a), v, s)) begin
        void'(tp_pcfg_read(pm, 16'(a), e)); axr(P2 | 16'(a), d); n++;
        if (d != e) begin bad++; if (bad < 4) $display("  p2+0x%04h: đọc %08h, kỳ vọng %08h", a, d, e); end
      end
    end
    check(bad == 0 && n >= 56, $sformatf("2 ghi/đọc %0d word RW đúng mặt nạ bit và byte enable (%0d sai)", n, bad));
    axr(16'h0FFC, d); axr(P1 | 16'h00F0, d2);
    check(d == 0 && d2 == 0, "2 offset không có đọc 0");
    repeat (50) @(posedge ax);
    check(pc_port[1] == pm, "2 cấu hình cổng 2 đã tới miền cổng (khớp bản axil)");

    // 3. quy tắc đặc biệt
    axw(G_TRIAL_ID, 32'd5); axw(G_TRIAL_ID, 32'd0); axr(G_TRIAL_ID, d);
    check(d == 5, "3 TRIAL_ID ghi 0 bị bỏ qua");
    axw(P1 | P_IP_SIZE, 32'd100); axw(P1 | P_IP_SIZE, 32'd45); axr(P1 | P_IP_SIZE, d); axr(P1 | P_PORT_STATUS, d2);
    check(d == 100 && d2[2], "3 IP_SIZE = 45 bị từ chối, CFG_ERR = 1");
    axw(P1 | P_IP_SIZE, 32'd1601); axr(P1 | P_IP_SIZE, d);
    check(d == 100, "3 IP_SIZE = 1601 bị từ chối");
    axw(P1 | P_PORT_STATUS, 32'h4); axr(P1 | P_PORT_STATUS, d2);
    check(!d2[2] && d2[0] && d2[1], $sformatf("3 CFG_ERR xóa bằng W1C; LINK_UP, BLOCK_LOCK = 1 (%08h)", d2));

    // 4. TB_NOW
    axr(G_TB_NOW_LO, d); axr(G_TB_NOW_HI, d2);
    begin
      logic [31:0] l2, h2;
      axr(G_TB_NOW_LO, l2); axr(G_TB_NOW_HI, h2);
      check({h2, l2} > {d2, d} && d2 == 0, $sformatf("4 TB_NOW tăng (%0d → %0d)", {d2, d}, {h2, l2}));
    end

    // 11. mode, tốc độ, tần số đo
    axr(P1 | P_PORT_SPEED_ACT, d); axr(P1 | P_LINE_RATE_MBPS, d2);
    check(d[1:0] == 1 && d2 == 10000, $sformatf("11 SPEED_ACT = 10G, LINE_RATE = %0d", d2));
    speed_act[1:0] = 2'd0;
    repeat (20) @(posedge ax);
    axr(P1 | P_PORT_SPEED_ACT, d); axr(P1 | P_LINE_RATE_MBPS, d2); axr(P1 | P_PORT_CLK_HZ, n);
    check(d[1:0] == 0 && d[31:16] == 2 && d2 == 1000 && n == 125_000_000,
          $sformatf("11 đổi sang 1G: SPEED_ACT = %08h, LINE_RATE = %0d, PORT_CLK_HZ = %0d", d, d2, n));
    speed_act[1:0] = 2'd1;
    repeat (200000) @(posedge ax);
    axr(P1 | P_TX_CLK_MEAS_HZ, d); axr(P2 | P_RX_CLK_MEAS_HZ, d2);
    check(d > 156_240_000 && d < 156_260_000 && d2 > 161_100_000 && d2 < 161_160_000,
          $sformatf("11 TX/RX_CLK_MEAS_HZ = %0d / %0d", d, d2));

    // 5. trial thường
    axw(P1 | P_PORT_CTRL, 32'h5);             // IPv4
    axw(P1 | P_IP_SIZE, 32'd64);
    axw(G_TRIAL_LEAD, 32'd200);
    axw(G_TRIAL_DURATION_LO, 32'd5000); axw(G_TRIAL_DURATION_HI, 32'd0);
    axw(G_IRQ_ENABLE, 32'h1); axw(G_IRQ_STATUS, 32'h7);
    axw(G_TRIAL_CTRL, 32'h301);
    wait_status(32'h1, 32'h1, 100, took);
    check(took < 100, $sformatf("5 BUSY thấy sau %0d lần đọc", took));
    axw(P1 | P_IP_SIZE, 32'd200); axr(P1 | P_IP_SIZE, d); axr(P1 | P_PORT_STATUS, d2);
    check(d == 64 && d2[2], "6 ghi cấu hình cổng khi đang chạy: bỏ qua, CFG_ERR");
    axw(P1 | P_SNAP_CTRL, 32'h2); axr(P1 | P_PORT_STATUS, d2);
    check(d2[2], "9 CLEAR khi đang chạy: bỏ qua, CFG_ERR");
    axw(P1 | P_PORT_STATUS, 32'h4);
    wait_status(32'h3, 32'h2, 2000, took);
    begin
      logic [31:0] sl, sh, el, eh;
      axr(G_TRIAL_START_TB_LO, sl); axr(G_TRIAL_START_TB_HI, sh); axr(G_TRIAL_END_TB_LO, el); axr(G_TRIAL_END_TB_HI, eh);
      check({eh, el} >= {sh, sl} + 5000 && {eh, el} <= {sh, sl} + 5010 && g_id[0] == 5,
            $sformatf("5 DONE: START_TB %0d, END_TB %0d, trial_id %0d", {sh, sl}, {eh, el}, g_id[0]));
    end
    repeat (5) @(posedge ax);
    axr(G_IRQ_STATUS, d);
    check(d[0] && irq, "5 IRQ trial done");
    axw(G_IRQ_STATUS, 32'h1); repeat (3) @(posedge ax);
    check(!irq, "5 IRQ xóa bằng W1C");

    // 7. REJECTED
    axw(G_TRIAL_CTRL, 32'h001);                // mask rỗng
    axr(G_TRIAL_STATUS, d); check(d[4], "7 START mask rỗng: REJECTED");
    axw(P2 | P_PORT_CTRL, 32'h6); axw(P2 | P_IP_SIZE, 32'd60);
    axw(G_TRIAL_CTRL, 32'h201);
    axr(G_TRIAL_STATUS, d); check(d[4], "7 START IPv6 với IP_SIZE < 64: REJECTED");
    axw(P2 | P_IP_SIZE, 32'd64); axw(G_TRIAL_LEAD, 32'd100);
    axw(G_TRIAL_CTRL, 32'h201);
    axr(G_TRIAL_STATUS, d); check(d[4], "7 START TRIAL_LEAD < 1 µs: REJECTED");
    axw(G_TRIAL_LEAD, 32'd200); axw(P2 | P_PORT_CTRL, 32'hE);
    axw(G_TRIAL_CTRL, 32'h201);
    axr(G_TRIAL_STATUS, d); check(d[4] && dp_reset[1], "7 START cổng đang DP_RESET: REJECTED");
    axw(P2 | P_PORT_CTRL, 32'h6);

    // 5b. learning trên cổng 2
    axw(G_TRIAL_CTRL, 32'h205);
    wait_status(32'h1B, 32'h0A, 2000, took);
    check(took < 2000 && g_learn[1] && g_id[1] == 0, "5 learning: DONE, LEARN_MODE, trial_id = 0");

    // 8. STOP
    axw(G_TRIAL_DURATION_HI, 32'd100);
    axw(G_TRIAL_CTRL, 32'h301);
    wait_status(32'h1, 32'h1, 100, took);
    repeat (100) @(posedge ax);
    axw(G_TRIAL_CTRL, 32'h002);
    wait_status(32'h7, 32'h6, 2000, took);
    check(took < 2000, $sformatf("8 STOP: DONE + ABORTED sau %0d lần đọc", took));

    // 9. snapshot
    axw(P1 | P_SNAP_CTRL, 32'h1);
    repeat (30) @(posedge ax);
    axr(P1 | P_SNAP_STATUS, d);
    axw(P1 | P_SNAP_CTRL, 32'h1);
    repeat (30) @(posedge ax);
    axr(P1 | P_SNAP_STATUS, d2);
    check(d[0] && d[31:16] == 1 && d2[31:16] == 2, $sformatf("9 SNAP_DONE, số lần snapshot %0d → %0d", d[31:16], d2[31:16]));
    axw(P1 | P_SNAP_CTRL, 32'h2); repeat (30) @(posedge ax); axr(P1 | P_SNAP_STATUS, d);
    check(d[1], "9 CLEAR_DONE");

    // 10. đọc bộ đếm qua shadow
    axr(P2 | P_TX_PKTS_LO, d); axr(P2 | P_TX_PKTS_HI, d2);
    check(d == 32'h0000_0200 && d2 == 32'hC0DE_0100, $sformatf("10 đọc bộ đếm p2 tx_pkts = %08h_%08h", d2, d));
    axr(P1 | 16'h06F8, d); axr(P1 | 16'h06FC, d2);
    check(d == 32'h0000_06F8 && d2 == 32'hC0DE_0000, "10 đọc HIST[63] p1");

    // 12. cổng mất clock: START bị từ chối sau timeout cấu hình
    c2_en = 0;
    axw(P2 | P_IP_SIZE, 32'd128);
    axw(G_TRIAL_CTRL, 32'h201);
    repeat (2100) @(posedge ax);
    axr(G_TRIAL_STATUS, d);
    check(d[4] && !d[0], $sformatf("12 cổng mất clock: START REJECTED sau timeout (%08h)", d));
    axw(P1 | P_IP_SIZE, 32'd70); axr(P1 | P_IP_SIZE, d);
    check(d == 70, "12 sau đó vẫn ghi được cấu hình (không kẹt khóa)");

    // 13. PORT_STATUS.GEN_UNDERRUN (ADR-017): dính, W1C, đặt ở cạnh lên, chỉ cổng có underrun
    axr(P1 | P_PORT_STATUS, d); axr(P2 | P_PORT_STATUS, d2);
    check(!d[8] && !d2[8], "13 GEN_UNDERRUN = 0 sau reset");
    gen_ur[1] = 1'b1; repeat (2) @(posedge ax); gen_ur[1] = 1'b0;   // xung ngắn từ miền khác vẫn được giữ
    repeat (8) @(posedge ax);
    axr(P1 | P_PORT_STATUS, d); axr(P2 | P_PORT_STATUS, d2);
    check(!d[8] && d2[8], $sformatf("13 GEN_UNDERRUN cổng 2 dính sau khi tín hiệu về 0 (p1 %08h, p2 %08h)", d, d2));
    axw(P2 | P_PORT_STATUS, 32'h4); axr(P2 | P_PORT_STATUS, d2);
    check(d2[8], "13 W1C bit 2 không xóa GEN_UNDERRUN");
    axw(P2 | P_PORT_STATUS, 32'h100, 4'h1); axr(P2 | P_PORT_STATUS, d2);
    check(d2[8], "13 W1C không có byte enable 1 không xóa GEN_UNDERRUN");
    axw(P2 | P_PORT_STATUS, 32'h100); axr(P2 | P_PORT_STATUS, d2);
    check(!d2[8], "13 GEN_UNDERRUN xóa bằng W1C");
    gen_ur[0] = 1'b1; repeat (8) @(posedge ax);
    axw(P1 | P_PORT_STATUS, 32'h100); axr(P1 | P_PORT_STATUS, d);
    check(!d[8], "13 W1C khi tín hiệu còn mức 1 (cùng lần thử): không đặt lại");
    gen_ur[0] = 1'b0; repeat (8) @(posedge ax); gen_ur[0] = 1'b1; repeat (8) @(posedge ax);
    axr(P1 | P_PORT_STATUS, d);
    check(d[8], "13 cạnh lên mới (lần thử sau) đặt lại GEN_UNDERRUN");

    if (fails == 0) $display("ALL PASS");
    else $fatal(1, "FAILED %0d", fails);
    $finish;
  end
  initial begin #20ms; $fatal(1, "timeout"); end
endmodule
