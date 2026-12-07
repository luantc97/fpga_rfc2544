// tb_mac_model.sv — Kiểm tp_mac_model (A4, hợp đồng C3). Chạy: hw/tb/mac_model/Makefile (DW = 8 và 32).
//
// Cấu trúc: nguồn AXIS mẫu → mô hình A (TX) → dây → mô hình B (RX) → bộ thu. Mô hình C nhận nguồn cố tình sai giao
// thức. Các bước (mỗi bước in PASS/FAIL, cuối cùng in "ALL PASS" hoặc thoát mã ≠ 0):
//  1. Toàn vẹn: mọi kích thước biên 60…1614, khung liền nhau; B nhận đúng từng byte, đúng thứ tự, tuser = 0.
//  2. Line rate: nguồn luôn sẵn sàng; số khung A nhận trong cửa sổ = cửa sổ × BPC / wire_bytes (lệch ≤ 1).
//  3. Trễ cố định: SOP nhận ở A tới SOP ra lõi ở B = TX_LAT + RX_LAT + 2 chu kỳ (không bật khe RX).
//  4. RX ngắt quãng + TX tready rớt giữa khung (mô hình D/E): dữ liệu vẫn đúng, có beat rỗng giữa khung.
//  5. Rác ngoài tkeep: thấy byte ≠ 0 ngoài tkeep ở B.
//  6. Lỗi FCS: FCS_ERR_N = 3 ở B2 → đúng khung thứ 3, 6, … có tuser.
//  7. Kiểm giao thức: nguồn sai (tvalid ngắt giữa khung, tkeep sai, khung ngắn) → proto_err tăng; rút tvalid ở SOP
//     chỉ tăng sop_withdraw.
//  8. Link xuống: khung bị bỏ; lên lại: chạy tiếp.
//  9. Đổi mode: dp_reset + speed_req = 1G → speed_act = 1G, link lên lại; line rate theo BPC 1G.
// 10. pma_loopback: khung TX quay về RX của chính mô hình.
// 11. rx_inject: khung testbench đưa thẳng vào RX ra đúng.

module tb_mac_model;
  import tp_mac_pkg::*;

  parameter int DW = 8;
  localparam int W = 8 * DW;
  localparam int TX_LAT = 3;
  localparam int RX_LAT = 5;
  localparam int BPC10 = (DW == 8) ? 8000 : 32000;   // 10G@156,25 (DW 8) / 40G@156,25 (DW 32), byte × 1000
  localparam int BPC1G = 800;

  logic clk = 0;
  always #3.2 clk = ~clk;
  logic rst = 1;

  int fails = 0;
  task automatic check(input bit ok, input string what);
    if (ok) $display("PASS  %s", what);
    else begin $display("FAIL  %s", what); fails++; end
  endtask

  // ------------------------------------------------------------------------------------------------------------
  // Nguồn AXIS mẫu (đúng giao thức C3): phát các khung trong src_q, idle ngẫu nhiên giữa khung nếu src_idle_pct > 0.
  // Khung mô tả bằng (độ dài, tag); byte i = fbyte(tag, i) (tránh mảng động lồng nhau, Verilator 5.020 chưa hỗ trợ tốt).
  typedef struct packed { logic [15:0] len; logic [31:0] tag; } frame_t;
  function automatic byte unsigned fbyte(input logic [31:0] tag, input int i);
    logic [31:0] x = tag * 32'h9E37_79B1 ^ (32'(i) * 32'h85EB_CA6B) ^ 32'h1B87_3593;
    x ^= x << 13; x ^= x >> 17; x ^= x << 5; x ^= x >> 11;
    return x[7:0];
  endfunction
  frame_t src_q[$];
  int     src_idle_pct = 0;
  logic [W-1:0]  s_tdata;  logic [DW-1:0] s_tkeep;  logic s_tlast, s_tvalid, s_tready;
  logic [W-1:0]  s_d;  logic [DW-1:0] s_k;  logic s_l;
  int            s_off;    frame_t s_cur;           bit s_busy = 0;
  logic [31:0]   s_rng = 32'hACE1;

  function automatic logic [31:0] xs(input logic [31:0] x);
    x ^= x << 13; x ^= x >> 17; x ^= x << 5; return x;
  endfunction

  task automatic load_beat();
    s_d = '0; s_k = '0;
    for (int i = 0; i < DW; i++)
      if (s_off + i < int'(s_cur.len)) begin s_d[8*i +: 8] = fbyte(s_cur.tag, s_off + i); s_k[i] = 1; end
    s_l = (s_off + DW >= int'(s_cur.len));
  endtask

  always @(posedge clk) begin
    if (rst) begin
      s_tvalid <= 0; s_busy = 0;
    end else begin
      if (s_tvalid && s_tready) begin
        if (s_tlast) begin s_busy = 0; end
        else begin s_off += DW; load_beat(); end
      end
      if (!s_busy) begin
        s_rng = xs(s_rng);
        if (src_q.size() > 0 && !(src_idle_pct > 0 && (s_rng % 100) < src_idle_pct)) begin
          s_cur = src_q.pop_front(); s_off = 0; s_busy = 1; load_beat();
        end
      end
      s_tvalid <= s_busy; s_tdata <= s_d; s_tkeep <= s_k; s_tlast <= s_l;
    end
  end

  // ------------------------------------------------------------------------------------------------------------
  // A (TX) → dây → B (RX)
  logic [W-1:0] a_wd; logic [DW-1:0] a_wk; logic a_wl, a_wv;
  logic [W-1:0] b_rd; logic [DW-1:0] b_rk; logic b_rl, b_rv, b_ru;
  logic [1:0]   a_speed_req = TP_SPEED_10G; logic a_dp_reset = 0;
  logic         a_link, b_link; logic [1:0] a_speed_act;
  int unsigned  a_txf, a_wiref, a_rxf, a_drop, a_perr, a_wd_cnt;
  int unsigned  b_txf, b_wiref, b_rxf, b_drop, b_perr, b_wd_cnt;
  logic [W-1:0] a_rd_unused; logic [DW-1:0] a_rk_unused; logic a_rl_unused, a_rv, a_ru_unused;
  logic         a_loop = 0;

  tp_mac_model #(.DW(DW), .BPC_X1000_10G(BPC10), .BPC_X1000_40G(BPC10), .BPC_X1000_1G(BPC1G),
                 .SPEEDS(3'b111), .SPEED_INIT(TP_SPEED_10G), .TX_LAT(TX_LAT), .RX_LAT(RX_LAT), .SEED(32'h11))
  u_a (.tx_clk(clk), .rx_clk(clk), .rst(rst),
       .tx_tdata(s_tdata), .tx_tkeep(s_tkeep), .tx_tlast(s_tlast), .tx_tvalid(s_tvalid), .tx_tready(s_tready),
       .rx_tdata(a_rd_unused), .rx_tkeep(a_rk_unused), .rx_tlast(a_rl_unused), .rx_tvalid(a_rv), .rx_tuser(a_ru_unused),
       .link_up(a_link), .block_lock(), .speed_act(a_speed_act), .speed_req(a_speed_req), .dp_reset(a_dp_reset),
       .stat_rx_pause(), .pma_loopback(a_loop),
       .wire_tx_tdata(a_wd), .wire_tx_tkeep(a_wk), .wire_tx_tlast(a_wl), .wire_tx_tvalid(a_wv),
       .wire_rx_tdata('0), .wire_rx_tkeep('0), .wire_rx_tlast(1'b0), .wire_rx_tvalid(1'b0), .wire_rx_tuser(1'b0),
       .tx_frames(a_txf), .tx_wire_frames(a_wiref), .rx_frames(a_rxf), .rx_dropped(a_drop), .proto_err(a_perr),
       .sop_withdraw(a_wd_cnt));

  tp_mac_model #(.DW(DW), .TX_LAT(TX_LAT), .RX_LAT(RX_LAT), .SEED(32'h22))
  u_b (.tx_clk(clk), .rx_clk(clk), .rst(rst),
       .tx_tdata('0), .tx_tkeep('0), .tx_tlast(1'b0), .tx_tvalid(1'b0), .tx_tready(),
       .rx_tdata(b_rd), .rx_tkeep(b_rk), .rx_tlast(b_rl), .rx_tvalid(b_rv), .rx_tuser(b_ru),
       .link_up(b_link), .block_lock(), .speed_act(), .speed_req(TP_SPEED_10G), .dp_reset(1'b0),
       .stat_rx_pause(), .pma_loopback(1'b0),
       .wire_tx_tdata(), .wire_tx_tkeep(), .wire_tx_tlast(), .wire_tx_tvalid(),
       .wire_rx_tdata(a_wd), .wire_rx_tkeep(a_wk), .wire_rx_tlast(a_wl), .wire_rx_tvalid(a_wv), .wire_rx_tuser(1'b0),
       .tx_frames(b_txf), .tx_wire_frames(b_wiref), .rx_frames(b_rxf), .rx_dropped(b_drop), .proto_err(b_perr),
       .sop_withdraw(b_wd_cnt));

  // B2: cùng dây, chèn lỗi FCS mỗi 3 khung, khe RX 30 %
  logic [W-1:0] c_rd; logic [DW-1:0] c_rk; logic c_rl, c_rv, c_ru;
  int unsigned  c_rxf;
  tp_mac_model #(.DW(DW), .TX_LAT(TX_LAT), .RX_LAT(RX_LAT), .FCS_ERR_N(3), .RX_GAP_PCT(30), .SEED(32'h33))
  u_b2 (.tx_clk(clk), .rx_clk(clk), .rst(rst),
       .tx_tdata('0), .tx_tkeep('0), .tx_tlast(1'b0), .tx_tvalid(1'b0), .tx_tready(),
       .rx_tdata(c_rd), .rx_tkeep(c_rk), .rx_tlast(c_rl), .rx_tvalid(c_rv), .rx_tuser(c_ru),
       .link_up(), .block_lock(), .speed_act(), .speed_req(TP_SPEED_10G), .dp_reset(1'b0),
       .stat_rx_pause(), .pma_loopback(1'b0),
       .wire_tx_tdata(), .wire_tx_tkeep(), .wire_tx_tlast(), .wire_tx_tvalid(),
       .wire_rx_tdata(a_wd), .wire_rx_tkeep(a_wk), .wire_rx_tlast(a_wl), .wire_rx_tvalid(a_wv), .wire_rx_tuser(1'b0),
       .tx_frames(), .tx_wire_frames(), .rx_frames(c_rxf), .rx_dropped(), .proto_err(), .sop_withdraw());

  // ------------------------------------------------------------------------------------------------------------
  // Bộ thu ở B và B2: ghép khung, so với hàng đợi kỳ vọng
  frame_t exp_b[$], exp_c[$];
  int acc_b = 0, acc_c = 0; bit mis_b = 0, mis_c = 0;
  int  b_ok = 0, b_bad = 0, c_ok = 0, c_bad = 0, c_err_ok = 0, c_err_bad = 0, c_frames = 0;
  int  b_garbage = 0, c_gaps_in_frame = 0;
  bit  c_in_frame = 0;
  bit  check_rx = 0;

  // So byte nhận được thứ n với khung kỳ vọng đầu hàng đợi.
  function automatic bit byte_ok(ref frame_t q[$], input int n, input byte unsigned v);
    if (q.size() == 0) return 0;
    return n < int'(q[0].len) && fbyte(q[0].tag, n) == v;
  endfunction

  always @(posedge clk) if (check_rx) begin
    if (b_rv) begin
      for (int i = 0; i < DW; i++) begin
        if (b_rk[i]) begin if (!byte_ok(exp_b, acc_b, b_rd[8*i +: 8])) mis_b = 1; acc_b++; end
        else if (b_rd[8*i +: 8] != 0) b_garbage++;
      end
      if (b_rl) begin
        if (exp_b.size() > 0 && !mis_b && acc_b == int'(exp_b[0].len) && !b_ru) b_ok++;
        else begin
          b_bad++;
          if (b_bad < 4) $display("  B: khung sai (len %0d, kỳ vọng %0d)", acc_b,
                                   exp_b.size() ? int'(exp_b[0].len) : -1);
        end
        if (exp_b.size() > 0) void'(exp_b.pop_front());
        acc_b = 0; mis_b = 0;
      end
    end
    if (c_rv) begin
      c_in_frame = !c_rl;
      for (int i = 0; i < DW; i++) if (c_rk[i]) begin if (!byte_ok(exp_c, acc_c, c_rd[8*i +: 8])) mis_c = 1; acc_c++; end
      if (c_rl) begin
        c_frames++;
        if (exp_c.size() > 0 && !mis_c && acc_c == int'(exp_c[0].len)) c_ok++; else c_bad++;
        if (c_ru == (c_frames % 3 == 0)) c_err_ok++; else c_err_bad++;
        if (exp_c.size() > 0) void'(exp_c.pop_front());
        acc_c = 0; mis_c = 0;
      end
    end else if (c_in_frame) c_gaps_in_frame++;
  end

  // ------------------------------------------------------------------------------------------------------------
  // Đo trễ: SOP nhận ở A → SOP ra ở B
  longint cyc = 0;
  always @(posedge clk) cyc <= cyc + 1;
  longint a_sop_t[$];
  bit a_in = 0, b_in = 0;
  int lat_min = 1 << 30, lat_max = 0;
  always @(posedge clk) if (!rst) begin
    if (s_tvalid && s_tready) begin
      if (!a_in) a_sop_t.push_back(cyc);
      a_in = !s_tlast;
    end
    if (b_rv) begin
      if (!b_in && a_sop_t.size() > 0) begin
        int l = int'(cyc - a_sop_t.pop_front());
        if (l < lat_min) lat_min = l;
        if (l > lat_max) lat_max = l;
      end
      b_in = !b_rl;
    end
  end

  // ------------------------------------------------------------------------------------------------------------
  // Mô hình D: nguồn cố tình sai giao thức
  logic [W-1:0] d_tdata = '0; logic [DW-1:0] d_tkeep = '0; logic d_tlast = 0, d_tvalid = 0, d_tready;
  int unsigned d_perr, d_wd;
  tp_mac_model #(.DW(DW), .SEED(32'h44))
  u_d (.tx_clk(clk), .rx_clk(clk), .rst(rst),
       .tx_tdata(d_tdata), .tx_tkeep(d_tkeep), .tx_tlast(d_tlast), .tx_tvalid(d_tvalid), .tx_tready(d_tready),
       .rx_tdata(), .rx_tkeep(), .rx_tlast(), .rx_tvalid(), .rx_tuser(),
       .link_up(), .block_lock(), .speed_act(), .speed_req(TP_SPEED_10G), .dp_reset(1'b0),
       .stat_rx_pause(), .pma_loopback(1'b0),
       .wire_tx_tdata(), .wire_tx_tkeep(), .wire_tx_tlast(), .wire_tx_tvalid(),
       .wire_rx_tdata('0), .wire_rx_tkeep('0), .wire_rx_tlast(1'b0), .wire_rx_tvalid(1'b0), .wire_rx_tuser(1'b0),
       .tx_frames(), .tx_wire_frames(), .rx_frames(), .rx_dropped(), .proto_err(d_perr), .sop_withdraw(d_wd));

  // Mô hình E: tready rớt ngẫu nhiên 25 % (cả trong khung) + nguồn có idle; nối loopback để kiểm dữ liệu
  logic [W-1:0] e_tdata; logic [DW-1:0] e_tkeep; logic e_tlast, e_tvalid, e_tready;
  logic [W-1:0] e_d; logic [DW-1:0] e_k; logic e_l;
  logic [W-1:0] e_rd; logic [DW-1:0] e_rk; logic e_rl, e_rv, e_ru;
  int unsigned  e_perr, e_rxf, e_txf;
  tp_mac_model #(.DW(DW), .TX_STALL_PCT(25), .RX_GAP_PCT(20), .SEED(32'h55))
  u_e (.tx_clk(clk), .rx_clk(clk), .rst(rst),
       .tx_tdata(e_tdata), .tx_tkeep(e_tkeep), .tx_tlast(e_tlast), .tx_tvalid(e_tvalid), .tx_tready(e_tready),
       .rx_tdata(e_rd), .rx_tkeep(e_rk), .rx_tlast(e_rl), .rx_tvalid(e_rv), .rx_tuser(e_ru),
       .link_up(), .block_lock(), .speed_act(), .speed_req(TP_SPEED_10G), .dp_reset(1'b0),
       .stat_rx_pause(), .pma_loopback(1'b1),
       .wire_tx_tdata(), .wire_tx_tkeep(), .wire_tx_tlast(), .wire_tx_tvalid(),
       .wire_rx_tdata('0), .wire_rx_tkeep('0), .wire_rx_tlast(1'b0), .wire_rx_tvalid(1'b0), .wire_rx_tuser(1'b0),
       .tx_frames(e_txf), .tx_wire_frames(), .rx_frames(e_rxf), .rx_dropped(), .proto_err(e_perr), .sop_withdraw());

  // Nguồn thứ hai cho E (đúng giao thức, chịu tready rớt giữa khung)
  frame_t e_q[$], e_exp[$];
  int e_off; frame_t e_cur; bit e_busy = 0;
  task automatic e_load();
    e_d = '0; e_k = '0;
    for (int i = 0; i < DW; i++)
      if (e_off + i < int'(e_cur.len)) begin e_d[8*i +: 8] = fbyte(e_cur.tag, e_off + i); e_k[i] = 1; end
    e_l = (e_off + DW >= int'(e_cur.len));
  endtask
  int e_stalls_in_frame = 0;
  always @(posedge clk) begin
    if (rst) begin e_tvalid <= 0; e_busy = 0; end
    else begin
      if (e_busy && !e_tready && e_off > 0) e_stalls_in_frame++;
      if (e_tvalid && e_tready) begin
        if (e_tlast) e_busy = 0; else begin e_off += DW; e_load(); end
      end
      if (!e_busy && e_q.size() > 0) begin e_cur = e_q.pop_front(); e_off = 0; e_busy = 1; e_load(); end
      e_tvalid <= e_busy; e_tdata <= e_d; e_tkeep <= e_k; e_tlast <= e_l;
    end
  end
  int e_acc = 0; bit e_mis = 0;
  int e_ok = 0, e_bad = 0;
  always @(posedge clk) if (!rst && e_rv) begin
    for (int i = 0; i < DW; i++) if (e_rk[i]) begin if (!byte_ok(e_exp, e_acc, e_rd[8*i +: 8])) e_mis = 1; e_acc++; end
    if (e_rl) begin
      if (e_exp.size() > 0 && !e_mis && e_acc == int'(e_exp[0].len) && !e_ru) e_ok++; else e_bad++;
      if (e_exp.size() > 0) void'(e_exp.pop_front());
      e_acc = 0; e_mis = 0;
    end
  end

  // ------------------------------------------------------------------------------------------------------------
  // FSM cho bước 7c: một khung 60 B đúng giao thức, rồi bật SOP mới và rút ngay khi thấy tready = 0.
  localparam int NB60 = (60 + DW - 1) / DW;
  localparam logic [DW-1:0] LASTK60 = DW'((65'(1) << (60 - (NB60 - 1) * DW)) - 1);
  bit d7_go = 0; int d7_state = 0; int d7_beat = 0;
  always @(posedge clk) begin
    case (d7_state)
      0: if (d7_go) begin
           d_tvalid <= 1; d_tkeep <= (NB60 == 1) ? LASTK60 : '1; d_tlast <= (NB60 == 1); d_tdata <= '0;
           d7_beat = 0; d7_state = 1;
         end
      1: if (d_tvalid && d_tready) begin
           if (d_tlast) begin
             d_tvalid <= 1; d_tlast <= 0; d_tkeep <= '1; d7_state = 2;   // SOP mới
           end else begin
             d7_beat++;
             d_tlast <= (d7_beat == NB60 - 1);
             d_tkeep <= (d7_beat == NB60 - 1) ? LASTK60 : '1;
           end
         end
      2: begin
           d_tvalid <= 0; d_tlast <= 0;
           d7_state = d_tready ? 3 : 4;   // 3: SOP đã handshake (không mong đợi), 4: đã rút trước handshake
         end
      3: begin $display("  7c: tready = 1 ngay sau khung, không thử được rút SOP"); d7_state = 4; end
      default: ;
    endcase
  end

  logic [31:0] f_rng = 32'h5EED;
  function automatic frame_t mk_frame(input int len, input int tag);
    frame_t f;
    f_rng = xs(f_rng);
    f.len = 16'(len); f.tag = f_rng ^ 32'(tag);
    return f;
  endfunction

  task automatic wait_cycles(input int n);
    repeat (n) @(posedge clk);
  endtask

  task automatic wait_idle(input int max_cycles);
    int n = 0;
    while ((src_q.size() > 0 || s_busy || exp_b.size() > 0 || exp_c.size() > 0) && n < max_cycles) begin
      @(posedge clk); n++;
    end
    wait_cycles(TX_LAT + RX_LAT + 40);
  endtask

  // Gửi khung qua nguồn mẫu và kỳ vọng ở B và B2
  task automatic send(input frame_t f);
    src_q.push_back(f); exp_b.push_back(f); exp_c.push_back(f);
  endtask

  int sizes[] = '{60, 61, 62, 63, 64, 65, 66, 67, 68, 71, 72, 73, 95, 96, 97, 100, 127, 128, 129, 1514, 1517, 1600, 1613, 1614};

  initial begin
    int tag = 0;
    int b_ok0, n0, nf, expf;
    longint w;
    $display("tb_mac_model DW=%0d", DW);
    wait_cycles(5);
    rst = 0;
    while (!a_link || !b_link) @(posedge clk);
    check_rx = 1;

    // 1. Toàn vẹn mọi kích thước, liền nhau
    foreach (sizes[i]) repeat (3) send(mk_frame(sizes[i], tag++));
    for (int i = 0; i < 300; i++) begin f_rng = xs(f_rng); send(mk_frame(60 + int'(f_rng % 1555), tag++)); end
    wait_idle(200000);
    check(b_bad == 0 && b_ok == 3 * sizes.size() + 300 && exp_b.size() == 0,
          $sformatf("1 toàn vẹn: %0d khung đúng, %0d sai ở B", b_ok, b_bad));
    check(a_perr == 0, $sformatf("1 nguồn mẫu không vi phạm giao thức (proto_err=%0d)", a_perr));

    // 3. Trễ cố định
    check(lat_min == lat_max && lat_min == TX_LAT + RX_LAT + 2,
          $sformatf("3 trễ SOP A→B cố định: min %0d max %0d (kỳ vọng %0d)", lat_min, lat_max, TX_LAT + RX_LAT + 2));

    // 5. Rác ngoài tkeep
    check(b_garbage > 0, $sformatf("5 có rác ngoài tkeep ở RX (%0d byte)", b_garbage));

    // 6. FCS + khe RX ở B2 (cùng luồng khung)
    check(c_bad == 0 && c_ok == b_ok, $sformatf("4 B2 khe RX 30 %%: %0d khung đúng, %0d sai", c_ok, c_bad));
    check(c_gaps_in_frame > 0, $sformatf("4 B2 có chu kỳ rỗng giữa khung (%0d)", c_gaps_in_frame));
    check(c_err_bad == 0 && c_err_ok == c_frames, $sformatf("6 FCS_ERR_N=3: %0d/%0d khung đúng cờ tuser", c_err_ok, c_frames));

    // 2. Line rate với mỗi kích thước (nguồn luôn đầy)
    foreach (sizes[k]) begin
      int len = sizes[k];
      check_rx = 0;
      for (int i = 0; i < 2000; i++) src_q.push_back(mk_frame(len, i));
      wait_cycles(300);
      n0 = a_txf;
      w = 4000;
      wait_cycles(int'(w));
      nf = a_txf - n0;
      // Giới hạn bởi dây (W / BPC chu kỳ mỗi khung) hoặc bởi số beat (một khung mỗi beat tối đa, R-01)
      if (longint'(tp_wire_bytes(len)) * 1000 >= longint'((len + DW - 1) / DW) * BPC10)
        expf = int'((w * BPC10) / (longint'(tp_wire_bytes(len)) * 1000));
      else
        expf = int'(w / ((len + DW - 1) / DW));
      check(nf >= expf - 1 && nf <= expf + 1,
            $sformatf("2 line rate len %0d: %0d khung/%0d chu kỳ (kỳ vọng %0d)", len, nf, w, expf));
      src_q.delete();
      while (s_busy) @(posedge clk);
      wait_cycles(100);
    end
    acc_b = 0; acc_c = 0; mis_b = 0; mis_c = 0; exp_b.delete(); exp_c.delete();

    // 8. Link xuống ở A: khung bị bỏ, không ra dây
    begin
      int wf0 = a_wiref, tf0 = a_txf;
      u_a.set_link(0);
      wait_cycles(2);
      for (int i = 0; i < 10; i++) src_q.push_back(mk_frame(100, i));
      while (src_q.size() > 0 || s_busy) @(posedge clk);
      wait_cycles(50);
      check(a_txf == tf0 + 10 && a_wiref == wf0, $sformatf("8 link xuống: nhận %0d, ra dây %0d",
            a_txf - tf0, a_wiref - wf0));
      u_a.set_link(1);
      wait_cycles(2);
      for (int i = 0; i < 10; i++) src_q.push_back(mk_frame(100, i));
      while (src_q.size() > 0 || s_busy) @(posedge clk);
      wait_cycles(50);
      check(a_wiref == wf0 + 10, $sformatf("8 link lên lại: ra dây %0d", a_wiref - wf0));
    end

    // 9. Đổi mode sang 1G
    begin
      int t = 0;
      a_dp_reset = 1; a_speed_req = TP_SPEED_1G;
      while (a_speed_act != TP_SPEED_1G && t < 1000) begin @(posedge clk); t++; end
      check(a_speed_act == TP_SPEED_1G && !a_link, $sformatf("9 speed_act = 1G sau %0d chu kỳ, link xuống", t));
      t = 0;
      while (!a_link && t < 1000) begin @(posedge clk); t++; end
      check(a_link, $sformatf("9 link lên lại sau %0d chu kỳ", t));
      a_dp_reset = 0;
      wait_cycles(5);
      for (int i = 0; i < 200; i++) src_q.push_back(mk_frame(60, i));
      wait_cycles(300);
      n0 = a_txf; w = 8000;
      wait_cycles(int'(w));
      nf = a_txf - n0;
      expf = int'((w * BPC1G) / (longint'(tp_wire_bytes(60)) * 1000));
      check(nf >= expf - 1 && nf <= expf + 1, $sformatf("9 line rate 1G len 60: %0d khung (kỳ vọng %0d)", nf, expf));
      src_q.delete();
      while (s_busy) @(posedge clk);
      a_dp_reset = 1; a_speed_req = TP_SPEED_10G;
      while (a_speed_act != TP_SPEED_10G) @(posedge clk);
      while (!a_link) @(posedge clk);
      a_dp_reset = 0;
      wait_cycles(10);
    end

    // 10. pma_loopback ở A
    begin
      int r0 = a_rxf;
      a_loop = 1;
      wait_cycles(5);
      for (int i = 0; i < 20; i++) src_q.push_back(mk_frame(64 + i, i));
      while (src_q.size() > 0 || s_busy) @(posedge clk);
      wait_cycles(50);
      check(a_rxf == r0 + 20, $sformatf("10 pma_loopback: %0d khung quay về RX của A", a_rxf - r0));
      a_loop = 0;
    end

    // 11. rx_inject ở B
    begin
      frame_t f;
      byte unsigned fb[];
      check_rx = 1;
      acc_b = 0; mis_b = 0; exp_b.delete();
      for (int i = 0; i < 20; i++) begin
        f = mk_frame(60 + 37 * i, i);
        exp_b.push_back(f);
        fb = new[int'(f.len)];
        foreach (fb[j]) fb[j] = fbyte(f.tag, j);
        void'(u_b.rx_inject(fb, 1'b0));
      end
      b_ok0 = b_ok;
      wait_cycles(1500);
      check(b_ok == b_ok0 + 20 && exp_b.size() == 0, $sformatf("11 rx_inject: %0d/20 khung đúng", b_ok - b_ok0));
      check_rx = 0;
    end

    // 4b. E: tready rớt giữa khung + RX ngắt quãng, loopback
    for (int i = 0; i < 200; i++) begin
      frame_t f; f_rng = xs(f_rng); f = mk_frame(60 + int'(f_rng % 1555), i);
      e_q.push_back(f); e_exp.push_back(f);
    end
    begin
      int t = 0;
      while ((e_q.size() > 0 || e_exp.size() > 0) && t < 400000) begin @(posedge clk); t++; end
    end
    check(e_ok == 200 && e_bad == 0 && e_perr == 0,
          $sformatf("4 tready rớt 25 %% + RX khe 20 %%: %0d đúng, %0d sai, proto_err %0d", e_ok, e_bad, e_perr));
    check(e_stalls_in_frame > 0, $sformatf("4 có tready = 0 giữa khung (%0d lần)", e_stalls_in_frame));

    // 7. Nguồn sai giao thức vào D
    begin
      int p0;
      // 7a tvalid ngắt giữa khung
      @(posedge clk); while (!d_tready) @(posedge clk);
      d_tvalid <= 1; d_tkeep <= '1; d_tlast <= 0; d_tdata <= '1;
      @(posedge clk); d_tvalid <= 0;
      @(posedge clk); @(posedge clk);
      p0 = d_perr;
      check(p0 >= 1, $sformatf("7 phát hiện tvalid ngắt giữa khung (proto_err=%0d)", p0));
      // kết thúc khung (ngắn) → lỗi độ dài
      d_tvalid <= 1; d_tlast <= 1; d_tkeep <= DW'(1);
      @(posedge clk); while (!d_tready) @(posedge clk);
      @(posedge clk); d_tvalid <= 0; d_tlast <= 0;
      wait_cycles(3);
      check(d_perr >= p0 + 1, $sformatf("7 phát hiện khung ngắn (proto_err=%0d)", d_perr));
      p0 = d_perr;
      // 7b tkeep không liên tục ở beat cuối, giữa khung không toàn 1
      wait_cycles(200);
      d_tvalid <= 1; d_tlast <= 0; d_tkeep <= {1'b0, {(DW-1){1'b1}}};
      @(posedge clk); while (!d_tready) @(posedge clk);
      d_tkeep <= DW'(5); d_tlast <= 1;
      @(posedge clk); while (!d_tready) @(posedge clk);
      @(posedge clk); d_tvalid <= 0; d_tlast <= 0;
      wait_cycles(3);
      check(d_perr >= p0 + 2, $sformatf("7 phát hiện tkeep sai (proto_err=%0d)", d_perr));
      p0 = d_perr;
      // 7c rút tvalid ở SOP trước handshake (FSM d7 bên dưới): sau một khung 60 B dây còn bận nên tready = 0
      wait_cycles(200);
      d7_go = 1;
      while (d7_state != 4) @(posedge clk);
      d7_go = 0;
      wait_cycles(3);
      check(d_wd >= 1 && d_perr == p0, $sformatf("7 rút tvalid ở SOP: sop_withdraw=%0d, proto_err không đổi (%0d)", d_wd, d_perr));
    end

    if (fails == 0) $display("ALL PASS (DW=%0d)", DW);
    else $display("FAILED %0d check(s) (DW=%0d)", fails, DW);
    if (fails != 0) $fatal(1, "tb_mac_model thất bại");
    $finish;
  end

  initial begin
    #50ms;
    $fatal(1, "timeout");
  end
endmodule
