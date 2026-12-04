# 01 — Yêu cầu (v1)

Ký hiệu: **REQ-xxx** bắt buộc trong v1. **FUT-xxx** định hướng sau v1: không làm nhưng thiết kế không được chặn đường.
Cột "Bản" cho biết yêu cầu áp dụng cho bản nào: **C** = chung, **10** = bản 10G, **40** = bản 40G.
Mỗi REQ được nghiệm thu bởi ít nhất một AC trong `08_ACCEPTANCE.md`.

## 1. Nền tảng

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-001 | 10 | Chip xczu6eg. Gói (package) và speed grade chốt theo board (Q-11) |
| REQ-002 | 40 | Chip xczu19eg. Gói và speed grade chốt theo board (Q-11) |
| REQ-003 | C | Lõi RTL là **một bộ mã nguồn** cho cả hai bản, tham số `DW` (byte/beat) = 8 hoặc 32. Phần riêng của IP Ethernet nằm trong adapter MAC (ADR-002, ADR-003) |
| REQ-004 | C | Không dùng UltraRAM ở lõi chung. Tài nguyên lõi + adapter bản 10G ≤ 50 % xczu6eg; bản 40G ≤ 50 % xczu19eg |
| REQ-005 | C | Đóng timing mọi miền clock (WNS ≥ 0, WHS ≥ 0). Không đường CDC nào chưa ràng buộc (`report_cdc`). Ràng buộc CDC dùng `set_max_delay -datapath_only` có cả `-from` và `-to` |
| REQ-006 | C | RTL tự viết bằng SystemVerilog; build bằng script Tcl non-project, tái lập được từ repo. Phiên bản Vivado chốt theo máy build của chủ dự án (Q-06) |
| REQ-007 | C | Linux ARM64 trên PS. Phần mềm Go, build tĩnh `GOARCH=arm64` (ADR-011) |
| REQ-008 | C | Cổng console (UART của PS) và `eth0` 1G (Ethernet của PS) để quản trị; cổng đo không dùng cho quản trị |

## 2. Cổng đo

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-010 | 10 | 2 cổng SFP+, IP PG292, MAC+PCS/PMA, giao diện người dùng AXI4-Stream 64 bit. Mode 10GBASE-R và mode 1G |
| REQ-011 | 40 | 2 cổng QSFP, IP PG211 ở mode 40G (40GBASE-R, 4 lane), giao diện người dùng AXI4-Stream 256 bit |
| REQ-012 | C | Tắt PAUSE ở cả TX và RX (không tuân theo PAUSE nhận được). Đếm khung PAUSE nhận được |
| REQ-013 | C | Khung tối đa chấp nhận ≥ 1618 B (gói IP 1600 + 14 header + 4 FCS) |
| REQ-014 | C | Đọc được từ Linux: link up, block lock (hoặc tương đương), bộ đếm thống kê của MAC |
| REQ-015 | C | Bật/tắt loopback near-end PMA của từng cổng từ Linux (cho selftest) |
| REQ-016 | 10 | Mỗi cổng có thanh ghi **mode yêu cầu** (ghi) và **mode hiện tại** (đọc) 1G/10G. Đổi mode chỉ khi cổng không chạy trial; khi đổi, datapath của cổng được reset |
| REQ-017 | 10 | Phần mềm tự chọn mode: đọc EEPROM module SFP qua I2C nếu board có nối; không đọc được thì thử 10G rồi 1G (chờ link); người dùng ghi đè được. Mọi thao tác đổi mode nằm ở **một mô-đun phần mềm duy nhất** (ADR-005) |
| REQ-018 | C | Mỗi cổng báo tốc độ dây danh định (`LINE_RATE_MBPS`) và tần số clock cổng (danh định và **đo được** so với timebase). Phần mềm tính mọi tham số phụ thuộc tốc độ từ các thanh ghi này |
| REQ-019 | C | Đọc được trạng thái module (có/không cắm, mất tín hiệu) nếu board nối các chân đó; không có thì báo "không rõ" (Q-04) |

## 3. Bộ phát (generator)

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-020 | C | Mỗi cổng có generator phát gói test UDP/IPv4 hoặc UDP/IPv6 đúng `03_PACKET_FORMAT.md` |
| REQ-021 | C | Kích thước gói IP chỉnh được từng byte: IPv4 46…1600, IPv6 64…1600 (IPv4 46 = khung Ethernet 64 B) |
| REQ-022 | C | Generator **không bao giờ là bên giới hạn**: ở 100 %, mọi chu kỳ MAC sẵn sàng nhận đều có dữ liệu, với mọi kích thước hợp lệ, ở cả `DW` = 8 và 32. Nếu chính giao diện MAC không chở nổi line rate cho một kích thước (R-01), phần mềm phải biết và báo giới hạn đó |
| REQ-023 | C | Tốc độ đặt theo L1 bằng shaper credit; độ phân giải ≤ 0,001 % line rate; sai số pps trung bình đo trên ≥ 10 s ≤ 0,01 % (cộng sai số ppm của dao động) |
| REQ-024 | C | Chèn seq 32 bit, trial_id 8 bit, timestamp TX 64 bit. Timestamp là timebase tại chu kỳ MAC nhận beat SOP; sai lệch cố định ≤ 1 tick được phép nếu ghi rõ và hằng số (hiệu chuẩn bù) |
| REQ-025 | C | Payload xác định hoàn toàn từ seq (bit-exact với mô hình tham chiếu), bên nhận kiểm không cần trạng thái |
| REQ-026 | C | UDP checksum đúng cho IPv6 (bắt buộc) và IPv4 (mặc định bật, có bit tắt để gửi 0) |
| REQ-027 | C | Chế độ learning: gói có cờ learning, `trial_id` = 0, tốc độ thấp cố định (mặc định 1000 pps) |
| REQ-028 | C | Bộ chèn lỗi cho selftest: drop, dup, reorder, corrupt 1/N; mỗi loại có bộ đếm; quy tắc khi trùng theo `02` §3.3 |
| REQ-029 | C | TX mux generator / slow path, chuyển ở ranh giới gói, slow path ưu tiên, chạy được cả trong lúc đo |
| REQ-030 | C | `PKT_LIMIT` 64 bit: trial dừng khi đủ số gói hoặc hết thời gian, cái nào tới trước |
| REQ-031 | C | Trial hai pha: phần cứng chuyển sang `RATE2_INC` tại `start_tb + PHASE2` (lệch ≤ 1 gói) và ghi thời điểm chuyển |
| REQ-032 | C | Chế độ chùm: `BURST_N` gói mỗi chùm, chu kỳ `BURST_PERIOD` tick tính từ `start_tb` |
| REQ-033 | C | Trộn broadcast: sau mỗi `BCAST_N` gói test chèn một khung broadcast theo `03` §8; đếm `bcast_tx` |

## 4. Bộ nhận (classifier + checker)

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-040 | C | Classifier nhận liên tục 1 beat/chu kỳ (RX không có backpressure), chịu được `tvalid` ngắt quãng trong một khung, và gói nhỏ nhất liền nhau: ở `DW` = 32 là **một gói mỗi 2 chu kỳ** |
| REQ-041 | C | Phân loại theo `02` §4.1. **Mọi loại đều được đếm**. Mỗi loại "khác" có bit chọn bỏ hay đưa lên Linux. Gói điều khiển luôn lên Linux. FIFO slow path đầy thì bỏ cả gói và đếm `slow_rx_overflow` |
| REQ-042 | C | Checker: learning, trial_id (`stale`), payload, độ dài, seq (gap, late, dup, late_old, cửa sổ ≥ 64), theo `02` §4.2. So sánh seq theo số học serial 32 bit (RFC 1982), **chịu được seq quay vòng** (ADR-013) |
| REQ-043 | C | Latency = ts_rx(SOP) − ts_tx trên cùng timebase. Thống kê min, max, sum, count. Tập gói tính latency = tập `rx_good` |
| REQ-044 | C | Jitter kiểu RFC 3393: tổng và max của \|lat(n) − lat(n−1)\| giữa các gói tính latency liên tiếp |
| REQ-045 | C | Histogram 64 bin: bin 0 underflow, bin 63 overflow, 62 bin rộng 2^shift tick bắt đầu từ offset |
| REQ-046 | C | Bộ đếm 64 bit (trừ min/max latency 32 bit). Snapshot nguyên tử mọi bộ đếm của một cổng bằng một lệnh ghi |
| REQ-047 | C | Bộ lọc MAC đích: MAC cổng, broadcast, ≥ 4 MAC multicast lập trình được (cho NDP) |
| REQ-048 | C | Ghi `gap_events`, `loss_last_ts` (cho recovery), `iat_max` và `iat_max_end_tb` (cho reset), `bcast_rx` |

## 5. Timebase và trial

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-050 | C | Timebase 64 bit chung hai cổng, chạy trên clock tham chiếu cố định, **không đổi khi đổi mode cổng**. Độ phân giải ≤ 6,4 ns. Sai lệch sau CDC ≤ 2 tick |
| REQ-051 | C | Trial engine: một lệnh START khởi động đồng thời các generator được chọn tại cùng `start_tb`, chạy đúng `duration`, dừng ở ranh giới gói, báo DONE có ngắt; STOP dừng sớm |
| REQ-052 | C | Ghi thời điểm gói đầu/cuối ở mỗi phía TX, RX |

## 6. Slow path và mạng phía Linux

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-060 | C | Mỗi cổng một kênh slow path RX/TX (FIFO memory-mapped, có ngắt) |
| REQ-061 | C | Daemon tạo TAP mỗi cổng, đúng MAC/IP, mỗi TAP trong một network namespace riêng (`tp1`, `tp2`), bridge FIFO ↔ TAP |
| REQ-062 | C | Kernel trong netns tự xử lý ARP, NDP (gồm DAD), ICMP echo. `accept_ra = 0` |
| REQ-063 | C | Resolve next-hop qua route + neighbor của netns; apply ghi MAC xuống phần cứng; cho nhập MAC tay |
| REQ-064 | C | Theo dõi neighbor qua netlink: MAC next-hop đổi trong lúc đo → lần thử `invalid`, cảnh báo, không tự đổi MAC |
| REQ-065 | C | Nhận diện ICMP "fragmentation needed" / ICMPv6 "packet too big" trong lúc đo, ghi vào kết quả |
| REQ-066 | C | Chẩn đoán: ping, bảng neighbor, bắt gói trong netns bằng công cụ chuẩn |

## 7. Bài đo

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-070 | C | Cấu hình bài đo theo `05` §1, kiểm tra hợp lệ trước khi chạy, trả **mọi** lỗi cùng lúc kèm đường dẫn trường |
| REQ-071 | C | Throughput: quét tuyến tính đi lên (có `step_fine`) và tìm nhị phân; kết luận độc lập từng chiều |
| REQ-072 | C | Các mode `latency`, `frame_loss`, `back_to_back`, `recovery`, `reset`, `burst`, tùy chọn broadcast, theo `05`; mặc định theo RFC 2544 ở profile `rfc2544` |
| REQ-073 | C | Bài reset: yêu cầu người vận hành qua API (sự kiện `operator_action`, xác nhận), có timeout và trạng thái `no_recovery`, `reset_not_observed` |
| REQ-074 | C | Trạng thái kết luận và cờ theo `05` §4; link down → `invalid`, thử lại 1 lần; neighbor đổi → dừng |
| REQ-075 | C | Hiệu chuẩn latency bằng cáp nối thẳng p1↔p2, theo kích thước **và theo mode cổng**; giữ cả giá trị thô và đã hiệu chuẩn |
| REQ-076 | C | Chỉ một bài đo (hoặc selftest, hiệu chuẩn, đổi mode) chạy tại một thời điểm; abort được bất kỳ lúc nào |
| REQ-077 | C | Nhập kích thước theo gói IP hoặc khung Ethernet; tốc độ theo % line rate của cổng (`rate_pct`); báo cáo luôn có khung/s, Mb/s L1, Mb/s IP, định nghĩa latency đã dùng |
| REQ-078 | C | Hai cổng phải cùng tốc độ dây khi chạy bài đo; khác nhau → từ chối với lỗi cấu hình |

## 8. Kết quả, API, CLI, web

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-080 | C | Kết quả JSON theo `schema/result.schema.json` và CSV theo `06` §3; tái tạo được kết luận từ số đếm thô |
| REQ-081 | C | REST API + WebSocket theo `06` §4–5 là giao diện điều khiển **duy nhất**; CLI và web là client |
| REQ-082 | C | CLI `tputctl` làm được mọi chức năng của API, có `--output json` |
| REQ-083 | C | Web nhúng trong daemon, chạy không cần Internet, làm được mọi thao tác của người vận hành (`06` §6) |
| REQ-084 | C | Bảo mật tối thiểu khi nghe trên `eth0` theo `06` §7 (ADR-010, chờ duyệt) |
| REQ-085 | C | Lưu kết quả bền vững trên thiết bị; liệt kê, tải, xóa qua API |
| REQ-086 | C | Script vẽ 4 biểu đồ chuẩn từ file kết quả (`06` §3.3) |
| REQ-087 | C | **Cấu hình bài đo đã lưu**: người dùng lưu cấu hình bài đo trên thiết bị (đặt tên, mô tả), liệt kê, mở lại để chạy hoặc sửa, đổi tên, xóa; **tải về** máy mình dưới dạng file JSON; **tải lên** file đã lưu trước đó (kể cả từ máy đo khác). File tải lên được kiểm hợp lệ theo schema trước khi lưu, báo mọi lỗi kèm đường dẫn trường. Làm được qua API, CLI và web (`06` §4.1) |

## 9. Kỹ thuật và tài liệu

| ID | Bản | Yêu cầu |
|---|---|---|
| REQ-090 | C | Bản đồ thanh ghi một nguồn YAML, sinh SV/Go/C/Markdown; CI kiểm file sinh khớp YAML |
| REQ-091 | C | Mô hình tham chiếu Python là chuẩn bit-exact cho gói, classifier, checker, shaper |
| REQ-092 | C | `make regress-quick` (< 10 phút) và `make regress-full`, mỗi cái một lệnh; mọi phần mô phỏng chạy ở cả `DW` = 8 và 32 |
| REQ-093 | C | Tài liệu tiếng Việt: hướng dẫn sử dụng, build, bản đồ thanh ghi (sinh tự động), changelog |

## 10. Định hướng sau v1

| ID | Yêu cầu |
|---|---|
| FUT-001 | Đa luồng: test header còn bit dự trữ cho `stream_id`; thanh ghi template đánh địa chỉ được theo chỉ số luồng |
| FUT-002 | 4 × 10G trên QSFP, 25G/50G: adapter MAC mới, lõi không đổi |
| FUT-003 | Kiểm tra UDP checksum phía nhận |
| FUT-004 | VLAN/QinQ: thêm thẻ vào template mà không đổi checker |
