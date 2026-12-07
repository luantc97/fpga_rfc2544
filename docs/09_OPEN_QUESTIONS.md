# 09 — Câu hỏi mở và rủi ro

Câu hỏi `Q-xx`: ai trả lời, cần trước mốc nào, phương án đề xuất. Câu trả lời ghi ngay dưới, kèm ngày.
Rủi ro `R-xx`: mô tả, cách giảm. Agent thêm mục mới với số tiếp theo, không xóa mục cũ (đánh dấu ĐÃ TRẢ LỜI / ĐÃ ĐÓNG).

## 1. Câu hỏi kỹ thuật (agent tự tra, chủ dự án xác nhận nếu cần)

**Q-01 — PG292 đổi giữa 1G và 10G bằng cách nào?** · A5 + A4 tra PG292 ở M1 · cần trước M3
Có thể là một cổng điều khiển tốc độ của IP, một thanh ghi AXI-Lite, hoặc cấu hình lại GT qua DRP. Agent đọc PG292 bản
dùng trong Vivado của chủ dự án, viết ADR; thiết kế đã cô lập việc này trong adapter `tp_mac_pg292` và `macdrv/pg292`.

**Q-02 — Ở mode 1G, giao diện người dùng của PG292 còn là AXI4-Stream 64 bit không, clock bao nhiêu?** · A4 tra · trước M3
Đề xuất: lõi giữ `DW` = 8 cho cả hai mode; nếu IP đổi độ rộng ở 1G thì adapter chuyển đổi. Shaper đã tính theo
`PORT_CLK_HZ` nên không phụ thuộc.

**Q-03 — PG211 ở 40G với 256 bit: clock giao diện, có xếp hai khung trong một beat không, `tready` hành xử ra sao?** ·
A4 tra · trước M5 (nhưng ảnh hưởng R-01 nên tra sớm ở M1)
Quyết định độ lớn của R-01 (`03` §7.1). Nếu giao diện là LBUS hay xếp chồng, adapter chuyển về C3.

## 2. Câu hỏi cho chủ dự án (ngắn, có cách tìm câu trả lời)

**Q-04 — Board có nối các chân điều khiển của khe SFP/QSFP vào chip không?** · cần trước M4 (không chặn tài liệu, RTL)
- Bản 10G (SFP+): chân I2C (đọc thông tin module), MOD_ABS (có cắm module không), LOS (mất tín hiệu), TX_DISABLE.
- Bản 40G (QSFP): I2C, ModPrsL, IntL, ResetL, LPMode, ModSelL.
- Cách tìm: trong sơ đồ mạch, xem các chân này của khe cắm đi tới đâu (chip FPGA, một chip mở rộng I/O, hay nối cứng
  lên nguồn/đất). Có file XDC của project cũ cũng đủ.
- Nếu không nối: auto-detect dùng cách thử 10G rồi 1G, và người dùng chọn tay.

**Q-05 — Chân GT, clock tham chiếu của các cổng?** · cần trước M4 (bản 10G) và M5 (bản 40G)
Cần: vị trí GT, chân và tần số clock tham chiếu (thường 156,25 MHz cho 10G; 40G có thể 156,25 hoặc 161,1328 MHz).
Đề xuất: chủ dự án đưa XDC và file IP/BD của project đã chạy cổng quang vào `hw/boards/<board>/ref/`.

**Q-06 — Máy nào build bitstream, Vivado bản nào?** · cần trước M3 (để chạy OOC đúng chip)
Agent không có license cho xczu6eg/xczu19eg. Đề xuất: chủ dự án chạy script build một lệnh trên máy có license và gửi
log/report; trong lúc chờ, agent báo OOC trên part không cần license (cùng họ) làm số liệu tham khảo, ghi rõ là proxy.

**Q-07 — Linux trên board: Buildroot hay PetaLinux, bản nào? Kernel có `TUN`, `NET_NS`, `UIO_PDRV_GENIRQ` chưa?** · trước M4

**Q-08 — Duyệt đề xuất bảo mật web (`06` §7, ADR-010).** · trước M2 (A7, A8 bắt đầu)
Tóm tắt: HTTPS tự ký, đăng nhập tên/mật khẩu, 3 vai trò, bắt đổi mật khẩu mặc định, khóa sau 5 lần sai, CLI trên máy
dùng socket chỉ root, daemon không bao giờ nghe trên cổng đo.
**→ ĐÃ TRẢ LỜI 04/12/2026:** Đồng ý (mặc định, theo việc chủ dự án đồng ý bộ tài liệu): áp dụng `06` §7.

**Q-09 — MAC của hai cổng đo lấy từ đâu?** · trước M4
Đề xuất: MAC tự quản (`02:…`) do phần mềm đặt, người dùng sửa được; nếu board có EEPROM chứa MAC thì đọc từ đó.

**Q-10 — Có DUT hoặc máy đo thương mại để đối chứng không?** · trước M4 (AC-24)
Không có thì AC-24 hoãn sau v1.

**Q-11 — Mã đầy đủ của hai chip (gói, speed grade, nhiệt độ) và board 19EG đã có chưa?** · trước M3
Ví dụ `xczu6eg-ffvb1156-2-i`. Cần để chạy OOC và tính tài nguyên đúng.

**Q-12 — Đồng ý giữ Go cho daemon/CLI và JS thuần cho web (ADR-011)?** · trước M1
**→ ĐÃ TRẢ LỜI 04/12/2026:** Đồng ý (mặc định): Go + JS thuần (ADR-011).

**Q-13 — Đổi tên profile `ver1` của dự án cũ thành `basic` (quét tuyến tính, mặc định đơn giản)?** · trước M1

**→ ĐÃ TRẢ LỜI 04/12/2026:** Đồng ý (mặc định): profile `basic`.

## 3. Rủi ro

**R-01 — Line rate ở datapath 256 bit (lớn nhất).**
Khung nhỏ chỉ 2–3 beat; checksum cần ngay chu kỳ sau SOP; checker phải nhận một gói mỗi 2 chu kỳ (histogram, bitmap đọc-
sửa-ghi); nếu giao diện MAC chạy đúng 156,25 MHz và không xếp chồng thì 343 kích thước không thể đạt 100 % (`03` §7.1).
Giảm: mô phỏng `DW` = 32 từ M2; OOC sớm; Q-03 tra sớm; phần mềm báo `mac_limited`.

**R-02 — Đổi mode PG292 chưa rõ (Q-01, Q-02).** Giảm: adapter cô lập; mọi tham số tính từ thanh ghi.

**R-03 — Chân module quang có thể không nối (Q-04).** Giảm: thử 10G rồi 1G; chọn tay.

**R-04 — Không có license cho chip đích trên máy agent (Q-06).** Giảm: part proxy, script một lệnh cho chủ dự án.

**R-05 — Mô hình XPM đơn giản che lỗi CDC.** Bài học từ dự án cũ: lỗi lần truyền đầu chỉ thấy khi mô phỏng với XPM thật.
Giảm: `regress-full` chạy xsim với XPM thật; FF của kênh CDC có giá trị khởi động.

**R-06 — Ràng buộc XDC bị Vivado bỏ qua âm thầm.** Bài học: `set_max_delay -datapath_only` thiếu `-from` bị bỏ, timing
"đạt" chỉ là may. Giảm: CI dò cảnh báo `Constraints 18-540` và kiểm từng đường CDC có requirement đúng.

**R-07 — Hàng đợi DUT chưa xả hết lúc snapshot.** Giảm: drain 2 s + `settle_s`; cảnh báo khi `rx_last_tb` quá gần lúc
snapshot (`05` §3).

**R-08 — Recovery với DUT đơn giản cho kết quả ≈ 0.** Đây là bản chất phép đo (DUT tail-drop không có pha hồi phục);
báo cáo ghi rõ, không phải lỗi máy đo.

## 4. Câu hỏi phát sinh khi làm M1

**Q-14 — Các điểm checker, classifier, generator mà `02`/`03`/`04` chưa nói rõ** · A1 nêu, A0 xác nhận · cần trước M2
(A2, A3 bắt đầu)
Mô hình tham chiếu phải chọn một cách cụ thể cho 31 điểm (trạng thái sau CLEAR, cửa sổ bitmap, bão hòa, `rx_bytes`,
phạm vi `iat_max`, classifier hàng 8/8b theo phiên bản IP, cách chọn seq khi chèn lỗi, bit bị lật khi corrupt, thứ tự
broadcast/chùm, thứ tự cộng/kẹp credit…). Danh sách đầy đủ: `model/README.md` §Diễn giải (C-1…C-10, L-1…L-7,
T-1…T-14). Không điểm nào đổi định dạng gói hay bản đồ thanh ghi.
Đề xuất: chấp nhận đúng như mô hình đã làm; A2/A3 làm theo cho tới khi có trả lời.
**→ ĐÃ TRẢ LỜI 04/12/2026:** Xác nhận cả 31 điểm, đưa vào `02` §4.3 làm quy tắc spec cùng mã; giá trị reset vào
`04` §0. Riêng L-7 đổi theo Q-15.

**Q-15 — Khung PAUSE có cần qua bộ lọc MAC đích không?** · A1 nêu, A3 + A0 · trước M2
Thứ tự bảng `02` §4.1 kiểm MAC đích (hàng 2) trước EtherType 0x8808 (hàng 3). PAUSE chuẩn gửi tới
`01:80:c2:00:00:01`, không nằm trong {MAC cổng, broadcast, 4 multicast} trừ khi phần mềm bật nó làm multicast, nên
`pause_rx` gần như không bao giờ tăng mà gói rơi vào `mac_mismatch`. Thực tế MAC Xilinx thường tự xử lý PAUSE và
không đưa lên AXIS, nên ảnh hưởng nhỏ.
Đề xuất: giữ thứ tự hiện tại (mô hình đã làm vậy, L-7); phần mềm nạp `01:80:c2:00:00:01` vào một khe multicast nếu
muốn đếm PAUSE. Nếu muốn đổi thứ tự thì cần ADR (C1/C2 không đổi, chỉ đổi hành vi classifier).
**→ ĐÃ TRẢ LỜI 04/12/2026:** Đổi spec: khung EtherType 0x8808 đếm `pause_rx` trước khi kiểm MAC đích (`02` §4.1, hàng 2
và 3 đổi chỗ). Mô hình và vector đã cập nhật.

**Q-16 — Cho phép PyYAML và coverage.py làm công cụ phát triển (ADR-014)?** · chủ dự án · trước khi ghép M1
`regs/gen.py` cần đọc YAML (ADR-008) và test cần đo độ phủ; ADR-011 chưa liệt kê hai thư viện này. Chỉ dùng lúc phát
triển/CI, không vào sản phẩm.
Đề xuất: đồng ý.
**→ ĐÃ TRẢ LỜI 04/12/2026:** Chủ dự án đồng ý (ADR-014 ACCEPTED).

## 5. Câu hỏi phát sinh khi làm M2 — A5 (daemon nền)

(Số Q-20…Q-22, R-09 chọn để không trùng các nhánh M2 khác; A0 đánh lại số khi ghép nếu cần.)

**Q-20 — Bản Go của C6 (`sw/internal/hw/hw.go` v1.0) có thêm gì so với bảng `07` §2.1** · A5 nêu, A0 + chủ dự án xác
nhận · không chặn
Bảng `07` §2.1 chỉ liệt kê thao tác; A5 tạo bản Go đầu tiên và phải chọn cụ thể:
- Thêm `Lock(owner)`: khóa toàn cục của daemon (`02` §9) để `SetSpeed`/`Selftest` bị từ chối (`ErrBusy`) cả **giữa** các
  lần thử của một bài đo; engine giữ khóa suốt bài đo.
- `Events()` trả (kênh, hàm hủy) để nhiều nơi cùng nghe (engine, API).
- Lỗi chuẩn dạng biến (`ErrBusy`, `ErrLinkDown`, `ErrRejected`, `ErrTimeout`, `ErrNoNextHop`, `ErrInvalidSpec`…).
- Histogram: C6 không cho engine chọn `HIST_OFFSET`/`HIST_SHIFT`; A5 đặt mặc định offset 0, bin 2³ tick (51,2 ns ở
  156,25 MHz, đúng ví dụ `06` §2) và trả giá trị đã dùng trong `RxCounters`.
- Thao tác quản trị cổng (MAC/IP, resolve, apply, ping, neighbor) không nằm trong C6; A7 khai báo interface riêng
  (`api.Device`) và daemon nối bằng lớp mỏng.
Đề xuất: chấp nhận `hw.go` v1.0 như bản máy đọc được của C6; về sau đổi = ADR như quy định.

**Q-21 — Offset thanh ghi của IP Xilinx mà phần mềm dùng cần kiểm theo bản IP trong Vivado của chủ dự án** · A5 nêu,
A4/A5 tra product guide · cần trước M4
- PG292/PG211: `MODE_REG` 0x0008 bit 31 = loopback near-end PMA, `CONFIGURATION_RX_MTU` 0x0018, `STAT_RX_STATUS` 0x0404,
  `STAT_RX_BLOCK_LOCK` 0x040C (`sw/internal/macdrv`).
- PG080 `axi_fifo_mm_s` (slow path): ISR 0x00, IER 0x04, TDFR 0x08, TDFV 0x0C, TDFD 0x10, TLR 0x14, RDFR 0x18, RDFO 0x1C,
  RDFD 0x20, RLR 0x24, SRR 0x28, bit RC = 26; giao diện dữ liệu AXI4-Lite (`sw/internal/slowpath/fifo.go`).
Agent không có bản PDF đúng phiên bản; giá trị lấy theo dự án cũ và bản đồ chung của họ IP. Sửa chỉ ở một bảng hằng.
Cách tìm: trong Vivado, chuột phải IP → "Product Guide", mục "Register Space".

**Q-22 — Tên UIO trong device tree** · A5 đề xuất, A4 (BD/device tree) xác nhận · cần trước M4
Phần mềm tìm khối theo `/sys/class/uio/uioN/name`: `tp_regs` (có ngắt `pl_ps_irq0` bit 0), `tp_mac_p1`, `tp_mac_p2`,
`tp_fifo_p1` (ngắt bit 1), `tp_fifo_p2` (ngắt bit 2), driver `generic-uio`. Đổi tên được qua cấu hình (`hal.UIOConfig`).
Đề xuất: device tree dùng đúng các tên này.

**R-09 — Slow path IPv6 (NDP, ping6) chưa chạy với kernel thật.** Test kernel của A5 (TAP + netns + ARP + ping +
neighbor + ICMP PTB trong user namespace) chạy xanh với IPv4, nhưng kernel của máy agent không có IPv6 nên phần NDP/ping6
tự bỏ qua (test in rõ). Giảm: chạy lại `go test ./internal/slowpath` trên máy có IPv6 (CI hoặc board, Q-07), và E2E-4
kiểm resolve IPv6 trên board.
**→ ĐÃ ĐÓNG 04/12/2026:** CI GitHub (`a5-sw-hw`, kernel có IPv6) chạy xanh NDP hai chiều và ping6; lần chạy đầu tìm ra
một lỗi ping IPv6 đã sửa. Trên board vẫn kiểm lại ở E2E-4.
## 6. Câu hỏi phát sinh khi làm M2 — A6 (engine, kết quả, C5)

Số bắt đầu từ Q-30 để không trùng số với các luồng khác đang mở song song (Q-17…Q-22 đã có người dùng).
Engine, JSON Schema và bản tham chiếu `tools/ref` đã làm theo phương án đề xuất của từng mục.

**Q-30 — `rate` có bắt buộc ở profile `basic` cho mọi mode không?** · A6 nêu, A0 xác nhận · trước M4
`06` §2 ghi `rate` bắt buộc ở `basic`, nhưng back-to-back, burst, broadcast-only không dùng tốc độ quét; latency kiểu
`manual` chỉ dùng `latency.rate_pct`.
Đề xuất: chỉ bắt buộc khi mode dùng nó (throughput, frame_loss, latency đo từ throughput, recovery/reset khi
`throughput_pct` = null). Schema dùng `if/then` cho đúng điều kiện này.

**Q-31 — Giới hạn trên/dưới của các trường `05` chưa ghi** · A6 nêu, A0 xác nhận · trước M4
Đã chọn: `latency_s` 1…3600, `b2b_max_s` 2…60, `reset_timeout_s` 10…3600, `burst_sizes` 1…1 000 000,
`burst_max_period_us` 1…10 000 000, `latency.repeats` và `back_to_back.repeats` 1…1000, `recovery.repeats` 1…100,
`search_trial_s`, `overload_s`, `recover_s` 1…300, `stable_s` 1…60. Đề xuất: giữ, ghi vào `05` khi duyệt.

**Q-32 — Độ phân giải tìm chu kỳ burst** · A6 nêu · trước M4
`05` ghi “`resolution_pct` của chu kỳ” mà không nói chu kỳ nào. Đề xuất: theo cận trên hiện tại (`hi`) của vòng tìm
nhị phân, tối thiểu 1 ns.

**Q-33 — Broadcast chạy thế nào khi có nhiều kích thước?** · A6 nêu · trước M4
Đề xuất: mỗi kích thước hai lượt (không broadcast rồi có broadcast với `BCAST_N = round(100/pct) − 1`), mỗi lượt một
`results[]` riêng có `broadcast` = true/false.

**Q-34 — `test.config` trong result.json lưu cấu hình gốc hay đã chuẩn hóa?** · A6 nêu · trước M4
Đề xuất: đã chuẩn hóa (đủ mọi giá trị mặc định) để chạy lại cho ra cùng kết quả; file cấu hình người dùng tải lên vẫn
giữ nguyên dạng gốc.

**Q-35 — Reset/recovery khi `throughput_pct` = null và đo throughput không ra kết quả** · A6 nêu · trước M4
Đề xuất: dừng bài với `status` = `error`, thông báo rõ kích thước không có throughput.

**Q-36 — Độ lệch chuẩn của back-to-back** · A6 nêu · trước M4
Đề xuất: độ lệch chuẩn tổng thể (chia N), không phải mẫu (chia N − 1). Bản tham chiếu làm giống.

**Q-37 — File hiệu chuẩn latency lưu ở đâu?** · A6 nêu, A5 xác nhận · trước M4
Engine có `LoadCalibration`/`SaveCalibration` ghi một file JSON riêng (đường dẫn do daemon truyền vào, đề xuất
`/var/lib/tputd/calibration.json`), không gộp vào `/etc/tputd/tputd.json` vì bị ghi lại mỗi lần hiệu chuẩn.

**Q-38 — Thiết bị giả cho test engine** · A6 nêu · thông tin
`sw/internal/engine/fakehw` là bản giả gọn, tất định, dùng riêng cho test engine và so với `tools/ref/dut.py` số
nguyên-với-số nguyên. Bản giả sản phẩm (`sw/internal/sim` của A5) vẫn là chuẩn cho demo và kiểm tra đầu-cuối.
## 7. Câu hỏi phát sinh khi làm M2 — A3 (RTL RX)

**Q-17 — Bản máy đọc được của C3 (`tp_mac_if.sv`, `tp_mac_model.sv`) chưa có trong nhánh chính** · A3 nêu, A4 · cần
trước M3
`07` §2 và M1 giao cho A4 hai file này, nhưng `main` chưa có. A3 viết `tp_rx` theo đúng danh sách tín hiệu `02` §8.2 và
dùng bộ lái AXIS riêng trong testbench (`rx_tvalid` ngắt quãng ngẫu nhiên, byte ngoài `tkeep` là rác, khung nhỏ nhất liền
nhau).
Đề xuất: A4 giao hai file; A3 chạy lại testbench với `tp_mac_model` khi có (không đổi giao diện `tp_rx`).

**Q-18 — Tín hiệu `stat_rx_pause` của adapter (`02` §8.3) có cộng vào `pause_rx` không?** · A3 nêu, A4 tra PG292/PG211 ·
trước M4
Mô hình và vector đếm `pause_rx` theo EtherType 0x8808 của khung đi lên AXIS (L-7). Nếu IP Ethernet tự xử lý PAUSE và
không đưa khung lên AXIS, `pause_rx` luôn bằng 0; nếu vừa đưa khung lên vừa phát xung thì cộng cả hai sẽ đếm đôi.
Đề xuất: `tp_rx` chỉ đếm theo EtherType (đã làm); nếu A4 xác nhận IP bỏ khung PAUSE trước AXIS thì thêm cổng
`stat_rx_pause` vào `tp_rx` và cộng xung đó (thay đổi nhỏ, chỉ trong A3/A4, không đổi C2).

**Q-19 — Dung lượng bộ đệm slow RX tính theo byte hay theo beat?** · A3 nêu, A0 xác nhận · không chặn
`02` §4.1 chỉ nói "đầy thì bỏ cả gói". Mô hình (`classifier.py`, `slow_capacity_bytes`) tính theo byte; RTL tính theo beat:
khung `L` byte chiếm `ceil(L/DW)` mục, dung lượng `SLOW_BYTES/DW` mục, cộng một beat ở thanh ghi đầu ra. Vector của A1
không kiểm tràn nên không lệch. Hai cách chỉ khác ở biên tràn.
Đề xuất: chấp nhận cách tính theo beat cho RTL; testbench A3 kiểm tràn bằng mô hình theo beat (`hw/tb/rx/rx_stim.py`).
## 8. Câu hỏi phát sinh khi làm M2 — A2 (RTL TX)

Số Q/R đã đánh lại khi ghép vào `main` (07/12/2026): Q-17 → Q-39, Q-18 → Q-40, R-09 → R-10, R-10 → R-11; ADR-015 → ADR-016.

**Q-39 — Ranh giới `tp_gen` ↔ `tp_trial`/`tp_regs` chưa có trong hợp đồng nào** · A2 nêu, A4 + A0 · trước M3
C1–C6 không mô tả cổng giữa generator và khối trial/thanh ghi (C3 chỉ là phía MAC). A2 đã định nghĩa cổng của
`tp_gen` (`hw/tb/tx/README.md` §Giao diện): cấu hình theo tên thanh ghi `04` §2, xung `trial_start` kèm tham số trial,
`trial_stop`, `gen_busy`, `gen_end_tb`, bộ đếm sống 64 bit, `cnt_clear`. Hai điểm A4 cần biết:
- xung `trial_start` phải đến trước `start_tb` ≥ 100 chu kỳ `txk_clk` (TRIAL_LEAD mặc định ⌈1 µs⌉ là đủ; phần mềm không
  nên đặt nhỏ hơn 1 µs);
- `gen_underrun` (generator thiếu khung khi MAC sẵn sàng; không được xảy ra) chưa có bit trong C2.
Đề xuất: A4 nối theo cổng hiện có; ghi phần này thành một mục của C3 (ADR) nếu A0 muốn khóa lại; thêm
`PORT_STATUS.GEN_UNDERRUN` (bit 8, W1C) qua ADR đổi C2 nếu chủ dự án đồng ý. Không chặn A2.

**Q-40 — Trial dừng đúng lúc SOP đang chờ MAC: hạ `tvalid` hay phát nốt?** · A2 nêu, A4 (adapter) + A0 · trước M3
Khi MAC giữ `tready` = 0 ở SOP và đúng lúc đó hết `DURATION` (hoặc STOP), quy tắc T-8/T-9 nói không sinh seq mới, nên
generator hiện **hạ `tvalid` trước handshake** (khớp mô hình tuyệt đối). AXI4-Stream nói nguồn đã bật `tvalid` thì
phải giữ tới handshake. Trong mô phỏng việc này xảy ra ở 3/800 trial ngẫu nhiên, luôn ở thời điểm dừng; mux đã xử lý
đúng (nhả nguồn). MAC Xilinx thường chỉ lấy mẫu khi `tvalid && tready`, nên có thể vô hại, nhưng cần A4 kiểm với
PG292/PG211.
Phương án: (a) giữ như hiện tại (khớp mô hình); (b) giữ `tvalid` tới handshake: đúng AXIS, nhưng trial có thể phát thêm
một nhóm (1–2 khung) sau `DURATION`, phải sửa mô hình + vector. Đề xuất (a), A4 xác nhận adapter chịu được.

**R-10 — `INJ_DROP_N` = 1 làm mô hình lặp vô hạn.** Mọi seq đều bị drop; mô hình A1 không thoát vòng lặp trong một
chu kỳ, RTL bỏ 2 seq mỗi lần có quyền phát và chạy tiếp. Giảm: phần mềm (A5/A6) từ chối `INJ_*_N` = 1 cho drop; bộ
selftest dùng N lớn (1000, 5003, …).

**R-11 — Chưa có số tài nguyên/timing của đường TX.** Máy agent không có Vivado; Yosys 0.33 cài được không đọc được
SystemVerilog của lõi (package, struct, mảng packed nhiều chiều). Giảm: chủ dự án chạy `hw/syn/ooc_tx.tcl` (cùng Q-06);
đường dài nhất dự kiến ghi ở ADR-016.
