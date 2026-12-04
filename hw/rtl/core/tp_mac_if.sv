// tp_mac_if.sv — Hợp đồng C3: giao diện lõi ↔ adapter MAC (docs/02_ARCHITECTURE.md §8).
// Phiên bản hợp đồng: C3 v1.0. Chủ sở hữu: A4. Bên dùng: A2 (TX), A3 (RX), adapter tp_mac_pg292 / tp_mac_pg211,
// mô hình tp_mac_model (chỉ mô phỏng).
//
// Hai cách dùng, cùng tên tín hiệu như §8:
//   1. Cổng phẳng (khuyến nghị cho module lõi, vì tp_rx/tp_gen khai báo cổng phẳng): đúng tên tx_* / rx_* / tín hiệu
//      bên cạnh như bảng dưới. tp_mac_model và các adapter dùng cổng phẳng với đúng các tên này.
//   2. Interface `tp_mac_if #(DW)` với modport: tiện nối trong testbench / tp_port.
//
// Bảng tín hiệu (mỗi cổng):
//   TX (lõi → adapter), miền txk_clk                      | RX (adapter → lõi), miền rxk_clk
//   tx_tdata  [8*DW-1:0]  byte 0 khung ở [7:0]             | rx_tdata  [8*DW-1:0]
//   tx_tkeep  [DW-1:0]    toàn 1 trừ beat cuối; beat cuối  | rx_tkeep  [DW-1:0]   như TX
//                         là dãy 1 liên tục từ bit 0       | rx_tlast
//   tx_tlast              beat cuối khung                  | rx_tvalid  CÓ THỂ ngắt quãng trong khung; không có tready
//   tx_tvalid             từ SOP tới tlast giữ liên tục 1  | rx_tuser   1 ở beat cuối = khung lỗi (FCS, mã sai, quá dài)
//   tx_tready             do adapter; xuống bất kỳ lúc nào |
//   Khung TX không FCS, không preamble, 60…1614 B; một khung mỗi beat tối đa (không xếp chồng).
//   Byte ngoài tkeep trên RX có thể là rác; lõi phải bỏ qua.
//
//   Tín hiệu bên cạnh (§8.3):
//   link_up, block_lock   adapter → lõi   trạng thái link (40G: block_lock = mọi lane khóa và căn chỉnh)
//   speed_act[1:0]        adapter → lõi   mode thực tế (TP_SPEED_*)
//   speed_req[1:0]        lõi → adapter   mode yêu cầu (bản 10G)
//   dp_reset              lõi → adapter   giữ datapath cổng ở reset khi đổi mode
//   stat_rx_pause         adapter → lõi   xung khi MAC nhận PAUSE (0 nếu IP không có)
//   pma_loopback          lõi → adapter   dự trữ (loopback thường điều khiển qua thanh ghi IP từ macdrv)
//
// Miền clock của tín hiệu bên cạnh: §8.3 chưa nêu (Q-20). Quy ước đề xuất, lõi dùng cho tới khi có trả lời: lõi coi
// mọi tín hiệu bên cạnh adapter → lõi là bất đồng bộ và tự đồng bộ 2 tầng trước khi dùng; tín hiệu lõi → adapter
// (speed_req, dp_reset, pma_loopback) là mức tĩnh, đổi hiếm, adapter tự đồng bộ sang miền của IP.
//
// TX ở SOP (Q-21): "tvalid liên tục từ SOP tới tlast" tính từ chu kỳ handshake của beat SOP. Trước handshake SOP, lõi
// được rút tvalid (generator làm vậy khi trial dừng đúng lúc MAC chưa nhận). tp_mac_model chấp nhận và đếm
// sop_withdraw; adapter phải bảo đảm IP thật không thấy một khung dở.

/* verilator lint_off DECLFILENAME */
package tp_mac_pkg;
  // Mã mode của speed_act / speed_req (= PORT_SPEED_REQ/ACT trong C2).
  localparam logic [1:0] TP_SPEED_1G  = 2'd0;
  localparam logic [1:0] TP_SPEED_10G = 2'd1;
  localparam logic [1:0] TP_SPEED_40G = 2'd2;

  // Độ dài khung AXIS (byte, không FCS) lõi được phát.
  localparam int unsigned TP_FRAME_MIN = 60;
  localparam int unsigned TP_FRAME_MAX = 1614;

  // Phần thêm trên dây mỗi khung: FCS 4 + preamble/SFD 8 + IFG 12; khung ra dây tối thiểu 64 B gồm FCS.
  localparam int unsigned TP_WIRE_FCS      = 4;
  localparam int unsigned TP_WIRE_OVERHEAD = 20;
  localparam int unsigned TP_WIRE_MIN      = 64;

  // Số byte dây của một khung AXIS dài len byte (đệm tới 64 B gồm FCS).
  function automatic int unsigned tp_wire_bytes(input int unsigned len);
    int unsigned l = len + TP_WIRE_FCS;
    if (l < TP_WIRE_MIN) l = TP_WIRE_MIN;
    return l + TP_WIRE_OVERHEAD;
  endfunction
endpackage
/* verilator lint_on DECLFILENAME */

interface tp_mac_if #(
  parameter int DW = 8   // byte mỗi beat: 8 (bản 10G) hoặc 32 (bản 40G)
);
  // TX, miền txk_clk
  logic [8*DW-1:0] tx_tdata;
  logic [DW-1:0]   tx_tkeep;
  logic            tx_tlast;
  logic            tx_tvalid;
  logic            tx_tready;
  // RX, miền rxk_clk
  logic [8*DW-1:0] rx_tdata;
  logic [DW-1:0]   rx_tkeep;
  logic            rx_tlast;
  logic            rx_tvalid;
  logic            rx_tuser;
  // Bên cạnh
  logic            link_up;
  logic            block_lock;
  logic [1:0]      speed_act;
  logic [1:0]      speed_req;
  logic            dp_reset;
  logic            stat_rx_pause;
  logic            pma_loopback;

  // Phía lõi (tp_port / tp_gen / tp_rx).
  modport core (
    output tx_tdata, tx_tkeep, tx_tlast, tx_tvalid, input tx_tready,
    input  rx_tdata, rx_tkeep, rx_tlast, rx_tvalid, rx_tuser,
    input  link_up, block_lock, speed_act, stat_rx_pause,
    output speed_req, dp_reset, pma_loopback
  );
  // Phía adapter MAC (tp_mac_pg292, tp_mac_pg211, tp_mac_model).
  modport mac (
    input  tx_tdata, tx_tkeep, tx_tlast, tx_tvalid, output tx_tready,
    output rx_tdata, rx_tkeep, rx_tlast, rx_tvalid, rx_tuser,
    output link_up, block_lock, speed_act, stat_rx_pause,
    input  speed_req, dp_reset, pma_loopback
  );
  // Chỉ quan sát (checker, monitor).
  modport mon (
    input tx_tdata, tx_tkeep, tx_tlast, tx_tvalid, tx_tready,
    input rx_tdata, rx_tkeep, rx_tlast, rx_tvalid, rx_tuser,
    input link_up, block_lock, speed_act, speed_req, dp_reset, stat_rx_pause, pma_loopback
  );
endinterface
