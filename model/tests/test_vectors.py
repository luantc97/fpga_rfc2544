"""Kiểm thư mục vectors/: khớp bộ sinh, tự nhất quán, phủ đủ các trường hợp mà 07 §3 (A1) yêu cầu."""

import json
import unittest
from pathlib import Path

from model import axis as A
from model import packet as P
from model import vectors as V
from model.tests.test_packet import golden_from_doc

VEC = V.OUT


def load(name, dw):
    meta = json.loads((VEC / name / f"dw{dw}.json").read_text(encoding="utf-8"))
    frames = A.split_frames(A.read_beats(VEC / name / f"dw{dw}.axis"))
    return meta, frames


class VectorsTest(unittest.TestCase):
    def test_up_to_date(self):
        self.assertEqual(V.check(), [])

    def test_every_scenario_has_both_dw(self):
        for d in VEC.iterdir():
            if d.is_dir():
                for dw in V.DWS:
                    self.assertTrue((d / f"dw{dw}.axis").exists(), d)
                    self.assertTrue((d / f"dw{dw}.json").exists(), d)

    def test_golden_files_match_doc(self):
        gold = golden_from_doc()
        for name, label in (("golden_v4_64", "V4-64-A"), ("golden_v6_64", "V6-64-A")):
            for dw in V.DWS:
                _, frames = load(name, dw)
                self.assertEqual([ln.strip() for ln in A.format_frame_lines(frames[0][0], dw)], gold[(label, dw)])

    def test_frames_consistent_with_json(self):
        for d in sorted(VEC.iterdir()):
            if not d.is_dir():
                continue
            for dw in V.DWS:
                meta, frames = load(d.name, dw)
                self.assertEqual(len(meta["frames"]), len(frames), d.name)
                for fm, (f, err) in zip(meta["frames"], frames):
                    self.assertEqual(fm["len"], len(f))
                    self.assertEqual(fm["nbeats"], -(-len(f) // dw))
                if meta["kind"] == "rx":
                    tbs = [x["rx_tb"] for x in meta["frames"]]
                    for i in range(1, len(tbs)):  # khung không chồng nhau trên giao diện RX
                        self.assertGreaterEqual(tbs[i], tbs[i - 1] + meta["frames"][i - 1]["nbeats"], d.name)
                if meta["kind"] == "tx":
                    for fm, (f, _) in zip(meta["frames"], frames):
                        off = meta["field_offsets"]["tx_ts"]
                        self.assertEqual(int.from_bytes(f[off: off + 8], "big"), fm["tx_ts"])

    def test_coverage_required_by_plan(self):
        names = {d.name for d in VEC.iterdir() if d.is_dir()}
        for s in V.SIZES_V4:
            self.assertIn(f"tx_size_v4_{s:04d}", names)
        for s in V.SIZES_V6:
            self.assertIn(f"tx_size_v6_{s:04d}", names)
        self.assertEqual(V.SIZES_V4, [*range(46, 54), *range(63, 73), 127, 128, 1500, 1599, 1600])
        for need in ("rx_foreign_v4", "rx_seq_events", "rx_seq_wrap", "tx_seq_wrap", "rx_latency_bins", "tx_bcast",
                     "tx_burst", "tx_phase2", "e2e_inject_v4_128", "e2e_inject_v6_1500", "rx_min_back_to_back"):
            self.assertIn(need, names)
        meta, _ = load("rx_foreign_v4", 8)
        cats = {f["category"] for f in meta["frames"]}
        self.assertEqual(cats, {"rx_err", "mac_mismatch", "pause", "ctrl", "frag", "ip_opt", "wrong_port",
                                "bad_magic", "other", "test"})
        self.assertEqual(len(meta["mask_variants"]), 64)
        meta, _ = load("rx_seq_events", 32)
        kinds = {f["check"] for f in meta["frames"]}
        self.assertTrue({"in_order", "gap", "late", "dup", "late_old", "payload_err", "stale", "learn",
                         "bcast"} <= kinds)
        meta, _ = load("rx_latency_bins", 8)
        self.assertTrue(all(b > 0 for b in meta["expected"]["hist"]))
        for dw in V.DWS:
            meta, _ = load("rx_seq_wrap", dw)
            seqs = [int.from_bytes(f[P.V6_TEST_OFF + 4: P.V6_TEST_OFF + 8], "big") for f, _ in load("rx_seq_wrap", dw)[1]]
            self.assertTrue(any(s > 0xFFFF0000 for s in seqs) and any(s < 100 for s in seqs))

    def test_e2e_identities(self):
        for name in ("e2e_inject_v4_128", "e2e_inject_v6_1500"):
            for dw in V.DWS:
                meta, _ = load(name, dw)
                t, s, c = meta["tx_counters"], meta["expected"]["score"], meta["expected"]["checker"]
                self.assertEqual(s["lost"], t["inj_drop"] + t["inj_corrupt"])
                self.assertEqual(c["dup"], t["inj_dup"])
                self.assertEqual(c["late"], t["inj_reorder"])
                self.assertEqual(c["payload_err"], t["inj_corrupt"])
                self.assertTrue(all(t[k] > 0 for k in ("inj_drop", "inj_dup", "inj_reorder", "inj_corrupt")))

    def test_main_check(self):
        self.assertEqual(V.main(["--check"]), 0)


if __name__ == "__main__":
    unittest.main()
