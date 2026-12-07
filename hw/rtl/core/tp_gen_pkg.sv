// tp_gen_pkg — hằng và hàm dùng chung cho đường TX (A2).
// Gói test theo hợp đồng C1 v1.0 (docs/03_PACKET_FORMAT.md); hàm thuần, tổng hợp được.

package tp_gen_pkg;

  // Offset trong khung AXIS (03 §1, §2).
  localparam int V4_PAYLOAD_OFF = 58;
  localparam int V6_PAYLOAD_OFF = 78;
  localparam int HDR_MAX        = 78;     // header dài nhất (IPv6) = offset payload
  localparam int L1_OVERHEAD    = 38;     // 14 + 4 FCS + 8 preamble + 12 IFG
  localparam logic [15:0] MAGIC = 16'h5450;
  localparam logic [3:0]  HDR_VER = 4'd1;

  // Fixed-point credit shaper: UQ8.32 cho inc, credit tính bằng byte × 2^32.
  localparam int FRAC_BITS = 32;
  localparam int CREDIT_W  = 48;          // đủ cho 2 × 1638 byte + inc 255,99

  // Một mục trong dòng khung kế hoạch (planner → builder → FIFO → emitter).
  // Mỗi "nhóm" là những gì mô hình sinh ra trong một lần `emit_one_seq` (docs/02 §3.3, T-3…T-10): có thể gồm
  // seq bị drop (không có khung), khung broadcast, gói test, bản dup hoặc cặp reorder. Thông tin đếm của nhóm gắn vào
  // mục đầu (`gstart`); nhóm không có khung nào (chỉ drop) là một mục `noframe`.
  typedef struct packed {
    logic        gstart;
    logic        noframe;
    logic [2:0]  gframes;   // số khung của nhóm (0…4)
    logic [1:0]  gseqs;     // số seq nhóm tiêu thụ (tính vào tx_pkts, PKT_LIMIT)
    logic [1:0]  gdrop;     // số seq bị drop trong nhóm
    logic        gdup;
    logic        greorder;
    logic        gcorrupt;
    logic [31:0] seq;
    logic        bcast;     // khung broadcast (MAC đích ff:…)
    logic        corrupt;   // lật bit 0 của byte payload đầu
  } gen_ent_t;

  // Mục đã có tổng checksum từng phần (sau builder).
  typedef struct packed {
    gen_ent_t    e;
    logic [15:0] partial;
  } gen_built_t;

  // xorshift64 (Marsaglia 13, 7, 17) — 03 §5.
  function automatic logic [63:0] xs_step(input logic [63:0] x);
    logic [63:0] y;
    y = x ^ (x << 13);
    y = y ^ (y >> 7);
    y = y ^ (y << 17);
    xs_step = y;
  endfunction

  function automatic logic [63:0] xs_state0(input logic [31:0] seq);
    xs_state0 = {seq, ~seq};
  endfunction

  // Gập tổng bù một về 16 bit (đủ cho tổng ≤ 32 bit).
  function automatic logic [15:0] fold16(input logic [31:0] a);
    logic [16:0] s;
    s = {1'b0, a[15:0]} + {1'b0, a[31:16]};
    s = {1'b0, s[15:0]} + {16'd0, s[16]};
    fold16 = s[15:0];
  endfunction

endpackage
