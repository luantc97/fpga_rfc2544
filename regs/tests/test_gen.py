"""Kiểm bộ sinh thanh ghi: YAML hợp lệ, khớp docs/04, file sinh ra mới nhất, bắt được lỗi cố ý."""

import copy
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import yaml

from regs import gen as G

PARAMS = {"TB_FREQ_HZ": 156_250_000, "DW": 32, "VARIANT": 2, "BUILD_ID": 1, "RTL_VERSION": 0x010000}


def reg(m, name):
    return next(r for r in m.all_regs() if r.name == name)


class CleanTest(unittest.TestCase):
    def test_check_clean(self):
        self.assertEqual(G.run_check(), [])
        self.assertEqual(G.main(["--check"]), 0)

    def test_doc_rows_all_matched(self):
        rows = G.parse_doc()
        m = G.load()
        self.assertEqual(len(rows), len(m.all_regs()))
        self.assertEqual({(r["scope"], r["offset"]) for r in rows}, {(r.scope, r.offset) for r in m.all_regs()})

    def test_reset_values(self):
        m = G.load()
        self.assertEqual(G.reset_value(reg(m, "LEARN_INTERVAL"), PARAMS), 156_250)
        self.assertEqual(G.reset_value(reg(m, "TRIAL_LEAD"), PARAMS), 157)
        self.assertEqual(G.reset_value(reg(m, "PORT_CTRL"), PARAMS), 0b100)
        self.assertEqual(G.reset_value(reg(m, "UDP_PORTS"), PARAMS), (50001 << 16) | 50000)
        self.assertEqual(G.reset_value(reg(m, "TOS_TTL"), PARAMS), 64)
        self.assertEqual(G.reset_value(reg(m, "ID"), PARAMS), 0x54505554)
        caps = G.reset_value(reg(m, "CAPS"), PARAMS)
        self.assertEqual((caps & 0xF, caps >> 4 & 0xFF, caps >> 12 & 0xFF, caps >> 20 & 1, caps >> 24 & 0x3F),
                         (2, 64, 64, 1, 32))
        self.assertEqual(G.reset_value(reg(m, "PORT_SPEED_REQ"), PARAMS), 2)
        self.assertEqual(G.reset_value(reg(m, "PORT_SPEED_REQ"), {**PARAMS, "VARIANT": 1}), 1)

    def test_words_and_counts(self):
        m = G.load()
        self.assertEqual(reg(m, "TB_NOW").words(), [("TB_NOW_LO", 0x18), ("TB_NOW_HI", 0x1C)])
        self.assertEqual(reg(m, "IPV6_SRC").words()[3], ("IPV6_SRC_3", 0x4C))
        self.assertEqual(reg(m, "MCAST_MAC").words()[-1], ("MCAST_MAC_HI_3", 0x07C))
        hist = reg(m, "HIST")
        self.assertEqual(max(hist.addresses()), 0x6FC)
        self.assertTrue(all(r.width == 64 for r in m.port_regs if r.counter))

    @unittest.skipUnless(shutil.which("go"), "không có go")
    def test_go_compiles(self):
        with tempfile.TemporaryDirectory() as d:
            p = Path(d)
            (p / "regs").mkdir()
            (p / "regs" / "regs_gen.go").write_text(G.gen_go(G.load()), encoding="utf-8")
            (p / "go.mod").write_text("module x\n\ngo 1.21\n", encoding="utf-8")
            r = subprocess.run(["go", "vet", "./..."], cwd=p, capture_output=True, text=True)
            self.assertEqual(r.returncode, 0, r.stderr)
            r = subprocess.run(["gofmt", "-l", "regs"], cwd=p, capture_output=True, text=True)
            self.assertEqual(r.stdout.strip(), "", "gofmt khác định dạng")

    @unittest.skipUnless(shutil.which("cc"), "không có cc")
    def test_c_header_compiles(self):
        with tempfile.TemporaryDirectory() as d:
            p = Path(d)
            (p / "tp_regs.h").write_text(G.gen_c(G.load()), encoding="utf-8")
            (p / "t.c").write_text('#include "tp_regs.h"\nint main(void){return (int)(TP_P_TX_PKTS_LO - 0x200u);}\n')
            r = subprocess.run(["cc", "-Wall", "-Werror", "-o", str(p / "t"), str(p / "t.c")], capture_output=True,
                               text=True)
            self.assertEqual(r.returncode, 0, r.stderr)
            self.assertEqual(subprocess.run([str(p / "t")]).returncode, 0)

    def test_sv_package_shape(self):
        sv = G.gen_sv(G.load())
        self.assertTrue(sv.strip().endswith("endpackage"))
        self.assertIn("localparam logic [15:0] P_TX_PKTS_LO = 16'h0200;", sv)
        self.assertIn("localparam int unsigned P_HIST_COUNT = 64;", sv)

    def test_main_writes_outputs(self):
        with tempfile.TemporaryDirectory() as d:
            with mock.patch.object(G, "ROOT", Path(d)):
                self.assertEqual(G.main([]), 0)
            self.assertEqual([e for e in G.run_check(root=Path(d)) if e.startswith("GEN")], [])
            (Path(d) / G.OUT_GO).write_text("// sửa tay\n", encoding="utf-8")
            (Path(d) / G.OUT_C).unlink()
            errs = G.run_check(root=Path(d))
            self.assertTrue(any("khác nội dung" in e for e in errs))
            self.assertTrue(any("thiếu" in e for e in errs))


class BrokenTest(unittest.TestCase):
    """Sửa cố ý YAML/tài liệu trong thư mục tạm và kiểm lỗi được phát hiện."""

    def setUp(self):
        self.y = yaml.safe_load(G.YAML_PATH.read_text(encoding="utf-8"))
        self.tmp = tempfile.TemporaryDirectory()
        self.dir = Path(self.tmp.name)

    def tearDown(self):
        self.tmp.cleanup()

    def errs_for(self, y, doc_text=None):
        yp = self.dir / "r.yaml"
        yp.write_text(yaml.safe_dump(y, allow_unicode=True), encoding="utf-8")
        dp = self.dir / "d.md"
        dp.write_text(doc_text if doc_text is not None else G.DOC_PATH.read_text(encoding="utf-8"), encoding="utf-8")
        m = G.load(yp)
        return G.validate(m) + G.check_against_doc(m, G.parse_doc(dp))

    def port(self, y, name):
        return next(r for r in y["port"]["registers"] if r["name"] == name)

    def test_mutations(self):
        cases = [
            (lambda y: y["global"].append(copy.deepcopy(y["global"][0])), "trùng tên"),
            (lambda y: self.port(y, "SEQ_START").update(access="XX"), "access lạ"),
            (lambda y: self.port(y, "SEQ_START").update(offset=0x0D2), "không căn"),
            (lambda y: self.port(y, "SEQ_START").update(offset=0x0CC), "chồng lên"),
            (lambda y: self.port(y, "SEQ_START").update(offset=0x1000), "vượt khối"),
            (lambda y: self.port(y, "SEQ_START").update(width=16), "width"),
            (lambda y: self.port(y, "SEQ_START").update(reset=1 << 33), "reset vượt"),
            (lambda y: self.port(y, "SEQ_START").update(reset_expr="DW"), "cả reset"),
            (lambda y: self.port(y, "SEQ_START").update(name="seq_start"), "chữ hoa"),
            (lambda y: self.port(y, "IPV6_SRC").update(stride=2), "stride"),
            (lambda y: self.port(y, "PORT_CTRL")["fields"].append({"name": "X", "bits": 0}), "chồng bit"),
            (lambda y: self.port(y, "PORT_CTRL")["fields"].append({"name": "ENABLE", "bits": 9}), "trùng tên trường"),
            (lambda y: self.port(y, "PORT_CTRL")["fields"].append({"name": "Y", "bits": 40}), "vượt độ rộng"),
            (lambda y: self.port(y, "PORT_CTRL")["fields"].append({"name": "Z", "bits": 12, "access": "Q"}), "access lạ"),
            (lambda y: self.port(y, "PORT_CTRL")["fields"].append({"name": "W", "bits": 12, "reset": 2}),
             "reset vượt độ rộng trường"),
            (lambda y: self.port(y, "PORT_CTRL")["fields"].append({"name": "V", "bits": 12, "reset_expr": "FOO"}),
             "tham số lạ"),
            (lambda y: self.port(y, "PORT_CTRL").update(reset=0), "đặt reset ở trường"),
            (lambda y: self.port(y, "SEQ_START").update(reset=None, reset_expr="__import__('os')"), "không cho phép"),
            (lambda y: self.port(y, "SEQ_START").update(doc="SEQ_BEGIN"), "nhãn YAML"),
            (lambda y: self.port(y, "SEQ_START").update(access="RO"), "access YAML RO"),
            (lambda y: self.port(y, "PORT_CTRL")["fields"][0].update(bits=5), "trường ENABLE"),
            (lambda y: y["port"]["registers"].remove(self.port(y, "BCAST_N")), "không có trong YAML"),
            (lambda y: y["port"]["registers"].append({"name": "EXTRA", "doc": "EXTRA", "offset": 0x0F0,
                                                      "access": "RW"}), "không có trong tài liệu"),
            (lambda y: y["port"]["instances"].update(p2=0x2100), "gốc"),
        ]
        for mutate, needle in cases:
            y = copy.deepcopy(self.y)
            mutate(y)
            errs = self.errs_for(y)
            self.assertTrue(any(needle in e for e in errs), (needle, errs))

    def test_load_errors(self):
        for bad in ({"name": "A"}, {"name": "A", "doc": "A", "offset": 0, "access": "RW", "foo": 1},
                    {"name": "A", "doc": "A", "offset": 0, "access": "RW", "fields": [{"name": "F", "bits": "1-0"}]},
                    {"name": "A", "doc": "A", "offset": 0, "access": "RW", "fields": [{"name": "F", "bits": "0:3"}]}):
            y = copy.deepcopy(self.y)
            y["global"] = [bad]
            yp = self.dir / "r.yaml"
            yp.write_text(yaml.safe_dump(y), encoding="utf-8")
            with self.assertRaises(G.SpecError):
                G.load(yp)

    def test_main_check_reports_errors(self):
        with mock.patch.object(G, "run_check", return_value=["X: lỗi"]):
            self.assertEqual(G.main(["--check"]), 1)
        y = copy.deepcopy(self.y)
        y["global"].append(copy.deepcopy(y["global"][0]))
        yp = self.dir / "r.yaml"
        yp.write_text(yaml.safe_dump(y, allow_unicode=True), encoding="utf-8")
        m = G.load(yp)
        with mock.patch.object(G, "load", return_value=m):
            self.assertEqual(G.main([]), 1)


if __name__ == "__main__":
    unittest.main()


class SvRwTest(unittest.TestCase):
    """Package tp_regs_rw_pkg (A4): dịch reset_expr sang SV, mặt nạ bit ghi được, mọi word RW có ghi/đọc."""

    def test_sv_expr(self):
        self.assertEqual(G.sv_expr("(TB_FREQ_HZ + 999999) // 1000000"), "((TB_FREQ_HZ + 999999) / 1000000)")
        self.assertEqual(G.sv_expr("1 if VARIANT == 1 else 2"), "((VARIANT == 1) ? 1 : 2)")
        self.assertEqual(G.sv_expr("DW % 4 - 1"), "((DW % 4) - 1)")
        with self.assertRaises(G.SpecError):
            G.sv_expr("f(1)")

    def test_rw_mask(self):
        m = G.load()
        self.assertEqual(G._rw_mask(reg(m, "IP_SIZE")), 0x7FF)
        self.assertEqual(G._rw_mask(reg(m, "SCRATCH")), 0xFFFFFFFF)
        self.assertEqual(G._rw_mask(reg(m, "DST_MAC")), (1 << 64) - 1)

    def test_every_rw_word_decoded(self):
        m = G.load()
        sv = G.gen_sv_rw(m)
        gpart, ppart = sv.split("Thanh ghi RW mỗi cổng")
        for r in m.all_regs():
            part = gpart if r.scope == "global" else ppart
            for _, off in r.words():
                hit = f"16'h{off:04X}: begin c." in part
                self.assertEqual(hit, r.access == "RW", f"{r.name} @0x{off:04X}")
        self.assertIn("c.port_speed_req = (32'(((VARIANT == 1) ? 1 : 2)) << 0);", sv)
        self.assertIn("c.trial_id = (32'(1) << 0);", sv)
        self.assertIn("logic [3:0][31:0] ipv6_src;", sv)

    def test_sv_rw_verilator_lint(self):
        if shutil.which("verilator") is None:
            self.skipTest("không có verilator")
        p = G.ROOT / G.OUT_SV_RW
        r = subprocess.run(["verilator", "--lint-only", "-Wall", str(p)], capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
