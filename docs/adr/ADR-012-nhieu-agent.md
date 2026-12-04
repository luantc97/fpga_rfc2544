# ADR-012 — Nhiều agent làm song song theo hợp đồng

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án) · Hợp đồng bị ảnh hưởng: tất cả (quy trình)

## Quyết định
Các agent A1…A8 làm song song từng thành phần, mỗi agent tự test phần mình; agent quản lý A0 giữ kế hoạch và chạy E2E
sau mỗi mốc (`07`). Ranh giới giữa các agent là sáu hợp đồng C1…C6. Thay đổi hợp đồng: ADR → chủ dự án duyệt → A0 thông
báo → tăng phiên bản.

## Hệ quả
Hợp đồng phải được chốt (Phase 0) và có bản máy đọc được (M1) trước khi làm song song (M2). Agent không được đọc mã nội
bộ của agent khác để suy ra giao diện.
