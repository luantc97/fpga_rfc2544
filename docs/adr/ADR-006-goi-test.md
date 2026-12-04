# ADR-006 — Gói test, payload xorshift, checksum hai pha

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án; giữ từ dự án cũ) · Hợp đồng bị ảnh hưởng: C1

## Quyết định
Gói UDP/IPv4 hoặc UDP/IPv6 với test header 16 B (magic, info, seq, tx_ts), payload xorshift64 xác định từ seq, UDP
checksum tính hai pha (từng phần không gồm `tx_ts`, cộng `tx_ts` lúc phát). Chi tiết `03`.

## Hệ quả
Bên nhận kiểm payload không cần trạng thái; timestamp phản ánh đúng lúc gói vào MAC. Vector chuẩn V4-64-A, V6-64-A giữ
nguyên (đã kiểm lại 04/12/2026), thêm dạng `DW` = 32.
