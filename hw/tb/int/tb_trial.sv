// tb_trial.sv — Kiểm tp_timebase, tp_cdc_*, tp_freqmeter, tp_trial + tp_trial_port (A4) bằng generator giả.
// Clock: tb_clk 156,25 MHz; cổng 1 txk 156,25 MHz lệch pha; cổng 2 txk 125 MHz (như 1G, Q-02 chưa rõ) hoặc tắt.
// Generator giả: nhận trial_start, chờ tb_now (đã qua CDC) ≥ start_tb, "phát" tới start_tb + duration hoặc STOP rồi
// hạ gen_busy, gen_end_tb = tb_now lúc dừng.
// Kiểm: (1) timebase qua CDC đơn điệu, lệch ≤ 4 tick; (2) freqmeter đúng ±1 kHz, 0 khi mất clock; (3) trial_start tới
// trước start_tb ≥ 100 chu kỳ txk với TRIAL_LEAD = 157; (4) BUSY/DONE/START_TB/END_TB đúng, END_TB = lớn nhất hai cổng;
// (5) learning: trial_id = 0, LEARN_MODE; (6) STOP: ABORTED, các cổng dừng; (7) cổng mất clock: STOP kết thúc sau
// timeout; (8) trial_id gửi tới mọi cổng ở trial thường.
module tb_trial;
  localparam longint TBF = 156_250_000;
  logic tb_clk = 0, t1 = 0, t2 = 0;
  bit   t2_en = 1;
  always #3.2 tb_clk = ~tb_clk;
  initial begin #1.1; forever #3.2 t1 = ~t1; end
  always #4.0 if (t2_en) t2 = ~t2;

  logic tb_rst = 1, x1_rst = 1, x2_rst = 1;
  logic [63:0] tb_now;
  tp_timebase u_tb (.tb_clk, .tb_rst, .tb_now);

  int fails = 0;
  task automatic check(input bit ok, input string what);
    if (ok) $display("PASS  %s", what); else begin $display("FAIL  %s", what); fails++; end
  endtask

  // ---- CDC timebase sang txk của hai cổng
  logic [63:0] now1, now2;
  tp_cdc_gray #(.W(64)) u_g1 (.src_clk(tb_clk), .src_cnt(tb_now), .dst_clk(t1), .dst_cnt(now1));
  tp_cdc_gray #(.W(64)) u_g2 (.src_clk(tb_clk), .src_cnt(tb_now), .dst_clk(t2), .dst_cnt(now2));
  longint lag_max = 0; int mono_err = 0;
  logic [63:0] now1_q = 0;
  always @(posedge t1) begin
    if (!tb_rst && now1 != 0) begin
      longint lag = longint'(tb_now) - longint'(now1);
      if (lag > lag_max) lag_max = lag;
      if (now1 < now1_q) mono_err++;
    end
    now1_q <= now1;
  end

  // ---- freqmeter
  logic [31:0] f1, f2;
  tp_freqmeter #(.TB_FREQ_HZ(TBF)) u_f1 (.tb_clk, .tb_rst, .meas_clk(t1), .meas_hz(f1));
  tp_freqmeter #(.TB_FREQ_HZ(TBF)) u_f2 (.tb_clk, .tb_rst, .meas_clk(t2), .meas_hz(f2));

  // ---- trial
  logic cmd_start = 0, cmd_stop = 0, cmd_learn = 0;
  logic [1:0] cmd_mask = 0;
  logic [7:0] cmd_id = 0;
  logic [63:0] cmd_dur = 0, cmd_ph2 = 0;
  logic [31:0] cmd_lead = 157, cmd_li = 0;
  logic [1:0] prt_start, prt_start_busy, prt_stop, prt_done;
  logic prt_rxid;
  logic tl; logic [7:0] tid; logic [63:0] tstb, tdur, tph2; logic [31:0] tli;
  logic [127:0] prt_end_tb;
  logic st_busy, st_done, st_aborted, st_learn, irq_done;
  logic [63:0] st_start_tb, st_end_tb;

  tp_trial #(.NPORT(2), .STOP_TIMEOUT(5000)) u_trial (
    .tb_clk, .tb_rst, .tb_now,
    .cmd_start, .cmd_stop, .cmd_learn, .cmd_mask, .cmd_trial_id(cmd_id), .cmd_duration(cmd_dur), .cmd_lead,
    .cmd_phase2(cmd_ph2), .cmd_learn_interval(cmd_li),
    .prt_start, .prt_start_busy, .prt_stop, .prt_rxid, .trial_learn(tl), .trial_id(tid), .trial_start_tb(tstb),
    .trial_duration(tdur), .trial_phase2(tph2), .trial_learn_interval(tli), .prt_done, .prt_end_tb,
    .st_busy, .st_done, .st_aborted, .st_learn_mode(st_learn), .st_start_tb, .st_end_tb, .irq_done);

  // Generator giả mỗi cổng
  logic        g_start [2], g_stop [2], g_learn [2];
  logic [7:0]  g_id [2];
  logic [63:0] g_stb [2], g_dur [2], g_ph2 [2];
  logic [31:0] g_li [2];
  logic        g_busy [2] = '{0, 0};
  logic [63:0] g_end [2] = '{0, 0};
  longint      g_lead_cyc [2] = '{0, 0};   // chu kỳ txk từ trial_start tới start_tb
  int          g_starts [2] = '{0, 0};

  tp_trial_port u_p1 (
    .tb_clk, .prt_start(prt_start[0]), .prt_start_busy(prt_start_busy[0]), .prt_stop(prt_stop[0]),
    .trial_learn_tb(tl), .trial_id_tb(tid), .trial_start_tb_tb(tstb), .trial_duration_tb(tdur),
    .trial_phase2_tb(tph2), .learn_interval_tb(tli), .prt_done(prt_done[0]), .prt_end_tb(prt_end_tb[63:0]),
    .txk_clk(t1), .txk_rst(x1_rst), .trial_start(g_start[0]), .trial_stop(g_stop[0]), .trial_learn(g_learn[0]),
    .trial_id(g_id[0]), .trial_start_tb(g_stb[0]), .trial_duration(g_dur[0]), .trial_phase2(g_ph2[0]),
    .learn_interval(g_li[0]), .gen_busy(g_busy[0]), .gen_end_tb(g_end[0]));
  tp_trial_port u_p2 (
    .tb_clk, .prt_start(prt_start[1]), .prt_start_busy(prt_start_busy[1]), .prt_stop(prt_stop[1]),
    .trial_learn_tb(tl), .trial_id_tb(tid), .trial_start_tb_tb(tstb), .trial_duration_tb(tdur),
    .trial_phase2_tb(tph2), .learn_interval_tb(tli), .prt_done(prt_done[1]), .prt_end_tb(prt_end_tb[127:64]),
    .txk_clk(t2), .txk_rst(x2_rst), .trial_start(g_start[1]), .trial_stop(g_stop[1]), .trial_learn(g_learn[1]),
    .trial_id(g_id[1]), .trial_start_tb(g_stb[1]), .trial_duration(g_dur[1]), .trial_phase2(g_ph2[1]),
    .learn_interval(g_li[1]), .gen_busy(g_busy[1]), .gen_end_tb(g_end[1]));

  // Hành vi generator giả (cổng k, clock ck, timebase nowk)
  bit g_cnt [2] = '{0, 0};
  longint g_c [2] = '{0, 0};
  always @(posedge t1) fake_gen(0, now1);
  always @(posedge t2) fake_gen(1, now2);
  task automatic fake_gen(input int k, input logic [63:0] nowk);
    if (g_start[k]) begin
      g_busy[k] <= 1; g_cnt[k] = 1; g_c[k] = 0; g_starts[k]++;
      g_lead_cyc[k] = 0;
    end else if (g_busy[k]) begin
      if (nowk < g_stb[k]) g_lead_cyc[k]++;
      if (g_stop[k] || (nowk >= g_stb[k] + g_dur[k])) begin
        g_busy[k] <= 0; g_end[k] <= nowk;
      end
    end
  endtask

  int rxid_cnt = 0;
  always @(posedge tb_clk) if (prt_rxid) rxid_cnt++;

  task automatic start(input bit learn, input logic [1:0] mask, input logic [7:0] id, input longint dur);
    @(posedge tb_clk);
    cmd_learn <= learn; cmd_mask <= mask; cmd_id <= id; cmd_dur <= dur; cmd_start <= 1;
    @(posedge tb_clk); cmd_start <= 0;
  endtask
  task automatic wait_done(input int maxc, output int took);
    took = 0;
    while (!st_done && took < maxc) begin @(posedge tb_clk); took++; end
  endtask

  initial begin
    int took;
    longint e1, e2;
    repeat (10) @(posedge tb_clk);
    tb_rst = 0; x1_rst = 0; x2_rst = 0;
    repeat (200000) @(posedge tb_clk);    // > 1 cửa sổ freqmeter (1 ms = 156 250 tick)

    check(mono_err == 0 && lag_max <= 4, $sformatf("1 timebase sang txk: đơn điệu, lệch tối đa %0d tick", lag_max));
    check(f1 >= 156_249_000 && f1 <= 156_251_000, $sformatf("2 freqmeter cổng 1: %0d Hz", f1));
    check(f2 >= 124_999_000 && f2 <= 125_001_000, $sformatf("2 freqmeter cổng 2: %0d Hz", f2));

    // Trial thường, hai cổng
    start(0, 2'b11, 8'd7, 1000);
    @(posedge tb_clk);
    check(st_busy && !st_done, "4 BUSY ngay sau START");
    check(st_start_tb == tb_now - 2 + 157 || st_start_tb == tb_now - 1 + 157 || st_start_tb == tb_now - 3 + 157,
          $sformatf("4 START_TB = tb_now lúc START + TRIAL_LEAD (%0d, now %0d)", st_start_tb, tb_now));
    wait_done(10000, took);
    e1 = longint'(g_end[0]); e2 = longint'(g_end[1]);
    check(st_done && !st_busy && !st_aborted, $sformatf("4 DONE sau %0d tick", took));
    check(st_end_tb == ((e1 > e2) ? e1 : e2) && st_end_tb >= st_start_tb + 1000,
          $sformatf("4 END_TB = max(%0d, %0d) = %0d", e1, e2, st_end_tb));
    check(g_lead_cyc[0] >= 100 && g_lead_cyc[1] >= 100,
          $sformatf("3 trial_start trước start_tb: %0d / %0d chu kỳ txk (≥ 100)", g_lead_cyc[0], g_lead_cyc[1]));
    check(g_id[0] == 7 && g_id[1] == 7 && !g_learn[0] && g_dur[0] == 1000 && g_stb[0] == st_start_tb,
          "4 tham số trial tới cổng đúng");

    // Learning, chỉ cổng 1
    start(1, 2'b01, 8'd9, 500);
    wait_done(10000, took);
    check(st_done && st_learn && g_learn[0] && g_id[0] == 0 && g_starts[1] == 1,
          $sformatf("5 learning: LEARN_MODE, trial_id = 0, chỉ cổng 1 chạy (p2 starts=%0d)", g_starts[1]));

    // STOP giữa trial dài
    start(0, 2'b11, 8'd8, 64'd1_000_000_000);
    repeat (2000) @(posedge tb_clk);
    @(posedge tb_clk); cmd_stop <= 1; @(posedge tb_clk); cmd_stop <= 0;
    wait_done(10000, took);
    check(st_done && st_aborted && !g_busy[0] && !g_busy[1], $sformatf("6 STOP: ABORTED, dừng sau %0d tick", took));

    // Cổng 2 mất clock: START rồi STOP → timeout
    t2_en = 0;
    repeat (350000) @(posedge tb_clk);   // > 2 cửa sổ
    check(f2 == 0, $sformatf("2 freqmeter = 0 khi mất clock (%0d)", f2));
    start(0, 2'b11, 8'd10, 64'd1_000_000_000);
    repeat (1000) @(posedge tb_clk);
    @(posedge tb_clk); cmd_stop <= 1; @(posedge tb_clk); cmd_stop <= 0;
    wait_done(20000, took);
    check(st_done && st_aborted && took >= 5000, $sformatf("7 cổng mất clock: kết thúc cưỡng bức sau %0d tick", took));

    check(rxid_cnt == 3, $sformatf("8 xung trial_id cho checker: %0d lần (3 trial thường, learning không)", rxid_cnt));
    if (fails == 0) $display("ALL PASS");
    else $fatal(1, "FAILED %0d", fails);
    $finish;
  end

endmodule
