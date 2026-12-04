# PROGRESS — A7 (API + CLI)

Cập nhật: 2026-12-04.

## Đã xong (chạy thật, test tự động xanh)

- REST API mọi endpoint `06` §4 + bổ sung ADR-015 (chờ duyệt, Q-17); WebSocket `06` §5 có lấy bù theo `seq`.
- Đăng nhập, 3 vai trò, HTTPS tự ký, cookie an toàn, CSRF, khóa đăng nhập, token, socket Unix chỉ root, kiểm toán,
  `/debug` chỉ khi `--debug`: SEC-01…11 mỗi mục có test (bảng trong `README.md`).
- Kho cấu hình đã lưu: lưu, liệt kê, tìm, sửa, đổi tên, xóa, tải về, tải lên (multipart hoặc JSON thô, file đầy đủ
  hoặc cấu hình trần), `on_conflict`, giới hạn 256 KB, `schema_version` mới hơn bị từ chối, trả mọi lỗi kèm đường dẫn,
  cảnh báo khi file từ bản khác, 7 mẫu chỉ đọc, chạy bằng `config_id`. Tải về → tải lên (cùng máy và máy khác) cho
  ra file giống từng byte.
- `tputctl`: mọi lệnh `06` §6.1 (+ `config edit`, `user role`, `token`, `system`), `--output json`, `test run --follow`
  có nối lại WebSocket; build tĩnh arm64, chạy được trên Windows/macOS (từ PC).
- `schema/openapi.yaml` (OpenAPI 3.1) khớp route server (test hai chiều).
- Go 1.22 (bản trong go.mod) và Go 1.24: test xanh; `go test -race` xanh.

## Chỉ kiểm bằng backend giả

- Mọi thao tác thật của engine (A6) và cổng/slow path (A5) đi qua `apitest`; nối thật là việc của daemon (README §Nối
  vào daemon). Mẫu có sẵn chưa được kiểm bằng schema thật của A6 (Q-21).

## Chờ

- Q-17/ADR-015 (chủ dự án), Q-18…Q-22 (A0/A5/A6/A8).
- AC-18/AC-20/AC-25 phần "trên board": cần tputd thật và board (M4).
