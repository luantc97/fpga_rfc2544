// tp_mac_axis_bridge.sv — Phần chung của adapter MAC (A4, ADR-003): nối C3 (docs/02 §8) với giao diện AXI4-Stream
// "thường" của IP Ethernet (một khung mỗi beat, tkeep liền từ bit 0, tuser = lỗi ở beat cuối). Dùng cho tp_mac_pg292
// (DW = 8) và tp_mac_pg211 (DW = 32, chế độ AXIS 256 bit không xếp chồng).
//
// TX (miền txk_clk):
//  - Một tầng thanh ghi. Beat chỉ vào thanh ghi khi lõi handshake, và giữ nguyên tới khi IP handshake. Vì vậy IP không
//    bao giờ thấy tvalid rút lại trước handshake (Q-21), dù lõi có rút. Không mất thông lượng: s_tready = !o_valid ||
//    m_tready (đường tổ hợp một cổng).
//  - Đệm khung ngắn lên 60 B (cộng FCS của MAC = 64 B trên dây), theo §8.1 "adapter phải bảo đảm khung ra dây ≥ 64 B":
//    byte đệm = 0. Chỉ slow path mới gửi khung < 60 B; khung đo của lõi luôn ≥ 60 B nên đi qua nguyên vẹn.
//  - tuser phía IP luôn 0 (lõi không bao giờ hủy khung). IP coi tvalid rớt giữa khung là underrun (PG292 "Aborting a
//    Transmission"); lõi bảo đảm giữ tvalid từ SOP tới tlast, thanh ghi này không làm thủng chuỗi đó.
//  - Trễ thêm: 1 chu kỳ txk. tx_ts của lõi lấy ở handshake phía lõi, nên lệch cố định so với thời điểm MAC nhận.
//
// RX (miền rxk_clk): một tầng thanh ghi, chép nguyên tdata/tkeep/tlast/tvalid/tuser. IP RX không có tready, C3 RX
// cũng không.

/* verilator lint_off DECLFILENAME */
module tp_mac_axis_bridge #(
  parameter int DW      = 8,
  parameter int MIN_LEN = 60     // byte, không tính FCS
) (
  input  logic            txk_clk,
  input  logic            tx_rst,
  // C3 TX từ lõi
  input  logic [8*DW-1:0] s_tx_tdata,
  input  logic [DW-1:0]   s_tx_tkeep,
  input  logic            s_tx_tlast,
  input  logic            s_tx_tvalid,
  output logic            s_tx_tready,
  // AXIS TX tới IP
  output logic [8*DW-1:0] m_tx_tdata,
  output logic [DW-1:0]   m_tx_tkeep,
  output logic            m_tx_tlast,
  output logic            m_tx_tvalid,
  output logic            m_tx_tuser,
  input  logic            m_tx_tready,

  input  logic            rxk_clk,
  input  logic            rx_rst,
  // AXIS RX từ IP
  input  logic [8*DW-1:0] s_rx_tdata,
  input  logic [DW-1:0]   s_rx_tkeep,
  input  logic            s_rx_tlast,
  input  logic            s_rx_tvalid,
  input  logic            s_rx_tuser,
  // C3 RX tới lõi
  output logic [8*DW-1:0] m_rx_tdata,
  output logic [DW-1:0]   m_rx_tkeep,
  output logic            m_rx_tlast,
  output logic            m_rx_tvalid,
  output logic            m_rx_tuser,

  output logic            tx_padded        // xung 1 chu kỳ khi một khung được đệm (gỡ lỗi)
);
  localparam int CW = $clog2(MIN_LEN + 1) + 1;

  // ---------------------------------------------------------------------------------------------------- TX
  logic [CW-1:0] sent;        // số byte của khung hiện tại đã vào thanh ghi (bão hòa ở MIN_LEN)
  logic          padding;     // đang phát beat đệm toàn 0 sau tlast của lõi
  logic          o_valid;
  logic          o_ready;
  logic          s_acc;

  assign o_ready     = !o_valid || m_tx_tready;
  assign s_tx_tready = o_ready && !padding;
  assign s_acc       = s_tx_tvalid && s_tx_tready;
  assign m_tx_tvalid = o_valid;
  assign m_tx_tuser  = 1'b0;

  function automatic int unsigned popc(input logic [DW-1:0] k);
    int unsigned n = 0;
    for (int i = 0; i < DW; i++) n += int'(k[i]);
    return n;
  endfunction

  function automatic logic [DW-1:0] keep_n(input int unsigned n);   // n bit 1 liên tục từ bit 0
    logic [DW-1:0] k = '0;
    for (int i = 0; i < DW; i++) k[i] = (i < int'(n));
    return k;
  endfunction

  function automatic logic [8*DW-1:0] mask_data(input logic [8*DW-1:0] d, input logic [DW-1:0] k);
    logic [8*DW-1:0] r;
    for (int i = 0; i < DW; i++) r[8*i +: 8] = k[i] ? d[8*i +: 8] : 8'h00;
    return r;
  endfunction

  always_ff @(posedge txk_clk) begin
    tx_padded <= 1'b0;
    if (tx_rst) begin
      o_valid <= 1'b0;
      padding <= 1'b0;
      sent    <= '0;
      m_tx_tdata <= '0;
      m_tx_tkeep <= '0;
      m_tx_tlast <= 1'b0;
    end else if (o_ready) begin
      if (padding) begin
        // beat đệm toàn 0
        m_tx_tdata <= '0;
        o_valid    <= 1'b1;
        if (int'(sent) + DW >= MIN_LEN) begin
          m_tx_tkeep <= keep_n(MIN_LEN - int'(sent));
          m_tx_tlast <= 1'b1;
          padding    <= 1'b0;
          sent       <= '0;
        end else begin
          m_tx_tkeep <= '1;
          m_tx_tlast <= 1'b0;
          sent       <= CW'(int'(sent) + DW);
        end
      end else if (s_acc) begin
        automatic int unsigned n   = popc(s_tx_tkeep);
        automatic int unsigned tot = int'(sent) + n;
        o_valid <= 1'b1;
        if (!s_tx_tlast) begin
          m_tx_tdata <= s_tx_tdata;
          m_tx_tkeep <= s_tx_tkeep;
          m_tx_tlast <= 1'b0;
          sent       <= (tot >= MIN_LEN) ? CW'(MIN_LEN) : CW'(tot);
        end else if (tot >= MIN_LEN) begin
          m_tx_tdata <= s_tx_tdata;          // khung đủ dài: đi nguyên
          m_tx_tkeep <= s_tx_tkeep;
          m_tx_tlast <= 1'b1;
          sent       <= '0;
        end else if (int'(sent) + DW >= MIN_LEN) begin
          // đệm trong cùng beat: byte ngoài tkeep của lõi là rác, phải xóa về 0
          m_tx_tdata <= mask_data(s_tx_tdata, s_tx_tkeep);
          m_tx_tkeep <= keep_n(MIN_LEN - int'(sent));
          m_tx_tlast <= 1'b1;
          sent       <= '0;
          tx_padded  <= 1'b1;
        end else begin
          // cần thêm beat: beat này thành beat đầy, rồi phát beat đệm
          m_tx_tdata <= mask_data(s_tx_tdata, s_tx_tkeep);
          m_tx_tkeep <= '1;
          m_tx_tlast <= 1'b0;
          sent       <= CW'(int'(sent) + DW);
          padding    <= 1'b1;
          tx_padded  <= 1'b1;
        end
      end else begin
        o_valid <= 1'b0;
      end
    end
  end

  // ---------------------------------------------------------------------------------------------------- RX
  always_ff @(posedge rxk_clk) begin
    if (rx_rst) begin
      m_rx_tvalid <= 1'b0;
      m_rx_tdata  <= '0;
      m_rx_tkeep  <= '0;
      m_rx_tlast  <= 1'b0;
      m_rx_tuser  <= 1'b0;
    end else begin
      m_rx_tvalid <= s_rx_tvalid;
      m_rx_tdata  <= s_rx_tdata;
      m_rx_tkeep  <= s_rx_tkeep;
      m_rx_tlast  <= s_rx_tlast;
      m_rx_tuser  <= s_rx_tuser && s_rx_tlast;
    end
  end
endmodule
