// tp_slow_rx_buf — bộ đệm khung lên Linux, commit/hủy ở EOP (docs/02_ARCHITECTURE.md §4.1).
//
// Mọi khung được ghi tạm (đầu ghi `wr` chạy trước đầu đã commit `cm`). Ở beat cuối, classifier cho biết khung có lên
// Linux không (`eop_linux`, cùng chu kỳ với beat cuối):
//   - lên Linux và đủ chỗ cho cả khung → commit (`cm` = `wr`), xung `commit_pulse` (đếm `slow_rx_pkts`);
//   - lên Linux nhưng hết chỗ giữa khung → bỏ cả khung, xung `ovf_pulse` (đếm `slow_rx_overflow`);
//   - không lên Linux → bỏ.
// Phía đọc là AXI4-Stream có tready, chỉ thấy khung đã commit nên không bao giờ đứt tvalid giữa khung do thiếu dữ liệu.
// Dung lượng tính theo beat: DEPTH = SLOW_BYTES / DW mục, mỗi mục một beat.

module tp_slow_rx_buf #(
  parameter int DW         = 8,
  parameter int SLOW_BYTES = 8192
) (
  input  logic            clk,
  input  logic            rst,

  input  logic            in_valid,
  input  logic [8*DW-1:0] in_data,
  input  logic [DW-1:0]   in_keep,
  input  logic            in_last,
  input  logic            eop_linux,     // chỉ xét khi in_valid && in_last

  output logic            commit_pulse,  // tổ hợp, ở chu kỳ beat cuối
  output logic            ovf_pulse,

  output logic [8*DW-1:0] m_tdata,
  output logic [DW-1:0]   m_tkeep,
  output logic            m_tlast,
  output logic            m_tvalid,
  input  logic            m_tready
);

  localparam int DEPTH = SLOW_BYTES / DW;
  localparam int AW    = $clog2(DEPTH);
  localparam int EW    = 8*DW + DW + 1;

  initial begin
    if (DEPTH < 2 || (1 << AW) != DEPTH) $error("tp_slow_rx_buf: SLOW_BYTES/DW phải là lũy thừa của 2 và >= 2");
  end

  logic [EW-1:0] mem [DEPTH];
  logic [AW:0]   wr, cm, rd;
  logic          ovf;          // khung đang ghi đã hết chỗ
  logic          full;
  logic          wen;

  assign full = (wr - rd) == (AW+1)'(DEPTH);
  assign wen  = in_valid && !ovf && !full;

  // Kết quả ở beat cuối (beat cuối cũng phải ghi được thì mới đủ chỗ)
  logic frame_ovf;
  assign frame_ovf    = ovf || full;
  assign commit_pulse = in_valid && in_last && eop_linux && !frame_ovf;
  assign ovf_pulse    = in_valid && in_last && eop_linux &&  frame_ovf;

  always_ff @(posedge clk) begin
    if (wen) mem[wr[AW-1:0]] <= {in_last, in_keep, in_data};
  end

  always_ff @(posedge clk) begin
    if (rst) begin
      wr  <= '0;
      cm  <= '0;
      ovf <= 1'b0;
    end else if (in_valid) begin
      if (in_last) begin
        ovf <= 1'b0;
        if (commit_pulse) begin
          wr <= wr + 1'b1;
          cm <= wr + 1'b1;
        end else begin
          wr <= cm;
        end
      end else begin
        if (wen) wr <= wr + 1'b1;
        else     ovf <= 1'b1;
      end
    end
  end

  // Đọc: thanh ghi đầu ra một mục (FWFT)
  logic          ren;
  logic [EW-1:0] q;
  assign ren = (rd != cm) && (!m_tvalid || m_tready);

  always_ff @(posedge clk) begin
    if (rst) begin
      rd       <= '0;
      m_tvalid <= 1'b0;
    end else begin
      if (ren) rd <= rd + 1'b1;
      if (ren)           m_tvalid <= 1'b1;
      else if (m_tready) m_tvalid <= 1'b0;
    end
    if (ren) q <= mem[rd[AW-1:0]];
  end

  assign {m_tlast, m_tkeep, m_tdata} = q;

endmodule
