// tp_rx_pkg — hằng và hàm dùng chung cho đường nhận (A3): classifier, checker, slow RX.
// Theo hợp đồng C1 v1.0 (docs/03_PACKET_FORMAT.md) và docs/02_ARCHITECTURE.md §4.

package tp_rx_pkg;

  // Offset trong khung (03 §1, §2)
  localparam int V4_UDP_OFF     = 34;
  localparam int V4_TEST_OFF    = 42;
  localparam int V4_PAYLOAD_OFF = 58;
  localparam int V6_UDP_OFF     = 54;
  localparam int V6_TEST_OFF    = 62;
  localparam int V6_PAYLOAD_OFF = 78;
  localparam int ETH_HDR_LEN    = 14;
  // Số byte đầu khung classifier và checker cần (v6: tx_ts kết thúc ở byte 77)
  localparam int HDR_BYTES      = 78;

  localparam logic [15:0] ETYPE_IPV4  = 16'h0800;
  localparam logic [15:0] ETYPE_IPV6  = 16'h86DD;
  localparam logic [15:0] ETYPE_ARP   = 16'h0806;
  localparam logic [15:0] ETYPE_PAUSE = 16'h8808;
  localparam logic [15:0] TEST_MAGIC  = 16'h5450;
  localparam logic [3:0]  TEST_HDR_VER = 4'd1;
  localparam logic [47:0] MAC_BCAST   = 48'hFFFF_FFFF_FFFF;

  // Loại phân loại (02 §4.1). Mã nội bộ, không phải giá trị thanh ghi.
  typedef enum logic [3:0] {
    CAT_RX_ERR       = 4'd0,
    CAT_PAUSE        = 4'd1,
    CAT_MAC_MISMATCH = 4'd2,
    CAT_CTRL         = 4'd3,
    CAT_FRAG         = 4'd4,
    CAT_IP_OPT       = 4'd5,
    CAT_WRONG_PORT   = 4'd6,
    CAT_BAD_MAGIC    = 4'd7,
    CAT_OTHER        = 4'd8,
    CAT_TEST         = 4'd9
  } cat_e;

  // Bit của CLS_TO_LINUX (04 §2)
  localparam logic [2:0] MB_MAC_MISMATCH = 3'd0;
  localparam logic [2:0] MB_FRAG = 3'd1;
  localparam logic [2:0] MB_IP_OPT = 3'd2;
  localparam logic [2:0] MB_WRONG_PORT = 3'd3;
  localparam logic [2:0] MB_BAD_MAGIC = 3'd4;
  localparam logic [2:0] MB_OTHER = 3'd5;

  // Một bước xorshift64 (13, 7, 17), 03 §5
  function automatic logic [63:0] xs_step(input logic [63:0] x);
    logic [63:0] y;
    y = x ^ (x << 13);
    y = y ^ (y >> 7);
    y = y ^ (y << 17);
    return y;
  endfunction

  // state0 = (seq << 32) | (~seq & 0xFFFFFFFF)
  function automatic logic [63:0] xs_state0(input logic [31:0] seq);
    return {seq, ~seq};
  endfunction

  // IPv6 next header coi là extension (L-3), không gồm 44 (frag) và 58 (ICMPv6)
  function automatic logic is_v6_ext(input logic [7:0] nh);
    case (nh)
      8'd0, 8'd43, 8'd50, 8'd51, 8'd60, 8'd135, 8'd139, 8'd140, 8'd253, 8'd254: return 1'b1;
      default: return 1'b0;
    endcase
  endfunction

endpackage
