# 08 — Tiêu chí nghiệm thu

Mỗi AC có: nội dung, môi trường, ngưỡng đạt, REQ được phủ. Môi trường: **SIM** mô phỏng, **SW** phần mềm (HAL giả /
mô hình DUT), **OOC** synth/impl không board, **HW** board. Cột "Bản": C chung, 10, 40.
AC chỉ "đạt" khi có bằng chứng tái lập được (lệnh, log, file). AC có phần HW chỉ đạt khi phần HW đã chạy thật.

Bộ kích thước chuẩn: `S = {46 (chỉ v4), 64, 128, 256, 512, 1024, 1500, 1600}` (`ip_size`).

| AC | Bản | Nội dung | Môi trường | Ngưỡng đạt | REQ |
|---|---|---|---|---|---|
| AC-01 | 10, 40 | Build và tài nguyên | OOC + HW | Bitstream tái lập bằng một script; WNS ≥ 0, WHS ≥ 0 mọi miền; `report_cdc` 0 đường chưa ràng buộc; không cảnh báo 18-540; URAM = 0 ở lõi; tài nguyên ≤ 50 % chip của bản đó | 001–006 |
| AC-02 | C | Bit-exact với mô hình | SIM | Mọi vector A1 (TX và RX) khớp 100 % ở `DW` = 8 và 32; cosim `tp_top` khớp bộ đếm mô hình | 003, 020, 025–027, 040–046 |
| AC-03 | C | Generator không là bên giới hạn | SIM | Ở 100 % với `tp_mac_model`, 0 chu kỳ rỗng do generator, mọi `ip_size` 46…1600 (v4) và 64…1600 (v6), cả hai `DW` | 021, 022 |
| AC-04 | 10 | Line rate 10G | HW, cáp thẳng | `bidir`, 100 %, mọi `ip_size` ∈ S, v4 và v6, 60 s: `lost = 0`, `payload_err = 0`, `rx_err = 0`; pps lệch ≤ 0,01 % so với `03` §7 (sau khi bù ppm đo được) | 010, 012–014, 022, 051, 052 |
| AC-05 | 10 | Line rate 1G | HW, cáp thẳng | Như AC-04 ở mode 1G | 010, 016 |
| AC-06 | 40 | Line rate 40G | HW, cáp thẳng | Như AC-04 ở 40G; với kích thước bị giới hạn bởi giao diện MAC (`03` §7.1), đạt mức tối đa phần mềm báo và kết quả có cờ `mac_limited` | 011, 022 |
| AC-07 | C | Độ chính xác tốc độ | SIM + HW | Ở 1, 10, 33,333, 50, 99 % với 64 và 1500 B, đo trên 10 s: sai số pps ≤ 0,01 % | 023 |
| AC-08 | C | Phát hiện mất/lỗi (selftest) | SIM + HW | Chèn đồng thời drop 1/1000, dup 1/5003, reorder 1/7001, corrupt 1/2999 ở 100 %, `ip_size` 128 và 1500, v4 và v6: `lost = inj_drop + inj_corrupt`, `dup = inj_dup`, `late = inj_reorder`, `payload_err = inj_corrupt`, khớp tuyệt đối; cả bốn bộ đếm `inj_*` > 0 | 015, 028, 042 |
| AC-09 | C | Latency, jitter, histogram | SIM + HW | SIM: latency đúng ±2 tick so với trễ mô hình. HW: 10 lần lặp 10 % × 512: độ lệch chuẩn `lat_avg` ≤ 2 tick; mọi lần `Σhist = rx_good`, `lat_count = rx_good`, `min ≤ avg ≤ max` | 024, 043–045, 050 |
| AC-10 | C | Seq quay vòng | SIM | Với `SEQ_START = 2³² − 1000`, trial 10⁴ gói có mất/đảo/trùng chèn qua điểm quay vòng: bộ đếm khớp mô hình | 042 |
| AC-11 | C | Slow path | SW + HW | (a) resolve v4/v6 hai chiều < 1 s; (b) ping v4/v6; (c) trong lúc `bidir` 100 % × khung nhỏ nhất: flush neighbor phía nhận → resolve lại < 1 s và lần thử vẫn `lost = 0`; (d) `slow_tx_pkts > 0` trong lần thử đó | 029, 060–066 |
| AC-12 | C | Classifier và mask | SIM + HW | SIM: mỗi loại `02` §4.1 đếm đúng, đúng đích, mọi tổ hợp mask. HW: gói tự dựng từ TAP cho từng loại → bộ đếm đúng; bật mask `wrong_port` → thấy trong tcpdump; FIFO đầy → `slow_rx_overflow` tăng, không treo | 041, 047 |
| AC-13 | 10 | Đổi mode 1G/10G | SIM + HW | SIM: trình tự `02` §6, từ chối khi bận. HW: auto-detect đúng với module 10G và module 1G (hoặc thử 10G→1G nếu board không nối I2C); ghi đè tay; sau đổi mode `LINE_RATE_MBPS`, `PORT_CLK_HZ`, `TX_CLK_MEAS_HZ` đúng; một bài đo sau đổi mode đạt AC-04/05 | 016–019 |
| AC-14 | C | Thuật toán throughput | SW | Engine trùng `tools/ref` trên ≥ 200 cấu hình ngẫu nhiên (seed cố định), gồm `bidir`, một chiều, linear/binary, có/không `step_fine`, mọi trạng thái và cờ, link down, neighbor đổi | 070, 071, 074, 077, 078 |
| AC-15 | C | Các mode RFC 2544 | SW + SIM | Mỗi mode `05` §6 với mô hình DUT: đúng giá trị mô hình, đúng điều kiện dừng, đúng trạng thái đặc biệt. SIM: `tx_pkts = PKT_LIMIT` chính xác; `phase2_tb = start_tb + PHASE2` ± 1 gói; DUT ngừng trong T → `iat_max = T` ± 1 khoảng gói; đầu chùm đúng `start_tb + k·BURST_PERIOD` ± 1 chu kỳ; `bcast_tx = ⌊tx_pkts / BCAST_N⌋` ± 1, `bcast_rx` không ảnh hưởng seq/latency | 030–033, 048, 072, 073 |
| AC-16 | C | Bài reset có người vận hành | SW + HW | Luồng `operator_action` → ack qua API, CLI và web chạy hết; kết quả có A, B; `skip` và timeout đúng trạng thái | 073 |
| AC-17 | C | Kết quả | SW + HW | Mọi JSON hợp lệ schema; CSV đúng cột; kiểm nhất quán tái tạo đúng mọi kết luận và phát hiện sửa tay; 4 biểu đồ vẽ được từ kết quả thật và file mẫu | 080, 085, 086 |
| AC-18 | C | API và CLI | SW + HW | Test tích hợp mọi endpoint `06` §4 (gồm 401/403/409); WebSocket phát đủ loại sự kiện trong một bài đo thật và lấy bù theo `seq`; mọi lệnh CLI chạy được, có `--output json` | 081, 082 |
| AC-19 | C | Web | SW + HW | Test trình duyệt tự động mọi màn hình `06` §6.2 trên `tputd -sim`; trên board: tạo, chạy, theo dõi, abort, xem kết quả một bài đo từ trình duyệt qua `eth0`; không tải tài nguyên ngoài | 083 |
| AC-20 | C | Bảo mật | SW + HW | SEC-01…11 (`06` §7) mỗi mục một test; quét cổng từ mạng đo (p1/p2) không thấy dịch vụ nào của daemon | 008, 084 |
| AC-21 | C | Hiệu chuẩn | HW | Sau hiệu chuẩn, cáp thẳng: `lat_cal_min` ∈ [−2, +2] tick mọi kích thước, mỗi mode cổng; đổi bitstream → cảnh báo hiệu chuẩn cũ | 075 |
| AC-22 | C | Độ bền | HW | 24 giờ lặp bài đo đầy đủ (S, bidir, 30 s): không `anomaly`/`invalid` ngoài dự kiến; RSS daemon tăng ≤ 10 % (mốc lấy sau khi vòng sự kiện đầy); rút/cắm cáp giữa chừng đúng `05` §5; abort giữa chừng → bài sau chạy bình thường | 074, 076 |
| AC-23 | C | Tái lập và tài liệu | — | Người khác clone repo, làm theo tài liệu build, ra bitstream và binary chạy được; REGISTER_MAP sinh tự động khớp RTL; `regress-quick` < 10 phút; mọi mô phỏng chạy ở hai `DW` | 007, 090–093 |
| AC-24 | C | Đo qua DUT thật (tham khảo) | HW + DUT | Với một DUT do chủ dự án chọn (Q-10): bài throughput RFC hoàn thành, kết quả hợp lý và lặp lại được (2 lần chênh ≤ 1 bước phân giải) | 071 |
| AC-25 | C | Cấu hình bài đo đã lưu | SW + HW | Qua API, CLI và web: lưu, liệt kê, sửa, đổi tên, xóa; tải về rồi tải lên lại (trên cùng máy và máy khác) cho ra cấu hình giống hệt và chạy được; file sai schema/ràng buộc bị từ chối với mọi lỗi kèm đường dẫn trường và không được lưu; trùng tên xử lý đúng `on_conflict`; chạy bài đo bằng `config_id` | 087 |

Ghi chú:
- AC-04 là AC phần cứng quan trọng nhất của bản 10G; không đạt AC-04 thì chưa chuyển sang M5.
- Sai số ở AC-07 bị giới hạn bởi dao động của board: ghi ppm đo được bằng cách so `TB_FREQ_HZ` danh định với đồng hồ của
  PS trong 60 s.
- A0 giữ `docs/TRACEABILITY.md` (REQ → AC → test/bằng chứng) từ M1; mọi REQ phải có ít nhất một AC.
