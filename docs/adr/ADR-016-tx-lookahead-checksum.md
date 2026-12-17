# ADR-016 — Generator TX: lập kế hoạch chạy trước, checksum cuối tính ở chu kỳ SOP

Trạng thái: ACCEPTED (17/12/2026, chủ dự án duyệt; đề xuất 04/12/2026, A2) · Hợp đồng bị ảnh hưởng: không (thiết kế bên trong A2, theo yêu cầu `02` §3.1
"do agent RTL TX chọn và ghi ADR")

## Bối cảnh
- Ở `DW` = 32, checksum UDP nằm ở beat 1, nên phải có ngay chu kỳ sau SOP; `tx_ts` (beat 1 v4, beat 2 v6) phải bằng
  đúng `ts` dùng tính checksum và lệch hằng số ≤ 1 tick so với handshake SOP (REQ-024).
- Generator không được là bên giới hạn ở 100 % với mọi kích thước (REQ-022), kể cả khi chèn lỗi dày; khung nhỏ nhất ở
  `DW` = 32 chỉ 2 beat, tức một khung mới mỗi 2 chu kỳ.
- Quy tắc T-3…T-10 (`02` §4.3): seq chỉ được sinh ở chu kỳ có quyền phát; drop không tốn thời gian; dup/reorder phát
  nốt sau khi dừng; broadcast chèn theo số seq đã sinh.

## Quyết định
1. **Ba tầng nối bằng FIFO**: `tp_gen_plan` (kế hoạch seq + chèn lỗi + broadcast) → `tp_gen_build` (checksum từng
   phần) → FIFO 8 mục → emitter.
2. **Nhóm = một lần `emit_one_seq` của mô hình.** Kế hoạch lập trước nhóm kế tiếp (tới 3 seq, 4 khung); emitter chỉ
   chốt bộ đếm của nhóm (`tx_pkts`, `inj_*`) ở chu kỳ có quyền phát. Kế hoạch dư khi trial dừng bị bỏ.
3. **Chèn lỗi theo giá trị seq** bằng bộ đếm modulo (không chia mỗi chu kỳ); `SEQ_START mod N` tính bằng phép chia
   tuần tự 32 chu kỳ lúc bắt đầu trial. Seq quay về 0 thì phần dư về 0.
4. **Build 32 byte payload mỗi chu kỳ** ở cả hai `DW` (4 bước xorshift nối tiếp, cộng 16 word 16 bit), đường ống 5
   tầng, không chu kỳ rỗng giữa các mục. Gói 1600 B build trong 49 chu kỳ, luôn ngắn hơn thời gian phát chính gói đó, và
   gói đầu kịp trong `TRIAL_LEAD` mặc định.
5. **Checksum cuối tính ở chính chu kỳ handshake SOP**: `bù(partial + 4 word của tb_now)` ghi vào thanh ghi cùng lúc
   với `tx_ts ← tb_now`. Hai giá trị đến từ cùng một mẫu `tb_now` nên luôn bằng nhau; lệch so với SOP = 0 tick.
   Không cần tính trước nhiều ứng viên `ts`.
6. Payload ở emitter: giữ trạng thái xorshift, mỗi beat `DW/8` bước, ghép với phần cuối beat trước theo độ lệch cố định
   (`58 mod DW`, `78 mod DW`); corrupt lật bit 0 của byte payload đầu ngay trên bus.

## Hệ quả
- Đã kiểm bằng mô phỏng (Verilator): mọi `ip_size` 46…1600 / 64…1600 ở 100 %, cả hai `DW`, trùng mô hình từng chu kỳ,
  `gen_underrun` = 0 (`hw/tb/tx/PROGRESS.md`).
- Yêu cầu với A4: xung `trial_start` phải đến trước `start_tb` ≥ 100 chu kỳ `txk_clk` (`hw/tb/tx/README.md`).
- Đường tổ hợp dài nhất dự kiến: `tb_now` → cộng 5 số 16 bit + gập → thanh ghi checksum; và trạng thái xorshift → 4
  bước → tdata. Chưa có số timing thật (cần Vivado, Q-06).
- Tài nguyên tăng ở `DW` = 32 do mux header 78 B và 4 bước xorshift ở cả builder lẫn emitter.

## Phương án đã cân nhắc
- Tính trước checksum cho vài giá trị `ts` ứng viên (ts, ts+1, …): phức tạp hơn, vẫn phải chọn theo chu kỳ SOP thật
  khi MAC giữ `tready` = 0 nhiều chu kỳ.
- Checksum cộng một chu kỳ sau SOP (beat 1 đợi): làm chậm 1 chu kỳ mỗi khung ở `DW` = 32, vi phạm REQ-022.
- Builder chỉ 8 B/chu kỳ ở `DW` = 8: gói 1600 B cần ~195 chu kỳ, không kịp `TRIAL_LEAD` mặc định 157 tick.
