"""Mô hình `tp_checker` (docs/02_ARCHITECTURE.md §4.2, REQ-042…048, ADR-013).

Nhận các gói đã được classifier đưa tới đích `checker` hoặc `bcast`, kèm `rx_tb` = timebase tại SOP.
Bộ đếm theo tên ở 04 §3.3.
"""

from __future__ import annotations

from dataclasses import dataclass, field

from . import packet as P

MASK32 = 0xFFFFFFFF
SAT32 = 0xFFFFFFFF
WINDOW = 64
HIST_BINS = 64

CHECKER_COUNTERS = [
    "rx_pkts",
    "rx_bytes",
    "stale",
    "learn_rx",
    "payload_err",
    "gap",
    "late",
    "late_old",
    "dup",
    "lat_count",
    "lat_sum",
    "lat_min",
    "lat_max",
    "jit_count",
    "jit_sum",
    "jit_max",
    "rx_first_tb",
    "rx_last_tb",
    "bcast_rx",
    "gap_events",
    "loss_last_ts",
    "iat_max",
    "iat_max_end_tb",
]


def serial_diff(a: int, b: int) -> int:
    """a − b theo số học serial 32 bit (RFC 1982), trả số có dấu trong [−2³¹, 2³¹ − 1]."""
    d = (a - b) & MASK32
    return d - (1 << 32) if d & 0x80000000 else d


def hist_bin(lat: int, offset: int, shift: int) -> int:
    """Bin 0 underflow (lat < offset), bin 1…62 rộng 2^shift tick bắt đầu từ offset, bin 63 overflow."""
    if lat < offset:
        return 0
    idx = ((lat - offset) >> shift) + 1
    return 63 if idx > 62 else idx


@dataclass
class ParsedTest:
    ip_ver: int
    ip_total_len: int
    trial_id: int
    learning: bool
    src_port_bit: int
    seq: int
    tx_ts: int
    payload_off: int


def parse_test(frame: bytes) -> ParsedTest:
    """Đọc test header của một khung đã được classifier xác nhận là `test`."""
    etype = int.from_bytes(frame[12:14], "big")
    if etype == P.ETHERTYPE_IPV4:
        ver, total, toff, poff = 4, int.from_bytes(frame[16:18], "big"), P.V4_TEST_OFF, P.V4_PAYLOAD_OFF
    else:
        ver, total, toff, poff = 6, int.from_bytes(frame[18:20], "big") + 40, P.V6_TEST_OFF, P.V6_PAYLOAD_OFF
    th = frame[toff : toff + P.TEST_HDR_LEN].ljust(P.TEST_HDR_LEN, b"\x00")
    info = int.from_bytes(th[2:4], "big")
    return ParsedTest(
        ip_ver=ver,
        ip_total_len=total,
        trial_id=info & 0xFF,
        learning=bool(info >> 8 & 1),
        src_port_bit=info >> 9 & 1,
        seq=int.from_bytes(th[4:8], "big"),
        tx_ts=int.from_bytes(th[8:16], "big"),
        payload_off=poff,
    )


@dataclass
class Checker:
    trial_id: int = 1  # trial hiện tại (TRIAL_ID của lần thử đang chạy)
    seq_start: int = 0  # SEQ_START
    hist_offset: int = 0  # HIST_OFFSET (tick)
    hist_shift: int = 0  # HIST_SHIFT
    counters: dict = field(default_factory=dict)
    hist: list = field(default_factory=lambda: [0] * HIST_BINS)
    events: list = field(default_factory=list)  # (loại, seq) từng gói, để debug và vector

    def __post_init__(self):
        self.clear()

    def clear(self) -> None:
        """SNAP_CTRL.CLEAR: xóa bộ đếm và trạng thái (max_seq, bitmap, min/max, jitter, iat)."""
        self.counters = {k: 0 for k in CHECKER_COUNTERS}
        self.counters["lat_min"] = SAT32  # min khởi tạo lớn nhất
        self.hist = [0] * HIST_BINS
        self.max_seq = (self.seq_start - 1) & MASK32
        # bitmap[i] = đã thấy seq (max_seq − i), i = 0…W−1. Khởi tạo: chưa thấy gì.
        self.bitmap = 0
        self.prev_lat = None
        self.prev_sop = None
        self.events = []

    # -- xử lý một gói ------------------------------------------------------
    def process(self, frame: bytes, rx_tb: int, bcast: bool = False) -> str:
        c = self.counters
        if bcast:
            c["bcast_rx"] += 1
            self.events.append(("bcast", None))
            return "bcast"
        t = parse_test(frame)
        # 1. Learning xét trước trial_id.
        if t.learning:
            c["learn_rx"] += 1
            self.events.append(("learn", t.seq))
            return "learn"
        # 2. Sai trial.
        if t.trial_id != self.trial_id:
            c["stale"] += 1
            self.events.append(("stale", t.seq))
            return "stale"
        c["rx_pkts"] += 1
        c["rx_bytes"] += len(frame) - P.ETH_HDR_LEN
        self._update_timing(rx_tb)
        # 3. Độ dài và payload.
        plen = t.ip_total_len - (t.payload_off - P.ETH_HDR_LEN)
        if len(frame) != t.ip_total_len + P.ETH_HDR_LEN or plen < 0 or frame[t.payload_off :] != P.payload_bytes(
            t.seq, plen
        ):
            c["payload_err"] += 1
            self.events.append(("payload_err", t.seq))
            return "payload_err"
        # 4. Phân tích seq.
        kind = self._seq(t.seq, t.tx_ts)
        self.events.append((kind, t.seq))
        if kind == "dup":
            return kind
        # 5. Latency (mọi gói good: in-order, gap, late, late_old).
        self._latency(rx_tb, t.tx_ts)
        return kind

    def _seq(self, seq: int, tx_ts: int) -> str:
        c = self.counters
        d = serial_diff(seq, self.max_seq)
        if d == 1:
            self._advance(1)
            return "in_order"
        if d > 1:
            c["gap"] += d - 1
            c["gap_events"] += 1
            c["loss_last_ts"] = tx_ts
            self._advance(d)
            return "gap"
        if d > -WINDOW:  # max − W < seq ≤ max
            bit = 1 << (-d)
            if self.bitmap & bit:
                c["dup"] += 1
                return "dup"
            self.bitmap |= bit
            c["late"] += 1
            return "late"
        c["late_old"] += 1
        return "late_old"

    def _advance(self, d: int) -> None:
        self.bitmap = ((self.bitmap << d) | 1) & ((1 << WINDOW) - 1)
        self.max_seq = (self.max_seq + d) & MASK32

    def _latency(self, rx_tb: int, tx_ts: int) -> None:
        c = self.counters
        lat = max(0, rx_tb - tx_ts)
        c["lat_count"] += 1
        c["lat_sum"] += lat
        sat = min(lat, SAT32)
        c["lat_min"] = min(c["lat_min"], sat)
        c["lat_max"] = max(c["lat_max"], sat)
        self.hist[hist_bin(lat, self.hist_offset, self.hist_shift)] += 1
        if self.prev_lat is not None:
            j = abs(lat - self.prev_lat)
            c["jit_count"] += 1
            c["jit_sum"] += j
            c["jit_max"] = max(c["jit_max"], min(j, SAT32))
        self.prev_lat = lat

    def _update_timing(self, rx_tb: int) -> None:
        c = self.counters
        if self.prev_sop is None:
            c["rx_first_tb"] = rx_tb
        else:
            iat = rx_tb - self.prev_sop
            if iat > c["iat_max"]:
                c["iat_max"] = iat
                c["iat_max_end_tb"] = rx_tb
        c["rx_last_tb"] = rx_tb
        self.prev_sop = rx_tb

    # -- đầu ra ----------------------------------------------------------------
    def snapshot(self) -> dict:
        """Giá trị như phần mềm đọc ở shadow (04 §3.3). Chưa có gói nào: `lat_min` = 2³²−1 (giá trị sau CLEAR),
        phần mềm dựa vào `lat_count` = 0 để biết."""
        s = dict(self.counters)
        s["lat_min_max"] = (s["lat_max"] << 32) | s["lat_min"]
        s["hist"] = list(self.hist)
        return s


def score(tx_pkts: int, rx: dict) -> dict:
    """Công thức chấm thống nhất (02 §4.2)."""
    rx_good = rx["rx_pkts"] - rx["dup"] - rx["payload_err"]
    lost = tx_pkts - rx_good
    return {
        "rx_good": rx_good,
        "lost": lost,
        "loss_pct": (100.0 * lost / tx_pkts) if tx_pkts else 0.0,
        "anomaly": lost < 0,
    }
