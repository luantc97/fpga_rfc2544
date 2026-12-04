// tb_tx — testbench đường TX (A2): tp_gen → tp_txmux → MAC giả.
//
// Đọc danh sách trial từ file (+cfg=…), mỗi dòng một trial (thứ tự trường: xem run_tx.py, hàm `cfg_line`).
// Ghi log (+out=…):
//   F <sop_tb> <len> <hex>   mỗi khung ra MAC (sau mux), sop_tb = tb_now lúc handshake SOP
//   S <len> <hex>            mỗi khung slow path testbench đưa vào mux (theo thứ tự)
//   R <bộ đếm …>             cuối mỗi trial
//
// MAC giả (C3 chỉ mô phỏng; `tp_mac_model` của A4 chưa có trong main):
//   mode 0: giữ nhịp line rate y như mô hình A1 (`mac_pace_inc`): tready ở SOP = credit MAC ≥ wire; trong khung = 1.
//           pace = 0 → MAC lý tưởng (tready luôn 1). Cho phép so thời điểm từng khung với mô hình.
//   mode 1: tready ngẫu nhiên (cả trong khung), xác suất `rdy_pct` %.
// Testbench kiểm giao thức AXIS ở đầu ra: tvalid không đứt trong khung, dữ liệu giữ nguyên khi chờ tready, tkeep
// đúng dạng; đếm số lần một nguồn hạ tvalid trước handshake SOP (retract).

module tb_tx #(
  parameter int DW = 8
) ();

  logic clk = 1'b0;
  always #1 clk = ~clk;

  logic rst;
  logic [63:0] tb_now;
  logic        tb_load;
  logic [63:0] tb_load_val;

  always_ff @(posedge clk) begin
    if (tb_load) tb_now <= tb_load_val;
    else         tb_now <= tb_now + 64'd1;
  end

  // ---------------------------------------------------------------- cấu hình (một trial)
  logic [31:0]  c_mode, c_rdy_pct, c_slow, c_lead, c_max;
  logic [31:0]  c_ip_ver, c_csum_v4, c_ip_size;
  logic [39:0]  c_inc, c_inc2, c_pace;
  logic [31:0]  c_ports;
  logic [47:0]  c_dmac, c_smac;
  logic [31:0]  c_v4s, c_v4d, c_v4csum, c_tosttl;
  logic [127:0] c_v6s, c_v6d;
  logic [31:0]  c_injctl, c_dropn, c_dupn, c_reon, c_corn;
  logic [63:0]  c_limit;
  logic [31:0]  c_burstn, c_burstp, c_bcastn, c_seqstart, c_srcport, c_learn, c_tid;
  logic [63:0]  c_start, c_dur, c_ph2;
  logic [31:0]  c_lint;
  logic [63:0]  c_stop_at;
  logic [31:0]  c_seed, c_rsv;

  logic trial_start, trial_stop, cnt_clear;

  // ---------------------------------------------------------------- DUT
  logic [8*DW-1:0] g_tdata, s_tdata, m_tdata;
  logic [DW-1:0]   g_tkeep, s_tkeep, m_tkeep;
  logic            g_tlast, s_tlast, m_tlast;
  logic            g_tvalid, s_tvalid, m_tvalid;
  logic            g_tready, s_tready, m_tready;
  logic            gen_busy, gen_underrun;
  logic [63:0]     gen_end_tb;
  logic [63:0]     tx_pkts, tx_first_tb, tx_last_tb, learn_tx, inj_drop, inj_dup, inj_reorder, inj_corrupt,
                   bcast_tx, phase2_tb, slow_tx_pkts, slow_tx_bytes;

  tp_gen #(.DW(DW)) dut (
    .clk, .rst, .tb_now,
    .cfg_ip_ver        (c_ip_ver[0]),
    .cfg_udp_csum_v4   (c_csum_v4[0]),
    .cfg_ip_size       (c_ip_size[10:0]),
    .cfg_rate_inc      (c_inc),
    .cfg_rate2_inc     (c_inc2),
    .cfg_udp_ports     (c_ports),
    .cfg_dst_mac       (c_dmac),
    .cfg_src_mac       (c_smac),
    .cfg_ipv4_src      (c_v4s),
    .cfg_ipv4_dst      (c_v4d),
    .cfg_ipv4_hdr_csum (c_v4csum[15:0]),
    .cfg_tos_ttl       (c_tosttl[15:0]),
    .cfg_ipv6_src      (c_v6s),
    .cfg_ipv6_dst      (c_v6d),
    .cfg_inj_ctrl      (c_injctl),
    .cfg_inj_drop_n    (c_dropn),
    .cfg_inj_dup_n     (c_dupn),
    .cfg_inj_reorder_n (c_reon),
    .cfg_inj_corrupt_n (c_corn),
    .cfg_pkt_limit     (c_limit),
    .cfg_burst_n       (c_burstn),
    .cfg_burst_period  (c_burstp),
    .cfg_bcast_n       (c_bcastn),
    .cfg_seq_start     (c_seqstart),
    .cfg_src_port      (c_srcport[0]),
    .trial_start, .trial_stop,
    .trial_learn       (c_learn[0]),
    .trial_id          (c_tid[7:0]),
    .trial_start_tb    (c_start),
    .trial_duration    (c_dur),
    .trial_phase2      (c_ph2),
    .learn_interval    (c_lint),
    .gen_busy, .gen_end_tb, .gen_underrun,
    .tx_tdata (g_tdata), .tx_tkeep (g_tkeep), .tx_tlast (g_tlast), .tx_tvalid (g_tvalid), .tx_tready (g_tready),
    .cnt_clear,
    .tx_pkts, .tx_first_tb, .tx_last_tb, .learn_tx, .inj_drop, .inj_dup, .inj_reorder, .inj_corrupt, .bcast_tx,
    .phase2_tb
  );

  tp_txmux #(.DW(DW)) mux (
    .clk, .rst,
    .g_tdata, .g_tkeep, .g_tlast, .g_tvalid, .g_tready,
    .s_tdata, .s_tkeep, .s_tlast, .s_tvalid, .s_tready,
    .m_tdata, .m_tkeep, .m_tlast, .m_tvalid, .m_tready,
    .cnt_clear, .slow_tx_pkts, .slow_tx_bytes
  );

  // ---------------------------------------------------------------- MAC giả
  localparam int CRW = 48;
  logic [CRW-1:0] mac_c, mac_cur, mac_wire;
  logic           m_inpkt;     // đã nhận SOP, chưa nhận tlast
  logic           rnd_rdy;
  logic           mac_hs;

  assign mac_wire = CRW'(c_ip_size + 32'd38) << 32;
  always_comb begin
    logic [CRW-1:0] s, cap;
    cap = mac_wire + CRW'(c_pace);
    s   = mac_c + CRW'(c_pace);
    if (tb_now == c_start) mac_cur = mac_wire;
    else                   mac_cur = (s > cap) ? cap : s;
  end

  always_comb begin
    if (c_mode == 1)       m_tready = rnd_rdy;
    else if (c_pace == 0)  m_tready = 1'b1;
    else                   m_tready = m_inpkt || (mac_cur >= mac_wire);
  end
  assign mac_hs = m_tvalid && m_tready;

  always_ff @(posedge clk) begin
    rnd_rdy <= (($urandom % 100) < c_rdy_pct);
    if (tb_now >= c_start) mac_c <= (mac_hs && !m_inpkt && c_mode == 0) ? mac_cur - mac_wire : mac_cur;
    if (rst) m_inpkt <= 1'b0;
    else if (mac_hs) m_inpkt <= !m_tlast;
  end

  // ---------------------------------------------------------------- nguồn slow path giả (FIFO chế độ packet)
  logic [7:0]  sbuf [2048];
  int          s_len, s_pos, s_gap, s_idx;
  logic        s_active;
  int          fd_out;

  always_comb begin
    for (int j = 0; j < DW; j++) s_tdata[8 * j +: 8] = (s_pos + j < s_len) ? sbuf[s_pos + j] : 8'h00;
    s_tlast = s_active && (s_pos + DW >= s_len);
    for (int j = 0; j < DW; j++) s_tkeep[j] = (s_pos + j < s_len);
    s_tvalid = s_active;
  end

  task automatic new_slow_frame();
    s_len = 60 + ($urandom % 240);
    for (int i = 0; i < s_len; i++) sbuf[i] = 8'($urandom);
    for (int i = 0; i < 6; i++) sbuf[i] = 8'hFF;
    sbuf[12] = 8'h88; sbuf[13] = 8'hB5;        // EtherType thử nghiệm, phân biệt với gói test
    sbuf[14] = 8'(s_idx >> 8); sbuf[15] = 8'(s_idx);
    s_idx++;
    $fwrite(fd_out, "S %0d ", s_len);
    for (int i = 0; i < s_len; i++) $fwrite(fd_out, "%02x", sbuf[i]);
    $fwrite(fd_out, "\n");
  endtask

  logic slow_en;
  always_ff @(posedge clk) begin
    if (rst || !slow_en) begin
      s_active <= 1'b0;
      s_pos    <= 0;
      s_gap    <= 50;
    end else if (s_active) begin
      if (s_tready) begin
        if (s_tlast) begin
          s_active <= 1'b0;
          s_pos    <= 0;
          s_gap    <= 20 + ($urandom % 400);
        end else begin
          s_pos <= s_pos + DW;
        end
      end
    end else if (s_gap > 0) begin
      s_gap <= s_gap - 1;
    end else begin
      new_slow_frame();
      s_active <= 1'b1;
      s_pos    <= 0;
    end
  end

  // ---------------------------------------------------------------- giám sát đầu ra + kiểm AXIS
  logic [7:0]  fbuf [4096];
  int          flen;
  logic [63:0] fsop;
  int          axis_err, retract;
  logic        p_wait;            // chu kỳ trước: tvalid = 1, tready = 0
  logic [8*DW-1:0] p_data;
  logic [DW-1:0]   p_keep;
  int              nb;
  logic            p_last;

  function automatic bit keep_ok(input logic [DW-1:0] k, input logic last);
    if (!last) return (k == {DW{1'b1}});
    for (int i = 0; i < DW; i++) if (k[i] == 1'b0 && (k >> i) != 0) return 1'b0;
    return (k[0] == 1'b1);
  endfunction

  always_ff @(posedge clk) begin
    if (!rst) begin
      if (m_inpkt && !m_tvalid) begin
        axis_err <= axis_err + 1;
        $display("AXIS: tvalid đứt trong khung @tb=%0d", tb_now);
      end
      if (p_wait) begin
        if (!m_tvalid) begin
          if (m_inpkt) axis_err <= axis_err + 1;
          else retract <= retract + 1;
        end else if (m_tdata != p_data || m_tkeep != p_keep || m_tlast != p_last) begin
          axis_err <= axis_err + 1;
          $display("AXIS: dữ liệu đổi khi chờ tready @tb=%0d", tb_now);
        end
      end
      p_wait <= m_tvalid && !m_tready;
      p_data <= m_tdata;
      p_keep <= m_tkeep;
      p_last <= m_tlast;
      // Slow path ưu tiên ở ranh giới gói: generator chỉ được nhận SOP khi slow không chờ, trừ khi SOP của generator
      // đã được trình từ chu kỳ trước (giữ cho tới handshake).
      if (mac_hs && !m_inpkt && g_tready && s_tvalid && !mux.hold_q) begin
        axis_err <= axis_err + 1;
        $display("MUX: generator được chọn khi slow path đang chờ @tb=%0d", tb_now);
      end
      if (mac_hs) begin
        if (!keep_ok(m_tkeep, m_tlast)) begin
          axis_err <= axis_err + 1;
          $display("AXIS: tkeep sai %h @tb=%0d", m_tkeep, tb_now);
        end
        if (!m_inpkt) fsop <= tb_now;
        for (int j = 0; j < DW; j++) if (m_tkeep[j]) fbuf[flen + j] = m_tdata[8 * j +: 8];
        if (m_tlast) begin
          nb = flen + $countones(m_tkeep);
          $fwrite(fd_out, "F %0d %0d ", m_inpkt ? fsop : tb_now, n);
          for (int i = 0; i < nb; i++) $fwrite(fd_out, "%02x", fbuf[i]);
          $fwrite(fd_out, "\n");
          flen = 0;
        end else begin
          flen = flen + DW;
        end
      end
    end
  end

  // ---------------------------------------------------------------- điều khiển
  int fd_cfg, n, ntrial;
  logic [127:0] v [40];
  string cfg_path, out_path;

  initial begin
    if (!$value$plusargs("cfg=%s", cfg_path)) $fatal(1, "thiếu +cfg=");
    if (!$value$plusargs("out=%s", out_path)) $fatal(1, "thiếu +out=");
    fd_cfg = $fopen(cfg_path, "r");
    fd_out = $fopen(out_path, "w");
    if (fd_cfg == 0 || fd_out == 0) $fatal(1, "không mở được file");
    rst = 1'b1; tb_load = 1'b1; tb_load_val = 64'd0;
    trial_start = 1'b0; trial_stop = 1'b0; cnt_clear = 1'b0; slow_en = 1'b0;
    axis_err = 0; retract = 0; flen = 0; s_idx = 0; p_wait = 1'b0;
    c_mode = 0; c_start = '1; c_pace = 0; c_ip_size = 64; c_rdy_pct = 100;
    repeat (4) @(negedge clk);
    rst = 1'b0;
    ntrial = 0;
    forever begin
      n = $fscanf(fd_cfg,
        "%h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h %h\n",
        v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8], v[9], v[10], v[11], v[12], v[13], v[14], v[15], v[16], v[17], v[18], v[19], v[20], v[21], v[22], v[23], v[24], v[25], v[26], v[27], v[28], v[29], v[30], v[31], v[32], v[33], v[34], v[35], v[36], v[37], v[38], v[39]);
      // Gán qua biến trung gian: ghi thẳng bằng $fscanf không kích hoạt logic tổ hợp trong Verilator.
      c_mode = v[0];
      c_rdy_pct = v[1];
      c_slow = v[2];
      c_lead = v[3];
      c_max = v[4];
      c_seed = v[5];
      c_ip_ver = v[6];
      c_csum_v4 = v[7];
      c_ip_size = v[8];
      c_inc = v[9];
      c_inc2 = v[10];
      c_pace = v[11];
      c_ports = v[12];
      c_dmac = v[13];
      c_smac = v[14];
      c_v4s = v[15];
      c_v4d = v[16];
      c_v4csum = v[17];
      c_tosttl = v[18];
      c_v6s = v[19];
      c_v6d = v[20];
      c_injctl = v[21];
      c_dropn = v[22];
      c_dupn = v[23];
      c_reon = v[24];
      c_corn = v[25];
      c_limit = v[26];
      c_burstn = v[27];
      c_burstp = v[28];
      c_bcastn = v[29];
      c_seqstart = v[30];
      c_srcport = v[31];
      c_learn = v[32];
      c_tid = v[33];
      c_start = v[34];
      c_dur = v[35];
      c_ph2 = v[36];
      c_lint = v[37];
      c_stop_at = v[38];
      c_rsv = v[39];
      if (n != 40) break;
      run_trial();
      ntrial++;
    end
    $display("tb_tx DW=%0d: %0d trial", DW, ntrial);
    $fclose(fd_out);
    $finish;
  end

  task automatic run_trial();
    int cyc;
    // Nhảy timebase tới start_tb − lead khi generator rảnh.
    @(negedge clk);
    tb_load = 1'b1; tb_load_val = c_start - 64'(c_lead);
    cnt_clear = 1'b1;
    axis_err = 0; retract = 0;
    @(negedge clk);
    tb_load = 1'b0; cnt_clear = 1'b0;
    slow_en = (c_slow != 0);
    void'($urandom(c_seed));
    trial_start = 1'b1;
    @(negedge clk);
    trial_start = 1'b0;
    cyc = 0;
    while (gen_busy && cyc < int'(c_max)) begin
      trial_stop = (c_stop_at != 0) && (tb_now >= c_stop_at);
      @(negedge clk);
      cyc++;
    end
    trial_stop = 1'b0;
    if (gen_busy) $display("TIMEOUT trial @tb=%0d", tb_now);
    // Để slow path phát nốt khung đang dở rồi tắt.
    slow_en_off();
    repeat (8) @(negedge clk);
    $fwrite(fd_out, "R %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d %0d\n",
            tx_pkts, tx_first_tb, tx_last_tb, learn_tx, inj_drop, inj_dup, inj_reorder, inj_corrupt, bcast_tx,
            phase2_tb, gen_end_tb, gen_underrun, axis_err, retract, slow_tx_pkts, slow_tx_bytes, gen_busy);
  endtask

  task automatic slow_en_off();
    int guard;
    guard = 0;
    while (s_active && guard < 200000) begin @(negedge clk); guard++; end
    slow_en = 1'b0;
    while (m_inpkt && guard < 400000) begin @(negedge clk); guard++; end
  endtask

endmodule
