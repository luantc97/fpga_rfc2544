# ADR-014 — Thư viện Python cho bộ sinh thanh ghi và đo độ phủ test

Trạng thái: ACCEPTED (04/12/2026, chủ dự án đồng ý) · Ngày: 2026-12-04 · Hợp đồng bị ảnh hưởng: không có

## Bối cảnh
ADR-008 chọn YAML làm nguồn duy nhất của bản đồ thanh ghi, nhưng thư viện chuẩn Python không đọc được YAML. Kế hoạch
(`07` §3, A1) yêu cầu test mô hình phủ ≥ 95 % dòng, cần công cụ đo độ phủ. ADR-011 chỉ liệt kê numpy, jsonschema,
matplotlib cho Python.

## Quyết định
- Thêm **PyYAML** (`yaml.safe_load`) cho `regs/gen.py`. Chỉ dùng lúc phát triển/CI để sinh và kiểm file; firmware,
  daemon và RTL không phụ thuộc (chúng dùng file đã sinh).
- Thêm **coverage.py** chỉ cho CI/đo độ phủ test.
- Mô hình `model/` và test dùng thư viện chuẩn (`unittest`), không cần numpy.

## Hệ quả
CI cài `pyyaml` và `coverage` (`pip install pyyaml coverage`). Không ảnh hưởng sản phẩm chạy trên board.

## Phương án đã cân nhắc
- Tự viết bộ đọc một tập con YAML: thêm mã phải bảo trì và dễ sai hơn thư viện chuẩn de facto.
- Đổi nguồn sang JSON (thư viện chuẩn đọc được): trái ADR-008 đã duyệt, file khó đọc và không có chú thích.
- Đo độ phủ bằng module `trace` của thư viện chuẩn: chậm và báo cáo kém.
