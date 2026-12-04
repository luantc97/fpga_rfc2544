# 00 — Mục tiêu, phạm vi và các quyết định đã chốt

> Nguồn: trao đổi giữa chủ dự án và Claude trong dự án FPGA_RFC2544, 04/12/2026.
> File này ghi **ý định** của chủ dự án. Mọi thay đổi so với các quyết định dưới đây phải đi qua ADR và được chủ dự án duyệt.
> Tài liệu của dự án cũ (bản 10G, nhiều tài liệu chồng chéo) chỉ dùng để **tham khảo**; repo này làm lại từ đầu.

## 1. Mục tiêu

Xây dựng **máy đo RFC 2544** trên FPGA Zynq UltraScale+ của Xilinx/AMD. Máy có hai cổng đo; lưu lượng đi từ cổng này,
qua thiết bị cần đo (DUT), về cổng kia, theo một chiều hoặc cả hai chiều:

```
   ┌──────────────── máy đo ────────────────┐
   │  p1 ──────────────┐                    │
   │                  DUT                   │
   │  p2 ──────────────┘                    │
   │  eth0 (1G) ── web / API     console    │
   └────────────────────────────────────────┘
```

Máy trả lời câu hỏi: *với mỗi kích thước khung, DUT chuyển được tối đa bao nhiêu lưu lượng mà tỉ lệ mất gói vẫn trong
ngưỡng; ở mức đó độ trễ, jitter, mất, trùng, đảo gói ra sao* — và chạy đầy đủ các bài đo RFC 2544.

Giá trị cốt lõi (giữ từ dự án cũ):
- **Đo chính xác ở line rate thật**: phát 100 % line rate ở mọi kích thước hợp lệ, máy đo không tự gây khoảng trống.
- **Đếm từng gói, không lấy mẫu**: mọi gói có số thứ tự và dấu thời gian; đo trễ của mọi gói.
- **Kết luận minh bạch**: lưu số đếm thô của mọi lần thử; từ số thô luôn tính lại được kết luận.
- **Hai chiều độc lập**: tải đối xứng, nhưng mỗi chiều chấm và kết luận riêng.
- **Hoạt động như một host thật**: trả lời ARP/NDP/ping, tự tìm MAC next-hop nhờ kernel Linux.

## 2. Hai sản phẩm, một lõi

| Mục | Bản 10G | Bản 40G |
|---|---|---|
| Chip | xczu6eg | xczu19eg |
| Cổng đo | 2 × SFP+, 10 Gb/s, có **mode 1 Gb/s** | 2 × QSFP, mỗi cổng **1 × 40 Gb/s** |
| IP Ethernet | 1G/10G/25G Switching Ethernet Subsystem (PG292) | 40G/50G Ethernet Subsystem (PG211), mode 40G |
| Độ rộng datapath | 64 bit (8 byte/beat) | 256 bit (32 byte/beat) |
| Cổng quản trị | console + `eth0` 1G (Ethernet của PS) | như bản 10G |

- Lõi đo (phát, nhận, đếm, timebase, trial) là **một bộ mã RTL** tham số theo độ rộng datapath; phần riêng của từng IP
  Ethernet nằm trong một lớp adapter MAC sau giao diện chung (ADR-001, ADR-002, ADR-003).
- Không chỗ nào được giả định 10G: tốc độ dây và tần số clock cổng đọc từ thanh ghi (ADR-004).
- Thứ tự làm: **lõi chung trên bản 10G tới nghiệm thu trước, sau đó bản 40G** (`07_PLAN.md`).

## 3. Phạm vi phiên bản đầu (v1)

Trong phạm vi:
- **Đầy đủ RFC 2544**: throughput (§26.1), latency (§26.2), frame loss (§26.3), back-to-back (§26.4),
  system recovery (§26.5), reset (§26.6), lưu lượng chùm (§21), trộn broadcast (§11.1).
- **IPv4 và IPv6** ngay từ đầu (mỗi bài đo chạy một phiên bản IP).
- **Mode 1G** của bản 10G.
- **Giao diện web** là client của REST API + WebSocket; daemon nghe trên `eth0`. Có yêu cầu bảo mật tối thiểu
  (`06_RESULT_API.md` §7, ADR-010, **chờ chủ dự án duyệt**).
- CLI `tputctl`, kết quả JSON/CSV, biểu đồ.

Ngoài phạm vi v1 (thiết kế không được chặn đường):
- Đa luồng / nhiều mạng đích (RFC 2544 §12), VLAN, QinQ, MPLS.
- Kiểm tra UDP checksum phía nhận.
- 40G chia 4 × 10G trên QSFP; 25G/50G.
- Quản lý nhiều máy đo từ một giao diện.

## 4. Quyết định đã chốt

| # | Quyết định |
|---|---|
| D-01 | Hai sản phẩm như §2. Bản 40G: **1 × 40G mỗi cổng QSFP** |
| D-02 | Giữ từ dự án cũ làm lõi chung: định dạng gói, payload xorshift, checksum hai pha, vector chuẩn; classifier và checker (bitmap seq, dup/late, latency, jitter, histogram, công thức chấm); shaper credit theo byte L1, timebase, trial engine, `PKT_LIMIT`, trial hai pha, chùm, broadcast; toàn bộ thuật toán RFC 2544; kết quả JSON/CSV, REST/WebSocket, CLI; bản đồ thanh ghi một nguồn YAML; mô hình Python làm chuẩn bit-exact; slow path qua TAP/netns |
| D-03 | Bỏ khỏi spec: nhật ký công việc (ISSUES), ghi chú license, công cụ theo máy cụ thể, tài liệu board cụ thể (để trong thư mục riêng từng board, viết sau). Bài học kỹ thuật thật từ tài liệu cũ được đưa vào spec mới |
| D-04 | Mới so với dự án cũ: datapath tham số theo độ rộng (64 và 256 bit); lớp MAC tách sau giao diện chung; tốc độ dây và clock cổng đọc từ thanh ghi; web trong v1 |
| D-05 | IPv6, đầy đủ RFC 2544 (gồm reset, chùm, broadcast), web, mode 1G đều trong v1 |
| D-06 | Mode 1G/10G: phần mềm đặt mode **ở một nơi duy nhất**; mỗi cổng có thanh ghi "mode hiện tại"; chỉ đổi mode khi không có bài đo, kèm reset datapath; timebase chạy trên clock tham chiếu cố định. Tự nhận mode bằng EEPROM của module SFP (I2C), nếu không đọc được thì thử 10G rồi 1G; người dùng ghi đè được (ADR-005) |
| D-07 | Board có nối I2C / MOD_ABS của SFP hay không: **câu hỏi mở**, kiểm tra sau, không chặn việc làm tài liệu và RTL |
| D-08 | Cách làm: nhiều agent làm song song từng thành phần theo **hợp đồng giao diện** đã thống nhất; mỗi agent tự làm, tự test phần mình; một agent quản lý giữ kế hoạch, tiến độ, và chạy kiểm thử đầu-cuối sau mỗi mốc (ADR-012) |
| D-09 | Thay đổi hợp đồng giao diện phải qua ADR và chủ dự án duyệt |
| D-10 | Tài liệu chốt trước, rồi mới viết mã |

## 5. Vai trò của chủ dự án

- Duyệt tài liệu, ADR, thay đổi hợp đồng; trả lời câu hỏi mở.
- Chạy những việc cần máy có license Vivado và cần board thật (build bitstream, chạy script trên board, nối cáp/DUT),
  rồi gửi log lại. Các agent chỉ kiểm được bằng mô phỏng và mô hình.
- Chủ dự án không chuyên phần cứng: câu hỏi về phần cứng phải ngắn, cụ thể, giải thích bằng lời thường, và nói rõ cách
  tìm câu trả lời (ví dụ "xem sơ đồ mạch chỗ chân số 4 của khe SFP").
