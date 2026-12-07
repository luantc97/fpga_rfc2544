// tp_trial_port.sv — Phần trial ở mỗi cổng: chuyển lệnh của tp_trial (tb_clk) sang txk_clk cho tp_gen và báo xong về.
// Giao diện phía tp_gen theo hw/tb/tx/README.md §"Giao diện tp_gen cho A4" (A2): xung trial_start kèm tham số,
// trial_stop, gen_busy = 1 từ trial_start tới hết khung cuối, gen_end_tb.
//  - Lệnh bắt đầu: tp_cdc_bus (tb → txk), tới nơi thì phát trial_start 1 chu kỳ. Độ trễ ~4 chu kỳ txk; tp_regs bảo
//    đảm TRIAL_LEAD đủ lớn để trial_start tới trước start_tb ≥ 100 chu kỳ txk (yêu cầu của tp_gen).
//  - Báo xong: từ chu kỳ thứ 2 sau trial_start, gen_busy = 0 → gửi gen_end_tb về tb_clk (tp_cdc_bus), prt_done.
//  - STOP: tp_cdc_pulse (tb → txk) → trial_stop; tp_trial chỉ gửi STOP sau khi lệnh bắt đầu đã tới (prt_start_busy = 0).
module tp_trial_port (
  // miền tb_clk
  input  logic        tb_clk,
  input  logic        prt_start,
  output logic        prt_start_busy,
  input  logic        prt_stop,
  input  logic        trial_learn_tb,
  input  logic [7:0]  trial_id_tb,
  input  logic [63:0] trial_start_tb_tb,
  input  logic [63:0] trial_duration_tb,
  input  logic [63:0] trial_phase2_tb,
  input  logic [31:0] learn_interval_tb,
  output logic        prt_done,
  output logic [63:0] prt_end_tb,
  // miền txk_clk
  input  logic        txk_clk,
  input  logic        txk_rst,
  output logic        trial_start,
  output logic        trial_stop,
  output logic        trial_learn,
  output logic [7:0]  trial_id,
  output logic [63:0] trial_start_tb,
  output logic [63:0] trial_duration,
  output logic [63:0] trial_phase2,
  output logic [31:0] learn_interval,
  input  logic        gen_busy,
  input  logic [63:0] gen_end_tb
);
  localparam int SW = 1 + 8 + 64 + 64 + 64 + 32;
  logic          st_valid;
  logic [SW-1:0] st_data;
  logic          stop_p;
  logic          run   = 1'b0;
  logic [1:0]    age   = '0;
  logic          done_send = 1'b0;

  tp_cdc_bus #(.W(SW)) u_start (
    .src_clk(tb_clk), .src_send(prt_start),
    .src_data({trial_learn_tb, trial_id_tb, trial_start_tb_tb, trial_duration_tb, trial_phase2_tb, learn_interval_tb}),
    .src_busy(prt_start_busy),
    .dst_clk(txk_clk), .dst_valid(st_valid), .dst_data(st_data));

  tp_cdc_pulse u_stop (.src_clk(tb_clk), .src_pulse(prt_stop), .dst_clk(txk_clk), .dst_pulse(stop_p));

  assign {trial_learn, trial_id, trial_start_tb, trial_duration, trial_phase2, learn_interval} = st_data;

  initial begin trial_start = 1'b0; trial_stop = 1'b0; end
  always_ff @(posedge txk_clk) begin
    trial_start <= 1'b0;
    trial_stop  <= 1'b0;
    done_send   <= 1'b0;
    if (txk_rst) begin
      run <= 1'b0;
      age <= '0;
    end else begin
      if (st_valid) begin
        trial_start <= 1'b1;
        run         <= 1'b1;
        age         <= '0;
      end else if (run) begin
        if (age != 2'd3) age <= age + 1'b1;
        if (stop_p) trial_stop <= 1'b1;
        if (age >= 2'd2 && !gen_busy) begin
          run       <= 1'b0;
          done_send <= 1'b1;
        end
      end
    end
  end

  logic done_busy_unused;
  tp_cdc_bus #(.W(64)) u_done (
    .src_clk(txk_clk), .src_send(done_send), .src_data(gen_end_tb), .src_busy(done_busy_unused),
    .dst_clk(tb_clk), .dst_valid(prt_done), .dst_data(prt_end_tb));
endmodule
