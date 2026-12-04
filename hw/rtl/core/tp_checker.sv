// tp_checker — kiểm gói test phía nhận (docs/02_ARCHITECTURE.md §4.2, §4.3 C-1…C-10; 04 §3.3; ADR-013).
//
// Nhận bản ghi khung từ tp_cls (một bản ghi mỗi khung, ở chu kỳ beat cuối s2). Chỉ bản ghi loại `test` vào checker.
// Gói test dài ≥ 60 B nên ở DW = 32 các bản ghi test cách nhau ≥ 2 chu kỳ; pipeline dựa vào điều này:
//   C1  phân loại learning / stale / payload_err; d = seq − max_seq (serial 32 bit); latency = rx_tb − tx_ts (kẹp 0)
//   C2  phân tích seq với bitmap W = 64, cập nhật max_seq/bitmap; jitter; bin histogram
//   C3  cập nhật mọi bộ đếm của gói trong cùng một chu kỳ (snapshot luôn nhất quán)
// CLEAR và SNAPSHOT đi qua pipeline như một "token" đi cùng bản ghi: trạng thái C2 xóa khi token ở C2 (C1 thấy giá trị
// đã xóa qua forwarding), bộ đếm xóa/chụp khi token ở C3. Nhờ vậy một gói được tính đủ ở cả bộ đếm phân loại và bộ đếm
// checker, hoặc không ở cả hai.

module tp_checker
  import tp_rx_pkg::*;
  import tp_regs_pkg::*;
(
  input  logic        clk,
  input  logic        rst,

  // Cấu hình
  input  logic [7:0]  cfg_trial_id,
  input  logic [31:0] cfg_seq_start,
  input  logic [31:0] cfg_hist_offset,
  input  logic [4:0]  cfg_hist_shift,

  // Bản ghi từ tp_cls
  input  logic        rec_valid,
  input  cat_e        rec_cat,
  input  logic        rec_bcast,
  input  logic [7:0]  rec_trial_id,
  input  logic        rec_learning,
  input  logic [31:0] rec_seq,
  input  logic [63:0] rec_tx_ts,
  input  logic [15:0] rec_len,
  input  logic        rec_len_ok,
  input  logic        rec_payload_ok,
  input  logic [63:0] rec_rx_tb,

  // Token, cùng chu kỳ với snap/clear của tp_cls_cnt
  input  logic        snap_in,
  input  logic        clear_in,
  output logic        snap_out,    // xung: shadow checker vừa được chụp
  output logic        clear_out,   // xung: checker vừa được xóa

  input  logic [15:0] rd_addr,
  output logic [63:0] rd_data,
  output logic        rd_hit,

  output logic        err_spacing  // chỉ để kiểm: hai bản ghi test cách nhau < 2 chu kỳ
);

  localparam int W = 64;
  localparam logic [31:0] SAT32 = 32'hFFFF_FFFF;

  // ------------------------------------------------------------- trạng thái seq (C2)
  logic [31:0]  max_seq;
  logic [W-1:0] bitmap;
  logic [63:0]  prev_lat;
  logic         have_lat;

  // ------------------------------------------------------------- C1
  logic        c1_v, c1_bcast, c1_learn, c1_stale, c1_cnt, c1_perr, c1_seq;
  logic [31:0] c1_max_eff, c1_d;
  logic [63:0] c1_lat;
  logic        c2_clr;   // khai báo trước cho forwarding

  always_comb begin
    c1_v       = rec_valid && rec_cat == CAT_TEST;
    c1_bcast   = c1_v && rec_bcast;
    c1_learn   = c1_v && !rec_bcast && rec_learning;
    c1_stale   = c1_v && !rec_bcast && !rec_learning && rec_trial_id != cfg_trial_id;
    c1_cnt     = c1_v && !rec_bcast && !rec_learning && rec_trial_id == cfg_trial_id;
    c1_perr    = c1_cnt && !(rec_len_ok && rec_payload_ok);
    c1_seq     = c1_cnt && !c1_perr;
    c1_max_eff = c2_clr ? cfg_seq_start - 32'd1 : max_seq;
    c1_d       = rec_seq - c1_max_eff;
    c1_lat     = (rec_rx_tb >= rec_tx_ts) ? rec_rx_tb - rec_tx_ts : 64'd0;   // C-6
  end

  // ------------------------------------------------------------- C2
  logic        c2_bcast, c2_learn, c2_stale, c2_cnt, c2_perr, c2_seq, c2_snap;
  logic [31:0] c2_d, c2_seqv;
  logic [63:0] c2_lat, c2_rx_tb, c2_tx_ts;
  logic [15:0] c2_len;

  always_ff @(posedge clk) begin
    if (rst) begin
      {c2_bcast, c2_learn, c2_stale, c2_cnt, c2_perr, c2_seq, c2_snap, c2_clr} <= '0;
    end else begin
      c2_bcast <= c1_bcast;
      c2_learn <= c1_learn;
      c2_stale <= c1_stale;
      c2_cnt   <= c1_cnt;
      c2_perr  <= c1_perr;
      c2_seq   <= c1_seq;
      c2_snap  <= snap_in;
      c2_clr   <= clear_in;
    end
    c2_d     <= c1_d;
    c2_seqv  <= rec_seq;
    c2_lat   <= c1_lat;
    c2_rx_tb <= rec_rx_tb;
    c2_tx_ts <= rec_tx_ts;
    c2_len   <= rec_len;
  end

  logic        s_inord, s_gap, s_win, s_dup, s_late, s_lold, s_good;
  logic [5:0]  s_neg;
  logic [63:0] s_j;
  logic        s_has_j;
  logic [5:0]  s_bin;

  always_comb begin
    logic [63:0] q;
    q = '0;
    // C-2, C-3: d là số có dấu 32 bit; 2^31 coi là âm
    s_inord = c2_seq && c2_d == 32'd1;
    s_gap   = c2_seq && !c2_d[31] && c2_d > 32'd1;
    s_win   = c2_seq && (c2_d == 32'd0 || (c2_d[31] && c2_d > 32'hFFFF_FFC0));   // −63 … 0
    s_neg   = 6'(32'd0 - c2_d);
    s_dup   = s_win && bitmap[s_neg];
    s_late  = s_win && !bitmap[s_neg];
    s_lold  = c2_seq && !s_inord && !s_gap && !s_win;
    s_good  = c2_seq && !s_dup;
    // C-9: jitter trên latency chưa bão hòa
    s_has_j = s_good && have_lat;
    s_j     = (c2_lat >= prev_lat) ? c2_lat - prev_lat : prev_lat - c2_lat;
    // Histogram: bin 0 underflow, 1…62, 63 overflow
    if (c2_lat < {32'd0, cfg_hist_offset}) begin
      s_bin = 6'd0;
    end else begin
      q     = (c2_lat - {32'd0, cfg_hist_offset}) >> cfg_hist_shift;
      s_bin = (q > 64'd61) ? 6'd63 : 6'(q + 64'd1);
    end
  end

  always_ff @(posedge clk) begin
    if (rst || c2_clr) begin
      max_seq  <= cfg_seq_start - 32'd1;    // C-1
      bitmap   <= '0;
      have_lat <= 1'b0;
    end else begin
      if (s_inord || s_gap) begin
        max_seq <= c2_seqv;
        bitmap  <= (c2_d >= 32'(W)) ? W'(1) : ((bitmap << c2_d[5:0]) | W'(1));
      end else if (s_late) begin
        bitmap[s_neg] <= 1'b1;
      end
      if (s_good) begin
        prev_lat <= c2_lat;
        have_lat <= 1'b1;
      end
    end
  end

  // ------------------------------------------------------------- C3
  logic        c3_bcast, c3_learn, c3_stale, c3_cnt, c3_perr, c3_gap, c3_late, c3_lold, c3_dup, c3_good, c3_has_j;
  logic        c3_snap, c3_clr;
  logic [31:0] c3_gap_add;
  logic [63:0] c3_lat, c3_j, c3_rx_tb, c3_tx_ts;
  logic [15:0] c3_len;
  logic [5:0]  c3_bin;

  always_ff @(posedge clk) begin
    if (rst) begin
      {c3_bcast, c3_learn, c3_stale, c3_cnt, c3_perr, c3_gap, c3_late, c3_lold, c3_dup, c3_good, c3_has_j,
       c3_snap, c3_clr} <= '0;
    end else begin
      c3_bcast <= c2_bcast;
      c3_learn <= c2_learn;
      c3_stale <= c2_stale;
      c3_cnt   <= c2_cnt;
      c3_perr  <= c2_perr;
      c3_gap   <= s_gap;
      c3_late  <= s_late;
      c3_lold  <= s_lold;
      c3_dup   <= s_dup;
      c3_good  <= s_good;
      c3_has_j <= s_has_j;
      c3_snap  <= c2_snap;
      c3_clr   <= c2_clr;
    end
    c3_gap_add <= c2_d - 32'd1;
    c3_lat     <= c2_lat;
    c3_j       <= s_j;
    c3_rx_tb   <= c2_rx_tb;
    c3_tx_ts   <= c2_tx_ts;
    c3_len     <= c2_len;
    c3_bin     <= s_bin;
  end

  // Bộ đếm: chỉ số = (offset − 0x400) / 8
  localparam int NC = 22;
  localparam int I_RX_PKTS = 0, I_RX_BYTES = 1, I_STALE = 2, I_LEARN = 3, I_PERR = 4, I_GAP = 5, I_LATE = 6,
                 I_LOLD = 7, I_DUP = 8, I_LAT_CNT = 9, I_LAT_SUM = 10, I_LAT_MM = 11, I_JIT_CNT = 12,
                 I_JIT_SUM = 13, I_JIT_MAX = 14, I_FIRST = 15, I_LAST = 16, I_BCAST = 17, I_GAP_EV = 18,
                 I_LOSS_TS = 19, I_IAT = 20, I_IAT_END = 21;

  logic [63:0] cnt [NC];
  logic [63:0] nx  [NC];
  logic [63:0] shd [NC];
  logic [63:0] hist  [64];
  logic [63:0] hshd  [64];
  logic [63:0] prev_sop;
  logic        have_sop;

  function automatic logic [31:0] sat32(input logic [63:0] v);
    return (v[63:32] != 32'd0) ? SAT32 : v[31:0];
  endfunction

  always_comb begin
    logic [31:0] lmin, lmax, jmax;
    logic [63:0] iat;
    iat  = '0;
    lmin = cnt[I_LAT_MM][31:0];
    lmax = cnt[I_LAT_MM][63:32];
    jmax = cnt[I_JIT_MAX][31:0];
    for (int i = 0; i < NC; i++) nx[i] = cnt[i];
    nx[I_BCAST] = cnt[I_BCAST] + 64'(c3_bcast);
    nx[I_LEARN] = cnt[I_LEARN] + 64'(c3_learn);
    nx[I_STALE] = cnt[I_STALE] + 64'(c3_stale);
    if (c3_cnt) begin
      nx[I_RX_PKTS]  = cnt[I_RX_PKTS] + 64'd1;
      nx[I_RX_BYTES] = cnt[I_RX_BYTES] + 64'(c3_len) - 64'(ETH_HDR_LEN);   // C-4
      // C-5
      if (!have_sop) begin
        nx[I_FIRST] = c3_rx_tb;
      end else if (c3_rx_tb >= prev_sop) begin
        iat = c3_rx_tb - prev_sop;
        if (iat > cnt[I_IAT]) begin
          nx[I_IAT]     = iat;
          nx[I_IAT_END] = c3_rx_tb;
        end
      end
      nx[I_LAST] = c3_rx_tb;
    end
    nx[I_PERR] = cnt[I_PERR] + 64'(c3_perr);
    if (c3_gap) begin
      nx[I_GAP]     = cnt[I_GAP] + 64'(c3_gap_add);
      nx[I_GAP_EV]  = cnt[I_GAP_EV] + 64'd1;
      nx[I_LOSS_TS] = c3_tx_ts;
    end
    nx[I_LATE] = cnt[I_LATE] + 64'(c3_late);
    nx[I_LOLD] = cnt[I_LOLD] + 64'(c3_lold);
    nx[I_DUP]  = cnt[I_DUP]  + 64'(c3_dup);
    if (c3_good) begin
      nx[I_LAT_CNT] = cnt[I_LAT_CNT] + 64'd1;
      nx[I_LAT_SUM] = cnt[I_LAT_SUM] + c3_lat;
      if (sat32(c3_lat) < lmin) lmin = sat32(c3_lat);
      if (sat32(c3_lat) > lmax) lmax = sat32(c3_lat);
      nx[I_LAT_MM] = {lmax, lmin};
    end
    if (c3_has_j) begin
      nx[I_JIT_CNT] = cnt[I_JIT_CNT] + 64'd1;
      nx[I_JIT_SUM] = cnt[I_JIT_SUM] + c3_j;
      if (sat32(c3_j) > jmax) jmax = sat32(c3_j);
      nx[I_JIT_MAX] = {32'd0, jmax};
    end
  end

  // Histogram: một bin mỗi gói good
  logic [63:0] hist_nx;
  assign hist_nx = hist[c3_bin] + 64'd1;

  always_ff @(posedge clk) begin
    if (rst || c3_clr) begin
      for (int i = 0; i < NC; i++) cnt[i] <= '0;
      cnt[I_LAT_MM] <= {32'd0, SAT32};                                   // C-8
      for (int b = 0; b < 64; b++) hist[b] <= '0;
      have_sop <= 1'b0;
    end else begin
      for (int i = 0; i < NC; i++) cnt[i] <= nx[i];
      if (c3_good) hist[c3_bin] <= hist_nx;
      if (c3_cnt) begin
        prev_sop <= c3_rx_tb;
        have_sop <= 1'b1;
      end
    end
  end

  always_ff @(posedge clk) begin
    if (rst) begin
      for (int i = 0; i < NC; i++) shd[i] <= '0;
      shd[I_LAT_MM] <= {32'd0, SAT32};
      for (int b = 0; b < 64; b++) hshd[b] <= '0;
    end else if (c3_snap) begin
      for (int i = 0; i < NC; i++) shd[i] <= nx[i];
      for (int b = 0; b < 64; b++) hshd[b] <= (c3_good && c3_bin == 6'(b)) ? hist_nx : hist[b];
    end
  end

  assign snap_out  = c3_snap;
  assign clear_out = c3_clr;

  always_comb begin
    rd_data = '0;
    rd_hit  = 1'b0;
    if (rd_addr[2:0] == 3'b000) begin
      if (rd_addr >= P_RX_PKTS_LO && rd_addr <= P_IAT_MAX_END_TB_LO) begin
        rd_hit  = 1'b1;
        rd_data = shd[5'((rd_addr - P_RX_PKTS_LO) >> 3)];
      end else if (rd_addr >= P_HIST_BASE && rd_addr < P_HIST_BASE + 16'd512) begin
        rd_hit  = 1'b1;
        rd_data = hshd[6'((rd_addr - P_HIST_BASE) >> 3)];
      end
    end
  end

  // Kiểm giả định nhịp: hai bản ghi test liền nhau
  logic c1_v_d;
  always_ff @(posedge clk) c1_v_d <= rst ? 1'b0 : c1_v;
  assign err_spacing = c1_v && c1_v_d;

endmodule
