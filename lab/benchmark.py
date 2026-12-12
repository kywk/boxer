"""Small, fixed-size regression sample, restricted to this disposable Docker lab."""
from concurrent.futures import ThreadPoolExecutor
import json
from math import ceil
from time import perf_counter

from managed import GATEWAY, HOST, call
import smoke as lab


def measure(admin):
    def setup(host, width):
        ids = [f"call{i}" for i in range(width)]
        plan = dict(planVersion=1, flowId=host, revision=1,
                    steps=[dict(id=k, method="GET", url=GATEWAY + "/customers/{id}") for k in ids],
                    response=dict(status=200, body={"customer": "$call0"}))
        if width > 1:
            plan["program"] = [{"op": "fork", "strategy": "all",
                                "branches": [[{"op": "call", "step": k}] for k in ids]}]
        route = lab.api("/routes", {"methods": ["GET"], "hosts": [host],
                        "paths": ["~/customers/(?<id>[^/]+)/overview$"]}, node=admin)
        conf = lab.config(json.dumps(plan), True)
        lab.api("/routes/" + route["id"] + "/plugins", {"name": "boxer", "config": conf}, node=admin)

        def active():
            try:
                data, headers = call(lab.ports["a", 8000], "/customers/C001/overview", headers={"Host": host})
                return data["customer"]["id"] == "C001" and headers["X-Boxer-Plan-Hash"] == conf["plan_hash"]
            except (RuntimeError, KeyError):
                return False

        lab.wait(active, host, timeout=25)

    setup("single.example.test", 1)
    setup("ten.example.test", 10)

    def sample(host, customer):
        start = perf_counter()
        try:
            path = "/customers/" + customer + ("" if host == "a" else "/overview")
            value, _ = call(lab.ports["a", 8000], path, headers={"Host": host})
            if (value if host == "a" else value["customer"])["id"] != customer:
                return None
            return (perf_counter() - start) * 1000
        except (RuntimeError, OSError, KeyError):
            return None

    def report(label, samples, seconds):
        times = sorted(t for t in samples if t is not None)
        if times:
            lab.log(label, json.dumps({
                "requests": len(samples), "errors": len(samples) - len(times),
                "ok_per_second": round(len(times) / seconds, 1),
                **{f"p{p}_ms": round(times[ceil(len(times) * p / 100) - 1], 2) for p in (50, 95, 99)}
            }))
        lab.require(len(times) == len(samples), label + " response mismatch")

    for label, host, customer in [("baseline", "a", "C001"), ("single", "single.example.test", "C001"),
                                  ("two", HOST, "C001"), ("ten", "ten.example.test", "C001"),
                                  ("slow", HOST, "slow")]:
        before = lab.count()
        with ThreadPoolExecutor(max_workers=4) as pool:
            start = perf_counter()
            jobs = [pool.submit(sample, host, customer) for _ in range(60)]
            results = [job.result() for job in jobs]
            elapsed = perf_counter() - start
        report(label, results, elapsed)
        actual = lab.count() - before
        lab.log("backend requests", actual)
        width = {"baseline": 1, "single": 1, "two": 2, "ten": 10, "slow": 2}[label]
        lab.require(actual == width * len(results), "unexpected call count")
    lab.log("DP snapshots", lab.docker("stats", "--no-stream", "--format", "{{.Name}} {{.CPUPerc}} {{.MemUsage}}",
                                       lab.containers["a"], lab.containers["b"]))
