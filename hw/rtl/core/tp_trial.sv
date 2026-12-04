// tp_trial.sv — Trial engine, miền tb_clk (docs/02 §5, docs/04 §1, docs/05 §3).
//
// Nhận lệnh START/STOP đã qua CDC từ tp_regs (lệnh START đã được tp_regs kiểm cấu hình, REJECTED do tp_regs đặt).
// START: start_tb = tb_now + lead; gửi lệnh bắt đầu cho từng cổng có trong mask (tp_port chuyển sang txk_clk và phát
// xung trial_start cho tp_gen); BUSY = 1. Mỗi cổng báo xong một lần (gen_busy về 0) kèm gen_end_tb; khi mọi cổng phát
// đã xong: END_TB = lớn nhất các gen_end_tb, DONE = 1, xung irq_done.
// STOP: chuyển cho các cổng đang chạy (sau khi lệnh bắt đầu của cổng đó đã tới nơi, để không vượt lệnh bắt đầu);
// ABORTED = 1. Cổng không trả lời (mất clock) trong STOP_TIMEOUT tick kể từ STOP → kết thúc cưỡng bức, END_TB = tb_now.
// trial_id cho checker: mọi cổng nhận (prt_rxid) ở START của trial thường; learning không đổi (gói learning có
// trial_id = 0 và checker xét cờ learning trước trial_id, docs/02 §4.2).
// START khi đang BUSY bị bỏ qua (tp_regs đã chặn, đây là lớp bảo vệ thứ hai).
module tp_trial #(
  parameter int NPORT        = 2,
  parameter int STOP_TIMEOUT = 1 << 20     // tick tb_clk
) (
  input  logic              tb_clk,
  input  logic              tb_rst,
  input  logic [63:0]       tb_now,

  // Lệnh (miền tb_clk, từ tp_regs qua tp_cdc_bus / tp_cdc_pulse)
  input  logic              cmd_start,          // xung
  input  logic              cmd_stop,           // xung
  input  logic              cmd_learn,
  input  logic [NPORT-1:0]  cmd_mask,           // cổng phát
  input  logic [7:0]        cmd_trial_id,
  input  logic [63:0]       cmd_duration,
  input  logic [31:0]       cmd_lead,
  input  logic [63:0]       cmd_phase2,
  input  logic [31:0]       cmd_learn_interval,

  // Tới các cổng (tp_port chuyển miền)
  output logic [NPORT-1:0]  prt_start,          // xung: gửi lệnh bắt đầu (tham số chung dưới đây)
  input  logic [NPORT-1:0]  prt_start_busy,     // lệnh bắt đầu của cổng đang trên đường đi
  output logic [NPORT-1:0]  prt_stop,           // xung
  output logic              prt_rxid,           // xung: trial_id mới cho checker mọi cổng (chỉ trial thường)
  output logic              trial_learn,
  output logic [7:0]        trial_id,
  output logic [63:0]       trial_start_tb,
  output logic [63:0]       trial_duration,
  output logic [63:0]       trial_phase2,
  output logic [31:0]       trial_learn_interval,
  input  logic [NPORT-1:0]  prt_done,           // xung (đã qua CDC): generator cổng đã dừng
  input  logic [NPORT*64-1:0] prt_end_tb,       // gen_end_tb cổng k ở [64k +: 64], hợp lệ khi prt_done[k]

  // Trạng thái (tp_regs chuyển về axil_clk)
  output logic              st_busy,
  output logic              st_done,
  output logic              st_aborted,
  output logic              st_learn_mode,
  output logic [63:0]       st_start_tb,
  output logic [63:0]       st_end_tb,
  output logic              irq_done            // xung
);
  logic [NPORT-1:0] pending;      // cổng chưa báo xong
  logic [NPORT-1:0] stop_pend;    // STOP chờ gửi tới cổng
  logic             stopping;
  int unsigned      stop_cnt;
  logic [63:0]      end_max;

  always_ff @(posedge tb_clk) begin
    prt_start <= '0;
    prt_stop  <= '0;
    prt_rxid  <= 1'b0;
    irq_done  <= 1'b0;
    if (tb_rst) begin
      pending       <= '0;
      stop_pend     <= '0;
      stopping      <= 1'b0;
      stop_cnt      <= 0;
      end_max       <= '0;
      st_busy       <= 1'b0;
      st_done       <= 1'b0;
      st_aborted    <= 1'b0;
      st_learn_mode <= 1'b0;
      st_start_tb   <= '0;
      st_end_tb     <= '0;
      trial_learn   <= 1'b0;
      trial_id      <= 8'd0;
      trial_start_tb <= '0;
      trial_duration <= '0;
      trial_phase2   <= '0;
      trial_learn_interval <= '0;
    end else if (!st_busy) begin
      if (cmd_start && cmd_mask != '0) begin
        trial_learn          <= cmd_learn;
        trial_id             <= cmd_learn ? 8'd0 : cmd_trial_id;
        trial_start_tb       <= tb_now + 64'(cmd_lead);
        trial_duration       <= cmd_duration;
        trial_phase2         <= cmd_phase2;
        trial_learn_interval <= cmd_learn_interval;
        prt_start     <= cmd_mask;
        prt_rxid      <= !cmd_learn;
        pending       <= cmd_mask;
        stop_pend     <= '0;
        stopping      <= 1'b0;
        end_max       <= '0;
        st_busy       <= 1'b1;
        st_done       <= 1'b0;
        st_aborted    <= 1'b0;
        st_learn_mode <= cmd_learn;
        st_start_tb   <= tb_now + 64'(cmd_lead);
      end
    end else begin
      logic [NPORT-1:0] pend_n;
      logic [63:0]      em;
      pend_n = pending;
      em     = end_max;
      for (int k = 0; k < NPORT; k++) begin
        if (prt_done[k] && pending[k]) begin
          pend_n[k] = 1'b0;
          if (prt_end_tb[64*k +: 64] > em) em = prt_end_tb[64*k +: 64];
        end
      end
      // STOP: chờ lệnh bắt đầu của cổng tới nơi rồi mới gửi
      if (cmd_stop && !stopping) begin
        stopping   <= 1'b1;
        stop_cnt   <= 0;
        st_aborted <= 1'b1;
        stop_pend  <= pend_n;
      end else if (stopping) begin
        stop_cnt <= stop_cnt + 1;
        for (int k = 0; k < NPORT; k++) begin
          if (stop_pend[k] && !prt_start_busy[k]) begin
            prt_stop[k]  <= 1'b1;
            stop_pend[k] <= 1'b0;
          end
        end
      end
      pending <= pend_n;
      end_max <= em;
      if (pend_n == '0 || (stopping && stop_cnt >= STOP_TIMEOUT)) begin
        st_busy   <= 1'b0;
        st_done   <= 1'b1;
        st_end_tb <= (pend_n == '0) ? em : tb_now;
        irq_done  <= 1'b1;
        pending   <= '0;
        stop_pend <= '0;
        stopping  <= 1'b0;
      end
    end
  end
endmodule
