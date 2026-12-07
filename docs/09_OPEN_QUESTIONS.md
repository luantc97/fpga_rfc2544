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
