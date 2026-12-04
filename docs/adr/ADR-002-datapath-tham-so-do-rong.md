# ADR-002 — Datapath tham số theo độ rộng, một khung mỗi beat

Trạng thái: ACCEPTED (04/12/2026, chủ dự án đồng ý bộ tài liệu; ghi nhận mặc định, dễ xem lại) · Hợp đồng bị ảnh hưởng: C3

## Bối cảnh
Bản 10G dùng AXI4-Stream 64 bit, bản 40G dùng 256 bit. Ở 256 bit, khung 64 B chỉ 2 beat: checksum phải có ngay chu kỳ
sau SOP, checker phải nhận một gói mỗi 2 chu kỳ. Đây là rủi ro kỹ thuật lớn nhất (R-01).

## Quyết định
- Lõi có tham số `DW` ∈ {8, 32} (byte/beat). Không có mã "chỉ cho 10G" trong lõi.
- Giao diện lõi luôn **một khung mỗi beat tối đa** (không xếp chồng). Nếu IP dùng giao diện xếp chồng hay LBUS, adapter
  chuyển đổi.
- Lõi được mô phỏng ở cả hai `DW` từ M2, OOC ở `DW` = 32 sớm.

## Hệ quả
Một số kích thước không đạt 100 % nếu MAC 256 bit chạy đúng 156,25 MHz (`03` §7.1); phần mềm báo `mac_limited`.
Tài nguyên lõi `DW` = 32 lớn hơn (4 word xorshift/chu kỳ, so sánh payload 32 B/chu kỳ).

## Phương án đã cân nhắc
Lõi 64 bit + chuyển đổi độ rộng lên 256 bit ở 40G: không được, vì 64 bit ở 156,25 MHz chỉ chở 10 Gb/s; phải tăng clock
lên 625 MHz, không khả thi. Lõi 512 bit: thừa, tốn tài nguyên.
