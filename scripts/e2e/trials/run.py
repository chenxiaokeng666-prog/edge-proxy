"""Runs a trial of a working and of a broken version through real containers.

Starts its own stack, see compose.yml, and removes it at the end.
"""
from __future__ import annotations

import http.client
import json
import subprocess
import sys
import time
from collections import Counter
from pathlib import Path
from typing import Any, Callable

COMPOSE_FILE = Path(__file__).with_name("compose.yml")
PROXY = ("127.0.0.1", 18080)
ADMIN = ("127.0.0.1", 18081)
ADMIN_TOKEN = "e2e-only-api-token"
DOMAIN = "app.example.com"

# One address would be one client, and all requests would land on one side. With
# 300 clients and a share of 20%, fewer than 20 in the trial is practically
# impossible.
CLIENTS = [f"198.18.{i // 250}.{i % 250 + 1}" for i in range(300)]
SHARE_PERCENT = 20
FEWEST_TRIAL_CLIENTS = 20


def compose(*args: str, check: bool = True) -> None:
    subprocess.run(["docker", "compose", "-f", str(COMPOSE_FILE), *args], check=check)


def call(address: tuple[str, int], method: str, path: str, headers: dict[str, str],
         body: str | None = None) -> tuple[int, str]:
    connection = http.client.HTTPConnection(*address, timeout=10)
    try:
        connection.request(method, path, body=body, headers=headers)
        response = connection.getresponse()
        return response.status, response.read().decode()
    finally:
        connection.close()


def admin(method: str, path: str, body: dict[str, Any] | None = None, expect: int = 200) -> Any:
    status, text = call(
        ADMIN, method, path,
        {"Authorization": f"Bearer {ADMIN_TOKEN}", "Content-Type": "application/json"},
        None if body is None else json.dumps(body),
    )
    check(status == expect, f"{method} {path} returned {status}, want {expect}: {text.strip()}")
    return json.loads(text) if status == 200 else text


def send(client: str, method: str = "GET", body: str | None = None) -> tuple[int, str]:
    """Returns the status and the version that answered, such as app-v1."""
    status, text = call(PROXY, method, "/", {"Host": DOMAIN, "X-Forwarded-For": client}, body)
    return status, text.split(".")[0].strip()


def check(condition: bool, message: str) -> None:
    if not condition:
        raise AssertionError(message)


def wait_for(description: str, condition: Callable[[], bool], timeout: float = 60) -> None:
    deadline = time.monotonic() + timeout
    last_error: Exception | None = None
    while time.monotonic() < deadline:
        try:
            if condition():
                return
        except (OSError, http.client.HTTPException, AssertionError) as error:
            last_error = error
        time.sleep(0.2)
    raise TimeoutError(f"Timed out waiting until {description}, last error: {last_error!r}")


def wait_until_healthy() -> None:
    wait_for("all backends are healthy",
             lambda: all(backend.get("active") for backend in admin("GET", "/api/backend")))


def served_by_all() -> Counter[tuple[int, str]]:
    return Counter(send(client) for client in CLIENTS)


def start_trial(backend: str, **settings: Any) -> str:
    trial = admin("POST", "/api/trial", {
        "domain": DOMAIN, "backend_ids": [backend], "share_percent": SHARE_PERCENT, **settings,
    })
    check(trial["running"], f"trial does not run: {trial}")
    return trial["id"]


def results(expected_requests: int) -> dict[str, Any]:
    """Waits for the last requests, which are recorded just after their response."""
    trial: dict[str, Any] = {}

    def complete() -> bool:
        nonlocal trial
        trial = admin("GET", "/api/trial")
        return trial["current"]["requests"] + trial["trial"]["requests"] >= expected_requests

    wait_for(f"{expected_requests} requests are recorded", complete, timeout=10)
    total = trial["current"]["requests"] + trial["trial"]["requests"]
    check(total == expected_requests, f"{total} requests were recorded, want {expected_requests}")
    return trial


def keep_working_version() -> None:
    print("Trial of a working version...", flush=True)
    check(served_by_all() == {(200, "app-v1"): len(CLIENTS)}, "app-v1 does not serve everyone at first")

    trial_id = start_trial("app-v2")
    admin("POST", "/api/trial", {
        "domain": DOMAIN, "backend_ids": ["app-broken"], "share_percent": SHARE_PERCENT,
    }, expect=409)

    first = {client: send(client) for client in CLIENTS}
    second = {client: send(client) for client in CLIENTS}
    check(first == second, "some clients changed sides between two requests")

    served = Counter(first.values())
    print(f"  served by {dict(served)}", flush=True)
    check(set(served) == {(200, "app-v1"), (200, "app-v2")}, f"unexpected answers: {served}")
    check(served[200, "app-v2"] >= FEWEST_TRIAL_CLIENTS, "too few clients in the trial")

    trial = results(2 * len(CLIENTS))
    for side, version in (("current", "app-v1"), ("trial", "app-v2")):
        seen = served[200, version]
        check(trial[side]["clients"] == seen, f"{side}: {trial[side]['clients']} clients, but {seen} were served")
        check(trial[side]["requests_per_backend"] == {version: 2 * seen}, f"{side}: {trial[side]}")
        check(trial[side]["errors"]["total"] == 0, f"{side} has errors: {trial[side]['errors']}")
    difference = trial["error_rate_difference"]
    check(difference["low"] <= 0 <= difference["high"], f"found a difference: {difference}")

    admin("POST", f"/api/trial/{trial_id}/keep")
    check(admin("GET", "/api/trial")["end_reason"] == "kept", "trial was not marked as kept")
    check(served_by_all() == {(200, "app-v2"): len(CLIENTS)}, "app-v2 does not serve everyone after keeping it")

    print("Restarting the proxy...", flush=True)
    compose("restart", "reverse-proxy")
    wait_until_healthy()
    admin("GET", "/api/trial", expect=404)
    check(served_by_all() == {(200, "app-v2"): len(CLIENTS)}, "the kept version was not saved")


def stop_broken_version() -> None:
    print("Trial of a broken version...", flush=True)
    trial_id = start_trial("app-broken", max_error_increase=100)  # never ends by itself

    served = served_by_all()
    check(served == {(200, "app-v2"): len(CLIENTS)}, f"clients were not rescued: {served}")

    trial = results(len(CLIENTS))
    tested, current = trial["trial"], trial["current"]
    print(f"  all {len(CLIENTS)} clients got an answer, {tested['errors']['failed']} failures were counted", flush=True)
    check(tested["requests"] >= FEWEST_TRIAL_CLIENTS, "too few requests in the trial")
    check(tested["errors"]["failed"] == tested["requests"], f"rescued requests do not count as failed: {tested}")
    check(tested["requests_per_backend"] == {"app-broken": tested["requests"]}, f"trial: {tested}")
    check(current["errors"]["total"] == 0, f"current side has errors: {current['errors']}")
    check(trial["error_rate_difference"]["low"] > 0.5, f"unclear difference: {trial['error_rate_difference']}")

    decisions = [d for d in admin("GET", "/api/decisions?limit=200") if d.get("trial_side") == "trial"]
    attempts = Counter((d["attempt"], d["backend_id"]) for d in decisions)
    check(attempts[1, "app-broken"] > 0 and attempts[2, "app-v2"] > 0, f"decisions: {attempts}")
    check(set(attempts) == {(1, "app-broken"), (2, "app-v2")}, f"decisions: {attempts}")

    # A write may have been carried out, so it must not be sent twice.
    writes = Counter(send(client, "POST", "data")[0] for client in CLIENTS)
    check(writes == {200: current["requests"], 502: tested["requests"]}, f"answers to writes: {writes}")

    admin("POST", f"/api/trial/{trial_id}/stop")
    ended = results(2 * len(CLIENTS))
    check(ended["end_reason"] == "stopped" and not ended["can_keep"], f"ended as {ended['end_reason']}")
    admin("POST", f"/api/trial/{trial_id}/keep", expect=400)

    writes = Counter(send(client, "POST", "data") for client in CLIENTS)
    check(writes == {(200, "app-v2"): len(CLIENTS)}, f"answers to writes after the trial: {writes}")
    results(2 * len(CLIENTS))  # requests after the end do not count


def broken_version_stops_by_itself() -> None:
    print("Trial of a broken version that nobody watches...", flush=True)
    trial_id = start_trial("app-broken")
    check(served_by_all() == {(200, "app-v2"): len(CLIENTS)}, "clients were not rescued")

    trial = admin("GET", "/api/trial")
    print(f"  ended after {trial['trial']['requests']} requests", flush=True)
    check(trial["end_reason"] == "too_many_errors", f"trial did not end by itself: {trial}")
    check(trial["trial"]["requests"] < FEWEST_TRIAL_CLIENTS + 10, f"ended late: {trial['trial']}")
    admin("POST", f"/api/trial/{trial_id}/keep", expect=400)

    writes = Counter(send(client, "POST", "data") for client in CLIENTS)
    check(writes == {(200, "app-v2"): len(CLIENTS)}, f"answers to writes after the trial: {writes}")


def main() -> None:
    try:
        compose("up", "-d", "--build")
        wait_until_healthy()
        keep_working_version()
        stop_broken_version()
        broken_version_stops_by_itself()
    except BaseException:
        compose("logs", "--no-color", "--tail", "100", "reverse-proxy", "admin-api", check=False)
        raise
    finally:
        compose("down", "--volumes", "--remove-orphans", check=False)
    print("Trial E2E test passed.")


if __name__ == "__main__":
    try:
        main()
    except (AssertionError, TimeoutError, subprocess.CalledProcessError) as error:
        sys.exit(f"E2E test failed: {error}")
