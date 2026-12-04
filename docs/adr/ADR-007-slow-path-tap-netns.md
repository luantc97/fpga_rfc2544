# ADR-007 — Slow path qua TAP và network namespace

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án; giữ từ dự án cũ) · Hợp đồng bị ảnh hưởng: không có

## Quyết định
Classifier đưa gói điều khiển (ARP, ICMP, ICMPv6/NDP) và các loại được chọn lên FIFO → daemon → TAP trong netns riêng mỗi
cổng (`tp1`, `tp2`). Kernel tự làm ARP/NDP/ping. Daemon dùng netlink (`vishvananda/netlink`, `netns`) để cấu hình,
resolve, theo dõi neighbor. TX slow path chen vào được cả lúc đang đo.

## Hệ quả
Máy đo hoạt động như host thật trên mạng; chẩn đoán bằng công cụ chuẩn (`ip netns exec tp1 ...`).
