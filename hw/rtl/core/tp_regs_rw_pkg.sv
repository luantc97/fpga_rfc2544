// Generated from regs/tp_regs.yaml by regs/gen.py -- DO NOT EDIT
// Hợp đồng C2 v1.0. Thanh ghi RW: kiểu lưu trữ, reset, ghi, đọc.

/* verilator lint_off UNUSEDSIGNAL */  // hàm reset nhận mọi tham số build, không phải hàm nào cũng dùng hết
package tp_regs_rw_pkg;

  // Thanh ghi RW toàn cục
  typedef struct packed {
    logic [31:0] trial_id;  // TRIAL_ID
    logic [63:0] trial_duration;  // TRIAL_DURATION_LO/HI
    logic [31:0] trial_lead;  // TRIAL_LEAD
    logic [31:0] irq_enable;  // IRQ_ENABLE
    logic [31:0] learn_interval;  // LEARN_INTERVAL
    logic [31:0] scratch;  // SCRATCH
    logic [63:0] trial_phase2;  // TRIAL_PHASE2_LO/HI
  } tp_gcfg_t;

  function automatic tp_gcfg_t tp_gcfg_reset(input longint TB_FREQ_HZ, input longint DW, input longint BUILD_ID, input longint RTL_VERSION, input longint VARIANT);
    tp_gcfg_t c;
    c.trial_id = (32'(1) << 0);
    c.trial_duration = 64'h0;
    c.trial_lead = 32'(((TB_FREQ_HZ + 999999) / 1000000));
    c.irq_enable = 32'h0;
    c.learn_interval = 32'((TB_FREQ_HZ / 1000));
    c.scratch = 32'h0;
    c.trial_phase2 = 64'h0;
    return c;
  endfunction

  // Ghi một word 32 bit (byte enable strb) vào thanh ghi RW ở offset addr; trả 1 nếu addr là thanh ghi RW.
  function automatic bit tp_gcfg_write(inout tp_gcfg_t c, input logic [15:0] addr, input logic [31:0] data,
                                     input logic [3:0] strb);
    logic [31:0] be;
    for (int b = 0; b < 4; b++) be[8*b +: 8] = {8{strb[b]}};
    case (addr)
      16'h0028: begin c.trial_id = (c.trial_id & ~(be & 32'h000000FF)) | (data & be & 32'h000000FF); return 1'b1; end
      16'h0030: begin c.trial_duration[31:0] = (c.trial_duration[31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0034: begin c.trial_duration[63:32] = (c.trial_duration[63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0038: begin c.trial_lead = (c.trial_lead & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0054: begin c.irq_enable = (c.irq_enable & ~(be & 32'h00000007)) | (data & be & 32'h00000007); return 1'b1; end
      16'h0058: begin c.learn_interval = (c.learn_interval & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0060: begin c.scratch = (c.scratch & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0068: begin c.trial_phase2[31:0] = (c.trial_phase2[31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h006C: begin c.trial_phase2[63:32] = (c.trial_phase2[63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      default: return 1'b0;
    endcase
  endfunction

  // Đọc word 32 bit của thanh ghi RW ở offset addr; trả 1 nếu addr là thanh ghi RW.
  function automatic bit tp_gcfg_read(input tp_gcfg_t c, input logic [15:0] addr, output logic [31:0] data);
    data = '0;
    case (addr)
      16'h0028: begin data = c.trial_id; return 1'b1; end
      16'h0030: begin data = c.trial_duration[31:0]; return 1'b1; end
      16'h0034: begin data = c.trial_duration[63:32]; return 1'b1; end
      16'h0038: begin data = c.trial_lead; return 1'b1; end
      16'h0054: begin data = c.irq_enable; return 1'b1; end
      16'h0058: begin data = c.learn_interval; return 1'b1; end
      16'h0060: begin data = c.scratch; return 1'b1; end
      16'h0068: begin data = c.trial_phase2[31:0]; return 1'b1; end
      16'h006C: begin data = c.trial_phase2[63:32]; return 1'b1; end
      default: return 1'b0;
    endcase
  endfunction

  // Thanh ghi RW mỗi cổng
  typedef struct packed {
    logic [31:0] port_ctrl;  // PORT_CTRL
    logic [31:0] ip_size;  // IP_SIZE
    logic [31:0] rate_inc_frac;  // RATE_INC_FRAC
    logic [31:0] rate_inc_int;  // RATE_INC_INT
    logic [31:0] udp_ports;  // UDP_PORTS
    logic [31:0] port_speed_req;  // PORT_SPEED_REQ
    logic [63:0] dst_mac;  // DST_MAC_LO/HI
    logic [63:0] src_mac;  // SRC_MAC_LO/HI
    logic [31:0] ipv4_src;  // IPV4_SRC
    logic [31:0] ipv4_dst;  // IPV4_DST
    logic [31:0] ipv4_hdr_csum;  // IPV4_HDR_CSUM
    logic [31:0] tos_ttl;  // TOS_TTL
    logic [3:0][31:0] ipv6_src;  // IPV6_SRC0..3
    logic [3:0][31:0] ipv6_dst;  // IPV6_DST0..3
    logic [3:0][63:0] mcast_mac;  // MCAST_MAC_LO/HI[0..3]
    logic [31:0] mcast_en;  // MCAST_EN
    logic [31:0] cls_to_linux;  // CLS_TO_LINUX
    logic [31:0] hist_offset;  // HIST_OFFSET
    logic [31:0] hist_shift;  // HIST_SHIFT
    logic [31:0] inj_ctrl;  // INJ_CTRL
    logic [31:0] inj_drop_n;  // INJ_DROP_N
    logic [31:0] inj_dup_n;  // INJ_DUP_N
    logic [31:0] inj_reorder_n;  // INJ_REORDER_N
    logic [31:0] inj_corrupt_n;  // INJ_CORRUPT_N
    logic [63:0] pkt_limit;  // PKT_LIMIT_LO/HI
    logic [31:0] rate2_inc_frac;  // RATE2_INC_FRAC
    logic [31:0] rate2_inc_int;  // RATE2_INC_INT
    logic [31:0] burst_n;  // BURST_N
    logic [31:0] burst_period;  // BURST_PERIOD
    logic [31:0] bcast_n;  // BCAST_N
    logic [31:0] seq_start;  // SEQ_START
  } tp_pcfg_t;

  function automatic tp_pcfg_t tp_pcfg_reset(input longint TB_FREQ_HZ, input longint DW, input longint BUILD_ID, input longint RTL_VERSION, input longint VARIANT);
    tp_pcfg_t c;
    c.port_ctrl = (32'(0) << 0) | (32'(0) << 1) | (32'(1) << 2) | (32'(0) << 3) | (32'(0) << 4);
    c.ip_size = (32'(64) << 0);
    c.rate_inc_frac = 32'h0;
    c.rate_inc_int = (32'(0) << 0);
    c.udp_ports = (32'(50000) << 0) | (32'(50001) << 16);
    c.port_speed_req = (32'(((VARIANT == 1) ? 1 : 2)) << 0);
    c.dst_mac = 64'h0;
    c.src_mac = 64'h0;
    c.ipv4_src = 32'h0;
    c.ipv4_dst = 32'h0;
    c.ipv4_hdr_csum = (32'(0) << 0);
    c.tos_ttl = (32'(64) << 0) | (32'(0) << 8);
    for (int i = 0; i < 4; i++) c.ipv6_src[i] = 32'h0;
    for (int i = 0; i < 4; i++) c.ipv6_dst[i] = 32'h0;
    for (int i = 0; i < 4; i++) c.mcast_mac[i] = 64'h0;
    c.mcast_en = (32'(0) << 0);
    c.cls_to_linux = (32'(0) << 0) | (32'(0) << 1) | (32'(0) << 2) | (32'(0) << 3) | (32'(0) << 4) | (32'(0) << 5);
    c.hist_offset = 32'h0;
    c.hist_shift = (32'(0) << 0);
    c.inj_ctrl = (32'(0) << 0) | (32'(0) << 1) | (32'(0) << 2) | (32'(0) << 3) | (32'(0) << 31);
    c.inj_drop_n = 32'h0;
    c.inj_dup_n = 32'h0;
    c.inj_reorder_n = 32'h0;
    c.inj_corrupt_n = 32'h0;
    c.pkt_limit = 64'h0;
    c.rate2_inc_frac = 32'h0;
    c.rate2_inc_int = (32'(0) << 0);
    c.burst_n = 32'h0;
    c.burst_period = 32'h0;
    c.bcast_n = 32'h0;
    c.seq_start = 32'h0;
    return c;
  endfunction

  // Ghi một word 32 bit (byte enable strb) vào thanh ghi RW ở offset addr; trả 1 nếu addr là thanh ghi RW.
  function automatic bit tp_pcfg_write(inout tp_pcfg_t c, input logic [15:0] addr, input logic [31:0] data,
                                     input logic [3:0] strb);
    logic [31:0] be;
    for (int b = 0; b < 4; b++) be[8*b +: 8] = {8{strb[b]}};
    case (addr)
      16'h0000: begin c.port_ctrl = (c.port_ctrl & ~(be & 32'h0000007F)) | (data & be & 32'h0000007F); return 1'b1; end
      16'h0008: begin c.ip_size = (c.ip_size & ~(be & 32'h000007FF)) | (data & be & 32'h000007FF); return 1'b1; end
      16'h000C: begin c.rate_inc_frac = (c.rate_inc_frac & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0010: begin c.rate_inc_int = (c.rate_inc_int & ~(be & 32'h000000FF)) | (data & be & 32'h000000FF); return 1'b1; end
      16'h0014: begin c.udp_ports = (c.udp_ports & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0018: begin c.port_speed_req = (c.port_speed_req & ~(be & 32'h00000003)) | (data & be & 32'h00000003); return 1'b1; end
      16'h0020: begin c.dst_mac[31:0] = (c.dst_mac[31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0024: begin c.dst_mac[63:32] = (c.dst_mac[63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0028: begin c.src_mac[31:0] = (c.src_mac[31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h002C: begin c.src_mac[63:32] = (c.src_mac[63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0030: begin c.ipv4_src = (c.ipv4_src & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0034: begin c.ipv4_dst = (c.ipv4_dst & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0038: begin c.ipv4_hdr_csum = (c.ipv4_hdr_csum & ~(be & 32'h0000FFFF)) | (data & be & 32'h0000FFFF); return 1'b1; end
      16'h003C: begin c.tos_ttl = (c.tos_ttl & ~(be & 32'h0000FFFF)) | (data & be & 32'h0000FFFF); return 1'b1; end
      16'h0040: begin c.ipv6_src[0] = (c.ipv6_src[0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0044: begin c.ipv6_src[1] = (c.ipv6_src[1] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0048: begin c.ipv6_src[2] = (c.ipv6_src[2] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h004C: begin c.ipv6_src[3] = (c.ipv6_src[3] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0050: begin c.ipv6_dst[0] = (c.ipv6_dst[0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0054: begin c.ipv6_dst[1] = (c.ipv6_dst[1] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0058: begin c.ipv6_dst[2] = (c.ipv6_dst[2] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h005C: begin c.ipv6_dst[3] = (c.ipv6_dst[3] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0060: begin c.mcast_mac[0][31:0] = (c.mcast_mac[0][31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0064: begin c.mcast_mac[0][63:32] = (c.mcast_mac[0][63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0068: begin c.mcast_mac[1][31:0] = (c.mcast_mac[1][31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h006C: begin c.mcast_mac[1][63:32] = (c.mcast_mac[1][63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0070: begin c.mcast_mac[2][31:0] = (c.mcast_mac[2][31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0074: begin c.mcast_mac[2][63:32] = (c.mcast_mac[2][63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0078: begin c.mcast_mac[3][31:0] = (c.mcast_mac[3][31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h007C: begin c.mcast_mac[3][63:32] = (c.mcast_mac[3][63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0080: begin c.mcast_en = (c.mcast_en & ~(be & 32'h0000000F)) | (data & be & 32'h0000000F); return 1'b1; end
      16'h0084: begin c.cls_to_linux = (c.cls_to_linux & ~(be & 32'h0000003F)) | (data & be & 32'h0000003F); return 1'b1; end
      16'h0090: begin c.hist_offset = (c.hist_offset & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h0094: begin c.hist_shift = (c.hist_shift & ~(be & 32'h0000001F)) | (data & be & 32'h0000001F); return 1'b1; end
      16'h00A0: begin c.inj_ctrl = (c.inj_ctrl & ~(be & 32'h8000000F)) | (data & be & 32'h8000000F); return 1'b1; end
      16'h00A4: begin c.inj_drop_n = (c.inj_drop_n & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00A8: begin c.inj_dup_n = (c.inj_dup_n & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00AC: begin c.inj_reorder_n = (c.inj_reorder_n & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00B0: begin c.inj_corrupt_n = (c.inj_corrupt_n & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00B4: begin c.pkt_limit[31:0] = (c.pkt_limit[31:0] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00B8: begin c.pkt_limit[63:32] = (c.pkt_limit[63:32] & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00BC: begin c.rate2_inc_frac = (c.rate2_inc_frac & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00C0: begin c.rate2_inc_int = (c.rate2_inc_int & ~(be & 32'h000000FF)) | (data & be & 32'h000000FF); return 1'b1; end
      16'h00C4: begin c.burst_n = (c.burst_n & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00C8: begin c.burst_period = (c.burst_period & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00CC: begin c.bcast_n = (c.bcast_n & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      16'h00D0: begin c.seq_start = (c.seq_start & ~(be & 32'hFFFFFFFF)) | (data & be & 32'hFFFFFFFF); return 1'b1; end
      default: return 1'b0;
    endcase
  endfunction

  // Đọc word 32 bit của thanh ghi RW ở offset addr; trả 1 nếu addr là thanh ghi RW.
  function automatic bit tp_pcfg_read(input tp_pcfg_t c, input logic [15:0] addr, output logic [31:0] data);
    data = '0;
    case (addr)
      16'h0000: begin data = c.port_ctrl; return 1'b1; end
      16'h0008: begin data = c.ip_size; return 1'b1; end
      16'h000C: begin data = c.rate_inc_frac; return 1'b1; end
      16'h0010: begin data = c.rate_inc_int; return 1'b1; end
      16'h0014: begin data = c.udp_ports; return 1'b1; end
      16'h0018: begin data = c.port_speed_req; return 1'b1; end
      16'h0020: begin data = c.dst_mac[31:0]; return 1'b1; end
      16'h0024: begin data = c.dst_mac[63:32]; return 1'b1; end
      16'h0028: begin data = c.src_mac[31:0]; return 1'b1; end
      16'h002C: begin data = c.src_mac[63:32]; return 1'b1; end
      16'h0030: begin data = c.ipv4_src; return 1'b1; end
      16'h0034: begin data = c.ipv4_dst; return 1'b1; end
      16'h0038: begin data = c.ipv4_hdr_csum; return 1'b1; end
      16'h003C: begin data = c.tos_ttl; return 1'b1; end
      16'h0040: begin data = c.ipv6_src[0]; return 1'b1; end
      16'h0044: begin data = c.ipv6_src[1]; return 1'b1; end
      16'h0048: begin data = c.ipv6_src[2]; return 1'b1; end
      16'h004C: begin data = c.ipv6_src[3]; return 1'b1; end
      16'h0050: begin data = c.ipv6_dst[0]; return 1'b1; end
      16'h0054: begin data = c.ipv6_dst[1]; return 1'b1; end
      16'h0058: begin data = c.ipv6_dst[2]; return 1'b1; end
      16'h005C: begin data = c.ipv6_dst[3]; return 1'b1; end
      16'h0060: begin data = c.mcast_mac[0][31:0]; return 1'b1; end
      16'h0064: begin data = c.mcast_mac[0][63:32]; return 1'b1; end
      16'h0068: begin data = c.mcast_mac[1][31:0]; return 1'b1; end
      16'h006C: begin data = c.mcast_mac[1][63:32]; return 1'b1; end
      16'h0070: begin data = c.mcast_mac[2][31:0]; return 1'b1; end
      16'h0074: begin data = c.mcast_mac[2][63:32]; return 1'b1; end
      16'h0078: begin data = c.mcast_mac[3][31:0]; return 1'b1; end
      16'h007C: begin data = c.mcast_mac[3][63:32]; return 1'b1; end
      16'h0080: begin data = c.mcast_en; return 1'b1; end
      16'h0084: begin data = c.cls_to_linux; return 1'b1; end
      16'h0090: begin data = c.hist_offset; return 1'b1; end
      16'h0094: begin data = c.hist_shift; return 1'b1; end
      16'h00A0: begin data = c.inj_ctrl; return 1'b1; end
      16'h00A4: begin data = c.inj_drop_n; return 1'b1; end
      16'h00A8: begin data = c.inj_dup_n; return 1'b1; end
      16'h00AC: begin data = c.inj_reorder_n; return 1'b1; end
      16'h00B0: begin data = c.inj_corrupt_n; return 1'b1; end
      16'h00B4: begin data = c.pkt_limit[31:0]; return 1'b1; end
      16'h00B8: begin data = c.pkt_limit[63:32]; return 1'b1; end
      16'h00BC: begin data = c.rate2_inc_frac; return 1'b1; end
      16'h00C0: begin data = c.rate2_inc_int; return 1'b1; end
      16'h00C4: begin data = c.burst_n; return 1'b1; end
      16'h00C8: begin data = c.burst_period; return 1'b1; end
      16'h00CC: begin data = c.bcast_n; return 1'b1; end
      16'h00D0: begin data = c.seq_start; return 1'b1; end
      default: return 1'b0;
    endcase
  endfunction

endpackage
/* verilator lint_on UNUSEDSIGNAL */
