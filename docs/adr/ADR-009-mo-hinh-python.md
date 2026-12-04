# ADR-009 — Mô hình Python là chuẩn bit-exact

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án; giữ từ dự án cũ) · Hợp đồng bị ảnh hưởng: C1

## Quyết định
`model/` (Python) mô tả chính xác gói, classifier, checker, shaper, chèn lỗi. RTL so bit-exact với vector của mô hình;
phần mềm dùng mô hình để kiểm `BuildFrame` và công thức chấm. Mô hình làm đầu tiên (M1) và phải tái tạo vector chuẩn
trước khi sinh vector khác.

## Hệ quả
Mọi tranh chấp "RTL hay phần mềm đúng" được phân xử bằng mô hình; nếu mô hình sai so với tài liệu thì sửa mô hình qua
A1, nếu tài liệu sai thì ADR.
