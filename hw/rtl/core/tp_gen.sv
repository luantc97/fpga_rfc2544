// tp_gen — generator gói test của một cổng (A2; docs/02 §3.1–§3.3, §4.3 T-1…T-14; hợp đồng C1, C3).
//
// Cấu trúc (mọi khối ở miền txk_clk):
//   tp_gen_plan  : kế hoạch seq + bộ chèn lỗi + broadcast, chạy trước
//   tp_gen_build : pha build — checksum từng phần (không gồm tx_ts), FIFO 8 mục
//   emitter      : (trong file này) shaper, chùm, hai pha, learning, PKT_LIMIT, DURATION; pha emit — chèn tx_ts và
//                  checksum cuối, sinh payload xorshift DW byte/chu kỳ, đẩy khung ra AXI4-Stream C3
//
// Quy ước thời gian: `tb_now` là timebase đã đưa sang miền txk_clk (A4 cung cấp). Mọi so sánh thời điểm (start_tb,
// DURATION, PHASE2, BURST_PERIOD, LEARN_INTERVAL) dùng `tb_now`. Trong mô hình A1 một chu kỳ = một tick.
//
// tx_ts = tb_now tại chu kỳ handshake beat SOP (lệch 0 tick, REQ-024). Checksum cuối được tính ngay chu kỳ đó và ghi
// vào thanh ghi, nên có sẵn từ beat 1 (DW = 32: checksum ở beat 1).
//
// Giao diện điều khiển trial (A4 / tp_trial nối vào), mọi tín hiệu ở miền txk_clk:
//   trial_start  xung 1 chu kỳ: nạp tham số trial và chờ tb_now ≥ start_tb. Cấu hình cổng phải ổn định từ trước xung
//                này tới khi gen_busy = 0. Cần start_tb − tb_now ≥ ~100 chu kỳ (chia 32 chu kỳ + build gói đầu ≤ 55
//                chu kỳ) để gói đầu có đúng ở start_tb; thiếu thì gen_underrun = 1.
//   trial_stop   STOP: không sinh seq mới từ chu kỳ này, phát nốt cặp dup/reorder đang dở.
//   gen_busy     1 từ trial_start tới hết khung cuối; gen_end_tb = tb_now của chu kỳ đầu tiên đã dừng
//                (khớp end_tb của mô hình).

module tp_gen
#(
  parameter int DW = 8,          // byte mỗi beat: 8 hoặc 32
  parameter int BW = 32          // byte payload builder xử lý mỗi chu kỳ
) (
  input  logic          clk,
  input  logic          rst,            // reset đồng bộ (gồm PORT_CTRL.DP_RESET)
  input  logic [63:0]   tb_now,

  // ---- Cấu hình cổng (04 §2), ổn định trong suốt trial ----
  input  logic          cfg_ip_ver,     // PORT_CTRL.IP_VER: 0 = v4, 1 = v6
  input  logic          cfg_udp_csum_v4,
  input  logic [10:0]   cfg_ip_size,
  input  logic [39:0]   cfg_rate_inc,   // {RATE_INC_INT, RATE_INC_FRAC}
  input  logic [39:0]   cfg_rate2_inc,  // {RATE2_INC_INT, RATE2_INC_FRAC}
  input  logic [31:0]   cfg_udp_ports,  // [31:16] src, [15:0] dst
  input  logic [47:0]   cfg_dst_mac,
  input  logic [47:0]   cfg_src_mac,
  input  logic [31:0]   cfg_ipv4_src,
  input  logic [31:0]   cfg_ipv4_dst,
  input  logic [15:0]   cfg_ipv4_hdr_csum,
  input  logic [15:0]   cfg_tos_ttl,    // [15:8] TOS/TC, [7:0] TTL/hop limit
  input  logic [127:0]  cfg_ipv6_src,   // [127:96] = IPV6_SRC0
  input  logic [127:0]  cfg_ipv6_dst,
  input  logic [31:0]   cfg_inj_ctrl,
  input  logic [31:0]   cfg_inj_drop_n,
  input  logic [31:0]   cfg_inj_dup_n,
  input  logic [31:0]   cfg_inj_reorder_n,
  input  logic [31:0]   cfg_inj_corrupt_n,
  input  logic [63:0]   cfg_pkt_limit,
  input  logic [31:0]   cfg_burst_n,
  input  logic [31:0]   cfg_burst_period,
  input  logic [31:0]   cfg_bcast_n,
  input  logic [31:0]   cfg_seq_start,
  input  logic          cfg_src_port,   // info[9]: 0 = p1, 1 = p2

  // ---- Điều khiển trial ----
  input  logic          trial_start,
  input  logic          trial_stop,
  input  logic          trial_learn,
  input  logic [7:0]    trial_id,
  input  logic [63:0]   trial_start_tb,
  input  logic [63:0]   trial_duration,
  input  logic [63:0]   trial_phase2,
  input  logic [31:0]   learn_interval,
  output logic          gen_busy,
  output logic [63:0]   gen_end_tb,
  output logic          gen_underrun,   // dính: có chu kỳ MAC sẵn sàng mà generator chưa có khung (không được xảy ra)

  // ---- AXI4-Stream TX (C3 §8.1) ----
  output logic [8*DW-1:0] tx_tdata,
  output logic [DW-1:0]   tx_tkeep,
  output logic            tx_tlast,
  output logic            tx_tvalid,
  input  logic            tx_tready,

  // ---- Bộ đếm TX (04 §3.1), xóa bằng cnt_clear ----
  input  logic          cnt_clear,
  output logic [63:0]   tx_pkts,
  output logic [63:0]   tx_first_tb,
  output logic [63:0]   tx_last_tb,
  output logic [63:0]   learn_tx,
  output logic [63:0]   inj_drop,
  output logic [63:0]   inj_dup,
  output logic [63:0]   inj_reorder,
  output logic [63:0]   inj_corrupt,
  output logic [63:0]   bcast_tx,
  output logic [63:0]   phase2_tb
);

  import tp_gen_pkg::*;

  initial begin
    if (DW != 8 && DW != 32) $fatal(1, "tp_gen: DW phải là 8 hoặc 32");
  end

  logic unused_ok;
  assign unused_ok = ^cfg_inj_ctrl[30:4];   // dự trữ

  localparam int NWE  = DW / 8;                      // word xorshift mỗi beat
  localparam int NHB  = (HDR_MAX + DW - 1) / DW;     // số beat có thể chứa header
  localparam int J0_4 = V4_PAYLOAD_OFF % DW;
  localparam int J0_6 = V6_PAYLOAD_OFF % DW;
  localparam int B0_4 = V4_PAYLOAD_OFF / DW;
  localparam int B0_6 = V6_PAYLOAD_OFF / DW;
  localparam int BIW  = 9;                           // chỉ số beat (≤ 202 ở DW = 8)

  // ==================================================================================================================
  // Tham số suy ra từ cấu hình (thanh ghi, cập nhật liên tục; cấu hình ổn định trong trial)
  // ==================================================================================================================
  logic [10:0]  payload_len;
  logic [11:0]  wire_bytes;
  logic [BIW-1:0] last_beat;
  logic [DW-1:0]  keep_last;
  logic [15:0]  udp_len;
  logic [31:0]  static_sum;
  logic         learn_q;
  logic [7:0]   trial_id_q;
  logic [15:0]  info;

  always_ff @(posedge clk) begin
    logic [31:0] s;
    int          fl;
    payload_len <= cfg_ip_size - (cfg_ip_ver ? 11'd64 : 11'd44);
    wire_bytes  <= 12'(cfg_ip_size) + 12'(L1_OVERHEAD);
    fl = int'(cfg_ip_size) + 14;
    last_beat   <= BIW'((fl + DW - 1) / DW - 1);
    keep_last   <= (fl % DW == 0) ? {DW{1'b1}} : DW'((1 << (fl % DW)) - 1);
    udp_len     <= 16'(cfg_ip_size) - (cfg_ip_ver ? 16'd40 : 16'd20);
    // Tổng tĩnh: pseudo-header + UDP header (checksum = 0) + magic + info.
    s = 32'(cfg_udp_ports[31:16]) + 32'(cfg_udp_ports[15:0]) + 32'(udp_len) + 32'(MAGIC) + 32'(info);
    if (!cfg_ip_ver) begin
      s = s + 32'(cfg_ipv4_src[31:16]) + 32'(cfg_ipv4_src[15:0]) + 32'(cfg_ipv4_dst[31:16]) + 32'(cfg_ipv4_dst[15:0])
            + 32'd17 + 32'(udp_len);
    end else begin
      for (int i = 0; i < 8; i++) s = s + 32'(cfg_ipv6_src[16 * i +: 16]) + 32'(cfg_ipv6_dst[16 * i +: 16]);
      s = s + 32'(udp_len) + 32'd17;
    end
    static_sum <= s;
  end

  assign info = {HDR_VER, 2'b00, cfg_src_port, learn_q, learn_q ? 8'd0 : trial_id_q};

  // ==================================================================================================================
  // Trạng thái trial
  // ==================================================================================================================
  logic        armed, running, abort_q;
  logic [63:0] start_q, end_q, ph2_abs, next_burst, next_learn;
  logic        dur_en, ph2_en, ph2_done;
  logic [63:0] tcount;           // seq đã chốt trong trial (so với PKT_LIMIT)
  logic [31:0] bcnt;             // khung trong chùm hiện tại
  logic [2:0]  rem;              // khung còn lại của nhóm đang phát
  logic        in_frame;
  logic [BIW-1:0] bi;            // beat đang trình (0 = SOP)
  logic        flush;

  logic start_cyc, act;
  assign start_cyc = armed && (tb_now >= start_q);
  assign act       = start_cyc || running;

  // ==================================================================================================================
  // Kế hoạch + build
  // ==================================================================================================================
  gen_ent_t   pl_ent;
  logic       pl_valid, pl_ready;
  gen_built_t head;
  logic       head_valid, pop;

  tp_gen_plan u_plan (
    .clk, .rst,
    .arm          (trial_start),
    .flush        (flush),
    .learn        (trial_start ? trial_learn : learn_q),
    .seq_start    (cfg_seq_start),
    .pkt_limit    (cfg_pkt_limit),
    .inj_en       (cfg_inj_ctrl[31]),
    .inj_type_en  (cfg_inj_ctrl[3:0]),
    .drop_n       (cfg_inj_drop_n),
    .dup_n        (cfg_inj_dup_n),
    .reorder_n    (cfg_inj_reorder_n),
    .corrupt_n    (cfg_inj_corrupt_n),
    .bcast_n      (cfg_bcast_n),
    .payload_empty(payload_len == 11'd0),
    .out_ent      (pl_ent),
    .out_valid    (pl_valid),
    .out_ready    (pl_ready),
    .ready        ()
  );

  tp_gen_build #(.BW(BW), .DEPTH(8)) u_build (
    .clk,
    .rst        (rst || flush || trial_start),
    .payload_len(payload_len),
    .static_sum (static_sum),
    .in_ent     (pl_ent),
    .in_valid   (pl_valid),
    .in_ready   (pl_ready),
    .head       (head),
    .head_valid (head_valid),
    .pop        (pop)
  );

  // ==================================================================================================================
  // Shaper, chùm, hai pha
  // ==================================================================================================================
  logic allow, sop_hs, take_nf;
  tp_shaper #(.DW(DW)) u_shaper (
    .clk, .rst,
    .init      (start_cyc && !running),
    .hold      (!running),
    .inc       (ph2_done ? cfg_rate2_inc : cfg_rate_inc),
    .wire_bytes(wire_bytes),
    .take      (sop_hs && !learn_q),
    .allow     (allow)
  );

  logic        burst_rst, bok;
  logic [31:0] bcnt_eff;
  assign burst_rst = (cfg_burst_n != 0) && (cfg_burst_period != 0) && (tb_now >= next_burst);
  assign bcnt_eff  = burst_rst ? 32'd0 : bcnt;
  assign bok       = (cfg_burst_n == 0) || (bcnt_eff < cfg_burst_n);

  // Pha 2 chỉ được ghi nhận khi trial chưa tới điểm dừng (mô hình thoát vòng lặp ở chu kỳ "hết nhóm và đã dừng/đủ
  // PKT_LIMIT", kể cả khi khung cuối còn đang phát).
  logic ph2_now, brk_q;
  assign ph2_now = act && ph2_en && !ph2_done && !brk_q && (tb_now >= ph2_abs);

  // ==================================================================================================================
  // Quyết định mỗi chu kỳ
  // ==================================================================================================================
  logic stopped, lim, pend, new_ok, gate, sop_valid, commit, done_c, want;
  assign stopped = abort_q || trial_stop || (dur_en && (tb_now >= end_q));
  assign lim     = (cfg_pkt_limit != 0) && (tcount >= cfg_pkt_limit);
  assign pend    = (rem != 0);

  always_comb begin
    new_ok    = 1'b0;
    gate      = 1'b0;
    sop_valid = 1'b0;
    take_nf   = 1'b0;
    done_c    = 1'b0;
    want      = 1'b0;
    if (learn_q) begin
      // Gói learning đến hạn ở start_tb + k·LEARN_INTERVAL < start_tb + DURATION; MAC chậm thì phát trễ, không bỏ.
      gate      = act && !in_frame && (tb_now >= next_learn) && (next_learn < end_q) && !abort_q && !trial_stop;
      want      = gate;
      sop_valid = gate && head_valid;
      done_c    = act && !in_frame && ((next_learn >= end_q) || abort_q || trial_stop);
    end else begin
      new_ok    = !pend && !stopped && !lim;
      gate      = act && !in_frame && allow && bok;
      want      = gate && (pend || new_ok);
      sop_valid = want && head_valid && (pend || !head.e.noframe);
      take_nf   = gate && new_ok && head_valid && head.e.noframe && tx_tready;
      done_c    = act && !in_frame && !pend && (stopped || lim);
    end
  end

  assign sop_hs = sop_valid && tx_tready;
  assign commit = !learn_q && ((sop_hs && !pend) || take_nf);
  assign pop    = sop_hs || take_nf;
  assign flush  = running && done_c;

  // ==================================================================================================================
  // Khung đang phát
  // ==================================================================================================================
  logic [63:0]   cur_ts;
  logic [15:0]   cur_csum;
  logic [31:0]   cur_seq;
  logic          cur_bcast, cur_corrupt;
  logic [63:0]   xs;
  logic [7:0]    prevb [DW];
  logic          beat_hs;
  logic [15:0]   csum_fin;

  assign beat_hs = in_frame && tx_tready;   // trong khung tvalid luôn 1

  always_comb begin
    logic [31:0] a;
    logic [15:0] c;
    a = 32'(head.partial) + 32'(tb_now[63:48]) + 32'(tb_now[47:32]) + 32'(tb_now[31:16]) + 32'(tb_now[15:0]);
    c = ~fold16(a);
    if (c == 16'h0000) c = 16'hFFFF;
    if (!cfg_ip_ver && !cfg_udp_csum_v4) c = 16'h0000;
    csum_fin = c;
  end

  // ---- Header (78 byte) ----
  logic [7:0] hb [HDR_MAX];
  always_comb begin
    logic        bc;
    logic [47:0] dmac;
    logic [31:0] sq;
    logic [63:0] ts;
    logic [15:0] cs;
    bc   = in_frame ? cur_bcast : head.e.bcast;
    dmac = bc ? 48'hFFFF_FFFF_FFFF : cfg_dst_mac;
    sq   = cur_seq;
    ts   = cur_ts;
    cs   = cur_csum;
    for (int i = 0; i < HDR_MAX; i++) hb[i] = 8'h00;
    for (int i = 0; i < 6; i++) begin
      hb[i]     = dmac[47 - 8 * i -: 8];
      hb[6 + i] = cfg_src_mac[47 - 8 * i -: 8];
    end
    if (!cfg_ip_ver) begin
      hb[12] = 8'h08; hb[13] = 8'h00;
      hb[14] = 8'h45; hb[15] = cfg_tos_ttl[15:8];
      hb[16] = 8'(cfg_ip_size >> 8); hb[17] = cfg_ip_size[7:0];
      hb[20] = 8'h40; hb[21] = 8'h00;
      hb[22] = cfg_tos_ttl[7:0]; hb[23] = 8'd17;
      hb[24] = cfg_ipv4_hdr_csum[15:8]; hb[25] = cfg_ipv4_hdr_csum[7:0];
      for (int i = 0; i < 4; i++) begin
        hb[26 + i] = cfg_ipv4_src[31 - 8 * i -: 8];
        hb[30 + i] = cfg_ipv4_dst[31 - 8 * i -: 8];
      end
      hb[34] = cfg_udp_ports[31:24]; hb[35] = cfg_udp_ports[23:16];
      hb[36] = cfg_udp_ports[15:8];  hb[37] = cfg_udp_ports[7:0];
      hb[38] = udp_len[15:8]; hb[39] = udp_len[7:0];
      hb[40] = cs[15:8]; hb[41] = cs[7:0];
      hb[42] = MAGIC[15:8]; hb[43] = MAGIC[7:0];
      hb[44] = info[15:8];  hb[45] = info[7:0];
      for (int i = 0; i < 4; i++) hb[46 + i] = sq[31 - 8 * i -: 8];
      for (int i = 0; i < 8; i++) hb[50 + i] = ts[63 - 8 * i -: 8];
    end else begin
      hb[12] = 8'h86; hb[13] = 8'hDD;
      hb[14] = {4'h6, cfg_tos_ttl[15:12]};
      hb[15] = {cfg_tos_ttl[11:8], 4'h0};
      hb[18] = udp_len[15:8]; hb[19] = udp_len[7:0];   // payload length = UDP length
      hb[20] = 8'd17; hb[21] = cfg_tos_ttl[7:0];
      for (int i = 0; i < 16; i++) begin
        hb[22 + i] = cfg_ipv6_src[127 - 8 * i -: 8];
        hb[38 + i] = cfg_ipv6_dst[127 - 8 * i -: 8];
      end
      hb[54] = cfg_udp_ports[31:24]; hb[55] = cfg_udp_ports[23:16];
      hb[56] = cfg_udp_ports[15:8];  hb[57] = cfg_udp_ports[7:0];
      hb[58] = udp_len[15:8]; hb[59] = udp_len[7:0];
      hb[60] = cs[15:8]; hb[61] = cs[7:0];
      hb[62] = MAGIC[15:8]; hb[63] = MAGIC[7:0];
      hb[64] = info[15:8];  hb[65] = info[7:0];
      for (int i = 0; i < 4; i++) hb[66 + i] = sq[31 - 8 * i -: 8];
      for (int i = 0; i < 8; i++) hb[70 + i] = ts[63 - 8 * i -: 8];
    end
  end

  // ---- Payload: chunk DW byte từ trạng thái xorshift ----
  logic [63:0] cw [NWE];
  logic [7:0]  chb [DW];
  always_comb begin
    logic [63:0] x;
    x = xs;
    for (int i = 0; i < NWE; i++) begin
      x = xs_step(x);
      cw[i] = x;
    end
    for (int i = 0; i < DW; i++) chb[i] = cw[i / 8][63 - 8 * i % 64 -: 8];
  end

  logic [BIW-1:0] b0;
  assign b0 = cfg_ip_ver ? BIW'(B0_6) : BIW'(B0_4);

  // ---- Ghép beat ----
  logic [7:0] ob [DW];
  always_comb begin
    for (int j = 0; j < DW; j++) begin
      logic [7:0] hdr_byte, pay_byte;
      int         f;
      logic       is_hdr;
      hdr_byte = 8'h00;
      for (int b = 0; b < NHB; b++) begin
        if (int'(bi) == b && (b * DW + j) < HDR_MAX) hdr_byte = hb[((b * DW + j) < HDR_MAX) ? (b * DW + j) : 0];
      end
      f = int'(bi) * DW + j;
      is_hdr = cfg_ip_ver ? (f < V6_PAYLOAD_OFF) : (f < V4_PAYLOAD_OFF);
      if (!cfg_ip_ver) pay_byte = (j >= J0_4) ? chb[(j - J0_4) % DW] : prevb[(DW - J0_4 + j) % DW];
      else             pay_byte = (j >= J0_6) ? chb[(j - J0_6) % DW] : prevb[(DW - J0_6 + j) % DW];
      if (cur_corrupt && bi == b0 && j == (cfg_ip_ver ? J0_6 : J0_4)) pay_byte = pay_byte ^ 8'h01;
      ob[j] = is_hdr ? hdr_byte : pay_byte;
    end
  end

  logic is_last;
  assign is_last = in_frame && (bi == last_beat);
  always_comb begin
    for (int j = 0; j < DW; j++) tx_tdata[8 * j +: 8] = (is_last && !keep_last[j]) ? 8'h00 : ob[j];
  end
  assign tx_tkeep  = is_last ? keep_last : {DW{1'b1}};
  assign tx_tlast  = is_last;
  assign tx_tvalid = in_frame || sop_valid;

  // ==================================================================================================================
  // Thanh ghi
  // ==================================================================================================================
  always_ff @(posedge clk) begin
    if (rst) begin
      armed <= 1'b0; running <= 1'b0; abort_q <= 1'b0; learn_q <= 1'b0;
      in_frame <= 1'b0; bi <= '0; rem <= '0;
      gen_underrun <= 1'b0;
      ph2_done <= 1'b0;
      gen_end_tb <= '0;
    end else begin
      // ---- Bắt đầu / dừng ----
      if (trial_start) begin
        armed      <= 1'b1;
        running    <= 1'b0;
        abort_q    <= 1'b0;
        learn_q    <= trial_learn;
        trial_id_q <= trial_id;
        start_q    <= trial_start_tb;
        end_q      <= trial_start_tb + trial_duration;
        dur_en     <= (trial_duration != 0);
        ph2_en     <= (trial_phase2 != 0) && !trial_learn;
        ph2_abs    <= trial_start_tb + trial_phase2;
        ph2_done   <= 1'b0;
        brk_q      <= 1'b0;
        next_burst <= trial_start_tb;
        next_learn <= trial_start_tb;
        tcount     <= '0;
        bcnt       <= '0;
        rem        <= '0;
        in_frame   <= 1'b0;
        bi         <= '0;
        gen_underrun <= 1'b0;
      end else begin
        if (start_cyc) begin
          armed   <= 1'b0;
          running <= 1'b1;
        end
        if (act && trial_stop) abort_q <= 1'b1;
        if (act && done_c) begin
          running    <= 1'b0;
          armed      <= 1'b0;
          gen_end_tb <= tb_now;
        end
        if (act && want && !head_valid && (learn_q || tx_tready)) gen_underrun <= 1'b1;

        // Hai pha
        if (ph2_now) ph2_done <= 1'b1;
        if (act && !learn_q && !pend && (stopped || lim)) brk_q <= 1'b1;
        // Chùm
        if (act) begin
          if (burst_rst) next_burst <= next_burst + 64'(cfg_burst_period);
          bcnt <= bcnt_eff + 32'(sop_hs);
        end
        // Nhóm
        if (commit) begin
          tcount <= tcount + 64'(head.e.gseqs);
          rem    <= head.e.gframes - 3'(sop_hs);
        end else if (sop_hs && !learn_q) begin
          rem <= rem - 3'd1;
        end
        if (sop_hs && learn_q) next_learn <= (learn_interval == 0) ? end_q : next_learn + 64'(learn_interval);

        // Beat
        if (sop_hs) begin
          in_frame    <= 1'b1;
          bi          <= BIW'(1);
          cur_ts      <= tb_now;
          cur_csum    <= csum_fin;
          cur_seq     <= head.e.seq;
          cur_bcast   <= head.e.bcast;
          cur_corrupt <= head.e.corrupt;
          xs          <= xs_state0(head.e.seq);
        end else if (beat_hs) begin
          if (is_last) begin
            in_frame <= 1'b0;
            bi       <= '0;
          end else begin
            bi <= bi + BIW'(1);
          end
          if (bi >= b0) begin
            xs <= cw[NWE - 1];
            for (int i = 0; i < DW; i++) prevb[i] <= chb[i];
          end
        end
      end
    end
  end

  assign gen_busy = armed || running;

  // ==================================================================================================================
  // Bộ đếm
  // ==================================================================================================================
  logic have_first;
  always_ff @(posedge clk) begin
    if (rst || cnt_clear) begin
      tx_pkts <= '0; tx_first_tb <= '0; tx_last_tb <= '0; learn_tx <= '0;
      inj_drop <= '0; inj_dup <= '0; inj_reorder <= '0; inj_corrupt <= '0;
      bcast_tx <= '0; phase2_tb <= '0;
      have_first <= 1'b0;
    end else begin
      if (commit) begin
        tx_pkts     <= tx_pkts + 64'(head.e.gseqs);
        inj_drop    <= inj_drop + 64'(head.e.gdrop);
        inj_dup     <= inj_dup + 64'(head.e.gdup);
        inj_reorder <= inj_reorder + 64'(head.e.greorder);
        inj_corrupt <= inj_corrupt + 64'(head.e.gcorrupt);
      end
      if (sop_hs && learn_q) learn_tx <= learn_tx + 64'd1;
      if (sop_hs && !learn_q && head.e.bcast) bcast_tx <= bcast_tx + 64'd1;
      if (sop_hs && !learn_q && !head.e.bcast) begin
        if (!have_first) tx_first_tb <= tb_now;
        have_first <= 1'b1;
        tx_last_tb <= tb_now;
      end
      if (ph2_now) phase2_tb <= tb_now;
    end
  end

endmodule
