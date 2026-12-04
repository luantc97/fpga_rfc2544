# ADR-011 — Go cho daemon/CLI, JS thuần cho web

Trạng thái: ACCEPTED (04/12/2026, chủ dự án đồng ý bộ tài liệu; ghi nhận mặc định, dễ xem lại) · Hợp đồng bị ảnh hưởng: không có

## Quyết định
- Daemon `tputd` và CLI `tputctl` viết bằng Go, build tĩnh arm64; thư viện ngoài được phép: `vishvananda/netlink`,
  `vishvananda/netns`, `golang.org/x/sys`, `golang.org/x/crypto` (bcrypt), một thư viện WebSocket (chọn ở M1); vendor vào repo.
- Web: HTML/CSS/JS thuần (có thể viết TypeScript và biên dịch sẵn), biểu đồ SVG tự vẽ, không CDN, nhúng bằng `go:embed`.
- Mô hình và công cụ: Python 3 (numpy, jsonschema, matplotlib cho công cụ vẽ).

## Lý do
Go giữ được kinh nghiệm dự án cũ (netlink, TAP, UIO đã làm), build tĩnh dễ đưa lên Buildroot/PetaLinux. Web không phụ
thuộc Internet vì máy đo thường ở mạng phòng lab.
