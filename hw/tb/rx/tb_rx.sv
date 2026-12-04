// tb_rx — testbench của tp_rx (A3). Đọc file lệnh do rx_stim.py sinh, đẩy beat vào C3 RX, chụp và in bộ đếm.
// Python so kết quả với mô hình A1 (bit-exact). Chạy bằng Verilator (--timing).
//
// File lệnh, mỗi dòng một lệnh:
//   CFG <tên> <hex>                      nạp cấu hình (IPVER PMAC IPV4 IPV6 TPORT MC0..MC3 MCEN MASK TRIAL SEQS HOFF HSH)
//   CLR                                  xung CLEAR, chờ xong
//   FRM <rx_tb hex> <số beat>            tiếp theo là từng beat: <tdata hex, byte 0 ở bit thấp> <tkeep hex> <tlast> <tuser>
//   IDLE <n>                             n chu kỳ không có beat
//   SLOWRDY <0|1|2>                      tready của slow RX: 0 = luôn 0, 1 = luôn 1, 2 = ngẫu nhiên
//   CLRIN <n>                            xung CLEAR sau n chu kỳ, chạy song song với các khung kế tiếp; in "CLRK <k>"
//                                        với k = số bản ghi khung trong đoạn được tính trước CLEAR
//   SNAP <tag>                           chờ pipeline và slow RX rỗng (nếu tready ≠ 0), SNAPSHOT, in mọi bộ đếm
//   END
// Plusarg: +cmd=<file> +out=<file> +gap=<0..100> (% chu kỳ chèn rỗng trong và giữa khung) +seed=<n>
// Đầu ra: "CNT <tag> <addr hex> <value hex>", "SLB <tdata hex> <tkeep hex> <tlast>", "SNAP <tag>", "ERR <msg>", "DONE".

`timescale 1ns/1ps

module tb_rx;
  parameter int DW = 8;
  parameter int SLOW_BYTES = 8192;

  logic clk = 1'b0;
  logic rst = 1'b1;
  always #2 clk = ~clk;

  logic [8*DW-1:0] rx_tdata;
  logic [DW-1:0]   rx_tkeep;
  logic            rx_tlast, rx_tvalid, rx_tuser;
  logic [63:0]     tb_now;

  logic            cfg_ip_ver;
  logic [47:0]     cfg_port_mac;
  logic [31:0]     cfg_ipv4;
  logic [127:0]    cfg_ipv6;
  logic [15:0]     cfg_test_port;
  logic [4*48-1:0] cfg_mcast_mac;
  logic [3:0]      cfg_mcast_en;
  logic [5:0]      cfg_cls_to_linux;
  logic [7:0]      cfg_trial_id;
  logic [31:0]     cfg_seq_start, cfg_hist_offset;
  logic [4:0]      cfg_hist_shift;

  logic            snap_req, clear_req, snap_done, clear_done;
  logic [15:0]     rd_addr;
  logic [63:0]     rd_data;
  logic            rd_hit;
  logic [8*DW-1:0] slow_tdata;
  logic [DW-1:0]   slow_tkeep;
  logic            slow_tlast, slow_tvalid, slow_tready;
  logic            err_spacing;

  tp_rx #(.DW(DW), .SLOW_BYTES(SLOW_BYTES)) dut (.*);

  int    fo;
  int    gap_pct = 0;
  int    seed = 1;
  int    rdy_mode = 1;
  int    nerr = 0;
  int    snap_every = 0;      // +snapevery=N: chụp giữa dòng gói mỗi N chu kỳ và kiểm tính nhất quán
  int    nsnap_mid = 0;
  bit    main_snap_busy = 1'b0;

  // Slow RX: tready theo chế độ, in mọi beat được nhận
  always @(negedge clk) begin
    case (rdy_mode)
      0: slow_tready <= 1'b0;
      1: slow_tready <= 1'b1;
      default: slow_tready <= ($urandom % 100) < 60;
    endcase
  end
  always @(posedge clk) begin
    if (!rst && slow_tvalid && slow_tready) $fdisplay(fo, "SLB %h %h %0d", slow_tdata, slow_tkeep, slow_tlast);
    if (!rst && err_spacing) begin
      $fdisplay(fo, "ERR spacing");
      nerr++;
    end
  end

  // Kiểm luồng slow RX ra: tvalid không đứt giữa khung khi tready = 1 (dữ liệu đã commit)
  logic slow_in_frame = 1'b0;
  always @(posedge clk) begin
    if (!rst) begin
      if (slow_tvalid && slow_tready) slow_in_frame <= !slow_tlast;
      if (slow_in_frame && !slow_tvalid) begin
        $fdisplay(fo, "ERR slow_tvalid_gap");
        nerr++;
      end
    end
  end

  // Đếm bản ghi khung (một mỗi khung) để biết CLEAR giữa dòng cắt ở khung nào
  int  nrec = 0;
  always @(posedge clk) if (!rst && dut.u_cls.rec_valid) nrec <= nrec + 1;

  int clr_wait = 0;
  task automatic clear_in(int n);
    clr_wait = n;
    fork
      begin
        int k;
        for (int c = 0; c < clr_wait; c++) @(negedge clk);
        clear_req = 1'b1;
        @(posedge clk);
        k = nrec + (dut.u_cls.rec_valid ? 1 : 0);   // bản ghi cùng chu kỳ CLEAR bị xóa
        @(negedge clk);
        clear_req = 1'b0;
        $fdisplay(fo, "CLRK %0d", k);
      end
    join_none
  endtask

  task automatic idle_cycle();
    rx_tvalid = 1'b0;
    rx_tlast  = 1'b0;
    rx_tuser  = 1'b0;
    rx_tdata  = {DW{8'hA5}};      // rác khi tvalid = 0
    rx_tkeep  = '0;
    @(negedge clk);
  endtask

  task automatic maybe_gap();
    while (gap_pct > 0 && ($urandom % 100) < gap_pct) idle_cycle();
  endtask

  task automatic pulse(ref logic s);
    s = 1'b1;
    @(negedge clk);
    s = 1'b0;
  endtask

  // Chụp giữa dòng gói: kiểm các bất biến chỉ đúng khi snapshot nguyên tử (REQ-046)
  //   rx_total = tổng các loại; cls_test = rx_pkts + stale + learn_rx + bcast_rx;
  //   lat_count = rx_pkts − dup − payload_err = tổng histogram; jit_count = max(lat_count − 1, 0)
  initial begin
    void'($value$plusargs("snapevery=%d", snap_every));
    if (snap_every > 0) begin
      @(negedge clk);
      while (rst) @(negedge clk);
      forever begin
        repeat (snap_every) @(negedge clk);
        if (!main_snap_busy) begin
          logic [63:0] sum_cls, sum_h, lc;
          snap_req = 1'b1;
          @(negedge clk);
          snap_req = 1'b0;
          while (!snap_done) @(negedge clk);
          sum_cls = 0;
          for (int i = 1; i <= 10; i++) sum_cls += dut.u_cnt.shd[i];
          sum_h = 0;
          for (int b = 0; b < 64; b++) sum_h += dut.u_chk.hshd[b];
          lc = dut.u_chk.shd[9];
          if (sum_cls != dut.u_cnt.shd[0] ||
              dut.u_cnt.shd[10] != dut.u_chk.shd[0] + dut.u_chk.shd[2] + dut.u_chk.shd[3] + dut.u_chk.shd[17] ||
              lc != dut.u_chk.shd[0] - dut.u_chk.shd[8] - dut.u_chk.shd[4] || lc != sum_h ||
              dut.u_chk.shd[12] != ((lc == 0) ? 64'd0 : lc - 1)) begin
            $fdisplay(fo, "ERR snapshot_inconsistent total=%0d sum=%0d test=%0d rx_pkts=%0d lc=%0d hist=%0d jc=%0d",
                      dut.u_cnt.shd[0], sum_cls, dut.u_cnt.shd[10], dut.u_chk.shd[0], lc, sum_h, dut.u_chk.shd[12]);
            nerr++;
          end
          nsnap_mid++;
        end
      end
    end
  end

  task automatic drain();
    // pipeline: s1, s2, C1..C3 — 8 chu kỳ là đủ; chờ slow RX rỗng khi có tready
    repeat (8) idle_cycle();
    if (rdy_mode != 0) begin
      int k = 0;
      while ((dut.u_slow.rd != dut.u_slow.cm || slow_tvalid) && k < 100000) begin
        idle_cycle();
        k++;
      end
    end
  endtask

  initial begin
    string cmdf, outf, cmd, name, tag;
    int    fd, r, nb, n;
    logic [63:0]     v64;
    logic [127:0]    v128;
    logic [8*DW-1:0] d;
    logic [DW-1:0]   k;
    int              l, u;

    if (!$value$plusargs("cmd=%s", cmdf)) $fatal(1, "thiếu +cmd");
    if (!$value$plusargs("out=%s", outf)) outf = "tb_rx.out";
    void'($value$plusargs("gap=%d", gap_pct));
    void'($value$plusargs("seed=%d", seed));
    void'($urandom(seed));
    fd = $fopen(cmdf, "r");
    fo = $fopen(outf, "w");
    if (fd == 0 || fo == 0) $fatal(1, "không mở được file");

    {rx_tvalid, rx_tlast, rx_tuser} = '0;
    rx_tdata = '0; rx_tkeep = '0; tb_now = '0;
    {snap_req, clear_req} = '0;
    rd_addr = '0;
    cfg_ip_ver = 0; cfg_port_mac = '0; cfg_ipv4 = '0; cfg_ipv6 = '0; cfg_test_port = 16'd50000;
    cfg_mcast_mac = '0; cfg_mcast_en = '0; cfg_cls_to_linux = '0; cfg_trial_id = 8'd1;
    cfg_seq_start = '0; cfg_hist_offset = '0; cfg_hist_shift = '0;

    repeat (4) @(negedge clk);
    rst = 1'b0;
    @(negedge clk);

    forever begin
      r = $fscanf(fd, "%s", cmd);
      if (r != 1 || cmd == "END") break;
      if (cmd == "CFG") begin
        r = $fscanf(fd, "%s %h", name, v128);
        v64 = v128[63:0];
        case (name)
          "IPVER": cfg_ip_ver = v64[0];
          "PMAC":  cfg_port_mac = v64[47:0];
          "IPV4":  cfg_ipv4 = v64[31:0];
          "IPV6":  cfg_ipv6 = v128;
          "TPORT": cfg_test_port = v64[15:0];
          "MC0":   cfg_mcast_mac[0*48 +: 48] = v64[47:0];
          "MC1":   cfg_mcast_mac[1*48 +: 48] = v64[47:0];
          "MC2":   cfg_mcast_mac[2*48 +: 48] = v64[47:0];
          "MC3":   cfg_mcast_mac[3*48 +: 48] = v64[47:0];
          "MCEN":  cfg_mcast_en = v64[3:0];
          "MASK":  cfg_cls_to_linux = v64[5:0];
          "TRIAL": cfg_trial_id = v64[7:0];
          "SEQS":  cfg_seq_start = v64[31:0];
          "HOFF":  cfg_hist_offset = v64[31:0];
          "HSH":   cfg_hist_shift = v64[4:0];
          default: $fatal(1, "CFG lạ %s", name);
        endcase
      end else if (cmd == "CLR") begin
        main_snap_busy = 1'b1;
        repeat (8) idle_cycle();
        pulse(clear_req);
        n = 0;
        while (!clear_done) begin
          @(negedge clk);
          n++;
          if (n > 100) $fatal(1, "CLEAR không xong");
        end
        main_snap_busy = 1'b0;
        nrec = 0;
      end else if (cmd == "CLRIN") begin
        r = $fscanf(fd, "%d", n);
        clear_in(n);
      end else if (cmd == "IDLE") begin
        r = $fscanf(fd, "%d", n);
        repeat (n) idle_cycle();
      end else if (cmd == "SLOWRDY") begin
        r = $fscanf(fd, "%d", rdy_mode);
      end else if (cmd == "FRM") begin
        r = $fscanf(fd, "%h %d", v64, nb);
        maybe_gap();
        for (int b = 0; b < nb; b++) begin
          r = $fscanf(fd, "%h %h %d %d", d, k, l, u);
          if (b > 0) maybe_gap();
          if (b == 0) tb_now = v64;      // SOP ở timebase = rx_tb
          else        tb_now = tb_now + 1;
          rx_tdata  = d;
          // byte ngoài tkeep: rác, classifier phải bỏ qua
          for (int i = 0; i < DW; i++) if (!k[i]) rx_tdata[8*i +: 8] = 8'h5A;
          rx_tkeep  = k;
          rx_tlast  = (l != 0);
          rx_tuser  = (u != 0);
          rx_tvalid = 1'b1;
          @(negedge clk);
        end
        rx_tvalid = 1'b0;
      end else if (cmd == "SNAP") begin
        r = $fscanf(fd, "%s", tag);
        main_snap_busy = 1'b1;
        drain();
        pulse(snap_req);
        n = 0;
        while (!snap_done) begin
          @(negedge clk);
          n++;
          if (n > 100) $fatal(1, "SNAPSHOT không xong");
        end
        for (int a = 16'h300; a < 16'h700; a += 8) begin
          rd_addr = 16'(a);
          #0.1;
          if (rd_hit) $fdisplay(fo, "CNT %s %h %h", tag, rd_addr, rd_data);
        end
        $fdisplay(fo, "SNAP %s", tag);
        main_snap_busy = 1'b0;
      end else begin
        $fatal(1, "lệnh lạ %s", cmd);
      end
    end
    repeat (20) idle_cycle();
    $fdisplay(fo, "MIDSNAP %0d", nsnap_mid);
    $fdisplay(fo, "DONE %0d", nerr);
    $fclose(fo);
    $finish;
  end

endmodule
