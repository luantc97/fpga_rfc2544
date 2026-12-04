"""Sinh bộ cấu hình hợp lệ/không hợp lệ để kiểm chéo bộ kiểm Go với schema (+ ràng buộc chéo).

    python3 -m tools.ref.gen_corpus > tools/ref/testdata/config_corpus.json
"""

import copy
import json
import sys

from tools.ref.validate import validate

BASES = [
    {"ip_sizes": [64, 1500], "rate": {"start": 10, "step": 10}},
    {"profile": "rfc2544"},
    {"profile": "rfc2544", "mode": "latency", "ip_version": 6},
    {"mode": "frame_loss", "frame_sizes": [64, 1518], "rate": {"start": 10, "step": 10, "max": 100}},
    {"mode": "back_to_back", "ip_sizes": [46], "back_to_back": {"b2b_max_s": 2, "repeats": 50, "resolution_frames": None}},
    {"mode": "recovery", "ip_sizes": [46], "recovery": {"throughput_pct": 50, "overload_s": 60, "recover_s": 30, "repeats": 5}},
    {"mode": "reset", "ip_sizes": [64, 128], "reset": {"throughput_pct": None, "reset_types": ["power"], "reset_timeout_s": 300,
                                                       "stable_s": 5}, "rate": {"start": 10, "step": 10}},
    {"mode": "burst", "ip_sizes": [46], "burst": {"burst_sizes": [16, 64], "burst_max_period_us": 1000, "resolution_pct": 1}},
    {"mode": "latency", "ip_sizes": [494], "latency": {"rate_from": "manual", "rate_pct": 50, "repeats": 3, "latency_s": 10,
                                                       "dut_type": "bit_forwarding"}},
    {"name": "đủ trường", "profile": "basic", "mode": "throughput", "ip_version": 4, "direction": "p2_to_p1",
     "ip_sizes": [46, 1600], "rate": {"start": 0.001, "step": 0.5, "max": 99.999, "step_fine": 0.25}, "trial_s": 300,
     "loss_max_pct": 99.9, "learn_wait_s": 10, "settle_s": 60, "broadcast_pct": 50,
     "throughput": {"search": "binary", "resolution_pct": 0.001, "search_trial_s": 1}, "frame_loss": {}},
]

# (đường dẫn, giá trị) — None trong đường dẫn cuối = xóa khóa.
MUTATIONS = [
    (["name"], "x" * 64), (["name"], "x" * 65), (["name"], 5),
    (["profile"], "ver1"), (["mode"], "jitter"), (["ip_version"], 5), (["ip_version"], "4"), (["ip_version"], 6),
    (["direction"], "both"),
    (["ip_sizes"], []), (["ip_sizes"], list(range(46, 63))), (["ip_sizes"], [64, 64]), (["ip_sizes"], [45]),
    (["ip_sizes"], [1601]), (["ip_sizes"], [63]), (["ip_sizes"], [64.5]), (["ip_sizes"], "64"),
    (["frame_sizes"], [64]), (["frame_sizes"], [63]), (["frame_sizes"], [81]),
    (["rate", "start"], 0), (["rate", "start"], 0.001), (["rate", "start"], 100.5), (["rate", "start"], 60),
    (["rate", "step"], 0), (["rate", "step"], -1), (["rate", "step"], 0.0001), (["rate", "step"], 20),
    (["rate", "max"], 5), (["rate", "max"], 101), (["rate", "step_fine"], 10), (["rate", "step_fine"], 0.5),
    (["rate", "step_fine"], None), (["rate", "step_fine"], 0), (["rate", "x"], 1), (["rate"], "fast"),
    (["rate"], {"start": 10}), (["rate"], {"step": 10}), (["rate"], {}),
    (["trial_s"], 0), (["trial_s"], 301), (["trial_s"], 2.5), (["trial_s"], True),
    (["loss_max_pct"], 100), (["loss_max_pct"], -0.1), (["learn_wait_s"], 11), (["settle_s"], 61),
    (["broadcast_pct"], 51), (["broadcast_pct"], 1),
    (["throughput", "search"], "golden"), (["throughput", "resolution_pct"], 0), (["throughput", "resolution_pct"], 0.0001),
    (["throughput", "search_trial_s"], 0), (["throughput", "extra"], 1),
    (["latency", "rate_from"], "manual"), (["latency", "repeats"], 19), (["latency", "latency_s"], 119),
    (["latency", "rate_pct"], 0), (["latency", "dut_type"], "cut_through"),
    (["back_to_back", "b2b_max_s"], 1), (["back_to_back", "resolution_frames"], 0), (["back_to_back", "repeats"], 0),
    (["recovery", "throughput_pct"], None), (["recovery", "overload_s"], 0),
    (["reset", "reset_types"], []), (["reset", "reset_types"], ["power", "power"]), (["reset", "reset_types"], ["cold"]),
    (["reset", "reset_timeout_s"], 9), (["reset", "throughput_pct"], 30),
    (["burst", "burst_sizes"], []), (["burst", "burst_sizes"], [0]), (["burst", "burst_max_period_us"], 0),
    (["burst", "resolution_pct"], 0),
    (["frame_loss"], {"x": 1}), (["unknown"], 1),
    (["ip_sizes", None], None), (["rate", None], None), (["mode", None], None), (["profile", None], None),
]


def mutate(base, path, value):
    c = copy.deepcopy(base)
    if path[-1] is None:
        c.pop(path[0], None)
        return c
    cur = c
    for k in path[:-1]:
        if not isinstance(cur.get(k), dict):
            cur[k] = {}
        cur = cur[k]
    cur[path[-1]] = value
    return c


def main():
    out = []
    for i, b in enumerate(BASES):
        out.append({"name": f"base{i}", "config": b, "valid": not validate(b)})
        for j, (p, v) in enumerate(MUTATIONS):
            c = mutate(b, p, v)
            out.append({"name": f"base{i}-m{j}", "config": c, "valid": not validate(c)})
    out.append({"name": "not-object", "config": [1, 2], "valid": False})
    json.dump(out, sys.stdout, indent=1, ensure_ascii=False)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
