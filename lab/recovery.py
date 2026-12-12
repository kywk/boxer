#!/usr/bin/env python3
"""D5 offline restore drill for the disposable managed lab only."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import subprocess
import tempfile

import managed
import smoke as lab
from hybrid import certificate


def local_only():
    endpoint = lab.docker("context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
    lab.require(endpoint.startswith("unix:///") and not os.getenv("DOCKER_HOST"),
                "requires local Docker context with DOCKER_HOST unset")
    os.environ.pop("DOCKER_CONTEXT", None)
    os.environ["DOCKER_HOST"] = endpoint


def store(*args, data=None):
    return subprocess.run(["docker", "exec", "-i", lab.containers["store"], *args],
                          input=data, stdout=subprocess.PIPE, check=True).stdout


def snapshot(database):
    # Keep plans and audit details in memory. Compare complete rows, including timestamps.
    tables = ("flows", "revisions", "deployments", "deployment_events", "memberships",
              "catalog_services", "catalog_operations", "catalog_dependencies", "catalog_grants")
    fields = [f"'{t}', (SELECT jsonb_agg(to_jsonb(x) ORDER BY to_jsonb(x)) FROM {t} x)"
              for t in tables]
    return json.loads(store("psql", "-XAt", "-U", "boxer", "-d", database,
                            "-c", "SELECT jsonb_build_object(" + ",".join(fields) + ")"))


def restore():
    original = snapshot("boxer")
    dump = store("pg_dump", "-U", "boxer", "-Fc", "boxer")
    store("createdb", "-U", "boxer", "-T", "template0", "recovered")
    store("pg_restore", "-U", "boxer", "-d", "recovered", "--single-transaction", data=dump)
    recovered = snapshot("recovered")
    lab.require(original == recovered, "restore mismatch")
    flow, = recovered["flows"]
    revisions = sorted(recovered["revisions"], key=lambda r: r["revision"])
    jobs, events = recovered["deployments"], recovered["deployment_events"]
    lab.require(flow["workspace"] == "demo" and flow["active"] == 3 and
                [r["revision"] for r in revisions] == [1, 2, 3] and revisions[-1]["source"] == 1
                and sorted(j["revision"] for j in jobs) == [1, 2, 3], "unexpected history")
    for job in jobs:
        lab.require(job["status"] == "ACTIVE" and job["flow"] == flow["id"] and
                    any(e["deployment"] == job["id"] and e["status"] == "ACTIVE"
                        for e in events), "pending or unaudited deployment")
    for rev in revisions:
        plan = json.loads(rev["plan"])
        lab.require(plan["planVersion"] == 1 and plan["flowId"] == flow["id"] and
                    plan["revision"] == rev["revision"] and
                    hashlib.sha256(rev["plan"].encode()).hexdigest() == rev["hash"],
                    "unsupported or inconsistent plan")
    lab.log("restored", len(dump), "bytes, audit events", len(events),
            "route", flow["route_id"], "plugin", flow["plugin_id"], "active", flow["active"])
    return recovered, flow, revisions


def config(rev):
    return {"plan": rev["plan"], "plan_hash": rev["hash"]}


def binding(admin, flow, rev):
    routes = lab.api("/routes", node=admin)
    plugins = lab.api("/plugins", node=admin)
    name = "boxer-" + hashlib.sha256(("demo\0" + flow["id"]).encode()).hexdigest()
    lab.require(not routes.get("next") and not plugins.get("next") and
                len(routes["data"]) == 2 and len(plugins["data"]) == 1, "unexpected inventory")
    route, = [r for r in routes["data"] if r["id"] == flow["route_id"]]
    plugin, = plugins["data"]
    lab.require(route["name"] == name and route["hosts"] == [managed.HOST] and
                route["methods"] == ["GET"] and route["paths"] ==
                ["~" + managed.PATH.replace("{id}", "(?<id>[^/]+)") + "$"] and
                not any(route.get(k) for k in ("service", "headers", "snis", "expression", "regex_priority"))
                and all(sorted(x["protocols"]) == ["http", "https"] for x in (route, plugin))
                and plugin["id"] == flow["plugin_id"] and plugin["name"] == "boxer"
                and plugin["route"]["id"] == route["id"] and plugin["enabled"] is True
                and not any(plugin.get(k) for k in ("service", "consumer", "consumer_group")),
                "binding drift")
    return plugin["config"] == config(rev)


def recover(admin):
    recovered, flow, revisions = restore()
    active = revisions[-1]
    if admin == "cp":
        lab.restart("cp")  # managed.run stops the CP as well as Boxer.
        lab.wait(lambda: lab.request("/", node="cp")[0] == 200, "CP")
    lab.require(binding(admin, flow, active), "plan drift")
    lab.docker("stop", "-t", "3", lab.containers["b"])
    lab.restart("b")
    for node in "ab":
        def ready():
            body, headers = managed.call(lab.ports[node, 8000], managed.PATH.replace("{id}", "C001"),
                                         headers={"Host": managed.HOST}, allowed=(200, 404, 502, 503))
            return body == managed.OUTPUT and headers.get("X-Boxer-Plan-Hash") == active["hash"]
        lab.wait(ready, "active plan on " + node)
    managed.check_proxy(managed.OUTPUT)
    lab.require(binding(admin, flow, active), "drift after restart")

    # Simulate an outside writer only on the verified disposable instance.
    lab.api("/plugins/" + flow["plugin_id"], {"config": config(revisions[1])},
            method="PATCH", node=admin)
    lab.require(not binding(admin, flow, active) and binding(admin, flow, revisions[1]),
                "external change missed or overwritten")
    lab.require(snapshot("recovered") == recovered, "unexpected replay")
    lab.log("PASS: external revision 2 detected, worker remains stopped, no overwrite")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--hybrid", action="store_true")
    args = parser.parse_args()
    local_only()
    with tempfile.TemporaryDirectory() as td:
        binary = Path(td) / "boxer"
        subprocess.run(["go", "build", "-o", binary, "."], cwd=managed.SERVER, check=True)
        with lab.environment():
            managed.run(binary, False, certs=certificate(td) if args.hybrid else None)
            recover("cp" if args.hybrid else "a")
