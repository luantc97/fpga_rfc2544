// tb_top.sv — Cosim tp_top (A2 + A3 + A4) với hai tp_mac_model nối chéo qua "DUT" (cáp thẳng, trễ cố định).
// Điều khiển bằng file lệnh do hw/tb/top/run_top.py sinh (+cmd=…), ghi log (+log=…) để Python so với mô hình A1.
//
// Lệnh (mỗi dòng):
//   W <addr> <data>           ghi AXI-Lite (hex)
//   R <addr> <tag>            đọc, log "R <tag> <data>"
//   WAITST <mask> <val> <max> đọc TRIAL_STATUS tới khi (d & mask) == val, tối đa <max> lần; log "WAITST <ok> <d>"
//   SLEEP <n>                 chờ n chu kỳ tb_clk
//   SNAP <p> / CLEAR <p>      SNAP_CTRL cổng p (0/1) rồi chờ SNAP_DONE / CLEAR_DONE
//   DUMP <p>                  đọc mọi bộ đếm 64 bit 0x200…0x6F8 của cổng p, log "CNT <p> <off> <value>"
//   CAP <0|1>                 tắt/bật ghi khung
//   MARK <text>               log "MARK <text>"
// Log khung: "TX <p> <hex>" (khung C3 TX của cổng p), "RX <p> <rx_tb> <err> <hex>" (khung C3 RX, rx_tb = timebase
// miền rxk mà tp_rx dùng ở beat SOP).
// Kiểm thêm trong SV: tp_mac_model không thấy vi phạm giao thức C3; generator không báo underrun (cả tín hiệu gỡ lỗi lẫn
// bit PORT_STATUS.GEN_UNDERRUN đọc qua AXI-Lite).
module tb_top;
  import tp_regs_pkg::*;

  parameter int DW = 8;
  localparam int NP = 2;
  localparam int W8 = 8 * DW;
  localparam int BPC = (DW == 8) ? 8000 : 32000;
  localparam int DUT_LAT = 7;          // trễ "DUT" (chu kỳ), cộng thêm trễ của hai mô hình MAC

  logic ax = 0, tb = 0, ck1 = 0, ck2 = 0;
  always #5.0 ax = ~ax;
  always #3.2 tb = ~tb;
  initial begin #0.9; forever #3.2 ck1 = ~ck1; end
  initial begin #2.3; forever #3.2 ck2 = ~ck2; end
  logic ax_rst = 1, tb_rst = 1, mac_rst = 1;

  // AXI-Lite
  logic [15:0] awaddr = 0, araddr = 0; logic awvalid = 0, awready, wvalid = 0, wready, bvalid;
  logic [31:0] wdata = 0, rdata; logic [3:0] wstrb = 4'hF; logic [1:0] bresp, rresp;
  logic arvalid = 0, arready, rvalid, irq;

  // C3 + bên cạnh
  logic [NP-1:0] txk, rxk;
  assign txk = {ck2, ck1};
  assign rxk = {ck2, ck1};
  logic [NP*W8-1:0] tx_tdata, rx_tdata;
  logic [NP*DW-1:0] tx_tkeep, rx_tkeep;
  logic [NP-1:0] tx_tlast, tx_tvalid, tx_tready, rx_tlast, rx_tvalid, rx_tuser, link_up, block_lock, dp_reset, pma_lb;
  logic [NP*2-1:0] speed_act, speed_req;
  logic [NP-1:0] underrun;
  logic [NP*W8-1:0] srx_tdata; logic [NP*DW-1:0] srx_tkeep; logic [NP-1:0] srx_tlast, srx_tvalid, stx_tready;

  tp_top #(.NP(NP), .DW(DW), .TB_FREQ_HZ(156_250_000), .VARIANT(DW == 8 ? 1 : 2), .BUILD_ID(42)) u_top (
    .axil_clk(ax), .axil_rst(ax_rst),
    .s_awaddr(awaddr), .s_awvalid(awvalid), .s_awready(awready), .s_wdata(wdata), .s_wstrb(wstrb), .s_wvalid(wvalid),
    .s_wready(wready), .s_bresp(bresp), .s_bvalid(bvalid), .s_bready(1'b1), .s_araddr(araddr), .s_arvalid(arvalid),
    .s_arready(arready), .s_rdata(rdata), .s_rresp(rresp), .s_rvalid(rvalid), .s_rready(1'b1), .irq,
    .tb_clk(tb), .tb_rst,
    .txk_clk(txk), .tx_tdata, .tx_tkeep, .tx_tlast, .tx_tvalid, .tx_tready,
    .rxk_clk(rxk), .rx_tdata, .rx_tkeep, .rx_tlast, .rx_tvalid, .rx_tuser,
    .link_up, .block_lock, .speed_act, .speed_req, .dp_reset, .pma_loopback(pma_lb),
    .mod_present('0), .mod_los('0),
    .slow_tx_tdata('0), .slow_tx_tkeep('0), .slow_tx_tlast('0), .slow_tx_tvalid('0), .slow_tx_tready(stx_tready),
    .slow_rx_tdata(srx_tdata), .slow_rx_tkeep(srx_tkeep), .slow_rx_tlast(srx_tlast), .slow_rx_tvalid(srx_tvalid),
    .slow_rx_tready('1),
    .gen_underrun(underrun));

  // Hai mô hình MAC, dây nối chéo qua đường trễ
  logic [W8-1:0] wtd [NP]; logic [DW-1:0] wtk [NP]; logic wtl [NP], wtv [NP];
  logic [W8-1:0] wrd [NP]; logic [DW-1:0] wrk [NP]; logic wrl [NP], wrv [NP];
  int unsigned perr [NP], swd [NP], dummy [NP][4];

  for (genvar k = 0; k < NP; k++) begin : g_mac
    tp_mac_model #(.DW(DW), .BPC_X1000_10G(BPC), .BPC_X1000_40G(BPC), .SPEEDS(DW == 8 ? 3'b011 : 3'b100),
                   .SPEED_INIT(DW == 8 ? 2'd1 : 2'd2), .TX_LAT(3), .RX_LAT(4), .RX_GARBAGE(1),
                   .SEED(32'h1000 + k)) u_mac (
      .tx_clk(txk[k]), .rx_clk(rxk[k]), .rst(mac_rst),
      .tx_tdata(tx_tdata[W8*k +: W8]), .tx_tkeep(tx_tkeep[DW*k +: DW]), .tx_tlast(tx_tlast[k]),
      .tx_tvalid(tx_tvalid[k]), .tx_tready(tx_tready[k]),
      .rx_tdata(rx_tdata[W8*k +: W8]), .rx_tkeep(rx_tkeep[DW*k +: DW]), .rx_tlast(rx_tlast[k]),
      .rx_tvalid(rx_tvalid[k]), .rx_tuser(rx_tuser[k]),
      .link_up(link_up[k]), .block_lock(block_lock[k]), .speed_act(speed_act[2*k +: 2]),
      .speed_req(speed_req[2*k +: 2]), .dp_reset(dp_reset[k]), .stat_rx_pause(), .pma_loopback(pma_lb[k]),
      .wire_tx_tdata(wtd[k]), .wire_tx_tkeep(wtk[k]), .wire_tx_tlast(wtl[k]), .wire_tx_tvalid(wtv[k]),
      .wire_rx_tdata(wrd[k]), .wire_rx_tkeep(wrk[k]), .wire_rx_tlast(wrl[k]), .wire_rx_tvalid(wrv[k]),
      .wire_rx_tuser(1'b0),
      .tx_frames(dummy[k][0]), .tx_wire_frames(dummy[k][1]), .rx_frames(dummy[k][2]), .rx_dropped(dummy[k][3]),
      .proto_err(perr[k]), .sop_withdraw(swd[k]));
  end

  // "DUT": cáp thẳng p1 ↔ p2 với trễ DUT_LAT chu kỳ (hai cổng cùng tần số, khác pha: mỗi beat được thấy đúng 1 lần)
  logic [W8-1:0] dl_d [NP][DUT_LAT]; logic [DW-1:0] dl_k [NP][DUT_LAT]; logic dl_l [NP][DUT_LAT], dl_v [NP][DUT_LAT];
  for (genvar k = 0; k < NP; k++) begin : g_dut
    always @(posedge txk[k]) begin
      dl_d[k][0] <= wtd[k]; dl_k[k][0] <= wtk[k]; dl_l[k][0] <= wtl[k]; dl_v[k][0] <= wtv[k] && !mac_rst;
      for (int i = 1; i < DUT_LAT; i++) begin
        dl_d[k][i] <= dl_d[k][i-1]; dl_k[k][i] <= dl_k[k][i-1]; dl_l[k][i] <= dl_l[k][i-1]; dl_v[k][i] <= dl_v[k][i-1];
      end
    end
    assign wrd[k] = dl_d[1-k][DUT_LAT-1];
    assign wrk[k] = dl_k[1-k][DUT_LAT-1];
    assign wrl[k] = dl_l[1-k][DUT_LAT-1];
    assign wrv[k] = dl_v[1-k][DUT_LAT-1];
  end

  // ---------------------------------------------------------------------------------------------------------------
  // Ghi khung
  int  logf;
  bit  cap = 1;
  string tx_hex [NP], rx_hex [NP];
  bit  tx_in [NP], rx_in [NP];
  logic [63:0] rx_tb_sop [NP];
  logic [63:0] now_rx [NP];
  assign now_rx[0] = u_top.g_port[0].u_port.now_rx;
  assign now_rx[1] = u_top.g_port[1].u_port.now_rx;

  for (genvar k = 0; k < NP; k++) begin : g_cap
    logic ur_q = 1'b0;
    always @(posedge txk[k]) begin
      ur_q <= underrun[k];
      if (underrun[k] && !ur_q) $fdisplay(logf, "UNDERRUN_EV %0d", k);
    end
    always @(posedge txk[k]) if (cap && tx_tvalid[k] && tx_tready[k]) begin
      for (int i = 0; i < DW; i++) if (tx_tkeep[DW*k + i]) tx_hex[k] = {tx_hex[k], $sformatf("%02x", tx_tdata[W8*k + 8*i +: 8])};
      if (tx_tlast[k]) begin $fdisplay(logf, "TX %0d %s", k, tx_hex[k]); tx_hex[k] = ""; end
    end
    always @(posedge rxk[k]) if (cap && rx_tvalid[k]) begin
      if (!rx_in[k]) rx_tb_sop[k] = now_rx[k];
      rx_in[k] = !rx_tlast[k];
      for (int i = 0; i < DW; i++) if (rx_tkeep[DW*k + i]) rx_hex[k] = {rx_hex[k], $sformatf("%02x", rx_tdata[W8*k + 8*i +: 8])};
      if (rx_tlast[k]) begin
        $fdisplay(logf, "RX %0d %0d %0d %s", k, rx_tb_sop[k], rx_tuser[k], rx_hex[k]);
        rx_hex[k] = "";
      end
    end
  end

  // ---------------------------------------------------------------------------------------------------------------
  // BFM AXI-Lite (lái ở sườn xuống)
  task automatic axw(input logic [15:0] a, input logic [31:0] d);
    bit aw_done = 0, w_done = 0;
    @(negedge ax);
    awaddr = a; awvalid = 1; wdata = d; wstrb = 4'hF; wvalid = 1;
    while (!(aw_done && w_done)) begin
      bit aw_hs = awvalid && awready, w_hs = wvalid && wready;
      @(negedge ax);
      if (aw_hs) begin awvalid = 0; aw_done = 1; end
      if (w_hs)  begin wvalid = 0;  w_done = 1; end
    end
    while (!bvalid) @(negedge ax);
    @(negedge ax);
  endtask
  task automatic axr(input logic [15:0] a, output logic [31:0] d);
    bit hs = 0;
    @(negedge ax);
    araddr = a; arvalid = 1;
    while (!hs) begin hs = arvalid && arready; @(negedge ax); end
    arvalid = 0;
    while (!rvalid) @(negedge ax);
    d = rdata;
    @(negedge ax);
  endtask
  function automatic logic [15:0] pbase(input int p);
    return (p == 0) ? PORT_BASE_P1 : PORT_BASE_P2;
  endfunction

  // ---------------------------------------------------------------------------------------------------------------
  initial begin
    string cmdfile, logfile, line, op, tag;
    int fd, n;
    logic [31:0] a, d, m, v, mx;
    if (!$value$plusargs("cmd=%s", cmdfile)) $fatal(1, "thiếu +cmd=");
    if (!$value$plusargs("log=%s", logfile)) logfile = "top.log";
    fd = $fopen(cmdfile, "r");
    if (fd == 0) $fatal(1, "không mở được %s", cmdfile);
    logf = $fopen(logfile, "w");
    $fdisplay(logf, "DW %0d", DW);
    repeat (5) @(posedge ax);
    ax_rst = 0; tb_rst = 0; mac_rst = 0;
    repeat (200) @(posedge ax);
    while (!$feof(fd)) begin
      void'($fgets(line, fd));
      if (line.len() == 0 || line[0] == "#" || line[0] == "\n") continue;
      n = $sscanf(line, "%s", op);
      case (op)
        "W": begin void'($sscanf(line, "W %h %h", a, d)); axw(a[15:0], d); end
        "R": begin void'($sscanf(line, "R %h %s", a, tag)); axr(a[15:0], d); $fdisplay(logf, "R %s %0d", tag, d); end
        "WAITST": begin
          int i;
          void'($sscanf(line, "WAITST %h %h %d", m, v, mx));
          i = 0;
          do begin axr(G_TRIAL_STATUS, d); i++; if ((d & m) != v) repeat (20) @(posedge ax); end
          while ((d & m) != v && i < int'(mx));
          $fdisplay(logf, "WAITST %0d %0d", (d & m) == v, d);
        end
        "SLEEP": begin void'($sscanf(line, "SLEEP %d", mx)); repeat (mx) @(posedge tb); end
        "SNAP", "CLEAR": begin
          int p, i;
          void'($sscanf(line, "%s %d", op, p));
          axw(pbase(p) | P_SNAP_CTRL, (op == "SNAP") ? 32'h1 : 32'h2);
          i = 0;
          do begin axr(pbase(p) | P_SNAP_STATUS, d); i++; end while (!d[(op == "SNAP") ? 0 : 1] && i < 1000);
          if (i >= 1000) $fdisplay(logf, "ERROR %s %0d không xong", op, p);
        end
        "DUMP": begin
          int p;
          logic [31:0] lo, hi;
          void'($sscanf(line, "DUMP %d", p));
          for (int off = 16'h200; off < 16'h700; off += 8) begin
            if (off >= 16'h260 && off < 16'h300) continue;
            if (off >= 16'h368 && off < 16'h400) continue;
            if (off >= 16'h4B0 && off < 16'h500) continue;
            axr(pbase(p) | 16'(off), lo); axr(pbase(p) | 16'(off + 4), hi);
            $fdisplay(logf, "CNT %0d %0d %0d", p, off, {hi, lo});
          end
        end
        "CAP":  begin void'($sscanf(line, "CAP %d", mx)); cap = (mx != 0); end
        "MARK": $fdisplay(logf, "%s", line.substr(0, line.len() - 2));
        default: $fdisplay(logf, "ERROR lệnh lạ: %s", line);
      endcase
    end
    repeat (100) @(posedge tb);
    // PORT_STATUS.GEN_UNDERRUN (C2 v1.1) dính qua mọi lần thử: đọc một lần ở cuối là đủ cho cả lượt chạy
    for (int p = 0; p < NP; p++) begin
      logic [31:0] st;
      axr(pbase(p) | P_PORT_STATUS, st);
      $fdisplay(logf, "URREG %0d %0d", p, st[P_PORT_STATUS_GEN_UNDERRUN_LSB]);
    end
    $fdisplay(logf, "MACERR %0d %0d", perr[0], perr[1]);
    $fdisplay(logf, "SOPWD %0d %0d", swd[0], swd[1]);
    $fdisplay(logf, "UNDERRUN %0d", underrun);
    $fdisplay(logf, "END");
    $fclose(logf);
    $finish;
  end
endmodule
