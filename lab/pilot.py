#!/usr/bin/env python3
"""D6 single-workspace drill on disposable Traditional nodes."""
import os
from pathlib import Path
import subprocess
import tempfile
from unittest.mock import patch
import uuid

import managed
from managed import call
import smoke as lab

BASE = "/api/v1/workspaces/demo"


def check_isolation():
    for node in "ab":
        before = lab.count()
        body, headers = call(lab.ports[node, 8000], managed.PATH.replace("{id}", "C001"),
                             headers={"Host": managed.HOST}, allowed=(404,))
        lab.require(body.get("message") == "no Route matched with those values"
                    and headers.get("Server", "").startswith("kong/")
                    and not any(h in headers for h in ("Via", "X-Kong-Upstream-Latency",
                                                       "X-Boxer-Plan-Hash", "Age"))
                    and lab.count() == before, (node, "isolation failed"))
        lab.log(node, "Kong 404, mock delta 0")


def exercise(port):
    created, _ = call(port, BASE + "/flows", {"name": "Pilot", "trigger": managed.TRIGGER})
    flow = BASE + "/flows/" + created["flowId"]
    draft, headers = call(port, flow + "/draft")
    draft.update(name="Pilot", trigger=managed.TRIGGER,
                 steps=[{"id": op, "operationRef": op} for op in ("customer", "policies")],
                 response={"status": 200, "headers": {"X-Boxer-Test": "overview"},
                           "body": {"customer": "$customer", "policies": "$policies.items"}})
    saved, _ = call(port, flow + "/draft", draft, method="PUT", headers={"If-Match": headers["ETag"]})

    def binding(active, disabled=None, drift="MATCH"):
        state, _ = call(port, flow)
        expected = "UNKNOWN" if drift != "MATCH" else ("DISABLED" if disabled else "ACTIVE")
        lab.require(state["bindingStatus"] == expected and state["controlPlaneDrift"] == drift
                    and state["activeRevision"] == active and state["disabledRevision"] == disabled, state)
        lab.log("binding", state)

    def submit(path, payload, expected, revision, digest):
        job, _ = call(port, flow + path, payload, allowed=(202,),
                      headers={"Idempotency-Key": str(uuid.uuid4())})
        url = BASE + "/deployments/" + job["deploymentId"]

        def done():
            result, _ = call(port, url)
            if result["status"] in ("QUEUED", "APPLYING", "CP_ACCEPTED", "SYNCING"):
                return False
            lab.log("deployment", result)
            # Traditional nodes may lag behind the first probe window. Reuse the
            # same deployment only after probing, never for a pre-write refusal.
            if (expected != "UNKNOWN" and result["status"] in ("PARTIAL", "UNKNOWN")
                    and result["nodes"] and result["attempt"] < 3):
                call(port, url + "/reconcile", {}, allowed=(202,))
                return False
            operation = "DISABLE" if path == "/disable" else "PUBLISH"
            lab.require(result["status"] == expected and result["operation"] == operation
                        and result["flowId"] == created["flowId"] and result["revision"] == revision
                        and result["planHash"] == digest, result)
            nodes = result["nodes"]
            if expected == "UNKNOWN":
                lab.require(nodes == [], result)
                return True
            isolated = expected == "DISABLED"
            lab.require(sorted(n["node"] for n in nodes) == [1, 2], nodes)
            for n in nodes:
                lab.require(n["observedAt"] and n["status"] == ("ISOLATED" if isolated else "MATCH")
                            and n["httpStatus"] == (404 if isolated else 200)
                            and n.get("planHash") == (None if isolated else digest), n)
            return True

        lab.wait(done, url, timeout=45)

    def publish(source, active=None, expected="ACTIVE"):
        preview, _ = call(port, flow + "/validate", {**source, "target": "kong"})
        payload = {**source, "expectedActiveRevision": active, "planHash": preview["planHash"]}
        submit("/deployments", payload, expected, preview["revision"], preview["planHash"])
        return preview["revision"], preview["planHash"]

    first, digest = publish({"draftVersion": saved["draftVersion"]})
    binding(first)
    managed.check_proxy(managed.OUTPUT)
    submit("/disable", {"expectedActiveRevision": first}, "DISABLED", first, digest)
    binding(None, first)
    check_isolation()

    restored, current = publish({"sourceRevision": first})
    lab.require(restored > first and current != digest, "restore must create a new revision")
    binding(restored)
    managed.check_proxy(managed.OUTPUT)

    # Change metadata without changing which requests reach the route.
    route, = [r for r in lab.api("/routes")["data"] if r["hosts"] == [managed.HOST]]
    path = "/routes/" + route["id"]
    plugin, = lab.api(path + "/plugins")["data"]
    lab.require(plugin["config"]["plan_hash"] == current, "unexpected plugin")
    changed = lab.api(path, {"regex_priority": 1}, method="PATCH")
    lab.require(changed["regex_priority"] == 1, "drift injection failed")
    binding(restored, drift="DRIFTED")
    publish({"sourceRevision": restored}, active=restored, expected="UNKNOWN")
    lab.require(lab.api(path) == changed and lab.api(path + "/plugins")["data"] == [plugin],
                "deployment overwrote drift")
    conflict, _ = call(port, flow + "/disable", {"expectedActiveRevision": restored},
                       headers={"Idempotency-Key": str(uuid.uuid4())}, allowed=(409,))
    lab.log("drift retained, pending operation blocks disable", conflict)


if __name__ == "__main__":
    for key in ("BOXER_LAB_WEB", "KONG_LICENSE_DATA", "GOROOT"):
        os.environ.pop(key, None)
    with tempfile.TemporaryDirectory() as td:
        binary = str(Path(td) / "boxer")
        go = Path.home() / ".local/share/mise/installs/go/1.27/bin/go"
        subprocess.run([go, "build", "-o", binary, "."], cwd=managed.SERVER, check=True)
        # Keep managed.run's lifecycle and post-shutdown proxy check, replace only B01.
        with lab.environment(), patch.object(managed, "exercise", exercise):
            managed.run(binary, hold=False)
    lab.log("D6 Traditional pilot passed")
