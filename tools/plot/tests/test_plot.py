import json
import os
import tempfile
import unittest

from tools.plot import plot_result as pr

EX = os.path.join(os.path.dirname(__file__), "..", "..", "..", "schema", "examples")


def load(name):
    with open(os.path.join(EX, f"result.{name}.json"), encoding="utf-8") as f:
        return json.load(f)


try:
    import matplotlib  # noqa: F401
    HAVE_MPL = True
except ImportError:
    HAVE_MPL = False


class SeriesTest(unittest.TestCase):
    def test_throughput_series(self):
        res = load("throughput_linear")
        tp = pr.series_throughput(res)
        self.assertEqual(set(tp), {"p1_to_p2", "p2_to_p1"})
        sizes = [r["ip_size"] for r in res["results"] if not r["broadcast"]]
        for s in tp.values():
            self.assertEqual([x[0] for x in s], sizes)
            for _, pct, ip in s:
                self.assertTrue(0 < pct <= 100)
                self.assertIsNotNone(ip)
        self.assertEqual(len(pr.series_theory(res)), len(sizes))

    def test_loss_sorted_by_rate(self):
        for d, by_size in pr.series_loss(load("throughput_binary")).items():
            for pts in by_size.values():
                rates = [p[0] for p in pts]
                self.assertEqual(rates, sorted(rates))

    def test_latency_min_le_avg_le_max(self):
        lat = pr.series_latency(load("throughput_linear"))
        self.assertTrue(lat)
        for pts in lat.values():
            for _, lo, avg, hi in pts:
                self.assertLessEqual(lo, avg)
                self.assertLessEqual(avg, hi)

    def test_histogram_is_highest_passing(self):
        res = load("throughput_linear")
        hs = pr.series_histograms(res)
        self.assertTrue(hs)
        for (size, d), (rate, h) in hs.items():
            r = next(x for x in res["results"] if x["ip_size"] == size and not x["broadcast"])
            best = max(t["rate_pct"] for t in r["directions"][d]["trials"]
                       if t["pass"] and t["valid"] and t.get("histogram"))
            self.assertEqual(rate, best)
            edges, w = pr.hist_edges(h)
            self.assertEqual(len(edges), 62)

    def test_no_throughput_modes(self):
        self.assertEqual(pr.series_throughput(load("back_to_back")), {})


@unittest.skipUnless(HAVE_MPL, "không có matplotlib")
class PlotTest(unittest.TestCase):
    def test_all_examples_plot(self):
        for name in ("throughput_linear", "throughput_binary", "latency", "frame_loss", "back_to_back",
                     "recovery", "reset", "burst", "error_neighbor"):
            with self.subTest(name), tempfile.TemporaryDirectory() as d:
                files = pr.plot(load(name), d)
                for p in files:
                    self.assertGreater(os.path.getsize(p), 0)
                if name == "throughput_linear":
                    names = {os.path.basename(p) for p in files}
                    self.assertIn("throughput.png", names)
                    self.assertIn("latency.png", names)
                    self.assertIn("loss_p1_to_p2.png", names)
                    self.assertTrue(any(n.startswith("hist_") for n in names))


if __name__ == "__main__":
    unittest.main()
