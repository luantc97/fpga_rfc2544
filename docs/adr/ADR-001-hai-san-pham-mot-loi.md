# ADR-001 — Hai sản phẩm, một lõi chung

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án) · Hợp đồng bị ảnh hưởng: không có

## Bối cảnh
Cần một máy đo 10G (xczu6eg, 2 × SFP+, có 1G) và một máy đo 40G (xczu19eg, 2 × QSFP). Viết hai bộ mã riêng sẽ gấp đôi
công kiểm thử và dễ lệch nhau.

## Quyết định
Một lõi đo chung (phát, nhận, đếm, timebase, trial, thanh ghi) và một phần mềm chung. Khác biệt nằm ở: tham số `DW`,
adapter MAC, driver IP trong phần mềm (`macdrv`), và thư mục board. Bản 40G dùng 1 × 40G mỗi cổng QSFP. Làm bản 10G tới
nghiệm thu trước, rồi bản 40G.

## Hệ quả
Mọi mô phỏng lõi chạy ở cả hai `DW`. Thanh ghi `VARIANT`, `CAPS.DW` cho phần mềm biết đang chạy bản nào.

## Phương án đã cân nhắc
Hai dự án riêng: bỏ vì trùng lặp. 4 × 10G trên QSFP: để sau v1 (FUT-002).
