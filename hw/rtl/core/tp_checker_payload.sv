// tp_checker_payload — so payload theo luồng với xorshift64 của seq (03 §5, 02 §4.3 C-10).
//
// Payload bắt đầu ở byte P = 58 (v4) / 78 (v6). Với beat k (byte kDW … kDW+DW−1), vị trí i trong beat ứng với
// word thứ ((o + i) >> 3) tính từ word gốc của beat, byte trong word = (o + i) & 7, với o = (−P) mod 8.
// Mỗi beat cần NS = DW/8 + 1 word liên tiếp:
//   - beat đầu có payload (k0 = P / DW): word chỉ số âm bỏ qua; c = ceil((P mod DW)/8) slot đầu không dùng,
//     slot s ≥ c là x_(s−c) = step^(s−c+1)(state0);
//   - các beat sau: slot s = step^s(base), base = slot cuối của beat trước.
// `bad` là tổ hợp: lỗi tích lũy từ đầu khung tới beat hiện tại (kể cả beat này). Chỉ có nghĩa với gói test và khi
// độ dài khung khớp header (checker kiểm độ dài riêng).

module tp_checker_payload
  import tp_rx_pkg::*;
#(
  parameter int DW  = 8,
  parameter int BIW = 16
) (
  input  logic            clk,
  input  logic            valid,
  input  logic [8*DW-1:0] data,
  input  logic [DW-1:0]   keep,
  input  logic            last,
  input  logic [BIW-1:0]  bidx,
  input  logic            v6,
  input  logic [31:0]     seq,
  output logic            bad
);

  localparam int NS = DW / 8 + 1;

  localparam int P4 = V4_PAYLOAD_OFF, P6 = V6_PAYLOAD_OFF;
  localparam int K4 = P4 / DW,        K6 = P6 / DW;
  localparam int R4 = P4 % DW,        R6 = P6 % DW;
  localparam int C4 = (R4 + 7) / 8,   C6 = (R6 + 7) / 8;
  localparam int O4 = (8 - P4 % 8) % 8, O6 = (8 - P6 % 8) % 8;

  logic [63:0] base;
  logic        acc;

  logic [63:0] cw [NS];   // x_0 … x_(NS-1) từ state0
  logic [63:0] dw_ [NS];  // step^0 … step^(NS-1) của base
  always_comb begin
    cw[0]  = xs_step(xs_state0(seq));
    dw_[0] = base;
    for (int j = 1; j < NS; j++) begin
      cw[j]  = xs_step(cw[j-1]);
      dw_[j] = xs_step(dw_[j-1]);
    end
  end

  logic        first, later;
  logic [63:0] slot [NS];
  logic        bad_now;
  always_comb begin
    int r, o, c;
    first = v6 ? (bidx == BIW'(K6)) : (bidx == BIW'(K4));
    later = v6 ? (bidx >  BIW'(K6)) : (bidx >  BIW'(K4));
    r = v6 ? R6 : R4;
    o = v6 ? O6 : O4;
    c = v6 ? C6 : C4;
    for (int s = 0; s < NS; s++) begin
      if (!first)      slot[s] = dw_[s];
      else if (s >= c) slot[s] = cw[s - c];
      else             slot[s] = '0;
    end
    bad_now = 1'b0;
    for (int i = 0; i < DW; i++) begin
      logic [63:0] w;
      logic [7:0]  e;
      w = slot[(o + i) >> 3];
      e = w[63 - 8*((o + i) & 7) -: 8];
      if (keep[i] && (later || (first && i >= r)) && data[8*i +: 8] != e) bad_now = 1'b1;
    end
    bad = ((bidx == '0) ? 1'b0 : acc) | bad_now;
  end

  always_ff @(posedge clk) begin
    if (valid) begin
      acc <= last ? 1'b0 : bad;
      if (first || later) base <= slot[NS-1];
    end
  end

endmodule
