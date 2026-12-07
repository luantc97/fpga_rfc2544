# A8 — Giao diện web

Hợp đồng dùng: C4 v1.1 (`docs/06_RESULT_API.md` §4–5, `schema/openapi.yaml`, ADR-015) và C5 (`schema/*.schema.json`).
Màn hình theo `06` §6.2. Web chỉ là client của REST + WebSocket: không có đường điều khiển riêng, không tự tính lại kết
luận (mọi số kết luận lấy từ `result.json`).

## Cấu trúc

| File | Nội dung |
|---|---|
| `index.html`, `css/app.css`, `favicon.svg` | Trang duy nhất; giao diện sáng/tối theo hệ điều hành; in được (báo cáo) |
| `js/main.js` | Khởi động, đăng nhập, khung trang, định tuyến `#/…`, hộp thoại người vận hành |
| `js/api.js` | `fetch` tới `/api/v1`, luôn gửi `X-Requested-With` (SEC-05), lỗi C4 → `ApiError` |
| `js/events.js` | WebSocket `/api/v1/ws?since=` tự nối lại, bỏ sự kiện trùng, xử lý `resync` |
| `js/configmodel.js` | Mặc định `05` §1, chuyển form ↔ JSON, JSON Pointer → ô nhập |
| `js/charts.js` | Biểu đồ SVG tự vẽ (4 biểu đồ `06` §3.3), không thư viện |
| `js/fmt.js` | Định dạng số/thời gian kiểu Việt Nam, nhãn tiếng Việt |
| `js/views/*.js` | Tổng quan, Cổng, Tạo bài đo, Cấu hình đã lưu, Đang chạy, Kết quả, Chi tiết, Báo cáo RFC 2544, Bảo trì |
| `tests/unit/` | Test đơn vị (`node --test`, không thư viện ngoài) |
| `tests/e2e/` | Test trình duyệt (Playwright) với `tput-apimock` |

Không CDN, không font ngoài, không thư viện JS (ADR-011). CSP của tputd (`default-src 'self'`) cấm script và style nội
tuyến nên mã không dùng `style="…"`/`onclick="…"`; màu động đặt bằng lớp CSS hoặc CSSOM.

## Chạy thử

```
cd sw && go run ./cmd/tput-apimock -plain -listen 127.0.0.1:8080 -admin-password adminadmin -webdir ../web
# mở http://127.0.0.1:8080, đăng nhập admin / adminadmin, đặt mật khẩu mới
```

`-webdir` phục vụ thẳng thư mục `web/` (sửa file rồi tải lại trang). Bản giả chạy một kịch bản cố định cho mọi bài đo,
có bước chờ người vận hành; kết quả giả không có số liệu đo.

## Đóng gói vào tputd

```
cd sw && go generate ./internal/webui && go build ./cmd/...
```

`go generate` chép `web/` (trừ `tests/` và file ẩn) vào `sw/internal/webui/dist`, được nhúng bằng `go:embed` (Q-50).

## Test

```
node --test web/tests/unit/*.test.mjs                     # 14 test, không cần gì thêm
node web/tests/e2e/run.mjs                                # cần Go + Playwright/Chromium
SHOTS=/tmp/shots node web/tests/e2e/run.mjs               # lưu ảnh chụp từng màn hình
APIMOCK=/đường/dẫn/tput-apimock node web/tests/e2e/run.mjs   # dùng binary dựng sẵn
SERVER=tputd node web/tests/e2e/run.mjs                   # chạy với tputd -sim (engine thật, phần cứng mô phỏng)
```

Test trình duyệt (mỗi test một server mới): đăng nhập + bắt đổi mật khẩu; cổng (đổi mode 1G/tự nhận, resolve/apply,
ping, neighbor, lỗi địa chỉ); tạo bài đo (lỗi gắn đúng ô, estimate, form theo mode, lưu/lưu thành bản mới, trùng tên);
cấu hình đã lưu (tìm, tải về, tải lên trùng tên → đổi tên/ghi đè, file lỗi có đường dẫn trường, file không phải JSON,
kéo thả, nhân bản, đổi tên, xóa); bài reset với hộp thoại người vận hành (cả sau khi tải lại trang và ở trang khác);
dừng bài đo, báo bận; mất WebSocket → nối lại với `since` và lấy bù sự kiện; chi tiết kết quả + báo cáo cho cả 9
`schema/examples/result.*.json`; quyền xem; bảo trì; bề rộng điện thoại (iPhone 13, không tràn ngang ở mọi màn hình).
Mọi test đồng thời bắt lỗi JS, vi phạm CSP và yêu cầu ra ngoài host.

Cả bộ test chạy được với `tput-apimock` lẫn `tputd -sim` (Q-56); vài bước chỉ đúng với một bên (bản giả luôn chờ
người vận hành; với tputd -sim, ép p1 sang 1G làm link down vì đầu kia mô phỏng vẫn 10G) được ghi rõ trong test.

Chưa kiểm: HTTPS thật với chứng chỉ tự ký trên trình duyệt, board thật.

## Câu hỏi mở

Q-54 (dữ liệu sự kiện chưa có trong C4), Q-55 (Playwright chỉ để test), Q-56 (chạy với `tputd -sim` ở E2E-2b) —
`docs/09_OPEN_QUESTIONS.md` §11.
