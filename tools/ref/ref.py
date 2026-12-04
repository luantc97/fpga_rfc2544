"""Bản tham chiếu Python của thuật toán bài đo (docs/05 §3–§6) cho các mode throughput (linear, binary),
frame_loss và back_to_back, chạy trên mô hình DUT của dut.py.

Viết độc lập với engine Go, theo tài liệu; engine phải cho cùng chuỗi lần thử và cùng kết luận (AC-14,
sw/internal/engine/ref_test.go). Chỉ thư viện chuẩn.

Dùng:
    python3 -m tools.ref.ref tools/ref/testdata/cases.json > tools/ref/testdata/expected.json
"""

import json
import math
import sys

from tools.ref.dut import compute

P12, P21 = "p1_to_p2", "p2_to_p1"
LOSS_MAX_EPS = 0  # so sánh loss_pct ≤ loss_max_pct đúng như tài liệu, không dung sai


class Stop(Exception):
    def __init__(self, flag=""):
        super().__init__(flag)
        self.flag = flag


class SkipSize(Exception):
    pass


def milli(x):
    return int(math.floor(x * 1000 + 0.5))


def directions(cfg):
    d = cfg["direction"]
    if d == P12:
        return [P12]
    if d == P21:
        return [P21]
    return [P12, P21]


def linear_grid(start, step, mx):
    r, out = start, []
    while r <= mx:
        out.append(r)
        r += step
    if not out or out[-1] < mx:
        out.append(mx)
    return out


def mac_limited(ip_size, dw, clk, line):
    if dw <= 0 or clk == 0 or line == 0:
        return False
    beats = (ip_size + 14 + dw - 1) // dw
    if_fps = clk / beats
    line_fps = line * 1e6 / ((ip_size + 38) * 8)
    return 100 * if_fps / line_fps < 100


def bcast_n(pct):
    if pct <= 0:
        return 0
    return max(1, int(100 / pct + 0.5) - 1)


def b2b_nmax(ip_size, line, b2b_max_s):
    return line * 1000000 * b2b_max_s // ((ip_size + 38) * 8)


class Runner:
    def __init__(self, case):
        self.cfg = case["config"]
        self.m = case["model"]
        self.faults = {f["seq_no"]: f["type"] for f in self.m.get("faults", [])}
        self.seq = 0
        self.dead = False

    # ----------------------------------------------------------------------------------------------------------
    def trial(self, sz, phase, rates, counted, dur_s, pkt_limit=0, rule="loss"):
        failures = 0
        while True:
            if self.dead:
                raise Stop("")
            learn_ok = {}
            for d in rates:
                dm = self.m["dirs"][d]
                learn_ok[d] = not dm.get("no_path", False)
            if not sz["probed"]:
                sz["probed"] = True
                all_bad = True
                for d in sz["dirs"]:
                    if d in rates and not learn_ok[d]:
                        st = "mtu_exceeded" if self.m["dirs"][d].get("ptb") else "no_path"
                        sz["scorable"][d] = False
                        sz["verdict"][d]["status"] = st
                        sz["verdict"][d]["max_pass_pct"] = None
                    else:
                        all_bad = False
                if all_bad:
                    raise SkipSize()
            cnt = {d: bool(counted.get(d)) and sz["scorable"][d] for d in counted}
            self.seq += 1
            seq = self.seq
            fault = self.faults.get(seq, "")
            recs = {}
            stop = None
            valid = True
            flags = []
            if fault in ("timeout", "rejected"):
                for d in sorted(rates):
                    recs[d] = self.record(seq, phase, rates[d], False, cnt.get(d, False), 0, 0, 0, 0, pkt_limit, rule)
                self.append(sz, recs)
                raise Stop("")
            data = {}
            for d in sorted(rates):
                dm = self.m["dirs"][d]
                data[d] = compute(self.m, dm, sz["ip_size"], rates[d], dur_s * 1000, pkt_limit, sz["bcast_n"])
            if fault in ("link_down", "link_dead"):
                valid = False
                if fault == "link_dead":
                    self.dead = True
            if fault == "neighbor":
                valid = False
                flags.append("neighbor_changed")
                stop = Stop("neighbor_changed")
            if stop is None and fault == "mode_change":
                valid = False
                stop = Stop("")
            for d in sorted(rates):
                x = data[d]
                good = x["tx_pkts"] - x["lost"] + x["rx_extra"]
                if self.m["dirs"][d].get("no_path"):
                    good = 0
                r = self.record(seq, phase, rates[d], valid, cnt.get(d, False), x["tx_pkts"], good, x["pause"], 0,
                                pkt_limit, rule)
                r["flags"] = list(flags)
                recs[d] = r
            self.append(sz, recs)
            if stop is not None:
                raise stop
            if not valid:
                failures += 1
                if failures > 1:
                    raise Stop("")
                continue
            self.note_monotonic(sz, recs, cnt)
            return {"seq": seq, "recs": recs, "counted": cnt}

    def record(self, seq, phase, rate, valid, counted, tx, rx_good, pause, _unused, pkt_limit, rule):
        lost = tx - rx_good
        loss_pct = 100 * lost / tx if tx > 0 else 0.0
        if rule == "b2b":
            ok = valid and pkt_limit > 0 and tx == pkt_limit and lost == 0 and rx_good == pkt_limit
        else:
            ok = valid and tx > 0 and lost >= 0 and loss_pct <= self.cfg["loss_max_pct"]
        return {"seq_no": seq, "phase": phase, "rate_milli": rate, "valid": valid, "pass": ok, "counted": counted,
                "tx_pkts": tx, "lost": lost, "pause_rx": pause, "pkt_limit": pkt_limit, "flags": []}

    def append(self, sz, recs):
        for d in sorted(recs):
            sz["trials"][d].append(recs[d])

    def note_monotonic(self, sz, recs, cnt):
        for d, r in recs.items():
            if not sz["scorable"].get(d) or not r["valid"]:
                continue
            rate = r["rate_milli"]
            if cnt.get(d):
                if not r["pass"]:
                    if d not in sz["min_fail"] or rate < sz["min_fail"][d]:
                        sz["min_fail"][d] = rate
                continue
            if r["phase"] not in ("coarse", "fine", "search", "verify"):
                continue
            if d in sz["min_fail"] and r["pass"] and rate > sz["min_fail"][d]:
                add_flag(sz["verdict"][d], "non_monotonic")

    # ----------------------------------------------------------------------------------------------------------
    def all_rates(self, sz, r):
        return {d: r for d in sz["dirs"]}

    def throughput(self, sz):
        for d in sz["dirs"]:
            if sz["scorable"][d]:
                sz["verdict"][d]["status"] = "pending"
        if self.cfg["throughput"]["search"] == "binary":
            self.binary(sz)
        else:
            self.linear(sz)
        self.finish(sz)

    def linear(self, sz):
        c = self.cfg
        start, step, mx = milli(c["rate"]["start"]), milli(c["rate"]["step"]), milli(c["rate"]["max"])
        lp, ff = {}, {}
        for r in linear_grid(start, step, mx):
            counted = {d: True for d in sz["dirs"] if sz["scorable"][d] and d not in ff}
            if not counted:
                break
            o = self.trial(sz, "coarse", self.all_rates(sz, r), counted, c["trial_s"])
            for d in sz["dirs"]:
                if not o["counted"].get(d):
                    continue
                if o["recs"][d]["pass"]:
                    lp[d] = r
                else:
                    ff[d] = r
        if c["rate"].get("step_fine") is not None:
            fine = milli(c["rate"]["step_fine"])
            F, levels = {}, set()
            for d in sz["dirs"]:
                if not sz["scorable"][d] or d not in lp or d not in ff:
                    continue
                F[d] = set()
                r = lp[d] + fine
                while r < ff[d]:
                    F[d].add(r)
                    levels.add(r)
                    r += fine
            done = set()
            for r in sorted(levels):
                counted = {d: True for d in sz["dirs"] if r in F.get(d, ()) and d not in done}
                if not counted:
                    continue
                o = self.trial(sz, "fine", self.all_rates(sz, r), counted, c["trial_s"])
                for d in sz["dirs"]:
                    if not o["counted"].get(d):
                        continue
                    if o["recs"][d]["pass"]:
                        lp[d] = r
                    else:
                        done.add(d)
        for d in sz["dirs"]:
            if not sz["scorable"][d]:
                continue
            v = sz["verdict"][d]
            if d not in ff and d in lp:
                v["status"], v["max_pass_milli"] = "at_max", lp[d]
            elif d not in lp:
                v["status"], v["max_pass_milli"] = "below_start", None
            else:
                v["status"], v["max_pass_milli"] = "ok", lp[d]

    def binary(self, sz):
        c = self.cfg
        start, mx = milli(c["rate"]["start"]), milli(c["rate"]["max"])
        res = milli(c["throughput"]["resolution_pct"])
        sts, ts = c["throughput"]["search_trial_s"], c["trial_s"]
        lo, hi, at_max = {}, {d: mx for d in sz["dirs"]}, set()
        o = self.trial(sz, "search", self.all_rates(sz, mx), {d: True for d in sz["dirs"]}, sts)
        for d in sz["dirs"]:
            if o["counted"].get(d) and o["recs"][d]["pass"]:
                at_max.add(d)
                lo[d] = mx

        def lo_eff(d):
            return lo.get(d, start)

        while True:
            best, best_w = None, 0
            for d in sz["dirs"]:
                if not sz["scorable"][d] or d in at_max:
                    continue
                w = hi[d] - lo_eff(d)
                if w > res and w > best_w:
                    best, best_w = d, w
            if best is None:
                break
            r = (lo_eff(best) + hi[best] + 1) // 2
            counted = {}
            for d in sz["dirs"]:
                if not sz["scorable"][d] or d in at_max:
                    continue
                in_lo = (r >= start) if d not in lo else (r > lo[d])
                if in_lo and r < hi[d]:
                    counted[d] = True
            o = self.trial(sz, "search", self.all_rates(sz, r), counted, sts)
            for d in sz["dirs"]:
                if not o["counted"].get(d):
                    continue
                if o["recs"][d]["pass"]:
                    lo[d] = r
                else:
                    hi[d] = r

        target, retries, pending, final, status, unstable = {}, {}, set(), {}, {}, set()
        for d in sz["dirs"]:
            if sz["scorable"][d]:
                target[d] = lo_eff(d)
                pending.add(d)
        while pending:
            for r in sorted({target[d] for d in pending}):
                counted = {d: True for d in sz["dirs"] if d in pending and target[d] == r}
                o = self.trial(sz, "verify", self.all_rates(sz, r), counted, ts)
                for d in sz["dirs"]:
                    if not counted.get(d):
                        continue
                    if not o["counted"].get(d):
                        pending.discard(d)
                        continue
                    if o["recs"][d]["pass"]:
                        final[d] = r
                        pending.discard(d)
                        continue
                    unstable.add(d)
                    if r <= start:
                        status[d] = "below_start"
                        pending.discard(d)
                        continue
                    retries[d] = retries.get(d, 0) + 1
                    if retries[d] > 3:
                        status[d] = "invalid"
                        pending.discard(d)
                        continue
                    target[d] = max(r - res, start)
        for d in sz["dirs"]:
            if not sz["scorable"][d]:
                continue
            v = sz["verdict"][d]
            v["max_pass_milli"] = final.get(d)
            if d in final and d in at_max and final[d] == mx:
                v["status"] = "at_max"
            elif d in final:
                v["status"] = "ok"
            else:
                v["status"] = status.get(d, "invalid")
            if d in unstable:
                add_flag(v, "unstable")

    def finish(self, sz):
        for d in sz["dirs"]:
            v = sz["verdict"][d]
            for t in sz["trials"][d]:
                if t["phase"] not in ("coarse", "fine", "search", "verify"):
                    continue
                if t["counted"] and t["valid"] and t["lost"] < 0:
                    add_flag(v, "anomaly")
                if t["pause_rx"] > 0:
                    add_flag(v, "pause_seen")
            if sz["mac_limited"]:
                add_flag(v, "mac_limited")

    # ----------------------------------------------------------------------------------------------------------
    def frame_loss(self, sz):
        c = self.cfg
        start, step, r = milli(c["rate"]["start"]), milli(c["rate"]["step"]), milli(c["rate"]["max"])
        pts = {d: [] for d in sz["dirs"]}
        zero = 0
        while True:
            o = self.trial(sz, "frame_loss", self.all_rates(sz, r), {d: True for d in sz["dirs"]}, c["trial_s"])
            all_zero = True
            for d in sz["dirs"]:
                if not o["counted"].get(d):
                    continue
                rec = o["recs"][d]
                pts[d].append([o["seq"], rec["rate_milli"], rec["lost"]])
                if rec["lost"] != 0:
                    all_zero = False
            zero = zero + 1 if all_zero else 0
            sz["mode"] = pts
            if zero == 2 or r <= start:
                break
            r = max(r - step, start)

    def back_to_back(self, sz):
        c = self.cfg["back_to_back"]
        line = self.m["line_rate_mbps"]
        nmax = b2b_nmax(sz["ip_size"], line, c["b2b_max_s"])
        res = c["resolution_frames"] if c.get("resolution_frames") is not None else max(1, nmax // 1000)
        reps = {d: [] for d in sz["dirs"]}
        for _ in range(c["repeats"]):
            lo, hi, done, at_max = {}, {}, set(), set()
            o = self.trial(sz, "back_to_back", self.all_rates(sz, 100000), {d: True for d in sz["dirs"]},
                           c["b2b_max_s"] + 1, nmax, "b2b")
            for d in sz["dirs"]:
                if not o["counted"].get(d):
                    continue
                if o["recs"][d]["pass"]:
                    lo[d] = nmax
                    done.add(d)
                    at_max.add(d)
                else:
                    lo[d], hi[d] = 0, nmax
            while True:
                best, best_w = None, 0
                for d in sz["dirs"]:
                    if not sz["scorable"][d] or d in done:
                        continue
                    w = hi.get(d, 0) - lo.get(d, 0)
                    if w > res and w > best_w:
                        best, best_w = d, w
                if best is None:
                    break
                n = (lo[best] + hi[best]) // 2
                counted = {d: True for d in sz["dirs"]
                           if sz["scorable"][d] and d not in done and lo.get(d, 0) < n < hi.get(d, 0)}
                o = self.trial(sz, "back_to_back", self.all_rates(sz, 100000), counted, c["b2b_max_s"] + 1, n, "b2b")
                for d in sz["dirs"]:
                    if not o["counted"].get(d):
                        continue
                    if o["recs"][d]["pass"]:
                        lo[d] = n
                    else:
                        hi[d] = n
            for d in sz["dirs"]:
                if sz["scorable"][d]:
                    reps[d].append([lo.get(d, 0), d in at_max])
            sz["mode"] = reps

    # ----------------------------------------------------------------------------------------------------------
    def run(self):
        c = self.cfg
        sizes = c["ip_sizes"]
        passes = [False, True] if c.get("broadcast_pct", 0) > 0 else [False]
        out, status = [], "completed"
        try:
            for s in sizes:
                for bc in passes:
                    sz = self.new_size(s, bc)
                    out.append(sz)
                    try:
                        getattr(self, c["mode"])(sz)
                    except SkipSize:
                        pass
                    except Stop as e:
                        for d in sz["dirs"]:
                            v = sz["verdict"][d]
                            if v["status"] in ("", "pending"):
                                v["status"], v["max_pass_milli"] = "invalid", None
                            if e.flag:
                                add_flag(v, e.flag)
                        if c["mode"] == "throughput":
                            self.finish(sz)
                        raise
        except Stop:
            status = "error"
        return {"status": status, "sizes": [self.export(sz) for sz in out]}

    def new_size(self, s, bc):
        dirs = directions(self.cfg)
        m = self.m
        return {"ip_size": s, "broadcast": bc, "bcast_n": bcast_n(self.cfg["broadcast_pct"]) if bc else 0,
                "dirs": dirs, "scorable": {d: True for d in dirs}, "probed": False, "min_fail": {},
                "verdict": {d: {"status": "not_measured", "flags": [], "max_pass_milli": None} for d in dirs},
                "trials": {d: [] for d in dirs}, "mode": None,
                "mac_limited": mac_limited(s, m.get("dw", 8), m.get("port_clk_hz", 0), m["line_rate_mbps"])}

    def export(self, sz):
        out = {"ip_size": sz["ip_size"], "broadcast": sz["broadcast"], "directions": {}}
        for d in sz["dirs"]:
            v = sz["verdict"][d]
            out["directions"][d] = {
                "status": v["status"], "max_pass_milli": v.get("max_pass_milli"), "flags": sorted(v["flags"]),
                "trials": [[t["seq_no"], t["phase"], t["rate_milli"], t["counted"], t["pass"], t["valid"],
                            t["tx_pkts"], t["lost"], t["pkt_limit"]] for t in sz["trials"][d]],
            }
            if sz["mode"] is not None and d in sz["mode"]:
                out["directions"][d]["mode"] = sz["mode"][d]
        return out


def add_flag(v, f):
    if f not in v["flags"]:
        v["flags"].append(f)


def run_case(case):
    return Runner(case).run()


def main(argv):
    cases = json.load(open(argv[1]))
    out = [{"name": c["name"], **run_case(c)} for c in cases]
    json.dump(out, sys.stdout, indent=1, sort_keys=True)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main(sys.argv)
