# ADR — Quyết định kiến trúc

Mỗi ADR một file `ADR-NNN-ten-ngan.md`, theo mẫu dưới. Trạng thái: **PROPOSED** (đề xuất), **ACCEPTED** (chủ dự án đã
duyệt), **SUPERSEDED by ADR-xxx**, **REJECTED**. "Mặc định" nghĩa là chủ dự án đồng ý cả bộ tài liệu (04/12/2026) mà không duyệt riêng từng ADR; muốn đổi thì mở ADR mới như thường. ADR đổi hợp đồng giao diện phải ghi rõ hợp đồng, phiên bản mới và các
agent bị ảnh hưởng.

```
# ADR-NNN — Tiêu đề
Trạng thái: PROPOSED · Ngày: YYYY-MM-DD · Hợp đồng bị ảnh hưởng: (không có / C1…C6)
## Bối cảnh
## Quyết định
## Hệ quả
## Phương án đã cân nhắc
```

| ADR | Tiêu đề | Trạng thái |
|---|---|---|
| 001 | Hai sản phẩm, một lõi chung | ACCEPTED (04/12/2026, trong thảo luận) |
| 002 | Datapath tham số theo độ rộng, một khung mỗi beat | ACCEPTED (04/12/2026, mặc định) |
| 003 | Lớp adapter MAC sau giao diện chung C3 | ACCEPTED (04/12/2026, trong thảo luận) |
| 004 | Timebase trên clock cố định; mọi tham số tốc độ đọc từ thanh ghi | ACCEPTED (04/12/2026, trong thảo luận) |
| 005 | Mode 1G/10G: một nơi trong phần mềm, tự nhận và ghi đè | ACCEPTED (04/12/2026, trong thảo luận) |
| 006 | Gói test, payload xorshift, checksum hai pha (giữ từ dự án cũ) | ACCEPTED (04/12/2026, trong thảo luận) |
| 007 | Slow path qua TAP và network namespace | ACCEPTED (04/12/2026, trong thảo luận) |
| 008 | Bản đồ thanh ghi một nguồn YAML | ACCEPTED (04/12/2026, trong thảo luận) |
| 009 | Mô hình Python là chuẩn bit-exact | ACCEPTED (04/12/2026, trong thảo luận) |
| 010 | Web trong v1 và bảo mật tối thiểu | ACCEPTED (04/12/2026, mặc định, Q-08) |
| 011 | Go cho daemon/CLI, JS thuần cho web | ACCEPTED (04/12/2026, mặc định, Q-12) |
| 012 | Nhiều agent làm song song theo hợp đồng | ACCEPTED (04/12/2026, trong thảo luận) |
| 013 | Seq 32 bit với số học serial, chịu quay vòng | ACCEPTED (04/12/2026, mặc định) |
| 014 | Thư viện Python cho bộ sinh thanh ghi và đo độ phủ test (PyYAML, coverage) | ACCEPTED (04/12/2026) |
| 015 | Bổ sung hợp đồng C4 lên v1.1 (mã lỗi, /auth/me, /tokens, /system/tls, xóa tài khoản) | ACCEPTED (04/12/2026, Q-48) |
| 016 | Generator TX: lập kế hoạch chạy trước, checksum cuối tính ở chu kỳ SOP | ACCEPTED (17/12/2026) |
| 017 | Bit `PORT_STATUS.GEN_UNDERRUN`, C2 lên v1.1 | ACCEPTED (17/12/2026, Q-45) |
