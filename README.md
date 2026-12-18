# fpga_rfc2544 — Máy đo RFC 2544 trên Zynq UltraScale+

Thiết bị đo năng lực chuyển tiếp của thiết bị mạng (DUT) theo RFC 2544, lưu lượng do FPGA tạo ra ở line rate.
Hai sản phẩm dùng chung một lõi:

| Sản phẩm | Chip | Cổng đo | IP Ethernet | Datapath |
|---|---|---|---|---|
| **Bản 10G** | xczu6eg | 2 × SFP+ (10G, có mode 1G) | 1G/10G/25G Switching Ethernet Subsystem (PG292) | AXI4-Stream 64 bit |
| **Bản 40G** | xczu19eg | 2 × QSFP, mỗi cổng 1 × 40G | 40G/50G Ethernet Subsystem (PG211) | AXI4-Stream 256 bit |

Cả hai có cổng console và cổng `eth0` 1G (của PS) để cấu hình qua web/API.

## Trạng thái

**Phần mềm và RTL đã xong ở mức mô phỏng (M0–M2); chưa chạy trên board.** Chi tiết trạng thái, lệnh build/test và việc còn lại: [CLAUDE.md](CLAUDE.md) §6–8. Thứ tự làm: lõi chung trên bản 10G tới
nghiệm thu, sau đó bản 40G (xem `docs/07_PLAN.md`).

## Đọc theo thứ tự

| File | Nội dung |
|---|---|
| [docs/00_GOALS.md](docs/00_GOALS.md) | Mục tiêu, phạm vi, các quyết định đã chốt với chủ dự án |
| [docs/01_REQUIREMENTS.md](docs/01_REQUIREMENTS.md) | Yêu cầu (REQ), có mã để truy vết tới nghiệm thu |
| [docs/02_ARCHITECTURE.md](docs/02_ARCHITECTURE.md) | Kiến trúc phần cứng và phần mềm, miền clock, giao diện lõi ↔ MAC |
| [docs/03_PACKET_FORMAT.md](docs/03_PACKET_FORMAT.md) | Định dạng gói test, payload, checksum, vector chuẩn (hợp đồng C1) |
| [docs/04_REGISTER_MAP.md](docs/04_REGISTER_MAP.md) | Bản đồ thanh ghi (hợp đồng C2) |
| [docs/05_TEST_ALGORITHMS.md](docs/05_TEST_ALGORITHMS.md) | Các bài đo RFC 2544 và thuật toán |
| [docs/06_RESULT_API.md](docs/06_RESULT_API.md) | Kết quả JSON/CSV, REST API, WebSocket, CLI, web, bảo mật (hợp đồng C4, C5) |
| [docs/07_PLAN.md](docs/07_PLAN.md) | Kế hoạch, cách chia việc cho nhiều agent, kiểm thử đầu-cuối sau mỗi mốc |
| [docs/08_ACCEPTANCE.md](docs/08_ACCEPTANCE.md) | Tiêu chí nghiệm thu (AC) |
| [docs/09_OPEN_QUESTIONS.md](docs/09_OPEN_QUESTIONS.md) | Câu hỏi còn mở và rủi ro |
| [docs/adr/](docs/adr/) | Các quyết định kiến trúc (ADR) |

Quy tắc làm việc cho các agent: [CLAUDE.md](CLAUDE.md).
