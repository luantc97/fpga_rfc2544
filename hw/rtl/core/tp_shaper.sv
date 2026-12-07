// tp_shaper — shaper credit theo byte L1 (docs/02 §3.2, quy tắc T-1, T-2).
//
// Credit lưu ở dạng byte × 2^32. Mỗi chu kỳ (trừ chu kỳ khởi tạo):
//     cur = min(credit + inc, 2·wire);  allow = cur ≥ wire;  credit ← cur − (take ? wire : 0)
// Chu kỳ khởi tạo (chu kỳ start_tb): cur = min(wire + 2·DW, 2·wire), không cộng inc.
// `allow` là tổ hợp từ thanh ghi và `inc`; `take` chỉ được bật khi `allow` = 1.
// Khi `hold` = 1 (ngoài trial) credit giữ nguyên.

module tp_shaper
#(
  parameter int DW = 8
) (
  input  logic        clk,
  input  logic        rst,
  input  logic        init,       // chu kỳ start_tb: nạp credit khởi tạo
  input  logic        hold,       // không cập nhật (trước start hoặc sau khi dừng)
  input  logic [39:0] inc,        // UQ8.32 đang dùng (pha 1 hoặc pha 2)
  input  logic [11:0] wire_bytes, // ip_size + 38
  input  logic        take,       // SOP được nhận trong chu kỳ này
  output logic        allow
);

  import tp_gen_pkg::*;

  logic [CREDIT_W-1:0] credit_q;
  logic [CREDIT_W-1:0] wire_fx, cap_fx, init_fx, sum, cur;

  always_comb begin
    wire_fx = CREDIT_W'(wire_bytes) << FRAC_BITS;
    cap_fx  = wire_fx << 1;
    init_fx = (CREDIT_W'(wire_bytes) + CREDIT_W'(2 * DW)) << FRAC_BITS;
    if (init_fx > cap_fx) init_fx = cap_fx;
    sum = credit_q + CREDIT_W'(inc);
    if (init)             cur = init_fx;
    else if (sum > cap_fx) cur = cap_fx;
    else                  cur = sum;
    allow = (cur >= wire_fx);
  end

  always_ff @(posedge clk) begin
    if (rst) begin
      credit_q <= '0;
    end else if (init || !hold) begin
      credit_q <= take ? (cur - wire_fx) : cur;
    end
  end

endmodule
