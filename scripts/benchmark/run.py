"""Compares load-balancing setups under identical load. See docs/benchmark.md."""
from __future__ import annotations

import argparse
import json
import os
import platform
import random
import statistics
import subprocess
import sys
import threading
import time
import urllib.request
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

LUA_REPORT = Path(__file__).with_name("wrk_report.lua")

# name -> (strategy, whether backends report CPU and memory usage)
SETUPS = {
    "least-connections": ("least-connections", True),
    "adaptive": ("adaptive", True),
    "adaptive, no usage data": ("adaptive", False),
}
SCENARIOS = {
    "equal": "All backends are equally loaded",
    "overloaded": "The last backend also runs CPU-bound background work",
}


def request(method: str, url: str, body: dict[str, Any] | None = None) -> str:
    headers = {"Content-Type": "application/json"}
    if token := os.environ.get("ADMIN_API_TOKEN"):
        headers["Authorization"] = f"Bearer {token}"
    data = None if body is None else json.dumps(body).encode()
    # An empty ProxyHandler keeps HTTP_PROXY from rerouting benchmark traffic.
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    with opener.open(req, timeout=15) as response:
        return response.read().decode()


def mock(backend: dict[str, Any], path: str) -> None:
    """Calls a control endpoint of cmd/mock-backend, which needs no token."""
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(backend["url"] + path, timeout=15) as response:
        response.read()


class Stack:
    def __init__(self, args: argparse.Namespace) -> None:
        self.args = args
        backends = json.loads(request("GET", f"{args.admin}/api/backend"))
        self.backends = sorted(backends, key=lambda b: b["id"])
        if len(self.backends) < 2:
            raise RuntimeError("The benchmark needs at least two backends")

    def prepare(self, scenario: str, setup: str) -> None:
        strategy, reports_usage = SETUPS[setup]
        self.restore()
        for backend in self.backends:
            mock(backend, f"/api/admin/metrics?enabled={str(reports_usage).lower()}")
        if scenario == "overloaded":
            mock(self.backends[-1], f"/api/admin/cpu?workers={self.args.overload_workers}")

        request("PUT", f"{self.args.admin}/api/config/lb", {"strategy": strategy})
        self.forget_history()

    def forget_history(self) -> None:
        """Drops latency, error and usage averages left by the previous run.

        The proxy keeps metrics per URL, so moving a backend away and back makes
        it start from nothing without restarting the proxy.
        """
        for url_suffix in ("/", ""):
            for backend in self.backends:
                request("PUT", f"{self.args.admin}/api/backend/{backend['id']}", {
                    "url": backend["url"] + url_suffix,
                    "weight": backend["weight"],
                    "enabled": True,
                })

    def restore(self) -> None:
        for backend in self.backends:
            mock(backend, "/api/admin/cpu/stop")
            mock(backend, "/api/admin/metrics?enabled=true")

    def metrics(self) -> dict[str, dict[str, Any]]:
        payload = json.loads(request("GET", f"{self.args.ops}/metrics"))
        return {b["url"]: b for b in payload["backends"]["backends"]}


def parse_wrk(output: str) -> dict[str, Any]:
    for line in output.splitlines():
        if line.startswith("RESULT "):
            return json.loads(line.removeprefix("RESULT "))
    raise RuntimeError(f"wrk printed no result:\n{output}")


def send_load(args: argparse.Namespace, seconds: int) -> dict[str, Any]:
    result = subprocess.run(
        [
            "wrk",
            "--threads", str(min(args.threads, args.connections)),
            "--connections", str(args.connections),
            "--duration", f"{seconds}s",
            "--timeout", "10s",
            "--script", str(LUA_REPORT),
            "--header", f"Host: {args.host}",
            f"{args.proxy}/work?rounds={args.rounds}",
        ],
        capture_output=True,
        text=True,
    )
    if result.returncode != 0:
        raise RuntimeError(f"wrk failed: {result.stderr or result.stdout}")
    return parse_wrk(result.stdout)


class ConcentrationSampler:
    """Samples which share of all active connections the busiest backend holds.

    Totals per run cannot show a balancer that sends everything to one backend
    and then everything to the next: each still gets a fair share in the end.
    """

    def __init__(self, stack: Stack, interval: float = 0.5) -> None:
        self.stack = stack
        self.interval = interval
        self.samples: list[float] = []
        self.stopped = threading.Event()
        self.thread = threading.Thread(target=self._run, daemon=True)

    def __enter__(self) -> ConcentrationSampler:
        self.thread.start()
        return self

    def __exit__(self, *_: object) -> None:
        self.stopped.set()
        self.thread.join()

    def _run(self) -> None:
        while not self.stopped.wait(self.interval):
            try:
                active = [b["active_connections"] for b in self.stack.metrics().values()]
            except OSError:
                continue
            if sum(active):
                self.samples.append(max(active) / sum(active))


def measure(stack: Stack, scenario: str, setup: str) -> dict[str, Any]:
    stack.prepare(scenario, setup)
    send_load(stack.args, stack.args.warmup)
    before = stack.metrics()
    with ConcentrationSampler(stack) as sampler:
        load = send_load(stack.args, stack.args.duration)
    after = stack.metrics()

    served = [after[b["url"]]["requests"] - before[b["url"]]["requests"] for b in stack.backends]
    return {
        "scenario": scenario,
        "setup": setup,
        **load,
        "requests_per_s": load["requests"] / load["duration_s"],
        "backend_share": [count / max(sum(served), 1) for count in served],
        "busiest_backend_connections": statistics.mean(sampler.samples) if sampler.samples else None,
        "backend_cpu_percent": [after[b["url"]]["cpu_percent"] for b in stack.backends],
    }


def find_problems(run: dict[str, Any]) -> list[str]:
    """Reports conditions under which a run did not test what it claims to."""
    problems = []
    reporting = [cpu > 0 for cpu in run["backend_cpu_percent"]]
    if SETUPS[run["setup"]][1] and not all(reporting):
        problems.append("a backend never reported its CPU usage")
    if not SETUPS[run["setup"]][1] and any(reporting):
        problems.append("the proxy had CPU usage data it should not have")
    if run["busiest_backend_connections"] is None:
        problems.append("active connections could not be sampled")
    if any(run["errors"].values()):
        kinds = ", ".join(f"{kind}: {count}" for kind, count in run["errors"].items() if count)
        problems.append(f"{sum(run['errors'].values())} requests failed ({kinds})")
    return problems


def schedule(runs: int, scenarios: list[str], seed: int) -> list[tuple[int, str, str]]:
    """Shuffles setups within every repetition, so that slow drift of the machine
    (heat, other processes) does not favor whichever setup always runs first."""
    rng = random.Random(seed)
    order = []
    for repetition in range(1, runs + 1):
        block = [(repetition, scenario, setup) for scenario in scenarios for setup in SETUPS]
        rng.shuffle(block)
        order += block
    return order


def spread(values: list[float], digits: int) -> str:
    median = statistics.median(values)
    return f"{median:.{digits}f} ({min(values):.{digits}f}–{max(values):.{digits}f})"


def render_report(results: dict[str, Any]) -> str:
    settings = results["settings"]
    lines = [
        "# Load balancer benchmark",
        "",
        f"{results['started_at']}, commit `{results['commit']}`, runner: {results['machine']}",
        "",
        f"{settings['runs']} runs per setup, {settings['connections']} connections, "
        f"{settings['duration']} s measured after {settings['warmup']} s of warm-up, "
        f"{settings['rounds']} hash rounds per request.",
        "",
        "Cells show the median and, in brackets, the lowest and highest run. The last "
        "column is the average during a run; an even spread over "
        f"{results['backends']} backends is {100 / results['backends']:.0f}%.",
    ]
    for scenario, description in SCENARIOS.items():
        runs = [run for run in results["runs"] if run["scenario"] == scenario]
        if not runs:
            continue
        lines += [
            "",
            f"## {description}",
            "",
            "| Setup | Requests/s | p50 ms | p99 ms | Failed | Requests to last backend % "
            "| Connections on busiest backend % |",
            "| --- | --- | --- | --- | --- | --- | --- |",
        ]
        for setup in SETUPS:
            mine = [run for run in runs if run["setup"] == setup]
            if not mine:
                continue
            busiest = [
                r["busiest_backend_connections"] * 100
                for r in mine
                if r["busiest_backend_connections"] is not None
            ]
            lines.append(
                f"| {setup} "
                f"| {spread([r['requests_per_s'] for r in mine], 0)} "
                f"| {spread([r['p50_ms'] for r in mine], 1)} "
                f"| {spread([r['p99_ms'] for r in mine], 1)} "
                f"| {sum(sum(r['errors'].values()) for r in mine)} "
                f"| {spread([r['backend_share'][-1] * 100 for r in mine], 1)} "
                f"| {spread(busiest, 0) if busiest else 'n/a'} |"
            )

    problems = [
        f"- Run {run['repetition']}, {run['scenario']}, {run['setup']}: {problem}"
        for run in results["runs"]
        for problem in run["problems"]
    ]
    if problems:
        lines += ["", "## Problems", "", "Check these before trusting the tables.", "", *problems]
    return "\n".join(lines) + "\n"


def wait_until_ready(args: argparse.Namespace) -> Stack:
    deadline = time.monotonic() + 60
    while True:
        try:
            stack = Stack(args)
            stack.metrics()
            stack.restore()
            return stack
        except OSError as error:
            if time.monotonic() > deadline:
                raise RuntimeError(f"The stack did not become ready: {error}") from error
            time.sleep(1)


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--proxy", default="http://127.0.0.1:8080", help="public proxy URL")
    parser.add_argument("--admin", default="http://127.0.0.1:8081", help="admin API URL")
    parser.add_argument("--ops", default="http://127.0.0.1:9091", help="operational endpoint URL")
    parser.add_argument("--host", default="bench.local", help="virtual host to request")
    parser.add_argument("--scenario", choices=SCENARIOS, action="append", help="default: all")
    parser.add_argument("--runs", type=int, default=5)
    parser.add_argument("--connections", type=int, default=60)
    parser.add_argument("--threads", type=int, default=2, help="wrk threads")
    parser.add_argument("--duration", type=int, default=30, help="measured seconds per run")
    parser.add_argument("--warmup", type=int, default=12, help="discarded seconds per run")
    parser.add_argument("--rounds", type=int, default=10_000, help="CPU work per request")
    parser.add_argument("--overload-workers", type=int, default=4)
    parser.add_argument("--seed", type=int, default=1, help="order of the setups")
    parser.add_argument("--output", type=Path, default=Path("benchmark-results"))
    args = parser.parse_args(argv)
    if min(args.runs, args.connections, args.threads, args.duration) < 1:
        parser.error("runs, connections, threads and duration must be positive")
    if args.warmup < 7:
        parser.error("warmup must be at least 7 s: the proxy collects CPU usage every 5 s")
    return args


def main() -> None:
    args = parse_args()
    stack = wait_until_ready(args)
    order = schedule(args.runs, args.scenario or list(SCENARIOS), args.seed)
    started = datetime.now(timezone.utc)
    results: dict[str, Any] = {
        "started_at": started.isoformat(timespec="seconds"),
        "commit": os.environ.get("BENCHMARK_COMMIT") or "unknown",
        "machine": f"{platform.platform()}, {os.cpu_count()} CPUs",
        "backends": len(stack.backends),
        "settings": {k: str(v) if isinstance(v, Path) else v for k, v in vars(args).items()},
        "runs": [],
    }
    directory = args.output / started.strftime("%Y%m%d-%H%M%S")
    directory.mkdir(parents=True)

    minutes = len(order) * (args.warmup + args.duration) / 60
    print(f"{len(order)} runs, about {minutes:.0f} minutes", flush=True)
    try:
        for number, (repetition, scenario, setup) in enumerate(order, 1):
            run = {"repetition": repetition, **measure(stack, scenario, setup)}
            run["problems"] = find_problems(run)
            results["runs"].append(run)
            print(
                f"[{number}/{len(order)}] {scenario}, {setup}: "
                f"{run['requests_per_s']:.0f} req/s, p99 {run['p99_ms']:.1f} ms"
                + "".join(f" [{problem}]" for problem in run["problems"]),
                flush=True,
            )
            # Written after every run so that an interrupted benchmark is not lost.
            (directory / "results.json").write_text(json.dumps(results, indent=2), encoding="utf-8")
            (directory / "report.md").write_text(render_report(results), encoding="utf-8")
    finally:
        stack.restore()

    print("\n" + render_report(results))
    print(f"Saved to {directory}")


if __name__ == "__main__":
    try:
        main()
    except RuntimeError as error:
        sys.exit(f"Benchmark failed: {error}")
