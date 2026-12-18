// Generated from regs/tp_regs.yaml by regs/gen.py -- DO NOT EDIT
// Hợp đồng C2 v1.1

package tp_regs_pkg;

  localparam logic [31:0] TP_REGS_SIZE = 32'h00010000;
  localparam logic [31:0] TP_REGS_BASE_DEFAULT = 32'hA0000000;
  localparam logic [15:0] PORT_SIZE = 16'h1000;
  localparam logic [15:0] PORT_BASE_P1 = 16'h1000;
  localparam logic [15:0] PORT_BASE_P2 = 16'h2000;

  // Hằng
  localparam int unsigned ID_VALUE = 1414550868;
  localparam int unsigned NPORT = 2;
  localparam int unsigned HIST_BINS = 64;
  localparam int unsigned SEQ_WINDOW = 64;
  localparam int unsigned IP_SIZE_MIN_V4 = 46;
  localparam int unsigned IP_SIZE_MIN_V6 = 64;
  localparam int unsigned IP_SIZE_MAX = 1600;
  localparam int unsigned CFG_TIMEOUT_AXIL_CYCLES = 2048;

  // Toàn cục (offset từ gốc khối)
  // ID: RO, 32 bit
  localparam logic [15:0] G_ID = 16'h0000;
  localparam logic [31:0] G_ID_RST = 32'h54505554;
  // VERSION: RO, 32 bit
  localparam logic [15:0] G_VERSION = 16'h0004;
  // G_VERSION reset = RTL_VERSION
  localparam int unsigned G_VERSION_PATCH_LSB = 0;
  localparam int unsigned G_VERSION_PATCH_W = 8;
  localparam int unsigned G_VERSION_MINOR_LSB = 8;
  localparam int unsigned G_VERSION_MINOR_W = 8;
  localparam int unsigned G_VERSION_MAJOR_LSB = 16;
  localparam int unsigned G_VERSION_MAJOR_W = 8;
  // BUILD_ID: RO, 32 bit
  localparam logic [15:0] G_BUILD_ID = 16'h0008;
  // G_BUILD_ID reset = BUILD_ID
  // CAPS: RO, 32 bit
  localparam logic [15:0] G_CAPS = 16'h000C;
  localparam int unsigned G_CAPS_NPORT_LSB = 0;
  localparam int unsigned G_CAPS_NPORT_W = 4;
  localparam logic [3:0] G_CAPS_NPORT_RST = 4'd2;
  localparam int unsigned G_CAPS_HIST_BINS_LSB = 4;
  localparam int unsigned G_CAPS_HIST_BINS_W = 8;
  localparam logic [7:0] G_CAPS_HIST_BINS_RST = 8'd64;
  localparam int unsigned G_CAPS_SEQ_WINDOW_LSB = 12;
  localparam int unsigned G_CAPS_SEQ_WINDOW_W = 8;
  localparam logic [7:0] G_CAPS_SEQ_WINDOW_RST = 8'd64;
  localparam int unsigned G_CAPS_RFC2544_LSB = 20;
  localparam int unsigned G_CAPS_RFC2544_W = 1;
  localparam logic [0:0] G_CAPS_RFC2544_RST = 1'd1;
  localparam int unsigned G_CAPS_MODE_SWITCH_LSB = 21;
  localparam int unsigned G_CAPS_MODE_SWITCH_W = 1;
  localparam int unsigned G_CAPS_DW_LSB = 24;
  localparam int unsigned G_CAPS_DW_W = 6;
  // G_CAPS_DW reset = DW
  // TB_FREQ_HZ: RO, 32 bit
  localparam logic [15:0] G_TB_FREQ_HZ = 16'h0010;
  // G_TB_FREQ_HZ reset = TB_FREQ_HZ
  // VARIANT: RO, 32 bit
  localparam logic [15:0] G_VARIANT = 16'h0014;
  localparam int unsigned G_VARIANT_VARIANT_LSB = 0;
  localparam int unsigned G_VARIANT_VARIANT_W = 8;
  // G_VARIANT_VARIANT reset = VARIANT
  // TB_NOW_LO/HI: RO, 64 bit
  localparam logic [15:0] G_TB_NOW_LO = 16'h0018;
  localparam logic [15:0] G_TB_NOW_HI = 16'h001C;
  // TRIAL_CTRL: WO, 32 bit
  localparam logic [15:0] G_TRIAL_CTRL = 16'h0020;
  localparam int unsigned G_TRIAL_CTRL_START_LSB = 0;
  localparam int unsigned G_TRIAL_CTRL_START_W = 1;
  localparam int unsigned G_TRIAL_CTRL_STOP_LSB = 1;
  localparam int unsigned G_TRIAL_CTRL_STOP_W = 1;
  localparam int unsigned G_TRIAL_CTRL_LEARN_LSB = 2;
  localparam int unsigned G_TRIAL_CTRL_LEARN_W = 1;
  localparam int unsigned G_TRIAL_CTRL_P1_TX_LSB = 8;
  localparam int unsigned G_TRIAL_CTRL_P1_TX_W = 1;
  localparam int unsigned G_TRIAL_CTRL_P2_TX_LSB = 9;
  localparam int unsigned G_TRIAL_CTRL_P2_TX_W = 1;
  // TRIAL_STATUS: RO, 32 bit
  localparam logic [15:0] G_TRIAL_STATUS = 16'h0024;
  localparam int unsigned G_TRIAL_STATUS_BUSY_LSB = 0;
  localparam int unsigned G_TRIAL_STATUS_BUSY_W = 1;
  localparam int unsigned G_TRIAL_STATUS_DONE_LSB = 1;
  localparam int unsigned G_TRIAL_STATUS_DONE_W = 1;
  localparam int unsigned G_TRIAL_STATUS_ABORTED_LSB = 2;
  localparam int unsigned G_TRIAL_STATUS_ABORTED_W = 1;
  localparam int unsigned G_TRIAL_STATUS_LEARN_MODE_LSB = 3;
  localparam int unsigned G_TRIAL_STATUS_LEARN_MODE_W = 1;
  localparam int unsigned G_TRIAL_STATUS_REJECTED_LSB = 4;
  localparam int unsigned G_TRIAL_STATUS_REJECTED_W = 1;
  // TRIAL_ID: RW, 32 bit
  localparam logic [15:0] G_TRIAL_ID = 16'h0028;
  localparam int unsigned G_TRIAL_ID_TRIAL_ID_LSB = 0;
  localparam int unsigned G_TRIAL_ID_TRIAL_ID_W = 8;
  localparam logic [7:0] G_TRIAL_ID_TRIAL_ID_RST = 8'd1;
  // TRIAL_DURATION_LO/HI: RW, 64 bit
  localparam logic [15:0] G_TRIAL_DURATION_LO = 16'h0030;
  localparam logic [15:0] G_TRIAL_DURATION_HI = 16'h0034;
  localparam logic [63:0] G_TRIAL_DURATION_RST = 64'h0000000000000000;
  // TRIAL_LEAD: RW, 32 bit
  localparam logic [15:0] G_TRIAL_LEAD = 16'h0038;
  // G_TRIAL_LEAD reset = (TB_FREQ_HZ + 999999) // 1000000
  // TRIAL_START_TB_LO/HI: RO, 64 bit
  localparam logic [15:0] G_TRIAL_START_TB_LO = 16'h0040;
  localparam logic [15:0] G_TRIAL_START_TB_HI = 16'h0044;
  // TRIAL_END_TB_LO/HI: RO, 64 bit
  localparam logic [15:0] G_TRIAL_END_TB_LO = 16'h0048;
  localparam logic [15:0] G_TRIAL_END_TB_HI = 16'h004C;
  // IRQ_STATUS: W1C, 32 bit
  localparam logic [15:0] G_IRQ_STATUS = 16'h0050;
  localparam int unsigned G_IRQ_STATUS_TRIAL_DONE_LSB = 0;
  localparam int unsigned G_IRQ_STATUS_TRIAL_DONE_W = 1;
  localparam int unsigned G_IRQ_STATUS_LINK_P1_LSB = 1;
  localparam int unsigned G_IRQ_STATUS_LINK_P1_W = 1;
  localparam int unsigned G_IRQ_STATUS_LINK_P2_LSB = 2;
  localparam int unsigned G_IRQ_STATUS_LINK_P2_W = 1;
  // IRQ_ENABLE: RW, 32 bit
  localparam logic [15:0] G_IRQ_ENABLE = 16'h0054;
  localparam int unsigned G_IRQ_ENABLE_TRIAL_DONE_LSB = 0;
  localparam int unsigned G_IRQ_ENABLE_TRIAL_DONE_W = 1;
  localparam int unsigned G_IRQ_ENABLE_LINK_P1_LSB = 1;
  localparam int unsigned G_IRQ_ENABLE_LINK_P1_W = 1;
  localparam int unsigned G_IRQ_ENABLE_LINK_P2_LSB = 2;
  localparam int unsigned G_IRQ_ENABLE_LINK_P2_W = 1;
  // LEARN_INTERVAL: RW, 32 bit
  localparam logic [15:0] G_LEARN_INTERVAL = 16'h0058;
  // G_LEARN_INTERVAL reset = TB_FREQ_HZ // 1000
  // SCRATCH: RW, 32 bit
  localparam logic [15:0] G_SCRATCH = 16'h0060;
  localparam logic [31:0] G_SCRATCH_RST = 32'h00000000;
  // TRIAL_PHASE2_LO/HI: RW, 64 bit
  localparam logic [15:0] G_TRIAL_PHASE2_LO = 16'h0068;
  localparam logic [15:0] G_TRIAL_PHASE2_HI = 16'h006C;
  localparam logic [63:0] G_TRIAL_PHASE2_RST = 64'h0000000000000000;

  // Cổng (offset từ gốc cổng)
  // PORT_CTRL: RW, 32 bit
  localparam logic [15:0] P_PORT_CTRL = 16'h0000;
  localparam int unsigned P_PORT_CTRL_ENABLE_LSB = 0;
  localparam int unsigned P_PORT_CTRL_ENABLE_W = 1;
  localparam logic [0:0] P_PORT_CTRL_ENABLE_RST = 1'd0;
  localparam int unsigned P_PORT_CTRL_IP_VER_LSB = 1;
  localparam int unsigned P_PORT_CTRL_IP_VER_W = 1;
  localparam logic [0:0] P_PORT_CTRL_IP_VER_RST = 1'd0;
  localparam int unsigned P_PORT_CTRL_UDP_CSUM_V4_LSB = 2;
  localparam int unsigned P_PORT_CTRL_UDP_CSUM_V4_W = 1;
  localparam logic [0:0] P_PORT_CTRL_UDP_CSUM_V4_RST = 1'd1;
  localparam int unsigned P_PORT_CTRL_DP_RESET_LSB = 3;
  localparam int unsigned P_PORT_CTRL_DP_RESET_W = 1;
  localparam logic [0:0] P_PORT_CTRL_DP_RESET_RST = 1'd0;
  localparam int unsigned P_PORT_CTRL_RSVD_LOOPBACK_LSB = 4;
  localparam int unsigned P_PORT_CTRL_RSVD_LOOPBACK_W = 3;
  localparam logic [2:0] P_PORT_CTRL_RSVD_LOOPBACK_RST = 3'd0;
  // PORT_STATUS: RO+W1C, 32 bit
  localparam logic [15:0] P_PORT_STATUS = 16'h0004;
  localparam int unsigned P_PORT_STATUS_LINK_UP_LSB = 0;
  localparam int unsigned P_PORT_STATUS_LINK_UP_W = 1;
  localparam int unsigned P_PORT_STATUS_BLOCK_LOCK_LSB = 1;
  localparam int unsigned P_PORT_STATUS_BLOCK_LOCK_W = 1;
  localparam int unsigned P_PORT_STATUS_CFG_ERR_LSB = 2;
  localparam int unsigned P_PORT_STATUS_CFG_ERR_W = 1;
  localparam int unsigned P_PORT_STATUS_GEN_ACTIVE_LSB = 3;
  localparam int unsigned P_PORT_STATUS_GEN_ACTIVE_W = 1;
  localparam int unsigned P_PORT_STATUS_MOD_PRESENT_LSB = 4;
  localparam int unsigned P_PORT_STATUS_MOD_PRESENT_W = 1;
  localparam int unsigned P_PORT_STATUS_MOD_LOS_LSB = 5;
  localparam int unsigned P_PORT_STATUS_MOD_LOS_W = 1;
  localparam int unsigned P_PORT_STATUS_MOD_INFO_VALID_LSB = 6;
  localparam int unsigned P_PORT_STATUS_MOD_INFO_VALID_W = 2;
  localparam int unsigned P_PORT_STATUS_GEN_UNDERRUN_LSB = 8;
  localparam int unsigned P_PORT_STATUS_GEN_UNDERRUN_W = 1;
  // IP_SIZE: RW, 32 bit
  localparam logic [15:0] P_IP_SIZE = 16'h0008;
  localparam int unsigned P_IP_SIZE_IP_SIZE_LSB = 0;
  localparam int unsigned P_IP_SIZE_IP_SIZE_W = 11;
  localparam logic [10:0] P_IP_SIZE_IP_SIZE_RST = 11'd64;
  // RATE_INC_FRAC: RW, 32 bit
  localparam logic [15:0] P_RATE_INC_FRAC = 16'h000C;
  localparam logic [31:0] P_RATE_INC_FRAC_RST = 32'h00000000;
  // RATE_INC_INT: RW, 32 bit
  localparam logic [15:0] P_RATE_INC_INT = 16'h0010;
  localparam int unsigned P_RATE_INC_INT_RATE_INC_INT_LSB = 0;
  localparam int unsigned P_RATE_INC_INT_RATE_INC_INT_W = 8;
  localparam logic [7:0] P_RATE_INC_INT_RATE_INC_INT_RST = 8'd0;
  // UDP_PORTS: RW, 32 bit
  localparam logic [15:0] P_UDP_PORTS = 16'h0014;
  localparam int unsigned P_UDP_PORTS_DST_PORT_LSB = 0;
  localparam int unsigned P_UDP_PORTS_DST_PORT_W = 16;
  localparam logic [15:0] P_UDP_PORTS_DST_PORT_RST = 16'd50000;
  localparam int unsigned P_UDP_PORTS_SRC_PORT_LSB = 16;
  localparam int unsigned P_UDP_PORTS_SRC_PORT_W = 16;
  localparam logic [15:0] P_UDP_PORTS_SRC_PORT_RST = 16'd50001;
  // PORT_SPEED_REQ: RW, 32 bit
  localparam logic [15:0] P_PORT_SPEED_REQ = 16'h0018;
  localparam int unsigned P_PORT_SPEED_REQ_SPEED_REQ_LSB = 0;
  localparam int unsigned P_PORT_SPEED_REQ_SPEED_REQ_W = 2;
  // P_PORT_SPEED_REQ_SPEED_REQ reset = 1 if VARIANT == 1 else 2
  // PORT_SPEED_ACT: RO, 32 bit
  localparam logic [15:0] P_PORT_SPEED_ACT = 16'h001C;
  localparam int unsigned P_PORT_SPEED_ACT_SPEED_ACT_LSB = 0;
  localparam int unsigned P_PORT_SPEED_ACT_SPEED_ACT_W = 2;
  localparam int unsigned P_PORT_SPEED_ACT_CHANGE_COUNT_LSB = 16;
  localparam int unsigned P_PORT_SPEED_ACT_CHANGE_COUNT_W = 16;
  // DST_MAC_LO/HI: RW, 64 bit
  localparam logic [15:0] P_DST_MAC_LO = 16'h0020;
  localparam logic [15:0] P_DST_MAC_HI = 16'h0024;
  localparam logic [63:0] P_DST_MAC_RST = 64'h0000000000000000;
  // SRC_MAC_LO/HI: RW, 64 bit
  localparam logic [15:0] P_SRC_MAC_LO = 16'h0028;
  localparam logic [15:0] P_SRC_MAC_HI = 16'h002C;
  localparam logic [63:0] P_SRC_MAC_RST = 64'h0000000000000000;
  // IPV4_SRC: RW, 32 bit
  localparam logic [15:0] P_IPV4_SRC = 16'h0030;
  localparam logic [31:0] P_IPV4_SRC_RST = 32'h00000000;
  // IPV4_DST: RW, 32 bit
  localparam logic [15:0] P_IPV4_DST = 16'h0034;
  localparam logic [31:0] P_IPV4_DST_RST = 32'h00000000;
  // IPV4_HDR_CSUM: RW, 32 bit
  localparam logic [15:0] P_IPV4_HDR_CSUM = 16'h0038;
  localparam int unsigned P_IPV4_HDR_CSUM_CSUM_LSB = 0;
  localparam int unsigned P_IPV4_HDR_CSUM_CSUM_W = 16;
  localparam logic [15:0] P_IPV4_HDR_CSUM_CSUM_RST = 16'd0;
  // TOS_TTL: RW, 32 bit
  localparam logic [15:0] P_TOS_TTL = 16'h003C;
  localparam int unsigned P_TOS_TTL_TTL_LSB = 0;
  localparam int unsigned P_TOS_TTL_TTL_W = 8;
  localparam logic [7:0] P_TOS_TTL_TTL_RST = 8'd64;
  localparam int unsigned P_TOS_TTL_TOS_LSB = 8;
  localparam int unsigned P_TOS_TTL_TOS_W = 8;
  localparam logic [7:0] P_TOS_TTL_TOS_RST = 8'd0;
  // IPV6_SRC0..3: RW, 32 bit, 4 phần tử
  localparam logic [15:0] P_IPV6_SRC_BASE = 16'h0040;
  localparam int unsigned P_IPV6_SRC_COUNT = 4;
  localparam int unsigned P_IPV6_SRC_STRIDE = 4;
  localparam logic [31:0] P_IPV6_SRC_RST = 32'h00000000;
  // IPV6_DST0..3: RW, 32 bit, 4 phần tử
  localparam logic [15:0] P_IPV6_DST_BASE = 16'h0050;
  localparam int unsigned P_IPV6_DST_COUNT = 4;
  localparam int unsigned P_IPV6_DST_STRIDE = 4;
  localparam logic [31:0] P_IPV6_DST_RST = 32'h00000000;
  // MCAST_MAC_LO/HI[0..3]: RW, 64 bit, 4 phần tử
  localparam logic [15:0] P_MCAST_MAC_BASE = 16'h0060;
  localparam int unsigned P_MCAST_MAC_COUNT = 4;
  localparam int unsigned P_MCAST_MAC_STRIDE = 8;
  localparam logic [63:0] P_MCAST_MAC_RST = 64'h0000000000000000;
  // MCAST_EN: RW, 32 bit
  localparam logic [15:0] P_MCAST_EN = 16'h0080;
  localparam int unsigned P_MCAST_EN_EN_LSB = 0;
  localparam int unsigned P_MCAST_EN_EN_W = 4;
  localparam logic [3:0] P_MCAST_EN_EN_RST = 4'd0;
  // CLS_TO_LINUX: RW, 32 bit
  localparam logic [15:0] P_CLS_TO_LINUX = 16'h0084;
  localparam int unsigned P_CLS_TO_LINUX_MAC_MISMATCH_LSB = 0;
  localparam int unsigned P_CLS_TO_LINUX_MAC_MISMATCH_W = 1;
  localparam logic [0:0] P_CLS_TO_LINUX_MAC_MISMATCH_RST = 1'd0;
  localparam int unsigned P_CLS_TO_LINUX_FRAG_LSB = 1;
  localparam int unsigned P_CLS_TO_LINUX_FRAG_W = 1;
  localparam logic [0:0] P_CLS_TO_LINUX_FRAG_RST = 1'd0;
  localparam int unsigned P_CLS_TO_LINUX_IP_OPT_LSB = 2;
  localparam int unsigned P_CLS_TO_LINUX_IP_OPT_W = 1;
  localparam logic [0:0] P_CLS_TO_LINUX_IP_OPT_RST = 1'd0;
  localparam int unsigned P_CLS_TO_LINUX_WRONG_PORT_LSB = 3;
  localparam int unsigned P_CLS_TO_LINUX_WRONG_PORT_W = 1;
  localparam logic [0:0] P_CLS_TO_LINUX_WRONG_PORT_RST = 1'd0;
  localparam int unsigned P_CLS_TO_LINUX_BAD_MAGIC_LSB = 4;
  localparam int unsigned P_CLS_TO_LINUX_BAD_MAGIC_W = 1;
  localparam logic [0:0] P_CLS_TO_LINUX_BAD_MAGIC_RST = 1'd0;
  localparam int unsigned P_CLS_TO_LINUX_OTHER_LSB = 5;
  localparam int unsigned P_CLS_TO_LINUX_OTHER_W = 1;
  localparam logic [0:0] P_CLS_TO_LINUX_OTHER_RST = 1'd0;
  // LINE_RATE_MBPS: RO, 32 bit
  localparam logic [15:0] P_LINE_RATE_MBPS = 16'h0088;
  // PORT_CLK_HZ: RO, 32 bit
  localparam logic [15:0] P_PORT_CLK_HZ = 16'h008C;
  // HIST_OFFSET: RW, 32 bit
  localparam logic [15:0] P_HIST_OFFSET = 16'h0090;
  localparam logic [31:0] P_HIST_OFFSET_RST = 32'h00000000;
  // HIST_SHIFT: RW, 32 bit
  localparam logic [15:0] P_HIST_SHIFT = 16'h0094;
  localparam int unsigned P_HIST_SHIFT_SHIFT_LSB = 0;
  localparam int unsigned P_HIST_SHIFT_SHIFT_W = 5;
  localparam logic [4:0] P_HIST_SHIFT_SHIFT_RST = 5'd0;
  // TX_CLK_MEAS_HZ: RO, 32 bit
  localparam logic [15:0] P_TX_CLK_MEAS_HZ = 16'h0098;
  // RX_CLK_MEAS_HZ: RO, 32 bit
  localparam logic [15:0] P_RX_CLK_MEAS_HZ = 16'h009C;
  // INJ_CTRL: RW, 32 bit
  localparam logic [15:0] P_INJ_CTRL = 16'h00A0;
  localparam int unsigned P_INJ_CTRL_DROP_LSB = 0;
  localparam int unsigned P_INJ_CTRL_DROP_W = 1;
  localparam logic [0:0] P_INJ_CTRL_DROP_RST = 1'd0;
  localparam int unsigned P_INJ_CTRL_DUP_LSB = 1;
  localparam int unsigned P_INJ_CTRL_DUP_W = 1;
  localparam logic [0:0] P_INJ_CTRL_DUP_RST = 1'd0;
  localparam int unsigned P_INJ_CTRL_REORDER_LSB = 2;
  localparam int unsigned P_INJ_CTRL_REORDER_W = 1;
  localparam logic [0:0] P_INJ_CTRL_REORDER_RST = 1'd0;
  localparam int unsigned P_INJ_CTRL_CORRUPT_LSB = 3;
  localparam int unsigned P_INJ_CTRL_CORRUPT_W = 1;
  localparam logic [0:0] P_INJ_CTRL_CORRUPT_RST = 1'd0;
  localparam int unsigned P_INJ_CTRL_INJ_EN_LSB = 31;
  localparam int unsigned P_INJ_CTRL_INJ_EN_W = 1;
  localparam logic [0:0] P_INJ_CTRL_INJ_EN_RST = 1'd0;
  // INJ_DROP_N: RW, 32 bit
  localparam logic [15:0] P_INJ_DROP_N = 16'h00A4;
  localparam logic [31:0] P_INJ_DROP_N_RST = 32'h00000000;
  // INJ_DUP_N: RW, 32 bit
  localparam logic [15:0] P_INJ_DUP_N = 16'h00A8;
  localparam logic [31:0] P_INJ_DUP_N_RST = 32'h00000000;
  // INJ_REORDER_N: RW, 32 bit
  localparam logic [15:0] P_INJ_REORDER_N = 16'h00AC;
  localparam logic [31:0] P_INJ_REORDER_N_RST = 32'h00000000;
  // INJ_CORRUPT_N: RW, 32 bit
  localparam logic [15:0] P_INJ_CORRUPT_N = 16'h00B0;
  localparam logic [31:0] P_INJ_CORRUPT_N_RST = 32'h00000000;
  // PKT_LIMIT_LO/HI: RW, 64 bit
  localparam logic [15:0] P_PKT_LIMIT_LO = 16'h00B4;
  localparam logic [15:0] P_PKT_LIMIT_HI = 16'h00B8;
  localparam logic [63:0] P_PKT_LIMIT_RST = 64'h0000000000000000;
  // RATE2_INC_FRAC: RW, 32 bit
  localparam logic [15:0] P_RATE2_INC_FRAC = 16'h00BC;
  localparam logic [31:0] P_RATE2_INC_FRAC_RST = 32'h00000000;
  // RATE2_INC_INT: RW, 32 bit
  localparam logic [15:0] P_RATE2_INC_INT = 16'h00C0;
  localparam int unsigned P_RATE2_INC_INT_RATE2_INC_INT_LSB = 0;
  localparam int unsigned P_RATE2_INC_INT_RATE2_INC_INT_W = 8;
  localparam logic [7:0] P_RATE2_INC_INT_RATE2_INC_INT_RST = 8'd0;
  // BURST_N: RW, 32 bit
  localparam logic [15:0] P_BURST_N = 16'h00C4;
  localparam logic [31:0] P_BURST_N_RST = 32'h00000000;
  // BURST_PERIOD: RW, 32 bit
  localparam logic [15:0] P_BURST_PERIOD = 16'h00C8;
  localparam logic [31:0] P_BURST_PERIOD_RST = 32'h00000000;
  // BCAST_N: RW, 32 bit
  localparam logic [15:0] P_BCAST_N = 16'h00CC;
  localparam logic [31:0] P_BCAST_N_RST = 32'h00000000;
  // SEQ_START: RW, 32 bit
  localparam logic [15:0] P_SEQ_START = 16'h00D0;
  localparam logic [31:0] P_SEQ_START_RST = 32'h00000000;
  // SNAP_CTRL: WO, 32 bit
  localparam logic [15:0] P_SNAP_CTRL = 16'h0100;
  localparam int unsigned P_SNAP_CTRL_SNAPSHOT_LSB = 0;
  localparam int unsigned P_SNAP_CTRL_SNAPSHOT_W = 1;
  localparam int unsigned P_SNAP_CTRL_CLEAR_LSB = 1;
  localparam int unsigned P_SNAP_CTRL_CLEAR_W = 1;
  // SNAP_STATUS: RO, 32 bit
  localparam logic [15:0] P_SNAP_STATUS = 16'h0104;
  localparam int unsigned P_SNAP_STATUS_SNAP_DONE_LSB = 0;
  localparam int unsigned P_SNAP_STATUS_SNAP_DONE_W = 1;
  localparam int unsigned P_SNAP_STATUS_CLEAR_DONE_LSB = 1;
  localparam int unsigned P_SNAP_STATUS_CLEAR_DONE_W = 1;
  localparam int unsigned P_SNAP_STATUS_SNAP_COUNT_LSB = 16;
  localparam int unsigned P_SNAP_STATUS_SNAP_COUNT_W = 16;
  // tx_pkts: RO, 64 bit
  localparam logic [15:0] P_TX_PKTS_LO = 16'h0200;
  localparam logic [15:0] P_TX_PKTS_HI = 16'h0204;
  // tx_first_tb: RO, 64 bit
  localparam logic [15:0] P_TX_FIRST_TB_LO = 16'h0208;
  localparam logic [15:0] P_TX_FIRST_TB_HI = 16'h020C;
  // tx_last_tb: RO, 64 bit
  localparam logic [15:0] P_TX_LAST_TB_LO = 16'h0210;
  localparam logic [15:0] P_TX_LAST_TB_HI = 16'h0214;
  // learn_tx: RO, 64 bit
  localparam logic [15:0] P_LEARN_TX_LO = 16'h0218;
  localparam logic [15:0] P_LEARN_TX_HI = 16'h021C;
  // slow_tx_pkts: RO, 64 bit
  localparam logic [15:0] P_SLOW_TX_PKTS_LO = 16'h0220;
  localparam logic [15:0] P_SLOW_TX_PKTS_HI = 16'h0224;
  // slow_tx_bytes: RO, 64 bit
  localparam logic [15:0] P_SLOW_TX_BYTES_LO = 16'h0228;
  localparam logic [15:0] P_SLOW_TX_BYTES_HI = 16'h022C;
  // inj_drop: RO, 64 bit
  localparam logic [15:0] P_INJ_DROP_LO = 16'h0230;
  localparam logic [15:0] P_INJ_DROP_HI = 16'h0234;
  // inj_dup: RO, 64 bit
  localparam logic [15:0] P_INJ_DUP_LO = 16'h0238;
  localparam logic [15:0] P_INJ_DUP_HI = 16'h023C;
  // inj_reorder: RO, 64 bit
  localparam logic [15:0] P_INJ_REORDER_LO = 16'h0240;
  localparam logic [15:0] P_INJ_REORDER_HI = 16'h0244;
  // inj_corrupt: RO, 64 bit
  localparam logic [15:0] P_INJ_CORRUPT_LO = 16'h0248;
  localparam logic [15:0] P_INJ_CORRUPT_HI = 16'h024C;
  // bcast_tx: RO, 64 bit
  localparam logic [15:0] P_BCAST_TX_LO = 16'h0250;
  localparam logic [15:0] P_BCAST_TX_HI = 16'h0254;
  // phase2_tb: RO, 64 bit
  localparam logic [15:0] P_PHASE2_TB_LO = 16'h0258;
  localparam logic [15:0] P_PHASE2_TB_HI = 16'h025C;
  // rx_total: RO, 64 bit
  localparam logic [15:0] P_RX_TOTAL_LO = 16'h0300;
  localparam logic [15:0] P_RX_TOTAL_HI = 16'h0304;
  // rx_err: RO, 64 bit
  localparam logic [15:0] P_RX_ERR_LO = 16'h0308;
  localparam logic [15:0] P_RX_ERR_HI = 16'h030C;
  // pause_rx: RO, 64 bit
  localparam logic [15:0] P_PAUSE_RX_LO = 16'h0310;
  localparam logic [15:0] P_PAUSE_RX_HI = 16'h0314;
  // cls_ctrl: RO, 64 bit
  localparam logic [15:0] P_CLS_CTRL_LO = 16'h0318;
  localparam logic [15:0] P_CLS_CTRL_HI = 16'h031C;
  // cls_mac_mismatch: RO, 64 bit
  localparam logic [15:0] P_CLS_MAC_MISMATCH_LO = 16'h0320;
  localparam logic [15:0] P_CLS_MAC_MISMATCH_HI = 16'h0324;
  // cls_frag: RO, 64 bit
  localparam logic [15:0] P_CLS_FRAG_LO = 16'h0328;
  localparam logic [15:0] P_CLS_FRAG_HI = 16'h032C;
  // cls_ip_opt: RO, 64 bit
  localparam logic [15:0] P_CLS_IP_OPT_LO = 16'h0330;
  localparam logic [15:0] P_CLS_IP_OPT_HI = 16'h0334;
  // cls_wrong_port: RO, 64 bit
  localparam logic [15:0] P_CLS_WRONG_PORT_LO = 16'h0338;
  localparam logic [15:0] P_CLS_WRONG_PORT_HI = 16'h033C;
  // cls_bad_magic: RO, 64 bit
  localparam logic [15:0] P_CLS_BAD_MAGIC_LO = 16'h0340;
  localparam logic [15:0] P_CLS_BAD_MAGIC_HI = 16'h0344;
  // cls_other: RO, 64 bit
  localparam logic [15:0] P_CLS_OTHER_LO = 16'h0348;
  localparam logic [15:0] P_CLS_OTHER_HI = 16'h034C;
  // cls_test: RO, 64 bit
  localparam logic [15:0] P_CLS_TEST_LO = 16'h0350;
  localparam logic [15:0] P_CLS_TEST_HI = 16'h0354;
  // slow_rx_pkts: RO, 64 bit
  localparam logic [15:0] P_SLOW_RX_PKTS_LO = 16'h0358;
  localparam logic [15:0] P_SLOW_RX_PKTS_HI = 16'h035C;
  // slow_rx_overflow: RO, 64 bit
  localparam logic [15:0] P_SLOW_RX_OVERFLOW_LO = 16'h0360;
  localparam logic [15:0] P_SLOW_RX_OVERFLOW_HI = 16'h0364;
  // rx_pkts: RO, 64 bit
  localparam logic [15:0] P_RX_PKTS_LO = 16'h0400;
  localparam logic [15:0] P_RX_PKTS_HI = 16'h0404;
  // rx_bytes: RO, 64 bit
  localparam logic [15:0] P_RX_BYTES_LO = 16'h0408;
  localparam logic [15:0] P_RX_BYTES_HI = 16'h040C;
  // stale: RO, 64 bit
  localparam logic [15:0] P_STALE_LO = 16'h0410;
  localparam logic [15:0] P_STALE_HI = 16'h0414;
  // learn_rx: RO, 64 bit
  localparam logic [15:0] P_LEARN_RX_LO = 16'h0418;
  localparam logic [15:0] P_LEARN_RX_HI = 16'h041C;
  // payload_err: RO, 64 bit
  localparam logic [15:0] P_PAYLOAD_ERR_LO = 16'h0420;
  localparam logic [15:0] P_PAYLOAD_ERR_HI = 16'h0424;
  // gap: RO, 64 bit
  localparam logic [15:0] P_GAP_LO = 16'h0428;
  localparam logic [15:0] P_GAP_HI = 16'h042C;
  // late: RO, 64 bit
  localparam logic [15:0] P_LATE_LO = 16'h0430;
  localparam logic [15:0] P_LATE_HI = 16'h0434;
  // late_old: RO, 64 bit
  localparam logic [15:0] P_LATE_OLD_LO = 16'h0438;
  localparam logic [15:0] P_LATE_OLD_HI = 16'h043C;
  // dup: RO, 64 bit
  localparam logic [15:0] P_DUP_LO = 16'h0440;
  localparam logic [15:0] P_DUP_HI = 16'h0444;
  // lat_count: RO, 64 bit
  localparam logic [15:0] P_LAT_COUNT_LO = 16'h0448;
  localparam logic [15:0] P_LAT_COUNT_HI = 16'h044C;
  // lat_sum: RO, 64 bit
  localparam logic [15:0] P_LAT_SUM_LO = 16'h0450;
  localparam logic [15:0] P_LAT_SUM_HI = 16'h0454;
  // lat_min_max: RO, 64 bit
  localparam logic [15:0] P_LAT_MIN_MAX_LO = 16'h0458;
  localparam logic [15:0] P_LAT_MIN_MAX_HI = 16'h045C;
  localparam int unsigned P_LAT_MIN_MAX_MIN_LSB = 0;
  localparam int unsigned P_LAT_MIN_MAX_MIN_W = 32;
  localparam int unsigned P_LAT_MIN_MAX_MAX_LSB = 32;
  localparam int unsigned P_LAT_MIN_MAX_MAX_W = 32;
  // jit_count: RO, 64 bit
  localparam logic [15:0] P_JIT_COUNT_LO = 16'h0460;
  localparam logic [15:0] P_JIT_COUNT_HI = 16'h0464;
  // jit_sum: RO, 64 bit
  localparam logic [15:0] P_JIT_SUM_LO = 16'h0468;
  localparam logic [15:0] P_JIT_SUM_HI = 16'h046C;
  // jit_max: RO, 64 bit
  localparam logic [15:0] P_JIT_MAX_LO = 16'h0470;
  localparam logic [15:0] P_JIT_MAX_HI = 16'h0474;
  localparam int unsigned P_JIT_MAX_MAX_LSB = 0;
  localparam int unsigned P_JIT_MAX_MAX_W = 32;
  // rx_first_tb: RO, 64 bit
  localparam logic [15:0] P_RX_FIRST_TB_LO = 16'h0478;
  localparam logic [15:0] P_RX_FIRST_TB_HI = 16'h047C;
  // rx_last_tb: RO, 64 bit
  localparam logic [15:0] P_RX_LAST_TB_LO = 16'h0480;
  localparam logic [15:0] P_RX_LAST_TB_HI = 16'h0484;
  // bcast_rx: RO, 64 bit
  localparam logic [15:0] P_BCAST_RX_LO = 16'h0488;
  localparam logic [15:0] P_BCAST_RX_HI = 16'h048C;
  // gap_events: RO, 64 bit
  localparam logic [15:0] P_GAP_EVENTS_LO = 16'h0490;
  localparam logic [15:0] P_GAP_EVENTS_HI = 16'h0494;
  // loss_last_ts: RO, 64 bit
  localparam logic [15:0] P_LOSS_LAST_TS_LO = 16'h0498;
  localparam logic [15:0] P_LOSS_LAST_TS_HI = 16'h049C;
  // iat_max: RO, 64 bit
  localparam logic [15:0] P_IAT_MAX_LO = 16'h04A0;
  localparam logic [15:0] P_IAT_MAX_HI = 16'h04A4;
  // iat_max_end_tb: RO, 64 bit
  localparam logic [15:0] P_IAT_MAX_END_TB_LO = 16'h04A8;
  localparam logic [15:0] P_IAT_MAX_END_TB_HI = 16'h04AC;
  // HIST[0..63]: RO, 64 bit, 64 phần tử
  localparam logic [15:0] P_HIST_BASE = 16'h0500;
  localparam int unsigned P_HIST_COUNT = 64;
  localparam int unsigned P_HIST_STRIDE = 8;

endpackage
