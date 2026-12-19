#!/usr/bin/env python3
"""Run the legacy B01 smoke and two real Boxer instances on a pinned revision."""

import argparse
from contextlib import closing
import hashlib
import http.client
import io
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import zipfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.dont_write_bytecode = True
sys.path.insert(0, str(ROOT / "lab/b1/qa"))
from deploy import Lab, KONG_IMAGE, POSTGRES_IMAGE, ZERO, log, require, wait


class ReleaseLab(Lab):
    def __init__(self, source):
        super().__init__(argparse.Namespace(kong_image=KONG_IMAGE, postgres_image=POSTGRES_IMAGE))
        self.run = self.run.replace("boxer-b1-qa-", "boxer-release-", 1)
        self.plugin = source / "kong/plugins/boxer"

    def start(self, name, image, *options, **kwargs):
        if name in ("migration", "gateway"):
            options = ["KONG_PLUGINS=bundled,boxer" if option == "KONG_PLUGINS=bundled" else option
                       for option in options]
            options += ["-v", f"{self.plugin}:/usr/local/share/lua/5.1/kong/plugins/boxer:ro",
                        "-e", "KONG_LOG_LEVEL=notice"]
        return super().start(name, image, *options, **kwargs)

    def api(self, path, data=None, *, status=200, method=None):
        actual, body, _ = self.call("gateway", 8001, path, data, method=method)
        require(actual == status, f"Admin {path}: expected {status}, got {actual}: {body}")
        return body


def plan_config(name, revision):
    body = {"fixture": name}
    if revision > 1:
        body["revision"] = revision
    plan = json.dumps({"planVersion": 1, "flowId": f"b1-{name}", "revision": revision, "steps": [],
                       "response": {"status": 200, "body": body}}, separators=(",", ":"))
    return {"plan": plan, "plan_hash": hashlib.sha256(plan.encode()).hexdigest()}


def readback(lab, scope, instance):
    saved = lab.api(f"{scope}/plugins/{instance['plugin']}")
    expected = instance["config"]
    require(saved["id"] == instance["plugin"] and saved["name"] == "boxer" and saved["enabled"]
            and saved["route"]["id"] == instance["route"]
            and all(saved["config"].get(key) == value for key, value in expected.items()),
            f"instance readback mismatch: {saved}")
    return saved["config"]


def probe(lab, scope, instance):
    saved = readback(lab, scope, instance)
    config = instance["config"]
    expected_body = json.loads(config["plan"])["response"]["body"]
    last = {}

    def ready():
        with closing(http.client.HTTPConnection("127.0.0.1", lab.ports["gateway", 8000], timeout=5)) as conn:
            conn.request("GET", instance["path"])
            response = conn.getresponse()
            raw = response.read()
            try:
                body = json.loads(raw)
            except (ValueError, UnicodeDecodeError):
                body = raw.decode("utf-8", errors="replace")
            last.update(http=response.status, body=body, digest=response.getheader("X-Boxer-Plan-Hash"),
                        content_type=response.getheader("Content-Type", ""))
        return (last["http"] == 200 and last["body"] == expected_body and last["digest"] == config["plan_hash"]
                and last["content_type"].split(";")[0] == "application/json")

    try:
        wait(ready, instance["path"], timeout=20)
    finally:
        log("instance_probe", **instance, expected=expected_body, actual=last)
    return saved


def exercise(lab, scope):
    schema = lab.api("/schemas/plugins/boxer")
    fields = next(field["config"]["fields"] for field in schema["fields"] if "config" in field)
    types = {name: field["type"] for entry in fields for name, field in entry.items()}
    require(types.get("plan") == types.get("plan_hash") == "string", "missing v1 schema fields")
    log("boxer_schema", http=200, fields=types)

    def create(path, data):
        return lab.api(scope + path, data, status=201)

    service = create("/services", {"name": "original-upstream", "url": "http://original-upstream:8082", "retries": 0})
    create(f"/services/{service['id']}/routes", {"name": "original-upstream", "paths": ["/b1/original"],
                                                 "strip_path": False})
    instances = []
    for name in ("a", "b"):
        path = f"/b1/{name}"
        route = create("/routes", {"name": f"b1-{name}", "paths": [path]})
        config = plan_config(name, 1)
        plugin = create(f"/routes/{route['id']}/plugins", {"name": "boxer", "config": config})
        instances.append({"route": route["id"], "plugin": plugin["id"], "path": path, "config": config})
    a, b = instances
    require(a["route"] != b["route"] and a["plugin"] != b["plugin"], "duplicate instance")
    log("instances", workspace=scope.strip("/") or "default", instances=instances)

    require(lab.counts() == ZERO, "nonzero initial counters")
    probe(lab, scope, a)
    before_b = probe(lab, scope, b)
    endpoint = f"{scope}/plugins/{a['plugin']}"
    rejected = lab.api(endpoint, {"config": {**a["config"], "plan_hash": "0" * 64}}, method="PATCH", status=400)
    require("hash" in json.dumps(rejected).lower(), f"unexpected rejection: {rejected}")
    readback(lab, scope, a)
    log("rejected_digest", http=400, response=rejected)

    a["config"] = plan_config("a", 2)
    lab.api(endpoint, {"config": a["config"]}, method="PATCH")
    probe(lab, scope, a)
    require(probe(lab, scope, b) == before_b, "instance B configuration changed")
    counts = lab.counts()
    require(counts == ZERO, f"unexpected upstream calls: {counts}")
    log("instance_isolation", counts=counts, changed=a["plugin"], unchanged=b["plugin"])

    status, body, _ = lab.call("gateway", 8000, "/b1/original")
    counts = lab.counts()
    expected = {"upstream": True, "customerId": "C001", "method": "GET", "uri": "/b1/original",
                "body": "", "marker": ""}
    log("original", http=status, response=body, counts=counts)
    require(status == 200 and body == expected and counts == {**ZERO, "original": 1}, "original proxy mismatch")

    logs = subprocess.run([*lab.cli, "logs", lab.containers["gateway"]], env=lab.env,
                          capture_output=True, text=True, check=True)
    for line in (logs.stdout + logs.stderr).splitlines():
        if "boxer_applied" in line:
            log("runtime_evidence", line=line)


def run_instances(source):
    lab = ReleaseLab(source)
    with lab.environment():
        try:
            lab.boot()
            exercise(lab, lab.availability())
        except Exception:
            for name in ("migration", "gateway"):
                if name in lab.containers:
                    subprocess.run([*lab.cli, "logs", "--tail", "30", lab.containers[name]], env=lab.env, check=False)
            raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--ref", default="feature/composition", help="Git revision of the Gateway plugin and old smoke")
    args = parser.parse_args()

    def terminate(*_):
        raise SystemExit(143)

    signal.signal(signal.SIGTERM, terminate)
    revision = subprocess.check_output(["git", "rev-parse", "--verify", "--end-of-options", f"{args.ref}^{{commit}}"],
                                       cwd=ROOT, text=True).strip()
    log("source", ref=args.ref, revision=revision)
    archive = subprocess.check_output(["git", "archive", "--format=zip", revision, "kong", "contracts/fixtures/b01.json"],
                                       cwd=ROOT)
    with tempfile.TemporaryDirectory(prefix=".source-", dir=HERE) as directory:
        source = Path(directory)
        with zipfile.ZipFile(io.BytesIO(archive)) as snapshot:
            snapshot.extractall(source)
        legacy = subprocess.run(["sh", str(source / "kong/tests/smoke.sh")], cwd=source,
                                env={**os.environ, "B01_ONLY": "1"}).returncode
        log("legacy_b01", exit_code=legacy)
        try:
            run_instances(source)
        except Exception as error:
            log("instances_failed", error=str(error))
            return 1
    log("summary", revision=revision, legacy_b01="PASS" if legacy == 0 else "FAIL", instances="PASS")
    return int(legacy != 0)


if __name__ == "__main__":
    sys.exit(main())
