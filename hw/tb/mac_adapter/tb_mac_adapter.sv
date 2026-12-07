// tb_mac_adapter.sv — Kiểm adapter MAC (A4): DW = 8 → tp_mac_pg292, DW = 32 → tp_mac_pg211.
// tp_mac_model đóng vai IP (phía ip_* của adapter), bật loopback qua chính chân ip_ctl_local_loopback của adapter.
//
//  nguồn C3 ─► adapter TX ─► mô hình (IP) ─loopback─► mô hình RX ─► adapter RX ─► bộ thu C3
//
// Các bước (in PASS/FAIL, cuối cùng "ALL PASS" hoặc mã thoát ≠ 0):
//  1. Toàn vẹn: khung 14…1614 B (quét 14…70, mọi biên, 400 khung ngẫu nhiên), IP rớt tready 20 %, RX ngắt quãng 20 %,
//     nguồn thỉnh thoảng rút tvalid ở SOP trước handshake. Khung < 60 B ra đúng 60 B, byte đệm = 0; khung khác giữ nguyên.
//  2. Phía IP: không vi phạm giao thức (proto_err = 0, nên không khung nào < 60 B) và không lần rút tvalid nào (Q-42).
//  3. Line rate: khung 64 B liền nhau, IP không rớt tready: số khung IP nhận = cửa sổ × BPC / 88 (lệch ≤ 1).
//  4. Tín hiệu bên cạnh: link_up, block_lock, speed_act; dp_reset → reset IP; PG292: mã mode 1G/10G hai chiều.
module tb_mac_adapter;
  import tp_mac_pkg::*;

  parameter int DW = 8;
  localparam int W = 8 * DW;
  localparam int BPC = (DW == 8) ? 8000 : 32000;

  logic clk = 0;
  always #3.2 clk = ~clk;
  logic rst = 1;

  int fails = 0;
  task automatic check(input bit ok, input string what);
    if (ok) $display("PASS  %s", what);
    else begin $display("FAIL  %s", what); fails++; end
  endtask

  typedef struct packed { logic [15:0] len; logic [31:0] tag; } frame_t;
  function automatic byte unsigned fbyte(input logic [31:0] tag, input int i);
    logic [31:0] x = tag * 32'h9E37_79B1 ^ (32'(i) * 32'h85EB_CA6B) ^ 32'h1B87_3593;
    x ^= x << 13; x ^= x >> 17; x ^= x << 5; x ^= x >> 11;
    return x[7:0];
  endfunction
  function automatic logic [31:0] xs(input logic [31:0] x);
    x ^= x << 13; x ^= x >> 17; x ^= x << 5; return x;
  endfunction

  // ---------------------------------------------------------------------------------------------- nguồn C3
  frame_t src_q[$];
  int     withdraw_pct = 0;
  int     n_withdraw = 0;
  logic [W-1:0] s_tdata = '0; logic [DW-1:0] s_tkeep = '0; logic s_tlast = 0, s_tvalid = 0, s_tready;
  logic [W-1:0] s_d; logic [DW-1:0] s_k; logic s_l;
  int s_off; frame_t s_cur; bit s_busy = 0; bit s_sop = 0;
  logic [31:0] s_rng = 32'hACE1;

  task automatic load_beat();
    s_d = '0; s_k = '0;
    for (int i = 0; i < DW; i++)
      if (s_off + i < int'(s_cur.len)) begin s_d[8*i +: 8] = fbyte(s_cur.tag, s_off + i); s_k[i] = 1; end
      else s_d[8*i +: 8] = 8'hA5;                        // rác ngoài tkeep (C3 cho phép)
    s_l = (s_off + DW >= int'(s_cur.len));
  endtask

  always @(posedge clk) begin
    if (rst) begin
      s_tvalid <= 0; s_busy = 0;
    end else begin
      bit hide = 0;
      if (s_tvalid && s_tready) begin
        s_sop = 0;
        if (s_tlast) s_busy = 0;
        else begin s_off += DW; load_beat(); end
      end
      if (!s_busy && src_q.size() > 0) begin
        s_cur = src_q.pop_front(); s_off = 0; s_busy = 1; s_sop = 1; load_beat();
      end
      // rút tvalid ở SOP khi beat đang treo chưa handshake (generator làm vậy khi trial dừng)
      s_rng = xs(s_rng);
      if (s_busy && s_sop && s_tvalid && !s_tready && (s_rng % 100) < withdraw_pct) begin hide = 1; n_withdraw++; end
      s_tvalid <= s_busy && !hide; s_tdata <= s_d; s_tkeep <= s_k; s_tlast <= s_l;
    end
  end

  // ---------------------------------------------------------------------------------------------- DUT + IP
  logic [W-1:0] i_td; logic [DW-1:0] i_tk; logic i_tl, i_tv, i_tu, i_tr;
  logic [W-1:0] i_rd; logic [DW-1:0] i_rk; logic i_rl, i_rv, i_ru;
  logic [W-1:0] c_rd; logic [DW-1:0] c_rk; logic c_rl, c_rv, c_ru;
  logic link_up, block_lock, stat_pause; logic [1:0] speed_act;
  logic [1:0] speed_req = (DW == 8) ? TP_SPEED_10G : TP_SPEED_40G;
  logic dp_reset = 0, loop = 1;
  logic ip_txr, ip_rxr, ip_loop;
  logic m_link, m_lock; logic [1:0] m_speed;
  logic txk, rxk, padded;
  int unsigned m_txf, m_wiref, m_rxf, m_drop, m_perr, m_wd;
  logic [1:0] ip_speed_req;
  logic [1:0] ip_core_speed;
  int n_padded = 0;
  always @(posedge clk) if (padded) n_padded++;

  int tx_stall_pct = 20;   // chỉ đặt lúc khởi động mô hình (tham số) — xem hai mô hình dưới
  // Mô hình IP: 20 % rớt tready, 20 % khe RX. Mô hình thứ hai (không rớt/không khe) dùng cho bước line rate: tb chọn
  // mô hình nào nối vào adapter bằng sel_fast.
  bit sel_fast = 0;
  logic a_tr, b_tr;
  logic [W-1:0] a_rd, b_rd; logic [DW-1:0] a_rk, b_rk; logic a_rl, a_rv, a_ru, b_rl, b_rv, b_ru;
  logic a_link, a_lock, b_link, b_lock; logic [1:0] a_speed, b_speed;
  int unsigned a_txf, a_perr, a_wd, a_rxf, b_txf, b_perr, b_wd;

  tp_mac_model #(.DW(DW), .BPC_X1000_10G(BPC), .BPC_X1000_40G(BPC), .SPEEDS(DW == 8 ? 3'b011 : 3'b100),
                 .SPEED_INIT(DW == 8 ? TP_SPEED_10G : TP_SPEED_40G), .TX_STALL_PCT(20), .RX_GAP_PCT(20),
                 .SEED(32'h51))
  u_ip (.tx_clk(clk), .rx_clk(clk), .rst(rst),
        .tx_tdata(i_td), .tx_tkeep(i_tk), .tx_tlast(i_tl), .tx_tvalid(i_tv && !sel_fast), .tx_tready(a_tr),
        .rx_tdata(a_rd), .rx_tkeep(a_rk), .rx_tlast(a_rl), .rx_tvalid(a_rv), .rx_tuser(a_ru),
        .link_up(a_link), .block_lock(a_lock), .speed_act(a_speed), .speed_req(speed_req),
        .dp_reset(ip_txr), .stat_rx_pause(), .pma_loopback(ip_loop),
        .wire_tx_tdata(), .wire_tx_tkeep(), .wire_tx_tlast(), .wire_tx_tvalid(),
        .wire_rx_tdata('0), .wire_rx_tkeep('0), .wire_rx_tlast(1'b0), .wire_rx_tvalid(1'b0), .wire_rx_tuser(1'b0),
        .tx_frames(a_txf), .tx_wire_frames(), .rx_frames(a_rxf), .rx_dropped(), .proto_err(a_perr),
        .sop_withdraw(a_wd));

  tp_mac_model #(.DW(DW), .BPC_X1000_10G(BPC), .BPC_X1000_40G(BPC), .SPEEDS(DW == 8 ? 3'b011 : 3'b100),
                 .SPEED_INIT(DW == 8 ? TP_SPEED_10G : TP_SPEED_40G), .SEED(32'h52))
  u_fast (.tx_clk(clk), .rx_clk(clk), .rst(rst),
        .tx_tdata(i_td), .tx_tkeep(i_tk), .tx_tlast(i_tl), .tx_tvalid(i_tv && sel_fast), .tx_tready(b_tr),
        .rx_tdata(b_rd), .rx_tkeep(b_rk), .rx_tlast(b_rl), .rx_tvalid(b_rv), .rx_tuser(b_ru),
        .link_up(b_link), .block_lock(b_lock), .speed_act(b_speed), .speed_req(speed_req),
        .dp_reset(ip_txr), .stat_rx_pause(), .pma_loopback(ip_loop),
        .wire_tx_tdata(), .wire_tx_tkeep(), .wire_tx_tlast(), .wire_tx_tvalid(),
        .wire_rx_tdata('0), .wire_rx_tkeep('0), .wire_rx_tlast(1'b0), .wire_rx_tvalid(1'b0), .wire_rx_tuser(1'b0),
        .tx_frames(b_txf), .tx_wire_frames(), .rx_frames(), .rx_dropped(), .proto_err(b_perr),
        .sop_withdraw(b_wd));

  assign i_tr    = sel_fast ? b_tr   : a_tr;
  assign i_rd    = sel_fast ? b_rd   : a_rd;
  assign i_rk    = sel_fast ? b_rk   : a_rk;
  assign i_rl    = sel_fast ? b_rl   : a_rl;
  assign i_rv    = sel_fast ? b_rv   : a_rv;
  assign i_ru    = sel_fast ? b_ru   : a_ru;
  assign m_link  = sel_fast ? b_link : a_link;
  assign m_lock  = sel_fast ? b_lock : a_lock;
  assign m_speed = sel_fast ? b_speed : a_speed;
  // mô hình dùng mã C3; PG292 dùng mã 01 = 1G, 10 = 10G
  assign ip_core_speed = (m_speed == TP_SPEED_1G) ? 2'b01 : 2'b10;

  generate if (DW == 8) begin : g_pg292
    tp_mac_pg292 #(.DW(DW)) dut (
      .tx_clk(clk), .rx_clk(clk), .rst_async(rst),
      .txk_clk(txk), .tx_tdata(s_tdata), .tx_tkeep(s_tkeep), .tx_tlast(s_tlast), .tx_tvalid(s_tvalid),
      .tx_tready(s_tready), .rxk_clk(rxk), .rx_tdata(c_rd), .rx_tkeep(c_rk), .rx_tlast(c_rl), .rx_tvalid(c_rv),
      .rx_tuser(c_ru), .link_up, .block_lock, .speed_act, .speed_req, .dp_reset, .stat_rx_pause(stat_pause),
      .pma_loopback(loop),
      .ip_tx_axis_tdata(i_td), .ip_tx_axis_tkeep(i_tk), .ip_tx_axis_tlast(i_tl), .ip_tx_axis_tvalid(i_tv),
      .ip_tx_axis_tuser(i_tu), .ip_tx_axis_tready(i_tr),
      .ip_rx_axis_tdata(i_rd), .ip_rx_axis_tkeep(i_rk), .ip_rx_axis_tlast(i_rl), .ip_rx_axis_tvalid(i_rv),
      .ip_rx_axis_tuser(i_ru), .ip_stat_rx_status(m_link), .ip_stat_rx_block_lock(m_lock),
      .ip_core_speed(ip_core_speed), .ip_core_speed_req(ip_speed_req),
      .ip_tx_reset(ip_txr), .ip_rx_reset(ip_rxr), .ip_ctl_local_loopback(ip_loop), .tx_padded(padded));
  end else begin : g_pg211
    tp_mac_pg211 #(.DW(DW)) dut (
      .tx_clk(clk), .rx_clk(clk), .rst_async(rst),
      .txk_clk(txk), .tx_tdata(s_tdata), .tx_tkeep(s_tkeep), .tx_tlast(s_tlast), .tx_tvalid(s_tvalid),
      .tx_tready(s_tready), .rxk_clk(rxk), .rx_tdata(c_rd), .rx_tkeep(c_rk), .rx_tlast(c_rl), .rx_tvalid(c_rv),
      .rx_tuser(c_ru), .link_up, .block_lock, .speed_act, .speed_req, .dp_reset, .stat_rx_pause(stat_pause),
      .pma_loopback(loop),
      .ip_tx_axis_tdata(i_td), .ip_tx_axis_tkeep(i_tk), .ip_tx_axis_tlast(i_tl), .ip_tx_axis_tvalid(i_tv),
      .ip_tx_axis_tuser(i_tu), .ip_tx_axis_tready(i_tr),
      .ip_rx_axis_tdata(i_rd), .ip_rx_axis_tkeep(i_rk), .ip_rx_axis_tlast(i_rl), .ip_rx_axis_tvalid(i_rv),
      .ip_rx_axis_tuser(i_ru), .ip_stat_rx_status(m_link), .ip_stat_rx_aligned(m_lock),
      .ip_tx_reset(ip_txr), .ip_rx_reset(ip_rxr), .ip_ctl_local_loopback(ip_loop), .tx_padded(padded));
    assign ip_speed_req = 2'b00;
  end endgenerate

  // ---------------------------------------------------------------------------------------------- bộ thu C3
  frame_t exp_q[$];
  int acc = 0; bit mis = 0; int rx_ok = 0, rx_bad = 0, tuser_seen = 0, tu_ip = 0;
  always @(posedge clk) if (!rst) begin
    if (i_tv && i_tr && i_tu) tu_ip++;
    if (c_rv) begin
      for (int i = 0; i < DW; i++) if (c_rk[i]) begin
        if (exp_q.size() == 0) mis = 1;
        else begin
          automatic int L = int'(exp_q[0].len);
          automatic byte unsigned e = (acc < L) ? fbyte(exp_q[0].tag, acc) : 8'h00;
          if (c_rd[8*i +: 8] != e) mis = 1;
        end
        acc++;
      end
      if (c_rl) begin
        automatic int L = exp_q.size() ? int'(exp_q[0].len) : -1;
        automatic int want = (L < TP_FRAME_MIN) ? TP_FRAME_MIN : L;
        if (c_ru) tuser_seen++;
        if (!mis && acc == want && !c_ru) rx_ok++;
        else begin
          rx_bad++;
          if (rx_bad < 5) $display("  khung sai: nhận %0d B, kỳ vọng %0d B (gốc %0d), lệch byte %0d", acc, want, L, mis);
        end
        if (exp_q.size()) void'(exp_q.pop_front());
        acc = 0; mis = 0;
      end
    end
  end

  int link_down_cyc = 0;      // số chu kỳ link_up = 0 (chỉ process này ghi)
  always @(posedge clk) if (!link_up) link_down_cyc <= link_down_cyc + 1;

  task automatic send(input int len);
    frame_t f;
    s_rng = xs(s_rng);
    f.len = 16'(len); f.tag = s_rng;
    src_q.push_back(f); exp_q.push_back(f);
  endtask

  task automatic wait_idle(input int max_cyc);
    int n = 0;
    while ((src_q.size() > 0 || s_busy || exp_q.size() > 0) && n < max_cyc) begin @(posedge clk); n++; end
    repeat (200) @(posedge clk);
  endtask

  // ---------------------------------------------------------------------------------------------- kịch bản
  initial begin
    int sizes[$] = '{60, 61, 63, 64, 65, 72, 127, 128, 129, 255, 256, 511, 512, 1023, 1024, 1500, 1513, 1514, 1518,
                     1600, 1613, 1614};
    int n_short = 0, win0, win1, n0;
    real expf;
    repeat (20) @(posedge clk);
    rst = 0;
    repeat (200) @(posedge clk);
    check(link_up && block_lock && stat_pause == 0, "link_up, block_lock sau reset, stat_rx_pause = 0");
    check(speed_act == ((DW == 8) ? TP_SPEED_10G : TP_SPEED_40G), $sformatf("speed_act = %0d", speed_act));

    // 1 + 2: toàn vẹn với khung ngắn, tready rớt, RX ngắt quãng, rút tvalid ở SOP
    withdraw_pct = 30;
    for (int l = 14; l <= 70; l++) begin send(l); if (l < TP_FRAME_MIN) n_short++; end
    foreach (sizes[i]) send(sizes[i]);
    for (int i = 0; i < 400; i++) begin
      automatic int l;
      s_rng = xs(s_rng);
      l = (s_rng[3:0] < 4) ? 14 + int'(s_rng[31:8] % 46) : 60 + int'(s_rng[31:8] % 1555);
      if (l < TP_FRAME_MIN) n_short++;
      send(l);
    end
    wait_idle(400000);
    check(rx_bad == 0 && rx_ok == 57 + sizes.size() + 400 && exp_q.size() == 0,
          $sformatf("toàn vẹn qua adapter + IP: %0d khung đúng, %0d sai", rx_ok, rx_bad));
    check(n_padded == n_short, $sformatf("khung ngắn được đệm lên 60 B: %0d / %0d", n_padded, n_short));
    check(a_perr == 0 && tu_ip == 0, $sformatf("phía IP không vi phạm giao thức (proto_err %0d, tuser %0d)", a_perr,
          tu_ip));
    check(a_wd == 0 && n_withdraw > 0, $sformatf("IP không thấy tvalid rút lại (nguồn rút %0d lần, IP thấy %0d)",
          n_withdraw, a_wd));

    // 3: line rate với IP không rớt tready
    withdraw_pct = 0;
    sel_fast = 1;
    repeat (50) @(posedge clk);
    for (int i = 0; i < 3000; i++) send(64);
    repeat (300) @(posedge clk);
    win0 = int'(b_txf);
    repeat (4000) @(posedge clk);
    win1 = int'(b_txf);
    expf = 4000.0 * (BPC / 1000.0) / real'(tp_wire_bytes(64));   // 64 B + FCS + 20 = 88 B dây
    if (DW == 32 && expf > 2000.0) expf = 2000.0;      // một khung 64 B = 2 beat
    check((win1 - win0) >= $rtoi(expf) - 1 && real'(win1 - win0) <= expf + 1.0,
          $sformatf("line rate khung 64 B: %0d khung / 4000 chu kỳ, kỳ vọng %.1f", win1 - win0, expf));
    wait_idle(400000);
    check(b_perr == 0 && b_wd == 0 && rx_bad == 0, "line rate: không lỗi, dữ liệu đúng");

    // 4: dp_reset → reset IP (link xuống rồi lên)
    dp_reset = 1;
    repeat (20) @(posedge clk);
    check(ip_txr && ip_rxr, "dp_reset → ip_tx_reset / ip_rx_reset");
    if (DW == 8) begin
      speed_req = TP_SPEED_1G;
      @(posedge clk);
      check(ip_speed_req == 2'b01, "PG292: speed_req 1G → mã 01");
      n0 = link_down_cyc;
      repeat (200) @(posedge clk);
      check(link_down_cyc > n0, "PG292: link xuống khi IP đổi mode");
    end
    dp_reset = 0;
    repeat (400) @(posedge clk);
    if (DW == 8) begin
      check(link_up && speed_act == TP_SPEED_1G && block_lock, "PG292: sau đổi mode speed_act = 1G, block_lock theo stat_rx_status");
      for (int l = 40; l < 80; l++) send(l);
      wait_idle(100000);
      check(rx_bad == 0 && exp_q.size() == 0, "PG292 ở 1G: khung vẫn đúng");
    end else begin
      check(link_up && speed_act == TP_SPEED_40G, "PG211: link lên lại, speed_act = 40G");
    end

    if (fails == 0) $display("ALL PASS (DW = %0d)", DW);
    else begin $display("CÓ %0d FAIL (DW = %0d)", fails, DW); $fatal(1); end
    $finish;
  end

  initial begin #50ms; $display("FAIL  quá thời gian"); $fatal(1); end
endmodule
