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
**→ 17/12/2026:** phần GEN_UNDERRUN đã xong (Q-45, ADR-017); ADR-016 ACCEPTED. Phần ranh giới cổng `tp_gen` vẫn mở.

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

## 9. Câu hỏi phát sinh khi làm M2 — A4 (RTL tích hợp)

Số Q đã đánh lại khi ghép vào `main` (07/12/2026): Q-20…Q-26 → Q-41…Q-47; nhắc tới Q-17, Q-18 của A2 nay là Q-39, Q-40.

**Q-41 — Tín hiệu bên cạnh của C3 (`02` §8.3) thuộc miền clock nào?** · A4 nêu, A0 xác nhận · không chặn
§8.3 không nói `link_up`, `block_lock`, `speed_act`, `stat_rx_pause` (adapter → lõi) và `speed_req`, `dp_reset`,
`pma_loopback` (lõi → adapter) ở miền nào; mỗi IP đưa ra ở miền khác nhau.
Đề xuất (đã ghi ở đầu `hw/rtl/core/tp_mac_if.sv`, `tp_mac_model` làm theo): lõi coi mọi tín hiệu adapter → lõi là bất
đồng bộ, tự đồng bộ 2 tầng; tín hiệu lõi → adapter là mức tĩnh, adapter tự đồng bộ. `stat_rx_pause` là xung nên nếu
sau này dùng (Q-18 của A3) adapter phải kéo dài hoặc đổi thành bộ đếm. Là làm rõ, không đổi tín hiệu.

**Q-42 — Lõi được rút `tx_tvalid` ở SOP trước handshake không? (trả lời Q-40 của A2)** · A4 nêu, A0 xác nhận · trước M3
Generator hạ `tvalid` khi trial dừng đúng lúc MAC giữ `tready` = 0 ở beat SOP. C3 §8.1 ghi "từ SOP tới `tlast` giữ
liên tục 1"; A4 hiểu "SOP" là chu kỳ handshake beat đầu, nên trước handshake chưa có khung nào bắt đầu.
- `tp_mac_model`: chấp nhận, đếm `sop_withdraw` (không phải lỗi; `STRICT_AXIS = 1` để coi là lỗi).
- Adapter thật: MAC Xilinx lấy dữ liệu khi `tvalid && tready`, nên beat chưa handshake không vào MAC. Chưa đối chiếu
  được với PG292/PG211 bản chủ dự án dùng (không có tài liệu, không có Vivado); A4 ghi kết luận vào adapter khi viết, và
  nếu IP nào không chịu được thì adapter giữ beat SOP lại (một thanh ghi chờ, không làm lệch `tx_ts` vì handshake SOP
  của generator vẫn là chu kỳ MAC nhận).
Đề xuất: phương án (a) của A2 (giữ như hiện tại, khớp mô hình); ghi câu "tính từ handshake SOP" vào `02` §8.1 khi A0
ghép (làm rõ, không đổi tín hiệu).

**Q-43 — Quy tắc từ chối START và khóa cấu hình chưa ghi đủ trong `05` §3** · A4 nêu, A0 xác nhận · không chặn
`tp_regs` đang làm như sau (mọi điểm đều kiểm bằng `hw/tb/int/tb_regs.sv`):
- START bị từ chối (`START_STATUS = REJECTED`, trial không chạy) khi: mặt nạ cổng = 0; IPv6 với `IP_SIZE` < 64; một cổng
  trong mặt nạ đang `DP_RESET`; `TRIAL_LEAD` < `MIN_LEAD_TICKS` (mặc định ⌈1 µs⌉ theo tần số timebase, để generator kịp
  nạp cấu hình, khớp yêu cầu ~100 chu kỳ txk của A2); cấu hình không tới được miền cổng trong `CFG_TIMEOUT_AXIL_CYCLES`
  (2048, ví dụ cổng mất clock).
- Từ START tới khi trial xong, mọi ghi vào thanh ghi cấu hình cổng (kể cả `DP_RESET`) bị bỏ và bật `CFG_ERR`; ghi
  `IP_SIZE` ngoài 46..1600 cũng bật `CFG_ERR`. `TRIAL_ID = 0` bị bỏ qua (0 dành cho learning).
- STOP khi START còn đang chờ cấu hình: hủy luôn, trial không chạy.
- `PORT_CTRL.ENABLE`: hiện chưa có tác dụng gì ngoài mặt nạ cổng của START; A4 giữ nguyên giá trị đọc/ghi.
Đề xuất: A0 ghi các quy tắc này vào `05` §3 (làm rõ hành vi, không đổi bản đồ thanh ghi).

**Q-44 — Mô hình và MAC khác nhau một tick khi bắt đầu giữ nhịp** · A4 nêu, A1 xác nhận · không chặn
`model.tx.run_tx` khởi tạo `mac_credit = wire` ở đầu trial; `tp_mac_model` (và MAC thật) rảnh lâu trước đó nên có thêm
một chu kỳ tín dụng. Ở 100 % tốc độ dây, RTL phát khung thứ 2 trở đi sớm hơn mô hình 1 tick; với trial dừng theo
`DURATION` có thể phát thêm đúng một khung ở cuối (gặp ở DW = 32: 942 so với 941). Mọi byte, thứ tự, bộ đếm RX và
histogram vẫn trùng tuyệt đối. Cosim `hw/tb/top/run_top.py` hiện ghi điểm này là INFO.
Đề xuất: A1 đổi khởi tạo thành `mac_credit = wire + inc` (MAC rảnh) để mô hình khớp từng tick; khi đó cosim bật lại so
`tx_ts` tuyệt đối.

**Q-45 — Thêm bit báo generator thiếu dữ liệu (GEN_UNDERRUN)?** · A2 đề xuất, A4 ủng hộ · cần ADR, chủ dự án duyệt
A2 (`hw/tb/tx/README.md`) đề xuất một cờ báo khi generator không kịp cấp beat cho MAC giữa khung. Trong cosim chưa lần
nào xảy ra (`UNDERRUN 0` cả DW = 8 và 32), nhưng trên board đây là dấu hiệu duy nhất cho thấy số đo tốc độ sai.
Đề xuất: `PORT_STATUS` bit 8 `GEN_UNDERRUN`, W1C, dính tới khi xóa; A4 đã nối sẵn tín hiệu tới `tp_port` (chưa ra thanh
ghi). Là đổi hợp đồng C2 nên phải có ADR và chờ chủ dự án duyệt.
**→ ĐÃ TRẢ LỜI 17/12/2026:** Chủ dự án đồng ý (cùng lúc duyệt ADR-016). ADR-017 ACCEPTED: `PORT_STATUS[8]` GEN_UNDERRUN,
W1C, dính, đặt ở cạnh lên; C2 lên v1.1. Daemon xóa bit trước mỗi lần thử và thêm cảnh báo vào kết quả khi bit bật.

**Q-46 — Kết quả tra PG292 cho Q-01, Q-02 (đổi mode 1G/10G)** · A4 tra, A5 + chủ dự án xác nhận · trước M3
Đã đọc PG292 3.0 trên docs.amd.com (không có Vivado để thử):
- Lõi có tùy chọn "Runtime Switch: 1G/10G" (mặc định). Clock AXIS: `tx_clk_out`/`rx_clk_out` = 156,25 MHz ở 10G 64 bit,
  125 MHz ở 1G. `stat_rx_block_lock` không hợp lệ ở 1G (adapter dùng `stat_rx_status`).
- Chưa thấy cách điều khiển đổi mode trong tài liệu lõi; example design có GPIO `mode_change`, `core_speed`
  (01 = 1G, 10 = 10G) và có thanh ghi `STAT_CORE_SPEED_REG` (0x0180). Adapter `tp_mac_pg292` chỉ chuyển mã
  (`ip_core_speed`, `ip_core_speed_req`); việc đổi thật nằm ở `macdrv/pg292` (A5).
- Ở 1G giao diện có còn 64 bit không: chưa thấy (64 bit × 125 MHz = 8 Gb/s, nên nếu còn 64 bit thì IP phải điều nhịp
  bằng `tready`). Lõi không phụ thuộc vì luôn theo `tready` và đo `PORT_CLK_HZ`.
- Không thấy điều khiển đệm khung ngắn → adapter tự đệm lên 60 B. IP phải đặt `ctl_tx_fcs_ins_enable = 1`,
  `ctl_rx_delete_fcs = 1`.
Cần: chủ dự án tạo IP trong Vivado bản đang dùng, gửi template instantiation (file `.veo`) để A4 khớp tên cổng.

**Q-47 — Kết quả tra PG211 cho Q-03 (40G)** · A4 tra, chủ dự án xác nhận · trước M5
- PG211 mặc định dùng AXIS 128 bit xếp chồng (hai khung chung beat). Có tùy chọn "AXIS 256 bit thường cho 40G"
  (`tdata[255:0]`, `tkeep[31:0]`, `tlast`, `tuser`), PG211 khuyên dùng cho speed grade -1. **Đề xuất chọn tùy chọn
  256 bit**: khớp thẳng C3, adapter `tp_mac_pg211` viết theo cách này. Nếu không dùng được thì phải viết bộ chuyển
  xếp chồng → C3 (thêm việc, R-01).
- Tần số clock AXIS ở 40G 256 bit chưa chắc (bảng trễ PG211 v3.0 ghi 312,5 MHz; 256 bit × 156,25 MHz đã đủ 40 Gb/s).
  Lõi không giả định, nhưng OOC timing (R-01) phải chạy ở tần số thật. Cần template `.veo` và tần số từ Vivado.
- `tready` có thể xuống bất kỳ lúc nào và phải dừng ngay: thanh ghi trong adapter giữ đúng quy tắc AXIS.

## 10. Câu hỏi phát sinh khi làm M2 — A7 (API + CLI)

Số Q đã đánh lại khi ghép vào `main` (07/12/2026): Q-17…Q-22 → Q-48…Q-53.

**Q-48 — Duyệt ADR-015: bổ sung C4 lên v1.1** · chủ dự án · trước khi ghép A7
Cài đặt cần thêm vài thứ `06` §4 chưa ghi: 7 mã lỗi (`conflict`, `too_large`, `locked`, `password_change_required`,
`read_only`, `bad_request`, `internal`), `GET /auth/me`, `DELETE /users/{name}` (CLI `user rm` đã có trong §6.1),
`/tokens` (SEC-07), `/system/tls` (SEC-01), và vài làm rõ (`/tests/current`, `resync` trên WebSocket, JSON Pointer cho
đường dẫn lỗi). Chỉ thêm, không đổi gì đã có. Chi tiết: `docs/adr/ADR-015-c4-bo-sung.md`.
Đề xuất: đồng ý; A7 đã cài đặt và test theo phương án này.
**→ ĐÃ TRẢ LỜI 04/12/2026:** Chủ dự án đồng ý (ADR-015 ACCEPTED); C4 lên v1.1, `06` §4–5 đã cập nhật.

**Q-49 — Ranh giới Go giữa API và engine/daemon chưa có hợp đồng** · A0 · trước M3
C6 chỉ phủ thao tác lớp phần cứng cho engine. API cần gọi engine (bắt đầu, dừng, xác nhận người vận hành, kiểm cấu hình,
ước lượng, danh sách/kết quả, hiệu chuẩn, selftest) và quản lý cổng (đặt IP/MAC, resolve, apply, ping, neighbor).
Đề xuất (đã làm): A7 khai báo interface phía người dùng `api.Engine`, `api.Device`, `api.Network` trong
`sw/internal/api/backend.go` cùng lỗi chuẩn (`ErrBusy`, `ErrNotFound`, `ErrLinkDown`, `ErrHW`, `*ValidationError`);
daemon (A5) viết adapter mỏng nối engine A6 và `device`/`slowpath` vào đó. Có thể coi file này là phần Go của C4.

**Q-50 — Web nằm ở `web/` nhưng `go.mod` ở `sw/`, `go:embed` không với ra ngoài module** · A0, A8 · trước A8
Đề xuất (đã làm): giữ mã web ở `web/` như `02`/CLAUDE.md; gói `sw/internal/webui` nhúng `dist/`, được điền bằng
`go generate ./internal/webui` (chép `../web`, bỏ file ẩn và thư mục `tests/`). `dist/` bị git bỏ qua trừ `.keep`;
chưa đóng gói thì trang gốc báo cách làm, API vẫn chạy. Script build bản phát hành phải chạy `go generate` trước
`go build`. `tput-apimock -webdir ../web` phục vụ thẳng thư mục khi phát triển.

**Q-51 — Thư viện WebSocket (ADR-011: "chọn ở M1") chưa được chọn** · A0 · trước khi ghép A7
Đề xuất (đã làm): không dùng thư viện ngoài; `sw/internal/api/ws` là cài đặt RFC 6455 tối thiểu (~300 dòng, chỉ thư
viện chuẩn) cho server và client tputctl, có test khung phân mảnh, ping/pong, close, mask, giới hạn kích thước. Ít phụ
thuộc hơn và không phải vendor thêm. Nếu muốn dùng thư viện thì cần ADR và chỉ phải thay gói này.

**Q-52 — Cho engine (A6): định dạng đường dẫn lỗi và nội dung mẫu có sẵn** · A6 xác nhận · trước M2 E2E-2b
- `api.Engine.Validate` nên trả đường dẫn JSON Pointer tương đối trong cấu hình (`/rate/start`); kho cấu hình thêm tiền
  tố `/config`. Dạng chấm (`rate.start`) cũng được đổi tự động.
- 7 mẫu chỉ đọc (`sw/internal/configstore/templates/*.json`, một cho mỗi mode, theo mặc định `rfc2544` của `05` §1) được
  viết theo tên trường của `05` §1 khi chưa có `schema/test_config.schema.json`. Khi engine có, `Store.CheckBuiltins`
  phải trả rỗng; A0 nên đưa vào E2E-2b. Sai tên trường thì A7 sửa mẫu.

**Q-53 — Cho daemon (A5): áp địa chỉ eth0 và đặt lại mật khẩu qua console** · A0 phân công · trước M4
- `PUT /system/network` hiện chỉ lưu file (`api.FileNetwork`); cổng nghe/HTTP có hiệu lực khi daemon khởi động lại.
  Áp địa chỉ `eth0` ngay cần hook `FileNetwork.Apply` (netlink) — chưa ai được giao trong `07`. Đề xuất: A5 viết hook
  này cùng cmd/tputd.
- SEC-11: `auth.Store.ResetAdmin` đã có; cần lệnh `tputd --reset-admin-password` (A5, cmd/tputd). Trên thiết bị, root
  cũng làm được bằng `tputctl user passwd admin` qua socket Unix.
**→ Một phần (A0, 07/12/2026):** `tputd -reset-admin-password` đã có (in mật khẩu mới, bắt đổi ở lần đăng nhập đầu).
Hook áp địa chỉ `eth0` vẫn chưa làm.

## 11. Câu hỏi phát sinh khi làm M2 — A8 (web)

**Q-54 — Dữ liệu (`data`) của từng loại sự kiện WebSocket chưa có trong hợp đồng C4** · A0, A7, A6 · trước M3
`06` §5 và `schema/openapi.yaml` chỉ liệt kê `type`; `data` là `object` tự do. Web cần vài trường để hiện trạng thái tức
thời (kích thước, pha, mức tải, số đếm tạm, kiểu reset và thời gian chờ của `operator_action`). Bản giả `apitest` và
engine A6 hiện khác nhau: ví dụ `trial_started.rate_pct` là số ở bản giả nhưng là map theo chiều ở engine,
`trial_progress.tx_pkts` là số ở bản giả nhưng là map theo cổng ở engine.
Đề xuất: ghi `data` của mỗi `type` vào C4 (một ADR, lên v1.2), theo đúng những gì engine A6 đang phát, và sửa bản giả
cho khớp. Trong lúc chờ, web (A8) đọc mềm dẻo cả hai dạng (`web/js/events.js`: `sumMaybe`, `rateText`) và **chỉ dùng sự
kiện để báo tức thời**; mọi số liệu kết luận lấy từ `GET /tests/current` / `GET /tests/{id}` (C5), không từ sự kiện.

**Q-55 — Playwright cho test trình duyệt của web** · A0 / chủ dự án xác nhận · trước khi ghép A8
`07` ghi A8 test bằng Playwright, nhưng ADR-011 không liệt kê thư viện test JS. Đề xuất (đã làm): Playwright chỉ là
công cụ test, không nằm trong web chạy trên máy đo, không vendor vào repo; CI (`a8-web.yml`) cài `playwright` bản cố
định vào thư mục tạm. Test đơn vị JS dùng `node --test` (có sẵn trong Node), không thêm thư viện. Nếu cần chính thức thì
bổ sung một dòng vào ADR-011.

**Q-56 — Test web chạy với `tput-apimock`, chưa với `tputd -sim`** · A0 · ở E2E-2b
`07` ghi A8 chạy với `tputd -sim`; daemon đó đang được nối ở luồng khác nên A8 tự kiểm với `tput-apimock` (API thật
của A7 trên engine/thiết bị giả). Bộ kiểm hợp lệ của bản giả đơn giản hơn engine thật (ví dụ không bắt `trial_s = 0`),
và kết quả giả không có số liệu, nên trang kết quả được kiểm bằng các `schema/examples/result.*.json` (C5) cho đủ 9 mẫu.
Đề xuất: khi có `tputd -sim`, chạy lại `web/tests/e2e/run.mjs` với nó trong E2E-2b (harness chỉ cần đổi lệnh khởi
động server, xem `web/README.md`).
**→ ĐÃ LÀM 07/12/2026:** `SERVER=tputd node web/tests/e2e/run.mjs` chạy 11/11 với `tputd -sim` (CI `a8-web.yml` chạy cả
hai server). Phát hiện khi chạy: `POST /tests/validate` của tputd trả đường dẫn lỗi dạng chấm (`rate.start`) thay vì JSON
Pointer (`/rate/start`) như C4 v1.1 quy định; web đã tự đổi cả hai dạng (`configmodel.fieldKey`), nhưng API nên chuẩn
hóa ở phía daemon (tputctl và client khác cũng cần).

## 12. Câu hỏi phát sinh khi ghép tputd và chạy E2E-2b — A0

Báo cáo: `docs/gates/E2E-2b_REPORT.md`.

**Q-57 — Giờ trong kết quả ở chế độ mô phỏng chạy nhanh 1000 lần** · A5, A6 · trước khi web hiển thị lịch sử
Engine dùng chung đồng hồ với `sim` (bắt buộc, vì độ dài trial, drain, chờ ổn định tính theo đồng hồ đó), nên
`started_at`, `finished_at` và id bài đo ở `tputd -sim` chạy trước giờ thật (một bài 10 phút mô phỏng ghi kết thúc 10
phút sau dù chỉ mất 0,6 s). Kết quả có `simulated: true`. Trên board không bị.
Đề xuất: chấp nhận cho mô phỏng; web không coi giờ "trong tương lai" là lỗi. Nếu muốn đúng giờ thật thì engine tách
đồng hồ đo (Sleep/After) khỏi đồng hồ ghi giờ (Now cho nhãn thời gian), sửa trong A6.

**Q-58 — Ba chi tiết của mô hình `sim`** · A5 · không chặn
- Latency: `lat_min_ns` = `lat_max_ns` = 3 001,6 ns nhưng `lat_avg_ns` = 3 000 ns (min lớn hơn trung bình), do min/max
  làm tròn lên một tick 6,4 ns còn tổng thì không. Phần cứng thật không thể như vậy. Đề xuất: làm tròn cùng một kiểu.
- Hiệu chuẩn: `sim` không có trạng thái "cáp thẳng", nên `tputctl calibrate` đo cả độ trễ DUT (offset 3 001,6 ns) và sau
  đó latency mô phỏng ra ≈ 0. Đề xuất: hiệu chuẩn ở `sim` coi như cáp thẳng (bỏ DUT), hoặc ghi rõ trong hướng dẫn.
- Ngay sau khởi động `speed_source` là `probe` dù EEPROM module đọc được; chỉ thành `eeprom` sau một lần
  `port speed auto`. Đề xuất: lúc khởi động cũng chọn nguồn theo EEPROM như khi đặt `auto`.

**R-12 — `GET /status` sao chép toàn bộ kết quả đang chạy mỗi lần gọi** · A6
`engine.Service.Current` gọi `Engine.Snapshot`, sao chép sâu cả kết quả (qua JSON) chỉ để lấy id/tên/trạng thái. Đo
bằng pprof khi test E2E hỏi `/status` mỗi 20 ms: khoảng một nửa CPU của cả tiến trình nằm ở `Snapshot`/`cloneResult`.
Ở `sim` (thời gian nhanh 1000 lần) mỗi ms engine chậm đi là 1 s mô phỏng; trên board không sai kết quả nhưng tốn CPU
A53 khi kết quả lớn và web hỏi thường xuyên. Giảm tạm: test E2E hỏi mỗi 100 ms.
Đề xuất: Service giữ sẵn `result.Entry` của bài đang chạy, cập nhật ở `onUpdate`.
