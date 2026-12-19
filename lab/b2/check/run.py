#!/usr/bin/env python3
"""B2-03 隔離整合驗證。需 Python 3、Ruby（YAML）、Go、已建置的 boxer CLI、
本機 Docker 與已下載的 kong/kong-gateway:3.10.0.0。

用法：python3 lab/b2/check/run.py /path/to/boxer
產物與容器均為本次執行專用，結果輸出至終端。
"""

import argparse
from collections import Counter
from contextlib import contextmanager
from copy import deepcopy
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import shlex
import shutil
import signal
import subprocess
import sys
import tempfile
import threading
import time


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
EXAMPLES = ROOT / "docs/composition/examples"
IMAGE = "kong/kong-gateway:3.10.0.0"
PORTS = {"customer": 9101, "policies": 9102}
CASE_NAME = "active-only"


def log(message):
    print(message, flush=True)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def command(args, cwd, env=None, timeout=120):
    args = [str(arg) for arg in args]
    log("+ " + shlex.join(args))
    subprocess.run(args, cwd=cwd, env=env, check=True, timeout=timeout)


def load_yaml(path):
    # 沿用 program-contract.md 的 Ruby YAML 解析，免安裝 Python 套件。
    raw = subprocess.check_output(
        ["ruby", "-ryaml", "-rjson", "-e",
         "puts JSON.generate(YAML.safe_load(File.read(ARGV.fetch(0))))", str(path)],
        text=True, timeout=15,
    )
    return json.loads(raw)


def json_text(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":"))


def load_examples(work):
    for name in ("composition.yaml", "environment.yaml", "tests.yaml"):
        shutil.copyfile(EXAMPLES / name, work / name)
    flow = load_yaml(work / "composition.yaml")
    environment = load_yaml(work / "environment.yaml")
    suite = load_yaml(work / "tests.yaml")
    case = next(case for case in suite["spec"]["cases"] if case["name"] == CASE_NAME)
    require(case["request"] == {"method": "GET", "path": "/customers/C001/overview"},
            "active-only 必須為 C001 GET 案例")
    nodes = {node["id"]: node for node in flow["spec"]["nodes"] if node["type"] == "call"}
    require(set(nodes) == set(PORTS) == set(case["expect"]["calls"]),
            "B2 範例的 Call 節點與斷言不一致")
    fixtures = {}
    for node, definition in nodes.items():
        expected = case["expect"]["calls"][node]
        replies = case["mocks"][node]
        require(expected["count"] == len(replies) == 1, "B2 每個服務須恰有一筆 Mock")
        reply = replies[0]
        fixtures[node] = {
            "node": node,
            "service": definition["service"],
            "method": expected["method"],
            "path": expected["path"],
            "status": reply["status"],
            "delayMs": reply.get("delayMs", 0),
            "headers": reply.get("headers", {}),
            "body": json_text(reply["body"]),
        }
    return environment, case, fixtures


def bind_environment(environment, bindings, path):
    local = deepcopy(environment)
    require(set(local["spec"]["services"]) == set(bindings), "B2 服務綁定不一致")
    for service, url in bindings.items():
        local["spec"]["services"][service]["url"] = url
    # JSON 是 YAML 的子集。保留環境名稱與外掛選擇，只替換 URL。
    path.write_text(json.dumps(local, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


class Receipts:
    def __init__(self):
        self.lock = threading.Lock()
        self.calls = []
        self.seen = set()
        self.overlap = threading.Event()
        self.first = None

    def receive(self, fixture, method, path):
        node = fixture["node"]
        valid = method == fixture["method"] and path == fixture["path"]
        with self.lock:
            self.calls.append({"node": node, "method": method, "path": path})
            if valid:
                self.seen.add(node)
                if self.seen == set(PORTS):
                    self.overlap.set()
        return valid

    def finish(self, node):
        with self.lock:
            if self.first is None:
                self.first = node

    def report(self):
        with self.lock:
            return {"total": len(self.calls), "calls": list(self.calls),
                    "overlap": self.overlap.is_set(), "first": self.first}


class MockHandler(BaseHTTPRequestHandler):
    def respond(self):
        fixture = self.server.fixture
        receipts = self.server.receipts
        if not receipts.receive(fixture, self.command, self.path):
            self.send_error(404)
            return
        # 兩個請求都收到後才開始回應延遲，直接驗證平行派送。
        if not receipts.overlap.wait(2):
            self.send_error(503, "B2 parallel calls did not overlap")
            return
        time.sleep(fixture["delayMs"] / 1000)
        body = fixture["body"].encode("utf-8")
        self.send_response(fixture["status"])
        self.send_header("Content-Type", fixture["headers"].get("Content-Type", "application/json"))
        for name, value in fixture["headers"].items():
            if name.lower() != "content-type":
                self.send_header(name, value)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        receipts.finish(fixture["node"])
        if self.command != "HEAD":
            self.wfile.write(body)

    do_GET = do_HEAD = do_POST = do_PUT = do_PATCH = do_DELETE = do_OPTIONS = respond
    do_TRACE = do_CONNECT = respond

    def log_message(self, fmt, *args):
        log("mock " + self.server.fixture["node"] + " " + (fmt % args))


@contextmanager
def host_mocks(fixtures):
    servers = []
    receipts = Receipts()
    try:
        for fixture in fixtures.values():
            server = ThreadingHTTPServer(("127.0.0.1", 0), MockHandler)
            server.fixture = fixture
            server.receipts = receipts
            thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.1},
                                      daemon=True)
            servers.append((server, thread))
            thread.start()
        yield [server for server, _ in servers]
    finally:
        for server, thread in servers:
            if thread.is_alive():
                server.shutdown()
                thread.join()
            server.server_close()


@contextmanager
def go_server(module):
    args = [str(module / "customer-server"), "-addr", "127.0.0.1:0"]
    stdout = module / "server.stdout"
    stderr = module / "server.stderr"
    log("+ " + shlex.join(args))
    with stdout.open("w") as out, stderr.open("w") as err:
        process = subprocess.Popen(args, cwd=module, stdout=out, stderr=err)
        try:
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline:
                require(process.poll() is None, "Go server 啟動失敗")
                first, newline, _ = stdout.read_text(encoding="utf-8").partition("\n")
                if newline:
                    match = re.search(r"\b127\.0\.0\.1:(\d+)\b", first)
                    require(match and 0 < int(match[1]) <= 65535,
                            "Go server 第一行未提供實際 loopback 位址：" + first)
                    yield int(match[1])
                    return
                time.sleep(0.05)
            raise RuntimeError("Go server 啟動逾時")
        finally:
            if process.poll() is None:
                process.terminate()
                try:
                    process.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
            for path in (stdout, stderr):
                output = path.read_text(encoding="utf-8", errors="replace").strip()
                if output:
                    log(path.name + "\n" + output)


def request(port, case):
    conn = HTTPConnection("127.0.0.1", port, timeout=15)
    try:
        conn.request(case["request"]["method"], case["request"]["path"])
        response = conn.getresponse()
        return {"status": response.status, "headers": dict(response.getheaders()),
                "body": response.read().decode("utf-8", errors="replace")}
    finally:
        conn.close()


def run_go(boxer, work, environment, case, fixtures):
    with host_mocks(fixtures) as servers:
        bindings = {server.fixture["service"]: f"http://127.0.0.1:{server.server_port}"
                    for server in servers}
        bind_environment(environment, bindings, work / "go-env.yaml")
        command([boxer, "generate", "go", "composition.yaml", "--env", "go-env.yaml",
                 "--module", "example.org/customer-api", "--out", "dist/customer-api"], work)
        module = work / "dist/customer-api"
        env = dict(os.environ, GOWORK="off")
        command(["go", "test", "./..."], module, env, timeout=300)
        command(["go", "build", "-o", "customer-server", "./cmd/server"], module, env, timeout=300)

        # 建置階段與單次實機請求各自計次。
        receipts = Receipts()
        for server in servers:
            server.receipts = receipts
        with go_server(module) as port:
            response = request(port, case)
            report = receipts.report()
        return {"response": response, "receipts": report}


def run_kong(boxer, work, environment, case, fixtures):
    bindings = {fixtures[node]["service"]: f"http://127.0.0.1:{port}"
                for node, port in PORTS.items()}
    bind_environment(environment, bindings, work / "kong-env.yaml")
    command([boxer, "generate", "kong", "composition.yaml", "--env", "kong-env.yaml",
             "--out", "dist/kong"], work)
    kong_yaml = work / "dist/kong/kong.yaml"
    declarative = load_yaml(kong_yaml)
    # aggregate 產物的專屬 Route 應無原上游；直接載入生成設定。
    routes = declarative.get("routes", [])
    require(len(routes) == 1 and not routes[0].get("service"), "B2 預期獨立的 aggregate Route")
    plugins = [p for p in routes[0]["plugins"] if p["name"] == "boxer"]
    require(len(plugins) == 1 and plugins[0]["config"]["services"] == bindings,
            "生成的 Kong services 與核准的 loopback URL 不一致")
    log("Kong aggregate Route 與 BOXER_AGGREGATE_SERVICES 一致")

    fixture_file = work / "fixture.json"
    fixture_file.write_text(json_text({
        "request": case["request"],
        "fixtures": {str(port): fixtures[node] for node, port in PORTS.items()},
    }), encoding="utf-8")
    # CLI 可能以 0600 產出，容器的非 root Kong worker 需要可讀權限。
    for file in (kong_yaml, fixture_file):
        file.chmod(0o644)

    cidfile = work / "kong.cid"
    args = ["docker", "run", "--rm", "--pull=never", "--network", "none",
            "--cidfile", str(cidfile)]
    for source, target in (
        (ROOT / "kong/plugins", "/boxer/kong/plugins"),
        (kong_yaml, "/b2/kong.yaml"),
        (fixture_file, "/b2/fixture.json"),
        (HERE / "mock.conf", "/b2/mock.conf"),
        (HERE / "probe.lua", "/b2/probe.lua"),
    ):
        args += ["--mount", f"type=bind,source={source},target={target},readonly"]
    for name, value in {
        "KONG_DATABASE": "off",
        "KONG_DECLARATIVE_CONFIG": "/b2/kong.yaml",
        "KONG_PLUGINS": "bundled,boxer",
        "KONG_LUA_PACKAGE_PATH": "/boxer/?.lua;;",
        "KONG_NGINX_HTTP_INCLUDE": "/b2/mock.conf",
        "KONG_NGINX_MAIN_ENV": "BOXER_AGGREGATE_SERVICES",
        "BOXER_AGGREGATE_SERVICES": json_text(bindings),
        "KONG_NGINX_WORKER_PROCESSES": "1",
        "KONG_ANONYMOUS_REPORTS": "off",
        "KONG_ADMIN_LISTEN": "127.0.0.1:8001",
        "KONG_PROXY_LISTEN": "127.0.0.1:8000",
    }.items():
        args += ["-e", name + "=" + value]
    args += ["--entrypoint", "sh", IMAGE, "-ec", """
        trap 'kong stop >/dev/null 2>&1 || true' EXIT
        kong version
        kong start
        resty /b2/probe.lua || { tail -n 80 /usr/local/kong/logs/error.log >&2 || true; exit 1; }
    """]
    log("+ " + shlex.join(args))
    succeeded = False
    try:
        result = subprocess.run(args, cwd=work, text=True, stdout=subprocess.PIPE,
                                stderr=subprocess.STDOUT, timeout=120)
        log(result.stdout.rstrip())
        require(result.returncode == 0, f"Kong 容器結束碼 {result.returncode}")
        succeeded = True
        reports = [line.removeprefix("B2_RESULT ") for line in result.stdout.splitlines()
                   if line.startswith("B2_RESULT ")]
        require(len(reports) == 1, "Kong 缺少單次請求收件紀錄")
        return json.loads(reports[0])
    finally:
        # 正常結束由 --rm 回收；逾時、中斷或失敗僅清理本次 CID。
        if not succeeded and cidfile.is_file():
            cid = cidfile.read_text().strip()
            if re.fullmatch(r"[0-9a-f]{64}", cid):
                cleanup = subprocess.run(["docker", "rm", "-f", cid], text=True,
                                         stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                         timeout=15)
                if cleanup.returncode and "No such container" not in cleanup.stdout:
                    log("本次容器清理未完成 " + cid + " " + cleanup.stdout.strip())


def verify(target, actual, case):
    log(target + " 實機結果 " + json_text(actual))
    response = actual["response"]
    expected = case["expect"]
    headers = {name.lower(): value for name, value in response["headers"].items()}
    normalized = {
        "status": response["status"],
        "headers": {name: headers.get(name.lower()) for name in expected["response"]["headers"]},
        "body": json.loads(response["body"]),
    }
    receipts = actual["receipts"]
    calls = receipts["calls"] or []
    observed = Counter((call["node"], call["method"], call["path"]) for call in calls)
    wanted = Counter({(node, call["method"], call["path"]): call["count"]
                      for node, call in expected["calls"].items()})
    counts = Counter(call["node"] for call in calls)
    origin = sum(call["node"] == "origin" or call["path"] == case["request"]["path"]
                 for call in calls)
    log(f"{target} calls customer={counts['customer']} policies={counts['policies']} "
        f"origin={origin} total={receipts['total']} "
        f"overlap={receipts['overlap']} first={receipts.get('first')}")
    require(normalized == expected["response"], f"{target} 回應與 tests.yaml 不符")
    require(observed == wanted and receipts["total"] == sum(wanted.values()) and origin == 0,
            f"{target} 實收方法、路徑或呼叫次數不符：{observed}")
    require(receipts["overlap"] and receipts.get("first") == "policies",
            f"{target} 未觀測到平行呼叫後保單先完成")
    log(f"PASS {target} {CASE_NAME}")
    return normalized, observed


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("boxer", type=Path, help="已建置的 boxer CLI 執行檔路徑")
    args = parser.parse_args()
    boxer = args.boxer.expanduser().resolve()
    if not boxer.is_file() or not os.access(boxer, os.X_OK):
        parser.error("boxer CLI 執行檔不存在或不可執行")
    dist = HERE / "dist"
    dist.mkdir(exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="b2-", dir=dist) as directory:
        work = Path(directory)
        environment, case, fixtures = load_examples(work)
        # CLI 模擬及測試使用文件原始 environment 的保留網域與 Mock。
        command([boxer, "validate", "composition.yaml", "--env", "environment.yaml",
                 "--target", "go"], work)
        command([boxer, "simulate", "composition.yaml", "--env", "environment.yaml",
                 "--suite", "tests.yaml", "--case", CASE_NAME], work)
        command([boxer, "test", "composition.yaml", "--env", "environment.yaml",
                 "--suite", "tests.yaml"], work)

        results = {}
        for target, run in (("Go", run_go), ("Kong", run_kong)):
            try:
                results[target] = verify(target, run(boxer, work, environment, case, fixtures), case)
            except Exception as error:
                log(f"FAIL {target} {type(error).__name__}: {error}")
        if len(results) != 2:
            log("B2-03 INCOMPLETE")
            return 1
        require(results["Go"] == results["Kong"], "Go 與 Kong 回應或實收呼叫不一致")
        log("PASS B2-03 Go/Kong parity")
        return 0


def terminate(signum, _frame):
    raise SystemExit(128 + signum)


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, terminate)
    try:
        sys.exit(main())
    except (OSError, RuntimeError, subprocess.SubprocessError, ValueError, KeyError) as error:
        log(f"FAIL B2 {type(error).__name__}: {error}")
        sys.exit(1)
