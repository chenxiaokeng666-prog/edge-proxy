"""Run with: python3 -m unittest discover scripts/benchmark"""
from __future__ import annotations

import unittest

import run


def sample_run(**overrides: object) -> dict:
    return {
        "repetition": 1,
        "scenario": "equal",
        "setup": "adaptive",
        "errors": {"read": 0, "timeout": 0},
        "requests_per_s": 1000.0,
        "p50_ms": 5.0,
        "p99_ms": 20.0,
        "backend_share": [0.5, 0.3, 0.2],
        "busiest_backend_connections": 0.4,
        "backend_cpu_percent": [90.0, 80.0, 70.0],
        "problems": [],
        **overrides,
    }


class RunnerTest(unittest.TestCase):
    def test_schedule_is_complete_repeatable_and_mixed(self) -> None:
        order = run.schedule(5, ["equal", "overloaded"], seed=1)
        self.assertEqual(len(order), len(set(order)))
        self.assertEqual(len(order), 5 * 2 * len(run.SETUPS))
        self.assertEqual(order, run.schedule(5, ["equal", "overloaded"], seed=1))
        # Every repetition is finished before the next one starts.
        self.assertEqual([entry[0] for entry in order], sorted(entry[0] for entry in order))
        first_of_each_repetition = {order[i * 6][1:] for i in range(5)}
        self.assertGreater(len(first_of_each_repetition), 1)

    def test_parse_wrk(self) -> None:
        output = 'Running 5s test\nRESULT {"requests": 10, "errors": 0}\n'
        self.assertEqual(run.parse_wrk(output), {"requests": 10, "errors": 0})
        with self.assertRaisesRegex(RuntimeError, "no result"):
            run.parse_wrk("unable to connect")

    def test_find_problems(self) -> None:
        self.assertEqual(run.find_problems(sample_run()), [])
        self.assertEqual(len(run.find_problems(sample_run(backend_cpu_percent=[90.0, 0, 70.0]))), 1)
        self.assertEqual(
            run.find_problems(sample_run(errors={"read": 0, "status": 1, "timeout": 2})),
            ["3 requests failed (status: 1, timeout: 2)"],
        )
        no_data = "adaptive, no usage data"
        self.assertEqual(len(run.find_problems(sample_run(setup=no_data))), 1)
        self.assertEqual(run.find_problems(sample_run(setup=no_data, backend_cpu_percent=[0, 0, 0])), [])

    def test_report_shows_median_range_and_problems(self) -> None:
        runs = [sample_run(repetition=i, requests_per_s=rate) for i, rate in enumerate([900.0, 1000.0, 1500.0], 1)]
        runs[2]["problems"] = ["3 requests failed"]
        report = run.render_report({
            "started_at": "now",
            "commit": "abc",
            "machine": "test",
            "backends": 3,
            "settings": {"runs": 3, "connections": 1, "duration": 1, "warmup": 7, "rounds": 1},
            "runs": runs,
        })
        self.assertIn("| adaptive | 1000 (900–1500) |", report)
        self.assertIn("- Run 3, equal, adaptive: 3 requests failed", report)
        self.assertNotIn("background work", report)


if __name__ == "__main__":
    unittest.main()
