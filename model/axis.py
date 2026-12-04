"""Chuyển khung ↔ beat AXI4-Stream theo C1/C3 và đọc/ghi file vector (03 §6).

Quy ước: byte 0 của khung ở `tdata[7:0]`. Trong file vector, `tdata` in theo thứ tự byte của khung (byte 0 bên trái),
giống vector chuẩn trong tài liệu; beat cuối chỉ in các byte hợp lệ. `tkeep` in hex (bit i = byte i hợp lệ).
"""

from __future__ import annotations

from dataclasses import dataclass


@dataclass(frozen=True)
class Beat:
    data: bytes  # chỉ các byte hợp lệ (len = popcount(tkeep))
    tkeep: int
    tlast: bool
    tuser: bool = False

    def tdata_int(self, dw: int) -> int:
        """Giá trị bus `tdata` (8·DW bit), byte không hợp lệ = 0."""
        return int.from_bytes(self.data.ljust(dw, b"\x00"), "little")


def frame_to_beats(frame: bytes, dw: int, err: bool = False) -> list[Beat]:
    if dw not in (8, 32):
        raise ValueError("DW phải là 8 hoặc 32")
    if not frame:
        raise ValueError("khung rỗng")
    beats = []
    for off in range(0, len(frame), dw):
        chunk = frame[off : off + dw]
        last = off + dw >= len(frame)
        beats.append(Beat(chunk, (1 << len(chunk)) - 1, last, err and last))
    return beats


def beats_to_frame(beats: list[Beat]) -> tuple[bytes, bool]:
    """Ghép beat thành khung; trả (khung, cờ lỗi tuser ở beat cuối)."""
    data = b"".join(b.data for b in beats)
    if not beats or not beats[-1].tlast:
        raise ValueError("thiếu tlast")
    return data, beats[-1].tuser


def format_beat(beat: Beat, dw: int) -> str:
    hexdata = " ".join(f"{x:02x}" for x in beat.data)
    width = (dw + 3) // 4
    return f"{hexdata} | {beat.tkeep:0{width}x} {int(beat.tlast)} {int(beat.tuser)}"


def format_frame_lines(frame: bytes, dw: int) -> list[str]:
    """Dạng in như vector chuẩn trong tài liệu: ` i: xx xx ...` (chỉ tdata)."""
    return [f"{i:2d}: " + " ".join(f"{x:02x}" for x in b.data) for i, b in enumerate(frame_to_beats(frame, dw))]


def write_beats(path, frames: list[tuple[bytes, bool]], dw: int) -> None:
    """Ghi file `.axis`: mỗi dòng một beat `tdata | tkeep tlast tuser`. Dòng `#` là chú thích."""
    with open(path, "w", encoding="utf-8") as f:
        f.write(f"# DW={dw} frames={len(frames)} format: tdata(byte0 trái) | tkeep tlast tuser\n")
        for idx, (frame, err) in enumerate(frames):
            f.write(f"# frame {idx} len={len(frame)}\n")
            for b in frame_to_beats(frame, dw, err):
                f.write(format_beat(b, dw) + "\n")


def read_beats(path) -> list[Beat]:
    beats = []
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            data_s, ctl = line.split("|")
            keep_s, last_s, user_s = ctl.split()
            data = bytes(int(x, 16) for x in data_s.split())
            beats.append(Beat(data, int(keep_s, 16), last_s == "1", user_s == "1"))
    return beats


def split_frames(beats: list[Beat]) -> list[tuple[bytes, bool]]:
    out, cur = [], []
    for b in beats:
        cur.append(b)
        if b.tlast:
            out.append(beats_to_frame(cur))
            cur = []
    if cur:
        raise ValueError("beat cuối file không có tlast")
    return out
