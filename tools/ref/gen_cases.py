"""Sinh bộ cấu hình ngẫu nhiên (seed cố định) + mô hình DUT để so engine Go với bản tham chiếu (AC-14).

    python3 -m tools.ref.gen_cases > tools/ref/testdata/cases.json
"""

import json
import random
import sys

SEED = 2544
N = 240
SIZES_V4 = [46, 51, 64, 83, 110, 128, 238, 494, 1006, 1262, 1500, 1600]
SIZES_V6 = [64, 110, 128, 238, 494, 1006, 1262, 1500, 1600]


def pct(rng, choices):
    return rng.choice(choices)


def gen_case(rng, i):
    mode = rng.choices(["throughput", "frame_loss", "back_to_back"], [8, 1, 1])[0]
    v6 = rng.random() < 0.3
    sizes = rng.sample(SIZES_V6 if v6 else SIZES_V4, rng.randint(1, 3))
    start = pct(rng, [1, 5, 10, 12.5, 20, 33.333])
    step = pct(rng, [1, 2.5, 5, 10, 20]) if mode != "frame_loss" else pct(rng, [1, 2.5, 5, 10])
    mx = pct(rng, [100, 100, 90, 77.7, start + step * 3])
    mx = min(100, max(start, round(mx, 3)))
    fine = None
    if rng.random() < 0.4 and step > 1:
        fine = pct(rng, [0.5, 1, step / 4])
        if fine >= step:
            fine = None
    cfg = {
        "name": f"case-{i}", "profile": rng.choice(["basic", "rfc2544"]), "mode": mode,
        "ip_version": 6 if v6 else 4, "direction": rng.choice(["bidir", "bidir", "p1_to_p2", "p2_to_p1"]),
        "ip_sizes": sizes,
        "rate": {"start": start, "step": step, "max": mx, "step_fine": fine},
        "trial_s": rng.choice([1, 2, 5, 10, 30, 60]),
        "loss_max_pct": rng.choice([0, 0, 0, 0.001, 0.01, 0.5, 5]),
        "learn_wait_s": rng.choice([0, 2]), "settle_s": rng.choice([0, 5]),
        "broadcast_pct": rng.choice([0, 0, 0, 1, 2.5]),
        "throughput": {"search": rng.choice(["linear", "binary"]), "resolution_pct": rng.choice([0.1, 0.5, 1, 2.5]),
                       "search_trial_s": rng.choice([1, 5, 10])},
        "back_to_back": {"b2b_max_s": rng.choice([2, 3]), "repeats": rng.choice([1, 2, 3]),
                         "resolution_frames": rng.choice([None, 1, 1000])},
    }
    line, dw, clk = rng.choice([(10000, 8, 156250000), (1000, 8, 125000000), (40000, 32, 156250000)])
    dirs = {}
    for d in ["p1_to_p2", "p2_to_p1"]:
        dm = {"cap_milli": rng.choice([100000, rng.randint(0, 100000), rng.randint(1, 1000) * 100,
                                       int(start * 1000) - 1, int(start * 1000)]),
              "buffer_frames": rng.choice([0, 100, 1000, 50000]), "latency_tick": 200}
        if rng.random() < 0.2:
            dm["cap_by_size"] = {str(sizes[0]): rng.randint(0, 100000)}
        grid = [int(start * 1000) + k * int(step * 1000) for k in range(0, 12)]
        if rng.random() < 0.2:
            dm["extra_pass"] = rng.sample(grid, 2)
        if rng.random() < 0.1:
            dm["anomaly_at"] = rng.sample(grid, 2)
        if rng.random() < 0.1:
            dm["pause"] = True
        if rng.random() < 0.07:
            dm["no_path"] = True
            dm["ptb"] = rng.random() < 0.5
        dirs[d] = dm
    faults = []
    if rng.random() < 0.25:
        faults.append({"seq_no": rng.randint(1, 12),
                       "type": rng.choice(["link_down", "link_down", "link_dead", "neighbor", "mode_change", "timeout",
                                           "rejected"])})
        if rng.random() < 0.3:
            faults.append({"seq_no": faults[0]["seq_no"] + 1, "type": "link_down"})
    model = {"variant": "40g" if line == 40000 else "10g", "line_rate_mbps": line, "tb_freq_hz": 156250000, "dw": dw,
             "port_clk_hz": clk, "build_id": 1796000000, "dirs": dirs, "faults": faults}
    return {"name": f"case-{i}", "config": cfg, "model": model}


def main():
    rng = random.Random(SEED)
    cases = [gen_case(rng, i) for i in range(N)]
    json.dump(cases, sys.stdout, indent=1, sort_keys=True)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
