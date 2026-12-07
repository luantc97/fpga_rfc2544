// tp_timebase.sv — Timebase 64 bit ở tb_clk (docs/02 §5, ADR-004). Không đổi khi đổi mode cổng.
module tp_timebase (
  input  logic        tb_clk,
  input  logic        tb_rst,     // đồng bộ, mức cao
  output logic [63:0] tb_now
);
  initial tb_now = '0;
  always_ff @(posedge tb_clk) begin
    if (tb_rst) tb_now <= '0;
    else        tb_now <= tb_now + 64'd1;
  end
endmodule

