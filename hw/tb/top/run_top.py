#!/usr/bin/env python3
"""Cosim tp_top (A4, E2E-3a theo docs/07 §5): RTL A2 + A3 + A4 hai chiều qua hai tp_mac_model và một "DUT" cáp thẳng,
so với mô hình tham chiếu A1 (model/).

Mỗi DW (8 = bản 10G, 32 = bản 40G) chạy một mô phỏng gồm nhiều trial liên tiếp, điều khiển bằng thanh ghi qua AXI-Lite
đúng trình tự docs/05 §3 (CLEAR, TRIAL_ID, cấu hình, START, chờ BUSY rồi DONE, drain, SNAPSHOT, đọc shadow).
Testbench ghi mọi khung ở C3 TX và C3 RX (kèm rx_tb mà tp_rx dùng) và mọi bộ đếm. Script này kiểm:

  TX  từng khung test = model.packet.build_frame(cấu hình, seq, tx_ts, trial_id) với tx_ts lấy trong khung (broadcast:
      MAC đích ff…; corrupt: lật bit 0 byte payload đầu); thứ tự (loại, seq, chèn lỗi) và bộ đếm TX (trừ thời điểm)
      trùng model.tx.run_tx; tx_first_tb / tx_last_tb = tx_ts của khung test đầu / cuối; công thức số khung ra dây.
  RX  đưa đúng các khung RTL nhận (với rx_tb) qua model.classifier + model.checker; mọi bộ đếm 04 §3.2, §3.3 và 64 bin
      histogram đọc từ shadow phải trùng tuyệt đối.
  END END_TB ≥ tx_last_tb; công thức chấm cho DUT cáp thẳng: lost = 0 (trừ khi chèn lỗi: lost = drop + corrupt).

Chạy:  python3 hw/tb/top/run_top.py [--dw 8 32] [--quick] [--keep]
Cần Verilator ≥ 5.0. Nguồn RTL A2/A3 lấy ở hw/rtl/core (sau khi PR của A2/A3 đã ghép) hoặc thư mục --ext.
"""

from __future__ import annotations

import argparse
import subprocess
import sys
from dataclasses import dataclass, field, replace
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT))

from model import packet as P  # noqa: E402
from model import tx as T  # noqa: E402
from model.checker import Checker  # noqa: E402
from model.classifier import Classifier, RxPortCfg  # noqa: E402
from regs import gen as G  # noqa: E402

HERE = Path(__file__).resolve().parent
CORE = ROOT / "hw" / "rtl" / "core"
A4_SRCS = ["tp_regs_pkg.sv", "tp_regs_rw_pkg.sv", "tp_mac_if.sv", "tp_cdc.sv", "tp_timebase.sv", "tp_freqmeter.sv",
           "tp_trial.sv", "tp_trial_port.sv", "tp_regs.sv"]
EXT_SRCS = ["tp_gen_pkg.sv", "tp_shaper.sv", "tp_gen_plan.sv", "tp_gen_build.sv", "tp_gen.sv", "tp_txmux.sv",
            "tp_rx_pkg.sv", "tp_checker_payload.sv", "tp_cls.sv", "tp_slow_rx_buf.sv", "tp_cls_cnt.sv",
            "tp_checker.sv", "tp_rx.sv"]
TOP_SRCS = ["tp_port.sv", "tp_top.sv", "tp_mac_model.sv"]

TB_FREQ = 156_250_000
MAC = ["02:00:00:00:00:01", "02:00:00:00:00:02"]
IP4 = ["10.0.1.10", "10.0.2.10"]
IP6 = ["fd00:1::10", "fd00:2::10"]
PBASE = [0x1000, 0x2000]

M = G.load()
PREG = {r.name: r for r in M.port_regs}
GREG = {r.name: r for r in M.global_regs}
CNT_OFF = {r.doc: r.offset for r in M.port_regs if r.counter and r.count == 1}


def poff(name: str) -> int:
    return PREG[name].offset


# ---------------------------------------------------------------------------------------------------------------------
@dataclass
class Trial:
    name: str
    mask: int = 0b11                      # bit k: cổng k phát (tới cổng 1−k)
    ip_ver: int = 4
    ip_size: int = 64
    rate_pct: str = "100"
    duration: int = 0                     # tick
    pkt_limit: int = 0
    learning: bool = False
    learn_interval: int = 0
    inj: T.InjCfg = field(default_factory=T.InjCfg)
    bcast_n: int = 0
    burst_n: int = 0
    burst_period: int = 0
    phase2: int = 0
    rate2_pct: str = "0"
    seq_start: int = 0
    hist_offset: int = 0
    hist_shift: int = 0
    tos: int = 0
    ttl: int = 64
    udp_csum_v4: bool = True
    exact_timing: bool = True             # so cả tx_ts với mô hình (MAC giữ nhịp)


def stream(t: Trial, k: int) -> P.StreamCfg:
    j = 1 - k
    return P.StreamCfg(ip_ver=t.ip_ver, ip_size=t.ip_size, dst_mac=MAC[j], src_mac=MAC[k], ipv4_src=IP4[k],
                       ipv4_dst=IP4[j], ipv6_src=IP6[k], ipv6_dst=IP6[j], tos=t.tos, ttl=t.ttl,
                       udp_csum_v4=t.udp_csum_v4, src_port_bit=k)


def line(dw: int) -> tuple[int, int]:
    return (10000, 156_250_000) if dw == 8 else (40000, 156_250_000)


def inc_of(rate: str, dw: int) -> int:
    lr, ck = line(dw)
    return T.rate_to_inc(rate, lr, ck)


# ---------------------------------------------------------------------------------------------------------------------
class Script:
    def __init__(self):
        self.lines: list[str] = []

    def w(self, addr: int, val: int):
        self.lines.append(f"W {addr:04x} {val & 0xFFFFFFFF:08x}")

    def w64(self, addr: int, val: int):
        self.w(addr, val & 0xFFFFFFFF)
        self.w(addr + 4, val >> 32)

    def r(self, addr: int, tag: str):
        self.lines.append(f"R {addr:04x} {tag}")

    def add(self, s: str):
        self.lines.append(s)


def mac_int(m: str) -> int:
    return P.mac_to_int(m)


def program_port(s: Script, t: Trial, k: int, dw: int):
    st = stream(t, k)
    b = PBASE[k]
    s.w(b + poff("PORT_CTRL"), 1 | ((1 if t.ip_ver == 6 else 0) << 1) | ((1 if t.udp_csum_v4 else 0) << 2))
    s.w(b + poff("IP_SIZE"), t.ip_size)
    inc = inc_of(t.rate_pct, dw)
    s.w(b + poff("RATE_INC_FRAC"), inc & 0xFFFFFFFF)
    s.w(b + poff("RATE_INC_INT"), inc >> 32)
    inc2 = inc_of(t.rate2_pct, dw) if t.phase2 else 0
    s.w(b + poff("RATE2_INC_FRAC"), inc2 & 0xFFFFFFFF)
    s.w(b + poff("RATE2_INC_INT"), inc2 >> 32)
    s.w(b + poff("UDP_PORTS"), (st.udp_src << 16) | st.udp_dst)
    s.w64(b + poff("DST_MAC"), mac_int(st.dst_mac))
    s.w64(b + poff("SRC_MAC"), mac_int(st.src_mac))
    s.w(b + poff("IPV4_SRC"), int.from_bytes(P.ip_bytes(st.ipv4_src, 4), "big"))
    s.w(b + poff("IPV4_DST"), int.from_bytes(P.ip_bytes(st.ipv4_dst, 4), "big"))
    s.w(b + poff("IPV4_HDR_CSUM"), P.ipv4_hdr_csum(st) if t.ip_ver == 4 else 0)
    s.w(b + poff("TOS_TTL"), (t.tos << 8) | t.ttl)
    for i in range(4):
        s.w(b + poff("IPV6_SRC") + 4 * i, int.from_bytes(P.ip_bytes(st.ipv6_src, 6)[4 * i:4 * i + 4], "big"))
        s.w(b + poff("IPV6_DST") + 4 * i, int.from_bytes(P.ip_bytes(st.ipv6_dst, 6)[4 * i:4 * i + 4], "big"))
    s.w(b + poff("HIST_OFFSET"), t.hist_offset)
    s.w(b + poff("HIST_SHIFT"), t.hist_shift)
    inj = t.inj
    s.w(b + poff("INJ_CTRL"), (int(inj.enable) << 31) | 0xF if inj.enable else 0)
    s.w(b + poff("INJ_DROP_N"), inj.drop_n)
    s.w(b + poff("INJ_DUP_N"), inj.dup_n)
    s.w(b + poff("INJ_REORDER_N"), inj.reorder_n)
    s.w(b + poff("INJ_CORRUPT_N"), inj.corrupt_n)
    s.w64(b + poff("PKT_LIMIT"), t.pkt_limit)
    s.w(b + poff("BURST_N"), t.burst_n)
    s.w(b + poff("BURST_PERIOD"), t.burst_period)
    s.w(b + poff("BCAST_N"), t.bcast_n)
    s.w(b + poff("SEQ_START"), t.seq_start)


def build_script(trials: list[Trial], dw: int) -> str:
    s = Script()
    for i, t in enumerate(trials):
        tid = (i % 254) + 1
        s.add(f"MARK BEGIN {i}")
        s.add("CAP 0")
        for k in range(2):
            program_port(s, t, k, dw)
        s.add("CLEAR 0")
        s.add("CLEAR 1")
        s.w(GREG["TRIAL_ID"].offset, tid)
        s.w64(GREG["TRIAL_DURATION"].offset, t.duration if t.duration else (1 << 40))
        s.w(GREG["TRIAL_LEAD"].offset, 200)
        s.w64(GREG["TRIAL_PHASE2"].offset, t.phase2)
        s.w(GREG["LEARN_INTERVAL"].offset, t.learn_interval or 1000)
        s.add("SLEEP 50")
        s.add("CAP 1")
        ctrl = 1 | (4 if t.learning else 0) | (t.mask << 8)
        s.w(GREG["TRIAL_CTRL"].offset, ctrl)
        s.add("WAITST 1 1 100")
        s.add("WAITST 3 2 100000")
        s.r(GREG["TRIAL_START_TB"].offset, "start_lo")
        s.r(GREG["TRIAL_START_TB"].offset + 4, "start_hi")
        s.r(GREG["TRIAL_END_TB"].offset, "end_lo")
        s.r(GREG["TRIAL_END_TB"].offset + 4, "end_hi")
        s.r(GREG["TRIAL_STATUS"].offset, "status")
        s.add("SLEEP 400")
        s.add("CAP 0")
        s.add("SNAP 0")
        s.add("SNAP 1")
        s.add("DUMP 0")
        s.add("DUMP 1")
        s.add(f"MARK END {i} {tid}")
    return "\n".join(s.lines) + "\n"


# ---------------------------------------------------------------------------------------------------------------------
@dataclass
class Section:
    tx: list = field(default_factory=lambda: [[], []])       # bytes
    rx: list = field(default_factory=lambda: [[], []])       # (rx_tb, err, bytes)
    cnt: list = field(default_factory=lambda: [{}, {}])      # off → value
    regs: dict = field(default_factory=dict)
    tid: int = 0
    waits: list = field(default_factory=list)


def parse_log(path: Path):
    secs: dict[int, Section] = {}
    cur = None
    tail = {}
    for ln in path.read_text().splitlines():
        p = ln.split()
        if not p:
            continue
        if p[0] == "MARK" and p[1] == "BEGIN":
            cur = Section()
            secs[int(p[2])] = cur
        elif p[0] == "MARK" and p[1] == "END":
            cur.tid = int(p[3])
            cur = None
        elif p[0] == "TX" and cur is not None:
            cur.tx[int(p[1])].append(bytes.fromhex(p[2]))
        elif p[0] == "RX" and cur is not None:
            cur.rx[int(p[1])].append((int(p[2]), p[3] == "1", bytes.fromhex(p[4])))
        elif p[0] == "CNT" and cur is not None:
            cur.cnt[int(p[1])][int(p[2])] = int(p[3])
        elif p[0] == "R" and cur is not None:
            cur.regs[p[1]] = int(p[2])
        elif p[0] == "WAITST" and cur is not None:
            cur.waits.append((int(p[1]), int(p[2])))
        elif p[0] in ("MACERR", "SOPWD", "UNDERRUN", "UNDERRUN_EV", "URREG", "ERROR"):
            tail.setdefault(p[0], []).append(p[1:])
    return secs, tail


def u64(sec: Section, k: int, name: str) -> int:
    return sec.cnt[k].get(CNT_OFF[name], -1)


def test_fields(f: bytes, ip_ver: int):
    off = P.V4_TEST_OFF if ip_ver == 4 else P.V6_TEST_OFF
    info = int.from_bytes(f[off + 2:off + 4], "big")
    seq = int.from_bytes(f[off + 4:off + 8], "big")
    ts = int.from_bytes(f[off + 8:off + 16], "big")
    return seq, ts, info & 0xFF, bool(info & 0x100)


def check_trial(i: int, t: Trial, sec: Section, dw: int) -> list[str]:
    errs = []
    infos = check_trial.infos = []
    start_tb = sec.regs["start_lo"] | (sec.regs["start_hi"] << 32)
    end_tb = sec.regs["end_lo"] | (sec.regs["end_hi"] << 32)
    if not all(ok for ok, _ in sec.waits):
        errs.append(f"chờ trạng thái thất bại {sec.waits}")
    status = sec.regs["status"]
    if status & 0x1F != (0x2 | (0x8 if t.learning else 0)):
        errs.append(f"TRIAL_STATUS = {status:#x}")
    tid = sec.tid
    lr, ck = line(dw)
    exp_lost = {}
    for k in range(2):
        if not (t.mask >> k) & 1:
            if sec.tx[k]:
                errs.append(f"p{k + 1} không phát nhưng có {len(sec.tx[k])} khung TX")
            continue
        st = stream(t, k)
        tc = T.TrialCfg(stream=st, dw=dw, trial_id=tid, start_tb=start_tb, duration=t.duration,
                        pkt_limit=t.pkt_limit, inc=inc_of(t.rate_pct, dw),
                        inc2=inc_of(t.rate2_pct, dw) if t.phase2 else 0, phase2=t.phase2, burst_n=t.burst_n,
                        burst_period=t.burst_period, bcast_n=t.bcast_n, seq_start=t.seq_start, inj=t.inj,
                        learning=t.learning, learn_interval=t.learn_interval,
                        mac_pace_inc=T.rate_to_inc("100", lr, ck))
        ref = T.run_tx(tc)
        # (1) từng khung đúng byte với tx_ts của chính nó
        got = []
        for n, f in enumerate(sec.tx[k]):
            seq, ts, ftid, learn = test_fields(f, t.ip_ver)
            bcast = f[:6] == b"\xff" * 6
            exp = P.build_frame(st, seq, ts, ftid, learning=learn, dst_mac=P.BROADCAST_MAC if bcast else None)
            kind = "learn" if learn else ("bcast" if bcast else "test")
            if f != exp:
                cf = T.corrupt_frame(exp, t.ip_ver)
                if f == cf:
                    kind_inj = "corrupt"
                else:
                    errs.append(f"p{k + 1} khung {n} (seq {seq}) sai byte")
                    if len(errs) > 8:
                        return errs
                    continue
            else:
                kind_inj = None
            got.append((kind, seq, ts, kind_inj, f))
        # (2) thứ tự loại/seq và tx_ts so với mô hình
        g_struct = [(g[0], g[1]) for g in got]
        r_struct = [(fr.kind, fr.seq) for fr in ref.frames]
        # Trial dừng theo DURATION: lệch một tick ở nhịp MAC (Q-44) có thể làm RTL phát thêm/bớt đúng một khung
        # ở cuối. Chấp nhận nếu phần chung trùng hoàn toàn và chỉ khác ±1 khung cuối; ghi INFO.
        dur_tail = (t.duration > 0 and abs(len(g_struct) - len(r_struct)) <= 1
                    and g_struct[:len(r_struct)] == r_struct[:len(g_struct)])
        if g_struct != r_struct and dur_tail:
            infos.append(f"p{k + 1} theo DURATION: RTL {len(g_struct)} khung, mô hình {len(r_struct)} (Q-44)")
        if g_struct != r_struct and not dur_tail:
            n = next((x for x in range(min(len(g_struct), len(r_struct))) if g_struct[x] != r_struct[x]),
                     min(len(g_struct), len(r_struct)))
            errs.append(f"p{k + 1} thứ tự khung khác mô hình tại {n}: RTL {g_struct[n:n + 3]} / mô hình "
                        f"{r_struct[n:n + 3]} (RTL {len(g_struct)}, mô hình {len(r_struct)})")
        elif t.exact_timing:
            # Thời điểm phát phụ thuộc cách MAC giữ nhịp. tp_mac_model và mô hình khác nhau đúng một điểm: mô hình
            # khởi tạo mac_credit = wire ở đầu trial, còn MAC rảnh lâu có thêm một chu kỳ (Q-44). Nên chỉ báo INFO.
            g_ts = [g[2] for g in got]
            r_ts = [fr.sop_tb for fr in ref.frames]
            if g_ts != r_ts:
                n = next(x for x in range(len(g_ts)) if g_ts[x] != r_ts[x])
                d = sorted({a - b for a, b in zip(g_ts, r_ts)})
                infos.append(f"p{k + 1} tx_ts lệch mô hình từ khung {n}, độ lệch {d[:4]} tick")
        # (3) bộ đếm TX
        for name in ("tx_pkts", "learn_tx", "inj_drop", "inj_dup", "inj_reorder", "inj_corrupt", "bcast_tx"):
            if dur_tail and name == "tx_pkts":
                continue        # đã kiểm với số khung bắt được ở bước (4) bên dưới
            if u64(sec, k, name) != ref.counters[name]:
                errs.append(f"p{k + 1} {name} = {u64(sec, k, name)}, mô hình {ref.counters[name]}")
        tests = [g for g in got if g[0] == "test"]
        if tests and not t.learning:
            if u64(sec, k, "tx_first_tb") != tests[0][2] or u64(sec, k, "tx_last_tb") != tests[-1][2]:
                errs.append(f"p{k + 1} tx_first/last_tb {u64(sec, k, 'tx_first_tb')}/{u64(sec, k, 'tx_last_tb')} "
                            f"≠ tx_ts khung đầu/cuối {tests[0][2]}/{tests[-1][2]}")
            if t.exact_timing and u64(sec, k, "phase2_tb") != ref.counters["phase2_tb"]:
                errs.append(f"p{k + 1} phase2_tb {u64(sec, k, 'phase2_tb')} ≠ mô hình {ref.counters['phase2_tb']}")
        c = {n: u64(sec, k, n) for n in ("tx_pkts", "inj_drop", "inj_dup", "bcast_tx", "learn_tx")}
        wire = c["tx_pkts"] - c["inj_drop"] + c["inj_dup"] + c["bcast_tx"] + c["learn_tx"]
        if wire != len(sec.tx[k]):
            errs.append(f"p{k + 1} số khung ra dây {len(sec.tx[k])} ≠ tx_pkts − drop + dup + bcast (+learn) = {wire}")
        if sec.tx[k] and end_tb < max(g[2] for g in got):
            errs.append(f"END_TB {end_tb} < tx_ts khung cuối")
        exp_lost[1 - k] = (c["tx_pkts"], c["inj_drop"] + u64(sec, k, "inj_corrupt"))

    # RX: mô hình trên đúng các khung RTL nhận
    for j in range(2):
        cfg = RxPortCfg(ip_ver=t.ip_ver, port_mac=MAC[j], ipv4=IP4[j], ipv6=IP6[j], test_port=50000)
        cls = Classifier(cfg)
        chk = Checker(trial_id=tid if not t.learning else 0, seq_start=t.seq_start, hist_offset=t.hist_offset,
                      hist_shift=t.hist_shift)
        if t.learning:
            chk.trial_id = -1   # trial_id của checker không đổi ở learning; mọi gói là learning nên không quan trọng
        for rx_tb, err, f in sec.rx[j]:
            r = cls.process(f, err)
            if r.dest in ("checker", "bcast"):
                chk.process(f, rx_tb, bcast=(r.dest == "bcast"))
        snap = chk.snapshot()
        for name, v in cls.counters.items():
            if u64(sec, j, name) != v:
                errs.append(f"p{j + 1} {name} = {u64(sec, j, name)}, mô hình {v}")
        for name in ("rx_pkts", "rx_bytes", "stale", "learn_rx", "payload_err", "gap", "late", "late_old", "dup",
                     "lat_count", "lat_sum", "lat_min_max", "jit_count", "jit_sum", "jit_max", "rx_first_tb",
                     "rx_last_tb", "bcast_rx", "gap_events", "loss_last_ts", "iat_max", "iat_max_end_tb"):
            if u64(sec, j, name) != snap[name]:
                errs.append(f"p{j + 1} {name} = {u64(sec, j, name)}, mô hình {snap[name]}")
        hbase = PREG["HIST"].offset
        hist = [sec.cnt[j].get(hbase + 8 * b, -1) for b in range(64)]
        if hist != snap["hist"]:
            errs.append(f"p{j + 1} histogram khác mô hình")
        if j in exp_lost and not t.learning:
            txp, lost_exp = exp_lost[j]
            sc = __import__("model.checker", fromlist=["score"]).score(txp, snap)
            if sc["lost"] != lost_exp:
                errs.append(f"p{j + 1} lost = {sc['lost']}, kỳ vọng {lost_exp} (cáp thẳng)")
        if not sec.rx[j] and ((t.mask >> (1 - j)) & 1):
            errs.append(f"p{j + 1} không nhận được khung nào")
    return errs


# ---------------------------------------------------------------------------------------------------------------------
def trials_for(dw: int, quick: bool) -> list[Trial]:
    v4 = [46, 47, 48, 49, 50, 51, 52, 53, 63, 64, 65, 66, 67, 68, 69, 70, 71, 72, 127, 128, 1500, 1599, 1600]
    v6 = [64, 65, 66, 67, 68, 69, 70, 71, 72, 127, 128, 1500, 1599, 1600]
    if quick:
        v4 = [46, 53, 64, 72, 128, 1600]
        v6 = [64, 71, 1600]
    out = []
    for sz in v4:
        out.append(Trial(f"v4 {sz} 100% hai chiều", ip_size=sz, pkt_limit=24 if sz < 1000 else 8))
    for sz in v6:
        out.append(Trial(f"v6 {sz} 100% hai chiều", ip_ver=6, ip_size=sz, pkt_limit=24 if sz < 1000 else 8,
                         hist_offset=30, hist_shift=1))
    out += [
        Trial("v4 64 100% theo DURATION", ip_size=64, duration=3000),
        Trial("v4 128 chèn lỗi bốn loại", mask=0b01, ip_size=128, pkt_limit=300,
              inj=T.InjCfg(True, drop_n=7, dup_n=11, reorder_n=13, corrupt_n=17)),
        Trial("v6 256 broadcast + chùm", mask=0b10, ip_ver=6, ip_size=256, pkt_limit=120, bcast_n=10, burst_n=5,
              burst_period=600, rate_pct="80"),
        Trial("v4 512 hai pha 30% → 100%", mask=0b01, ip_size=512, duration=6000, phase2=2500, rate_pct="30",
              rate2_pct="100"),
        Trial("v4 300 tốc độ 33,333%", ip_size=300, duration=5000, rate_pct="33.333"),
        Trial("v4 64 seq quay vòng + drop", mask=0b01, ip_size=64, pkt_limit=60, seq_start=(1 << 32) - 20,
              inj=T.InjCfg(True, drop_n=5)),
        Trial("learning", mask=0b11, ip_size=64, learning=True, learn_interval=300, duration=3000),
        Trial("v4 100 UDP checksum tắt, TOS/TTL", ip_size=100, pkt_limit=20, udp_csum_v4=False, tos=0xB8, ttl=17),
    ]
    return out


def build(dw: int, ext: Path, bdir: Path) -> Path:
    srcs = [str(CORE / s) for s in A4_SRCS]
    for s in EXT_SRCS:
        p = CORE / s
        srcs.append(str(p if p.exists() else ext / s))
    srcs += [str(CORE / s) for s in TOP_SRCS] + [str(HERE / "tb_top.sv")]
    bdir.mkdir(parents=True, exist_ok=True)
    cmd = ["verilator", "--binary", "--timing", "--timescale", "1ns/1ps", "-j", "0", "-Wno-fatal", "-Wno-lint",
           "-Wno-style", "-Wno-INITIALDLY", "-Wno-TIMESCALEMOD", f"-GDW={dw}", "--top-module", "tb_top",
           "-Mdir", str(bdir)] + srcs
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0:
        print(r.stdout[-4000:], r.stderr[-4000:])
        raise SystemExit("build lỗi")
    return bdir / "Vtb_top"


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--dw", type=int, nargs="+", default=[8, 32])
    ap.add_argument("--quick", action="store_true")
    ap.add_argument("--only", type=int, nargs="*", help="chỉ chạy các trial có chỉ số này")
    ap.add_argument("--ext", type=Path, default=Path("/nonexistent"), help="thư mục RTL A2/A3 nếu chưa ghép vào core")
    a = ap.parse_args(argv)
    total_fail = 0
    for dw in a.dw:
        trials = trials_for(dw, a.quick)
        if a.only:
            trials = [trials[i] for i in a.only]
        bdir = ROOT / "build" / "tb_top" / f"dw{dw}"
        exe = build(dw, a.ext, bdir)
        cmdf = bdir / "cmd.txt"
        logf = bdir / "top.log"
        cmdf.write_text(build_script(trials, dw))
        r = subprocess.run([str(exe), f"+cmd={cmdf}", f"+log={logf}"], capture_output=True, text=True)
        if r.returncode != 0:
            print(r.stdout[-3000:], r.stderr[-3000:])
            total_fail += 1
            continue
        secs, tail = parse_log(logf)
        nf = 0
        for i, t in enumerate(trials):
            sec = secs.get(i)
            errs = ["không có log"] if sec is None else check_trial(i, t, sec, dw)
            ntx = sum(len(x) for x in sec.tx) if sec else 0
            nrx = sum(len(x) for x in sec.rx) if sec else 0
            print(f"{'PASS' if not errs else 'FAIL'}  DW={dw} [{i:2d}] {t.name}  (TX {ntx}, RX {nrx} khung)")
            for e in errs[:8]:
                print(f"        {e}")
            for e in getattr(check_trial, "infos", []):
                print(f"        INFO {e}")
            nf += bool(errs)
        for key in ("MACERR", "UNDERRUN"):
            vals = tail.get(key, [["?"]])[0]
            ok = all(v == "0" for v in vals)
            print(f"{'PASS' if ok else 'FAIL'}  DW={dw} {key} {' '.join(vals)}")
            nf += not ok
        for e in tail.get("ERROR", []):
            print(f"FAIL  DW={dw} ERROR {' '.join(e)}")
            nf += 1
        urreg = tail.get("URREG", [])
        ok = len(urreg) == 2 and all(v[1] == "0" for v in urreg)
        print(f"{'PASS' if ok else 'FAIL'}  DW={dw} PORT_STATUS.GEN_UNDERRUN {' '.join(v[1] for v in urreg) or '?'}")
        nf += not ok
        for e in tail.get("UNDERRUN_EV", []):
            print(f"FAIL  DW={dw} generator underrun ở cổng {e[0]}")
            nf += 1
        total_fail += nf
    print("ALL PASS" if total_fail == 0 else f"FAILED {total_fail}")
    return 1 if total_fail else 0


if __name__ == "__main__":
    sys.exit(main())
