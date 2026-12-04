# Tiến độ A5 — daemon nền (lớp phần cứng)

Nhánh: `claude/project-thread-e2rqbm`. Phạm vi theo `docs/07` §3 hàng A5.

## Đã xong (M2)

| Gói | Nội dung | Kiểm |
|---|---|---|
| `sw/go.mod`, `internal/deps` | Module Go `github.com/luantc97/fpga_rfc2544/sw`, go 1.22; vendor netlink, netns, x/sys, x/crypto (ADR-011) | `go build`, `go vet` |
| `internal/hw` | **C6 v1.0**: interface `HW` + kiểu dữ liệu (Q-20) | dùng bởi mọi test dưới |
| `internal/clock` | Đồng hồ thật / tăng tốc cho mô phỏng | qua `sim` |
| `internal/hal` | Interface HAL, UIO (mmap + ngắt), `MemRegion` cho test | unit test, UIO trên sysfs giả |
| `internal/port` | inc UQ8.32, checksum header IPv4, template, multicast NDP, đọc trạng thái | khớp `model/tx.py` và vector V4-64-A |
| `internal/trial` | START → chờ BUSY/START_TB → DONE (ngắt + hỏi vòng), STOP, SNAPSHOT/CLEAR, đọc shadow | qua `sim` |
| `internal/portmode` | Nơi duy nhất đổi mode; EEPROM SFF-8472/8636; auto (EEPROM → thử 10G → 1G), ghi đè, 40G cố định | unit + `sim` |
| `internal/macdrv` | PG292/PG211: loopback PMA, MTU (offset chờ Q-21) | unit |
| `internal/slowpath` | Service; Manager thật: netns tp1/tp2 có tên, TAP, cầu FrameIO↔TAP, resolve, ping, neighbor, ICMP PTB; driver FIFO PG080 | **kernel thật trong user namespace**: IPv4 ở máy agent, IPv4 + IPv6 trên CI GitHub (R-09 đã đóng); FIFO trên PG080 giả |
| `internal/device` | Cài đặt C6 + thao tác quản trị cổng cho API, khóa toàn cục, theo dõi link/mode/module, selftest, lưu cấu hình cổng | qua `sim` |
| `internal/sim` | Phần cứng mô phỏng mức thanh ghi (trial engine, snapshot, mode, module, loopback, chèn lỗi) + mô hình DUT tail-drop + slow path giả; `sim.NewSystem` | 20+ test: throughput, learning/no_path/PTB, b2b, recovery, chùm, broadcast, reset DUT, abort, lỗi cấu hình, khóa, neighbor đổi, selftest 10G/40G, mode 1G/10G, sự kiện |
| `cmd/tphw` | Công cụ bring-up/chẩn đoán (info, ports, selftest, speed, reg; `-sim`) | build tĩnh arm64 |

Chạy: `cd sw && go test -race ./internal/...` (≈ 3 s). Độ phủ gộp `-coverpkg=./internal/...`: 75 % (phần Manager slow
path chạy trong tiến trình con nên không được tính).

## Đã chạy thật / chỉ phân tích / chờ board

- Chạy thật: toàn bộ unit test; mô phỏng; slow path IPv4 với kernel Linux thật (TAP, netns, ARP, ping, neighbor, PTB);
  build tĩnh `linux/arm64` (`CGO_ENABLED=0`); NDP + ping6 trên CI (`.github/workflows/a5-sw-hw.yml`).
- Chưa chạy: mọi thứ trên board: UIO thật, ngắt, FIFO PG080 thật, offset IP (Q-21), EEPROM qua
  I2C (Q-04 — chưa có cài đặt `ModuleIO` cho board), tên UIO (Q-22).
- Mô hình DUT của `sim` là quy ước cho phần mềm (engine, API, web) chứ không phải mô phỏng RTL; E2E-3b (phần mềm điều
  khiển RTL qua "HAL qua socket") chỉ cần cài đặt thêm một `hal.HAL` nói chuyện với cầu nối của A4.

## Để lại cho bước tích hợp (A0)

- `sw/cmd/tputd`: nối `device.Device` (thật: `hal.OpenUIO` + `slowpath.NewManager` với `slowpath.FIFO`; mô phỏng:
  `sim.NewSystem`) vào engine (A6) và `api.Device` (A7) bằng lớp chuyển đổi mỏng: `SetPortConfig`/`PortUpdate` ↔
  `SetPort`/`api.PortConfig`, `*device.FieldError` (bọc `device.ErrInvalidConfig`) ↔ `*api.ValidationError`,
  `hw.ErrBusy`/`ErrLinkDown` ↔ `api.ErrBusy`/`api.ErrLinkDown`; lưu `device.State()` vào `/etc/tputd/tputd.json`.
- `ModuleIO` cho board (i2c-dev hoặc AXI IIC) khi có trả lời Q-04.
