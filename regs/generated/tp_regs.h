/* Generated from regs/tp_regs.yaml by regs/gen.py -- DO NOT EDIT */
/* Hợp đồng C2 v1.1 */
#ifndef TP_REGS_H
#define TP_REGS_H

#define TP_REGS_SIZE 0x10000u
#define TP_REGS_BASE_DEFAULT 0xA0000000u
#define TP_PORT_SIZE 0x1000u
#define TP_PORT_BASE_P1 0x1000u
#define TP_PORT_BASE_P2 0x2000u
#define TP_ID_VALUE 1414550868u
#define TP_NPORT 2u
#define TP_HIST_BINS 64u
#define TP_SEQ_WINDOW 64u
#define TP_IP_SIZE_MIN_V4 46u
#define TP_IP_SIZE_MIN_V6 64u
#define TP_IP_SIZE_MAX 1600u
#define TP_CFG_TIMEOUT_AXIL_CYCLES 2048u

/* ID: RO, 32 bit */
#define TP_G_ID 0x000u
/* VERSION: RO, 32 bit */
#define TP_G_VERSION 0x004u
#define TP_G_VERSION_PATCH_SHIFT 0u
#define TP_G_VERSION_PATCH_MASK 0xFFu
#define TP_G_VERSION_MINOR_SHIFT 8u
#define TP_G_VERSION_MINOR_MASK 0xFFu
#define TP_G_VERSION_MAJOR_SHIFT 16u
#define TP_G_VERSION_MAJOR_MASK 0xFFu
/* BUILD_ID: RO, 32 bit */
#define TP_G_BUILD_ID 0x008u
/* CAPS: RO, 32 bit */
#define TP_G_CAPS 0x00Cu
#define TP_G_CAPS_NPORT_SHIFT 0u
#define TP_G_CAPS_NPORT_MASK 0xFu
#define TP_G_CAPS_HIST_BINS_SHIFT 4u
#define TP_G_CAPS_HIST_BINS_MASK 0xFFu
#define TP_G_CAPS_SEQ_WINDOW_SHIFT 12u
#define TP_G_CAPS_SEQ_WINDOW_MASK 0xFFu
#define TP_G_CAPS_RFC2544_SHIFT 20u
#define TP_G_CAPS_RFC2544_MASK 0x1u
#define TP_G_CAPS_MODE_SWITCH_SHIFT 21u
#define TP_G_CAPS_MODE_SWITCH_MASK 0x1u
#define TP_G_CAPS_DW_SHIFT 24u
#define TP_G_CAPS_DW_MASK 0x3Fu
/* TB_FREQ_HZ: RO, 32 bit */
#define TP_G_TB_FREQ_HZ 0x010u
/* VARIANT: RO, 32 bit */
#define TP_G_VARIANT 0x014u
#define TP_G_VARIANT_VARIANT_SHIFT 0u
#define TP_G_VARIANT_VARIANT_MASK 0xFFu
/* TB_NOW_LO/HI: RO, 64 bit */
#define TP_G_TB_NOW_LO 0x018u
#define TP_G_TB_NOW_HI 0x01Cu
/* TRIAL_CTRL: WO, 32 bit */
#define TP_G_TRIAL_CTRL 0x020u
#define TP_G_TRIAL_CTRL_START_SHIFT 0u
#define TP_G_TRIAL_CTRL_START_MASK 0x1u
#define TP_G_TRIAL_CTRL_STOP_SHIFT 1u
#define TP_G_TRIAL_CTRL_STOP_MASK 0x1u
#define TP_G_TRIAL_CTRL_LEARN_SHIFT 2u
#define TP_G_TRIAL_CTRL_LEARN_MASK 0x1u
#define TP_G_TRIAL_CTRL_P1_TX_SHIFT 8u
#define TP_G_TRIAL_CTRL_P1_TX_MASK 0x1u
#define TP_G_TRIAL_CTRL_P2_TX_SHIFT 9u
#define TP_G_TRIAL_CTRL_P2_TX_MASK 0x1u
/* TRIAL_STATUS: RO, 32 bit */
#define TP_G_TRIAL_STATUS 0x024u
#define TP_G_TRIAL_STATUS_BUSY_SHIFT 0u
#define TP_G_TRIAL_STATUS_BUSY_MASK 0x1u
#define TP_G_TRIAL_STATUS_DONE_SHIFT 1u
#define TP_G_TRIAL_STATUS_DONE_MASK 0x1u
#define TP_G_TRIAL_STATUS_ABORTED_SHIFT 2u
#define TP_G_TRIAL_STATUS_ABORTED_MASK 0x1u
#define TP_G_TRIAL_STATUS_LEARN_MODE_SHIFT 3u
#define TP_G_TRIAL_STATUS_LEARN_MODE_MASK 0x1u
#define TP_G_TRIAL_STATUS_REJECTED_SHIFT 4u
#define TP_G_TRIAL_STATUS_REJECTED_MASK 0x1u
/* TRIAL_ID: RW, 32 bit */
#define TP_G_TRIAL_ID 0x028u
#define TP_G_TRIAL_ID_TRIAL_ID_SHIFT 0u
#define TP_G_TRIAL_ID_TRIAL_ID_MASK 0xFFu
/* TRIAL_DURATION_LO/HI: RW, 64 bit */
#define TP_G_TRIAL_DURATION_LO 0x030u
#define TP_G_TRIAL_DURATION_HI 0x034u
/* TRIAL_LEAD: RW, 32 bit */
#define TP_G_TRIAL_LEAD 0x038u
/* TRIAL_START_TB_LO/HI: RO, 64 bit */
#define TP_G_TRIAL_START_TB_LO 0x040u
#define TP_G_TRIAL_START_TB_HI 0x044u
/* TRIAL_END_TB_LO/HI: RO, 64 bit */
#define TP_G_TRIAL_END_TB_LO 0x048u
#define TP_G_TRIAL_END_TB_HI 0x04Cu
/* IRQ_STATUS: W1C, 32 bit */
#define TP_G_IRQ_STATUS 0x050u
#define TP_G_IRQ_STATUS_TRIAL_DONE_SHIFT 0u
#define TP_G_IRQ_STATUS_TRIAL_DONE_MASK 0x1u
#define TP_G_IRQ_STATUS_LINK_P1_SHIFT 1u
#define TP_G_IRQ_STATUS_LINK_P1_MASK 0x1u
#define TP_G_IRQ_STATUS_LINK_P2_SHIFT 2u
#define TP_G_IRQ_STATUS_LINK_P2_MASK 0x1u
/* IRQ_ENABLE: RW, 32 bit */
#define TP_G_IRQ_ENABLE 0x054u
#define TP_G_IRQ_ENABLE_TRIAL_DONE_SHIFT 0u
#define TP_G_IRQ_ENABLE_TRIAL_DONE_MASK 0x1u
#define TP_G_IRQ_ENABLE_LINK_P1_SHIFT 1u
#define TP_G_IRQ_ENABLE_LINK_P1_MASK 0x1u
#define TP_G_IRQ_ENABLE_LINK_P2_SHIFT 2u
#define TP_G_IRQ_ENABLE_LINK_P2_MASK 0x1u
/* LEARN_INTERVAL: RW, 32 bit */
#define TP_G_LEARN_INTERVAL 0x058u
/* SCRATCH: RW, 32 bit */
#define TP_G_SCRATCH 0x060u
/* TRIAL_PHASE2_LO/HI: RW, 64 bit */
#define TP_G_TRIAL_PHASE2_LO 0x068u
#define TP_G_TRIAL_PHASE2_HI 0x06Cu

/* PORT_CTRL: RW, 32 bit */
#define TP_P_PORT_CTRL 0x000u
#define TP_P_PORT_CTRL_ENABLE_SHIFT 0u
#define TP_P_PORT_CTRL_ENABLE_MASK 0x1u
#define TP_P_PORT_CTRL_IP_VER_SHIFT 1u
#define TP_P_PORT_CTRL_IP_VER_MASK 0x1u
#define TP_P_PORT_CTRL_UDP_CSUM_V4_SHIFT 2u
#define TP_P_PORT_CTRL_UDP_CSUM_V4_MASK 0x1u
#define TP_P_PORT_CTRL_DP_RESET_SHIFT 3u
#define TP_P_PORT_CTRL_DP_RESET_MASK 0x1u
#define TP_P_PORT_CTRL_RSVD_LOOPBACK_SHIFT 4u
#define TP_P_PORT_CTRL_RSVD_LOOPBACK_MASK 0x7u
/* PORT_STATUS: RO+W1C, 32 bit */
#define TP_P_PORT_STATUS 0x004u
#define TP_P_PORT_STATUS_LINK_UP_SHIFT 0u
#define TP_P_PORT_STATUS_LINK_UP_MASK 0x1u
#define TP_P_PORT_STATUS_BLOCK_LOCK_SHIFT 1u
#define TP_P_PORT_STATUS_BLOCK_LOCK_MASK 0x1u
#define TP_P_PORT_STATUS_CFG_ERR_SHIFT 2u
#define TP_P_PORT_STATUS_CFG_ERR_MASK 0x1u
#define TP_P_PORT_STATUS_GEN_ACTIVE_SHIFT 3u
#define TP_P_PORT_STATUS_GEN_ACTIVE_MASK 0x1u
#define TP_P_PORT_STATUS_MOD_PRESENT_SHIFT 4u
#define TP_P_PORT_STATUS_MOD_PRESENT_MASK 0x1u
#define TP_P_PORT_STATUS_MOD_LOS_SHIFT 5u
#define TP_P_PORT_STATUS_MOD_LOS_MASK 0x1u
#define TP_P_PORT_STATUS_MOD_INFO_VALID_SHIFT 6u
#define TP_P_PORT_STATUS_MOD_INFO_VALID_MASK 0x3u
#define TP_P_PORT_STATUS_GEN_UNDERRUN_SHIFT 8u
#define TP_P_PORT_STATUS_GEN_UNDERRUN_MASK 0x1u
/* IP_SIZE: RW, 32 bit */
#define TP_P_IP_SIZE 0x008u
#define TP_P_IP_SIZE_IP_SIZE_SHIFT 0u
#define TP_P_IP_SIZE_IP_SIZE_MASK 0x7FFu
/* RATE_INC_FRAC: RW, 32 bit */
#define TP_P_RATE_INC_FRAC 0x00Cu
/* RATE_INC_INT: RW, 32 bit */
#define TP_P_RATE_INC_INT 0x010u
#define TP_P_RATE_INC_INT_RATE_INC_INT_SHIFT 0u
#define TP_P_RATE_INC_INT_RATE_INC_INT_MASK 0xFFu
/* UDP_PORTS: RW, 32 bit */
#define TP_P_UDP_PORTS 0x014u
#define TP_P_UDP_PORTS_DST_PORT_SHIFT 0u
#define TP_P_UDP_PORTS_DST_PORT_MASK 0xFFFFu
#define TP_P_UDP_PORTS_SRC_PORT_SHIFT 16u
#define TP_P_UDP_PORTS_SRC_PORT_MASK 0xFFFFu
/* PORT_SPEED_REQ: RW, 32 bit */
#define TP_P_PORT_SPEED_REQ 0x018u
#define TP_P_PORT_SPEED_REQ_SPEED_REQ_SHIFT 0u
#define TP_P_PORT_SPEED_REQ_SPEED_REQ_MASK 0x3u
/* PORT_SPEED_ACT: RO, 32 bit */
#define TP_P_PORT_SPEED_ACT 0x01Cu
#define TP_P_PORT_SPEED_ACT_SPEED_ACT_SHIFT 0u
#define TP_P_PORT_SPEED_ACT_SPEED_ACT_MASK 0x3u
#define TP_P_PORT_SPEED_ACT_CHANGE_COUNT_SHIFT 16u
#define TP_P_PORT_SPEED_ACT_CHANGE_COUNT_MASK 0xFFFFu
/* DST_MAC_LO/HI: RW, 64 bit */
#define TP_P_DST_MAC_LO 0x020u
#define TP_P_DST_MAC_HI 0x024u
/* SRC_MAC_LO/HI: RW, 64 bit */
#define TP_P_SRC_MAC_LO 0x028u
#define TP_P_SRC_MAC_HI 0x02Cu
/* IPV4_SRC: RW, 32 bit */
#define TP_P_IPV4_SRC 0x030u
/* IPV4_DST: RW, 32 bit */
#define TP_P_IPV4_DST 0x034u
/* IPV4_HDR_CSUM: RW, 32 bit */
#define TP_P_IPV4_HDR_CSUM 0x038u
#define TP_P_IPV4_HDR_CSUM_CSUM_SHIFT 0u
#define TP_P_IPV4_HDR_CSUM_CSUM_MASK 0xFFFFu
/* TOS_TTL: RW, 32 bit */
#define TP_P_TOS_TTL 0x03Cu
#define TP_P_TOS_TTL_TTL_SHIFT 0u
#define TP_P_TOS_TTL_TTL_MASK 0xFFu
#define TP_P_TOS_TTL_TOS_SHIFT 8u
#define TP_P_TOS_TTL_TOS_MASK 0xFFu
/* IPV6_SRC0..3: RW, 32 bit */
#define TP_P_IPV6_SRC_BASE 0x040u
#define TP_P_IPV6_SRC_COUNT 4u
#define TP_P_IPV6_SRC_STRIDE 4u
/* IPV6_DST0..3: RW, 32 bit */
#define TP_P_IPV6_DST_BASE 0x050u
#define TP_P_IPV6_DST_COUNT 4u
#define TP_P_IPV6_DST_STRIDE 4u
/* MCAST_MAC_LO/HI[0..3]: RW, 64 bit */
#define TP_P_MCAST_MAC_BASE 0x060u
#define TP_P_MCAST_MAC_COUNT 4u
#define TP_P_MCAST_MAC_STRIDE 8u
/* MCAST_EN: RW, 32 bit */
#define TP_P_MCAST_EN 0x080u
#define TP_P_MCAST_EN_EN_SHIFT 0u
#define TP_P_MCAST_EN_EN_MASK 0xFu
/* CLS_TO_LINUX: RW, 32 bit */
#define TP_P_CLS_TO_LINUX 0x084u
#define TP_P_CLS_TO_LINUX_MAC_MISMATCH_SHIFT 0u
#define TP_P_CLS_TO_LINUX_MAC_MISMATCH_MASK 0x1u
#define TP_P_CLS_TO_LINUX_FRAG_SHIFT 1u
#define TP_P_CLS_TO_LINUX_FRAG_MASK 0x1u
#define TP_P_CLS_TO_LINUX_IP_OPT_SHIFT 2u
#define TP_P_CLS_TO_LINUX_IP_OPT_MASK 0x1u
#define TP_P_CLS_TO_LINUX_WRONG_PORT_SHIFT 3u
#define TP_P_CLS_TO_LINUX_WRONG_PORT_MASK 0x1u
#define TP_P_CLS_TO_LINUX_BAD_MAGIC_SHIFT 4u
#define TP_P_CLS_TO_LINUX_BAD_MAGIC_MASK 0x1u
#define TP_P_CLS_TO_LINUX_OTHER_SHIFT 5u
#define TP_P_CLS_TO_LINUX_OTHER_MASK 0x1u
/* LINE_RATE_MBPS: RO, 32 bit */
#define TP_P_LINE_RATE_MBPS 0x088u
/* PORT_CLK_HZ: RO, 32 bit */
#define TP_P_PORT_CLK_HZ 0x08Cu
/* HIST_OFFSET: RW, 32 bit */
#define TP_P_HIST_OFFSET 0x090u
/* HIST_SHIFT: RW, 32 bit */
#define TP_P_HIST_SHIFT 0x094u
#define TP_P_HIST_SHIFT_SHIFT_SHIFT 0u
#define TP_P_HIST_SHIFT_SHIFT_MASK 0x1Fu
/* TX_CLK_MEAS_HZ: RO, 32 bit */
#define TP_P_TX_CLK_MEAS_HZ 0x098u
/* RX_CLK_MEAS_HZ: RO, 32 bit */
#define TP_P_RX_CLK_MEAS_HZ 0x09Cu
/* INJ_CTRL: RW, 32 bit */
#define TP_P_INJ_CTRL 0x0A0u
#define TP_P_INJ_CTRL_DROP_SHIFT 0u
#define TP_P_INJ_CTRL_DROP_MASK 0x1u
#define TP_P_INJ_CTRL_DUP_SHIFT 1u
#define TP_P_INJ_CTRL_DUP_MASK 0x1u
#define TP_P_INJ_CTRL_REORDER_SHIFT 2u
#define TP_P_INJ_CTRL_REORDER_MASK 0x1u
#define TP_P_INJ_CTRL_CORRUPT_SHIFT 3u
#define TP_P_INJ_CTRL_CORRUPT_MASK 0x1u
#define TP_P_INJ_CTRL_INJ_EN_SHIFT 31u
#define TP_P_INJ_CTRL_INJ_EN_MASK 0x1u
/* INJ_DROP_N: RW, 32 bit */
#define TP_P_INJ_DROP_N 0x0A4u
/* INJ_DUP_N: RW, 32 bit */
#define TP_P_INJ_DUP_N 0x0A8u
/* INJ_REORDER_N: RW, 32 bit */
#define TP_P_INJ_REORDER_N 0x0ACu
/* INJ_CORRUPT_N: RW, 32 bit */
#define TP_P_INJ_CORRUPT_N 0x0B0u
/* PKT_LIMIT_LO/HI: RW, 64 bit */
#define TP_P_PKT_LIMIT_LO 0x0B4u
#define TP_P_PKT_LIMIT_HI 0x0B8u
/* RATE2_INC_FRAC: RW, 32 bit */
#define TP_P_RATE2_INC_FRAC 0x0BCu
/* RATE2_INC_INT: RW, 32 bit */
#define TP_P_RATE2_INC_INT 0x0C0u
#define TP_P_RATE2_INC_INT_RATE2_INC_INT_SHIFT 0u
#define TP_P_RATE2_INC_INT_RATE2_INC_INT_MASK 0xFFu
/* BURST_N: RW, 32 bit */
#define TP_P_BURST_N 0x0C4u
/* BURST_PERIOD: RW, 32 bit */
#define TP_P_BURST_PERIOD 0x0C8u
/* BCAST_N: RW, 32 bit */
#define TP_P_BCAST_N 0x0CCu
/* SEQ_START: RW, 32 bit */
#define TP_P_SEQ_START 0x0D0u
/* SNAP_CTRL: WO, 32 bit */
#define TP_P_SNAP_CTRL 0x100u
#define TP_P_SNAP_CTRL_SNAPSHOT_SHIFT 0u
#define TP_P_SNAP_CTRL_SNAPSHOT_MASK 0x1u
#define TP_P_SNAP_CTRL_CLEAR_SHIFT 1u
#define TP_P_SNAP_CTRL_CLEAR_MASK 0x1u
/* SNAP_STATUS: RO, 32 bit */
#define TP_P_SNAP_STATUS 0x104u
#define TP_P_SNAP_STATUS_SNAP_DONE_SHIFT 0u
#define TP_P_SNAP_STATUS_SNAP_DONE_MASK 0x1u
#define TP_P_SNAP_STATUS_CLEAR_DONE_SHIFT 1u
#define TP_P_SNAP_STATUS_CLEAR_DONE_MASK 0x1u
#define TP_P_SNAP_STATUS_SNAP_COUNT_SHIFT 16u
#define TP_P_SNAP_STATUS_SNAP_COUNT_MASK 0xFFFFu
/* tx_pkts: RO, 64 bit */
#define TP_P_TX_PKTS_LO 0x200u
#define TP_P_TX_PKTS_HI 0x204u
/* tx_first_tb: RO, 64 bit */
#define TP_P_TX_FIRST_TB_LO 0x208u
#define TP_P_TX_FIRST_TB_HI 0x20Cu
/* tx_last_tb: RO, 64 bit */
#define TP_P_TX_LAST_TB_LO 0x210u
#define TP_P_TX_LAST_TB_HI 0x214u
/* learn_tx: RO, 64 bit */
#define TP_P_LEARN_TX_LO 0x218u
#define TP_P_LEARN_TX_HI 0x21Cu
/* slow_tx_pkts: RO, 64 bit */
#define TP_P_SLOW_TX_PKTS_LO 0x220u
#define TP_P_SLOW_TX_PKTS_HI 0x224u
/* slow_tx_bytes: RO, 64 bit */
#define TP_P_SLOW_TX_BYTES_LO 0x228u
#define TP_P_SLOW_TX_BYTES_HI 0x22Cu
/* inj_drop: RO, 64 bit */
#define TP_P_INJ_DROP_LO 0x230u
#define TP_P_INJ_DROP_HI 0x234u
/* inj_dup: RO, 64 bit */
#define TP_P_INJ_DUP_LO 0x238u
#define TP_P_INJ_DUP_HI 0x23Cu
/* inj_reorder: RO, 64 bit */
#define TP_P_INJ_REORDER_LO 0x240u
#define TP_P_INJ_REORDER_HI 0x244u
/* inj_corrupt: RO, 64 bit */
#define TP_P_INJ_CORRUPT_LO 0x248u
#define TP_P_INJ_CORRUPT_HI 0x24Cu
/* bcast_tx: RO, 64 bit */
#define TP_P_BCAST_TX_LO 0x250u
#define TP_P_BCAST_TX_HI 0x254u
/* phase2_tb: RO, 64 bit */
#define TP_P_PHASE2_TB_LO 0x258u
#define TP_P_PHASE2_TB_HI 0x25Cu
/* rx_total: RO, 64 bit */
#define TP_P_RX_TOTAL_LO 0x300u
#define TP_P_RX_TOTAL_HI 0x304u
/* rx_err: RO, 64 bit */
#define TP_P_RX_ERR_LO 0x308u
#define TP_P_RX_ERR_HI 0x30Cu
/* pause_rx: RO, 64 bit */
#define TP_P_PAUSE_RX_LO 0x310u
#define TP_P_PAUSE_RX_HI 0x314u
/* cls_ctrl: RO, 64 bit */
#define TP_P_CLS_CTRL_LO 0x318u
#define TP_P_CLS_CTRL_HI 0x31Cu
/* cls_mac_mismatch: RO, 64 bit */
#define TP_P_CLS_MAC_MISMATCH_LO 0x320u
#define TP_P_CLS_MAC_MISMATCH_HI 0x324u
/* cls_frag: RO, 64 bit */
#define TP_P_CLS_FRAG_LO 0x328u
#define TP_P_CLS_FRAG_HI 0x32Cu
/* cls_ip_opt: RO, 64 bit */
#define TP_P_CLS_IP_OPT_LO 0x330u
#define TP_P_CLS_IP_OPT_HI 0x334u
/* cls_wrong_port: RO, 64 bit */
#define TP_P_CLS_WRONG_PORT_LO 0x338u
#define TP_P_CLS_WRONG_PORT_HI 0x33Cu
/* cls_bad_magic: RO, 64 bit */
#define TP_P_CLS_BAD_MAGIC_LO 0x340u
#define TP_P_CLS_BAD_MAGIC_HI 0x344u
/* cls_other: RO, 64 bit */
#define TP_P_CLS_OTHER_LO 0x348u
#define TP_P_CLS_OTHER_HI 0x34Cu
/* cls_test: RO, 64 bit */
#define TP_P_CLS_TEST_LO 0x350u
#define TP_P_CLS_TEST_HI 0x354u
/* slow_rx_pkts: RO, 64 bit */
#define TP_P_SLOW_RX_PKTS_LO 0x358u
#define TP_P_SLOW_RX_PKTS_HI 0x35Cu
/* slow_rx_overflow: RO, 64 bit */
#define TP_P_SLOW_RX_OVERFLOW_LO 0x360u
#define TP_P_SLOW_RX_OVERFLOW_HI 0x364u
/* rx_pkts: RO, 64 bit */
#define TP_P_RX_PKTS_LO 0x400u
#define TP_P_RX_PKTS_HI 0x404u
/* rx_bytes: RO, 64 bit */
#define TP_P_RX_BYTES_LO 0x408u
#define TP_P_RX_BYTES_HI 0x40Cu
/* stale: RO, 64 bit */
#define TP_P_STALE_LO 0x410u
#define TP_P_STALE_HI 0x414u
/* learn_rx: RO, 64 bit */
#define TP_P_LEARN_RX_LO 0x418u
#define TP_P_LEARN_RX_HI 0x41Cu
/* payload_err: RO, 64 bit */
#define TP_P_PAYLOAD_ERR_LO 0x420u
#define TP_P_PAYLOAD_ERR_HI 0x424u
/* gap: RO, 64 bit */
#define TP_P_GAP_LO 0x428u
#define TP_P_GAP_HI 0x42Cu
/* late: RO, 64 bit */
#define TP_P_LATE_LO 0x430u
#define TP_P_LATE_HI 0x434u
/* late_old: RO, 64 bit */
#define TP_P_LATE_OLD_LO 0x438u
#define TP_P_LATE_OLD_HI 0x43Cu
/* dup: RO, 64 bit */
#define TP_P_DUP_LO 0x440u
#define TP_P_DUP_HI 0x444u
/* lat_count: RO, 64 bit */
#define TP_P_LAT_COUNT_LO 0x448u
#define TP_P_LAT_COUNT_HI 0x44Cu
/* lat_sum: RO, 64 bit */
#define TP_P_LAT_SUM_LO 0x450u
#define TP_P_LAT_SUM_HI 0x454u
/* lat_min_max: RO, 64 bit */
#define TP_P_LAT_MIN_MAX_LO 0x458u
#define TP_P_LAT_MIN_MAX_HI 0x45Cu
#define TP_P_LAT_MIN_MAX_MIN_SHIFT 0u
#define TP_P_LAT_MIN_MAX_MIN_MASK 0xFFFFFFFFu
#define TP_P_LAT_MIN_MAX_MAX_SHIFT 32u
#define TP_P_LAT_MIN_MAX_MAX_MASK 0xFFFFFFFFu
/* jit_count: RO, 64 bit */
#define TP_P_JIT_COUNT_LO 0x460u
#define TP_P_JIT_COUNT_HI 0x464u
/* jit_sum: RO, 64 bit */
#define TP_P_JIT_SUM_LO 0x468u
#define TP_P_JIT_SUM_HI 0x46Cu
/* jit_max: RO, 64 bit */
#define TP_P_JIT_MAX_LO 0x470u
#define TP_P_JIT_MAX_HI 0x474u
#define TP_P_JIT_MAX_MAX_SHIFT 0u
#define TP_P_JIT_MAX_MAX_MASK 0xFFFFFFFFu
/* rx_first_tb: RO, 64 bit */
#define TP_P_RX_FIRST_TB_LO 0x478u
#define TP_P_RX_FIRST_TB_HI 0x47Cu
/* rx_last_tb: RO, 64 bit */
#define TP_P_RX_LAST_TB_LO 0x480u
#define TP_P_RX_LAST_TB_HI 0x484u
/* bcast_rx: RO, 64 bit */
#define TP_P_BCAST_RX_LO 0x488u
#define TP_P_BCAST_RX_HI 0x48Cu
/* gap_events: RO, 64 bit */
#define TP_P_GAP_EVENTS_LO 0x490u
#define TP_P_GAP_EVENTS_HI 0x494u
/* loss_last_ts: RO, 64 bit */
#define TP_P_LOSS_LAST_TS_LO 0x498u
#define TP_P_LOSS_LAST_TS_HI 0x49Cu
/* iat_max: RO, 64 bit */
#define TP_P_IAT_MAX_LO 0x4A0u
#define TP_P_IAT_MAX_HI 0x4A4u
/* iat_max_end_tb: RO, 64 bit */
#define TP_P_IAT_MAX_END_TB_LO 0x4A8u
#define TP_P_IAT_MAX_END_TB_HI 0x4ACu
/* HIST[0..63]: RO, 64 bit */
#define TP_P_HIST_BASE 0x500u
#define TP_P_HIST_COUNT 64u
#define TP_P_HIST_STRIDE 8u

#endif /* TP_REGS_H */
