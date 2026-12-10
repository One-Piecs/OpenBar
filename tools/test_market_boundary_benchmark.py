import pathlib
import unittest

from market_boundary_benchmark import (
    BENCHMARK, SESSIONS, collect, fixture_for_application,
)


class FixtureTests(unittest.TestCase):
    def test_actual_fixture_qualifies_all_bar_types(self):
        root = pathlib.Path(__file__).resolve().parent.parent
        source = (root / "work/market/vendor_forming_benchmark_test.go").read_text()
        for legacy in (False, True):
            with self.subTest(legacy=legacy):
                generated = fixture_for_application(source, legacy)
                self.assertIn("package main", generated)
                self.assertIn('"candle/market"', generated)
                self.assertIn("make([]market.Bar,3000)", generated)
                self.assertIn("rows[i]=market.Bar{", generated)
                self.assertNotRegex(generated, r"(?<![\w.])Bar(?=\s*\{)")
                self.assertIn("marketVendorForming{bar:" if legacy else "marketVendorForming{Bar:", generated)
                self.assertIn("marketVendorVisualBars(", generated)
                self.assertNotIn("market.market.Bar", generated)

    def test_medians_and_incomplete_samples(self):
        output = "\n".join(
            f"{BENCHMARK}/{session}-4 100 {ns} ns/op 221240 B/op 2 allocs/op"
            for session in SESSIONS for ns in (100, 300, 200)
        )
        self.assertEqual(collect(output, 3)["Intraday"], (200, 221240, 2))
        with self.assertRaises(RuntimeError):
            collect(output, 4)


if __name__ == "__main__":
    unittest.main()
