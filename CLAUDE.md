# CLAUDE.md — Quy tắc cho mọi agent làm việc trong repo này

## 1. Đọc trước khi làm

1. `docs/00_GOALS.md` (ý định của chủ dự án), rồi `docs/07_PLAN.md` để biết phần việc của mình.
2. Các tài liệu hợp đồng liên quan tới phần việc (`docs/07_PLAN.md` §2 liệt kê).
3. `docs/09_OPEN_QUESTIONS.md` và các ADR liên quan.

## 2. Hợp đồng giao diện

Có năm hợp đồng (C1–C5, `docs/07_PLAN.md` §2). Mỗi agent **chỉ dùng** hợp đồng, không đọc mã nội bộ của agent khác để
suy ra giao diện.

- Phát hiện hợp đồng sai, thiếu hay mâu thuẫn: **không tự sửa**. Ghi một mục `Q-xx` (câu hỏi) hoặc `R-xx` (rủi ro)
  vào `docs/09_OPEN_QUESTIONS.md`, báo agent quản lý, làm tiếp theo phương án đề xuất nếu không bị chặn.
- Thay đổi hợp đồng = một ADR mới, ghi rõ ai bị ảnh hưởng, và **chủ dự án duyệt** trước khi áp dụng.
- Mỗi hợp đồng có số phiên bản. Bản dịch máy đọc được (YAML thanh ghi, JSON Schema, OpenAPI, vector) phải khớp tài liệu;
  CI kiểm tra điều này.

## 3. Bố cục repo (đích, tạo dần theo kế hoạch)

```
docs/                 tài liệu, ADR
regs/                 tp_regs.yaml (nguồn duy nhất) + bộ sinh
model/                mô hình tham chiếu Python (chuẩn bit-exact)
vectors/              vector sinh từ mô hình (DW = 8 và DW = 32)
schema/               JSON Schema (cấu hình, kết quả), OpenAPI
hw/rtl/core/          lõi chung, tham số theo độ rộng
hw/rtl/mac_pg292/     adapter MAC bản 10G
hw/rtl/mac_pg211/     adapter MAC bản 40G
hw/tb/                testbench, cosim
hw/boards/<board>/    phần riêng từng board (BD, XDC, bring-up) — chưa viết ở Phase 0
sw/                   Go: tputd, tputctl, các gói internal
web/                  giao diện web (tài nguyên tĩnh, nhúng vào tputd)
config/               cấu hình mẫu
tools/                script phụ (vẽ biểu đồ, kiểm kết quả)
```

## 4. Tự kiểm tra

- Mỗi agent tự viết và chạy test cho phần của mình; không giao phần chưa xanh.
- Mọi thứ kiểm được không cần board đều phải có test tự động.
- Báo cáo thẳng thắn: cái gì đã chạy thật, cái gì chỉ phân tích, cái gì chờ board.

## 5. Quy ước

- Tài liệu, chú thích người đọc, báo cáo: tiếng Việt có dấu. Tên định danh trong mã: tiếng Anh.
- Đơn vị nằm trong tên trường (`_pct`, `_mbps`, `_ns`, `_s`, `_pkts`, `_tick`, `_hz`).
- Không thêm thư viện ngoài (Go, Python, JS) khi chưa được ghi trong ADR.
- Không giả định tốc độ cổng, tần số clock hay độ rộng bus: đọc từ tham số build hoặc thanh ghi.
- Không đoán thông tin board (chân, clock, preset PS): hỏi qua `Q-xx`.
