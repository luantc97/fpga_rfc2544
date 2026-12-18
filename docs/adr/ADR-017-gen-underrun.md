# ADR-017 — Bit `PORT_STATUS.GEN_UNDERRUN`: báo generator thiếu khung (C2 v1.0 → v1.1)

Trạng thái: ACCEPTED (17/12/2026, chủ dự án duyệt, Q-45) · Ngày: 2026-12-17 · Hợp đồng bị ảnh hưởng: C2 (v1.0 → v1.1) ·
Agent bị ảnh hưởng: A4 (chủ C2, `tp_regs`/`tp_top`), A2 (nguồn tín hiệu, không đổi mã), A5 (`port`, `device`, `sim`),
A6 (nhận cảnh báo qua `TrialCounters.Warnings`, không đổi mã)

## Bối cảnh
- Generator TX (`tp_gen`, ADR-016) có tín hiệu `gen_underrun`: dính, xóa ở `trial_start`, bằng 1 khi có chu kỳ MAC sẵn
  sàng nhận (`tready`) mà generator chưa có khung. Thiết kế bảo đảm việc này không xảy ra (REQ-022, AC-03); mô phỏng chưa
  lần nào thấy.
- Nếu trên board nó vẫn xảy ra (clock, timing, cấu hình lạ), tốc độ phát thật thấp hơn tốc độ đặt mà bộ đếm không cho biết,
  nên số đo throughput của lần thử đó sai một cách âm thầm. Đây là dấu hiệu duy nhất để phát hiện.
- C2 v1.0 chưa có bit cho tín hiệu này (Q-39, Q-45); A4 đã nối nó tới `tp_port`/`tp_top` làm cổng gỡ lỗi.

## Quyết định
1. `PORT_STATUS` (cổng k, +0x004) thêm `[8]` **GEN_UNDERRUN**, kiểu W1C, dính tới khi phần mềm ghi 1 để xóa. Các bit cũ
   giữ nguyên. C2 lên **v1.1** (`regs/tp_regs.yaml` `version: "1.1"`).
2. RTL (`tp_regs`): đồng bộ `gen_underrun` sang miền AXI-Lite cùng các bit trạng thái khác, **đặt bit ở cạnh lên**. Vì
   `tp_gen` giữ mức 1 tới `trial_start` kế tiếp, xóa bằng W1C xong thì bit không tự bật lại do cùng một lần thiếu khung;
   lần thử sau thiếu khung lại thì bật lại. Cạnh lên trùng chu kỳ với W1C thì cạnh lên thắng (không mất sự kiện). W1C cần
   byte enable 1 (`WSTRB[1]`).
3. Phần mềm (A5): xóa GEN_UNDERRUN cả hai cổng trước mỗi lần thử (cùng lúc CLEAR bộ đếm), đọc lại sau snapshot; bit bằng 1
   thì thêm cảnh báo vào `TrialCounters.Warnings` (`device.WarnGenUnderrun`). Engine đã ghi mọi cảnh báo này thành sự kiện
   `warning` trong bản ghi lần thử và phát ra WebSocket, nên C4, C5, C6 không đổi.
4. Mô phỏng phần mềm (`internal/sim`) có bit này và tùy chọn giả lỗi `Options.GenUnderrun` để test.

## Hệ quả
- Phần mềm sinh theo C2 v1.1 đọc được bitstream v1.0: bit 8 luôn 0 (trước đây là bit dự trữ đọc 0), nên không báo nhầm.
- Mã Go/C/SV sinh lại từ YAML; `Info.RegsContract` báo "1.1".
- Lần thử có GEN_UNDERRUN chỉ được **cảnh báo**, chưa tự đánh `invalid`. Nếu sau khi lên board thấy bit này bật, nên mở
  ADR mới để `05` §5 coi đó là lần thử `invalid` (đổi luật chấm, đụng C5).
- Kiểm: `hw/tb/int/tb_regs.sv` mục 13 (dính, W1C, byte enable, cạnh lên); cosim top đọc bit qua AXI-Lite ở cuối mỗi lượt
  chạy, phải bằng 0; `sw/internal/sim` `TestGenUnderrunWarning`.

## Phương án đã cân nhắc
- Bit chỉ phản ánh mức `gen_underrun` (không dính riêng): W1C vô nghĩa, và phần mềm đọc sau khi lần thử kế tiếp bắt đầu sẽ
  mất thông tin.
- Đánh `invalid` ngay: an toàn hơn cho kết quả nhưng đổi luật chấm (C5) cho một việc chưa từng xảy ra; để sau khi có số
  liệu board.
- Bộ đếm số chu kỳ thiếu khung thay cho một bit: nhiều thông tin hơn nhưng tốn thanh ghi shadow 64 bit; một bit đủ để biết
  số đo có tin được không.
