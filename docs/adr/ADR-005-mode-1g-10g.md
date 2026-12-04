# ADR-005 — Mode 1G/10G: một nơi trong phần mềm, tự nhận và ghi đè

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án) · Hợp đồng bị ảnh hưởng: C2, C3, C6

## Bối cảnh
Người dùng muốn cắm module quang 10G thì tự chạy 10G, cắm module chuyển đổi quang–RJ45 1G thì tự chạy 1G.

## Quyết định
- Mô-đun phần mềm `portmode` là nơi **duy nhất** đổi mode. Chỉ đổi khi không có bài đo/selftest/hiệu chuẩn; trình tự
  `02` §6 (reset datapath, cấu hình IP, chờ clock và link, tính lại tham số).
- Thanh ghi `PORT_SPEED_REQ` / `PORT_SPEED_ACT` mỗi cổng.
- Tự nhận: đọc EEPROM module (SFF-8472) qua I2C nếu board có nối; không có thì thử 10G (chờ link 3 s) rồi 1G. Người dùng
  chọn `auto` / `10g` / `1g`. Kết quả ghi nguồn quyết định (`eeprom`, `probe`, `manual`).

## Hệ quả
Cách điều khiển rate cụ thể của PG292 (Q-01) và độ rộng ở 1G (Q-02) nằm gọn trong adapter + `macdrv`. Board có nối I2C/
MOD_ABS hay không (Q-04) chỉ ảnh hưởng nguồn thông tin, không ảnh hưởng thiết kế.
