"""Test của bản tham chiếu và hợp đồng C5 phía Python (chạy: python3 -m unittest discover -s tools -t .)."""

import glob
import io
import json
import pathlib
import random
import unittest
from contextlib import redirect_stdout

from tools.ref import gen_cases, ref

try:  # jsonschema chỉ cần cho phần schema (ADR-011); CI của mô hình A1 không cài nó.
    import jsonschema

    from tools.ref import gen_corpus
    from tools.ref.validate import SCHEMAS, validate, validator
    HAVE_JSONSCHEMA = True
except ImportError:  # pragma: no cover
    HAVE_JSONSCHEMA = False

ROOT = pathlib.Path(__file__).resolve().parents[3]
TD = ROOT / "tools" / "ref" / "testdata"


def capture(fn, *args):
    buf = io.StringIO()
    with redirect_stdout(buf):
        fn(*args)
    return buf.getvalue()


class TestReference(unittest.TestCase):
    def test_cases_reproducible(self):
        self.assertEqual(capture(gen_cases.main), (TD / "cases.json").read_text())

    def test_expected_reproducible(self):
        out = capture(ref.main, ["ref", str(TD / "cases.json")])
        self.assertEqual(out, (TD / "expected.json").read_text())

    def test_coverage_of_states(self):
        exp = json.loads((TD / "expected.json").read_text())
        self.assertGreaterEqual(len(exp), 200)
        seen = set()
        for c in exp:
            seen.add("test:" + c["status"])
            for s in c["sizes"]:
                for d in s["directions"].values():
                    seen.add(d["status"])
                    seen.update("flag:" + f for f in d["flags"])
        for k in ["ok", "at_max", "below_start", "no_path", "mtu_exceeded", "invalid", "flag:non_monotonic",
                  "flag:anomaly", "flag:pause_seen", "flag:neighbor_changed", "flag:unstable", "flag:mac_limited",
                  "test:error"]:
            self.assertIn(k, seen)

    def test_linear_hand_example(self):
        # docs/05 §4.2: start 10 step 10, step_fine 1; DUT mất từ trên 64 % → 64, 12 lần thử.
        case = {"name": "x", "config": json.loads((ROOT / "schema/examples/config_normalized.throughput_linear.json").read_text()),
                "model": {"line_rate_mbps": 10000, "dw": 8, "port_clk_hz": 156250000,
                          "dirs": {"p1_to_p2": {"cap_milli": 64000}, "p2_to_p1": {"cap_milli": 64000}}}}
        case["config"].update({"ip_sizes": [64], "rate": {"start": 10, "step": 10, "max": 100, "step_fine": 1},
                               "broadcast_pct": 0, "loss_max_pct": 0, "direction": "bidir"})
        out = ref.run_case(case)
        d = out["sizes"][0]["directions"]["p1_to_p2"]
        self.assertEqual((d["status"], d["max_pass_milli"], len(d["trials"])), ("ok", 64000, 12))

    def test_binary_hand_example(self):
        case = {"name": "x", "config": {"mode": "throughput", "direction": "p1_to_p2", "ip_sizes": [512],
                                        "rate": {"start": 10, "step": 10, "max": 100, "step_fine": None},
                                        "trial_s": 10, "loss_max_pct": 0, "broadcast_pct": 0,
                                        "throughput": {"search": "binary", "resolution_pct": 1, "search_trial_s": 2}},
                "model": {"line_rate_mbps": 10000, "dirs": {"p1_to_p2": {"cap_milli": 37500}}}}
        d = ref.run_case(case)["sizes"][0]["directions"]["p1_to_p2"]
        self.assertEqual(d["status"], "ok")
        self.assertTrue(36500 <= d["max_pass_milli"] <= 37500)
        self.assertEqual(d["trials"][-1][1], "verify")


@unittest.skipUnless(HAVE_JSONSCHEMA, "cần jsonschema")
class TestSchemas(unittest.TestCase):
    def test_meta(self):
        for s in SCHEMAS.values():
            jsonschema.Draft202012Validator.check_schema(s)

    def test_examples(self):
        n = 0
        for pat, name in [("result.*.json", "result"), ("config.*.json", "test_config"),
                          ("config_normalized.*.json", "test_config"), ("saved_config.*.json", "saved_config")]:
            v = validator(name)
            for p in sorted(glob.glob(str(ROOT / "schema" / "examples" / pat))):
                errs = list(v.iter_errors(json.loads(pathlib.Path(p).read_text())))
                self.assertEqual(errs, [], p)
                n += 1
        self.assertGreaterEqual(n, 30)
        modes = set()
        for p in glob.glob(str(ROOT / "schema" / "examples" / "result.*.json")):
            modes.add(json.loads(pathlib.Path(p).read_text())["test"]["config"]["mode"])
        self.assertEqual(modes, {"throughput", "latency", "frame_loss", "back_to_back", "recovery", "reset", "burst"})

    def test_result_schema_rejects(self):
        r = json.loads((ROOT / "schema/examples/result.throughput_linear.json").read_text())
        v = validator("result")
        bad = json.loads(json.dumps(r))
        bad["results"][0]["directions"]["p1_to_p2"]["trials"][0]["histogram"]["bins"].pop()
        self.assertTrue(list(v.iter_errors(bad)))
        bad = json.loads(json.dumps(r))
        bad["results"][0]["directions"]["p1_to_p2"]["verdict"]["status"] = "great"
        self.assertTrue(list(v.iter_errors(bad)))

    def test_corpus_reproducible(self):
        self.assertEqual(capture(gen_corpus.main), (TD / "config_corpus.json").read_text())

    def test_hand_labels(self):
        ok = [{"profile": "rfc2544"}, {"ip_sizes": [46], "rate": {"start": 1, "step": 1}},
              {"mode": "burst", "ip_sizes": [64]}]
        bad = [{}, {"ip_sizes": [46], "ip_version": 6, "rate": {"start": 1, "step": 1}},
               {"ip_sizes": [64], "rate": {"start": 50, "step": 1, "max": 40}},
               {"ip_sizes": [64], "rate": {"start": 1, "step": 1, "step_fine": 1}},
               {"profile": "rfc2544", "mode": "latency", "latency": {"repeats": 5}},
               {"mode": "frame_loss", "ip_sizes": [64], "rate": {"start": 1, "step": 20}},
               {"mode": "latency", "ip_sizes": [64], "latency": {"rate_from": "manual"}}]
        for c in ok:
            self.assertEqual(validate(c), [], c)
        for c in bad:
            self.assertNotEqual(validate(c), [], c)


if __name__ == "__main__":
    unittest.main()
