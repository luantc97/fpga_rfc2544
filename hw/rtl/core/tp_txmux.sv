// tp_txmux — chọn nguồn TX: generator hoặc slow path (docs/02 §3.4, REQ-029).
//
// - Chuyển nguồn chỉ ở ranh giới gói; khi rảnh, slow path được ưu tiên.
// - Không có skid buffer: tready của MAC đi thẳng về nguồn đang được chọn, nên handshake SOP của generator đúng là
//   chu kỳ MAC nhận SOP (bài học I-13).
// - Khi một nguồn đã trình SOP (tvalid = 1) mà MAC chưa nhận, nguồn đó được giữ tới khi handshake để dữ liệu trên
//   bus không đổi. Ngoại lệ: nếu chính nguồn đó hạ tvalid trước handshake (generator khi trial dừng) thì nhả ra.
// - Nguồn slow phải đến từ FIFO ở chế độ packet (không đứt tvalid giữa khung). Mux không làm mất hay cắt khung.
// - Đếm slow_tx_pkts (tlast của slow) và slow_tx_bytes (byte theo tkeep).

module tp_txmux #(
  parameter int DW = 8
) (
  input  logic            clk,
  input  logic            rst,
  // generator
  input  logic [8*DW-1:0] g_tdata,
  input  logic [DW-1:0]   g_tkeep,
  input  logic            g_tlast,
  input  logic            g_tvalid,
  output logic            g_tready,
  // slow path
  input  logic [8*DW-1:0] s_tdata,
  input  logic [DW-1:0]   s_tkeep,
  input  logic            s_tlast,
  input  logic            s_tvalid,
  output logic            s_tready,
  // tới adapter MAC (C3)
  output logic [8*DW-1:0] m_tdata,
  output logic [DW-1:0]   m_tkeep,
  output logic            m_tlast,
  output logic            m_tvalid,
  input  logic            m_tready,
  // bộ đếm (04 §3.1)
  input  logic            cnt_clear,
  output logic [63:0]     slow_tx_pkts,
  output logic [63:0]     slow_tx_bytes
);

  // inpkt = đã nhận SOP, chưa nhận tlast; hold_q = chu kỳ trước đã trình SOP mà MAC chưa nhận.
  logic inpkt, hold_q, locked, sel_slow_q, sel_slow;

  assign locked   = inpkt || hold_q;
  assign sel_slow = locked ? sel_slow_q : s_tvalid;

  assign m_tdata  = sel_slow ? s_tdata  : g_tdata;
  assign m_tkeep  = sel_slow ? s_tkeep  : g_tkeep;
  assign m_tlast  = sel_slow ? s_tlast  : g_tlast;
  assign m_tvalid = sel_slow ? s_tvalid : g_tvalid;
  assign s_tready = sel_slow  && m_tready;
  assign g_tready = !sel_slow && m_tready;

  logic hs;
  assign hs = m_tvalid && m_tready;

  function automatic logic [$clog2(DW+1)-1:0] popcnt(input logic [DW-1:0] k);
    logic [$clog2(DW+1)-1:0] n;
    n = '0;
    for (int i = 0; i < DW; i++) n = n + {{($clog2(DW+1)-1){1'b0}}, k[i]};
    popcnt = n;
  endfunction

  always_ff @(posedge clk) begin
    if (rst) begin
      inpkt      <= 1'b0;
      hold_q     <= 1'b0;
      sel_slow_q <= 1'b0;
    end else begin
      if (hs) inpkt <= !m_tlast;
      hold_q     <= m_tvalid && !hs && !inpkt;
      sel_slow_q <= sel_slow;
    end
  end

  always_ff @(posedge clk) begin
    if (rst || cnt_clear) begin
      slow_tx_pkts  <= '0;
      slow_tx_bytes <= '0;
    end else if (hs && sel_slow) begin
      slow_tx_bytes <= slow_tx_bytes + 64'(popcnt(m_tkeep));
      if (m_tlast) slow_tx_pkts <= slow_tx_pkts + 64'd1;
    end
  end

endmodule
