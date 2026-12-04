# ADR — Quyết định kiến trúc

Mỗi ADR một file `ADR-NNN-ten-ngan.md`, theo mẫu dưới. Trạng thái: **PROPOSED** (đề xuất), **ACCEPTED** (chủ dự án đã
duyệt), **SUPERSEDED by ADR-xxx**, **REJECTED**. ADR đổi hợp đồng giao diện phải ghi rõ hợp đồng, phiên bản mới và các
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
| 002 | Datapath tham số theo độ rộng, một khung mỗi beat | PROPOSED |
| 003 | Lớp adapter MAC sau giao diện chung C3 | ACCEPTED (04/12/2026, trong thảo luận) |
| 004 | Timebase trên clock cố định; mọi tham số tốc độ đọc từ thanh ghi | ACCEPTED (04/12/2026, trong thảo luận) |
| 005 | Mode 1G/10G: một nơi trong phần mềm, tự nhận và ghi đè | ACCEPTED (04/12/2026, trong thảo luận) |
| 006 | Gói test, payload xorshift, checksum hai pha (giữ từ dự án cũ) | ACCEPTED (04/12/2026, trong thảo luận) |
| 007 | Slow path qua TAP và network namespace | ACCEPTED (04/12/2026, trong thảo luận) |
| 008 | Bản đồ thanh ghi một nguồn YAML | ACCEPTED (04/12/2026, trong thảo luận) |
| 009 | Mô hình Python là chuẩn bit-exact | ACCEPTED (04/12/2026, trong thảo luận) |
| 010 | Web trong v1 và bảo mật tối thiểu | PROPOSED (Q-08) |
| 011 | Go cho daemon/CLI, JS thuần cho web | PROPOSED (Q-12) |
| 012 | Nhiều agent làm song song theo hợp đồng | ACCEPTED (04/12/2026, trong thảo luận) |
| 013 | Seq 32 bit với số học serial, chịu quay vòng | PROPOSED |
