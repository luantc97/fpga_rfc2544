"""Bộ sinh vector cho RTL (C1, 03 §6), cho cả `DW` = 8 và `DW` = 32.

    python3 -m model.vectors              ghi lại thư mục vectors/
    python3 -m model.vectors --check      sinh lại vào thư mục tạm và so với vectors/ (khác → mã thoát 1)

Mỗi kịch bản là một thư mục `vectors/<tên>/` gồm, cho mỗi DW ∈ {8, 32}:
    dw<DW>.axis   mỗi dòng một beat: tdata (byte 0 bên trái) | tkeep tlast tuser
    dw<DW>.json   cấu hình (theo tên thanh ghi 04), danh sách khung kèm thời điểm, bộ đếm kỳ vọng
Định dạng chi tiết: vectors/README.md.
"""

from __future__ import annotations

import argparse
import filecmp
import json
import sys
import tempfile
from pathlib import Path

from . import axis as A
from . import checker as K
from . import classifier as C
from . import foreign as F
from . import packet as P
from . import tx as T

ROOT = Path(__file__).resolve().parent.parent
OUT = ROOT / "vectors"
DWS = (8, 32)

# Tham số chung của các kịch bản (theo vector chuẩn 03 §6).
P1 = dict(mac="02:00:00:00:00:01", ip4="10.0.1.10", ip6="fd00:1::10")
P2 = dict(mac="02:00:00:00:00:02", ip4="10.0.2.10", ip6="fd00:2::10")
LINE = {8: (10000, 156_250_000), 32: (40000, 156_250_000)}  # (LINE_RATE_MBPS, PORT_CLK_HZ) dùng trong vector

SIZES_V4 = [46, 47, 48, 49, 50, 51, 52, 53, 63, 64, 65, 66, 67, 68, 69, 70, 71, 72, 127, 128, 1500, 1599, 1600]
SIZES_V6 = [s for s in SIZES_V4 if s >= 64]


def stream(ip_ver=4, ip_size=64, **kw) -> P.StreamCfg:
    return P.StreamCfg(
        ip_ver=ip_ver, ip_size=ip_size, dst_mac=P2["mac"], src_mac=P1["mac"], ipv4_src=P1["ip4"],
        ipv4_dst=P2["ip4"], ipv6_src=P1["ip6"], ipv6_dst=P2["ip6"], **kw
    )


def rx_port(ip_ver=4, mask=0, mcast=("01:00:5e:00:00:fb",)) -> C.RxPortCfg:
    return C.RxPortCfg(ip_ver=ip_ver, port_mac=P2["mac"], ipv4=P2["ip4"], ipv6=P2["ip6"], mcast_macs=tuple(mcast),
                       cls_to_linux=mask)


# ---------------------------------------------------------------------------
# Ánh xạ cấu hình → tên thanh ghi (04 §2)
# ---------------------------------------------------------------------------

def _hex(v: int) -> str:
    return f"0x{v:X}"


def tx_regs(cfg: T.TrialCfg) -> dict:
    st = cfg.stream
    ii, fi = T.inc_regs(cfg.inc)
    i2, f2 = T.inc_regs(cfg.inc2)
    ip6 = lambda a: [_hex(int.from_bytes(P.ip_bytes(a, 6)[4 * i: 4 * i + 4], "big")) for i in range(4)]  # noqa: E731
    r = {
        "PORT_CTRL.IP_VER": 0 if st.ip_ver == 4 else 1,
        "PORT_CTRL.UDP_CSUM_V4": int(st.udp_csum_v4),
        "IP_SIZE": st.ip_size,
        "RATE_INC_INT": ii,
        "RATE_INC_FRAC": _hex(fi),
        "UDP_PORTS": _hex((st.udp_src << 16) | st.udp_dst),
        "DST_MAC": _hex(P.mac_to_int(st.dst_mac)),
        "SRC_MAC": _hex(P.mac_to_int(st.src_mac)),
        "IPV4_SRC": _hex(int.from_bytes(P.ip_bytes(st.ipv4_src, 4), "big")),
        "IPV4_DST": _hex(int.from_bytes(P.ip_bytes(st.ipv4_dst, 4), "big")),
        "IPV4_HDR_CSUM": _hex(P.ipv4_hdr_csum(st)) if st.ip_ver == 4 else "0x0",
        "TOS_TTL": _hex((st.tos << 8) | st.ttl),
        "IPV6_SRC": ip6(st.ipv6_src),
        "IPV6_DST": ip6(st.ipv6_dst),
        "INJ_CTRL": _hex((int(cfg.inj.enable) << 31) | sum(1 << i for i, k in enumerate(T.INJ_TYPES)
                                                            if getattr(cfg.inj, f"{k}_n"))),
        "INJ_DROP_N": cfg.inj.drop_n,
        "INJ_DUP_N": cfg.inj.dup_n,
        "INJ_REORDER_N": cfg.inj.reorder_n,
        "INJ_CORRUPT_N": cfg.inj.corrupt_n,
        "PKT_LIMIT": cfg.pkt_limit,
        "RATE2_INC_INT": i2,
        "RATE2_INC_FRAC": _hex(f2),
        "BURST_N": cfg.burst_n,
        "BURST_PERIOD": cfg.burst_period,
        "BCAST_N": cfg.bcast_n,
        "SEQ_START": _hex(cfg.seq_start),
        "TRIAL_ID": cfg.trial_id,
        "TRIAL_DURATION": cfg.duration,
        "TRIAL_PHASE2": cfg.phase2,
        "LEARN_INTERVAL": cfg.learn_interval,
        "TRIAL_CTRL.LEARN": int(cfg.learning),
    }
    return r


def rx_regs(port: C.RxPortCfg, ck: K.Checker) -> dict:
    mac_list = list(port.mcast_macs)
    return {
        "PORT_CTRL.IP_VER": 0 if port.ip_ver == 4 else 1,
        "SRC_MAC": _hex(P.mac_to_int(port.port_mac)),
        "IPV4_SRC": _hex(int.from_bytes(P.ip_bytes(port.ipv4, 4), "big")),
        "IPV6_SRC": [_hex(int.from_bytes(P.ip_bytes(port.ipv6, 6)[4 * i: 4 * i + 4], "big")) for i in range(4)],
        "UDP_PORTS.DST_PORT": port.test_port,
        "MCAST_MAC": [_hex(P.mac_to_int(m)) for m in mac_list],
        "MCAST_EN": _hex((1 << len(mac_list)) - 1),
        "CLS_TO_LINUX": _hex(port.cls_to_linux),
        "TRIAL_ID": ck.trial_id,
        "SEQ_START": _hex(ck.seq_start),
        "HIST_OFFSET": ck.hist_offset,
        "HIST_SHIFT": ck.hist_shift,
    }


# ---------------------------------------------------------------------------
# Ghi kịch bản
# ---------------------------------------------------------------------------

def nbeats(frame: bytes, dw: int) -> int:
    return -(-len(frame) // dw)


def _write(outdir: Path, name: str, dw: int, frames: list, meta: dict) -> None:
    d = outdir / name
    d.mkdir(parents=True, exist_ok=True)
    A.write_beats(d / f"dw{dw}.axis", [(f, e) for f, e in frames], dw)
    sop = 0
    for i, (f, _) in enumerate(frames):
        meta["frames"][i]["sop_beat"] = sop
        meta["frames"][i]["nbeats"] = nbeats(f, dw)
        meta["frames"][i]["len"] = len(f)
        sop += nbeats(f, dw)
    with open(d / f"dw{dw}.json", "w", encoding="utf-8") as fh:
        json.dump(meta, fh, indent=1, ensure_ascii=False, sort_keys=False)
        fh.write("\n")


def write_tx(outdir: Path, name: str, desc: str, cfg: T.TrialCfg) -> T.TxResult:
    r = T.run_tx(cfg)
    meta = {
        "scenario": name,
        "kind": "tx",
        "contract": "C1 v1.0",
        "dw": cfg.dw,
        "description": desc,
        "model_assumptions": "1 chu kỳ txk_clk = 1 tick tb_clk; start_tb = 0; MAC giữ nhịp line rate "
                             "(mac_pace) nếu mac_pace = true",
        "config": {"regs": tx_regs(cfg), "line_rate_mbps": LINE[cfg.dw][0], "port_clk_hz": LINE[cfg.dw][1],
                   "start_tb": cfg.start_tb, "mac_pace": cfg.mac_pace_inc is not None},
        "field_offsets": P.field_offsets(cfg.stream.ip_ver),
        "frames": [
            {"index": i, "sop_tb": f.sop_tb, "kind": f.kind, "seq": f.seq, "tx_ts": f.sop_tb, "inj": f.inj}
            for i, f in enumerate(r.frames)
        ],
        "expected": {"tx": r.counters, "end_tb": r.end_tb, "wire_frames": len(r.frames)},
    }
    _write(outdir, name, cfg.dw, [(f.frame, False) for f in r.frames], meta)
    return r


def run_rx(port: C.RxPortCfg, ck: K.Checker, items: list) -> tuple[dict, list]:
    """items: (khung, err, rx_tb). Trả (kỳ vọng, danh sách mô tả khung)."""
    cl = C.Classifier(port)
    ck.clear()
    desc = []
    for i, (f, err, tb) in enumerate(items):
        res = cl.process(f, err)
        chk = None
        if res.dest in ("checker", "bcast"):
            chk = ck.process(f, tb, bcast=res.dest == "bcast")
        desc.append({"index": i, "rx_tb": tb, "err": int(err), "category": res.category, "dest": res.dest,
                     "check": chk})
    snap = ck.snapshot()
    hist = snap.pop("hist")
    exp = {"cls": dict(cl.counters), "checker": snap, "hist": hist}
    return exp, desc


def schedule_rx(frames: list, dw: int, start_tb: int = 100, gap: int = 0, tbs: list | None = None) -> list:
    """Gán rx_tb cho từng khung: liền nhau (cách `gap` chu kỳ) hoặc theo `tbs` (được đẩy lùi nếu chồng)."""
    out, t = [], start_tb
    for i, (f, err) in enumerate(frames):
        if tbs is not None:
            t = max(t, tbs[i])
        out.append((f, err, t))
        t += nbeats(f, dw) + gap
    return out


def write_rx(outdir: Path, name: str, desc: str, dw: int, port: C.RxPortCfg, ck: K.Checker, items: list,
             mask_variants: list | None = None, tx_pkts: int | None = None, extra: dict | None = None) -> dict:
    exp, fdesc = run_rx(port, ck, items)
    meta = {
        "scenario": name,
        "kind": "rx",
        "contract": "C1 v1.0",
        "dw": dw,
        "description": desc,
        "model_assumptions": "Khung i có SOP tại timebase = frames[i].rx_tb; beat trong khung liền nhau",
        "config": {"regs": rx_regs(port, ck)},
        "frames": fdesc,
        "expected": exp,
    }
    if tx_pkts is not None:
        meta["expected"]["score"] = K.score(tx_pkts, exp["checker"])
        meta["expected"]["tx_pkts"] = tx_pkts
    if mask_variants:
        variants = []
        for m in mask_variants:
            p2 = C.RxPortCfg(**{**port.__dict__, "cls_to_linux": m})
            e2, d2 = run_rx(p2, K.Checker(ck.trial_id, ck.seq_start, ck.hist_offset, ck.hist_shift), items)
            variants.append({"CLS_TO_LINUX": _hex(m), "cls": e2["cls"], "dest": [x["dest"] for x in d2]})
        meta["mask_variants"] = variants
    if extra:
        meta.update(extra)
    _write(outdir, name, dw, [(f, e) for f, e, _ in items], meta)
    return meta


# ---------------------------------------------------------------------------
# Các kịch bản
# ---------------------------------------------------------------------------

def tcfg(dw: int, st: P.StreamCfg, rate_pct=100, **kw) -> T.TrialCfg:
    lr, clk = LINE[dw]
    return T.TrialCfg(stream=st, dw=dw, inc=T.rate_to_inc(rate_pct, lr, clk), mac_pace_inc=T.rate_to_inc(100, lr, clk),
                      **kw)


def gen_golden(outdir: Path) -> None:
    for ver, name in ((4, "golden_v4_64"), (6, "golden_v6_64")):
        st = stream(ver, 64)
        f = P.build_frame(st, 1, 0x1000, 1)
        for dw in DWS:
            meta = {"scenario": name, "kind": "frame", "contract": "C1 v1.0", "dw": dw,
                    "description": f"Vector chuẩn {'V4-64-A' if ver == 4 else 'V6-64-A'} (03 §6)",
                    "config": {"seq": 1, "tx_ts": 0x1000, "trial_id": 1, "learning": 0, "src_port": 0},
                    "field_offsets": P.field_offsets(ver),
                    "frames": [{"index": 0}]}
            _write(outdir, name, dw, [(f, False)], meta)


def gen_tx(outdir: Path) -> None:
    for dw in DWS:
        for ver, sizes in ((4, SIZES_V4), (6, SIZES_V6)):
            for s in sizes:
                write_tx(outdir, f"tx_size_v{ver}_{s:04d}", f"100 %, 3 gói, IPv{ver}, ip_size {s}",
                         tcfg(dw, stream(ver, s), pkt_limit=3))
        write_tx(outdir, "tx_udp_csum_off_v4", "UDP_CSUM_V4 = 0: checksum UDP phát 0x0000",
                 tcfg(dw, stream(4, 64, udp_csum_v4=False), pkt_limit=2))
        write_tx(outdir, "tx_tos_ttl", "TOS/TC = 0xB8, TTL/Hop limit = 3, src_port = p2",
                 tcfg(dw, stream(6, 100, tos=0xB8, ttl=3, src_port_bit=1), pkt_limit=2))
        inj = T.InjCfg(True, drop_n=7, dup_n=11, reorder_n=13, corrupt_n=5)
        write_tx(outdir, "tx_inject_v4_128", "Chèn lỗi drop 7, dup 11, reorder 13, corrupt 5; 120 seq",
                 tcfg(dw, stream(4, 128), pkt_limit=120, inj=inj))
        write_tx(outdir, "tx_inject_v6_64", "Chèn lỗi trên IPv6 64 B (payload rỗng: corrupt bị bỏ qua)",
                 tcfg(dw, stream(6, 64), pkt_limit=120, inj=inj))
        write_tx(outdir, "tx_bcast", "BCAST_N = 5, 23 seq: 4 khung broadcast",
                 tcfg(dw, stream(4, 64), pkt_limit=23, bcast_n=5))
        write_tx(outdir, "tx_burst", "Chùm 4 khung mỗi 300 tick, trial 1000 tick",
                 tcfg(dw, stream(4, 64), duration=1000, burst_n=4, burst_period=300))
        write_tx(outdir, "tx_phase2", "50 % rồi 20 % từ tick 600, trial 1500 tick",
                 tcfg(dw, stream(4, 64), rate_pct=50, duration=1500, phase2=600,
                      inc2=T.rate_to_inc(20, *LINE[dw])))
        write_tx(outdir, "tx_seq_wrap", "SEQ_START = 2^32 − 6, reorder 4 và dup 9 qua điểm quay vòng",
                 tcfg(dw, stream(4, 64), pkt_limit=14, seq_start=(1 << 32) - 6,
                      inj=T.InjCfg(True, reorder_n=4, dup_n=9)))
        write_tx(outdir, "tx_learning", "Learning: mỗi 100 tick một gói, trial 1000 tick",
                 T.TrialCfg(stream=stream(4, 64), dw=dw, learning=True, learn_interval=100, duration=1000,
                            trial_id=0))
        write_tx(outdir, "tx_rate_33333", "33,333 %, 64 B, trial 2000 tick",
                 tcfg(dw, stream(4, 64), rate_pct="33.333", duration=2000))


def _test_frame(ver, size, seq, ts, trial_id=1, **kw):
    return P.build_frame(stream(ver, size), seq, ts, trial_id, **kw)


def gen_rx(outdir: Path) -> None:
    for dw in DWS:
        # Mọi kích thước biên, liền nhau, latency cố định 500 tick.
        for ver, sizes in ((4, SIZES_V4), (6, SIZES_V6)):
            frames, t, items = [], 1000, []
            for i, s in enumerate(sizes):
                f = _test_frame(ver, s, i, t - 500)
                items.append((f, False, t))
                t += nbeats(f, dw)
            write_rx(outdir, f"rx_sizes_v{ver}", f"Mọi ip_size biên IPv{ver}, liền nhau, latency 500 tick", dw,
                     rx_port(ver), K.Checker(), items, tx_pkts=len(sizes))

        # Khung nhỏ nhất liền nhau (DW = 32: 1 gói / 2 chu kỳ).
        items, t = [], 200
        for i in range(64):
            f = _test_frame(4, 46, i, t - 300)
            items.append((f, False, t))
            t += nbeats(f, dw)
        write_rx(outdir, "rx_min_back_to_back", "64 gói 46 B liền nhau", dw, rx_port(4), K.Checker(), items,
                 tx_pkts=64)

        # Gói lạ: mọi loại, mọi tổ hợp mask.
        ff = F.foreign_frames(P2["mac"], P1["mac"], P2["ip4"], P1["ip4"], P2["ip6"], P1["ip6"])
        frames = [(f, e) for _, f, e, _ in ff]
        frames.append((_test_frame(4, 64, 0, 0), False))
        frames.append((_test_frame(4, 64, 1, 0, dst_mac=P.BROADCAST_MAC), False))
        frames.append((P.build_frame(stream(4, 64).with_(dst_mac="01:00:5e:00:00:fb"), 1, 0, 1), False))
        items = schedule_rx(frames, dw, gap=1)
        write_rx(outdir, "rx_foreign_v4", "Mọi loại gói lạ (02 §4.1) + 1 test + 1 broadcast + 1 multicast; "
                 "mask_variants cho mọi giá trị CLS_TO_LINUX", dw, rx_port(4), K.Checker(), items,
                 mask_variants=list(range(64)),
                 extra={"frame_names": [n for n, _, _, _ in ff] + ["test", "test_bcast", "test_mcast"]})
        items6 = schedule_rx([(f, e) for _, f, e, _ in ff] + [(_test_frame(6, 64, 0, 0), False)], dw)
        write_rx(outdir, "rx_foreign_v6", "Như rx_foreign_v4 nhưng cổng đo IPv6", dw, rx_port(6), K.Checker(),
                 items6, mask_variants=[0, 0x3F], extra={"frame_names": [n for n, _, _, _ in ff] + ["test_v6"]})

        # Seq: thứ tự, gap, dup, late, late_old, payload_err, sai độ dài, stale, learning, broadcast.
        seqs = [0, 1, 2, 5, 4, 4, 3, 6, 7, 80, 10, 81, 81, 82]
        frames = [(_test_frame(4, 128, s, 0), False) for s in seqs]
        bad = bytearray(_test_frame(4, 128, 83, 0))
        bad[P.V4_PAYLOAD_OFF + 10] ^= 0x80
        frames.append((bytes(bad), False))
        frames.append((_test_frame(4, 128, 84, 0)[:-4], False))  # khung ngắn hơn total length
        frames.append((_test_frame(4, 128, 85, 0, trial_id=7), False))  # stale
        frames.append((_test_frame(4, 128, 0, 0, trial_id=0, learning=True), False))  # learning
        frames.append((_test_frame(4, 128, 86, 0, dst_mac=P.BROADCAST_MAC), False))
        frames.append((_test_frame(4, 128, 86, 0), False))
        items = schedule_rx(frames, dw, start_tb=1000, gap=3)
        write_rx(outdir, "rx_seq_events", "in-order, gap, late, dup, late_old, payload_err, sai độ dài, stale, "
                 "learning, broadcast", dw, rx_port(4), K.Checker(), items, tx_pkts=87)

        # Seq quay vòng.
        start = (1 << 32) - 10
        order = [0, 1, 2, 4, 3, 5, 5, 6, 9, 10, 8, 11, 12, 14, 13, 20]
        frames = [(_test_frame(6, 200, (start + o) & 0xFFFFFFFF, 0), False) for o in order]
        items = schedule_rx(frames, dw, start_tb=50)
        write_rx(outdir, "rx_seq_wrap", "SEQ_START = 2^32 − 10, mất/đảo/trùng qua điểm quay vòng", dw, rx_port(6),
                 K.Checker(seq_start=start), items, tx_pkts=21)

        # Latency qua mọi bin, âm, bão hòa 32 bit; jitter.
        off, sh = 100, 3
        lats = [-5, 0, 99] + [off + (b - 1) * (1 << sh) + (b % (1 << sh)) for b in range(1, 63)] + \
               [off + 62 * (1 << sh), (1 << 32) + 7, 1234]
        frames, tbs, t = [], [], 1 << 33
        for i, lat in enumerate(lats):
            f = _test_frame(4, 64, i, t - lat)
            frames.append((f, False))
            tbs.append(t)
            t += nbeats(f, dw) + 2
        items = [(f, e, tb) for (f, e), tb in zip(frames, tbs)]
        write_rx(outdir, "rx_latency_bins", "Latency qua bin 0…63 (HIST_OFFSET = 100, HIST_SHIFT = 3), latency âm, "
                 "vượt 2^32", dw, rx_port(4), K.Checker(hist_offset=off, hist_shift=sh), items, tx_pkts=len(lats))

        # iat_max: dòng đều, có một khoảng nghỉ.
        frames = [(_test_frame(4, 64, i, 0), False) for i in range(20)]
        tbs = [10_000 + 40 * i + (5000 if i >= 12 else 0) for i in range(20)]
        items = schedule_rx(frames, dw, tbs=tbs)
        write_rx(outdir, "rx_iat", "Dòng đều 40 tick, ngừng 5000 tick sau gói 11 (cho reset/iat_max)", dw,
                 rx_port(4), K.Checker(), items, tx_pkts=20)

        # Lỗi FCS trên gói test: bị đếm rx_err, không vào checker.
        frames = [(_test_frame(4, 64, 0, 0), False), (_test_frame(4, 64, 1, 0), True), (_test_frame(4, 64, 2, 0), False)]
        write_rx(outdir, "rx_fcs_err", "Gói test có tuser = 1 ở beat cuối", dw, rx_port(4), K.Checker(),
                 schedule_rx(frames, dw), tx_pkts=3)

        # Đầu-cuối: TX có chèn lỗi → kênh trễ cố định → RX.
        for ver, size, n, ns in ((4, 128, 400, (10, 53, 71, 29)), (6, 1500, 120, (10, 23, 31, 13))):
            inj = T.InjCfg(True, *ns)
            r = T.run_tx(tcfg(dw, stream(ver, size), pkt_limit=n, inj=inj))
            items = schedule_rx([(f.frame, False) for f in r.frames], dw,
                                tbs=[f.sop_tb + 777 for f in r.frames], start_tb=0)
            write_rx(outdir, f"e2e_inject_v{ver}_{size}", "Đầu ra generator có chèn lỗi qua kênh trễ 777 tick", dw,
                     rx_port(ver), K.Checker(), items, tx_pkts=r.counters["tx_pkts"],
                     extra={"tx_counters": r.counters})


def generate(outdir: Path = OUT) -> None:
    outdir.mkdir(parents=True, exist_ok=True)
    gen_golden(outdir)
    gen_tx(outdir)
    gen_rx(outdir)


def check(outdir: Path = OUT) -> list[str]:
    errs = []
    with tempfile.TemporaryDirectory() as tmp:
        tmpd = Path(tmp)
        generate(tmpd)
        new = {p.relative_to(tmpd) for p in tmpd.rglob("*") if p.is_file()}
        old = {p.relative_to(outdir) for p in outdir.rglob("*") if p.is_file() and p.name != "README.md"}
        for rel in sorted(new - old):
            errs.append(f"thiếu {rel}")
        for rel in sorted(old - new):
            errs.append(f"thừa {rel}")
        for rel in sorted(new & old):
            if not filecmp.cmp(tmpd / rel, outdir / rel, shallow=False):
                errs.append(f"khác {rel}")
    return errs


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--check", action="store_true")
    ap.add_argument("--out", type=Path, default=OUT)
    a = ap.parse_args(argv)
    if a.check:
        errs = check(a.out)
        for e in errs:
            print(e, file=sys.stderr)
        print("model.vectors --check: " + ("SẠCH" if not errs else f"{len(errs)} lỗi"))
        return 1 if errs else 0
    generate(a.out)
    print(f"đã ghi {a.out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
