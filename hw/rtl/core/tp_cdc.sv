// tp_cdc.sv — Các khối chuyển miền clock dùng trong lõi (A4). docs/02_ARCHITECTURE.md §2 "Quy tắc CDC".
//
//  tp_cdc_sync   mỗi bit đồng bộ STAGES tầng (mức tĩnh hoặc đổi chậm; KHÔNG dùng cho bus nhiều bit có nghĩa chung,
//                trừ khi là mã Gray).
//  tp_cdc_pulse  xung 1 chu kỳ ở miền nguồn → xung 1 chu kỳ ở miền đích (qua bit đảo). Hai xung cách nhau ít hơn
//                ~3 chu kỳ miền chậm hơn có thể gộp; nơi dùng bảo đảm khoảng cách (lệnh từ phần mềm).
//  tp_cdc_gray   bộ đếm W bit tăng tối đa 1 mỗi chu kỳ nguồn → giá trị ở miền đích (mã Gray, lệch ≤ 1 bước).
//  tp_cdc_bus    bus W bit qua bắt tay req/ack (bit đảo): dữ liệu giữ yên ở thanh ghi nguồn tới khi đích chụp xong.
//
// Mọi flip-flop của kênh CDC có giá trị khởi động xác định (bài học dự án cũ, R-05). Định nghĩa TP_XPM khi build bằng
// Vivado (hoặc mô phỏng xsim với XPM thật): tầng đồng bộ dùng xpm_cdc_single / xpm_cdc_array_single. Không định nghĩa:
// mô hình hành vi tương đương (Verilator). Ràng buộc XDC (set_max_delay -datapath_only có -from và -to, set_bus_skew cho
// Gray) do script của board sinh theo tên instance `u_sync*`, xem hw/rtl/core/tp_integration.md §CDC.

/* verilator lint_off DECLFILENAME */
// -------------------------------------------------------------------------------------------------------------------
module tp_cdc_sync #(
  parameter int W      = 1,
  parameter int STAGES = 2,
  parameter bit GRAY   = 0    // 1: bus mã Gray (Vivado dùng xpm_cdc_array_single kèm set_bus_skew)
) (
  input  logic         dst_clk,
  input  logic [W-1:0] src_d,     // ra từ một flip-flop ở miền nguồn
  output logic [W-1:0] dst_q
);
`ifdef TP_XPM
  if (W == 1) begin : g_single
    xpm_cdc_single #(.DEST_SYNC_FF(STAGES), .INIT_SYNC_FF(1), .SRC_INPUT_REG(0), .SIM_ASSERT_CHK(1))
      u_sync (.src_clk(1'b0), .src_in(src_d[0]), .dest_clk(dst_clk), .dest_out(dst_q[0]));
  end else begin : g_array
    xpm_cdc_array_single #(.DEST_SYNC_FF(STAGES), .INIT_SYNC_FF(1), .SRC_INPUT_REG(0), .SIM_ASSERT_CHK(1),
                           .WIDTH(W))
      u_sync (.src_clk(1'b0), .src_in(src_d), .dest_clk(dst_clk), .dest_out(dst_q));
  end
`else
  (* ASYNC_REG = "TRUE" *) logic [W-1:0] u_sync_ff [STAGES] = '{default: '0};
  always_ff @(posedge dst_clk) begin
    u_sync_ff[0] <= src_d;
    for (int i = 1; i < STAGES; i++) u_sync_ff[i] <= u_sync_ff[i-1];
  end
  assign dst_q = u_sync_ff[STAGES-1];
  wire unused_gray = GRAY;
`endif
endmodule

// -------------------------------------------------------------------------------------------------------------------
module tp_cdc_pulse (
  input  logic src_clk,
  input  logic src_pulse,
  input  logic dst_clk,
  output logic dst_pulse
);
  logic src_tgl = 1'b0;
  logic dst_tgl_s;
  logic dst_tgl_q = 1'b0;
  always_ff @(posedge src_clk) if (src_pulse) src_tgl <= ~src_tgl;
  tp_cdc_sync #(.W(1)) u_sync (.dst_clk(dst_clk), .src_d(src_tgl), .dst_q(dst_tgl_s));
  always_ff @(posedge dst_clk) dst_tgl_q <= dst_tgl_s;
  assign dst_pulse = dst_tgl_s ^ dst_tgl_q;
endmodule

// -------------------------------------------------------------------------------------------------------------------
module tp_cdc_gray #(
  parameter int W = 64
) (
  input  logic         src_clk,
  input  logic [W-1:0] src_cnt,     // bộ đếm nhị phân, tăng tối đa 1 mỗi chu kỳ src_clk
  input  logic         dst_clk,
  output logic [W-1:0] dst_cnt      // giá trị ở miền đích, đơn điệu, trễ 3 chu kỳ đích
);
  logic [W-1:0] src_gray = '0;
  logic [W-1:0] dst_gray;
  logic [W-1:0] bin;
  always_ff @(posedge src_clk) src_gray <= src_cnt ^ (src_cnt >> 1);
  tp_cdc_sync #(.W(W), .GRAY(1)) u_sync (.dst_clk(dst_clk), .src_d(src_gray), .dst_q(dst_gray));
  always_comb begin
    bin[W-1] = dst_gray[W-1];
    for (int i = W - 2; i >= 0; i--) bin[i] = bin[i+1] ^ dst_gray[i];
  end
  initial dst_cnt = '0;
  always_ff @(posedge dst_clk) dst_cnt <= bin;
endmodule

// -------------------------------------------------------------------------------------------------------------------
// Bắt tay 4 pha rút gọn (bit đảo): src_send khi !src_busy chụp src_data và gửi; đích phát dst_valid 1 chu kỳ kèm
// dst_data (giữ nguyên tới lần sau). src_busy = 1 tới khi đích đã chụp và báo lại. Gửi khi bận bị bỏ qua: nơi dùng
// tự giữ cờ "còn thay đổi chưa gửi" (xem tp_regs).
module tp_cdc_bus #(
  parameter int W = 32
) (
  input  logic         src_clk,
  input  logic         src_send,
  input  logic [W-1:0] src_data,
  output logic         src_busy,
  input  logic         dst_clk,
  output logic         dst_valid,
  output logic [W-1:0] dst_data
);
  logic [W-1:0] u_hold = '0;          // đường CDC: u_hold → dst_data (set_max_delay -datapath_only)
  logic         req_tgl = 1'b0;
  logic         ack_s;
  logic         dst_req_s;
  logic         dst_req_q = 1'b0;
  logic         ack_tgl = 1'b0;

  always_ff @(posedge src_clk) begin
    if (src_send && !src_busy) begin
      u_hold  <= src_data;
      req_tgl <= ~req_tgl;
    end
  end
  tp_cdc_sync #(.W(1)) u_sync_ack (.dst_clk(src_clk), .src_d(ack_tgl), .dst_q(ack_s));
  assign src_busy = (req_tgl != ack_s);

  tp_cdc_sync #(.W(1)) u_sync_req (.dst_clk(dst_clk), .src_d(req_tgl), .dst_q(dst_req_s));
  initial dst_data = '0;
  always_ff @(posedge dst_clk) begin
    dst_req_q <= dst_req_s;
    dst_valid <= 1'b0;
    if (dst_req_s != dst_req_q) begin
      dst_data  <= u_hold;
      dst_valid <= 1'b1;
      ack_tgl   <= dst_req_s;
    end
  end
endmodule
