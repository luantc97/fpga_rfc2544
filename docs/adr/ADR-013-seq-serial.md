# ADR-013 — Seq 32 bit với số học serial, chịu quay vòng

Trạng thái: ACCEPTED (04/12/2026, chủ dự án đồng ý bộ tài liệu; ghi nhận mặc định, dễ xem lại) · Hợp đồng bị ảnh hưởng: C1 (làm rõ, không đổi định dạng)

## Bối cảnh
Dự án cũ dựa vào "trial ≤ 300 s thì seq không quay vòng" (đúng ở 10G: 14,9 triệu khung/s × 300 s < 2³²). Ở 40G khung
64 B là 59,5 triệu khung/s, seq quay vòng sau khoảng 72 s.

## Quyết định
Giữ seq 32 bit trong test header (không đổi định dạng gói). Checker so sánh theo số học serial 32 bit (RFC 1982) với
`max_seq` và cửa sổ bitmap; bộ đếm `tx_pkts`, `rx_pkts` 64 bit nên không bị ảnh hưởng. Thêm thanh ghi `SEQ_START` để mô
phỏng kiểm quay vòng nhanh (AC-10).

## Hệ quả
Một gói trễ hơn 2³¹ seq (≈ 36 s ở 40G khung nhỏ nhất) sẽ bị hiểu sai; thực tế không xảy ra vì drain chỉ 2 s.

## Phương án đã cân nhắc
Seq 48 bit, rút timestamp còn 48 bit: đổi định dạng gói và vector chuẩn, không cần thiết.
