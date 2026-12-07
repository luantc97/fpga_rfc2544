// tp_mac_pg292.sv — Adapter C3 ↔ PG292 (1G/10G/25G Ethernet Subsystem, lõi MAC+PCS/PMA 64 bit, AXI4-Stream) cho bản
// 10G (DW = 8). ADR-003. Phần dữ liệu dùng tp_mac_axis_bridge.
//
// ĐỐI CHIẾU TÀI LIỆU (A4, 04/12/2026, chưa có Vivado nên CHƯA KIỂM VỚI IP THẬT):
//  - Tên cổng IP theo PG292 3.0 (docs.amd.com): tx_axis_tdata/tkeep/tlast/tvalid/tuser/tready, rx_axis_tdata/tkeep/
//    tlast/tvalid/tuser, stat_rx_status, stat_rx_block_lock, ctl_local_loopback, tx_clk_out, rx_clk_out. Wrapper sinh
//    ra có thể thêm hậu tố _0: board nối theo template instantiation của IP. Ở đây cổng phía IP mang tiền tố ip_.
//  - tx_axis_tuser = 1 cùng tlast là hủy khung; tvalid rớt giữa khung là underrun ngầm (khung bị đánh lỗi). Adapter
//    giữ tuser = 0, và tvalid liền từ SOP tới tlast (lõi bảo đảm, xem tp_mac_axis_bridge).
//  - rx_axis_tuser = 1 ở beat cuối khi lỗi FCS / quá dài / quá ngắn → C3 rx_tuser.
//  - Clock: tx_clk_out / rx_clk_out = 156,25 MHz ở 10G 64 bit, 125 MHz ở 1G (PG292 "AXI4-Stream Clocks and Resets").
//    Board nối txk_clk/rxk_clk của lõi vào chính các clock này (ở chế độ không FIFO RX: rx_core_clk = rx_clk_out).
//  - 1G: stat_rx_block_lock không hợp lệ ở 1G (PG292) → block_lock lấy từ stat_rx_status khi speed_act = 1G.
//  - Đổi mode 1G/10G (Q-01): PG292 có tùy chọn "Runtime Switch 1G/10G" nhưng cách điều khiển chưa rõ (example design
//    có GPIO mode_change / core_speed; có thanh ghi STAT_CORE_SPEED_REG 0x0180). Adapter chỉ chuyển tiếp:
//    ip_core_speed (trạng thái, mã PG292 01 = 1G, 10 = 10G) → speed_act; speed_req → ip_core_speed_req (cùng mã).
//    Việc thực sự cấu hình IP nằm ở macdrv/pg292 (A5) qua AXI-Lite của IP. Xem Q-46.
//  - Ở 1G giao diện có còn 64 bit và tready có điều nhịp không (Q-02): chưa tìm thấy trong tài liệu đã đọc. Adapter
//    không phụ thuộc: lõi luôn tôn trọng tready; shaper tính theo PORT_CLK_HZ đo được.
//  - Đệm khung ngắn: không tìm thấy điều khiển pad của PG292 → adapter tự đệm lên 60 B (tp_mac_axis_bridge).
//  - FCS: IP phải cấu hình ctl_tx_fcs_ins_enable = 1 và ctl_rx_delete_fcs = 1 (C3: khung không có FCS). Ghi ở
//    hw/rtl/mac_pg292/README.md cho người dựng BD.
//  - stat_rx_pause: chưa thấy cổng tương ứng → 0 (C3 cho phép; lõi đếm PAUSE theo EtherType).
module tp_mac_pg292 #(
  parameter int DW = 8
) (
  // clock/reset phía IP (board nối)
  input  logic            tx_clk,          // = tx_clk_out của IP
  input  logic            rx_clk,          // = rx_clk_out (hoặc rx_core_clk) của IP
  input  logic            rst_async,       // reset board, mức cao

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
  input  logic [1:0]      speed_req,
  input  logic            dp_reset,
  output logic            stat_rx_pause,
  input  logic            pma_loopback,

  // ---- phía IP PG292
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
  input  logic            ip_stat_rx_block_lock,
  input  logic [1:0]      ip_core_speed,       // mã PG292: 01 = 1G, 10 = 10G (Q-46)
  output logic [1:0]      ip_core_speed_req,   // cùng mã
  output logic            ip_tx_reset,         // tới tx_reset của IP (mức cao)
  output logic            ip_rx_reset,         // tới rx_reset của IP
  output logic            ip_ctl_local_loopback,

  output logic            tx_padded
);
  import tp_mac_pkg::*;

  assign txk_clk = tx_clk;
  assign rxk_clk = rx_clk;

  // dp_reset (lõi, mức tĩnh) + reset board → reset IP và reset đồng bộ cho thanh ghi adapter.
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

  // Tín hiệu bên cạnh: lõi tự đồng bộ (Q-41), ở đây chỉ đổi mã.
  always_comb begin
    unique case (ip_core_speed)
      2'b01:   speed_act = TP_SPEED_1G;
      2'b10:   speed_act = TP_SPEED_10G;
      default: speed_act = TP_SPEED_10G;   // 00 = 25G / 11: không dùng trong dự án
    endcase
    ip_core_speed_req = (speed_req == TP_SPEED_1G) ? 2'b01 : 2'b10;
  end
  assign link_up               = ip_stat_rx_status;
  assign block_lock            = (speed_act == TP_SPEED_1G) ? ip_stat_rx_status : ip_stat_rx_block_lock;
  assign stat_rx_pause         = 1'b0;
  assign ip_ctl_local_loopback = pma_loopback;   // IP chỉ cho đổi khi đang reset; macdrv lo trình tự
endmodule
