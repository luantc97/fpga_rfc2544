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
