#!/usr/bin/env python3
"""Boxer Traditional lab. Requires only Python 3 and local Docker images."""
import argparse
from contextlib import contextmanager
import hashlib
import http.client
import json
import os
from pathlib import Path
import secrets
import signal
import subprocess
import time
import uuid

HERE = Path(__file__).resolve().parent
PLUGIN = HERE.parent / "kong/plugins/boxer"
KONG = "kong/kong-gateway:3.10.0.0"
PG = os.environ.get("BOXER_LAB_PG", "postgres:16-alpine")
PLAN = '{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}'
RUN = "boxer-" + uuid.uuid4().hex[:12]
containers = {}
ports = {}


def log(*args):
    print(time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()), *args, flush=True)


def docker(*args):
    return subprocess.check_output(["docker", *args], text=True).strip()


def start(name, image, *options, command=()):
    cid = docker("create", "--pull=never", "--network", RUN, "--network-alias", name,
                 "--name", RUN + "-" + name, *options, image, *command)
    containers[name] = cid
    restart(name)


def restart(name):
    cid = containers[name]
    docker("start", cid)
    mapping = json.loads(docker("inspect", "-f", "{{json .NetworkSettings.Ports}}", cid))
    for key, bindings in (mapping or {}).items():
        if bindings:
            ports[name, int(key.split("/")[0])] = int(bindings[0]["HostPort"])
    log(name, cid[:12], {p: v for (n, p), v in ports.items() if n == name})


def wait(check, label, timeout=60):
    deadline = time.monotonic() + timeout
    while True:
        try:
            if check():
                return
        except (OSError, http.client.HTTPException):
            pass
        if time.monotonic() >= deadline:
            raise RuntimeError("timeout: " + label)
        time.sleep(.5)


def request(path, data=None, node="a", port=8001, method=None):
    conn = http.client.HTTPConnection("127.0.0.1", ports[node, port], timeout=3)
    try:
        conn.request(method or ("POST" if data is not None else "GET"), path,
                     json.dumps(data) if data is not None else None,
                     {"Content-Type": "application/json"})
        response = conn.getresponse()
        body = response.read()
        try:
            return response.status, json.loads(body)
        except ValueError:
            return response.status, body[:100]
    finally:
        conn.close()


def api(path, data=None, **kwargs):
    status, body = request(path, data, **kwargs)
    if status // 100 != 2:
        raise RuntimeError((path, status, str(body)[:300]))
    return body


def boot(boxer, gateway_url=None, *, hybrid_certs=None):
    def publish(p):
        return ("-p", f"127.0.0.1::{p}")

    os.environ["POSTGRES_PASSWORD"] = os.environ["KONG_PG_PASSWORD"] = secrets.token_hex(24)
    start("db", PG, "-e", "POSTGRES_USER=kong", "-e", "POSTGRES_PASSWORD")
    start("mock", KONG, *publish(8080), "--entrypoint", "/usr/local/openresty/nginx/sbin/nginx",
          "-v", f"{HERE}/mock.conf:/tmp/mock.conf:ro",
          command=("-p", "/tmp/", "-c", "/tmp/mock.conf", "-g", "daemon off;"))
    wait(lambda: subprocess.call(["docker", "exec", containers["db"], "pg_isready",
                                  "-q", "-U", "kong", "-h", "127.0.0.1"]) == 0, "postgres")
    opts = ["-e", "KONG_ANONYMOUS_REPORTS=off", "-e", "KONG_NGINX_WORKER_PROCESSES=1"]
    database = ["-e", "KONG_PG_HOST=db", "-e", "KONG_PG_PASSWORD"]
    if gateway_url:
        opts += ["-e", "BOXER_GATEWAY_URL=" + gateway_url, "-e", "KONG_NGINX_MAIN_ENV=BOXER_GATEWAY_URL"]
    if os.getenv("KONG_LICENSE_DATA"):
        opts += ["-e", "KONG_LICENSE_DATA"]
    if boxer:
        opts += ["-v", f"{PLUGIN}:/usr/local/share/lua/5.1/kong/plugins/boxer:ro",
                 "-e", "KONG_PLUGINS=bundled,boxer"]
    start("migration", KONG, *opts, *database, command=("kong", "migrations", "bootstrap"))
    if docker("wait", containers["migration"]) != "0":
        raise RuntimeError("bootstrap failed")
    if hybrid_certs:
        opts.extend(["-v", f"{hybrid_certs}:/tmp/cluster:ro", "-e", "KONG_CLUSTER_MTLS=shared",
                     "-e", "KONG_CLUSTER_CERT=/tmp/cluster/cluster.crt",
                     "-e", "KONG_CLUSTER_CERT_KEY=/tmp/cluster/cluster.key"])
        start("cp", KONG, *opts, *database, *publish(8001), "-e", "KONG_ROLE=control_plane",
              "-e", "KONG_ADMIN_LISTEN=0.0.0.0:8001", "-e", "KONG_CLUSTER_LISTEN=0.0.0.0:8005")
        wait(lambda: request("/", node="cp")[0] == 200, "control plane", 30)
        for node in "ab":
            start(node, KONG, *opts, *publish(8000), "-e", "KONG_ROLE=data_plane",
                  "-e", "KONG_DATABASE=off", "-e", "KONG_CLUSTER_CONTROL_PLANE=cp:8005",
                  "-e", "KONG_CLUSTER_TELEMETRY_ENDPOINT=cp:8006")
        return
    for node in "ab":
        start(node, KONG, *opts, *database, *publish(8000), *publish(8001), *publish(8002),
              "-e", "KONG_ADMIN_LISTEN=0.0.0.0:8001", "-e", "KONG_ADMIN_GUI_LISTEN=0.0.0.0:8002")
    for node in "ab":
        wait(lambda: request("/", node=node)[0] == 200, node)
        root = api("/", node=node)
        cfg = root["configuration"]
        log(node, root["version"], root.get("node_id"), cfg.get("role"), cfg.get("router_flavor"),
            cfg.get("enforce_rbac"), cfg.get("admin_gui_auth"), root["plugins"]["enabled_in_cluster"])
    require(count() == 0, "mock not empty")
    require(api("/")["node_id"] != api("/", node="b")["node_id"], "duplicate node")
    log("roles", [r["name"] for r in api("/rbac/roles")["data"]])
    for path in ["/workspaces", "/licenses", "/vaults", "/schemas/plugins/boxer"]:
        status, body = request(path)
        log(path, status, len(body.get("data", [])) if status == 200 else str(body)[:130])
    log("manager", request("/", port=8002)[0])
    if boxer:
        for node in "ab":
            schema = api("/schemas/plugins/boxer", node=node)
            fields = next(f["config"]["fields"] for f in schema["fields"] if "config" in f)
            log(node, "schema", [(k, v.get("type"), v.get("referenceable", False))
                                 for f in fields for k, v in f.items()])


def require(condition, detail):
    if not condition:
        raise RuntimeError(detail)


def workspaces():
    status, body = request("/workspaces", {"name": "lab-a"})
    if status == 403 and "license" in body.get("message", "").lower():
        log("SKIP workspace isolation", status, body, "using default with distinct paths")
        return "", ""
    require(status == 201, (status, body))
    api("/workspaces", {"name": "lab-b"})
    return "/lab-a", "/lab-b"


def config(plan, boxer):
    if boxer:
        return {"plan": plan, "plan_hash": hashlib.sha256(plan.encode()).hexdigest()}
    return {"status_code": 200, "content_type": "application/json",
            "body": json.dumps(json.loads(plan)["response"]["body"])}


def observe(node, path, expected):
    def matches():
        nonlocal last
        last = request(path, node=node, port=8000)
        return last == (200, expected)

    last = None
    try:
        wait(matches, node + path, 20)
    finally:
        log(node, path, "expected", expected, "actual", last)


def count():
    return api("/count", node="mock", port=8080)


def exercise(boxer):
    a, b = workspaces()
    name = "boxer" if boxer else "request-termination"
    # Keep the dedicated response route service-less even during propagation.
    route = api(a + "/routes", {"name": "hello", "paths": ["/hello"]})
    api(b + "/services", {"name": "counter", "url": "http://mock:8080"})
    control = api(b + "/services/counter/routes",
                  {"name": "hello" if b else "control", "paths": ["/control"]})
    if a:
        for scope, foreign in [(a, control), (b, route)]:
            status, _ = request(scope + "/routes/" + foreign["id"])
            require(status == 404, ("foreign route", scope, status))
        log("workspace route isolation OK")
    plugin = api(a + "/routes/hello/plugins", {"name": name, "config": config(PLAN, boxer)})
    endpoint = a + "/plugins/" + plugin["id"]
    log(name, "route", route["id"], "plugin", plugin["id"], "control", control["id"])

    def verify(plan, nodes):
        saved = api(endpoint)
        expected = config(plan, boxer)
        require(saved["enabled"] and saved["route"]["id"] == route["id"]
                and saved["name"] == name and saved["id"] == plugin["id"]
                and all(saved["config"].get(k) == v for k, v in expected.items()), "CP mismatch")
        log("CP readback OK", len(plan.encode()), "fixture bytes", expected.get("plan_hash"))
        before = count()
        for node in nodes:
            observe(node, "/hello", json.loads(plan)["response"]["body"])
        require(count() == before, "unexpected upstream call")
        for node in nodes:
            observe(node, "/control", {"upstream": True})
        log("upstream delta", count() - before)
        require(count() - before == len(nodes), "control count mismatch")

    verify(PLAN, "ab")
    docker("stop", "-t", "3", containers["b"])
    log("b stopped, UNKNOWN")
    v2 = PLAN.replace('"revision":1', '"revision":2').replace('"ok":true', '"ok":true,"revision":2')
    api(endpoint, {"config": config(v2, boxer)}, method="PATCH")
    verify(v2, "a")
    restart("b")
    wait(lambda: request("/", node="b")[0] == 200, "restarted b")
    log("rejoined b", api("/", node="b").get("node_id"))
    verify(v2, "ab")
    log("response probes OK, runtime digest UNKNOWN")
    return bool(a)


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--hold", action="store_true")
    parser.add_argument("--env-only", action="store_true")
    args = parser.parse_args()
    boxer = not args.env_only
    if boxer and not all((PLUGIN / f).is_file() for f in ("handler.lua", "schema.lua")):
        parser.error("boxer missing, use --env-only for a baseline")
    log(RUN, "boxer" if boxer else "baseline", "license supplied", bool(os.getenv("KONG_LICENSE_DATA")))
    with environment():
        boot(boxer)
        isolated = exercise(boxer)
        if args.hold:
            input("Enter to clean up ")
        if not isolated and boxer:
            raise SystemExit("INCOMPLETE: Enterprise workspace isolation unavailable")


@contextmanager
def environment():
    def terminate(*_):
        raise SystemExit(143)

    signal.signal(signal.SIGTERM, terminate)
    network = docker("network", "create", RUN)
    try:
        yield
    finally:
        signal.signal(signal.SIGTERM, signal.SIG_IGN)
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        failed = []
        for cid in reversed(list(containers.values())):
            if subprocess.call(["docker", "rm", "-fv", cid], stdout=subprocess.DEVNULL):
                failed.append(cid)
        docker("network", "rm", network)
        require(not failed, ("cleanup failed", failed))
        log(RUN, "cleaned")


if __name__ == "__main__":
    main()
