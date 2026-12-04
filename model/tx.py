"""Mô hình phía TX: shaper (02 §3.2), bộ chèn lỗi (02 §3.3), generator và trial (02 §3.1, §5; 03 §8).

Mô hình theo từng chu kỳ. Quy ước của mô hình (ghi ở `model/README.md` §Diễn giải):
- Một chu kỳ `txk_clk` = một tick `tb_clk` (mô hình không mô phỏng hai clock khác nhau).
- MAC lý tưởng: `tready` luôn 1, nhưng có thể bật bộ giới hạn line rate (`mac_pace`) để mô phỏng việc MAC giữ nhịp
  IFG/preamble như `tp_mac_model`.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from fractions import Fraction

from . import packet as P

FRAC_BITS = 32
ONE = 1 << FRAC_BITS
INC_INT_MAX = 0xFF


def rate_to_inc(rate_pct, line_rate_mbps: int, port_clk_hz: int) -> int:
    """`inc` UQ8.32 = rate_pct/100 × LINE_RATE_BPS / 8 / PORT_CLK_HZ, làm tròn tới gần nhất.

    Trả số nguyên 40 bit: [39:32] → RATE_INC_INT, [31:0] → RATE_INC_FRAC.
    """
    r = Fraction(str(rate_pct)) / 100 * line_rate_mbps * 1_000_000 / 8 / port_clk_hz
    v = r * ONE
    inc = int(v + Fraction(1, 2))  # tròn nửa lên
    if not 0 <= inc <= (INC_INT_MAX << FRAC_BITS | 0xFFFFFFFF):
        raise ValueError("inc vượt UQ8.32")
    return inc


def inc_regs(inc: int) -> tuple[int, int]:
    """(RATE_INC_INT, RATE_INC_FRAC)."""
    return inc >> FRAC_BITS, inc & 0xFFFFFFFF


class Shaper:
    """Shaper credit theo byte L1, fixed-point 2⁻³² byte.

    Mỗi chu kỳ (trừ chu kỳ khởi tạo): `credit = min(credit + inc, 2·wire)`. Nếu `credit ≥ wire` và nguồn sẵn sàng thì
    cho SOP và trừ `wire`. Khởi tạo `credit = wire + 2·DW` (02 §3.2, I-19).
    """

    def __init__(self, inc: int, ip_size: int, dw: int):
        self.inc = inc
        self.wire = P.wire_bytes(ip_size) * ONE
        self.cap = 2 * self.wire
        self.credit = min(self.wire + 2 * dw * ONE, self.cap)

    def tick(self) -> None:
        self.credit = min(self.credit + self.inc, self.cap)

    def allow(self) -> bool:
        return self.credit >= self.wire

    def take(self) -> None:
        self.credit -= self.wire


def shaper_grants(inc: int, ip_size: int, dw: int, cycles: int) -> int:
    """Số SOP shaper cho phép trong `cycles` chu kỳ khi nguồn luôn sẵn sàng (không giới hạn bởi MAC)."""
    s = Shaper(inc, ip_size, dw)
    n = 0
    for c in range(cycles):
        if c:
            s.tick()
        if s.allow():
            s.take()
            n += 1
    return n


# ---------------------------------------------------------------------------
# Bộ chèn lỗi
# ---------------------------------------------------------------------------

INJ_TYPES = ("drop", "dup", "reorder", "corrupt")  # theo thứ tự ưu tiên


@dataclass(frozen=True)
class InjCfg:
    """INJ_CTRL + INJ_*_N. N = 0 hoặc bit tắt → không chèn loại đó."""

    enable: bool = False
    drop_n: int = 0
    dup_n: int = 0
    reorder_n: int = 0
    corrupt_n: int = 0

    def hit(self, kind: str, seq: int) -> bool:
        n = getattr(self, f"{kind}_n")
        return self.enable and n > 0 and seq % n == n - 1


def corrupt_frame(frame: bytes, ip_ver: int) -> bytes:
    """Lật bit 0 (LSB) của byte payload đầu tiên (quy ước mô hình, Q-14)."""
    off = P.V4_PAYLOAD_OFF if ip_ver == 4 else P.V6_PAYLOAD_OFF
    b = bytearray(frame)
    b[off] ^= 0x01
    return bytes(b)


# ---------------------------------------------------------------------------
# Generator + trial
# ---------------------------------------------------------------------------

@dataclass
class TrialCfg:
    """Thanh ghi trial và cổng phát dùng cho một lần thử (04 §1, §2)."""

    stream: P.StreamCfg = field(default_factory=P.StreamCfg)
    dw: int = 8
    trial_id: int = 1
    start_tb: int = 0
    duration: int = 0  # tick; 0 = không giới hạn theo thời gian (khi đó cần pkt_limit)
    pkt_limit: int = 0  # 0 = không giới hạn
    inc: int = 8 * ONE
    inc2: int = 0
    phase2: int = 0  # tick từ start_tb; 0 = tắt
    burst_n: int = 0
    burst_period: int = 0
    bcast_n: int = 0
    seq_start: int = 0
    inj: InjCfg = field(default_factory=InjCfg)
    learning: bool = False
    learn_interval: int = 0
    mac_pace_inc: int | None = None  # inc của line rate (100 %) để mô phỏng MAC giữ nhịp; None = MAC lý tưởng
    max_cycles: int = 10_000_000


@dataclass
class TxFrame:
    sop_tb: int
    kind: str  # test | bcast | learn
    seq: int
    frame: bytes
    inj: str | None = None  # dup_copy | reorder_first | reorder_second | corrupt
    nbeats: int = 0


TX_COUNTERS = [
    "tx_pkts",
    "tx_first_tb",
    "tx_last_tb",
    "learn_tx",
    "inj_drop",
    "inj_dup",
    "inj_reorder",
    "inj_corrupt",
    "bcast_tx",
    "phase2_tb",
]


@dataclass
class TxResult:
    frames: list
    counters: dict
    end_tb: int


def run_tx(cfg: TrialCfg) -> TxResult:
    if cfg.learning:
        return _run_learning(cfg)
    if cfg.duration <= 0 and cfg.pkt_limit <= 0:
        raise ValueError("cần duration hoặc pkt_limit")
    st = cfg.stream
    st.validate()
    nbeats_of = lambda f: -(-len(f) // cfg.dw)  # noqa: E731
    shaper = Shaper(cfg.inc, st.ip_size, cfg.dw)
    wire = shaper.wire
    mac_credit = wire  # MAC rảnh: được nhận ngay một khung
    c = {k: 0 for k in TX_COUNTERS}
    frames: list[TxFrame] = []
    pending: list[tuple] = []  # khung đã quyết định, chờ quyền phát: (kind, seq, inj, corrupt)
    next_seq = cfg.seq_start & P.MASK32
    seq_count = 0  # số seq duy nhất đã sinh
    busy_until = cfg.start_tb
    burst_count = 0
    stopped = False
    end_time = cfg.start_tb + cfg.duration if cfg.duration > 0 else None
    t = cfg.start_tb
    bcast_done_at = -1  # seq_count tại lần chèn broadcast gần nhất
    have_test = False

    def limit_reached() -> bool:
        return cfg.pkt_limit > 0 and seq_count >= cfg.pkt_limit

    def emit_one_seq() -> None:
        """Sinh seq kế tiếp vào `pending` (có thể kèm bcast, dup, reorder)."""
        nonlocal next_seq, seq_count, bcast_done_at
        while True:
            if limit_reached():
                return
            if cfg.bcast_n and seq_count and seq_count % cfg.bcast_n == 0 and bcast_done_at != seq_count:
                bcast_done_at = seq_count
                pending.append(("bcast", next_seq, None))
            s = next_seq
            next_seq = (next_seq + 1) & P.MASK32
            seq_count += 1
            inj = cfg.inj
            if inj.hit("drop", s):
                c["inj_drop"] += 1
                continue  # seq bị bỏ: không chiếm thời gian, sinh seq kế tiếp ngay
            if inj.hit("dup", s):
                c["inj_dup"] += 1
                pending.append(("test", s, None))
                pending.append(("test", s, "dup_copy"))
                return
            if inj.hit("reorder", s) and not limit_reached():
                s2 = next_seq
                next_seq = (next_seq + 1) & P.MASK32
                seq_count += 1
                c["inj_reorder"] += 1
                pending.append(("test", s2, "reorder_first"))
                pending.append(("test", s, "reorder_second"))
                return
            if inj.hit("corrupt", s) and P.payload_len(st) > 0:
                c["inj_corrupt"] += 1
                pending.append(("test", s, "corrupt"))
                return
            pending.append(("test", s, None))
            return

    while t < cfg.start_tb + cfg.max_cycles:  # noqa: C901
        if t > cfg.start_tb:
            shaper.tick()
            if cfg.mac_pace_inc is not None:
                mac_credit = min(mac_credit + cfg.mac_pace_inc, wire + cfg.mac_pace_inc)  # giữ phần lẻ, không tích quá 1 khung
        # Pha 2.
        if cfg.phase2 and not c["phase2_tb"] and t >= cfg.start_tb + cfg.phase2:
            shaper.inc = cfg.inc2
            c["phase2_tb"] = t
        # Chùm: đầu mỗi chu kỳ chùm đặt lại bộ đếm.
        if cfg.burst_n and (t - cfg.start_tb) % cfg.burst_period == 0:
            burst_count = 0
        if end_time is not None and t >= end_time:
            stopped = True
        if not pending and (stopped or limit_reached()):
            break
        can = (
            t >= busy_until
            and shaper.allow()
            and (cfg.mac_pace_inc is None or mac_credit >= wire)
            and (not cfg.burst_n or burst_count < cfg.burst_n)
        )
        if can and not pending:
            # Seq chỉ được sinh tại lúc có quyền phát; seq bị drop được bỏ qua ngay trong chu kỳ này.
            emit_one_seq()
        if can and pending:
            kind, s, inj = pending.pop(0)
            if kind == "bcast":
                f = P.build_frame(st, s, t, cfg.trial_id, dst_mac=P.BROADCAST_MAC)
                c["bcast_tx"] += 1
            else:
                f = P.build_frame(st, s, t, cfg.trial_id)
                if inj == "corrupt":
                    f = corrupt_frame(f, st.ip_ver)
                if not have_test:
                    c["tx_first_tb"] = t
                    have_test = True
                c["tx_last_tb"] = t
            nb = nbeats_of(f)
            frames.append(TxFrame(t, kind, s, f, inj, nb))
            shaper.take()
            if cfg.mac_pace_inc is not None:
                mac_credit -= wire
            busy_until = t + nb
            burst_count += 1
        t += 1
    c["tx_pkts"] = seq_count
    end_tb = max(busy_until, t)
    return TxResult(frames, c, end_tb)


def _run_learning(cfg: TrialCfg) -> TxResult:
    """Learning: bỏ qua shaper, mỗi `learn_interval` tick một gói, trial_id = 0, cờ learning = 1, không chèn lỗi,
    không broadcast. Seq của gói learning bắt đầu từ `seq_start` (quy ước mô hình, checker không xét)."""
    if cfg.learn_interval <= 0 or cfg.duration <= 0:
        raise ValueError("learning cần learn_interval và duration")
    st = cfg.stream
    c = {k: 0 for k in TX_COUNTERS}
    frames = []
    seq = cfg.seq_start & P.MASK32
    t = cfg.start_tb
    end = cfg.start_tb + cfg.duration
    busy_until = t
    while t < end:
        f = P.build_frame(st, seq, t, 0, learning=True)
        nb = -(-len(f) // cfg.dw)
        frames.append(TxFrame(t, "learn", seq, f, None, nb))
        c["learn_tx"] += 1
        seq = (seq + 1) & P.MASK32
        busy_until = t + nb
        t += cfg.learn_interval
    return TxResult(frames, c, busy_until)
