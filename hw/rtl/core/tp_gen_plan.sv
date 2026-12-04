// tp_gen_plan — lập kế hoạch seq và bộ chèn lỗi (docs/02 §3.3, §4.3 T-3…T-6, T-10, T-13).
//
// Chạy trước (lookahead) phía phát: mỗi nhóm tương ứng một lần mô hình gọi `emit_one_seq` khi có quyền phát. Nhóm chỉ
// được "chốt" (đếm vào tx_pkts, inj_*) ở emitter khi thật sự có quyền phát, nên kế hoạch chạy trước không làm sai bộ
// đếm khi trial dừng (T-9).
//
// Chèn lỗi theo giá trị seq: seq bị chèn loại X khi seq mod N_X = N_X − 1 (T-3). Phần dư được giữ bằng bộ đếm modulo
// (không chia mỗi chu kỳ); giá trị đầu `SEQ_START mod N` tính bằng phép chia tuần tự 32 chu kỳ khi trial bắt đầu.
// Khi seq quay vòng về 0, phần dư về 0.
//
// Một nhóm: [bcast(s0)] [drop s0 → [bcast(s1)]] chính
//   chính = dup: test m, test m (bản sao) | reorder: test m+1, test m | corrupt: test m (lật bit) | test m
// N_drop = 1 (mọi seq đều bị drop) làm mô hình lặp vô hạn trong một chu kỳ; RTL ở đây bỏ tối đa 2 seq mỗi nhóm và đi
// tiếp, không treo. Đây là cấu hình vô nghĩa, chỉ ghi lại.

module tp_gen_plan
(
  input  logic        clk,
  input  logic        rst,
  input  logic        arm,          // xung: bắt đầu trial mới (cấu hình đã ổn định)
  input  logic        flush,        // xung: bỏ kế hoạch (trial kết thúc)
  input  logic        learn,
  input  logic [31:0] seq_start,
  input  logic [63:0] pkt_limit,
  input  logic        inj_en,       // INJ_CTRL.INJ_EN
  input  logic [3:0]  inj_type_en,  // INJ_CTRL[3:0]: drop, dup, reorder, corrupt
  input  logic [31:0] drop_n,
  input  logic [31:0] dup_n,
  input  logic [31:0] reorder_n,
  input  logic [31:0] corrupt_n,
  input  logic [31:0] bcast_n,
  input  logic        payload_empty,
  // Dòng mục ra builder
  output tp_gen_pkg::gen_ent_t    out_ent,
  output logic        out_valid,
  input  logic        out_ready,
  output logic        ready         // phần dư đã tính xong
);

  import tp_gen_pkg::*;

  // ------------------------------------------------------------------------------------------------------------------
  // Chia tuần tự: rem = seq_start mod N cho 4 loại.
  // ------------------------------------------------------------------------------------------------------------------
  typedef enum logic [1:0] {S_IDLE, S_DIV, S_RUN, S_END} st_t;
  st_t st;
  logic [5:0]  div_i;
  logic [3:0][31:0] nval;
  logic [3:0][32:0] drem;
  logic [3:0][31:0] res;   // phần dư của seq hiện tại (s0)
  logic [3:0]       en;

  assign nval = {corrupt_n, reorder_n, dup_n, drop_n};

  always_comb begin
    for (int k = 0; k < 4; k++) en[k] = inj_en && inj_type_en[k] && (nval[k] != 0) && !learn;
  end

  // ------------------------------------------------------------------------------------------------------------------
  // Trạng thái kế hoạch
  // ------------------------------------------------------------------------------------------------------------------
  logic [31:0] s0;
  logic [63:0] cnt0;
  logic [31:0] rb0;      // cnt0 mod bcast_n

  // Ba seq kế tiếp và phần dư của chúng.
  logic [3:0][31:0]       sq;
  logic [3:0][3:0][31:0]  rr;    // rr[i][k]: phần dư loại k của seq s0+i
  logic [3:0][31:0]       rbq;   // (cnt0 + i) mod bcast_n
  logic [3:0][63:0]       cq;

  function automatic logic [31:0] adv(input logic [31:0] r, input logic [31:0] n, input logic [31:0] s_next);
    if (s_next == 32'd0)      adv = 32'd0;
    else if (r == n - 32'd1)  adv = 32'd0;
    else                      adv = r + 32'd1;
  endfunction

  /* verilator lint_off ALWCOMBORDER */
  always_comb begin
    sq[0] = s0;
    cq[0] = cnt0;
    rbq[0] = rb0;
    for (int k = 0; k < 4; k++) rr[0][k] = res[k];
    for (int i = 1; i < 4; i++) begin
      sq[i] = sq[i-1] + 32'd1;
      cq[i] = cq[i-1] + 64'd1;
      rbq[i] = (rbq[i-1] == bcast_n - 32'd1) ? 32'd0 : rbq[i-1] + 32'd1;
      for (int k = 0; k < 4; k++) rr[i][k] = adv(rr[i-1][k], nval[k], sq[i]);
    end
  end
  /* verilator lint_on ALWCOMBORDER */

  function automatic logic lim(input logic [63:0] c);
    lim = (pkt_limit != 64'd0) && (c >= pkt_limit);
  endfunction

  // ------------------------------------------------------------------------------------------------------------------
  // Nhóm kế tiếp (tổ hợp)
  // ------------------------------------------------------------------------------------------------------------------
  gen_ent_t    gf [4];      // khung của nhóm
  logic [2:0]  g_nf;
  logic [1:0]  g_nseq;
  logic [1:0]  g_drop;
  logic        g_dup, g_reo, g_cor;
  logic        g_end;       // không còn nhóm nào (đã đủ PKT_LIMIT)

  always_comb begin
    int          nf;
    int          mi;        // chỉ số của seq chính (0 hoặc 1)
    logic        have_main;
    gen_ent_t    blank;
    blank = '0;
    for (int i = 0; i < 4; i++) gf[i] = blank;
    nf = 0;
    mi = 0;
    have_main = 1'b0;
    g_nseq = 2'd0;
    g_drop = 2'd0;
    g_dup = 1'b0;
    g_reo = 1'b0;
    g_cor = 1'b0;
    g_end = 1'b0;

    if (learn) begin
      gf[0].seq = sq[0];
      nf = 1;
      g_nseq = 2'd1;
    end else if (lim(cq[0])) begin
      g_end = 1'b1;
    end else begin
      // Lượt 1 của vòng lặp mô hình: broadcast trước seq s0.
      if (bcast_n != 0 && cq[0] != 0 && rbq[0] == 32'd0) begin
        gf[nf].bcast = 1'b1; gf[nf].seq = sq[0]; nf++;
      end
      if (en[0] && rr[0][0] == nval[0] - 32'd1) begin
        // s0 bị drop.
        g_drop = 2'd1;
        g_nseq = 2'd1;
        if (!lim(cq[1])) begin
          if (bcast_n != 0 && rbq[1] == 32'd0) begin
            gf[nf].bcast = 1'b1; gf[nf].seq = sq[1]; nf++;
          end
          if (en[0] && rr[1][0] == nval[0] - 32'd1) begin
            g_drop = 2'd2;          // chỉ xảy ra khi N_drop = 1
            g_nseq = 2'd2;
          end else begin
            mi = 1;
            have_main = 1'b1;
          end
        end
      end else begin
        mi = 0;
        have_main = 1'b1;
      end

      if (have_main) begin
        g_nseq = 2'(mi + 1);
        if (en[1] && rr[mi][1] == nval[1] - 32'd1) begin
          g_dup = 1'b1;
          gf[nf].seq = sq[mi]; nf++;
          gf[nf].seq = sq[mi]; nf++;
        end else if (en[2] && rr[mi][2] == nval[2] - 32'd1 && !lim(cq[mi+1])) begin
          g_reo = 1'b1;
          g_nseq = 2'(mi + 2);
          gf[nf].seq = sq[mi+1]; nf++;
          gf[nf].seq = sq[mi];   nf++;
        end else if (en[3] && rr[mi][3] == nval[3] - 32'd1 && !payload_empty) begin
          g_cor = 1'b1;
          gf[nf].seq = sq[mi]; gf[nf].corrupt = 1'b1; nf++;
        end else begin
          gf[nf].seq = sq[mi]; nf++;
        end
      end
    end
    g_nf = 3'(nf);
  end

  // ------------------------------------------------------------------------------------------------------------------
  // Thanh ghi nhóm đang xuất (một mục mỗi chu kỳ)
  // ------------------------------------------------------------------------------------------------------------------
  gen_ent_t   G [4];
  logic [2:0] G_n;        // số mục (≥ 1; nhóm noframe = 1 mục)
  logic [2:0] G_i;
  logic       G_v;

  logic last_out, load;
  assign out_valid = G_v;
  assign out_ent   = G[G_i[1:0]];
  assign last_out  = G_v && out_ready && (G_i == G_n - 3'd1);
  assign load      = (st == S_RUN) && !g_end && (!G_v || last_out);
  assign ready     = (st == S_RUN) || (st == S_END);

  always_ff @(posedge clk) begin
    if (rst || flush) begin
      st   <= S_IDLE;
      G_v  <= 1'b0;
      G_i  <= '0;
      G_n  <= '0;
      div_i <= '0;
    end else begin
      if (arm) begin
        st    <= S_DIV;
        div_i <= '0;
        s0    <= seq_start;
        cnt0  <= '0;
        rb0   <= '0;
        G_v   <= 1'b0;
        for (int k = 0; k < 4; k++) drem[k] <= '0;
      end else begin
        case (st)
          S_DIV: begin
            for (int k = 0; k < 4; k++) begin
              logic [32:0] t;
              t = {drem[k][31:0], seq_start[31 - div_i]};
              if (nval[k] != 0 && t >= {1'b0, nval[k]}) t = t - {1'b0, nval[k]};
              drem[k] <= t;
              if (div_i == 6'd31) res[k] <= t[31:0];
            end
            div_i <= div_i + 6'd1;
            if (div_i == 6'd31) st <= S_RUN;
          end
          S_RUN: begin
            if (last_out) G_v <= 1'b0;
            else if (G_v && out_ready) G_i <= G_i + 3'd1;
            if (g_end && (!G_v || last_out)) st <= S_END;
            if (load) begin
              // Nạp nhóm mới, tiến trạng thái.
              G_v <= 1'b1;
              G_i <= '0;
              for (int i = 0; i < 4; i++) G[i] <= gf[i];
              G[0].gstart   <= 1'b1;
              G[0].noframe  <= (g_nf == 3'd0);
              G[0].gframes  <= g_nf;
              G[0].gseqs    <= g_nseq;
              G[0].gdrop    <= g_drop;
              G[0].gdup     <= g_dup;
              G[0].greorder <= g_reo;
              G[0].gcorrupt <= g_cor;
              G_n <= (g_nf == 3'd0) ? 3'd1 : g_nf;
              s0   <= sq[g_nseq];
              cnt0 <= cq[g_nseq];
              rb0  <= rbq[g_nseq];
              for (int k = 0; k < 4; k++) res[k] <= rr[g_nseq][k];
            end
          end
          default: begin
            if (G_v && out_ready) begin
              if (last_out) G_v <= 1'b0;
              else G_i <= G_i + 3'd1;
            end
          end
        endcase
      end
    end
  end

endmodule
