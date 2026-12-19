#!/usr/bin/env python3
"""B7-02：由 B2 共用測資產生 Go 服務，執行固定的小量本機基準。"""

import argparse
from collections import Counter
from concurrent.futures import ThreadPoolExecutor, wait
from contextlib import contextmanager
from copy import deepcopy
from datetime import datetime
import hashlib
from http.client import HTTPException
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
from math import ceil
import os
from pathlib import Path
import platform
import re
import signal
import subprocess
import sys
import tempfile
import threading
import time


HERE = Path(__file__).resolve().parent
# 直接使用 B2 的來源讀取、環境綁定、CLI 命令與 HTTP 請求。
sys.dont_write_bytecode = True
sys.path.insert(0, str(HERE.parent / "b2/check"))
import run as b2

BODY_LIMIT = 2 << 20
SLOW_MS = 4000


def emit(label, value):
    b2.log(f"{label} {json.dumps(value, ensure_ascii=False, sort_keys=True)}")


def sha256(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def go_environment(work):
    scratch = work / "tmp"
    scratch.mkdir()
    telemetry = work / "telemetry"
    telemetry.mkdir()
    (telemetry / "mode").write_text("off\n", encoding="utf-8")
    return dict(os.environ, GOMODCACHE="/tmp/boxer-b1-mod", GOCACHE="/tmp/boxer-b1-go",
                GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", GOENV="off",
                GOWORK="off", GOFLAGS="-mod=readonly", TEST_TELEMETRY_DIR=str(telemetry),
                TMPDIR=str(scratch), GOTMPDIR=str(scratch), GOMAXPROCS="4")


class Batch:
    def __init__(self, fixtures):
        self.fixtures = fixtures
        self.condition = threading.Condition()
        self.calls = Counter()
        self.active = 0

    def drained(self, expected):
        with self.condition:
            self.condition.wait_for(
                lambda: self.active == 0 and sum(self.calls.values()) >= expected, timeout=5)
            return self.calls.copy(), self.active


class MockHandler(BaseHTTPRequestHandler):
    def respond(self):
        batch = self.server.batch
        node = self.server.node
        fixture = batch.fixtures[node]
        with batch.condition:
            batch.calls[(node, self.command, self.path)] += 1
            batch.active += 1
        try:
            if (self.command, self.path) != (fixture["method"], fixture["path"]):
                self.send_error(404)
                return
            time.sleep(fixture["delayMs"] / 1000)
            self.send_response(fixture["status"])
            headers = {"Content-Type": "application/json", **fixture["headers"]}
            for name, value in headers.items():
                self.send_header(name, value)
            self.send_header("Content-Length", str(len(fixture["body"])))
            self.end_headers()
            if self.command != "HEAD":
                self.wfile.write(fixture["body"])
        except (BrokenPipeError, ConnectionResetError):
            # 逾時取消後，Mock 寫回已關閉的連線是預期行為。
            pass
        finally:
            with batch.condition:
                batch.active -= 1
                batch.condition.notify_all()

    do_GET = do_HEAD = do_POST = do_PUT = do_PATCH = do_DELETE = do_OPTIONS = respond

    def log_message(self, _fmt, *_args):
        pass


@contextmanager
def mocks(fixtures):
    servers = []
    initial = Batch(fixtures)
    try:
        for node in fixtures:
            server = ThreadingHTTPServer(("127.0.0.1", 0), MockHandler)
            server.node, server.batch = node, initial
            thread = threading.Thread(target=server.serve_forever,
                                      kwargs={"poll_interval": 0.05}, daemon=True)
            servers.append((server, thread))
            thread.start()
        yield [server for server, _ in servers]
    finally:
        for server, thread in servers:
            if thread.is_alive():
                server.shutdown()
                thread.join()
            server.server_close()


def generate(boxer, work, env, source, name):
    module = work / name
    b2.command([boxer, "generate", "go", source, "--env", "go-env.yaml",
                "--module", "example.org/customer-api", "--out", module], work, env)
    b2.command(["go", "build", "-buildvcs=false", "-o", "customer-server", "./cmd/server"],
               module, env, timeout=300)
    binary = module / "customer-server"
    emit("artifact", {"name": name, "source_sha256": sha256(work / source),
                      "binary_sha256": sha256(binary)})
    return binary


@contextmanager
def go_server(binary, work, env, label):
    # B2 的 go_server 只回傳埠號，此處另保留本次程序 PID 供 RSS 取樣。
    args = [str(binary), "-addr", "127.0.0.1:0"]
    b2.log("+ " + " ".join(args))
    stdout, stderr = work / f"{label}.stdout", work / f"{label}.stderr"
    with stdout.open("w") as out, stderr.open("w") as err:
        process = subprocess.Popen(args, cwd=binary.parent, env=env, stdout=out, stderr=err)
        try:
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline:
                b2.require(process.poll() is None, "Go 服務啟動失敗")
                first, newline, _ = stdout.read_text(encoding="utf-8").partition("\n")
                if newline:
                    match = re.fullmatch(r"127\.0\.0\.1:(\d+)", first)
                    b2.require(match and 0 < int(match[1]) <= 65535, "Go 服務未提供 loopback 埠")
                    emit("server", {"label": label, "pid": process.pid, "address": first})
                    yield int(match[1]), process.pid
                    return
                time.sleep(0.025)
            raise RuntimeError("Go 服務啟動逾時")
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
            if stderr.stat().st_size:
                b2.log(stderr.read_text(encoding="utf-8", errors="replace").strip())


def rss_kib(pid):
    # ps 的 rss 單位為 KiB，只查詢本次啟動的 Go 服務。
    try:
        return int(subprocess.check_output(["ps", "-o", "rss=", "-p", str(pid)],
                                           text=True, timeout=3).strip())
    except (OSError, ValueError, subprocess.SubprocessError):
        return None


def sample(port, case):
    started = time.perf_counter()
    try:
        response = b2.request(port, case)
    except (OSError, HTTPException) as exc:
        return (time.perf_counter() - started) * 1000, {"transport_error": type(exc).__name__}
    elapsed = (time.perf_counter() - started) * 1000
    headers = {key.lower(): value for key, value in response["headers"].items()}
    try:
        body = json.loads(response["body"])
    except json.JSONDecodeError:
        body = response["body"]
    return elapsed, {"status": response["status"], "body": body,
                     "headers": {key: headers.get(key.lower())
                                 for key in case["expect"]["response"]["headers"]}}


def phase(name, address, servers, fixtures, case, count, concurrency, expected=None, bounds=None):
    port, pid = address
    healthy = case["expect"]["response"]
    expected = expected if expected is not None else healthy
    batch = Batch(fixtures)
    for server in servers:
        server.batch = batch
    wanted = Counter({(node, call["method"], call["path"]): count * call["count"]
                      for node, call in case["expect"]["calls"].items()})

    before = rss_kib(pid)
    memory = [before]
    with ThreadPoolExecutor(max_workers=concurrency) as pool:
        started = time.perf_counter()
        jobs = [pool.submit(sample, port, case) for _ in range(count)]
        pending = set(jobs)
        while pending:
            _, pending = wait(pending, timeout=0.05)
            if pending:
                memory.append(rss_kib(pid))
        elapsed = time.perf_counter() - started
    after = rss_kib(pid)
    memory.append(after)

    samples = [job.result() for job in jobs]
    latencies = sorted(ms for ms, _ in samples)
    failures = sum(response != healthy for _, response in samples)
    outcomes = Counter(json.dumps(response, sort_keys=True, ensure_ascii=False)
                       for _, response in samples)
    unexpected = sum(response != expected or (bounds is not None and not bounds[0] <= ms <= bounds[1])
                     for ms, response in samples)
    # Go 回應逾時時，Mock 可能尚未完成；必須收束本批後才切換故障設定。
    observed, active = batch.drained(sum(wanted.values()))
    readings = [value for value in memory if value is not None]
    passed = unexpected == 0 and observed == wanted and active == 0 and len(readings) == len(memory)
    emit("phase", {
        "name": name, "samples": count, "concurrency": concurrency,
        "wall_ms": round(elapsed * 1000, 2), "requests_per_second": round(count / elapsed, 2),
        "errors": failures, "error_rate_pct": round(failures * 100 / count, 2),
        "unexpected": unexpected, "expected": expected, "latency_bounds_ms": bounds,
        "outcomes": [{"count": n, "response": json.loads(key)} for key, n in outcomes.items()],
        "latency_ms": {f"p{p}": round(latencies[ceil(count * p / 100) - 1], 2) for p in (50, 95, 99)},
        "max_ms": round(latencies[-1], 2), "samples_ms": [round(ms, 2) for ms, _ in samples],
        "rss_kib": {"before": before, "sampled_peak": max(readings, default=None),
                    "after": after, "readings": len(readings)},
        "mock": {node: {"delay_ms": item["delayMs"], "body_bytes": len(item["body"])}
                 for node, item in fixtures.items()},
        "calls": [{"node": node, "method": method, "path": path, "count": n}
                  for (node, method, path), n in sorted(observed.items())],
        "expected_calls": sum(wanted.values()), "active_after_drain": active,
        "result": "PASS" if passed else "FAIL",
    })
    b2.require(active == 0, "Mock 尚未收束，停止後續負載")
    return passed


def capability_probes(boxer, work, env):
    flow = b2.load_yaml(work / "composition.yaml")
    limited = deepcopy(flow)
    limited["spec"]["maxCalls"] = 1
    cached = deepcopy(flow)
    cached["spec"]["nodes"].insert(0, {"id": "cache_read", "type": "cache", "operation": "get",
                                       "requiredEffect": True, "inputs": {"key": "request.path.id"}})
    for name, variant in (("call-budget", limited), ("cache", cached)):
        source = work / f"{name}.yaml"
        source.write_text(b2.json_text(variant), encoding="utf-8")
        out = work / name
        args = [str(boxer), "generate", "go", source.name, "--env", "go-env.yaml",
                "--module", "example.org/customer-api", "--out", str(out)]
        result = subprocess.run(args, cwd=work, env=env, text=True, capture_output=True, timeout=30)
        emit("capability", {"name": name, "command": args, "exit": result.returncode,
                            "output_created": out.exists(), "diagnostic": (result.stdout + result.stderr).strip()})


def runtime_probes(work):
    env = go_environment(work)
    b2.load_examples(work)
    flow = b2.load_yaml(work / "composition.yaml")
    nodes = flow["spec"]["nodes"]
    nodes.insert(0, {"id": "cache_read", "type": "cache", "operation": "get",
                     "inputs": {"key": "request.path.id"}})
    nodes.insert(-1, {"id": "cache_pick", "type": "branch", "inputs": {"hit": "cache_read.hit"},
                      "jq": ".hit", "then": "cache_read.value", "else": "compose"})
    nodes[-1]["inputs"]["body"] = "cache_pick"
    source = work / "cache-flow.yaml"
    source.write_text(b2.json_text(flow), encoding="utf-8")
    emit("run", {"caseId": "B7-02", "runId": work.name,
                 "timestamp": datetime.now().astimezone().isoformat(),
                 "revision": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=b2.ROOT, text=True).strip(),
                 "target": "composition.Executor / local RESP2 TCP fixture and mock Caller",
                 "inputs": {name: sha256(work / name) for name in ("composition.yaml", "environment.yaml", "tests.yaml", source.name)}})
    b2.command(["go", "run", "-buildvcs=false", HERE / "cache_probe.go", work], b2.ROOT / "contracts", env)
    b2.command(["go", "test", "-v", "-count=1", "-timeout=15s", "-run", "^TestFallbackBudget$", "./composition"],
               b2.ROOT / "contracts", env)
    return 0


def run(work):
    env = go_environment(work)
    environment, case, fixtures = b2.load_examples(work)
    fixtures = {node: {**item, "body": item["body"].encode("utf-8")} for node, item in fixtures.items()}
    emit("run", {"caseId": "B7-02", "runId": work.name, "timestamp": datetime.now().astimezone().isoformat(),
                 "revision": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=b2.ROOT, text=True).strip(),
                 "go": subprocess.check_output(["go", "version"], env=env, text=True).strip(),
                 "python": platform.python_version(), "host": platform.system() + "/" + platform.machine(),
                 "inputs": {name: sha256(work / name) for name in ("composition.yaml", "environment.yaml", "tests.yaml")},
                 "gomaxprocs": 4, "client_timeout_ms": 15000, "body_limit_bytes": BODY_LIMIT,
                 "rss_interval_ms": 50, "target": "Go generated server / loopback HTTP"})
    boxer = work / "boxer"
    b2.command(["go", "build", "-buildvcs=false", "-o", boxer, "./cmd/boxer"], b2.ROOT / "contracts", env, timeout=300)
    b2.command([boxer, "test", "composition.yaml", "--env", "environment.yaml", "--suite", "tests.yaml"], work, env)

    with mocks(fixtures) as servers:
        bindings = {fixtures[s.node]["service"]: f"http://127.0.0.1:{s.server_port}" for s in servers}
        b2.bind_environment(environment, bindings, work / "go-env.yaml")
        emit("bindings", bindings)
        good = generate(boxer, work, env, "composition.yaml", "good")
        previous_digest = sha256(good)
        source = (work / "composition.yaml").read_text(encoding="utf-8")
        b2.require(source.count("select(.active == true)") == 1, "共用 jq 範例已變更")
        (work / "regression.yaml").write_text(source.replace("select(.active == true)", "select(.active == false)"),
                                              encoding="utf-8")
        bad = generate(boxer, work, env, "regression.yaml", "regression")
        capability_probes(boxer, work, env)

        slow = deepcopy(fixtures)
        slow["customer"]["delayMs"] = SLOW_MS
        boundary = deepcopy(fixtures)
        boundary["customer"]["body"] = fixtures["customer"]["body"].ljust(BODY_LIMIT, b" ")
        oversized = deepcopy(boundary)
        oversized["customer"]["body"] += b" "  # 仍為有效 JSON；截斷後也能解析，必須明確拒絕超額。
        error = {"status": 502, "headers": {"Content-Type": "text/plain; charset=utf-8"}, "body": "upstream failed\n"}
        wrong = deepcopy(case["expect"]["response"])
        wrong["body"]["activePolicies"] = ["P002"]

        results = []
        with go_server(good, work, env, "baseline") as address:
            for name, inputs, count, concurrency, expected, bounds in (
                ("warmup", fixtures, 4, 1, None, None),
                ("baseline-serial", fixtures, 20, 1, None, None),
                ("baseline-concurrent", fixtures, 48, 4, None, None),
                ("timeout", slow, 4, 4, error, (2700, SLOW_MS - 1)),
                ("recovery-after-timeout", fixtures, 8, 2, None, None),
                ("body-at-limit", boundary, 2, 1, None, None),
                ("body-over-limit", oversized, 2, 1, error, None),
                ("recovery-after-limit", fixtures, 8, 2, None, None),
            ):
                results.append(phase(name, address, servers, inputs, case, count, concurrency, expected, bounds))
        with go_server(bad, work, env, "regression") as address:
            results.append(phase("regression", address, servers, fixtures, case, 4, 2, wrong))
            rollback_started = time.perf_counter()
        b2.require(sha256(good) == previous_digest, "前版執行檔摘要不一致")
        with go_server(good, work, env, "rollback") as address:
            results.append(phase("rollback", address, servers, fixtures, case, 8, 2))
            emit("rollback", {"previous_binary_sha256": previous_digest, "restored_binary_sha256": sha256(good),
                              "wall_ms_to_end_of_probe": round((time.perf_counter() - rollback_started) * 1000, 2)})
    emit("summary", {"phases": len(results), "passed": sum(results), "result": "PASS" if all(results) else "FAIL",
                     "scope": "固定 Go HTTP 基準，發行驗收須另核對其餘目標與能力"})
    return 0 if all(results) else 1


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--runtime-probes", action="store_true", help="單獨補測核心執行器的快取失聯與呼叫額度")
    args = parser.parse_args()
    signal.signal(signal.SIGTERM, b2.terminate)
    dist = HERE / "dist"
    dist.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="b7-", dir=dist) as directory:
        sys.exit((runtime_probes if args.runtime_probes else run)(Path(directory)))
