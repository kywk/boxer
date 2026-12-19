"""R2-02 C001。從同一份 checkout 建置 CLI 和 Editor 後執行，報告寫入 dist/c001.json。"""

import argparse
from collections import Counter
from datetime import datetime
import hashlib
import json
from pathlib import Path
import re
import signal
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
import run as b2


class Unavailable(Exception):
    pass


def editor(work, row):
    frontend = b2.ROOT / "frontend/b1"
    for asset in ("index.html", "engine/worker.js", "engine/boxer.wasm"):
        if not (frontend / "dist" / asset).is_file():
            raise Unavailable(f"Editor 缺少 {asset}")
    script = b2.ROOT / "lab/b1/browser/verify.cjs"
    proc = subprocess.run(["node", script, "suite", work], cwd=b2.ROOT,
                          capture_output=True, text=True, timeout=60)
    b2.log(proc.stdout + proc.stderr)
    if "Cannot find module" in proc.stderr or "executable doesn't exist" in proc.stderr.lower():
        raise Unavailable("請檢查 Playwright、yaml 與 Chrome 路徑")
    results = [json.loads(line.removeprefix("C001_RESULT ")) for line in proc.stdout.splitlines()
               if line.startswith("C001_RESULT ")]
    if len(results) == 1:
        row["actual"] = results[0]
    proc.check_returncode()
    b2.require(len(results) == 1 and results[0]["errors"] == [], "Editor 缺少有效結果")


def cli(boxer, work, row):
    args = ["composition.yaml", "--env", "environment.yaml", "--suite", "tests.yaml"]
    proc = subprocess.run([boxer, "simulate", *args, "--case", b2.CASE_NAME], cwd=work,
                          text=True, capture_output=True, timeout=60)
    b2.log(proc.stderr)
    nodes = re.findall(r"^mock node=(\S+) ", proc.stderr, re.M)
    row["actual"] = {"mockNodes": nodes}
    proc.check_returncode()
    row["actual"]["response"] = json.loads(proc.stdout)
    b2.command([boxer, "test", *args], work)
    b2.require(Counter(nodes) == Counter(b2.PORTS.keys()), "CLI Mock 次數不符")


def live(target, boxer, work, environment, case, fixtures, row):
    if target == "Kong":
        check = subprocess.run(["docker", "image", "inspect", b2.IMAGE], timeout=15,
                               stdout=subprocess.DEVNULL)
        if check.returncode:
            raise Unavailable(f"請檢查 Docker 與本機 {b2.IMAGE}")
        run = b2.run_kong
    else:
        run = b2.run_go
    actual = run(boxer, work, environment, case, fixtures)
    row["actual"] = actual
    response, calls = b2.verify(target, actual, case)
    return {"response": response, "origin": 0,
            "calls": {node: {"method": method, "path": path, "count": count}
                      for (node, method, path), count in calls.items()}}


def evaluate(boxer, work):
    environment, case, fixtures = b2.load_examples(work)
    expected = dict(case["expect"], origin=0)
    report = {
        "case": b2.CASE_NAME, "time": datetime.now().astimezone().isoformat(),
        "commit": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=b2.ROOT,
                                          text=True).strip(),
        "sha256": {p.name: hashlib.sha256(p.read_bytes()).hexdigest()
                   for p in sorted(work.glob("*.yaml"))},
        "targets": {}, "parity": "未驗證",
    }
    for artifact in (boxer, b2.ROOT / "frontend/b1/dist/engine/boxer.wasm"):
        if artifact.is_file():
            report["sha256"][artifact.name] = hashlib.sha256(artifact.read_bytes()).hexdigest()
    for target, evidence in (("Editor", "模擬 TestSuite"), ("CLI", "模擬 trace + TestSuite"),
                             ("Kong", "實收"), ("Go", "實收")):
        row = {"evidence": evidence, "expected": expected, "actual": None}
        report["targets"][target] = row
        try:
            if target in ("Editor", "CLI"):
                if target == "Editor":
                    editor(work, row)
                else:
                    cli(boxer, work, row)
                # 整套測試逐一斷言 method/path/count 並拒絕額外呼叫。WASM 未輸出 trace。
                row["actual"]["suitePassed"] = True
                row["verified"] = dict(expected, response=row["actual"]["response"])
            else:
                row["verified"] = live(target, boxer, work, environment, case, fixtures, row)
            b2.require(row["verified"] == expected, "與 TestSuite 不符")
            row["result"] = "通過"
        except (Unavailable, FileNotFoundError, PermissionError) as exc:
            row.update(result="未驗證", error=str(exc))
        except Exception as exc:
            row.update(result="未通過", error=str(exc))
    rows = list(report["targets"].values())
    if all(row["result"] == "通過" for row in rows):
        same = all(row["verified"] == rows[0]["verified"] for row in rows)
        report["parity"] = "通過" if same else "未通過"
    elif any(row["result"] == "未通過" for row in rows):
        report["parity"] = "未通過"
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("boxer", type=Path)
    boxer = parser.parse_args().boxer.resolve()
    dist = b2.HERE / "dist"
    dist.mkdir(exist_ok=True)
    output = dist / "c001.json"
    with output.open("w", encoding="utf-8") as stream, tempfile.TemporaryDirectory(dir=dist) as directory:
        try:
            report = evaluate(boxer, Path(directory))
        except Exception as exc:
            report = {"parity": "未驗證", "error": str(exc)}
        json.dump(report, stream, ensure_ascii=False, indent=2, sort_keys=True)
        stream.write("\n")
    print(output, report["parity"])
    return 0 if report["parity"] == "通過" else 1


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, b2.terminate)
    sys.exit(main())
