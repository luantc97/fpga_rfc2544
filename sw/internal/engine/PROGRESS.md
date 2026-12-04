# PROGRESS — A6 (engine, kết quả, schema C5, tools/ref, tools/plot) · M1 + M2

Cập nhật 2026-12-04.

## Điều kiện xong (`07` §3, A6)

| Điều kiện | Trạng thái | Bằng chứng |
|---|---|---|
| Trùng `tools/ref` trên ≥ 200 cấu hình ngẫu nhiên (seed cố định), gồm mọi trạng thái/cờ | Đạt: 240 cấu hình, trùng từng lần thử, kết luận, cờ, kết quả mode | `engine/ref_test.go` (đọc `tools/ref/testdata/{cases,expected}.json`; test khẳng định đủ 7 trạng thái và mọi cờ đều xuất hiện) |
| Mỗi mode đúng giá trị mô hình DUT | Đạt với thiết bị giả của engine (`engine/fakehw`) | `modes_test.go`, `engine_test.go`: throughput tuyến tính/nhị phân, latency, frame loss, back-to-back, recovery, reset, burst, broadcast, lỗi giữa chừng |
| JSON hợp lệ schema | Đạt | `schema/examples/` (9 bài, sinh bởi `UPDATE_EXAMPLES=1 go test`), `tools/ref/tests/test_ref.py` kiểm bằng `jsonschema` |
| Kiểm nhất quán phát hiện kết quả bị sửa | Đạt | `check_test.go`: sửa số đếm, pass, latency, kết luận, kết quả mode, summary đều bị bắt |

Kiểm thêm: bộ kiểm cấu hình Go cho cùng kết quả hợp lệ/không hợp lệ với JSON Schema + ràng buộc chéo trên 801 cấu hình
(`result/corpus_test.go`, `tools/ref/gen_corpus.py`); `go test -race` sạch; độ phủ engine 86,9 %, result 87,5 %;
`tools/plot` vẽ 4 biểu đồ `06` §3.3 cho cả 9 ví dụ.

## Giao diện cho A7

`engine.Service` (`service.go`) có đủ thao tác mà `api.Engine` cần: `Validate`, `Start`, `Current`, `Abort`,
`OperatorAck`, `ListResults`, `Result`, `ResultFile`, `DeleteResult`, `Calibration`, `RunCalibration`, `Selftest`; lỗi
`ErrBusy`, `ErrNotFound`, `ErrLinkDown`, `ErrHW`, `*result.ConfigErrors`. Bộ chuyển sang `api.Engine` chưa viết (đặt ở
phía API hoặc `cmd/tputd` khi hai nhánh đã ghép), chỉ là ánh xạ kiểu.

## Chưa kiểm

- Chưa chạy với bản giả sản phẩm `internal/sim` của A5 (chưa ghép vào main); làm sau khi A5 ghép.
- Chưa chạy với phần cứng thật (M4).
- `Estimate` là cận trên, chưa so với thời gian chạy thật.

## Câu hỏi đã nêu

Q-30…Q-38 trong `docs/09` §5.
