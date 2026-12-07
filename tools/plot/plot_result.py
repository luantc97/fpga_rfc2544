#!/usr/bin/env python3
"""Vẽ 4 biểu đồ chuẩn từ result.json (docs/06 §3.3).

    python3 -m tools.plot.plot_result result.json -o outdir/

1. throughput.png: max_pass_pct theo kích thước (mỗi chiều một màu); panel dưới chung trục x cho Mb/s IP kèm đường
   line rate (không dùng hai trục y trên một hình).
2. loss_<chiều>.png: loss_pct theo rate_pct, mỗi kích thước một đường, mỗi chiều một hình.
3. latency.png: latency avg (vùng min–max) theo rate_pct.
4. hist_<kích thước>_<chiều>.png: histogram latency của lần thử đạt có tốc độ cao nhất.

Phần tách dữ liệu (series_*) không cần matplotlib để test được ở mọi máy; chỉ phần vẽ cần matplotlib (ADR-011).
"""

import argparse
import json
import os
import sys

DIRS = ("p1_to_p2", "p2_to_p1")
DIR_LABEL = {"p1_to_p2": "P1 → P2", "p2_to_p1": "P2 → P1"}
DIR_COLOR = {"p1_to_p2": "#1f77b4", "p2_to_p1": "#d62728"}
RATE_PHASES = {"linear", "fine", "search", "verify", "frame_loss", "latency"}


def _line_rate_mbps(res):
    ports = res.get("ports") or {}
    for p in ("p1", "p2"):
        v = (ports.get(p) or {}).get("line_rate_mbps")
        if v:
            return v
    return None


def _sizes(res):
    """Các mục results[] không broadcast (broadcast vẽ riêng nếu cần)."""
    return [r for r in res.get("results", []) if not r.get("broadcast")]


def series_throughput(res):
    """{dir: [(ip_size, max_pass_pct, ip_mbps)]} chỉ gồm kích thước có max_pass_pct."""
    out = {d: [] for d in DIRS}
    for r in _sizes(res):
        for d in DIRS:
            v = ((r.get("directions") or {}).get(d) or {}).get("verdict") or {}
            if v.get("max_pass_pct") is not None:
                out[d].append((r["ip_size"], v["max_pass_pct"], v.get("ip_mbps")))
    return {d: s for d, s in out.items() if s}


def series_theory(res):
    """[(ip_size, max_ip_mbps)] ở line rate."""
    return [(r["ip_size"], (r.get("theory") or {}).get("max_ip_mbps")) for r in _sizes(res)
            if (r.get("theory") or {}).get("max_ip_mbps") is not None]


def _rate_trials(r, d):
    t = ((r.get("directions") or {}).get(d) or {}).get("trials") or []
    return [x for x in t if x.get("valid") and x.get("phase") in RATE_PHASES and x.get("rate_pct") is not None
            and x.get("derived")]


def series_loss(res):
    """{dir: {ip_size: [(rate_pct, loss_pct)]}} sắp theo rate; lần thử trùng rate lấy lần sau cùng."""
    out = {}
    for r in _sizes(res):
        for d in DIRS:
            pts = {}
            for t in _rate_trials(r, d):
                pts[t["rate_pct"]] = t["derived"]["loss_pct"]
            if pts:
                out.setdefault(d, {})[r["ip_size"]] = sorted(pts.items())
    return out


def series_latency(res):
    """{(ip_size, dir): [(rate_pct, min, avg, max)]}; ưu tiên số đã hiệu chuẩn."""
    out = {}
    for r in _sizes(res):
        for d in DIRS:
            pts = {}
            for t in _rate_trials(r, d):
                lat = t.get("latency_ns") or {}
                m = lat.get("calibrated") or lat.get("raw")
                if m:
                    pts[t["rate_pct"]] = (m["min"], m["avg"], m["max"])
            if pts:
                out[(r["ip_size"], d)] = [(k,) + v for k, v in sorted(pts.items())]
    return out


def series_histograms(res):
    """{(ip_size, dir): (rate_pct, histogram)} của lần thử đạt có rate cao nhất và có histogram."""
    out = {}
    for r in _sizes(res):
        for d in DIRS:
            best = None
            for t in _rate_trials(r, d):
                if t.get("pass") and t.get("histogram") and (best is None or t["rate_pct"] >= best["rate_pct"]):
                    best = t
            if best:
                out[(r["ip_size"], d)] = (best["rate_pct"], best["histogram"])
    return out


def hist_edges(h):
    """Cận trái của từng bin trong (ns) và độ rộng bin."""
    return [h["offset_ns"] + i * h["bin_ns"] for i in range(len(h["bins"]))], h["bin_ns"]


def plot(res, outdir):
    import matplotlib
    matplotlib.use("Agg")
    import matplotlib.pyplot as plt

    os.makedirs(outdir, exist_ok=True)
    written = []

    def save(fig, name):
        p = os.path.join(outdir, name)
        fig.savefig(p, dpi=120, bbox_inches="tight")
        plt.close(fig)
        written.append(p)

    title = (res.get("test") or {}).get("name") or (res.get("test") or {}).get("id") or ""

    tp = series_throughput(res)
    if tp:
        fig, (a1, a2) = plt.subplots(2, 1, sharex=True, figsize=(8, 7))
        for d, s in tp.items():
            a1.plot([x[0] for x in s], [x[1] for x in s], "o-", color=DIR_COLOR[d], label=DIR_LABEL[d])
            a2.plot([x[0] for x in s if x[2] is not None], [x[2] for x in s if x[2] is not None], "o-",
                    color=DIR_COLOR[d], label=DIR_LABEL[d])
        th = series_theory(res)
        if th:
            a2.plot([x[0] for x in th], [x[1] for x in th], "--", color="gray", label="Line rate (lý thuyết)")
        a1.set_ylabel("Throughput (% line rate)")
        a1.set_ylim(0, 105)
        a2.set_ylabel("Mb/s IP")
        a2.set_xlabel("Kích thước gói IP (byte)")
        a2.set_xscale("log")
        for a in (a1, a2):
            a.grid(True, alpha=0.3)
            a.legend()
        a1.set_title(title)
        save(fig, "throughput.png")

    for d, by_size in series_loss(res).items():
        fig, a = plt.subplots(figsize=(8, 5))
        for size, pts in sorted(by_size.items()):
            a.plot([x[0] for x in pts], [x[1] for x in pts], "o-", label=f"{size} B")
        a.set_xlabel("Tốc độ (% line rate)")
        a.set_ylabel("Mất gói (%)")
        a.set_title(f"{title} — {DIR_LABEL[d]}")
        a.grid(True, alpha=0.3)
        a.legend(title="Kích thước IP")
        save(fig, f"loss_{d}.png")

    lat = series_latency(res)
    if lat:
        fig, a = plt.subplots(figsize=(8, 5))
        for (size, d), pts in sorted(lat.items()):
            x = [p[0] for p in pts]
            line, = a.plot(x, [p[2] for p in pts], "o-", label=f"{size} B {DIR_LABEL[d]}")
            a.fill_between(x, [p[1] for p in pts], [p[3] for p in pts], color=line.get_color(), alpha=0.15)
        a.set_xlabel("Tốc độ (% line rate)")
        a.set_ylabel("Latency (ns), vùng tô = min–max")
        a.set_title(title)
        a.grid(True, alpha=0.3)
        a.legend(fontsize="small")
        save(fig, "latency.png")

    for (size, d), (rate, h) in sorted(series_histograms(res).items()):
        edges, w = hist_edges(h)
        fig, a = plt.subplots(figsize=(8, 4))
        a.bar(edges, h["bins"], width=w, align="edge", color=DIR_COLOR[d])
        a.set_xlabel("Latency (ns)")
        a.set_ylabel("Số gói")
        a.set_title(f"{size} B {DIR_LABEL[d]} @ {rate} % — dưới: {h['underflow']}, trên: {h['overflow']}")
        a.grid(True, alpha=0.3)
        save(fig, f"hist_{size}_{d}.png")

    return written


def main(argv=None):
    ap = argparse.ArgumentParser(description="Vẽ 4 biểu đồ chuẩn từ result.json (docs/06 §3.3)")
    ap.add_argument("result")
    ap.add_argument("-o", "--outdir", default=".")
    a = ap.parse_args(argv)
    with open(a.result, encoding="utf-8") as f:
        res = json.load(f)
    try:
        files = plot(res, a.outdir)
    except ImportError:
        print("cần matplotlib (pip install matplotlib)", file=sys.stderr)
        return 2
    for p in files:
        print(p)
    return 0


if __name__ == "__main__":
    sys.exit(main())
