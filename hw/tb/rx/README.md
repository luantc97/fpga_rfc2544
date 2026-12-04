# hw/tb/rx — kiểm `tp_rx` (A3)

Trình mô phỏng: **Verilator 5.020** (mã nguồn mở, `apt install verilator` trên Ubuntu 24.04), chạy testbench SystemVerilog
với `--timing`. Python 3 chỉ dùng thư viện chuẩn và mô hình `model/` của A1.

```
make -C hw/tb/rx            # lint -Wall cả hai DW + mọi kịch bản, cả DW = 8 và DW = 32 (~1–2 phút)
make -C hw/tb/rx lint
python3 hw/tb/rx/rx_stim.py --dw 32 --only rx_seq_wrap --keep    # một kịch bản, giữ file ở build/run/
```

## Cách kiểm

`rx_stim.py` dựng file lệnh (cấu hình → CLEAR → các khung → SNAPSHOT), chạy `tb_rx` (build riêng cho DW = 8 và 32),
đọc mọi bộ đếm qua cổng đọc shadow của `tp_rx` và khung ra slow RX, rồi so **tuyệt đối** với kỳ vọng:

| Kịch bản | Kỳ vọng từ | Nội dung |
|---|---|---|
| `vec_<tên>` | JSON trong `vectors/` | Mọi vector `rx` và `e2e` của A1, gồm mọi biến thể `CLS_TO_LINUX` (64 tổ hợp ở `rx_foreign_v4`); vector golden V4-64-A, V6-64-A qua RX. Beat liền nhau: gói nhỏ nhất liền nhau, ở DW = 32 là 1 gói / 2 chu kỳ |
| `vec_<tên>_gap` | như trên | Như trên với `rx_tvalid` ngắt quãng ngẫu nhiên 30 % trong và giữa khung |
| `rand_0…5` | mô hình A1 | Mỗi kịch bản 3 đoạn × 400 khung, cấu hình ngẫu nhiên (v4/v6, mask, multicast, `SEQ_START` gần quay vòng, `trial_id`, `HIST_OFFSET/SHIFT`): gói test với gap/dup/late/late_old/seq ngẫu nhiên, latency âm/0/lớn/vượt 2³², stale, learning, broadcast, gói test bị lật bit/cắt/nối, lỗi FCS, mọi loại gói lạ, khung rác 1…120 B; CLEAR giữa các đoạn; chụp giữa dòng gói và kiểm bất biến nguyên tử |
| `midclear` | mô hình A1 trên các khung sau điểm cắt | 40 đoạn gói nhỏ nhất liền nhau, CLEAR rơi vào chu kỳ ngẫu nhiên giữa dòng |
| `slow_overflow` | mô hình dung lượng theo beat | `SLOW_BYTES` = 1024, `tready` = 0 tới khi tràn (có trường hợp hết chỗ đúng ở beat cuối), xả và so nội dung, rồi dòng khung Linux với `tready` ngẫu nhiên: không treo, không mất, không đứt `tvalid` giữa khung |

Testbench còn tự kiểm: `slow_tvalid` không đứt giữa khung; checker không nhận hai gói test liền nhau.

## Độ nhạy của test

Đã cố ý cài 12 lỗi nhỏ vào RTL (đảo thứ tự PAUSE/MAC, lệch biên payload, lệch cửa sổ bitmap, `>` thành `>=` ở `iat_max`,
bỏ forwarding CLEAR, bỏ xóa trạng thái seq, chụp shadow sớm một tầng, `rx_tb` lấy sai chu kỳ, bỏ kiểm tràn ở beat cuối,
bỏ kiểm độ dài test header, tính latency cho cả gói dup…): mọi lỗi đều làm test FAIL, trừ một lỗi tương đương về logic
(`q > 61` ↔ `q > 62` ở bin cuối histogram cho cùng kết quả).
