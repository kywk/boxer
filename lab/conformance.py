"""Publish structured flows, then replay the same fixtures in Go and the Editor."""
import json
import os
from pathlib import Path
import subprocess
import tempfile

from managed import OUTPUT, TRIGGER, call
import smoke as lab

A = {"op": "call", "step": "customer"}
B = {"op": "call", "step": "policies"}
COUNT = {"op": "set", "id": "total", "value": {"count": "$policies.items"}}
CASES = [
    ("sequence", [A, B], {"customer": "$customer", "policies": "$policies.items"}, OUTPUT),
    ("parallel", [{"op": "fork", "strategy": "all", "branches": [[A], [B]]}, COUNT],
     {"name": "$customer.name", "count": "$total"}, {"name": "測試客戶", "count": 1}),
    ("condition", [A, {"op": "if", "test": {"eq": ["$customer.id", "C001"]},
                       "then": [B, COUNT], "else": [{"op": "set", "id": "total", "value": 0}]}],
     {"count": "$total"}, {"count": 1}),
    ("collection", [A, B, {"op": "each", "items": "$policies.items", "id": "ids",
                            "do": [{"op": "set", "id": "localId", "value": "$item.id"}],
                            "yield": "$localId", "concurrency": 2}],
     {"ids": "$ids"}, {"ids": ["P01"]})
]


def exercise(port, admin):
    with tempfile.TemporaryDirectory() as td:
        root = Path(__file__).resolve().parents[1]
        runner = Path(td) / "compare"
        subprocess.run(["go", "build", "-o", runner, root / "lab/compare.go"],
                       cwd=root / "contracts", check=True)
        subprocess.run(["node_modules/.bin/tsc", "--ignoreConfig", "--target", "ES2023",
                        "--rewriteRelativeImportExtensions", "--module", "commonjs", "--skipLibCheck", "--outDir", td,
                        "src/managed/simulation.ts"], cwd=root / "frontend", check=True)
        base = "/api/v1/workspaces/demo"
        services, _ = call(port, base + "/services")
        operations = [op for service in services for op in service["operations"]]
        for name, program, mapping, expected in CASES:
            trigger = {**TRIGGER, "host": name + ".example.test"}
            created, _ = call(port, base + "/flows", {"name": name, "trigger": trigger})
            flow = base + "/flows/" + created["flowId"]
            draft, headers = call(port, flow + "/draft")
            draft["program"] = program
            draft["response"]["body"] = mapping
            draft, _ = call(port, flow + "/draft", draft, method="PUT",
                            headers={"If-Match": headers["ETag"]})
            inputs = {"draft": draft, "operations": operations,
                      "mocks": [OUTPUT["customer"], {"items": OUTPUT["policies"]}]}
            editor = subprocess.check_output(["node", root / "lab/compare.cjs", Path(td) / "simulation.js"],
                                             input=json.dumps(inputs), text=True)
            lab.require(json.loads(editor) == expected, (name, "editor", editor))
            source = {"draftVersion": draft["draftVersion"]}
            preview, _ = call(port, flow + "/validate", source)
            result, _ = call(port, flow + "/deployments",
                             {**source, "planHash": preview["planHash"], "expectedActiveRevision": None},
                             headers={"Idempotency-Key": name})

            def ready():
                job = base + "/deployments/" + result["deploymentId"]
                state, _ = call(port, job)
                lab.require(state["status"] != "FAILED", state)
                if state["status"] in ("UNKNOWN", "PARTIAL"):
                    call(port, job + "/reconcile", {})
                return state["status"] == "ACTIVE"

            lab.wait(ready, name, timeout=32)
            plugins = lab.api("/plugins", node=admin)["data"]
            raw = next(p["config"]["plan"] for p in plugins if p["name"] == "boxer"
                       and p["config"]["plan_hash"] == preview["planHash"])
            env = {**os.environ, "BOXER_GATEWAY_URL": f"http://127.0.0.1:{lab.ports['mock', 8080]}"}
            go = subprocess.check_output([runner], input=raw, env=env, text=True)
            lab.require(json.loads(go) == expected, (name, "go", go))
            for node in "ab":
                response, hdr = call(lab.ports[node, 8000], "/customers/C001/overview",
                                     headers={"Host": trigger["host"]})
                lab.require(response == expected and hdr.get("X-Boxer-Test") == "overview"
                            and hdr.get("X-Boxer-Plan-Hash") == preview["planHash"], (name, node, response))
            lab.log(name, "editor / Go / Kong A+B agree")
