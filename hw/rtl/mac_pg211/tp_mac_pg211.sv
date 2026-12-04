// tp_mac_pg211.sv — Adapter C3 ↔ PG211 (40G/50G Ethernet Subsystem) cho bản 40G (DW = 32). ADR-003.
//
// ĐỐI CHIẾU TÀI LIỆU (A4, 04/12/2026, CHƯA KIỂM VỚI IP THẬT, không có Vivado):
//  - PG211 mặc định dùng AXIS 128 bit xếp chồng (straddle, hai khung có thể chung một beat); có tùy chọn "AXI4-Stream
//    256 bit thường cho 40 Gb/s" (tdata[255:0], tkeep[31:0], tlast, tuser). Adapter này yêu cầu chọn tùy chọn 256 bit:
//    khớp thẳng C3 (một khung mỗi beat). PG211 cũng khuyên 256 bit cho speed grade -1. Q-03 (một phần).
//  - ctl_rate_mode = 1 (40G), tĩnh. Mode cố định 40G nên speed_req bỏ qua, speed_act = 40G.
//  - Clock AXIS: tx_clk_out / rx_clk_out. Tần số ở cấu hình 40G 256 bit chưa chắc (bảng trễ PG211 v3.0 ghi 312,5 MHz;
//    256 bit × 156,25 MHz đã đủ 40 Gb/s). Lõi không giả định: PORT_CLK_HZ đo bằng tp_freqmeter, OOC phải chạy ở tần số
//    thật (R-01). Q-26.
//  - tx tuser = 1 ở beat cuối: IP thay beat cuối bằng mã lỗi → adapter giữ 0. tvalid rớt giữa khung là underrun.
//  - "Phải phản ứng ngay khi tx_axis_tready xuống": thanh ghi trong tp_mac_axis_bridge giữ beat, đúng quy tắc AXIS.
//  - rx tuser = 1 ở beat cuối: khung lỗi (FCS, độ dài, mã 64B/66B) → C3 rx_tuser.
//  - Trạng thái: stat_rx_status ("PCS đã căn chỉnh, không hi_ber") → link_up; stat_rx_aligned (mọi lane khóa và căn
//    chỉnh) → block_lock, đúng §8.3. Tên theo tóm tắt tài liệu, cần đối chiếu template khi dựng BD.
//  - FCS: cấu hình ctl_tx_fcs_ins_enable = 1, ctl_rx_delete_fcs = 1. Không thấy điều khiển đệm → adapter tự đệm.
module tp_mac_pg211 #(
  parameter int DW = 32
) (
  input  logic            tx_clk,          // = tx_clk_out của IP
  input  logic            rx_clk,          // = rx_clk_out của IP
  input  logic            rst_async,

  // ---- C3 phía lõi
  output logic            txk_clk,
  input  logic [8*DW-1:0] tx_tdata,
  input  logic [DW-1:0]   tx_tkeep,
  input  logic            tx_tlast,
  input  logic            tx_tvalid,
  output logic            tx_tready,
  output logic            rxk_clk,
  output logic [8*DW-1:0] rx_tdata,
  output logic [DW-1:0]   rx_tkeep,
  output logic            rx_tlast,
  output logic            rx_tvalid,
  output logic            rx_tuser,
  output logic            link_up,
  output logic            block_lock,
  output logic [1:0]      speed_act,
  /* verilator lint_off UNUSEDSIGNAL */
  input  logic [1:0]      speed_req,       // bản 40G chỉ một mode
  /* verilator lint_on UNUSEDSIGNAL */
  input  logic            dp_reset,
  output logic            stat_rx_pause,
  input  logic            pma_loopback,

  // ---- phía IP PG211 (AXIS 256 bit thường)
  output logic [8*DW-1:0] ip_tx_axis_tdata,
  output logic [DW-1:0]   ip_tx_axis_tkeep,
  output logic            ip_tx_axis_tlast,
  output logic            ip_tx_axis_tvalid,
  output logic            ip_tx_axis_tuser,
  input  logic            ip_tx_axis_tready,
  input  logic [8*DW-1:0] ip_rx_axis_tdata,
  input  logic [DW-1:0]   ip_rx_axis_tkeep,
  input  logic            ip_rx_axis_tlast,
  input  logic            ip_rx_axis_tvalid,
  input  logic            ip_rx_axis_tuser,
  input  logic            ip_stat_rx_status,
  input  logic            ip_stat_rx_aligned,
  output logic            ip_tx_reset,
  output logic            ip_rx_reset,
  output logic            ip_ctl_local_loopback,

  output logic            tx_padded
);
  import tp_mac_pkg::*;

  assign txk_clk = tx_clk;
  assign rxk_clk = rx_clk;

  logic rst_req;
  assign rst_req     = rst_async | dp_reset;
  assign ip_tx_reset = rst_req;
  assign ip_rx_reset = rst_req;

  logic tx_rst, rx_rst;
  tp_cdc_sync #(.W(1), .STAGES(3)) u_sync_txrst (.dst_clk(tx_clk), .src_d(rst_req), .dst_q(tx_rst));
  tp_cdc_sync #(.W(1), .STAGES(3)) u_sync_rxrst (.dst_clk(rx_clk), .src_d(rst_req), .dst_q(rx_rst));

  tp_mac_axis_bridge #(.DW(DW)) u_br (
    .txk_clk(tx_clk), .tx_rst,
    .s_tx_tdata(tx_tdata), .s_tx_tkeep(tx_tkeep), .s_tx_tlast(tx_tlast), .s_tx_tvalid(tx_tvalid),
    .s_tx_tready(tx_tready),
    .m_tx_tdata(ip_tx_axis_tdata), .m_tx_tkeep(ip_tx_axis_tkeep), .m_tx_tlast(ip_tx_axis_tlast),
    .m_tx_tvalid(ip_tx_axis_tvalid), .m_tx_tuser(ip_tx_axis_tuser), .m_tx_tready(ip_tx_axis_tready),
    .rxk_clk(rx_clk), .rx_rst,
    .s_rx_tdata(ip_rx_axis_tdata), .s_rx_tkeep(ip_rx_axis_tkeep), .s_rx_tlast(ip_rx_axis_tlast),
    .s_rx_tvalid(ip_rx_axis_tvalid), .s_rx_tuser(ip_rx_axis_tuser),
    .m_rx_tdata(rx_tdata), .m_rx_tkeep(rx_tkeep), .m_rx_tlast(rx_tlast), .m_rx_tvalid(rx_tvalid),
    .m_rx_tuser(rx_tuser),
    .tx_padded
  );

  assign speed_act             = TP_SPEED_40G;
  assign link_up               = ip_stat_rx_status;
  assign block_lock            = ip_stat_rx_aligned;
  assign stat_rx_pause         = 1'b0;
  assign ip_ctl_local_loopback = pma_loopback;
endmodule
