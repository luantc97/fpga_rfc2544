"""Kiểm dựng gói theo C1 (03), gồm tái tạo vector chuẩn V4-64-A, V6-64-A đọc trực tiếp từ tài liệu."""

import math
import re
import unittest
from pathlib import Path

from model import axis as A
from model import packet as P

ROOT = Path(__file__).resolve().parents[2]
DOC03 = ROOT / "docs" / "03_PACKET_FORMAT.md"


def golden_from_doc() -> dict:
    """{(tên, DW): [dòng beat]} lấy từ các khối ``` sau mỗi tiêu đề vector trong 03 §6."""
    text = DOC03.read_text(encoding="utf-8")
    sec = text[text.index("## 6."): text.index("## 7.")]
    out = {}
    for name in ("V4-64-A", "V6-64-A"):
        part = sec[sec.index(f"**{name}**"):]
        blocks = re.findall(r"```\n(.*?)```", part, re.S)[:2]
        for dw, block in zip((8, 32), blocks):
            out[(name, dw)] = [ln.strip() for ln in block.strip().splitlines()]
    return out


class GoldenTest(unittest.TestCase):
    def test_golden_vectors_both_dw(self):
        gold = golden_from_doc()
        self.assertEqual(len(gold), 4)
        for (name, dw), lines in gold.items():
            ver = 4 if name.startswith("V4") else 6
            f = P.build_frame(P.StreamCfg(ip_ver=ver, ip_size=64), seq=1, tx_ts=0x1000, trial_id=1)
            got = [ln.strip() for ln in A.format_frame_lines(f, dw)]
            self.assertEqual(got, lines, f"{name} DW={dw}")
            self.assertEqual(len(f), 78)

    def test_payload_quick_check_from_doc(self):
        text = DOC03.read_text(encoding="utf-8")
        for seq in (0, 1):
            m = re.search(rf"`seq = {seq}` → 16 byte đầu: `([0-9a-f]+) ([0-9a-f]+)`", text)
            self.assertIsNotNone(m)
            self.assertEqual(P.payload_bytes(seq, 16).hex(), m.group(1) + m.group(2))

    def test_payload_never_zero_state_and_lengths(self):
        for seq in (0, 1, 0xFFFFFFFF, 0x12345678):
            self.assertNotEqual(P.xorshift_state0(seq), 0)
        self.assertEqual(P.payload_bytes(5, 0), b"")
        self.assertEqual(P.payload_bytes(5, 13), P.payload_bytes(5, 16)[:13])
        self.assertEqual(P.payload_words(7, 2)[1], P.xorshift_step(P.payload_words(7, 1)[0]))


def full_udp_checksum(frame: bytes, cfg: P.StreamCfg) -> int:
    """Tổng một bù toàn bộ pseudo-header + UDP (gồm checksum trong khung); đúng thì bằng 0xFFFF."""
    off = P.V4_UDP_OFF if cfg.ip_ver == 4 else P.V6_UDP_OFF
    return P.fold16(P.ones_sum16(frame[off:], P.ones_sum16(P.pseudo_header(cfg))))


class ChecksumTest(unittest.TestCase):
    def test_udp_checksum_valid_all_sizes(self):
        for ver in (4, 6):
            for size in range(P.IP_SIZE_MIN[ver], 200):
                cfg = P.StreamCfg(ip_ver=ver, ip_size=size)
                for seq, ts in ((0, 0), (size, 0xDEADBEEF12345678), (0xFFFFFFFF, 1)):
                    f = P.build_frame(cfg, seq, ts, 3)
                    self.assertEqual(full_udp_checksum(f, cfg), 0xFFFF, (ver, size, seq))

    def test_two_phase_equals_direct(self):
        cfg = P.StreamCfg(ip_size=333)
        part = P.udp_partial_sum(cfg, 42, 9)
        for ts in (0, 1, 0xFFFF_FFFF_FFFF_FFFF):
            self.assertEqual(P.udp_csum_finalize(part, ts), P.udp_checksum(cfg, 42, ts, 9))

    def test_zero_checksum_sent_as_ffff(self):
        cfg = P.StreamCfg()
        part = P.udp_partial_sum(cfg, 1, 1)
        ts = 0xFFFF - part  # tổng = 0xFFFF → bù = 0 → phát 0xFFFF
        self.assertEqual(P.udp_checksum(cfg, 1, ts, 1), 0xFFFF)
        f = P.build_frame(cfg, 1, ts, 1)
        self.assertEqual(f[40:42], b"\xff\xff")
        self.assertEqual(full_udp_checksum(f, cfg), 0xFFFF)

    def test_udp_csum_v4_disabled(self):
        cfg = P.StreamCfg(udp_csum_v4=False)
        self.assertEqual(P.build_frame(cfg, 1, 0x1000, 1)[40:42], b"\x00\x00")
        cfg6 = P.StreamCfg(ip_ver=6, udp_csum_v4=False)  # v6 luôn bắt buộc
        self.assertNotEqual(P.udp_checksum(cfg6, 1, 0x1000, 1), 0)

    def test_ipv4_header_checksum(self):
        for size in (46, 64, 1500, 1600):
            cfg = P.StreamCfg(ip_size=size, tos=0x2E, ttl=17)
            self.assertEqual(P.ones_sum16(P.ipv4_header(cfg)), 0xFFFF)
            self.assertEqual(P.ipv4_hdr_csum(cfg), int.from_bytes(P.ipv4_header(cfg)[10:12], "big"))
        self.assertEqual(P.ipv4_hdr_csum(P.StreamCfg()), 0x239A)  # V4-64-A


class LayoutTest(unittest.TestCase):
    def test_offsets_and_beat_positions(self):
        """Bảng vị trí 03 §5 và 02 §3.1."""
        self.assertEqual((P.V4_PAYLOAD_OFF // 8, P.V4_PAYLOAD_OFF % 8), (7, 2))
        self.assertEqual((P.V4_PAYLOAD_OFF // 32, P.V4_PAYLOAD_OFF % 32), (1, 26))
        self.assertEqual((P.V6_PAYLOAD_OFF // 8, P.V6_PAYLOAD_OFF % 8), (9, 6))
        self.assertEqual((P.V6_PAYLOAD_OFF // 32, P.V6_PAYLOAD_OFF % 32), (2, 14))
        o4, o6 = P.field_offsets(4), P.field_offsets(6)
        self.assertEqual((o4["udp_csum"] // 8, o6["udp_csum"] // 8), (5, 7))
        self.assertEqual((o4["udp_csum"] // 32, o6["udp_csum"] // 32), (1, 1))
        self.assertEqual({o4["tx_ts"] // 8, (o4["tx_ts"] + 7) // 8}, {6, 7})
        self.assertEqual({o6["tx_ts"] // 8, (o6["tx_ts"] + 7) // 8}, {8, 9})
        self.assertEqual({o4["tx_ts"] // 32, (o4["tx_ts"] + 7) // 32}, {1})
        self.assertEqual({o6["tx_ts"] // 32, (o6["tx_ts"] + 7) // 32}, {2})
        # Byte classifier cần nằm trong 66 byte đầu (info IPv6 ở byte 64–65).
        self.assertEqual(o6["test_hdr"] + 4, 66)

    def test_test_header_fields(self):
        f = P.build_frame(P.StreamCfg(src_port_bit=1), 0xA1B2C3D4, 0x1122334455667788, 200, learning=True)
        th = f[P.V4_TEST_OFF: P.V4_TEST_OFF + 16]
        self.assertEqual(th[:2], b"TP")
        info = int.from_bytes(th[2:4], "big")
        self.assertEqual(info >> 12, 1)
        self.assertEqual(info >> 10 & 3, 0)
        self.assertEqual(info >> 9 & 1, 1)
        self.assertEqual(info >> 8 & 1, 1)
        self.assertEqual(info & 0xFF, 200)
        self.assertEqual(th[4:8].hex(), "a1b2c3d4")
        self.assertEqual(th[8:].hex(), "1122334455667788")

    def test_ipv6_fields(self):
        f = P.build_frame(P.StreamCfg(ip_ver=6, ip_size=100, tos=0xB8, ttl=3), 0, 0, 1)
        self.assertEqual(f[14:18], bytes.fromhex("6b800000"))
        self.assertEqual(int.from_bytes(f[18:20], "big"), 60)
        self.assertEqual(f[21], 3)

    def test_broadcast_frame_differs_only_in_dst(self):
        cfg = P.StreamCfg()
        a = P.build_frame(cfg, 5, 99, 1)
        b = P.build_frame(cfg, 5, 99, 1, dst_mac=P.BROADCAST_MAC)
        self.assertEqual(b[:6], b"\xff" * 6)
        self.assertEqual(a[6:], b[6:])

    def test_validation(self):
        with self.assertRaises(ValueError):
            P.StreamCfg(ip_ver=6, ip_size=63).validate()
        with self.assertRaises(ValueError):
            P.StreamCfg(ip_size=45).validate()
        with self.assertRaises(ValueError):
            P.StreamCfg(ip_size=1601).validate()
        with self.assertRaises(ValueError):
            P.StreamCfg(ip_ver=5).validate()
        with self.assertRaises(ValueError):
            P.ip_bytes("10.0.0.1", 6)
        self.assertEqual(P.ip_bytes(0x0A000001, 4), bytes([10, 0, 0, 1]))
        self.assertEqual(P.mac_to_int(0x1_0000_0000_0001), 1)
        self.assertEqual(P.mac_to_int("02-00-00-00-00-01"), 0x020000000001)


class TheoryTest(unittest.TestCase):
    def test_table_03_section7(self):
        """Các giá trị bảng 03 §7 (pps làm tròn, Mb/s IP @10G)."""
        text = DOC03.read_text(encoding="utf-8")
        sec = text[text.index("## 7."): text.index("### 7.1")]
        rows = re.findall(r"^\| (\d+)(?: \(chỉ IPv4\))? \| (\d+) \| (\d+) \| ([\d ]+) \| ([\d ]+) \| ([\d ]+) \| ([\d ,]+) \|$",
                          sec, re.M)
        self.assertEqual(len(rows), 9)
        for r in rows:
            s, frame, wire = int(r[0]), int(r[1]), int(r[2])
            self.assertEqual(frame, s + 18)
            self.assertEqual(wire, P.wire_bytes(s))
            for col, rate in zip(r[3:6], (1e9, 1e10, 4e10)):
                self.assertEqual(int(col.replace(" ", "")), round(rate / (8 * wire)))
            self.assertAlmostEqual(float(r[6].replace(" ", "").replace(",", ".")), round(1e4 * s / wire, 1))

    def test_r01_count(self):
        """03 §7.1: 343 kích thước không chở nổi 100 % ở DW = 32, 156,25 MHz, không xếp chồng."""
        bad = [s for s in range(46, 1601) if 32 * math.ceil((s + 14) / 32) > s + 14 + 24]
        self.assertEqual(len(bad), 343)
        self.assertEqual(bad[:7], [51, 52, 53, 54, 55, 56, 57])
        for s in (46, 64, 110, 238, 494, 1006, 1262, 1500):
            self.assertNotIn(s, bad)


if __name__ == "__main__":
    unittest.main()
