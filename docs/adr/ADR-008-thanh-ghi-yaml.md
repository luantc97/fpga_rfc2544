# ADR-008 — Bản đồ thanh ghi một nguồn YAML

Trạng thái: ACCEPTED (04/12/2026, trong thảo luận dự án; giữ từ dự án cũ) · Hợp đồng bị ảnh hưởng: C2

## Quyết định
`regs/tp_regs.yaml` là nguồn duy nhất; sinh package SV, hằng Go, header C, `REGISTER_MAP.md`. CI chạy
`regs/gen.py --check` để bảo đảm file sinh không bị sửa tay và khớp YAML. `04_REGISTER_MAP.md` là bản người đọc của hợp
đồng C2; YAML phải khớp nó.
