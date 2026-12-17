// tp_regs.sv — Khối thanh ghi AXI4-Lite 64 KB (hợp đồng C2, docs/04; ADR-008). Miền axil_clk, trừ phần lệnh/trạng thái
// trial ở tb_clk (qua tp_cdc_bus).
//
// Phần sinh từ YAML: tp_regs_pkg (offset, trường) và tp_regs_rw_pkg (lưu trữ, reset, ghi, đọc mọi thanh ghi RW).
// Phần viết tay ở đây: các quy tắc đặc biệt của docs/04 và kênh CDC.
//
//  - Cấu hình cổng (mọi thanh ghi RW của cổng, gồm PORT_CTRL): chỉ ghi được khi không có trial (khóa `lock` đặt ngay ở START trong miền axil, mở khi trial kết
//    thúc). Ghi khi khóa, hoặc IP_SIZE ngoài 46…1600 → bỏ qua, set PORT_STATUS.CFG_ERR. TRIAL_ID ghi 0 bị bỏ qua.
//  - Cấu hình cổng sang miền cổng: mỗi lần đổi, gửi cả khối tp_pcfg_t qua tp_cdc_bus (trong tp_port) kèm cờ hợp lệ;
//    START chỉ chuyển sang tp_trial khi mọi cổng đã nhận bản mới nhất (tối đa CFG_TIMEOUT_AXIL_CYCLES chu kỳ, quá thì
//    REJECTED: cổng không có clock).
//  - START bị từ chối (TRIAL_STATUS.REJECTED, ghi chú Q-43): mask rỗng; cổng phát có IP_VER = 6 và IP_SIZE < 64;
//    cổng phát đang DP_RESET; TRIAL_LEAD < MIN_LEAD_TICKS; cấu hình không tới được cổng. START khi đang khóa: bỏ qua.
//  - CLEAR khi đang khóa: bỏ qua, set CFG_ERR.
//  - Trạng thái trial (BUSY, DONE, ABORTED, LEARN_MODE, START_TB, END_TB) đi một khối qua tp_cdc_bus nên luôn nhất quán.
//  - Mọi giá trị đọc được đều nằm ở miền axil hoặc là shadow tĩnh (bộ đếm sau snapshot), nên đọc không bao giờ treo;
//    không cần SLVERR theo timeout (docs/04 §0). Offset không có: đọc 0, ghi bỏ qua, OKAY.
/* verilator lint_off UNUSEDSIGNAL */  // bit thấp địa chỉ AXI, các bit địa chỉ trong hàm giải mã
module tp_regs
  import tp_regs_pkg::*;
  import tp_regs_rw_pkg::*;
#(
  parameter int      NP             = 2,       // số cổng (= NP của C2)
  parameter longint  TB_FREQ_HZ     = 156_250_000,
  parameter int      DW             = 8,
  parameter longint  BUILD_ID       = 0,
  parameter longint  RTL_VERSION    = 64'h0001_0000,
  parameter int      VARIANT        = 1,             // 1 = bản 10G (PG292), 2 = bản 40G (PG211)
  parameter longint  CLK_HZ_1G      = 125_000_000,   // PORT_CLK_HZ danh định theo mode (tham số build của bản)
  parameter longint  CLK_HZ_10G     = 156_250_000,
  parameter longint  CLK_HZ_40G     = 156_250_000,
  parameter int      MIN_LEAD_TICKS = int'((TB_FREQ_HZ + 999_999) / 1_000_000),
  parameter logic [1:0] MOD_INFO_VALID = 2'd0         // 1 = board nối chân module (Q-04)
) (
  input  logic                axil_clk,
  input  logic                axil_rst,     // đồng bộ, mức cao
  // AXI4-Lite slave (địa chỉ byte trong khối 64 KB)
  input  logic [15:0]         s_awaddr,
  input  logic                s_awvalid,
  output logic                s_awready,
  input  logic [31:0]         s_wdata,
  input  logic [3:0]          s_wstrb,
  input  logic                s_wvalid,
  output logic                s_wready,
  output logic [1:0]          s_bresp,
  output logic                s_bvalid,
  input  logic                s_bready,
  input  logic [15:0]         s_araddr,
  input  logic                s_arvalid,
  output logic                s_arready,
  output logic [31:0]         s_rdata,
  output logic [1:0]          s_rresp,
  output logic                s_rvalid,
  input  logic                s_rready,
  output logic                irq,

  // ---- miền tb_clk: lệnh/trạng thái với tp_trial, timebase, đo tần số
  input  logic                tb_clk,
  input  logic [63:0]         tb_now,
  output logic                cmd_start,
  output logic                cmd_stop,
  output logic                cmd_learn,
  output logic [NP-1:0]    cmd_mask,
  output logic [7:0]          cmd_trial_id,
  output logic [63:0]         cmd_duration,
  output logic [31:0]         cmd_lead,
  output logic [63:0]         cmd_phase2,
  output logic [31:0]         cmd_learn_interval,
  input  logic                st_busy,
  input  logic                st_done,
  input  logic                st_aborted,
  input  logic                st_learn_mode,
  input  logic [63:0]         st_start_tb,
  input  logic [63:0]         st_end_tb,
  input  logic                st_irq_done,
  input  logic [NP*32-1:0] tx_meas_hz,   // từ tp_freqmeter (tb_clk)
  input  logic [NP*32-1:0] rx_meas_hz,

  // ---- mỗi cổng, miền axil_clk (tp_port lo CDC)
  output tp_pcfg_t            pcfg      [NP],
  output logic [NP-1:0]    pcfg_send,     // xung: gửi pcfg[k] sang miền cổng
  input  logic [NP-1:0]    pcfg_busy,     // kênh cấu hình cổng k đang gửi
  output logic [NP-1:0]    dp_reset,      // PORT_CTRL.DP_RESET (mức tĩnh)
  output logic [NP*2-1:0]  speed_req,     // PORT_SPEED_REQ (mức tĩnh)
  output logic [NP-1:0]    snap_req,      // xung
  output logic [NP-1:0]    clear_req,     // xung
  input  logic [NP-1:0]    snap_done,     // xung (đã về miền axil)
  input  logic [NP-1:0]    clear_done,
  output logic [15:0]         cnt_rd_addr,   // offset byte trong khối cổng, căn 8
  input  logic [NP*64-1:0] cnt_rd_data,   // shadow tĩnh, tổ hợp
  input  logic [NP-1:0]    cnt_rd_hit,
  // tín hiệu trạng thái (bất đồng bộ, tp_regs đồng bộ)
  input  logic [NP-1:0]    link_up,
  input  logic [NP-1:0]    block_lock,
  input  logic [NP*2-1:0]  speed_act,
  input  logic [NP-1:0]    gen_active,
  input  logic [NP-1:0]    mod_present,
  input  logic [NP-1:0]    mod_los,
  input  logic [NP-1:0]    gen_underrun   // mức dính từ tp_gen (txk), xóa ở trial_start; cạnh lên → GEN_UNDERRUN
);

  localparam tp_gcfg_t GCFG_RST = tp_gcfg_reset(TB_FREQ_HZ, longint'(DW), BUILD_ID, RTL_VERSION, longint'(VARIANT));
  localparam tp_pcfg_t PCFG_RST = tp_pcfg_reset(TB_FREQ_HZ, longint'(DW), BUILD_ID, RTL_VERSION, longint'(VARIANT));

  tp_gcfg_t gcfg;

  // =================================================================================================================
  // Đồng bộ tín hiệu trạng thái cổng
  logic [NP-1:0]   link_s, lock_s, gen_s, modp_s, modl_s, ur_s;
  logic [NP*2-1:0] spd_s;
  tp_cdc_sync #(.W(NP*6 + NP*2)) u_sync_st (
    .dst_clk(axil_clk), .src_d({link_up, block_lock, gen_active, mod_present, mod_los, gen_underrun, speed_act}),
    .dst_q({link_s, lock_s, gen_s, modp_s, modl_s, ur_s, spd_s}));

  // PORT_STATUS.GEN_UNDERRUN (ADR-017): dính, W1C. Đặt ở cạnh lên của gen_underrun đã đồng bộ, nên xóa bằng W1C xong
  // không bị đặt lại bởi chính lần thiếu khung cũ (tp_gen giữ mức tới trial_start kế tiếp).
  logic [NP-1:0]   ur_q, gen_ur;

  // speed_act: chỉ nhận giá trị đã ổn định 2 chu kỳ (2 bit đồng bộ riêng có thể lệch nhau một chu kỳ)
  logic [NP*2-1:0] spd_q, spd_stable;
  logic [15:0]        spd_changes [NP];
  logic [NP-1:0]   link_q;

  // =================================================================================================================
  // Trạng thái trial: tb_clk → axil (một khối nhất quán)
  localparam int STW = 4 + 64 + 64 + 8;
  logic [7:0]     done_cnt_tb = '0;
  logic [STW-1:0] st_tb_word, st_sent = '0, st_ax;
  logic           st_send, st_busy_cdc, st_valid_ax;
  assign st_tb_word = {st_learn_mode, st_aborted, st_done, st_busy, st_start_tb, st_end_tb, done_cnt_tb};
  always_ff @(posedge tb_clk) begin
    if (st_irq_done) done_cnt_tb <= done_cnt_tb + 1'b1;
    if (st_send) st_sent <= st_tb_word;
  end
  assign st_send = (st_tb_word != st_sent) && !st_busy_cdc;
  tp_cdc_bus #(.W(STW)) u_st (.src_clk(tb_clk), .src_send(st_send), .src_data(st_tb_word), .src_busy(st_busy_cdc),
                              .dst_clk(axil_clk), .dst_valid(st_valid_ax), .dst_data(st_ax));
  logic        ax_learn, ax_aborted, ax_done, ax_busy;
  logic [63:0] ax_start_tb, ax_end_tb;
  logic [7:0]  ax_done_cnt;
  assign {ax_learn, ax_aborted, ax_done, ax_busy, ax_start_tb, ax_end_tb, ax_done_cnt} = st_ax;

  // Tần số đo: tb_clk → axil, gửi lại liên tục
  logic [NP*64-1:0] meas_ax;
  logic                meas_busy, meas_valid_unused;
  tp_cdc_bus #(.W(NP*64)) u_meas (.src_clk(tb_clk), .src_send(!meas_busy), .src_data({tx_meas_hz, rx_meas_hz}),
                                     .src_busy(meas_busy), .dst_clk(axil_clk), .dst_valid(meas_valid_unused),
                                     .dst_data(meas_ax));

  // Timebase sang axil
  logic [63:0] tb_now_ax;
  tp_cdc_gray #(.W(64)) u_tbnow (.src_clk(tb_clk), .src_cnt(tb_now), .dst_clk(axil_clk), .dst_cnt(tb_now_ax));

  // Lệnh: axil → tb_clk
  localparam int CMW = 1 + NP + 8 + 64 + 32 + 64 + 32;
  logic           cmd_send, cmd_busy, cmd_valid_tb;
  logic [CMW-1:0] cmd_word, cmd_tb;
  logic           stop_ax;
  tp_cdc_bus #(.W(CMW)) u_cmd (.src_clk(axil_clk), .src_send(cmd_send), .src_data(cmd_word), .src_busy(cmd_busy),
                               .dst_clk(tb_clk), .dst_valid(cmd_valid_tb), .dst_data(cmd_tb));
  assign cmd_start = cmd_valid_tb;
  assign {cmd_learn, cmd_mask, cmd_trial_id, cmd_duration, cmd_lead, cmd_phase2, cmd_learn_interval} = cmd_tb;
  tp_cdc_pulse u_stop (.src_clk(axil_clk), .src_pulse(stop_ax), .dst_clk(tb_clk), .dst_pulse(cmd_stop));

  // =================================================================================================================
  // Trạng thái miền axil
  logic             lock;            // có trial (từ START được nhận tới khi trial kết thúc)
  logic [7:0]       lock_done_cnt;   // ax_done_cnt lúc START
  logic [7:0]       last_done_cnt;
  logic             lock_sent;       // lệnh START đã chuyển sang tb_clk
  logic             start_pend;      // START hợp lệ đang chờ cấu hình tới cổng
  int unsigned      start_wait;
  logic             rejected;
  logic [NP-1:0] pcfg_dirty, send_q;
  logic [NP-1:0] cfg_err, snap_ok, clear_ok;
  logic [15:0]      snap_cnt [NP];
  logic [2:0]       irq_st;
  logic [31:0]      tb_hi_latch;

  wire cfg_synced = (pcfg_dirty == '0) && (pcfg_busy == '0) && (send_q == '0);

  // ---- AXI-Lite: một giao dịch mỗi kênh
  logic        aw_ok, w_ok;
  logic [15:0] aw_addr;
  logic [31:0] w_data;
  logic [3:0]  w_strb;
  assign s_awready = !aw_ok && !s_bvalid;
  assign s_wready  = !w_ok && !s_bvalid;
  assign s_bresp   = 2'b00;
  assign s_rresp   = 2'b00;
  assign s_arready = !s_rvalid;

  function automatic logic [31:0] lohi(input logic [63:0] v, input logic [15:0] a);
    return a[2] ? v[63:32] : v[31:0];
  endfunction

  function automatic logic [31:0] speed_clk_hz(input logic [1:0] s);
    case (s)
      2'd0:    return 32'(CLK_HZ_1G);
      2'd2:    return 32'(CLK_HZ_40G);
      default: return 32'(CLK_HZ_10G);
    endcase
  endfunction
  function automatic logic [31:0] speed_mbps(input logic [1:0] s);
    case (s)
      2'd0:    return 32'd1000;
      2'd2:    return 32'd40000;
      default: return 32'd10000;
    endcase
  endfunction

  // Port index từ địa chỉ: p1 = 0x1xxx, p2 = 0x2xxx
  function automatic int port_of(input logic [15:0] a);
    for (int k = 0; k < NP; k++) if (a[15:12] == 4'(k + 1)) return k;
    return -1;
  endfunction

  // ---- đọc
  assign cnt_rd_addr = {4'h0, s_araddr[11:3], 3'b000};

  always_ff @(posedge axil_clk) begin
    if (axil_rst) begin
      s_rvalid <= 1'b0;
      s_rdata  <= '0;
      tb_hi_latch <= '0;
    end else begin
      if (s_rvalid && s_rready) s_rvalid <= 1'b0;
      if (s_arvalid && s_arready) begin
        logic [31:0] d;
        logic [15:0] a;
        int k;
        a = {s_araddr[15:2], 2'b00};
        d = '0;
        k = port_of(a);
        if (a[15:12] == 4'h0) begin
          if (!tp_gcfg_read(gcfg, a, d)) begin
            case (a)
              G_ID:            d = G_ID_RST;
              G_VERSION:       d = 32'(RTL_VERSION);
              G_BUILD_ID:      d = 32'(BUILD_ID);
              G_CAPS:          d = (32'(NP) << G_CAPS_NPORT_LSB) | (32'(HIST_BINS) << G_CAPS_HIST_BINS_LSB) |
                                   (32'(SEQ_WINDOW) << G_CAPS_SEQ_WINDOW_LSB) | (32'(1) << G_CAPS_RFC2544_LSB) |
                                   (32'(VARIANT == 1) << G_CAPS_MODE_SWITCH_LSB) | (32'(DW) << G_CAPS_DW_LSB);
              G_TB_FREQ_HZ:    d = 32'(TB_FREQ_HZ);
              G_VARIANT:       d = 32'(VARIANT);
              G_TB_NOW_LO:     begin d = tb_now_ax[31:0]; tb_hi_latch <= tb_now_ax[63:32]; end
              G_TB_NOW_HI:     d = tb_hi_latch;
              G_TRIAL_STATUS:  d = {27'd0, rejected, ax_learn, ax_aborted, ax_done, ax_busy};
              G_TRIAL_START_TB_LO, G_TRIAL_START_TB_HI: d = lohi(ax_start_tb, a);
              G_TRIAL_END_TB_LO,   G_TRIAL_END_TB_HI:   d = lohi(ax_end_tb, a);
              G_IRQ_STATUS:    d = {29'd0, irq_st};
              default:         d = '0;
            endcase
          end
        end else if (k >= 0) begin
          logic [15:0] po;
          po = {4'h0, a[11:0]};
          if (!tp_pcfg_read(pcfg[k], po, d)) begin
            case (po)
              P_PORT_STATUS:    d = 32'({gen_ur[k], MOD_INFO_VALID, modl_s[k], modp_s[k], gen_s[k], cfg_err[k], lock_s[k],
                                         link_s[k]});
              P_PORT_SPEED_ACT: d = {spd_changes[k], 14'd0, spd_stable[2*k +: 2]};
              P_LINE_RATE_MBPS: d = speed_mbps(spd_stable[2*k +: 2]);
              P_PORT_CLK_HZ:    d = speed_clk_hz(spd_stable[2*k +: 2]);
              P_TX_CLK_MEAS_HZ: d = meas_ax[NP*32 + 32*k +: 32];
              P_RX_CLK_MEAS_HZ: d = meas_ax[32*k +: 32];
              P_SNAP_STATUS:    d = {snap_cnt[k], 14'd0, clear_ok[k], snap_ok[k]};
              default:
                if (po >= P_TX_PKTS_LO && cnt_rd_hit[k]) d = lohi(cnt_rd_data[64*k +: 64], po);
                else d = '0;
            endcase
          end
        end
        s_rdata  <= d;
        s_rvalid <= 1'b1;
      end
    end
  end

  // ---- ghi + logic điều khiển
  always_ff @(posedge axil_clk) begin
    pcfg_send <= '0;
    snap_req  <= '0;
    clear_req <= '0;
    cmd_send  <= 1'b0;
    stop_ax   <= 1'b0;
    if (axil_rst) begin
      gcfg       <= GCFG_RST;
      for (int k = 0; k < NP; k++) begin
        pcfg[k]        <= PCFG_RST;
        snap_cnt[k]    <= '0;
        spd_changes[k] <= '0;
      end
      aw_ok <= 1'b0; w_ok <= 1'b0; s_bvalid <= 1'b0;
      aw_addr <= '0; w_data <= '0; w_strb <= '0;
      lock <= 1'b0; lock_done_cnt <= '0; lock_sent <= 1'b0; last_done_cnt <= '0;
      start_pend <= 1'b0; start_wait <= 0; rejected <= 1'b0;
      pcfg_dirty <= '1;          // gửi cấu hình reset sang cổng ngay khi có clock
      send_q <= '0;
      cfg_err <= '0; snap_ok <= '0; clear_ok <= '0;
      ur_q <= '0; gen_ur <= '0;
      irq_st <= '0; irq <= 1'b0;
      cmd_word <= '0;
      spd_q <= '0; spd_stable <= '0; link_q <= '0;
    end else begin
      // speed_act ổn định + đếm số lần đổi; link đổi → ngắt
      spd_q <= spd_s;
      link_q <= link_s;
      for (int k = 0; k < NP; k++) begin
        if (spd_s[2*k +: 2] == spd_q[2*k +: 2] && spd_s[2*k +: 2] != spd_stable[2*k +: 2]) begin
          spd_stable[2*k +: 2] <= spd_s[2*k +: 2];
          spd_changes[k]       <= spd_changes[k] + 1'b1;
        end
        if (k < 2 && link_s[k] != link_q[k]) irq_st[k + 1] <= 1'b1;
        if (snap_done[k])  begin snap_ok[k] <= 1'b1; snap_cnt[k] <= snap_cnt[k] + 1'b1; end
        if (clear_done[k]) clear_ok[k] <= 1'b1;
      end

      // trial kết thúc → mở khóa, ngắt
      if (st_valid_ax && lock && lock_sent && ax_done_cnt != lock_done_cnt) begin
        lock      <= 1'b0;
        lock_sent <= 1'b0;
      end
      if (st_valid_ax && ax_done_cnt != last_done_cnt) begin
        irq_st[0]     <= 1'b1;
        last_done_cnt <= ax_done_cnt;
      end

      // gửi cấu hình cổng khi có thay đổi
      send_q <= '0;
      for (int k = 0; k < NP; k++) begin
        if (pcfg_dirty[k] && !pcfg_busy[k] && !send_q[k]) begin
          pcfg_send[k]  <= 1'b1;
          send_q[k]     <= 1'b1;
          pcfg_dirty[k] <= 1'b0;
        end
      end

      // START đang chờ cấu hình tới cổng
      if (start_pend) begin
        if (cfg_synced && !cmd_busy) begin
          cmd_send      <= 1'b1;
          start_pend    <= 1'b0;
          lock_sent     <= 1'b1;
          lock_done_cnt <= ax_done_cnt;
        end else if (start_wait >= CFG_TIMEOUT_AXIL_CYCLES) begin
          start_pend <= 1'b0;
          rejected   <= 1'b1;
          lock       <= 1'b0;
        end else begin
          start_wait <= start_wait + 1;
        end
      end

      // AXI ghi
      if (s_awvalid && s_awready) begin aw_ok <= 1'b1; aw_addr <= {s_awaddr[15:2], 2'b00}; end
      if (s_wvalid && s_wready)   begin w_ok <= 1'b1; w_data <= s_wdata; w_strb <= s_wstrb; end
      if (s_bvalid && s_bready) s_bvalid <= 1'b0;
      if (aw_ok && w_ok) begin
        int k;
        aw_ok    <= 1'b0;
        w_ok     <= 1'b0;
        s_bvalid <= 1'b1;
        k = port_of(aw_addr);
        if (aw_addr[15:12] == 4'h0) begin
          tp_gcfg_t g;
          g = gcfg;
          if (aw_addr == G_TRIAL_ID && w_strb[0] && w_data[7:0] == 8'd0) begin
            // ghi 0 bị bỏ qua
          end else if (tp_gcfg_write(g, aw_addr, w_data, w_strb)) begin
            gcfg <= g;
          end else if (aw_addr == G_TRIAL_CTRL && w_strb[0]) begin
            if (w_data[G_TRIAL_CTRL_STOP_LSB] && lock) begin
              if (start_pend) begin start_pend <= 1'b0; lock <= 1'b0; end   // START chưa đi: hủy luôn
              else stop_ax <= 1'b1;
            end
            if (w_data[G_TRIAL_CTRL_START_LSB] && !lock) begin
              logic             bad;
              logic [NP-1:0] m;
              m = NP'(w_data >> G_TRIAL_CTRL_P1_TX_LSB);
              bad = (m == '0) || (gcfg.trial_lead < 32'(MIN_LEAD_TICKS));
              for (int j = 0; j < NP; j++) begin
                if (m[j]) begin
                  if (pcfg[j].port_ctrl[P_PORT_CTRL_DP_RESET_LSB]) bad = 1'b1;
                  if (pcfg[j].port_ctrl[P_PORT_CTRL_IP_VER_LSB] && pcfg[j].ip_size < 32'(IP_SIZE_MIN_V6)) bad = 1'b1;
                end
              end
              rejected <= bad;
              if (!bad) begin
                lock       <= 1'b1;
                start_pend <= 1'b1;
                start_wait <= 0;
                cmd_word   <= {w_data[G_TRIAL_CTRL_LEARN_LSB], m, gcfg.trial_id[7:0], gcfg.trial_duration,
                               gcfg.trial_lead, gcfg.trial_phase2, gcfg.learn_interval};
              end
            end
          end else if (aw_addr == G_IRQ_STATUS) begin
            irq_st <= irq_st & ~(w_data[2:0] & {3{w_strb[0]}});
          end
        end else if (k >= 0) begin
          tp_pcfg_t    p;
          logic [15:0] po;
          po = {4'h0, aw_addr[11:0]};
          p  = pcfg[k];
          if (tp_pcfg_write(p, po, w_data, w_strb)) begin
            if (lock) begin
              cfg_err[k] <= 1'b1;
            end else if (po == P_IP_SIZE && (p.ip_size < 32'(IP_SIZE_MIN_V4) || p.ip_size > 32'(IP_SIZE_MAX))) begin
              cfg_err[k] <= 1'b1;
            end else begin
              pcfg[k]       <= p;
              pcfg_dirty[k] <= 1'b1;
            end
          end else if (po == P_PORT_STATUS) begin
            if (w_strb[0] && w_data[P_PORT_STATUS_CFG_ERR_LSB]) cfg_err[k] <= 1'b0;
            if (w_strb[P_PORT_STATUS_GEN_UNDERRUN_LSB / 8] && w_data[P_PORT_STATUS_GEN_UNDERRUN_LSB]) gen_ur[k] <= 1'b0;
          end else if (po == P_SNAP_CTRL && w_strb[0]) begin
            if (w_data[P_SNAP_CTRL_SNAPSHOT_LSB]) begin snap_req[k] <= 1'b1; snap_ok[k] <= 1'b0; end
            if (w_data[P_SNAP_CTRL_CLEAR_LSB]) begin
              if (lock) cfg_err[k] <= 1'b1;
              else begin clear_req[k] <= 1'b1; clear_ok[k] <= 1'b0; end
            end
          end
        end
      end
      irq <= |(irq_st & gcfg.irq_enable[2:0]);
      // cạnh lên mới thắng W1C cùng chu kỳ (không mất sự kiện)
      ur_q <= ur_s;
      for (int j = 0; j < NP; j++) if (ur_s[j] && !ur_q[j]) gen_ur[j] <= 1'b1;
    end
  end

  always_comb for (int k = 0; k < NP; k++) dp_reset[k] = pcfg[k].port_ctrl[P_PORT_CTRL_DP_RESET_LSB];
  always_comb for (int k = 0; k < NP; k++) speed_req[2*k +: 2] = pcfg[k].port_speed_req[1:0];

endmodule
/* verilator lint_on UNUSEDSIGNAL */
