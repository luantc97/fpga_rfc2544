// tp_freqmeter — đo tần số một clock so với tb_clk (docs/02 §5, TX/RX_CLK_MEAS_HZ ở docs/04 §2).
// Đếm chu kỳ meas_clk (bộ đếm Gray qua CDC) trong cửa sổ WIN_TICKS tick tb_clk; meas_hz = số chu kỳ × TB_FREQ_HZ /
// WIN_TICKS. Mặc định WIN_TICKS = TB_FREQ_HZ / 1000 (~1 ms) nên meas_hz = số chu kỳ × 1000 (độ phân giải 1 kHz).
// Không có clock → 0 sau một cửa sổ.
module tp_freqmeter #(
  parameter longint TB_FREQ_HZ = 156_250_000,
  parameter int     WIN_TICKS  = int'(TB_FREQ_HZ / 1000)
) (
  input  logic        tb_clk,
  input  logic        tb_rst,
  input  logic        meas_clk,
  output logic [31:0] meas_hz      // miền tb_clk
);
  localparam int CW = 32;
  // meas_hz = Δ × TB_FREQ_HZ / WIN_TICKS, tính bằng nhân hằng dấu phẩy tĩnh (tránh chia trong phần cứng).
  localparam longint K = ((longint'(TB_FREQ_HZ) <<< 20) + longint'(WIN_TICKS) / 2) / longint'(WIN_TICKS);
  logic [CW-1:0] meas_cnt = '0;
  logic [CW-1:0] cnt_tb;
  logic [CW-1:0] last = '0;
  int            win  = 0;

  always_ff @(posedge meas_clk) meas_cnt <= meas_cnt + 1'b1;
  tp_cdc_gray #(.W(CW)) u_cnt (.src_clk(meas_clk), .src_cnt(meas_cnt), .dst_clk(tb_clk), .dst_cnt(cnt_tb));

  initial meas_hz = '0;
  always_ff @(posedge tb_clk) begin
    if (tb_rst) begin
      win     <= 0;
      meas_hz <= '0;
      last    <= cnt_tb;
    end else if (win == WIN_TICKS - 1) begin
      win     <= 0;
      last    <= cnt_tb;
      meas_hz <= 32'((64'(CW'(cnt_tb - last)) * 64'(K) + 64'(1 << 19)) >> 20);
    end else begin
      win <= win + 1;
    end
  end
endmodule
