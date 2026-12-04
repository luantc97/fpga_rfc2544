"""Kiểm shaper (02 §3.2), chèn lỗi (02 §3.3), generator/trial (02 §5, 03 §8), và các AC dùng mô hình."""

import math
import unittest

from model import checker as K
from model import classifier as C
from model import packet as P
from model import tx as T

CLK = 156_250_000


def cfg(dw=8, size=64, ver=4, rate=100, lr=None, **kw):
    lr = lr or (10000 if dw == 8 else 40000)
    return T.TrialCfg(stream=P.StreamCfg(ip_ver=ver, ip_size=size), dw=dw, inc=T.rate_to_inc(rate, lr, CLK),
                      mac_pace_inc=T.rate_to_inc(100, lr, CLK), **kw)


def through_rx(r: T.TxResult, ver=4, delay=500):
    cl = C.Classifier(C.RxPortCfg(ip_ver=ver))
    ck = K.Checker()
    for f in r.frames:
        res = cl.process(f.frame)
        if res.dest in ("checker", "bcast"):
            ck.process(f.frame, f.sop_tb + delay, res.dest == "bcast")
    return cl, ck.snapshot()


class IncTest(unittest.TestCase):
    def test_examples_from_doc(self):
        self.assertEqual(T.rate_to_inc(100, 10000, CLK), 8 << 32)
        self.assertEqual(T.rate_to_inc(100, 40000, CLK), 32 << 32)
        self.assertEqual(T.inc_regs(T.rate_to_inc(50, 10000, CLK)), (4, 0))
        self.assertEqual(T.inc_regs(T.rate_to_inc(100, 1000, 125_000_000)), (1, 0))
        ii, ff = T.inc_regs(T.rate_to_inc("33.333", 10000, CLK))
        self.assertEqual(ii, 2)
        self.assertAlmostEqual((ii + ff / 2**32) / 8, 0.33333, places=9)
        with self.assertRaises(ValueError):
            T.rate_to_inc(10000, 40000, CLK)


class ShaperTest(unittest.TestCase):
    def test_accuracy_1e6_cycles(self):
        """Sai số shaper ≤ 0,01 % ở 1 / 33,333 / 50 / 99,999 % trên 10⁶ chu kỳ (điều kiện của A2, kiểm trên mô hình)."""
        cycles = 1_000_000
        for size in (64, 1500):
            for rate in ("1", "33.333", "50", "99.999"):
                inc = T.rate_to_inc(rate, 10000, CLK)
                got = T.shaper_grants(inc, size, 8, cycles)
                ideal = float(rate) / 100 * 1e10 / 8 / P.wire_bytes(size) * cycles / CLK
                # Sai số lượng tử ±1 gói của cửa sổ đếm cộng vào giới hạn.
                self.assertLessEqual(abs(got - ideal), max(1e-4 * ideal, 1.0) + 1, (size, rate, got, ideal))

    def test_initial_credit_and_cap(self):
        s = T.Shaper(0, 64, 8)
        self.assertEqual(s.credit, (102 + 16) << 32)
        self.assertTrue(s.allow())
        s.take()
        self.assertFalse(s.allow())
        s = T.Shaper(200 << 32, 64, 32)
        for _ in range(10):
            s.tick()
        self.assertEqual(s.credit, 2 * 102 << 32)


class GeneratorTest(unittest.TestCase):
    def test_line_rate_no_generator_bubbles(self):
        """Ở 100 %, mỗi SOP xảy ra ngay chu kỳ đầu tiên MAC (giới hạn line rate) cho phép: generator không giới hạn."""
        for dw in (8, 32):
            sizes = [46, 47, 53, 64, 65, 127, 128, 1500, 1599, 1600]
            for size in sizes:
                c = cfg(dw, size, pkt_limit=60)
                r = T.run_tx(c)
                wire = P.wire_bytes(size) << 32
                mac = wire
                prev_end = 0
                sop = {f.sop_tb for f in r.frames}
                for t in range(r.frames[-1].sop_tb + 1):
                    if t:
                        mac = min(mac + c.mac_pace_inc, wire + c.mac_pace_inc)
                    if mac >= wire and t >= prev_end:
                        self.assertIn(t, sop, (dw, size, t))
                    if t in sop:
                        mac -= wire
                        prev_end = t + math.ceil((size + 14) / dw)

    def test_rate_100pct_matches_line_rate(self):
        for dw in (8, 32):
            for size in (46, 64, 128, 1500):
                r = T.run_tx(cfg(dw, size, pkt_limit=3000))
                s = [f.sop_tb for f in r.frames]
                lr = 10000 if dw == 8 else 40000
                pps = (len(s) - 1) / ((s[-1] - s[0]) / CLK)
                ideal = lr * 1e6 / 8 / P.wire_bytes(size)
                if dw == 32 and 32 * math.ceil((size + 14) / 32) > size + 38:
                    self.assertLess(pps, ideal * 0.99)  # R-01: giao diện 256 bit giới hạn
                else:
                    self.assertLess(abs(pps / ideal - 1), 1e-4, (dw, size))

    def test_r01_size_is_interface_limited(self):
        r = T.run_tx(cfg(32, 51, pkt_limit=100))
        s = [f.sop_tb for f in r.frames]
        self.assertEqual({b - a for a, b in zip(s, s[1:])}, {3})  # 65 B → 3 beat mỗi khung

    def test_pkt_limit_exact(self):
        for limit in (1, 7, 100):
            r = T.run_tx(cfg(pkt_limit=limit, duration=10**6))
            self.assertEqual(r.counters["tx_pkts"], limit)
            self.assertEqual(len(r.frames), limit)
            self.assertEqual([f.seq for f in r.frames], list(range(limit)))

    def test_duration_stops(self):
        r = T.run_tx(cfg(duration=1000))
        self.assertTrue(all(f.sop_tb < 1000 for f in r.frames))
        self.assertEqual(r.counters["tx_pkts"], len(r.frames))
        self.assertEqual(r.counters["tx_first_tb"], 0)
        self.assertEqual(r.counters["tx_last_tb"], r.frames[-1].sop_tb)
        self.assertGreaterEqual(r.end_tb, r.frames[-1].sop_tb + r.frames[-1].nbeats)

    def test_frames_carry_sop_timestamp(self):
        r = T.run_tx(cfg(size=200, pkt_limit=20, rate=37))
        for f in r.frames:
            self.assertEqual(f.frame, P.build_frame(P.StreamCfg(ip_size=200), f.seq, f.sop_tb, 1))

    def test_phase2(self):
        c = cfg(rate=80, duration=20000, phase2=7000, inc2=T.rate_to_inc(20, 10000, CLK))
        r = T.run_tx(c)
        self.assertEqual(r.counters["phase2_tb"], 7000)
        early = [f for f in r.frames if f.sop_tb < 7000]
        late = [f for f in r.frames if f.sop_tb >= 7500]
        g1 = (early[-1].sop_tb - early[0].sop_tb) / (len(early) - 1)
        g2 = (late[-1].sop_tb - late[0].sop_tb) / (len(late) - 1)
        self.assertAlmostEqual(g2 / g1, 4.0, delta=0.1)

    def test_burst_heads(self):
        c = cfg(duration=5000, burst_n=5, burst_period=700)
        r = T.run_tx(c)
        heads = [f.sop_tb for i, f in enumerate(r.frames) if i % 5 == 0]
        self.assertEqual(heads, [700 * k for k in range(len(heads))])
        self.assertEqual(len(r.frames), 5 * len(heads))
        # Trong chùm: không bubble so với line rate (khoảng 12–13 chu kỳ cho 64 B ở 10G).
        gaps = {r.frames[i + 1].sop_tb - r.frames[i].sop_tb for i in range(len(r.frames) - 1) if (i + 1) % 5}
        self.assertTrue(gaps <= {12, 13}, gaps)

    def test_broadcast(self):
        for n, total in ((5, 23), (99, 1000), (1, 4)):
            r = T.run_tx(cfg(pkt_limit=total, bcast_n=n))
            self.assertEqual(r.counters["bcast_tx"], (total - 1) // n)  # ⌊tx/N⌋ ± 1
            self.assertLessEqual(abs(r.counters["bcast_tx"] - total // n), 1)
            for i, f in enumerate(r.frames):
                if f.kind == "bcast":
                    nxt = r.frames[i + 1]
                    self.assertEqual(nxt.seq, f.seq)
                    self.assertEqual(f.frame[:6], b"\xff" * 6)
            cl, s = through_rx(r)
            self.assertEqual(s["bcast_rx"], r.counters["bcast_tx"])
            self.assertEqual(s["rx_pkts"], total)
            self.assertEqual((s["gap"], s["dup"], s["late"]), (0, 0, 0))

    def test_learning(self):
        c = T.TrialCfg(stream=P.StreamCfg(), learning=True, learn_interval=156250, duration=CLK, trial_id=0)
        r = T.run_tx(c)
        self.assertEqual(r.counters["learn_tx"], 1000)
        self.assertEqual(r.counters["tx_pkts"], 0)
        _, s = through_rx(r)
        self.assertEqual(s["learn_rx"], 1000)
        self.assertEqual(s["rx_pkts"], 0)
        with self.assertRaises(ValueError):
            T.run_tx(T.TrialCfg(learning=True))

    def test_needs_stop_condition(self):
        with self.assertRaises(ValueError):
            T.run_tx(T.TrialCfg())


class InjectorTest(unittest.TestCase):
    def check_identities(self, r, ver):
        _, s = through_rx(r, ver)
        c = r.counters
        sc = K.score(c["tx_pkts"], s)
        self.assertEqual(sc["lost"], c["inj_drop"] + c["inj_corrupt"])
        self.assertEqual(s["dup"], c["inj_dup"])
        self.assertEqual(s["late"], c["inj_reorder"])
        self.assertEqual(s["payload_err"], c["inj_corrupt"])
        self.assertEqual(len(r.frames), c["tx_pkts"] - c["inj_drop"] + c["inj_dup"])
        return s

    def test_ac08_set(self):
        """AC-08: drop 1/1000, dup 1/5003, reorder 1/7001, corrupt 1/2999; 128 và 1500, v4 và v6."""
        inj = T.InjCfg(True, 1000, 5003, 7001, 2999)
        for ver in (4, 6):
            for size in (128, 1500):
                r = T.run_tx(cfg(size=size, ver=ver, pkt_limit=30000, inj=inj))
                self.check_identities(r, ver)
                self.assertTrue(all(r.counters[k] > 0 for k in ("inj_drop", "inj_dup", "inj_reorder", "inj_corrupt")))

    def test_priority_only_highest_counted(self):
        # Cùng N = 2 cho mọi loại: mọi seq lẻ trúng cả bốn loại, chỉ drop (ưu tiên cao nhất) được áp dụng và đếm.
        r = T.run_tx(cfg(pkt_limit=100, inj=T.InjCfg(True, 2, 2, 2, 2)))
        c = r.counters
        self.assertEqual((c["inj_drop"], c["inj_dup"], c["inj_reorder"], c["inj_corrupt"]), (50, 0, 0, 0))
        r = T.run_tx(cfg(pkt_limit=100, inj=T.InjCfg(True, 0, 4, 2, 2)))
        c = r.counters
        self.assertEqual(c["inj_dup"], 25)
        self.check_identities(r, 4)

    def test_reorder_partner_not_injected(self):
        # reorder ở seq 2, 5, 8 …; drop ở seq 3, 7 …: seq 3 là cặp của 2 nên không bị drop.
        r = T.run_tx(cfg(pkt_limit=12, inj=T.InjCfg(True, drop_n=4, reorder_n=3)))
        seqs = [f.seq for f in r.frames]
        self.assertEqual(seqs[:4], [0, 1, 3, 2])
        self.check_identities(r, 4)

    def test_reorder_not_applied_on_last_seq(self):
        r = T.run_tx(cfg(pkt_limit=3, inj=T.InjCfg(True, reorder_n=3)))
        self.assertEqual(r.counters["inj_reorder"], 0)
        self.assertEqual([f.seq for f in r.frames], [0, 1, 2])

    def test_pair_completes_after_duration(self):
        c = cfg(duration=1, inj=T.InjCfg(True, dup_n=1))
        r = T.run_tx(c)
        self.assertEqual([f.inj for f in r.frames], [None, "dup_copy"])
        self.assertGreater(r.frames[1].sop_tb, 1)

    def test_corrupt_skips_empty_payload(self):
        r = T.run_tx(cfg(ver=6, size=64, pkt_limit=50, inj=T.InjCfg(True, corrupt_n=3)))
        self.assertEqual(r.counters["inj_corrupt"], 0)
        r = T.run_tx(cfg(ver=6, size=65, pkt_limit=50, inj=T.InjCfg(True, corrupt_n=3)))
        self.assertEqual(r.counters["inj_corrupt"], 16)
        self.check_identities(r, 6)

    def test_disabled_does_nothing(self):
        r = T.run_tx(cfg(pkt_limit=50, inj=T.InjCfg(False, 2, 2, 2, 2)))
        self.assertEqual(len(r.frames), 50)

    def test_wrap_with_injection(self):
        """AC-10: SEQ_START = 2³² − 1000, 10⁴ gói, mất/đảo/trùng qua điểm quay vòng."""
        start = (1 << 32) - 1000
        c = cfg(pkt_limit=10_000, seq_start=start, inj=T.InjCfg(True, 997, 1009, 1013, 1019))
        r = T.run_tx(c)
        ck = K.Checker(seq_start=start)
        for f in r.frames:
            ck.process(f.frame, f.sop_tb + 100)
        s = ck.snapshot()
        cc = r.counters
        self.assertEqual(K.score(cc["tx_pkts"], s)["lost"], cc["inj_drop"] + cc["inj_corrupt"])
        self.assertEqual((s["dup"], s["late"], s["late_old"]), (cc["inj_dup"], cc["inj_reorder"], 0))


if __name__ == "__main__":
    unittest.main()
