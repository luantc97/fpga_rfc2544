# ADR-003 — Lớp adapter MAC sau giao diện chung C3

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án) · Hợp đồng bị ảnh hưởng: C3 (tạo mới)

## Bối cảnh
PG292 và PG211 có tín hiệu điều khiển, kiểu báo lỗi, clock và cách cấu hình khác nhau.

## Quyết định
Lõi chỉ thấy giao diện C3 (`02` §8). Mỗi IP có một adapter RTL (`tp_mac_pg292`, `tp_mac_pg211`) và một driver phần mềm
(`macdrv/pg292`, `macdrv/pg211`). Có `tp_mac_model` cho mô phỏng.

## Hệ quả
Đổi IP (ví dụ sang IP 10G/25G khác, hay 4 × 10G) chỉ cần adapter và driver mới.
