# ADR-004 — Timebase trên clock cố định; mọi tham số tốc độ đọc từ thanh ghi

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án) · Hợp đồng bị ảnh hưởng: C2

## Bối cảnh
Clock cổng đổi theo mode (10G, 1G) và theo bản (40G). Dự án cũ giả định 10G ở nhiều chỗ.

## Quyết định
- Timebase và trial engine chạy trên `tb_clk` cố định, không đổi khi đổi mode.
- Mỗi cổng báo `LINE_RATE_MBPS`, `PORT_CLK_HZ` (danh định) và `TX/RX_CLK_MEAS_HZ` (đo được). Phần mềm tính `inc`, `N_max`,
  khoảng gói, tốc độ thực từ các giá trị này. Đơn vị tốc độ trong cấu hình là % line rate của cổng.

## Hệ quả
Độ dài trial, latency, histogram không đổi đơn vị khi đổi mode. Hiệu chuẩn latency lưu theo mode.
