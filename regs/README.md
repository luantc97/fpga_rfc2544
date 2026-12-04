# regs/ — Bản đồ thanh ghi một nguồn (hợp đồng C2, ADR-008)

- `tp_regs.yaml`: **nguồn duy nhất**. Phải khớp `docs/04_REGISTER_MAP.md` (bản người đọc của hợp đồng).
- `gen.py`: bộ sinh. `python3 regs/gen.py` ghi lại các file sinh ra; `python3 regs/gen.py --check` kiểm:
  1. YAML hợp lệ: tên, offset căn 4, không chồng địa chỉ, bit trường trong độ rộng và không chồng, reset vừa độ rộng,
     biểu thức reset chỉ dùng tham số build đã khai báo;
  2. YAML khớp `docs/04`: mọi hàng bảng có offset trong tài liệu ↔ một thanh ghi YAML cùng offset, cùng nhãn, cùng kiểu
     truy cập; các trường dạng `` `[hi:lo]` TÊN `` trong mô tả khớp bit của trường cùng tên trong YAML;
  3. file sinh ra trùng với nội dung sinh lại (không bị sửa tay, không quên sinh lại).

File sinh ra (không sửa tay):

| File | Dùng cho |
|---|---|
| `hw/rtl/core/tp_regs_pkg.sv` | Package SV: offset (`G_*` toàn cục, `P_*` trong cổng), LSB/độ rộng trường, reset |
| `sw/internal/regs/regs_gen.go` | Hằng Go (`package regs`) |
| `regs/generated/tp_regs.h` | Header C (script bring-up, công cụ) |
| `regs/generated/REGISTER_MAP.md` | Bảng sinh tự động để đối chiếu |

Đổi bản đồ thanh ghi là đổi hợp đồng C2: ADR + chủ dự án duyệt, sửa `docs/04` và YAML cùng lúc, chạy `gen.py`.
Theo `07` §2, A1 giữ YAML ở Phase 1, sau đó chuyển cho A4.
