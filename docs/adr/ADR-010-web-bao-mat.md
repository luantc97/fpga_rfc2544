# ADR-010 — Web trong v1 và bảo mật tối thiểu

Trạng thái: ACCEPTED (04/12/2026, chủ dự án đồng ý bộ tài liệu; ghi nhận mặc định, dễ xem lại) · Hợp đồng bị ảnh hưởng: C4

## Bối cảnh
Chủ dự án quyết định có web trong v1, daemon nghe trên `eth0`. Dự án cũ chỉ nghe `127.0.0.1` và dùng SSH tunnel.

## Quyết định
Web nhúng trong daemon, là client của REST + WebSocket. Bảo mật theo `06` §7: HTTPS tự ký (tải chứng chỉ riêng được),
đăng nhập tên/mật khẩu với 3 vai trò, bắt đổi mật khẩu mặc định, băm mật khẩu, cookie an toàn, chống CSRF, khóa sau 5 lần
sai, token cho CLI từ xa, socket Unix chỉ root cho CLI tại chỗ, không bao giờ nghe trên cổng đo, nhật ký kiểm toán, đặt
lại mật khẩu qua console.

## Phương án đã cân nhắc
- Không xác thực, chỉ tin mạng quản trị: đơn giản nhưng ai trong mạng cũng chạy được bài đo.
- HTTP Basic: không có đăng xuất, mật khẩu gửi mỗi yêu cầu.
- LDAP/RADIUS, 2FA: để sau v1.
