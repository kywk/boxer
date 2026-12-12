#!/usr/bin/env python3
"""Exercise a managed flow against two real Traditional nodes, without production credentials."""
import argparse
import http.client
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import uuid

import smoke as lab

HOST = "api.example.test"
PATH = "/customers/{id}/overview"
TRIGGER = {"method": "GET", "host": HOST, "path": PATH}
OUTPUT = {"customer": {"id": "C001", "name": "測試客戶"}, "policies": [{"id": "P01"}]}
GATEWAY = "http://a:8000"
SERVER = Path(__file__).resolve().parents[1] / "server"


def call(port, path, data=None, *, method=None, headers=None, allowed=(200, 201, 202)):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    try:
        conn.request(method or ("POST" if data is not None else "GET"), path,
                     json.dumps(data).encode() if data is not None else None,
                     {"Content-Type": "application/json", **(headers or {})})
        res = conn.getresponse()
        raw = res.read()
        lab.require(res.status in allowed, (path, res.status, raw[:300]))
        return (json.loads(raw) if raw else None), res.headers
    finally:
        conn.close()


def check_proxy(expected):
    for node in "ab":
        before = lab.count()
        result, headers = call(lab.ports[node, 8000], PATH.replace("{id}", "C001"),
                               headers={"Host": HOST})
        lab.require(result == expected and headers.get("X-Boxer-Test") == "overview",
                    (node, result, headers.get("X-Boxer-Test")))
        lab.require(lab.count() - before == 2, "unexpected backend count")
        lab.log(node, "verified response", headers.get("X-Boxer-Plan-Hash"))


def exercise(port):
    workspaces, _ = call(port, "/api/v1/workspaces")
    base = "/api/v1/workspaces/" + workspaces[0]["id"]
    created, _ = call(port, base + "/flows", {"name": "Overview", "trigger": TRIGGER})
    flow = base + "/flows/" + created["flowId"]

    def save(body):
        draft, headers = call(port, flow + "/draft")
        draft.update(name="Overview", trigger=TRIGGER,
                     steps=[{"id": name, "operationRef": name} for name in ("customer", "policies")],
                     response={"status": 200, "headers": {"X-Boxer-Test": "overview"}, "body": body})
        args = dict(method="PUT", headers={"If-Match": headers["ETag"]})
        saved, _ = call(port, flow + "/draft", draft, **args)
        call(port, flow + "/draft", draft, allowed=(412,), **args)
        return saved["draftVersion"]

    def publish(source, active=None):
        preview, _ = call(port, flow + "/validate", {**source, "target": "kong"})
        payload = {**source, "expectedActiveRevision": active, "planHash": preview["planHash"]}
        key = {"Idempotency-Key": str(uuid.uuid4())}
        result, _ = call(port, flow + "/deployments", payload, headers=key)
        again, _ = call(port, flow + "/deployments", payload, headers=key)
        job = result["deploymentId"]
        lab.require(job == again["deploymentId"], "duplicate deployment")

        retries = 0

        def verified():
            nonlocal retries
            state, _ = call(port, base + "/deployments/" + job)
            if state["status"] in ("PARTIAL", "UNKNOWN") and retries < 2:
                retries += 1
                lab.log(state["status"], "reconcile existing deployment", job)
                call(port, base + "/deployments/" + job + "/reconcile", {})
                return False
            lab.require(state["status"] not in ("FAILED", "PARTIAL", "UNKNOWN"), state)
            return state["status"] == "ACTIVE"

        lab.wait(verified, "deployment " + job, timeout=45)
        lab.log("ACTIVE", job, result["revision"])
        return result["revision"]

    mapping = {"customer": "$customer", "policies": "$policies.items"}
    first = publish({"draftVersion": save(mapping)})
    check_proxy(OUTPUT)
    version = save({**mapping, "changed": "$customer"})
    check_proxy(OUTPUT)
    second = publish({"draftVersion": version}, first)
    check_proxy({**OUTPUT, "changed": OUTPUT["customer"]})
    third = publish({"sourceRevision": first}, second)
    lab.require(third > second > first, "rollback must preserve history")
    check_proxy(OUTPUT)


def run(binary, hold, programs=False, certs=None, benchmark=False):
    lab.boot(True, GATEWAY, hybrid_certs=certs)
    admin = "cp" if certs else "a"
    # Route approved calls through Kong itself. The host-specific overview route
    # never shares this prefix because the upstream route is bound to a separate host.
    lab.api("/services", {"name": "customers", "url": "http://mock:8080"}, node=admin)
    lab.api("/services/customers/routes", {"name": "operations", "strip_path": False,
            "methods": ["GET"], "hosts": ["a"], "paths": ["~/customers/(C001|slow)(/policies)?$"]}, node=admin)
    lab.start("store", lab.PG, "-e", "POSTGRES_USER=boxer", "-e", "POSTGRES_PASSWORD",
              "-p", "127.0.0.1::5432")
    lab.wait(lambda: subprocess.call(["docker", "exec", lab.containers["store"], "pg_isready",
                                    "-q", "-U", "boxer", "-h", "127.0.0.1"]) == 0, "store")
    db_port = lab.ports["store", 5432]
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1] if not hold else int(os.environ.get("BOXER_LAB_PORT", "8081"))
    env = {k: v for k, v in os.environ.items() if not k.startswith(("BOXER_", "KONG_", "PG"))}
    env.update(BOXER_DEV="1", BOXER_ADDR=f"127.0.0.1:{port}", BOXER_GATEWAY_URL=GATEWAY,
               BOXER_DATABASE_URL=f"postgres://boxer:{os.environ['POSTGRES_PASSWORD']}@127.0.0.1:{db_port}/boxer?sslmode=disable",
               BOXER_KONG_ADMIN=f"http://127.0.0.1:{lab.ports[admin, 8001]}",
               BOXER_KONG_PROBES=",".join(f"http://127.0.0.1:{lab.ports[n, 8000]}" for n in "ab"))
    if os.getenv("BOXER_LAB_WEB"):
        env["BOXER_WEB_ROOT"] = str(Path(os.environ["BOXER_LAB_WEB"]).resolve(strict=True))
    proc = subprocess.Popen([binary], env=env)
    try:
        def ready():
            lab.require(proc.poll() is None, "management server exited")
            return call(port, "/api/v1/workspaces")[0]
        lab.wait(ready, "management server")
        exercise(port)
        if programs:
            import conformance
            conformance.exercise(port, admin)
        if benchmark:
            from benchmark import measure
            measure(admin)
        if hold:
            input("Managed lab ready. Press Enter to stop. ")
    finally:
        if proc.poll() is None:
            proc.terminate()
            proc.wait(timeout=10)
    if certs:
        lab.docker("stop", "-t", "3", lab.containers["cp"])
    check_proxy(OUTPUT)
    lab.log("B01 and P01 passed including Boxer shutdown")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--hold", action="store_true")
    parser.add_argument("--programs", action="store_true")
    parser.add_argument("--hybrid", action="store_true")
    parser.add_argument("--benchmark", action="store_true")
    args = parser.parse_args()
    from hybrid import certificate
    with tempfile.TemporaryDirectory() as td, lab.environment():
        binary = os.getenv("BOXER_LAB_BINARY")
        if not binary:
            binary = str(Path(td) / "boxer")
            subprocess.run(["go", "build", "-o", binary, "."], cwd=SERVER, check=True)
        run(binary, args.hold, args.programs, certificate(td) if args.hybrid else None, args.benchmark)
