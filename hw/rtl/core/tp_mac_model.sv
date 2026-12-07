// tp_mac_model.sv — Mô hình adapter MAC cho mô phỏng (hợp đồng C3, docs/02_ARCHITECTURE.md §8.4). CHỈ MÔ PHỎNG.
// Chủ sở hữu: A4. Dùng trong mọi testbench của lõi (A2, A3, A4) ở cả DW = 8 và DW = 32.
//
// Phía lõi: đúng tên và hướng tín hiệu C3 (tp_mac_if.sv, modport mac). Phía dây: một luồng beat DW byte mỗi chiều
// (wire_tx_* ở miền tx_clk, wire_rx_* ở miền rx_clk), không có tready; testbench nối dây sang mô hình DUT, sang cổng
// kia, hoặc bật pma_loopback.
//
// Hành vi:
//  - TX: tx_tready theo nhịp line rate. Mỗi khung chiếm tp_wire_bytes(len) byte dây (đệm 64 B gồm FCS, preamble 8,
//    IFG 12). Ngân sách dây giảm BPC byte mỗi chu kỳ tx_clk (BPC_X1000_* / 1000, theo speed_act). SOP chỉ được nhận khi
//    dây rảnh; trong khung tready = 1 trừ khi bật TX_STALL_PCT (tready rớt ngẫu nhiên giữa khung). Ở 100 % nguồn liên
//    tục, số khung/chu kỳ đúng bằng line rate (lệch ≤ 1 khung).
//  - TX kiểm giao thức C3 phía lõi: tvalid liên tục từ handshake SOP tới tlast; dữ liệu giữ nguyên khi tvalid && !tready
//    (riêng beat SOP chưa handshake được rút tvalid: đếm sop_withdraw, chỉ là lỗi khi STRICT_AXIS = 1); tkeep
//    toàn 1 trừ beat cuối, beat cuối là dãy 1 liên tục từ bit 0; độ dài 60…1614 B. Mỗi vi phạm tăng proto_err và in
//    $error (ERR_FATAL = 1 thì $fatal).
//  - TX → dây: trễ cố định TX_LAT chu kỳ, giữ nguyên nhịp beat.
//  - Dây → RX: trễ cố định RX_LAT chu kỳ tính từ lúc beat tới. RX_GAP_PCT > 0 chèn chu kỳ rỗng ngẫu nhiên (trong và
//    giữa khung), khi đó trễ không còn cố định. Khung có thể liền nhau không khe (khung nhỏ nhất liền nhau).
//  - RX: byte ngoài tkeep và tdata lúc tvalid = 0 là rác ngẫu nhiên (RX_GARBAGE = 1). FCS_ERR_N > 0: mỗi khung thứ N
//    (đếm từ 1) ra lõi có tuser = 1. Khung tới từ dây có wire_rx_tuser = 1 ở beat cuối cũng ra tuser = 1.
//  - Link: link_up = block_lock = 1 sau LINK_DELAY chu kỳ rx_clk kể từ reset; set_link(0/1) để testbench ép. Link
//    xuống: khung TX bị bỏ (không ra dây, tready vẫn chạy), khung RX bị bỏ.
//  - dp_reset = 1: tready = 0, rx_tvalid = 0, xả mọi hàng đợi. Trong lúc dp_reset = 1, speed_req ≠ speed_act và mode
//    được hỗ trợ (SPEEDS bit) thì sau SPEED_DELAY chu kỳ speed_act = speed_req, link xuống rồi lên lại sau LINK_DELAY.
//    Đổi tần số clock theo mode là việc của testbench.
//  - pma_loopback = 1: khung TX (sau TX_LAT) đi thẳng vào RX của chính mô hình; wire_rx bị bỏ qua.
//  - stat_rx_pause luôn 0 (lõi đếm PAUSE theo EtherType, L-7).
//  - Testbench có thể đưa khung thẳng vào RX: rx_inject(frame, err).
//
// Ngẫu nhiên: xorshift32 với SEED, nên kết quả lặp lại được trên mọi simulator.

module tp_mac_model
  import tp_mac_pkg::*;
#(
  parameter int          DW            = 8,
  parameter int          BPC_X1000_1G  = 800,     // byte dây mỗi chu kỳ × 1000 ở 1G
  parameter int          BPC_X1000_10G = 8000,    // 10G, 156,25 MHz
  parameter int          BPC_X1000_40G = 32000,   // 40G, 156,25 MHz
  parameter logic [2:0]  SPEEDS        = 3'b011,  // bit i = mode i được hỗ trợ (bản 10G: 1G|10G; bản 40G: 3'b100)
  parameter logic [1:0]  SPEED_INIT    = 2'd1,
  parameter int          TX_LAT        = 4,
  parameter int          RX_LAT        = 4,
  parameter int          RX_GAP_PCT    = 0,
  parameter int          TX_STALL_PCT  = 0,
  parameter int          FCS_ERR_N     = 0,
  parameter bit          RX_GARBAGE    = 1,
  parameter int          SPEED_DELAY   = 64,
  parameter int          LINK_DELAY    = 32,
  parameter bit          ERR_FATAL     = 0,
  parameter bit          STRICT_AXIS   = 0,       // 1: rút tvalid ở SOP trước handshake cũng là lỗi
  parameter logic [31:0] SEED          = 32'h1234_5678
)(
  input  logic            tx_clk,
  input  logic            rx_clk,
  input  logic            rst,            // đồng bộ, mức cao, dùng cho cả hai miền

  // C3 TX (lõi → mô hình), miền tx_clk
  input  logic [8*DW-1:0] tx_tdata,
  input  logic [DW-1:0]   tx_tkeep,
  input  logic            tx_tlast,
  input  logic            tx_tvalid,
  output logic            tx_tready,
  // C3 RX (mô hình → lõi), miền rx_clk
  output logic [8*DW-1:0] rx_tdata,
  output logic [DW-1:0]   rx_tkeep,
  output logic            rx_tlast,
  output logic            rx_tvalid,
  output logic            rx_tuser,
  // C3 bên cạnh
  output logic            link_up,
  output logic            block_lock,
  output logic [1:0]      speed_act,
  input  logic [1:0]      speed_req,
  input  logic            dp_reset,
  output logic            stat_rx_pause,
  input  logic            pma_loopback,

  // Phía dây
  output logic [8*DW-1:0] wire_tx_tdata,
  output logic [DW-1:0]   wire_tx_tkeep,
  output logic            wire_tx_tlast,
  output logic            wire_tx_tvalid,
  input  logic [8*DW-1:0] wire_rx_tdata,
  input  logic [DW-1:0]   wire_rx_tkeep,
  input  logic            wire_rx_tlast,
  input  logic            wire_rx_tvalid,
  input  logic            wire_rx_tuser,

  // Thống kê cho testbench
  output int unsigned     tx_frames,      // khung TX nhận từ lõi
  output int unsigned     tx_wire_frames, // khung đã ra dây
  output int unsigned     rx_frames,      // khung đã đưa lên lõi
  output int unsigned     rx_dropped,     // khung RX bị bỏ (link xuống, dp_reset)
  output int unsigned     proto_err,      // vi phạm giao thức C3 phía TX
  output int unsigned     sop_withdraw    // số lần lõi rút tvalid ở SOP trước handshake (không phải lỗi)
);

  typedef struct packed {
    logic [8*DW-1:0] d;
    logic [DW-1:0]   k;
    logic            l;
    logic            u;
    logic [63:0]     t;   // chu kỳ tới (miền đích)
  } beat_t;

  int unsigned c_tx_frames, c_tx_wire_frames, c_rx_frames, c_rx_dropped, c_proto_err, c_sop_withdraw;
  assign tx_frames = c_tx_frames;
  assign tx_wire_frames = c_tx_wire_frames;
  assign rx_frames = c_rx_frames;
  assign rx_dropped = c_rx_dropped;
  assign proto_err = c_proto_err;
  assign sop_withdraw = c_sop_withdraw;

  // ---------------------------------------------------------------------------------------------------------------
  // Tiện ích
  function automatic logic [31:0] xs32(input logic [31:0] s);
    logic [31:0] x = s;
    x = x ^ (x << 13);
    x = x ^ (x >> 17);
    x = x ^ (x << 5);
    return x;
  endfunction

  function automatic int popcount_keep(input logic [DW-1:0] k);
    int n = 0;
    for (int i = 0; i < DW; i++) n += int'(k[i]);
    return n;
  endfunction

  // tkeep hợp lệ ở beat cuối: dãy 1 liên tục từ bit 0, khác 0.
  function automatic bit keep_ok_last(input logic [DW-1:0] k);
    logic [DW:0] kp1 = {1'b0, k} + 1'b1;
    return (k[0] == 1'b1) && ((kp1 & {1'b0, k}) == '0);
  endfunction

  task automatic report(input string msg);
    c_proto_err++;
    if (ERR_FATAL) $fatal(1, "tp_mac_model %m: %s", msg);
    else           $display("%%Error: tp_mac_model %m: %s", msg);  // không dừng mô phỏng
  endtask

  // ---------------------------------------------------------------------------------------------------------------
  // Bên cạnh: mode và link (miền rx_clk; speed_req/dp_reset đồng bộ 2 tầng)
  logic [1:0] speed_req_s1, speed_req_s2;
  logic       dp_reset_s1, dp_reset_s2;
  int         speed_cnt, link_cnt;
  bit         link_force_down = 1'b0;
  bit         link_raw;

  always @(posedge rx_clk) begin
    speed_req_s1 <= speed_req;  speed_req_s2 <= speed_req_s1;
    dp_reset_s1  <= dp_reset;   dp_reset_s2  <= dp_reset_s1;
    if (rst) begin
      speed_act <= SPEED_INIT;
      speed_cnt <= 0;
      link_cnt  <= 0;
      link_raw  <= 1'b0;
    end else begin
      if (dp_reset_s2 && speed_req_s2 != speed_act && SPEEDS[speed_req_s2]) begin
        if (speed_cnt >= SPEED_DELAY) begin
          speed_act <= speed_req_s2;
          speed_cnt <= 0;
          link_cnt  <= 0;
          link_raw  <= 1'b0;
        end else begin
          speed_cnt <= speed_cnt + 1;
        end
      end else begin
        speed_cnt <= 0;
        if (!link_raw) begin
          if (link_cnt >= LINK_DELAY) link_raw <= 1'b1;
          else                        link_cnt <= link_cnt + 1;
        end
      end
    end
  end

  assign link_up       = link_raw && !link_force_down;
  assign block_lock    = link_up;
  assign stat_rx_pause = 1'b0;

  // Testbench ép link.
  function automatic void set_link(input bit up);
    link_force_down = !up;
  endfunction

  // ---------------------------------------------------------------------------------------------------------------
  // RX: hàng đợi beat (nguyên khung) → lõi
  beat_t       rxq[$];          // beat chờ ra lõi (cut-through: beat vào hàng đợi ngay khi tới)
  beat_t       injq[$];         // khung testbench đưa vào, ghép vào rxq ở ranh giới khung
  /* verilator lint_off UNUSEDSIGNAL */  // dùng qua tham chiếu ref của rx_arrive
  bit          wire_in_frame, wire_drop;   // khung đang tới từ dây
  bit          lb_in_frame, lb_drop;       // khung đang tới từ loopback
  /* verilator lint_on UNUSEDSIGNAL */
  logic [63:0] rx_cyc;
  logic [31:0] rx_rng;
  int unsigned rx_frame_idx;    // khung thứ mấy ra lõi (để chèn lỗi FCS)
  bit          rx_in_frame;     // đang phát một khung ra lõi
  bit          rx_cur_err;

  // Đưa khung thẳng vào RX (testbench). Trả 0 nếu bị bỏ (link xuống / reset).
  function automatic bit rx_inject(input byte unsigned frame[], input bit err);
    beat_t b;
    int n = frame.size();
    if (n == 0) return 1'b0;
    if (!link_up || rst || dp_reset) begin
      c_rx_dropped++;
      return 1'b0;
    end
    for (int off = 0; off < n; off += DW) begin
      b = '0;
      for (int i = 0; i < DW; i++) begin
        if (off + i < n) begin
          b.d[8*i +: 8] = frame[off + i];
          b.k[i]        = 1'b1;
        end
      end
      b.l = (off + DW >= n);
      b.u = b.l && err;
      b.t = rx_cyc;
      injq.push_back(b);
    end
    return 1'b1;
  endfunction

  // Một beat tới RX từ dây hoặc loopback. Khung bị bỏ nguyên khung nếu link xuống / dp_reset lúc SOP.
  function automatic void rx_arrive(input beat_t b, ref bit in_frame, ref bit drop);
    if (!in_frame) drop = !link_up || dp_reset_s2;
    if (!drop) rxq.push_back(b);
    else if (b.l) c_rx_dropped++;
    in_frame = !b.l;
  endfunction

  always @(posedge rx_clk) begin
    beat_t b;
    logic [31:0] r;
    bit gap;
    if (rst) begin
      rx_cyc       <= '0;
      rx_rng       <= SEED ^ 32'h9E37_79B9;
      rx_frame_idx <= 0;
      rx_in_frame  <= 1'b0;
      rx_cur_err   <= 1'b0;
      rx_tvalid    <= 1'b0;
      rx_tdata     <= '0;
      rx_tkeep     <= '0;
      rx_tlast     <= 1'b0;
      rx_tuser     <= 1'b0;
      c_rx_frames = 0;
      c_rx_dropped = 0;
      rxq.delete(); injq.delete();
      wire_in_frame = 0; wire_drop = 0; lb_in_frame = 0; lb_drop = 0;
    end else begin
      rx_cyc <= rx_cyc + 1;
      r = xs32(rx_rng);
      rx_rng <= r;

      // Dây vào (bỏ qua khi loopback)
      if (wire_rx_tvalid && !pma_loopback) begin
        b.d = wire_rx_tdata; b.k = wire_rx_tkeep; b.l = wire_rx_tlast;
        b.u = wire_rx_tlast && wire_rx_tuser; b.t = rx_cyc;
        rx_arrive(b, wire_in_frame, wire_drop);
      end
      // Khung testbench: chỉ ghép khi không có khung dây/loopback đang tới dở
      if (!wire_in_frame && !lb_in_frame) begin
        while (injq.size() > 0) begin
          b = injq.pop_front();
          b.t = rx_cyc;
          rxq.push_back(b);
          if (b.l) break;
        end
      end

      // Ra lõi
      gap = (RX_GAP_PCT > 0) && ((r % 100) < RX_GAP_PCT);
      if (dp_reset_s2) begin
        rxq.delete(); injq.delete();
        wire_in_frame = 0; lb_in_frame = 0;
        rx_in_frame <= 1'b0;
        rx_tvalid   <= 1'b0;
      end else if (rxq.size() > 0 && rxq[0].t + 64'(RX_LAT) <= rx_cyc && !gap) begin
        bit err;
        b = rxq.pop_front();
        err = b.u;
        if (!rx_in_frame) begin
          // SOP: quyết định lỗi FCS chèn cho cả khung
          rx_cur_err   <= (FCS_ERR_N > 0) && ((rx_frame_idx + 1) % FCS_ERR_N == 0);
          rx_frame_idx <= rx_frame_idx + 1;
          if ((FCS_ERR_N > 0) && ((rx_frame_idx + 1) % FCS_ERR_N == 0)) err = err | b.l;
        end else begin
          err = err | (rx_cur_err && b.l);
        end
        rx_in_frame <= !b.l;
        rx_tvalid   <= 1'b1;
        rx_tkeep    <= b.k;
        rx_tlast    <= b.l;
        rx_tuser    <= b.l && err;
        for (int i = 0; i < DW; i++)
          rx_tdata[8*i +: 8] <= b.k[i] ? b.d[8*i +: 8] : (RX_GARBAGE ? 8'(xs32(r ^ i) >> 3) : 8'h00);
        if (b.l) c_rx_frames++;
      end else begin
        rx_tvalid <= 1'b0;
        rx_tlast  <= 1'b0;
        rx_tuser  <= 1'b0;
        if (RX_GARBAGE) begin
          for (int i = 0; i < DW; i++) rx_tdata[8*i +: 8] <= 8'(xs32(r + i) >> 5);
          rx_tkeep <= DW'(r);
        end
      end
    end
  end

  // ---------------------------------------------------------------------------------------------------------------
  // TX
  int          bpc;
  longint      debt;            // byte dây còn nợ × 1000
  bit          tx_in_frame;     // đã nhận SOP, chưa nhận tlast
  bit          tx_drop_frame;   // khung hiện tại bị bỏ (link xuống lúc SOP)
  int          tx_len;
  logic [31:0] tx_rng;
  logic [63:0] tx_cyc;
  beat_t       txq[$];          // beat chờ ra dây sau TX_LAT
  // Quan sát chu kỳ trước để kiểm giao thức
  logic            p_valid, p_ready, p_last;
  logic [8*DW-1:0] p_data;
  logic [DW-1:0]   p_keep;

  always_comb begin
    case (speed_act)
      TP_SPEED_1G:  bpc = BPC_X1000_1G;
      TP_SPEED_40G: bpc = BPC_X1000_40G;
      default:      bpc = BPC_X1000_10G;
    endcase
  end

  always @(posedge tx_clk) begin
    logic [31:0] r;
    longint d;
    bit stall;
    beat_t b;
    bit acc;
    if (rst) begin
      debt           <= 0;
      tx_in_frame    <= 1'b0;
      tx_drop_frame  <= 1'b0;
      tx_len         <= 0;
      tx_rng         <= SEED;
      tx_cyc         <= '0;
      tx_tready      <= 1'b0;
      p_valid        <= 1'b0;
      p_ready        <= 1'b0;
      p_last         <= 1'b0;
      p_data         <= '0;
      p_keep         <= '0;
      c_tx_frames = 0;
      c_tx_wire_frames = 0;
      c_proto_err = 0;
      c_sop_withdraw = 0;
      wire_tx_tvalid <= 1'b0;
      wire_tx_tdata  <= '0;
      wire_tx_tkeep  <= '0;
      wire_tx_tlast  <= 1'b0;
      txq.delete();
    end else begin
      tx_cyc <= tx_cyc + 1;
      r = xs32(tx_rng);
      tx_rng <= r;
      acc = tx_tvalid && tx_tready;

      // --- Kiểm giao thức C3 phía lõi
      if (p_valid && !p_ready) begin
        if (!tx_tvalid) begin
          // Rút tvalid trước handshake. Ở SOP: chấp nhận (C3 v1.0 cho phép, xem Q-42), chỉ đếm; giữa khung: lỗi.
          if (tx_in_frame || STRICT_AXIS) report("tx_tvalid rơi khi chưa có tready");
          else c_sop_withdraw++;
        end else if (tx_tdata != p_data || tx_tkeep != p_keep || tx_tlast != p_last)
          report("dữ liệu TX đổi khi tvalid && !tready");
      end
      if (tx_in_frame && !tx_tvalid) report("tx_tvalid ngắt quãng trong khung");
      if (acc) begin
        if (!tx_tlast && tx_tkeep != '1) report($sformatf("tkeep 0x%0h không toàn 1 ở beat giữa khung", tx_tkeep));
        if (tx_tlast && !keep_ok_last(tx_tkeep)) report($sformatf("tkeep 0x%0h sai ở beat cuối", tx_tkeep));
      end
      p_valid <= tx_tvalid; p_ready <= tx_tready; p_last <= tx_tlast; p_data <= tx_tdata; p_keep <= tx_tkeep;

      // --- Ngân sách dây
      // debt: byte dây còn phải phát sau chu kỳ này (× 1000). Dây rảnh lâu không tích được quá một chu kỳ.
      d = debt - longint'(bpc);
      if (!acc && d < -longint'(bpc)) d = -longint'(bpc);
      if (acc) begin
        int len = tx_len + popcount_keep(tx_tkeep);
        if (tx_tlast) begin
          // tổng mỗi khung = tp_wire_bytes(len): các beat trước đã cộng tx_len byte, beat cuối cộng phần còn lại
          d += (longint'(tp_wire_bytes(len)) - longint'(tx_len)) * 1000;
          if (len < TP_FRAME_MIN || len > TP_FRAME_MAX) report($sformatf("độ dài khung %0d ngoài 60…1614", len));
          tx_len <= 0;
          c_tx_frames++;
        end else begin
          d += longint'(popcount_keep(tx_tkeep)) * 1000;
          tx_len <= len;
        end
        if (!tx_in_frame) tx_drop_frame <= !link_up;
        tx_in_frame <= !tx_tlast;
        // Ra dây sau TX_LAT
        if (!(tx_in_frame ? tx_drop_frame : !link_up)) begin
          b.d = tx_tdata; b.k = tx_tkeep; b.l = tx_tlast; b.u = 1'b0; b.t = tx_cyc;
          txq.push_back(b);
          if (pma_loopback) begin
            b.t = rx_cyc;
            rx_arrive(b, lb_in_frame, lb_drop);
          end
        end
      end
      debt <= d;

      // --- tready chu kỳ sau
      stall = (TX_STALL_PCT > 0) && (((r >> 8) % 100) < TX_STALL_PCT);
      if (dp_reset) begin
        tx_tready   <= 1'b0;
        tx_in_frame <= 1'b0;
        tx_len      <= 0;
        debt        <= 0;
        txq.delete();
      end else if (acc ? !tx_tlast : tx_in_frame) begin
        tx_tready <= !stall;                 // trong khung
      end else begin
        tx_tready <= (d <= 0) && !stall;     // chờ dây rảnh cho SOP kế
      end

      // --- Dây ra
      if (txq.size() > 0 && txq[0].t + 64'(TX_LAT) <= tx_cyc) begin
        b = txq.pop_front();
        wire_tx_tvalid <= 1'b1;
        wire_tx_tdata  <= b.d;
        wire_tx_tkeep  <= b.k;
        wire_tx_tlast  <= b.l;
        if (b.l) c_tx_wire_frames++;
      end else begin
        wire_tx_tvalid <= 1'b0;
        wire_tx_tlast  <= 1'b0;
      end
    end
  end

endmodule
