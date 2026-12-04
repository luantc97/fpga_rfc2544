"""Chạy testbench đường TX (A2) bằng Verilator và so với mô hình A1 / vector.

    python3 hw/tb/tx/run_tx.py                 # mọi bộ test, cả DW = 8 và 32
    python3 hw/tb/tx/run_tx.py --dw 32 --suite sizes random
    python3 hw/tb/tx/run_tx.py --quick         # bộ rút gọn (dùng cho CI nhanh)

Bộ test (`--suite`):
  vectors    mọi vector TX của A1 (`vectors/tx_*`): từng byte (trừ tx_ts/checksum UDP, xem dưới), thời điểm SOP,
             thứ tự kind/seq/inj, bộ đếm, end_tb
  golden     V4-64-A, V6-64-A (03 §6): trùng từng byte, kể cả tx_ts = 0x1000 và checksum
  sizes      mọi ip_size 46…1600 (v4) và 64…1600 (v6) ở 100 % với MAC giữ nhịp line rate: khung, thời điểm, bộ đếm
             trùng mô hình; 0 chu kỳ rỗng do generator (gen_underrun = 0) — AC-03
  random     cấu hình ngẫu nhiên (seed cố định): tốc độ, kích thước, chèn lỗi, broadcast, chùm, hai pha, PKT_LIMIT,
             DURATION, SEQ_START gần quay vòng, learning — trùng mô hình tuyệt đối
  backpress  tready ngẫu nhiên (cả trong khung) + lưu lượng slow path qua tp_txmux: nội dung khung dựng lại từ tx_ts
             trùng mô hình, thứ tự và bộ đếm trùng, không mất/cắt khung slow, giao thức AXIS đúng
  shaper     1 / 33,333 / 50 / 99,999 % trên ≥ 10⁶ chu kỳ: sai số tốc độ ≤ 0,01 % và trùng mô hình
  ac10       SEQ_START = 2³² − 1000, 10⁴ gói, chèn đủ bốn loại qua điểm quay vòng: trùng mô hình
  stop       STOP giữa trial: tương đương DURATION = thời điểm STOP − start_tb trong mô hình

Vector `vectors/tx_*` có start_tb = 0. Testbench cần timebase chạy trước start_tb để nạp trial, nên chạy với
start_tb = OFFS và so: thời điểm − OFFS; mọi byte của khung trừ 8 byte tx_ts và 2 byte checksum UDP so thẳng với
file `.axis`; tx_ts phải bằng sop_tb thật; checksum phải bằng `udp_csum_finalize(partial, tx_ts)` của mô hình.
"""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import random
import subprocess
import sys
import time
from dataclasses import replace
from fractions import Fraction
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
sys.path.insert(0, str(ROOT))

from model import axis as A  # noqa: E402
from model import packet as P  # noqa: E402
from model import tx as T  # noqa: E402

HERE = Path(__file__).resolve().parent
RTL = ROOT / "hw" / "rtl" / "core"
SOURCES = [RTL / f for f in ("tp_gen_pkg.sv", "tp_shaper.sv", "tp_gen_plan.sv", "tp_gen_build.sv", "tp_gen.sv",
                             "tp_txmux.sv")] + [HERE / "tb_tx.sv"]
BUILD = Path(os.environ.get("TP_BUILD_DIR", ROOT / "build" / "tb_tx"))
LINE = {8: (10000, 156_250_000), 32: (40000, 156_250_000)}
OFFS = 1 << 20
LEAD = 157           # TRIAL_LEAD mặc định ⌈1 µs⌉ ở 156,25 MHz
R_FIELDS = ["tx_pkts", "tx_first_tb", "tx_last_tb", "learn_tx", "inj_drop", "inj_dup", "inj_reorder", "inj_corrupt",
            "bcast_tx", "phase2_tb", "end_tb", "underrun", "axis_err", "retract", "slow_tx_pkts", "slow_tx_bytes",
            "busy"]
TB_COUNTERS = ("tx_first_tb", "tx_last_tb", "phase2_tb")


# ----------------------------------------------------------------------------------------------------------------------
# Build + chạy
# ----------------------------------------------------------------------------------------------------------------------

def build(dw: int) -> Path:
    h = hashlib.sha256()
    for f in SOURCES:
        h.update(f.read_bytes())
    tag = h.hexdigest()[:12]
    d = BUILD / f"dw{dw}"
    exe = d / "obj" / "tb"
    stamp = d / "stamp"
    if exe.exists() and stamp.exists() and stamp.read_text() == tag:
        return exe
    d.mkdir(parents=True, exist_ok=True)
    cmd = ["verilator", "--binary", "--timing", "-O3", "--timescale", "1ns/1ps", "-Wno-fatal", "-Wno-WIDTH",
           "-Wno-DECLFILENAME", f"-GDW={dw}", "--top-module", "tb_tx", "-Mdir", str(d / "obj"), "-o", "tb",
           *map(str, SOURCES)]
    r = subprocess.run(cmd, capture_output=True, text=True)
    if r.returncode:
        print(r.stdout[-4000:], r.stderr[-4000:])
        raise SystemExit("verilator build lỗi")
    stamp.write_text(tag)
    return exe


def _mac(m) -> int:
    return P.mac_to_int(m)


def _ip(a, v) -> int:
    return int.from_bytes(P.ip_bytes(a, v), "big")


def trial(cfg: T.TrialCfg, *, mode=0, rdy_pct=100, slow=0, lead=LEAD, seed=1, stop_at=0, max_cycles=None) -> dict:
    return dict(cfg=cfg, mode=mode, rdy_pct=rdy_pct, slow=slow, lead=lead, seed=seed, stop_at=stop_at,
                max_cycles=max_cycles or (cfg.max_cycles + 10_000))


def cfg_line(t: dict) -> str:
    c: T.TrialCfg = t["cfg"]
    st = c.stream
    inj = c.inj
    injctl = (int(inj.enable) << 31) | sum(1 << i for i, k in enumerate(T.INJ_TYPES) if getattr(inj, f"{k}_n"))
    pace = 0 if c.mac_pace_inc is None else c.mac_pace_inc
    v4csum = P.ipv4_hdr_csum(st) if st.ip_ver == 4 else 0
    f = [
        t["mode"], t["rdy_pct"], t["slow"], t["lead"], t["max_cycles"], t["seed"],
        0 if st.ip_ver == 4 else 1, int(st.udp_csum_v4), st.ip_size, c.inc, c.inc2, pace,
        (st.udp_src << 16) | st.udp_dst, _mac(st.dst_mac), _mac(st.src_mac), _ip(st.ipv4_src, 4), _ip(st.ipv4_dst, 4),
        v4csum, (st.tos << 8) | st.ttl, _ip(st.ipv6_src, 6), _ip(st.ipv6_dst, 6),
        injctl, inj.drop_n, inj.dup_n, inj.reorder_n, inj.corrupt_n, c.pkt_limit,
        c.burst_n, c.burst_period, c.bcast_n, c.seq_start, st.src_port_bit, int(c.learning), c.trial_id,
        c.start_tb, c.duration, c.phase2, c.learn_interval, t["stop_at"], 0,
    ]
    return " ".join(f"{v:x}" for v in f)


def run(dw: int, trials: list[dict], tag: str) -> list[dict]:
    exe = build(dw)
    d = BUILD / f"dw{dw}"
    cfgp = d / f"{tag}.cfg"
    outp = d / f"{tag}.out"
    cfgp.write_text("".join(cfg_line(t) + "\n" for t in trials))
    r = subprocess.run([str(exe), f"+cfg={cfgp}", f"+out={outp}"], capture_output=True, text=True)
    if r.returncode:
        print(r.stdout[-3000:], r.stderr[-3000:])
        raise SystemExit("mô phỏng lỗi")
    msgs = [ln for ln in r.stdout.splitlines() if ln.startswith(("AXIS", "TIMEOUT"))]
    res, cur = [], {"frames": [], "slow": []}
    for ln in outp.read_text().splitlines():
        k = ln.split()
        if k[0] == "F":
            cur["frames"].append((int(k[1]), bytes.fromhex(k[3]) if int(k[2]) else b""))
        elif k[0] == "S":
            cur["slow"].append(bytes.fromhex(k[2]))
        elif k[0] == "R":
            cur["r"] = dict(zip(R_FIELDS, map(int, k[1:])))
            res.append(cur)
            cur = {"frames": [], "slow": []}
    if len(res) != len(trials):
        raise SystemExit(f"{tag}: {len(res)} kết quả cho {len(trials)} trial; {msgs[:5]}")
    for x in res:
        x["msgs"] = msgs
    return res


# ----------------------------------------------------------------------------------------------------------------------
# So sánh
# ----------------------------------------------------------------------------------------------------------------------

class Fail(Exception):
    pass


def _check_common(r: dict, name: str) -> None:
    rr = r["r"]
    if rr["axis_err"]:
        raise Fail(f"{name}: {rr['axis_err']} lỗi giao thức AXIS")
    if rr["busy"]:
        raise Fail(f"{name}: generator không dừng (timeout)")


def compare_exact(r: dict, cfg: T.TrialCfg, name: str, *, frames_bytes=True) -> None:
    """RTL (MAC giữ nhịp như mô hình) phải trùng mô hình: khung, thời điểm, bộ đếm, end_tb, không underrun."""
    _check_common(r, name)
    m = T.run_tx(cfg)
    if m.end_tb >= cfg.start_tb + cfg.max_cycles:
        raise Fail(f"{name}: cấu hình test quá dài cho mô hình (max_cycles)")
    rr = r["r"]
    got = r["frames"]
    if len(got) != len(m.frames):
        raise Fail(f"{name}: {len(got)} khung, mô hình {len(m.frames)}")
    for i, ((sop, fb), mf) in enumerate(zip(got, m.frames)):
        if sop != mf.sop_tb:
            raise Fail(f"{name}: khung {i} SOP @{sop}, mô hình @{mf.sop_tb} ({mf.kind} seq {mf.seq})")
        if frames_bytes and fb != mf.frame:
            raise Fail(f"{name}: khung {i} khác byte: {_diff(fb, mf.frame)}")
    for k in T.TX_COUNTERS:
        if rr[k] != m.counters[k]:
            raise Fail(f"{name}: {k} = {rr[k]}, mô hình {m.counters[k]}")
    if rr["end_tb"] != m.end_tb:
        raise Fail(f"{name}: end_tb = {rr['end_tb']}, mô hình {m.end_tb}")
    if rr["underrun"]:
        raise Fail(f"{name}: generator thiếu khung khi MAC sẵn sàng (underrun)")


def _diff(a: bytes, b: bytes) -> str:
    if len(a) != len(b):
        return f"dài {len(a)} ≠ {len(b)}"
    i = next(i for i in range(len(a)) if a[i] != b[i])
    return f"byte {i}: {a[i]:02x} ≠ {b[i]:02x}"


def decode(frame: bytes, st: P.StreamCfg) -> dict:
    o = P.field_offsets(st.ip_ver)
    th = o["test_hdr"]
    info = int.from_bytes(frame[th + 2: th + 4], "big")
    return dict(seq=int.from_bytes(frame[th + 4: th + 8], "big"), ts=int.from_bytes(frame[th + 8: th + 16], "big"),
                trial_id=info & 0xFF, learning=bool(info >> 8 & 1), bcast=frame[:6] == b"\xff" * 6)


def compare_rebuild(r: dict, cfg: T.TrialCfg, name: str) -> None:
    """Thời điểm tùy MAC: dựng lại từng khung bằng mô hình với tx_ts của chính nó; thứ tự và bộ đếm trùng mô hình."""
    _check_common(r, name)
    st = cfg.stream
    m = T.run_tx(replace(cfg, mac_pace_inc=None))
    rr = r["r"]
    gen = [(s, f) for s, f in r["frames"] if f[12:14] != b"\x88\xb5"]
    slow = [f for s, f in r["frames"] if f[12:14] == b"\x88\xb5"]
    if slow != r["slow"]:
        raise Fail(f"{name}: khung slow path ra {len(slow)} ≠ vào {len(r['slow'])} hoặc khác nội dung/thứ tự")
    if rr["slow_tx_pkts"] != len(slow) or rr["slow_tx_bytes"] != sum(map(len, slow)):
        raise Fail(f"{name}: bộ đếm slow_tx sai")
    if len(gen) != len(m.frames):
        raise Fail(f"{name}: {len(gen)} khung, mô hình {len(m.frames)}")
    first = last = None
    for i, ((sop, fb), mf) in enumerate(zip(gen, m.frames)):
        d = decode(fb, st)
        if d["ts"] != sop:
            raise Fail(f"{name}: khung {i} tx_ts {d['ts']} ≠ SOP {sop}")
        exp = P.build_frame(st, mf.seq, sop, 0 if cfg.learning else cfg.trial_id, learning=cfg.learning,
                            dst_mac=P.BROADCAST_MAC if mf.kind == "bcast" else None)
        if mf.inj == "corrupt":
            exp = T.corrupt_frame(exp, st.ip_ver)
        if fb != exp:
            raise Fail(f"{name}: khung {i} ({mf.kind} seq {mf.seq} {mf.inj}) khác: {_diff(fb, exp)}")
        if mf.kind == "test":
            first = sop if first is None else first
            last = sop
    for k in T.TX_COUNTERS:
        if k in TB_COUNTERS:
            continue
        if rr[k] != m.counters[k]:
            raise Fail(f"{name}: {k} = {rr[k]}, mô hình {m.counters[k]}")
    if first is not None and (rr["tx_first_tb"], rr["tx_last_tb"]) != (first, last):
        raise Fail(f"{name}: tx_first_tb/tx_last_tb sai")


def compare_vector(r: dict, vdir: Path, dw: int, name: str) -> None:
    _check_common(r, name)
    meta = json.loads((vdir / f"dw{dw}.json").read_text())
    vf = [f for f, _ in A.split_frames(A.read_beats(vdir / f"dw{dw}.axis"))]
    cfg = cfg_from_vector(meta, 0)
    st = cfg.stream
    o = P.field_offsets(st.ip_ver)
    got = r["frames"]
    if len(got) != len(vf):
        raise Fail(f"{name}: {len(got)} khung, vector {len(vf)}")
    for i, ((sop, fb), exp, fm) in enumerate(zip(got, vf, meta["frames"])):
        if sop - OFFS != fm["sop_tb"]:
            raise Fail(f"{name}: khung {i} SOP {sop - OFFS} ≠ vector {fm['sop_tb']}")
        if len(fb) != len(exp):
            raise Fail(f"{name}: khung {i} dài {len(fb)} ≠ {len(exp)}")
        mask = set(range(o["tx_ts"], o["tx_ts"] + 8)) | {o["udp_csum"], o["udp_csum"] + 1}
        for k in range(len(fb)):
            if k not in mask and fb[k] != exp[k]:
                raise Fail(f"{name}: khung {i} byte {k}: {fb[k]:02x} ≠ vector {exp[k]:02x}")
        d = decode(fb, st)
        if d["ts"] != sop:
            raise Fail(f"{name}: khung {i} tx_ts ≠ SOP")
        lr = cfg.learning
        part = P.udp_partial_sum(st, d["seq"], 0 if lr else cfg.trial_id, lr)
        cs = 0 if (st.ip_ver == 4 and not st.udp_csum_v4) else P.udp_csum_finalize(part, sop)
        if int.from_bytes(fb[o["udp_csum"]: o["udp_csum"] + 2], "big") != cs:
            raise Fail(f"{name}: khung {i} checksum UDP sai")
        if (d["seq"], "bcast" if d["bcast"] else ("learn" if d["learning"] else "test")) != (fm["seq"], fm["kind"]):
            raise Fail(f"{name}: khung {i} kind/seq khác vector")
    exp_c = meta["expected"]["tx"]
    rr = r["r"]
    for k, v in exp_c.items():
        g = rr[k] - (OFFS if k in TB_COUNTERS and rr[k] else 0)
        if g != v:
            raise Fail(f"{name}: {k} = {g}, vector {v}")
    if rr["end_tb"] - OFFS != meta["expected"]["end_tb"]:
        raise Fail(f"{name}: end_tb {rr['end_tb'] - OFFS} ≠ vector {meta['expected']['end_tb']}")
    if rr["underrun"]:
        raise Fail(f"{name}: underrun")


def cfg_from_vector(meta: dict, offs: int) -> T.TrialCfg:
    g = meta["config"]["regs"]
    h = lambda v: int(v, 16) if isinstance(v, str) else int(v)  # noqa: E731
    ip_ver = 6 if h(g["PORT_CTRL.IP_VER"]) else 4
    ports = h(g["UDP_PORTS"])
    w6 = lambda ws: int("".join(f"{h(x):08x}" for x in ws), 16)  # noqa: E731
    tos_ttl = h(g["TOS_TTL"])
    st = P.StreamCfg(
        ip_ver=ip_ver, ip_size=h(g["IP_SIZE"]), dst_mac=h(g["DST_MAC"]), src_mac=h(g["SRC_MAC"]),
        ipv4_src=_ipstr(h(g["IPV4_SRC"]), 4), ipv4_dst=_ipstr(h(g["IPV4_DST"]), 4),
        ipv6_src=_ipstr(w6(g["IPV6_SRC"]), 6), ipv6_dst=_ipstr(w6(g["IPV6_DST"]), 6),
        udp_src=ports >> 16, udp_dst=ports & 0xFFFF, tos=tos_ttl >> 8, ttl=tos_ttl & 0xFF,
        udp_csum_v4=bool(h(g["PORT_CTRL.UDP_CSUM_V4"])), src_port_bit=_src_port_bit(meta))
    ctl = h(g["INJ_CTRL"])
    n = lambda k: h(g[k]) if ctl >> 31 else 0  # noqa: E731
    inj = T.InjCfg(bool(ctl >> 31), n("INJ_DROP_N"), n("INJ_DUP_N"), n("INJ_REORDER_N"), n("INJ_CORRUPT_N"))
    lr, clk = LINE[meta["dw"]]
    learn = bool(h(g["TRIAL_CTRL.LEARN"]))
    return T.TrialCfg(
        stream=st, dw=meta["dw"], trial_id=h(g["TRIAL_ID"]), start_tb=meta["config"]["start_tb"] + offs,
        duration=h(g["TRIAL_DURATION"]), pkt_limit=h(g["PKT_LIMIT"]),
        inc=h(g["RATE_INC_INT"]) << 32 | h(g["RATE_INC_FRAC"]), inc2=h(g["RATE2_INC_INT"]) << 32 | h(g["RATE2_INC_FRAC"]),
        phase2=h(g["TRIAL_PHASE2"]), burst_n=h(g["BURST_N"]), burst_period=h(g["BURST_PERIOD"]),
        bcast_n=h(g["BCAST_N"]), seq_start=h(g["SEQ_START"]), inj=inj, learning=learn,
        learn_interval=h(g["LEARN_INTERVAL"]),
        mac_pace_inc=T.rate_to_inc(100, lr, clk) if meta["config"]["mac_pace"] else None,
        max_cycles=200_000)


def _src_port_bit(meta) -> int:
    """info[9] (src_port) không có trong config.regs của vector: đọc từ khung đầu của file `.axis`."""
    vf = A.split_frames(A.read_beats(ROOT / "vectors" / meta["scenario"] / f"dw{meta['dw']}.axis"))[0][0]
    th = P.field_offsets(6 if int(str(meta["config"]["regs"]["PORT_CTRL.IP_VER"]), 0) else 4)["test_hdr"]
    return vf[th + 2] >> 1 & 1


def _ipstr(v: int, ver: int) -> str:
    import ipaddress
    return str(ipaddress.ip_address(v.to_bytes(4 if ver == 4 else 16, "big")))


# ----------------------------------------------------------------------------------------------------------------------
# Bộ test
# ----------------------------------------------------------------------------------------------------------------------

def stream(ver=4, size=64, **kw) -> P.StreamCfg:
    return P.StreamCfg(ip_ver=ver, ip_size=size, **kw)


def tcfg(dw, st, rate_pct=100, start=OFFS, **kw) -> T.TrialCfg:
    lr, clk = LINE[dw]
    kw.setdefault("mac_pace_inc", T.rate_to_inc(100, lr, clk))
    return T.TrialCfg(stream=st, dw=dw, inc=T.rate_to_inc(rate_pct, lr, clk), start_tb=start, **kw)


def suite_vectors(dw, quick=False):
    names = sorted(p.name for p in (ROOT / "vectors").iterdir() if p.name.startswith("tx_"))
    trials, metas = [], []
    for nm in names:
        meta = json.loads((ROOT / "vectors" / nm / f"dw{dw}.json").read_text())
        cfg = cfg_from_vector(meta, OFFS)
        trials.append(trial(cfg))
        metas.append(nm)
    res = run(dw, trials, "vectors")
    for nm, r in zip(metas, res):
        compare_vector(r, ROOT / "vectors" / nm, dw, f"{nm}/dw{dw}")
    return len(trials)


def suite_golden(dw, quick=False):
    trials, exp = [], []
    for ver, nm in ((4, "golden_v4_64"), (6, "golden_v6_64")):
        vf = A.split_frames(A.read_beats(ROOT / "vectors" / nm / f"dw{dw}.axis"))[0][0]
        st = stream(ver, 64, dst_mac="02:00:00:00:00:02", src_mac="02:00:00:00:00:01")
        trials.append(trial(tcfg(dw, st, start=0x1000, seq_start=1, pkt_limit=1, trial_id=1)))
        exp.append((nm, vf))
    res = run(dw, trials, "golden")
    for (nm, vf), r in zip(exp, res):
        _check_common(r, nm)
        if len(r["frames"]) != 1 or r["frames"][0] != (0x1000, vf):
            raise Fail(f"{nm}/dw{dw}: khung khác vector chuẩn")
    return len(trials)


def suite_sizes(dw, quick=False):
    n = 0
    for ver in (4, 6):
        lo = P.IP_SIZE_MIN[ver]
        sizes = list(range(lo, 1601)) if not quick else sorted(set([lo, lo + 1, lo + 2, 63, 64, 65, 127, 128, 1500,
                                                                        1599, 1600] + list(range(lo, 1601, 97))))
        sizes = [s for s in sizes if s >= lo]
        trials, cfgs = [], []
        for s in sizes:
            c = tcfg(dw, stream(ver, s), pkt_limit=24, seq_start=s * 7919, max_cycles=24 * 260)
            cfgs.append(c)
            trials.append(trial(c))
        res = run(dw, trials, f"sizes_v{ver}")
        for c, r in zip(cfgs, res):
            compare_exact(r, c, f"sizes v{ver} {c.stream.ip_size}/dw{dw}")
        n += len(trials)
    return n


def random_cfg(rng: random.Random, dw: int, start: int) -> T.TrialCfg:
    ver = rng.choice((4, 6))
    lo = P.IP_SIZE_MIN[ver]
    size = rng.choice([lo, lo + 1, rng.randint(lo, 140), rng.randint(lo, 1600), 1600, rng.randint(1400, 1600)])
    st = stream(ver, size, tos=rng.randrange(256), ttl=rng.randrange(256), src_port_bit=rng.randrange(2),
                udp_src=rng.randrange(65536), udp_dst=rng.randrange(65536), udp_csum_v4=rng.random() < 0.8,
                dst_mac=rng.randrange(1 << 48) & ~(1 << 40), src_mac=rng.randrange(1 << 48),
                ipv4_src=_ipstr(rng.randrange(1 << 32), 4), ipv4_dst=_ipstr(rng.randrange(1 << 32), 4),
                ipv6_src=_ipstr(rng.randrange(1 << 128), 6), ipv6_dst=_ipstr(rng.randrange(1 << 128), 6))
    lr, clk = LINE[dw]
    rate = rng.choice([100, 100, 99.999, rng.uniform(1, 100), rng.uniform(30, 100), 50, 0.5])
    rate = round(rate, 3)
    kw = {}
    if rng.random() < 0.15:
        # Mô hình learning phát đúng lịch, không xét khung trước đã xong chưa: khoảng phải dài hơn một khung.
        nb = -(-(size + 14) // dw)
        return T.TrialCfg(stream=st, dw=dw, learning=True, learn_interval=rng.randint(nb + 1, nb + 300),
                          duration=rng.randint(200, 3000), trial_id=0, start_tb=start, seq_start=rng.randrange(1 << 32),
                          max_cycles=20_000)
    if rng.random() < 0.5:
        kw["inj"] = T.InjCfg(True, *(rng.choice([0, 0, 2, 3, 5, 7, 11, rng.randint(2, 40)]) for _ in range(4)))
    if rng.random() < 0.3:
        kw["bcast_n"] = rng.choice([1, 2, 3, 5, 99, rng.randint(1, 30)])
    if rng.random() < 0.25:
        kw["burst_n"] = rng.randint(1, 8)
        kw["burst_period"] = rng.randint(50, 600)
    if rng.random() < 0.25:
        kw["phase2"] = rng.randint(1, 2000)
        kw["inc2"] = T.rate_to_inc(round(rng.uniform(1, 100), 3), lr, clk)
    if rng.random() < 0.3:
        kw["seq_start"] = (1 << 32) - rng.randint(1, 60)
    else:
        kw["seq_start"] = rng.randrange(1 << 32)
    lim_kind = rng.random()
    if lim_kind < 0.4:
        kw["pkt_limit"] = rng.randint(1, 150)
    elif lim_kind < 0.8:
        kw["duration"] = rng.randint(1, 6000)
    else:
        kw["pkt_limit"] = rng.randint(1, 150)
        kw["duration"] = rng.randint(1, 6000)
    pace = T.rate_to_inc(100, lr, clk) if rng.random() < 0.85 else None
    inc = T.rate_to_inc(rate, lr, clk)
    # Giữ trial ngắn (mô hình Python chạy theo chu kỳ): ước số chu kỳ cho PKT_LIMIT, cắt bớt nếu quá 60 000.
    per = max(P.wire_bytes(size) * (1 << 32) / max(min(inc, kw.get("inc2") or inc), 1), -(-(size + 14) // dw))
    if kw.get("burst_n"):
        per = max(per, kw["burst_period"] / kw["burst_n"])
    if kw.get("pkt_limit"):
        kw["pkt_limit"] = max(1, min(kw["pkt_limit"], int(25_000 / (2.2 * per))))
        if not kw.get("duration") and kw["pkt_limit"] * 2.2 * per > 25_000:
            kw["duration"] = 25_000
    return T.TrialCfg(stream=st, dw=dw, inc=inc, start_tb=start, mac_pace_inc=pace,
                      trial_id=rng.randint(1, 255), max_cycles=60_000, **kw)


def suite_random(dw, quick=False):
    rng = random.Random(2544 + dw)
    cfgs = [random_cfg(rng, dw, OFFS) for _ in range(60 if quick else 400)]
    cfgs = [c for c in cfgs if _model_ok(c)]
    res = run(dw, [trial(c) for c in cfgs], "random")
    for i, (c, r) in enumerate(zip(cfgs, res)):
        compare_exact(r, c, f"random #{i}/dw{dw} ({_desc(c)})")
    return len(cfgs)


def _model_ok(c: T.TrialCfg) -> bool:
    # Mô hình lặp vô hạn nếu N_drop = 1 (mọi seq bị drop); cấu hình đó không dùng để so.
    return not (c.inj.enable and c.inj.drop_n == 1)


def _desc(c: T.TrialCfg) -> str:
    s = f"v{c.stream.ip_ver} {c.stream.ip_size} inc={c.inc / (1 << 32):.4f}"
    for k in ("pkt_limit", "duration", "bcast_n", "burst_n", "phase2", "learning"):
        if getattr(c, k):
            s += f" {k}={getattr(c, k)}"
    if c.inj.enable:
        s += f" inj={c.inj.drop_n},{c.inj.dup_n},{c.inj.reorder_n},{c.inj.corrupt_n}"
    return s


def suite_backpress(dw, quick=False):
    rng = random.Random(77 + dw)
    cfgs, trials = [], []
    for i in range(30 if quick else 150):
        c = random_cfg(rng, dw, OFFS)
        if not c.learning:
            if c.duration:
                continue      # thời điểm dừng phụ thuộc MAC: không so được khi tready ngẫu nhiên
            if c.inc < (1 << 32) // 2:
                c = replace(c, inc=c.inc * 8)
        if not _model_ok(c):
            continue
        cfgs.append(c)
        trials.append(trial(c, mode=1, rdy_pct=rng.choice([30, 60, 90, 97]), slow=int(rng.random() < 0.6),
                            seed=i + 1, max_cycles=400_000))
    res = run(dw, trials, "backpress")
    for i, (c, r) in enumerate(zip(cfgs, res)):
        if r["r"]["retract"]:
            raise Fail(f"backpress #{i}/dw{dw}: nguồn hạ tvalid trước SOP ({r['r']['retract']} lần)")
        compare_rebuild(r, c, f"backpress #{i}/dw{dw} ({_desc(c)})")
    return len(cfgs)


def suite_shaper(dw, quick=False):
    cyc = 200_000 if quick else 1_000_000
    lr, clk = LINE[dw]
    cfgs = []
    for ver, size in ((4, 64), (4, 1500)):
        for rate in ("1", "33.333", "50", "99.999"):
            cfgs.append(tcfg(dw, stream(ver, size), rate_pct=rate, duration=cyc, mac_pace_inc=None,
                             max_cycles=cyc + 5000))
    res = run(dw, [trial(c) for c in cfgs], "shaper")
    out = []
    for c, r in zip(cfgs, res):
        name = f"shaper {c.stream.ip_size} B {c.inc / (1 << 32) / (lr * 1e6 / 8 / clk) * 100:.3f} %/dw{dw}"
        compare_exact(r, c, name, frames_bytes=False)
        # Đo từ SOP thứ hai: SOP đầu dùng credit khởi tạo wire + 2·DW (I-19), không phải credit tích lũy.
        sops = [s for s, _ in r["frames"]][1:]
        wire = P.wire_bytes(c.stream.ip_size)
        meas = Fraction((len(sops) - 1) * wire, sops[-1] - sops[0])
        err = abs(meas / Fraction(c.inc, 1 << 32) - 1)
        if err > Fraction(1, 10_000):
            raise Fail(f"{name}: sai số {float(err) * 100:.5f} % > 0,01 %")
        out.append(f"{name}: {len(sops)} khung, sai số {float(err) * 100:.6f} %")
    for ln in out:
        print("   ", ln)
    return len(cfgs)


def suite_ac10(dw, quick=False):
    n = 2000 if quick else 10_000
    cfgs = []
    for ver, size in ((4, 128), (6, 1500)) if not quick else ((4, 128),):
        inj = T.InjCfg(True, drop_n=97, dup_n=89, reorder_n=83, corrupt_n=79)
        cfgs.append(tcfg(dw, stream(ver, size), pkt_limit=n, seq_start=(1 << 32) - 1000, inj=inj,
                         max_cycles=n * 220))
    res = run(dw, [trial(c) for c in cfgs], "ac10")
    for c, r in zip(cfgs, res):
        compare_exact(r, c, f"ac10 v{c.stream.ip_ver}/dw{dw}")
    return len(cfgs)


def suite_stop(dw, quick=False):
    rng = random.Random(9 + dw)
    cfgs, trials = [], []
    for i in range(10 if quick else 40):
        c = random_cfg(rng, dw, OFFS)
        if c.learning or not _model_ok(c):
            continue
        c = replace(c, duration=0, pkt_limit=0)
        stop = rng.randint(1, 4000)
        trials.append(trial(c, stop_at=OFFS + stop))
        cfgs.append(replace(c, duration=stop))
    res = run(dw, trials, "stop")
    for i, (c, r) in enumerate(zip(cfgs, res)):
        compare_exact(r, c, f"stop #{i}/dw{dw} ({_desc(c)})")
    return len(cfgs)


SUITES = {"golden": suite_golden, "vectors": suite_vectors, "sizes": suite_sizes, "random": suite_random,
          "backpress": suite_backpress, "shaper": suite_shaper, "ac10": suite_ac10, "stop": suite_stop}


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--dw", type=int, nargs="*", default=[8, 32])
    ap.add_argument("--suite", nargs="*", default=list(SUITES))
    ap.add_argument("--quick", action="store_true")
    a = ap.parse_args(argv)
    bad = 0
    for dw in a.dw:
        for s in a.suite:
            t0 = time.time()
            try:
                n = SUITES[s](dw, a.quick)
                print(f"PASS {s:10s} DW={dw:2d}: {n} trial ({time.time() - t0:.1f} s)")
            except Fail as e:
                bad += 1
                print(f"FAIL {s:10s} DW={dw:2d}: {e}")
    print("KẾT QUẢ:", "XANH" if not bad else f"{bad} bộ lỗi")
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
