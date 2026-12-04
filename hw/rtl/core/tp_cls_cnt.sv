// tp_cls_cnt — bộ đếm phân loại RX 64 bit và shadow (docs/04_REGISTER_MAP.md §3.2, §3.4).
//
// Mỗi khung cập nhật bộ đếm trong đúng một chu kỳ (chu kỳ bản ghi của tp_cls). `snap` chép giá trị sau cập nhật của
// chu kỳ đó vào shadow; `clear` xóa (thắng cập nhật cùng chu kỳ). Đọc shadow qua `rd_addr` (offset byte trong khối cổng).

module tp_cls_cnt
  import tp_rx_pkg::*;
  import tp_regs_pkg::*;
(
  input  logic        clk,
  input  logic        rst,

  input  logic        rec_valid,
  input  cat_e        rec_cat,
  input  logic        slow_commit,
  input  logic        slow_ovf,

  input  logic        snap,
  input  logic        clear,

  input  logic [15:0] rd_addr,
  output logic [63:0] rd_data,
  output logic        rd_hit
);

  localparam int N = 13;
  // Thứ tự = thứ tự địa chỉ 0x300 … 0x360
  localparam int I_RX_TOTAL = 0, I_RX_ERR = 1, I_PAUSE = 2, I_CTRL = 3, I_MAC_MISMATCH = 4, I_FRAG = 5,
                 I_IP_OPT = 6, I_WRONG_PORT = 7, I_BAD_MAGIC = 8, I_OTHER = 9, I_TEST = 10, I_SLOW_PKTS = 11,
                 I_SLOW_OVF = 12;

  logic [63:0] cnt [N];
  logic [63:0] shd [N];
  logic [N-1:0] inc;

  always_comb begin
    inc = '0;
    if (rec_valid) begin
      inc[I_RX_TOTAL] = 1'b1;
      case (rec_cat)
        CAT_RX_ERR:       inc[I_RX_ERR]       = 1'b1;
        CAT_PAUSE:        inc[I_PAUSE]        = 1'b1;
        CAT_MAC_MISMATCH: inc[I_MAC_MISMATCH] = 1'b1;
        CAT_CTRL:         inc[I_CTRL]         = 1'b1;
        CAT_FRAG:         inc[I_FRAG]         = 1'b1;
        CAT_IP_OPT:       inc[I_IP_OPT]       = 1'b1;
        CAT_WRONG_PORT:   inc[I_WRONG_PORT]   = 1'b1;
        CAT_BAD_MAGIC:    inc[I_BAD_MAGIC]    = 1'b1;
        CAT_TEST:         inc[I_TEST]         = 1'b1;
        default:          inc[I_OTHER]        = 1'b1;
      endcase
    end
    if (slow_commit) inc[I_SLOW_PKTS] = 1'b1;
    if (slow_ovf)    inc[I_SLOW_OVF]  = 1'b1;
  end

  always_ff @(posedge clk) begin
    for (int i = 0; i < N; i++) begin
      logic [63:0] nx;
      nx = cnt[i] + 64'(inc[i]);
      if (rst || clear) cnt[i] <= '0;
      else              cnt[i] <= nx;
      if (rst)       shd[i] <= '0;
      else if (snap) shd[i] <= nx;
    end
  end

  always_comb begin
    rd_data = '0;
    rd_hit  = 1'b0;
    if (rd_addr >= P_RX_TOTAL_LO && rd_addr <= P_SLOW_RX_OVERFLOW_LO && rd_addr[2:0] == 3'b000) begin
      rd_hit  = 1'b1;
      rd_data = shd[4'((rd_addr - P_RX_TOTAL_LO) >> 3)];
    end
  end

endmodule
