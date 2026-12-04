// tp_gen_build — pha build của generator (docs/02 §3.1, docs/03 §4).
//
// Với mỗi mục kế hoạch, tính tổng bù một từng phần của UDP checksum, KHÔNG gồm 8 byte tx_ts:
//     partial = fold(static_sum + seq[31:16] + seq[15:0] + Σ payload)
// `static_sum` (pseudo-header + UDP header + magic + info) do tp_gen tính một lần mỗi trial.
// Payload xorshift được sinh BW byte mỗi chu kỳ (BW/8 bước xorshift nối nhau), nên một gói 1600 B cần 49 chu kỳ
// (BW = 32). Mỗi mục đi qua đường ống tối thiểu 1 chu kỳ, các mục nối tiếp không có chu kỳ rỗng.
//
// Kết quả vào FIFO "show-ahead" DEPTH mục; emitter lấy ở đầu FIFO. Builder chỉ nhận mục mới khi số mục đang giữ
// (trong đường ống + FIFO) < DEPTH.

module tp_gen_build
#(
  parameter int BW    = 32,   // byte payload mỗi chu kỳ (bội của 8)
  parameter int DEPTH = 8
) (
  input  logic        clk,
  input  logic        rst,          // gồm cả xả khi trial kết thúc
  input  logic [10:0] payload_len,  // byte
  input  logic [31:0] static_sum,
  // vào
  input  tp_gen_pkg::gen_ent_t    in_ent,
  input  logic        in_valid,
  output logic        in_ready,
  // FIFO ra
  output tp_gen_pkg::gen_built_t  head,
  output logic        head_valid,
  input  logic        pop
);

  import tp_gen_pkg::*;

  localparam int NW  = BW / 8;      // word xorshift mỗi chu kỳ
  localparam int NH  = BW / 2;      // word 16 bit mỗi chu kỳ
  localparam int CW  = $clog2(1600 / BW + 2);
  localparam int OCW = $clog2(DEPTH + 1);

  // ------------------------------------------------------------------------------------------------------------------
  // S1: sinh chunk payload
  // ------------------------------------------------------------------------------------------------------------------
  logic          v1;
  gen_ent_t      e1;
  logic [63:0]   x1;
  logic [CW-1:0] c1;
  logic [CW-1:0] clast;
  logic          last1;
  logic [OCW-1:0] occ;
  logic          accept;

  always_comb begin
    if (payload_len == 0) clast = '0;
    else                  clast = CW'((32'(payload_len) - 32'd1) / BW);
  end
  assign last1    = (c1 == clast) || e1.noframe;
  assign in_ready = (!v1 || last1) && (occ < OCW'(DEPTH));
  assign accept   = in_valid && in_ready;

  logic [63:0] w [NW];
  logic [7:0]  cb [BW];
  always_comb begin
    logic [63:0] x;
    x = x1;
    for (int i = 0; i < NW; i++) begin
      x = xs_step(x);
      w[i] = x;
    end
    for (int i = 0; i < BW; i++) begin
      int k;
      k = int'(c1) * BW + i;
      cb[i] = (k < int'(payload_len) && !e1.noframe) ? w[i / 8][63 - 8 * (i % 8) -: 8] : 8'h00;
    end
  end

  // ------------------------------------------------------------------------------------------------------------------
  // S2: chunk đã che → S3: tổng chunk → S4: cộng dồn → S5: gập, đẩy FIFO
  // ------------------------------------------------------------------------------------------------------------------
  logic         v2, f2, l2;
  gen_ent_t     e2;
  logic [7:0]   cb2 [BW];
  logic         v3, f3, l3;
  gen_ent_t     e3;
  logic [20:0]  s3;
  logic         v4;
  gen_ent_t     e4;
  logic [26:0]  acc, acc_n;
  logic         v5;
  gen_built_t   b5;
  logic         first1;

  logic [20:0] csum2;
  always_comb begin
    csum2 = '0;
    for (int j = 0; j < NH; j++) csum2 = csum2 + 21'({cb2[2 * j], cb2[2 * j + 1]});
  end
  assign acc_n = (f3 ? 27'd0 : acc) + 27'(s3);

  always_ff @(posedge clk) begin
    if (rst) begin
      v1 <= 1'b0; v2 <= 1'b0; v3 <= 1'b0; v4 <= 1'b0; v5 <= 1'b0;
      first1 <= 1'b0;
      acc <= '0;
    end else begin
      // S1
      if (accept) begin
        v1 <= 1'b1;
        e1 <= in_ent;
        x1 <= xs_state0(in_ent.seq);
        c1 <= '0;
        first1 <= 1'b1;
      end else if (v1 && !last1) begin
        x1 <= w[NW - 1];
        c1 <= c1 + CW'(1);
        first1 <= 1'b0;
      end else if (v1 && last1) begin
        v1 <= 1'b0;
      end
      // S2
      v2 <= v1;
      f2 <= first1;
      l2 <= last1;
      e2 <= e1;
      for (int i = 0; i < BW; i++) cb2[i] <= cb[i];
      // S3
      v3 <= v2;
      f3 <= f2;
      l3 <= l2;
      e3 <= e2;
      s3 <= csum2;
      // S4
      if (v3) acc <= acc_n;
      v4 <= v3 && l3;
      e4 <= e3;
      // S5
      v5 <= v4;
      b5.e <= e4;
      b5.partial <= fold16(32'(static_sum) + 32'(e4.seq[31:16]) + 32'(e4.seq[15:0]) + 32'(acc));
    end
  end

  // ------------------------------------------------------------------------------------------------------------------
  // FIFO show-ahead
  // ------------------------------------------------------------------------------------------------------------------
  localparam int AW = $clog2(DEPTH);
  gen_built_t mem [DEPTH];
  logic [AW:0] wp, rp;

  assign head_valid = (wp != rp);
  assign head       = mem[rp[AW-1:0]];

  always_ff @(posedge clk) begin
    if (rst) begin
      wp  <= '0;
      rp  <= '0;
      occ <= '0;
    end else begin
      if (v5) begin
        mem[wp[AW-1:0]] <= b5;
        wp <= wp + 1'b1;
      end
      if (pop && head_valid) rp <= rp + 1'b1;
      occ <= occ + OCW'(accept) - OCW'(pop && head_valid);
    end
  end

endmodule
