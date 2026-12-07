#!/usr/bin/env python3
"""Kiểm tp_rx (A3) bit-exact với mô hình A1 và vector C1, ở DW = 8 và DW = 32.

    python3 hw/tb/rx/rx_stim.py                 # build + chạy mọi kịch bản, cả hai DW
    python3 hw/tb/rx/rx_stim.py --dw 32 --only rx_seq_wrap --keep

Kịch bản:
  - vec:<tên>        mọi vector `rx` và `e2e` trong vectors/ (kỳ vọng lấy thẳng từ JSON), gồm mọi biến thể mask;
                     vector `frame` (golden) chạy qua RX, kỳ vọng tính bằng mô hình
  - mỗi vector chạy hai lần: beat liền nhau (gói nhỏ nhất liền nhau) và có `rx_tvalid` ngắt quãng ngẫu nhiên
  - rand_*           dòng gói ngẫu nhiên (seed cố định) trộn gói test, sự kiện seq, latency mọi kiểu, gói lạ, gói
                     test bị làm hỏng từng byte, lỗi FCS, nhiều đoạn cấu hình khác nhau có CLEAR giữa các đoạn;
                     kỳ vọng tính bằng mô hình A1; có chụp giữa dòng gói để kiểm snapshot nguyên tử
  - slow_overflow    bộ đệm slow RX nhỏ, tready = 0 cho tới khi tràn, rồi xả; kiểm không treo
Chỉ dùng thư viện chuẩn Python và mô hình `model/`.
"""

from __future__ import annotations

import argparse
import json
import os
import random
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
sys.path.insert(0, str(ROOT))

from model import axis as A  # noqa: E402
from model import checker as K  # noqa: E402
from model import classifier as C  # noqa: E402
from model import foreign as F  # noqa: E402
from model import packet as P  # noqa: E402
from model import vectors as V  # noqa: E402

RTL = ROOT / "hw" / "rtl" / "core"
RTL_FILES = ["tp_regs_pkg.sv", "tp_rx_pkg.sv", "tp_checker_payload.sv", "tp_cls.sv", "tp_slow_rx_buf.sv",
             "tp_cls_cnt.sv", "tp_checker.sv", "tp_rx.sv"]
BUILD = HERE / "build"

# Địa chỉ bộ đếm (04 §3.2, §3.3)
CLS_ADDR = {n: 0x300 + 8 * i for i, n in enumerate(C.CLS_COUNTERS)}
CHK_NAMES = ["rx_pkts", "rx_bytes", "stale", "learn_rx", "payload_err", "gap", "late", "late_old", "dup",
             "lat_count", "lat_sum", "lat_min_max", "jit_count", "jit_sum", "jit_max", "rx_first_tb", "rx_last_tb",
             "bcast_rx", "gap_events", "loss_last_ts", "iat_max", "iat_max_end_tb"]
CHK_ADDR = {n: 0x400 + 8 * i for i, n in enumerate(CHK_NAMES)}
HIST_ADDR = 0x500

SLOW_SMALL = 1024   # SLOW_BYTES của bản build kiểm tràn


# ----------------------------------------------------------------------------- build / chạy
def build(dw: int, slow: int = 8192) -> Path:
    mdir = BUILD / f"dw{dw}_s{slow}"
    exe = mdir / "Vtb_rx"
    srcs = [str(RTL / f) for f in RTL_FILES] + [str(HERE / "tb_rx.sv")]
    newest = max(os.path.getmtime(s) for s in srcs)
    if exe.exists() and os.path.getmtime(exe) > newest:
        return exe
    mdir.mkdir(parents=True, exist_ok=True)
    cmd = ["verilator", "--binary", "--timing", "-j", "0", "-Wno-fatal", "-Wno-lint", "-Wno-style",
           "-Wno-MULTIDRIVEN", "-Wno-TIMESCALEMOD", "--timescale", "1ns/1ps", "-O2", f"-GDW={dw}", f"-GSLOW_BYTES={slow}", "--top-module", "tb_rx",
           "-Mdir", str(mdir), *srcs]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode != 0:
        sys.stderr.write(r.stdout + r.stderr)
        raise SystemExit(f"verilator lỗi khi build DW={dw}")
    return exe


def run_sim(exe: Path, cmd_text: str, tag: str, gap: int, seed: int, snapevery: int, keep: bool) -> list[str]:
    wdir = BUILD / "run"
    wdir.mkdir(parents=True, exist_ok=True)
    cf, of = wdir / f"{tag}.cmd", wdir / f"{tag}.out"
    cf.write_text(cmd_text)
    args = [str(exe), f"+cmd={cf}", f"+out={of}", f"+gap={gap}", f"+seed={seed}", f"+snapevery={snapevery}"]
    subprocess.run(args, check=True, stdout=subprocess.DEVNULL, cwd=wdir)
    lines = of.read_text().splitlines()
    if not keep:
        cf.unlink()
        of.unlink()
    return lines


# ----------------------------------------------------------------------------- dựng file lệnh
def hx(v: int) -> str:
    return f"{v:x}"


def cfg_lines(regs: dict) -> list[str]:
    def iv(x):
        return int(x, 16) if isinstance(x, str) else int(x)
    out = [f"CFG IPVER {hx(iv(regs['PORT_CTRL.IP_VER']))}",
           f"CFG PMAC {hx(iv(regs['SRC_MAC']))}",
           f"CFG IPV4 {hx(iv(regs['IPV4_SRC']))}"]
    v6 = 0
    for w in regs["IPV6_SRC"]:
        v6 = (v6 << 32) | iv(w)
    out.append(f"CFG IPV6 {hx(v6)}")
    out.append(f"CFG TPORT {hx(iv(regs['UDP_PORTS.DST_PORT']))}")
    macs = list(regs.get("MCAST_MAC", []))
    for i in range(4):
        out.append(f"CFG MC{i} {hx(iv(macs[i]) if i < len(macs) else 0)}")
    out += [f"CFG MCEN {hx(iv(regs['MCAST_EN']))}",
            f"CFG MASK {hx(iv(regs['CLS_TO_LINUX']))}",
            f"CFG TRIAL {hx(iv(regs['TRIAL_ID']))}",
            f"CFG SEQS {hx(iv(regs['SEQ_START']))}",
            f"CFG HOFF {hx(iv(regs['HIST_OFFSET']))}",
            f"CFG HSH {hx(iv(regs['HIST_SHIFT']))}"]
    return out


def frame_lines(frame: bytes, err: bool, rx_tb: int, dw: int) -> list[str]:
    beats = A.frame_to_beats(frame, dw, err)
    out = [f"FRM {hx(rx_tb & 0xFFFF_FFFF_FFFF_FFFF)} {len(beats)}"]
    for b in beats:
        out.append(f"{hx(b.tdata_int(dw))} {hx(b.tkeep)} {int(b.tlast)} {int(b.tuser)}")
    return out


class Segment:
    """Một đoạn: cấu hình → CLEAR → các khung → SNAPSHOT, kèm kỳ vọng."""

    def __init__(self, tag, regs, items, exp_cls, exp_chk=None, exp_hist=None, exp_slow=None, pre=(), post=()):
        self.tag, self.regs, self.items = tag, regs, items
        self.exp_cls, self.exp_chk, self.exp_hist, self.exp_slow = exp_cls, exp_chk, exp_hist, exp_slow
        self.pre, self.post = list(pre), list(post)
        self.midclear = None      # (port, ck): kỳ vọng tính sau khi biết CLEAR giữa dòng cắt ở khung nào

    def lines(self, dw: int) -> list[str]:
        out = cfg_lines(self.regs) + ["CLR"] + self.pre
        for f, err, tb, *rest in self.items:
            out += frame_lines(f, err, tb, dw)
            if rest and rest[0]:
                out.append(f"IDLE {rest[0]}")
        out += self.post + [f"SNAP {self.tag}"]
        return out


def model_expect(port: C.RxPortCfg, ck: K.Checker, items: list):
    exp, desc = V.run_rx(port, ck, [(f, e, tb) for f, e, tb, *_ in items])
    slow = [it[0] for it, d in zip(items, desc) if d["dest"] == "linux"]
    return exp, slow


# ----------------------------------------------------------------------------- so kết quả
def parse_out(lines: list[str]):
    cnt, slow, errs, done, midsnap = {}, {}, [], None, 0
    cur, pending, clrk = bytearray(), [], None
    cnt["_clrk"] = {}
    for ln in lines:
        p = ln.split()
        if not p:
            continue
        if p[0] == "CNT":
            cnt.setdefault(p[1], {})[int(p[2], 16)] = int(p[3], 16)
        elif p[0] == "SLB":
            data, keep, last = int(p[1], 16), int(p[2], 16), p[3] == "1"
            n = bin(keep).count("1")
            cur += data.to_bytes(len(p[1]) // 2 + 1, "little")[:n] if n else b""
            if last:
                pending.append(bytes(cur))
                cur = bytearray()
        elif p[0] == "SNAP":
            slow[p[1]] = pending
            pending = []
            if clrk is not None:
                cnt["_clrk"][p[1]] = clrk
                clrk = None
        elif p[0] == "CLRK":
            clrk = int(p[1])
        elif p[0] == "ERR":
            errs.append(" ".join(p[1:]))
        elif p[0] == "MIDSNAP":
            midsnap = int(p[1])
        elif p[0] == "DONE":
            done = int(p[1])
    return cnt, slow, errs, done, midsnap


def compare(seg: Segment, cnt: dict, slow: dict) -> list[str]:
    bad = []
    got = cnt.get(seg.tag)
    if got is None:
        return [f"{seg.tag}: không có snapshot"]
    if seg.midclear is not None:
        k = cnt["_clrk"].get(seg.tag)
        if k is None:
            return [f"{seg.tag}: không thấy CLEAR giữa dòng"]
        port, ck = seg.midclear
        exp, _ = model_expect(port, ck, seg.items[k:])
        seg.exp_cls, seg.exp_chk, seg.exp_hist = exp["cls"], exp["checker"], exp["hist"]
    for n, v in seg.exp_cls.items():
        if got.get(CLS_ADDR[n]) != v:
            bad.append(f"{seg.tag}: {n} RTL={got.get(CLS_ADDR[n])} mô hình={v}")
    if seg.exp_chk is not None:
        for n in CHK_NAMES:
            v = seg.exp_chk[n]
            if got.get(CHK_ADDR[n]) != v:
                bad.append(f"{seg.tag}: {n} RTL={got.get(CHK_ADDR[n])} mô hình={v}")
    if seg.exp_hist is not None:
        for b, v in enumerate(seg.exp_hist):
            if got.get(HIST_ADDR + 8 * b) != v:
                bad.append(f"{seg.tag}: hist[{b}] RTL={got.get(HIST_ADDR + 8 * b)} mô hình={v}")
    if seg.exp_slow is not None:
        gs = slow.get(seg.tag, [])
        if gs != seg.exp_slow:
            bad.append(f"{seg.tag}: slow RX {len(gs)} khung, mô hình {len(seg.exp_slow)}"
                       + ("" if len(gs) != len(seg.exp_slow) else " (khác nội dung)"))
    return bad


# ----------------------------------------------------------------------------- kịch bản từ vector
def vector_segments(name: str, dw: int) -> list[Segment]:
    d = json.loads((ROOT / "vectors" / name / f"dw{dw}.json").read_text())
    frames = A.split_frames(A.read_beats(ROOT / "vectors" / name / f"dw{dw}.axis"))
    if d["kind"] == "frame":
        port = V.rx_port(4 if b"\x08\x00" == frames[0][0][12:14] else 6)
        items = [(f, e, 0x2000) for f, e in frames]
        exp, slow = model_expect(port, K.Checker(), items)
        regs = V.rx_regs(port, K.Checker())
        return [Segment(f"{name}", regs, items, exp["cls"], exp["checker"], exp["hist"], slow)]
    items = [(f, e, fr["rx_tb"]) for (f, e), fr in zip(frames, d["frames"])]
    regs = d["config"]["regs"]
    exp = d["expected"]
    slow = [f for (f, _), fr in zip(frames, d["frames"]) if fr["dest"] == "linux"]
    segs = [Segment(name, regs, items, exp["cls"], exp["checker"], exp["hist"], slow)]
    for i, mv in enumerate(d.get("mask_variants", [])):
        r2 = dict(regs, CLS_TO_LINUX=mv["CLS_TO_LINUX"])
        s2 = [f for (f, _), dst in zip(frames, mv["dest"]) if dst == "linux"]
        segs.append(Segment(f"{name}.m{i}", r2, items, mv["cls"], exp["checker"], exp["hist"], s2))
    return segs


def vector_names() -> list[str]:
    out = []
    for p in sorted((ROOT / "vectors").iterdir()):
        if p.is_dir() and (p / "dw8.json").exists():
            kind = json.loads((p / "dw8.json").read_text())["kind"]
            if kind in ("rx", "frame"):
                out.append(p.name)
    return out


# ----------------------------------------------------------------------------- kịch bản ngẫu nhiên
P1 = V.P1
P2 = V.P2


def rand_segment(rng: random.Random, dw: int, tag: str, n: int) -> Segment:
    ver = rng.choice((4, 6))
    mcast = rng.sample(["01:00:5e:00:00:fb", "33:33:00:00:00:01", "33:33:ff:00:00:10", "01:80:c2:00:00:01"],
                       rng.randint(0, 4))
    port = V.rx_port(ver, mask=rng.randrange(64), mcast=mcast)
    near_wrap = rng.random() < 0.4
    seq_start = ((1 << 32) - rng.randint(1, 200)) if near_wrap else rng.choice([0, rng.randrange(1 << 32)])
    trial = rng.randint(1, 255)
    ck = K.Checker(trial_id=trial, seq_start=seq_start, hist_offset=rng.choice([0, 50, 1000, rng.randrange(1 << 32)]),
                   hist_shift=rng.choice([0, 1, 3, 7, 12, 31]))
    sizes = [s for s in range(P.IP_SIZE_MIN[ver], 260)] + [1000, 1500, 1599, 1600]
    foreign = F.foreign_frames(P2["mac"], P1["mac"], P2["ip4"], P1["ip4"], P2["ip6"], P1["ip6"])
    nxt, sent = seq_start, []
    t = rng.randrange(1 << 40)
    items = []

    def lat():
        r = rng.random()
        if r < 0.6:
            return rng.randint(0, 3000)
        if r < 0.75:
            return ck.hist_offset + rng.randint(-100, 70 << ck.hist_shift if ck.hist_shift < 20 else 1 << 30)
        if r < 0.85:
            return -rng.randint(1, 1000)
        return rng.randint(1 << 31, (1 << 34))

    for _ in range(n):
        t += rng.choice([1, 2, rng.randint(1, 50), rng.randint(1, 5000)])
        r = rng.random()
        size = rng.choice(sizes)
        st = V.stream(ver, size)
        if r < 0.55:
            ev = rng.random()
            if ev < 0.6 or not sent:
                s = nxt
                nxt = (nxt + 1) & 0xFFFFFFFF
            elif ev < 0.7:
                nxt = (nxt + rng.randint(1, 300)) & 0xFFFFFFFF
                s = nxt
                nxt = (nxt + 1) & 0xFFFFFFFF
            elif ev < 0.78:
                s = rng.choice(sent[-4:])                  # thường là dup
            elif ev < 0.85:
                s = rng.choice(sent[-70:])
            elif ev < 0.95:
                s = (nxt - rng.randint(60, 70)) & 0xFFFFFFFF
            else:
                s = rng.randrange(1 << 32)
            sent.append(s)
            ts = (t - lat()) & 0xFFFF_FFFF_FFFF_FFFF
            f = P.build_frame(st, s, ts, trial)
            items.append((f, rng.random() < 0.03, t))
        elif r < 0.62:
            kind = rng.random()
            s = rng.randrange(1 << 32)
            if kind < 0.3:
                f = P.build_frame(st, s, t - 10, (trial % 255) + 1)            # stale
            elif kind < 0.55:
                f = P.build_frame(st, s, t - 10, 0, learning=True)
            elif kind < 0.8:
                f = P.build_frame(st, nxt, t - 10, trial, dst_mac=P.BROADCAST_MAC)
            else:
                f = P.build_frame(st, s, t - 10, rng.choice([trial, 0]), learning=rng.random() < 0.5,
                                  dst_mac=rng.choice(mcast) if mcast else None)
            items.append((f, False, t))
        elif r < 0.75:
            # gói test bị làm hỏng: lật byte ngẫu nhiên, cắt hoặc nối thêm
            f = bytearray(P.build_frame(st, nxt, t - 7, trial))
            m = rng.random()
            if m < 0.5:
                for _ in range(rng.randint(1, 3)):
                    i = rng.randrange(len(f))
                    f[i] ^= 1 << rng.randrange(8)
            elif m < 0.75:
                f = f[:rng.randint(1, len(f) - 1)] if len(f) > 1 else f
            else:
                f += bytes(rng.randrange(256) for _ in range(rng.randint(1, 40)))
            nxt = (nxt + 1) & 0xFFFFFFFF
            items.append((bytes(f), rng.random() < 0.05, t))
        elif r < 0.95:
            _, f, err, _ = rng.choice(foreign)
            items.append((f, err, t))
        else:
            ln = rng.randint(1, 120)
            f = bytes(rng.randrange(256) for _ in range(ln))
            if rng.random() < 0.5 and ln >= 14:
                f = P.mac_bytes(P2["mac"]) + f[6:]
            items.append((f, rng.random() < 0.1, t))
    exp, slow = model_expect(port, ck, items)
    return Segment(tag, V.rx_regs(port, ck), items, exp["cls"], exp["checker"], exp["hist"], slow)


def midclear_segment(rng: random.Random, dw: int, tag: str, n: int) -> Segment:
    """Gói test nhỏ nhất liền nhau (DW = 32: một bản ghi mỗi 2 chu kỳ), CLEAR rơi vào giữa dòng ở chu kỳ ngẫu nhiên.
    Kiểm forwarding trạng thái seq khi CLEAR và tính nguyên tử: kỳ vọng = mô hình chạy trên các khung sau điểm cắt."""
    ver = rng.choice((4, 6))
    port = V.rx_port(ver)
    ck = K.Checker(trial_id=1, seq_start=rng.choice([0, (1 << 32) - 3, 1000]))
    st = V.stream(ver, P.IP_SIZE_MIN[ver])
    items, t, s = [], 1 << 20, (ck.seq_start + rng.randint(-3, 3)) & 0xFFFFFFFF
    for i in range(n):
        t += 2
        s = (s + rng.choice([1, 1, 1, 0, 2, -1])) & 0xFFFFFFFF
        items.append((P.build_frame(st, s, t - rng.randint(0, 50), 1), False, t))
    nb = sum(V.nbeats(f, dw) for f, _, _ in items)
    seg = Segment(tag, V.rx_regs(port, ck), items, {}, None, None, [], pre=[f"CLRIN {rng.randint(1, nb)}"])
    seg.midclear = (port, ck)
    return seg


def overflow_rand_segments(dw: int, rng: random.Random, tag: str) -> list[Segment]:
    """Khung lên Linux độ dài ngẫu nhiên, tready = 0 tới khi tràn (có lúc hết chỗ đúng ở beat cuối), rồi xả."""
    depth = SLOW_SMALL // dw
    port = V.rx_port(4, mask=0x3F)
    ck = K.Checker()
    items, stored, committed, ovf, pkts, t = [], 0, [], 0, 0, 0
    while ovf < 4:
        ln = rng.randint(14, 220)
        f = P.mac_bytes(P2["mac"]) + P.mac_bytes(P1["mac"]) + (0x88B5).to_bytes(2, "big") + \
            bytes(rng.randrange(256) for _ in range(ln - 14))
        items.append((f, False, t, 6))
        t += 300
        nb = V.nbeats(f, dw)
        used = stored - (1 if stored else 0)
        if used + nb <= depth:
            stored += nb
            committed.append(f)
            pkts += 1
        else:
            ovf += 1
    exp, _ = model_expect(port, ck, [(f, e, tb) for f, e, tb, _ in items])
    cls = dict(exp["cls"], slow_rx_pkts=pkts, slow_rx_overflow=ovf)
    seg1 = Segment(tag + "_full", V.rx_regs(port, ck), items, cls, exp["checker"], exp["hist"], [],
                   pre=["SLOWRDY 0"])
    seg2 = Segment(tag + "_drain", V.rx_regs(port, ck), [], {}, None, None, committed, post=["SLOWRDY 1"])
    seg2.lines = lambda dw_, s=seg2: s.post + [f"SNAP {s.tag}"]
    return [seg1, seg2]


def overflow_segments(dw: int) -> list[Segment]:
    """Bộ đệm SLOW_SMALL byte, tready = 0: khung lên Linux được commit tới khi hết chỗ, sau đó bị bỏ và đếm tràn."""
    depth = SLOW_SMALL // dw
    port = V.rx_port(4, mask=0x3F)
    ck = K.Checker()
    foreign = F.foreign_frames(P2["mac"], P1["mac"], P2["ip4"], P1["ip4"], P2["ip6"], P1["ip6"])
    linux = [(f, e) for _, f, e, cat in foreign if not e and cat not in ("pause",)]
    rng = random.Random(7)
    items, stored, committed, ovf, pkts = [], 0, [], 0, 0
    t = 1000
    for i in range(60):
        f, e = rng.choice(linux)
        if rng.random() < 0.3:
            f = P.build_frame(V.stream(4, rng.choice([46, 300, 1500])), i, t - 5, 1)   # gói test chen giữa
        items.append((f, e, t, 6))
        t += 100
        res = C.classify(f, port, e)
        if res.dest != "linux":
            continue
        nb = V.nbeats(f, dw)
        used = stored - (1 if stored else 0)        # một beat đã nằm ở thanh ghi đầu ra
        if used + nb <= depth:
            stored += nb
            committed.append(f)
            pkts += 1
        else:
            ovf += 1
    exp, _ = model_expect(port, ck, [(f, e, tb) for f, e, tb, _ in items])
    cls = dict(exp["cls"], slow_rx_pkts=pkts, slow_rx_overflow=ovf)
    seg1 = Segment("ovf_full", V.rx_regs(port, ck), items, cls, exp["checker"], exp["hist"], [],
                   pre=["SLOWRDY 0"])
    # Xả: tready = 1, phải ra đúng các khung đã commit
    seg2 = Segment("ovf_drain", V.rx_regs(port, ck), [], {}, None, None, committed, pre=[], post=["SLOWRDY 1"])
    seg2.lines = lambda dw_, s=seg2: s.post + [f"SNAP {s.tag}"]     # không CLEAR, chỉ xả
    # Sau tràn: dòng khung Linux bình thường với tready ngẫu nhiên, có khoảng nghỉ đủ để không tràn
    items3, t = [], 50_000
    for i in range(40):
        f, e = rng.choice(linux)
        items3.append((f, e, t, 2 * V.nbeats(f, dw) + 4))
        t += 100
    exp3, slow3 = model_expect(port, ck, items3)
    seg3 = Segment("ovf_after", V.rx_regs(port, ck), items3, exp3["cls"], exp3["checker"], exp3["hist"], slow3,
                   pre=["SLOWRDY 1"])
    segs = [seg1, seg2, seg3]
    rng2 = random.Random(1000 + dw)
    for i in range(20):
        segs += overflow_rand_segments(dw, rng2, f"ovr{i}")
    return segs


# ----------------------------------------------------------------------------- main
def run_case(exe, dw, name, segs, gap, seed, snapevery, keep) -> list[str]:
    text = []
    for s in segs:
        text += s.lines(dw)
    text.append("END")
    lines = run_sim(exe, "\n".join(text) + "\n", f"{name}_dw{dw}_g{gap}", gap, seed, snapevery, keep)
    cnt, slow, errs, done, midsnap = parse_out(lines)
    bad = [f"sim: {e}" for e in errs]
    if done is None:
        bad.append("sim không kết thúc")
    for s in segs:
        bad += compare(s, cnt, slow)
    if snapevery and midsnap == 0:
        bad.append("không có lần chụp giữa dòng gói nào")
    return bad


def main(argv=None) -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--dw", type=int, choices=(8, 32), action="append")
    ap.add_argument("--only", action="append", help="chỉ chạy kịch bản có tên chứa chuỗi này")
    ap.add_argument("--rand", type=int, default=6, help="số kịch bản ngẫu nhiên mỗi DW")
    ap.add_argument("--rand-len", type=int, default=400, help="số khung mỗi đoạn ngẫu nhiên")
    ap.add_argument("--seed", type=int, default=2544)
    ap.add_argument("--keep", action="store_true", help="giữ file lệnh/kết quả ở hw/tb/rx/build/run")
    a = ap.parse_args(argv)
    dws = a.dw or [8, 32]
    total_fail = 0
    for dw in dws:
        exe = build(dw)
        cases = []
        for n in vector_names():
            segs = vector_segments(n, dw)
            cases.append((f"vec_{n}", segs, 0, 0))
            cases.append((f"vec_{n}_gap", segs, 30, 0))
        for k in range(a.rand):
            rng = random.Random(a.seed * 1000 + dw * 100 + k)
            segs = [rand_segment(rng, dw, f"r{k}s{j}", a.rand_len) for j in range(3)]
            cases.append((f"rand_{k}", segs, rng.choice([0, 0, 10, 40]), 37 + k))
        rng = random.Random(a.seed + dw)
        cases.append(("midclear", [midclear_segment(rng, dw, f"mc{j}", 40) for j in range(40)], 0, 0))
        for name, segs, gap, snapevery in cases:
            if a.only and not any(o in name for o in a.only):
                continue
            bad = run_case(exe, dw, name, segs, gap, a.seed, snapevery, a.keep)
            nfr = sum(len(s.items) for s in segs)
            print(f"[DW={dw:2d}] {'PASS' if not bad else 'FAIL'} {name} ({len(segs)} đoạn, {nfr} khung"
                  f"{', gap ' + str(gap) + '%' if gap else ''}{', chụp giữa dòng' if snapevery else ''})")
            for b in bad[:20]:
                print("    " + b)
            total_fail += bool(bad)
        if not a.only or any("ovf" in o or "slow" in o for o in a.only):
            exe_s = build(dw, SLOW_SMALL)
            bad = run_case(exe_s, dw, "slow_overflow", overflow_segments(dw), 0, a.seed, 0, a.keep)
            print(f"[DW={dw:2d}] {'PASS' if not bad else 'FAIL'} slow_overflow (SLOW_BYTES={SLOW_SMALL})")
            for b in bad[:20]:
                print("    " + b)
            total_fail += bool(bad)
    print("KẾT QUẢ:", "XANH" if total_fail == 0 else f"{total_fail} kịch bản lỗi")
    return 1 if total_fail else 0


if __name__ == "__main__":
    sys.exit(main())
