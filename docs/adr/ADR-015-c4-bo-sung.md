# ADR-015 — Bổ sung hợp đồng C4 lên v1.1 (những gì cài đặt A7 cần mà `06` §4–5 chưa ghi)

Trạng thái: ACCEPTED (04/12/2026, chủ dự án duyệt, Q-48) · Ngày: 2026-12-04 · Hợp đồng bị ảnh hưởng: C4 (v1.0 → v1.1) · Agent bị ảnh hưởng: A7 (chủ), A8
(web), A5 (nối daemon), A0 (E2E)

## Bối cảnh

Khi cài đặt REST API + WebSocket (A7), một số yêu cầu của `06` §7 (SEC-01, SEC-03, SEC-06, SEC-07) và của CLI `06` §6.1
cần endpoint hay mã lỗi mà bảng `06` §4 chưa liệt kê. Mọi bổ sung đều **thêm**, không đổi hay bỏ thứ đã có, nên client
viết theo v1.0 vẫn chạy. Đã cài đặt và test trên nhánh A7 theo phương án đề xuất (CLAUDE.md §2: làm tiếp theo phương án đề
xuất trong khi chờ duyệt); `schema/openapi.yaml` ghi các mục này với chú thích "bổ sung (Q-48)".

## Quyết định

1. **Mã lỗi thêm** (ngoài 7 mã của `06` §4):
   `bad_request` (400, thân yêu cầu sai không phải cấu hình bài đo), `conflict` (409, trùng tên cấu hình; xóa/hạ quyền
   admin cuối), `too_large` (413, file > 256 KB, thân JSON > 1 MB), `locked` (429 + `Retry-After`, SEC-06),
   `password_change_required` (403, SEC-03), `read_only` (403, sửa/xóa mẫu có sẵn), `internal` (500).
2. **Endpoint thêm**:
   - `GET /auth/me` — người đang gọi, vai trò, có phải đổi mật khẩu không (web cần sau khi tải lại trang).
   - `DELETE /users/{name}` — CLI `user rm` của `06` §6.1 cần; bảng §4 chỉ có GET/PUT.
   - `GET/POST /tokens`, `DELETE /tokens/{id}` — tạo/thu hồi token API cho CLI từ xa (SEC-07 có yêu cầu, §4 chưa có).
   - `GET/PUT /system/tls` — xem chứng chỉ, tải chứng chỉ riêng lên, sinh lại tự ký (SEC-01 "cho phép tải chứng chỉ
     riêng lên").
3. **Làm rõ hành vi**:
   - `GET /tests/current`, `GET /tests/current/{file}`, `DELETE /tests/current`: `current` là id của bài đang chạy.
   - `DELETE /tests/{id}`: đang chạy → 202 `{"id","action":"aborting"}`; đã xong → 204.
   - `GET /configs?q=` lọc theo tên; `GET /configs/{id}` trả header `X-Config-Builtin`.
   - `POST /configs/upload?filename=` khi gửi JSON thô (để đặt tên cho cấu hình trần không có `name`).
   - Đường dẫn trường trong `fields` là JSON Pointer (`/config/rate/start`).
   - `GET /status` thêm `last_event_seq` (mở WebSocket với `since` này để không lỡ sự kiện), `uptime_s`, `debug`.
   - WebSocket: `GET /ws?since=n` gửi bù các sự kiện seq > n; nếu đã rơi khỏi vòng đệm thì bản tin đầu là
     `{"seq":0,"type":"resync"}`; `GET /events` trả `{events, last_seq, truncated}`.
   - Mật khẩu tối thiểu 8 ký tự; mật khẩu do admin đặt cho người khác luôn phải đổi ở lần đăng nhập đầu.
4. **CLI thêm** (client của các mục trên): `config edit`, `user role`, `user list`, `token list|create|rm`,
   `system network|tls`, tùy chọn `--fingerprint`/`--cacert`/`--insecure` cho chứng chỉ tự ký.

## Hệ quả

- `06` §4 thêm các dòng trên; C4 lên **v1.1**. `schema/openapi.yaml` đã có sẵn.
- A8 (web) dùng được `/auth/me`, `last_event_seq`, `resync`, mã `password_change_required`.
- Không đổi C5, C6.

## Phương án đã cân nhắc

- Không thêm endpoint token/TLS, cấu hình bằng file trên thiết bị: trái SEC-07 ("tạo/thu hồi bởi admin") và SEC-01.
- Dùng chung `invalid_config` cho mọi lỗi 400 và `busy` cho mọi 409: client không phân biệt được trùng tên với đang bận.
