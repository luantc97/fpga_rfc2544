"""Kiểm classifier (02 §4.1) và checker (02 §4.2, ADR-013), cùng chuyển đổi AXIS."""

import tempfile
import unittest
from pathlib import Path

from model import axis as A
from model import checker as K
from model import classifier as C
from model import foreign as F
from model import packet as P

PORT_MAC, PEER_MAC = "02:00:00:00:00:02", "02:00:00:00:00:01"


def rxcfg(**kw):
    base = dict(port_mac=PORT_MAC, ipv4="10.0.2.10", ipv6="fd00:2::10", mcast_macs=("01:00:5e:00:00:fb",))
    base.update(kw)
    return C.RxPortCfg(**base)


def foreign():
    return F.foreign_frames(PORT_MAC, PEER_MAC, "10.0.2.10", "10.0.1.10", "fd00:2::10", "fd00:1::10")


class AxisTest(unittest.TestCase):
    def test_roundtrip_and_tkeep(self):
        f = bytes(range(70))
        for dw in (8, 32):
            beats = A.frame_to_beats(f, dw, err=True)
            self.assertEqual(len(beats), -(-70 // dw))
            self.assertTrue(all(b.tkeep == (1 << dw) - 1 for b in beats[:-1]))
            self.assertEqual(beats[-1].tkeep, (1 << (70 - dw * (len(beats) - 1))) - 1)
            self.assertTrue(beats[-1].tuser and beats[-1].tlast)
            self.assertFalse(any(b.tuser for b in beats[:-1]))
            self.assertEqual(A.beats_to_frame(beats), (f, True))
            self.assertEqual(beats[0].tdata_int(dw) & 0xFF, 0)  # byte 0 ở tdata[7:0]
            self.assertEqual(beats[0].tdata_int(dw) >> 8 & 0xFF, 1)

    def test_file_roundtrip(self):
        frames = [(bytes(range(60)), False), (bytes(range(100)), True)]
        with tempfile.TemporaryDirectory() as d:
            p = Path(d) / "x.axis"
            for dw in (8, 32):
                A.write_beats(p, frames, dw)
                self.assertEqual(A.split_frames(A.read_beats(p)), frames)

    def test_errors(self):
        with self.assertRaises(ValueError):
            A.frame_to_beats(b"x", 16)
        with self.assertRaises(ValueError):
            A.frame_to_beats(b"", 8)
        beats = A.frame_to_beats(bytes(20), 8)
        with self.assertRaises(ValueError):
            A.beats_to_frame(beats[:-1])
        with self.assertRaises(ValueError):
            A.split_frames(beats[:-1])


class ClassifierTest(unittest.TestCase):
    def test_each_foreign_type(self):
        cfg = rxcfg()
        for name, frame, err, expect in foreign():
            self.assertEqual(C.classify(frame, cfg, err).category, expect, name)

    def test_test_frames(self):
        cfg4 = rxcfg()
        f = P.build_frame(P.StreamCfg(), 1, 0, 1)
        self.assertEqual(C.classify(f, cfg4), C.ClsResult("test", "checker"))
        fb = P.build_frame(P.StreamCfg(), 1, 0, 1, dst_mac=P.BROADCAST_MAC)
        self.assertEqual(C.classify(fb, cfg4), C.ClsResult("test", "bcast"))
        f6 = P.build_frame(P.StreamCfg(ip_ver=6), 1, 0, 1)
        self.assertEqual(C.classify(f6, rxcfg(ip_ver=6)).dest, "checker")
        self.assertEqual(C.classify(f6, cfg4).category, "other")  # sai phiên bản bài đo
        self.assertEqual(C.classify(f, rxcfg(test_port=1)).category, "wrong_port")
        # Gói test nhận diện theo nội dung: 46 B (khung 60) vẫn là test.
        self.assertEqual(C.classify(P.build_frame(P.StreamCfg(ip_size=46), 0, 0, 1), cfg4).category, "test")

    def test_masks_route_to_linux(self):
        ff = foreign()
        for mask in range(64):
            cfg = rxcfg(cls_to_linux=mask)
            for name, frame, err, cat in ff:
                r = C.classify(frame, cfg, err)
                if cat in C.MASK_BITS:
                    self.assertEqual(r.dest, "linux" if mask >> C.MASK_BITS[cat] & 1 else "drop", (name, mask))
                elif cat == "ctrl":
                    self.assertEqual(r.dest, "linux")
                else:
                    self.assertEqual(r.dest, "drop")

    def test_short_and_truncated(self):
        cfg = rxcfg()
        self.assertEqual(C.classify(b"\x00" * 10, cfg).category, "other")
        # IPv4 cụt (EtherType 0x0800 nhưng không đủ header) → other.
        self.assertEqual(C.classify(P.mac_bytes(PORT_MAC) + bytes(6) + b"\x08\x00" + bytes(10), cfg).category, "other")
        self.assertEqual(C.classify(P.mac_bytes(PORT_MAC) + bytes(6) + b"\x86\xdd" + bytes(10), cfg).category, "other")
        # IPv6 next header lạ (TCP) → other.
        f = P.mac_bytes(PORT_MAC) + bytes(6) + b"\x86\xdd" + F.ipv6_packet("fd00:1::10", "fd00:2::10", 6, bytes(20))
        self.assertEqual(C.classify(f, rxcfg(ip_ver=6)).category, "other")
        # UDP tới IPv6 khác IP cổng → other.
        f = P.mac_bytes(PORT_MAC) + bytes(6) + b"\x86\xdd" + F.ipv6_packet("fd00:1::10", "fd00:9::1", 17, bytes(30))
        self.assertEqual(C.classify(f, rxcfg(ip_ver=6)).category, "other")

    def test_counters_and_slow_overflow(self):
        cl = C.Classifier(rxcfg(cls_to_linux=0x3F), slow_capacity_bytes=200)
        frames = [f for _, f, _, _ in foreign()]
        for f in frames[:5]:
            cl.process(f)
        cl.process(frames[0], err=True)
        c = cl.counters
        self.assertEqual(c["rx_total"], 6)
        self.assertEqual(c["rx_err"], 1)
        self.assertGreater(c["slow_rx_overflow"], 0)
        self.assertEqual(c["slow_rx_pkts"] + c["slow_rx_overflow"],
                         sum(1 for f in frames[:5] if C.classify(f, cl.cfg).dest == "linux"))
        self.assertEqual(len(cl.drain_slow()), c["slow_rx_pkts"])
        self.assertEqual(cl.slow_used_bytes, 0)
        cl.clear()
        self.assertTrue(all(v == 0 for v in cl.counters.values()))

    def test_too_many_mcast(self):
        with self.assertRaises(ValueError):
            rxcfg(mcast_macs=tuple(f"01:00:5e:00:00:0{i}" for i in range(5))).accepted_macs()


def tf(seq, ts=0, trial=1, **kw):
    return P.build_frame(P.StreamCfg(ip_size=kw.pop("size", 64)), seq, ts, trial, **kw)


class CheckerTest(unittest.TestCase):
    def test_serial_diff(self):
        self.assertEqual(K.serial_diff(0, 0xFFFFFFFF), 1)
        self.assertEqual(K.serial_diff(0xFFFFFFFF, 0), -1)
        self.assertEqual(K.serial_diff(5, 3), 2)
        self.assertEqual(K.serial_diff(0x80000000, 0), -(1 << 31))

    def test_hist_bin(self):
        self.assertEqual(K.hist_bin(5, 10, 2), 0)
        self.assertEqual(K.hist_bin(10, 10, 2), 1)
        self.assertEqual(K.hist_bin(13, 10, 2), 1)
        self.assertEqual(K.hist_bin(14, 10, 2), 2)
        self.assertEqual(K.hist_bin(10 + 62 * 4 - 1, 10, 2), 62)
        self.assertEqual(K.hist_bin(10 + 62 * 4, 10, 2), 63)

    def run_seqs(self, seqs, **kw):
        ck = K.Checker(**kw)
        kinds = [ck.process(tf(s), 100 + i) for i, s in enumerate(seqs)]
        return ck, kinds

    def test_seq_classes(self):
        ck, kinds = self.run_seqs([0, 1, 3, 2, 2, 100, 30, 37, 38, 101])
        self.assertEqual(kinds, ["in_order", "in_order", "gap", "late", "dup", "gap", "late_old", "late", "late",
                                 "in_order"])
        c = ck.counters
        self.assertEqual((c["gap"], c["gap_events"], c["late"], c["dup"], c["late_old"]), (1 + 96, 2, 3, 1, 1))
        self.assertEqual(c["rx_pkts"], 10)
        self.assertEqual(c["lat_count"], 9)  # = rx_good

    def test_window_edges(self):
        # max = 100; seq 37 = max − 63 nằm trong cửa sổ, 36 = max − 64 là late_old.
        _, kinds = self.run_seqs([100, 37, 36, 37])
        self.assertEqual(kinds, ["gap", "late", "late_old", "dup"])

    def test_first_packet_lost_counts_gap(self):
        ck, kinds = self.run_seqs([1, 0])
        self.assertEqual(kinds, ["gap", "late"])
        self.assertEqual(ck.counters["gap"], 1)

    def test_wrap(self):
        start = 0xFFFFFFFE
        ck, kinds = self.run_seqs([start, 0xFFFFFFFF, 1, 0, 0, 2], seq_start=start)
        self.assertEqual(kinds, ["in_order", "in_order", "gap", "late", "dup", "in_order"])
        self.assertEqual(ck.counters["gap"], 1)

    def test_learning_stale_bcast_payload(self):
        ck = K.Checker(trial_id=5)
        self.assertEqual(ck.process(tf(0, trial=0, learning=True), 1), "learn")
        self.assertEqual(ck.process(tf(0, trial=4), 2), "stale")
        self.assertEqual(ck.process(tf(0, trial=5), 3, bcast=True), "bcast")
        bad = bytearray(tf(0, trial=5, size=100))
        bad[-1] ^= 1
        self.assertEqual(ck.process(bytes(bad), 4), "payload_err")
        self.assertEqual(ck.process(tf(1, trial=5, size=100)[:-2], 5), "payload_err")
        self.assertEqual(ck.process(tf(0, trial=5, size=100), 6), "in_order")  # seq 0 chưa bị đánh dấu
        c = ck.counters
        self.assertEqual((c["learn_rx"], c["stale"], c["bcast_rx"], c["payload_err"], c["rx_pkts"]), (1, 1, 1, 2, 3))
        self.assertEqual(c["rx_bytes"], 100 + 98 + 100)
        self.assertEqual(c["rx_first_tb"], 4)
        self.assertEqual(K.score(1, c)["rx_good"], 1)

    def test_latency_jitter_saturation(self):
        ck = K.Checker(hist_offset=0, hist_shift=0)
        ck.process(tf(0, ts=100), 90)  # âm → 0
        ck.process(tf(1, ts=0), 10)
        ck.process(tf(2, ts=0), (1 << 32) + 20)
        ck.process(tf(2, ts=0), (1 << 32) + 6)  # dup: không tính latency
        s = ck.snapshot()
        self.assertEqual(s["lat_count"], 3)
        self.assertEqual(s["lat_min"], 0)
        self.assertEqual(s["lat_max"], 0xFFFFFFFF)
        self.assertEqual(s["lat_sum"], 0 + 10 + (1 << 32) + 20)
        self.assertEqual(s["jit_count"], 2)
        self.assertEqual(s["jit_sum"], 10 + (1 << 32) + 20 - 10)
        self.assertEqual(s["jit_max"], 0xFFFFFFFF)
        self.assertEqual(s["lat_min_max"], 0xFFFFFFFF << 32)
        self.assertEqual(sum(s["hist"]), s["lat_count"])
        self.assertEqual(s["hist"][63], 1)

    def test_empty_snapshot(self):
        s = K.Checker().snapshot()
        self.assertEqual(s["lat_min"], 0xFFFFFFFF)
        self.assertEqual(s["lat_count"], 0)

    def test_iat(self):
        ck = K.Checker()
        for i, tb in enumerate([10, 20, 30, 100, 110]):
            ck.process(tf(i), tb)
        c = ck.counters
        self.assertEqual((c["iat_max"], c["iat_max_end_tb"], c["rx_first_tb"], c["rx_last_tb"]), (70, 100, 10, 110))

    def test_loss_last_ts(self):
        ck = K.Checker()
        ck.process(tf(0, ts=1), 10)
        ck.process(tf(3, ts=77), 20)
        ck.process(tf(4, ts=78), 30)
        self.assertEqual((ck.counters["loss_last_ts"], ck.counters["gap_events"]), (77, 1))

    def test_score_anomaly(self):
        rx = {"rx_pkts": 5, "dup": 0, "payload_err": 0}
        s = K.score(4, rx)
        self.assertTrue(s["anomaly"])
        self.assertEqual(s["lost"], -1)
        self.assertEqual(K.score(0, {"rx_pkts": 0, "dup": 0, "payload_err": 0})["loss_pct"], 0.0)


if __name__ == "__main__":
    unittest.main()
