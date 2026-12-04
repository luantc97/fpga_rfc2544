// tp_cls — classifier phía nhận của một cổng (docs/02_ARCHITECTURE.md §4.1, §4.3 L-1…L-7; hợp đồng C1, C3).
//
// Pipeline (miền rxk_clk, không có backpressure, nhận 1 beat/chu kỳ, chịu rx_tvalid ngắt quãng):
//   s0  beat vào từ adapter (C3 §8.2). Chốt tb_now ở beat SOP; ghi HDR_BYTES byte đầu khung vào `hdr`.
//   s1  beat đã đăng ký. `hdr` đã chứa beat này. Kiểm payload (tp_checker_payload). Beat cuối: phân loại.
//   s2  beat đã đăng ký lần nữa (đi vào tp_slow_rx_buf) + bản ghi khung (rec_*) hợp lệ đúng chu kỳ beat cuối.
//
// Phân loại chốt ở EOP vì lỗi FCS (`rx_tuser`) chỉ biết ở beat cuối. Mọi kiểm tra theo nội dung, không theo độ dài.

module tp_cls
  import tp_rx_pkg::*;
#(
  parameter int DW = 8                       // byte/beat: 8 hoặc 32
) (
  input  logic                 clk,
  input  logic                 rst,

  // C3 RX (adapter -> lõi)
  input  logic [8*DW-1:0]      rx_tdata,
  input  logic [DW-1:0]        rx_tkeep,
  input  logic                 rx_tlast,
  input  logic                 rx_tvalid,
  input  logic                 rx_tuser,

  input  logic [63:0]          tb_now,       // timebase ở miền rxk_clk

  // Cấu hình (ổn định khi trial chạy)
  input  logic                 cfg_ip_ver,   // PORT_CTRL.IP_VER: 0 = v4, 1 = v6
  input  logic [47:0]          cfg_port_mac, // SRC_MAC
  input  logic [31:0]          cfg_ipv4,     // IPV4_SRC
  input  logic [127:0]         cfg_ipv6,     // IPV6_SRC0..3 (word 0 ở bit cao)
  input  logic [15:0]          cfg_test_port,// UDP_PORTS[15:0]
  input  logic [4*48-1:0]      cfg_mcast_mac,// MCAST_MAC[i] ở [48*i +: 48]
  input  logic [3:0]           cfg_mcast_en,
  input  logic [5:0]           cfg_cls_to_linux,

  // Luồng beat s2 (cho tp_slow_rx_buf)
  output logic                 s2_valid,
  output logic [8*DW-1:0]      s2_data,
  output logic [DW-1:0]        s2_keep,
  output logic                 s2_last,

  // Bản ghi khung, hợp lệ ở chu kỳ s2 có s2_last
  output logic                 rec_valid,
  output cat_e                 rec_cat,
  output logic                 rec_linux,    // đích Linux (ctrl, hoặc loại "khác" có bit mask)
  output logic                 rec_bcast,    // gói test có MAC đích broadcast
  output logic [7:0]           rec_trial_id,
  output logic                 rec_learning,
  output logic [31:0]          rec_seq,
  output logic [63:0]          rec_tx_ts,
  output logic [15:0]          rec_len,      // độ dài khung AXIS (byte)
  output logic                 rec_len_ok,   // len = IP total + 14 và đủ chỗ cho payload
  output logic                 rec_payload_ok,
  output logic [63:0]          rec_rx_tb
);

  localparam int NHB = (HDR_BYTES + DW - 1) / DW;   // số beat đầu khung được lưu
  localparam int HB  = NHB * DW;
  localparam int BIW = 16;                          // bề rộng chỉ số beat / độ dài

  // ---------------------------------------------------------------- s0
  logic            in_frame;
  logic [BIW-1:0]  bcnt;
  logic [BIW-1:0]  bidx0;
  logic            sop0;
  logic [8*DW-1:0] data0;
  logic [7:0]      hdr [HB];
  logic [63:0]     fr_tb;

  assign sop0  = rx_tvalid && !in_frame;
  assign bidx0 = in_frame ? bcnt : '0;

  always_comb begin
    for (int i = 0; i < DW; i++) data0[8*i +: 8] = rx_tkeep[i] ? rx_tdata[8*i +: 8] : 8'h00;
  end

  always_ff @(posedge clk) begin
    if (rst) begin
      in_frame <= 1'b0;
      bcnt     <= '0;
    end else if (rx_tvalid) begin
      in_frame <= !rx_tlast;
      bcnt     <= rx_tlast ? '0 : ((bidx0 == {BIW{1'b1}}) ? bidx0 : bidx0 + 1'b1);
    end
  end

  always_ff @(posedge clk) begin
    if (rx_tvalid) begin
      if (sop0) fr_tb <= tb_now;
      for (int b = 0; b < NHB; b++) begin
        if (bidx0 == BIW'(b)) begin
          for (int i = 0; i < DW; i++) hdr[b*DW + i] <= data0[8*i +: 8];
        end else if (sop0) begin
          for (int i = 0; i < DW; i++) hdr[b*DW + i] <= 8'h00;
        end
      end
    end
  end

  // ---------------------------------------------------------------- s1
  logic            s1_valid, s1_last, s1_user;
  logic [8*DW-1:0] s1_data;
  logic [DW-1:0]   s1_keep;
  logic [BIW-1:0]  s1_bidx;

  always_ff @(posedge clk) begin
    if (rst) s1_valid <= 1'b0;
    else     s1_valid <= rx_tvalid;
    s1_data <= data0;
    s1_keep <= rx_tkeep;
    s1_last <= rx_tlast;
    s1_user <= rx_tuser;
    s1_bidx <= bidx0;
  end

  // Đọc trường từ hdr
  function automatic logic [15:0] u16(input int off);
    return {hdr[off], hdr[off+1]};
  endfunction

  logic [15:0] etype;
  logic [47:0] dst_mac;
  logic        is_v4_frame;   // theo EtherType (dùng cho parse_test như mô hình)
  assign etype       = u16(12);
  assign dst_mac     = {hdr[0], hdr[1], hdr[2], hdr[3], hdr[4], hdr[5]};
  assign is_v4_frame = (etype == ETYPE_IPV4);

  // Độ dài khung ở beat cuối
  logic [BIW-1:0] nkeep, s1_len;
  always_comb begin
    nkeep = '0;
    for (int i = 0; i < DW; i++) nkeep = nkeep + BIW'(s1_keep[i]);
  end
  localparam int DWL2 = $clog2(DW);
  assign s1_len = (s1_bidx << DWL2) + nkeep;

  // Kiểm payload theo luồng
  logic [31:0] hdr_seq;
  logic        pl_bad;
  assign hdr_seq = is_v4_frame ? {hdr[V4_TEST_OFF+4], hdr[V4_TEST_OFF+5], hdr[V4_TEST_OFF+6], hdr[V4_TEST_OFF+7]}
                               : {hdr[V6_TEST_OFF+4], hdr[V6_TEST_OFF+5], hdr[V6_TEST_OFF+6], hdr[V6_TEST_OFF+7]};

  tp_checker_payload #(.DW(DW), .BIW(BIW)) u_pl (
    .clk     (clk),
    .valid   (s1_valid),
    .data    (s1_data),
    .keep    (s1_keep),
    .last    (s1_last),
    .bidx    (s1_bidx),
    .v6      (!is_v4_frame),
    .seq     (hdr_seq),
    .bad     (pl_bad)
  );

  // Phân loại (tổ hợp, dùng ở beat cuối)
  cat_e        c_cat;
  logic        c_linux, c_bcast;

  function automatic logic masked(input logic [2:0] bitn);
    return cfg_cls_to_linux[bitn];
  endfunction

  logic mac_ok;
  always_comb begin
    mac_ok = (dst_mac == cfg_port_mac) || (dst_mac == MAC_BCAST);
    for (int m = 0; m < 4; m++)
      if (cfg_mcast_en[m] && dst_mac == cfg_mcast_mac[48*m +: 48]) mac_ok = 1'b1;
  end

  logic [127:0] v6_dst;
  logic [31:0]  v4_dst;
  always_comb begin
    v4_dst = {hdr[30], hdr[31], hdr[32], hdr[33]};
    for (int i = 0; i < 16; i++) v6_dst[127-8*i -: 8] = hdr[38+i];
  end

  // Luật UDP chung (hàng 8, 8b, 9, 9b, L-1, L-5)
  task automatic udp_rules(input logic to_ip, input int udp_off, input int test_off,
                           output cat_e cat, output logic linux, output logic bcast);
    logic [15:0] dport, magic;
    logic [3:0]  hver;
    dport = u16(udp_off + 2);
    magic = u16(test_off);
    hver  = hdr[test_off + 2][7:4];
    linux = 1'b0;
    bcast = 1'b0;
    if (!to_ip) begin
      cat = CAT_OTHER;  linux = masked(MB_OTHER);
    end else if (s1_len < BIW'(udp_off + 4) || dport != cfg_test_port) begin
      cat = CAT_WRONG_PORT;  linux = masked(MB_WRONG_PORT);
    end else if (s1_len < BIW'(test_off + 4) || magic != TEST_MAGIC || hver != TEST_HDR_VER) begin
      cat = CAT_BAD_MAGIC;  linux = masked(MB_BAD_MAGIC);
    end else begin
      cat = CAT_TEST;  bcast = (dst_mac == MAC_BCAST);
    end
  endtask

  always_comb begin
    logic [7:0]  b14, proto, nh;
    logic [13:0] flags_off;   // MF + offset
    b14       = hdr[14];
    proto     = hdr[23];
    flags_off = {hdr[20][5:0], hdr[21]};
    nh        = hdr[20];
    c_linux   = 1'b0;
    c_bcast   = 1'b0;
    if (s1_user) begin
      c_cat = CAT_RX_ERR;                                         // 1
    end else if (s1_len < BIW'(ETH_HDR_LEN)) begin
      c_cat = CAT_OTHER;  c_linux = masked(MB_OTHER);
    end else if (etype == ETYPE_PAUSE) begin
      c_cat = CAT_PAUSE;                                          // 2 (L-7)
    end else if (!mac_ok) begin
      c_cat = CAT_MAC_MISMATCH;  c_linux = masked(MB_MAC_MISMATCH); // 3
    end else if (etype == ETYPE_ARP) begin
      c_cat = CAT_CTRL;  c_linux = 1'b1;                          // 4
    end else if (etype == ETYPE_IPV4 && s1_len >= BIW'(34) && b14[7:4] == 4'd4) begin
      if (proto == 8'd1) begin
        c_cat = CAT_CTRL;  c_linux = 1'b1;                        // 5
      end else if (flags_off[13] || flags_off[12:0] != 13'd0) begin
        c_cat = CAT_FRAG;  c_linux = masked(MB_FRAG);             // 6
      end else if (b14[3:0] != 4'd5) begin
        c_cat = CAT_IP_OPT;  c_linux = masked(MB_IP_OPT);         // 7
      end else if (proto == 8'd17) begin
        udp_rules(!cfg_ip_ver && v4_dst == cfg_ipv4, V4_UDP_OFF, V4_TEST_OFF, c_cat, c_linux, c_bcast);
      end else begin
        c_cat = CAT_OTHER;  c_linux = masked(MB_OTHER);
      end
    end else if (etype == ETYPE_IPV6 && s1_len >= BIW'(54) && b14[7:4] == 4'd6) begin
      if (nh == 8'd58) begin
        c_cat = CAT_CTRL;  c_linux = 1'b1;
      end else if (nh == 8'd44) begin
        c_cat = CAT_FRAG;  c_linux = masked(MB_FRAG);
      end else if (is_v6_ext(nh)) begin
        c_cat = CAT_IP_OPT;  c_linux = masked(MB_IP_OPT);
      end else if (nh == 8'd17) begin
        udp_rules(cfg_ip_ver && v6_dst == cfg_ipv6, V6_UDP_OFF, V6_TEST_OFF, c_cat, c_linux, c_bcast);
      end else begin
        c_cat = CAT_OTHER;  c_linux = masked(MB_OTHER);
      end
    end else begin
      c_cat = CAT_OTHER;  c_linux = masked(MB_OTHER);             // 10, L-4
    end
  end

  // Trường test header cho checker (parse_test của mô hình: EtherType ≠ IPv4 thì coi là v6)
  logic [16:0] ip_total;
  logic [8:0]  info_w;     // learning + trial_id
  logic [31:0] f_seq;
  logic [63:0] f_ts;
  logic        f_len_ok;
  always_comb begin
    int toff, poff;
    toff     = is_v4_frame ? V4_TEST_OFF : V6_TEST_OFF;
    poff     = is_v4_frame ? V4_PAYLOAD_OFF : V6_PAYLOAD_OFF;
    ip_total = is_v4_frame ? {1'b0, u16(16)} : {1'b0, u16(18)} + 17'd40;
    info_w   = {hdr[toff+2][0], hdr[toff+3]};
    f_seq    = hdr_seq;
    f_ts     = {hdr[toff+8], hdr[toff+9], hdr[toff+10], hdr[toff+11],
                hdr[toff+12], hdr[toff+13], hdr[toff+14], hdr[toff+15]};
    // C-10: độ dài khung = IP total + 14, và payload không âm
    f_len_ok = ({1'b0, s1_len} == ip_total + 17'd14) && (ip_total >= 17'(poff - ETH_HDR_LEN));
  end

  // ---------------------------------------------------------------- s2
  always_ff @(posedge clk) begin
    if (rst) begin
      s2_valid  <= 1'b0;
      rec_valid <= 1'b0;
    end else begin
      s2_valid  <= s1_valid;
      rec_valid <= s1_valid && s1_last;
    end
    s2_data <= s1_data;
    s2_keep <= s1_keep;
    s2_last <= s1_last;
    if (s1_valid && s1_last) begin
      rec_cat        <= c_cat;
      rec_linux      <= c_linux;
      rec_bcast      <= c_bcast;
      rec_trial_id   <= info_w[7:0];
      rec_learning   <= info_w[8];
      rec_seq        <= f_seq;
      rec_tx_ts      <= f_ts;
      rec_len        <= s1_len;
      rec_len_ok     <= f_len_ok;
      rec_payload_ok <= !pl_bad;
      rec_rx_tb      <= fr_tb;
    end
  end

endmodule
