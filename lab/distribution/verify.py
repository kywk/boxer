#!/usr/bin/env python3
"""F1-03 / F7-01. Offline package, isolated Kong and four-target acceptance."""
import argparse
from collections import Counter
from contextlib import contextmanager
from copy import deepcopy
from datetime import datetime, timezone
import hashlib
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path, PurePosixPath
import platform
import re
import shlex
import shutil
import signal
import subprocess
import sys
import tarfile
import threading
import time
import uuid
import zipfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
WORKSPACE = Path.home().resolve() / "workspace"
QA = WORKSPACE / "tests/boxer/dist-waves/receipts"
FIXTURES = json.loads((HERE / "cases.json").read_text())
MARKER = FIXTURES["marker"]
PORTS = FIXTURES["services"]
RELEASE = ROOT / "scripts/composition/release.sh"


class Blocked(RuntimeError):
    pass


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def digest(path):
    with Path(path).open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2, ensure_ascii=False) + "\n")


def safe_root(path):
    # Reject symlinked parents (including nonexistent descendants) before writing.
    require(path.is_absolute() and path.resolve() == path and path.is_relative_to(WORKSPACE),
            f"unsafe workspace path: {path}")
    return path


def workspace_input(path):
    path = path.expanduser().resolve(strict=True)
    require(path.is_relative_to(WORKSPACE), f"input outside workspace: {path}")
    return path


class Run:
    def __init__(self, args):
        safe_root(WORKSPACE)
        safe_root(QA)
        safe_root(ROOT)
        require(ROOT.is_relative_to(WORKSPACE / "worktrees"), "run from a workspace worktree")
        self.id = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ") + "-" + uuid.uuid4().hex[:8]
        self.work = safe_root(QA / "runs" / self.id)
        self.docker = safe_root(QA / "docker" / self.id)
        self.cache = self.work / "scratch"
        for path in (self.work, self.docker, self.cache):
            path.mkdir(parents=True, exist_ok=False)
        for name in ("tmp", "go-build", "go-mod", "go-telemetry", "xdg"):
            (self.cache / name).mkdir()
        self.env = dict(os.environ, TMPDIR=str(self.cache / "tmp"), GOTMPDIR=str(self.cache / "tmp"),
                        GOCACHE=str(self.cache / "go-build"), GOMODCACHE=str(self.cache / "go-mod"),
                        TEST_TELEMETRY_DIR=str(self.cache / "go-telemetry"), GOTELEMETRY="off",
                        XDG_CACHE_HOME=str(self.cache / "xdg"), GOWORK="off", GOENV="off",
                        GOTOOLCHAIN="local", GOPROXY="off", GOSUMDB="off", GOFLAGS="-mod=readonly",
                        CGO_ENABLED="0", GOMAXPROCS="4", PYTHONDONTWRITEBYTECODE="1")
        self.env["npm_config_cache"] = str(self.cache / "xdg/npm")
        # Do not inherit host proxy settings for tests. Every live binding is loopback.
        for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"):
            self.env.pop(key, None)
        self.env["NO_PROXY"] = "127.0.0.1,localhost"
        self.report = {"runId": self.id, "utc": datetime.now(timezone.utc).isoformat(),
                       "cards": ["F1-03", "F7-01"], "validation": ["V03", "V12"],
                       "reviewer": "QA runner", "rerun": shlex.join([sys.executable, "-B", *sys.argv]),
                       "v03Only": args.v03_only,
                       "worktree": str(ROOT), "testRoot": str(QA), "rows": {}, "containers": [],
                       "artifacts": {}, "fixtures": {}, "host": {"platform": platform.platform(),
                       "machine": platform.machine(), "python": platform.python_version()}}
        self.logfile = self.work / "commands.log"
        self.log(f"runId={self.id} evidence={self.work}")
        self.report["sourceSHA"] = self.command(["git", "rev-parse", "HEAD"], cwd=ROOT).stdout.strip()
        self.report["sourceStatus"] = self.command(["git", "status", "--short"], cwd=ROOT).stdout.strip()

    def log(self, message):
        message = str(message).replace(MARKER, "[masked]")
        print(message, flush=True)
        with self.logfile.open("a") as stream:
            stream.write(message + "\n")

    def command(self, args, *, cwd=None, check=True, timeout=120, quiet=False):
        args = [str(arg) for arg in args]
        self.log("+ " + shlex.join(args))
        result = subprocess.run(args, cwd=cwd or self.work, env=self.env,
                                text=True, capture_output=True, timeout=timeout)
        if not quiet or result.returncode:
            if result.stdout:
                self.log(result.stdout.rstrip())
            if result.stderr:
                self.log(result.stderr.rstrip())
        if check and result.returncode:
            raise RuntimeError(f"{Path(args[0]).name} exit {result.returncode}: "
                               f"{(result.stderr or result.stdout)[-600:].strip()}")
        return result

    def row(self, name, status, **details):
        self.report["rows"][name] = {"status": status, **details}
        self.log(f"{status} {name}" + (" " + str(details["reason"]) if "reason" in details else ""))

    def attempt(self, name, action):
        try:
            return action()
        except (Blocked, FileNotFoundError, PermissionError) as exc:
            self.row(name, "BLOCKED", reason=str(exc))
        except (RuntimeError, ValueError, KeyError, OSError, subprocess.SubprocessError) as exc:
            self.row(name, "FAIL", reason=str(exc))
        return None

    def tools(self):
        versions = {}
        commands = {"docker": ["--version"], "helm": ["version", "--short"],
                    "kubectl": ["version", "--client", "--output=json"], "go": ["version"],
                    "node": ["--version"], "npm": ["--version"], "yq": ["--version"],
                    "jq": ["--version"], "luajit": ["-v"], "luarocks": ["--version"],
                    "tar": ["--version"]}
        for name, flags in commands.items():
            location = shutil.which(name)
            versions[name] = {"path": location}
            if location:
                result = self.command([location, *flags], check=False, timeout=15)
                versions[name].update(version=(result.stdout or result.stderr).strip(), exit=result.returncode)
        self.report["tools"] = versions
        self.report["nativeScope"] = "host ISA and local Docker daemon only; native Linux hosts, amd64 and Helm require separate evidence"

    def copy_artifact(self, path):
        source = workspace_input(path)
        checksum = workspace_input(source.with_name(source.name + ".sha256"))
        expected = checksum.read_text().split()
        require(expected and expected[0] == digest(source), f"checksum mismatch: {source.name}")
        target = self.work / "artifacts" / source.name
        target.parent.mkdir(exist_ok=True)
        shutil.copyfile(source, target)
        shutil.copyfile(checksum, target.with_name(target.name + ".sha256"))
        require(digest(target) == expected[0], "copied artifact digest mismatch")
        self.report["artifacts"][source.name] = {"source": str(source), "sha256": expected[0]}
        return target

    def install_tar(self, source):
        archive = self.copy_artifact(source)
        with tarfile.open(archive, "r:gz") as tar:
            seen = set()
            for member in tar:
                name = PurePosixPath(member.name)
                require(not name.is_absolute() and ".." not in name.parts and name not in seen
                        and (member.isfile() or member.isdir()), f"unsafe tar member: {member.name}")
                seen.add(name)
        parent = self.docker / "tar-install"
        self.command(["sh", RELEASE, "install", archive, parent])
        root = parent / archive.name.removesuffix(".tar.gz")
        require((root / "COMPONENT").read_text().strip() == "boxer", "not a Boxer tar")
        require((root / "check-kong.sh").is_file(), "tar lacks legacy preflight")
        evidence = plugin_evidence(root)
        self.report["artifacts"][archive.name].update(evidence)
        self.row("tar.integrity", "PASS", **evidence)
        return root


def plugin_evidence(root):
    plugin = root / "kong/plugins/boxer"
    require(plugin.is_dir() and not (root / "kong/plugins/boxer-jq").exists(), "unexpected module tree")
    files = {str(p.relative_to(plugin)): digest(p) for p in sorted(plugin.rglob("*.lua"))}
    expected = {str(p.relative_to(ROOT / "kong/plugins/boxer")): digest(p)
                for p in sorted((ROOT / "kong/plugins/boxer").rglob("*.lua"))}
    require({"schema.lua", "handler.lua", "worker.lua"}.issubset(files), "incomplete installed modules")
    version = (root / "VERSION").read_text().strip()
    handler = (plugin / "handler.lua").read_text()
    require(re.search(r'\bVERSION\s*=\s*["\']' + re.escape(version) + r'["\']', handler),
            "handler VERSION differs from the artifact metadata")
    build = root / "build.json"
    return {"modules": files, "matchesCheckout": files == expected,
            "build": json.loads(build.read_text()) if build.is_file() else None,
            "version": (root / "VERSION").read_text().strip(),
            "expectedKong": (root / "KONG_VERSION").read_text().strip(),
            "workerCapability": any("BOXER_JQ_WORKER" in p.read_text() for p in plugin.rglob("*.lua")),
            "branchCapability": '"branch"' in (plugin / "schema.lua").read_text()
                                and '"switch"' in (plugin / "schema.lua").read_text()}


def stage_worker(run, source, arch):
    """Verify the supplied unpacked worker without writing to its source tree."""
    source = workspace_input(source)
    require(source.is_dir(), "--worker-dir must point to one unpacked worker directory")
    manifest = source / "SHA256SUMS"
    files = {}
    for line in manifest.read_text().splitlines():
        checksum, name = line.split(maxsplit=1)
        name = name.removeprefix("./")
        relative = PurePosixPath(name)
        require(re.fullmatch(r"[a-f0-9]{64}", checksum) and not relative.is_absolute()
                and ".." not in relative.parts and name not in files, "unsafe worker manifest")
        path = source / name
        require(path.is_file() and path.resolve() == path and digest(path) == checksum,
                f"worker checksum mismatch: {name}")
        files[name] = checksum
    require(all(p.is_file() or p.is_dir() for p in source.rglob("*")) and
            not any(p.is_symlink() for p in source.rglob("*")) and
            set(files) == {str(p.relative_to(source)) for p in source.rglob("*") if p.is_file()} - {"SHA256SUMS"},
            "worker manifest/file set differs")
    dependency = (source / "dependencies.txt").read_text()
    version = re.search(r"^worker=([A-Za-z0-9][A-Za-z0-9._-]*) protocol=1 linux/(arm64|amd64)\b", dependency)
    require(version and version[2] == arch, "worker protocol or daemon architecture differs")
    binary = source / "boxer-jq-worker"
    require(binary.is_file() and os.access(binary, os.X_OK), "worker executable missing")
    dest = run.docker / "workers" / version[1]
    dest.mkdir(parents=True)
    for name in [*files, "SHA256SUMS"]:
        output = dest / name
        output.parent.mkdir(parents=True, exist_ok=True)
        shutil.copyfile(source / name, output)
        output.chmod(0o555 if os.access(source / name, os.X_OK) else 0o444)
        require(digest(output) == digest(source / name), f"copied worker differs: {name}")
    target = f"/opt/boxer/workers/{version[1]}"
    run.report["artifacts"]["worker"] = {"source": str(source), "version": version[1], "protocol": 1,
        "architecture": arch, "sha256": digest(binary), "manifestSHA256": digest(manifest),
        "path": target + "/boxer-jq-worker", "files": files, "dependencies": dependency}
    run.row("tar.worker-integrity", "PASS")
    return (dest, target, True), target + "/boxer-jq-worker"


class Docker:
    def __init__(self, run, context):
        self.run = run
        if not shutil.which("docker"):
            raise Blocked("docker unavailable")
        context = context or run.command(["docker", "context", "show"]).stdout.strip()
        self.cli = ["docker", "--context", context]
        desc = json.loads(run.command(self.cli + ["context", "inspect", context]).stdout)[0]
        endpoint = desc["Endpoints"]["docker"]["Host"]
        if not endpoint.startswith("unix://"):
            raise Blocked("only a local Unix-socket Docker daemon can verify these binds")
        result = run.command(self.cli + ["info", "--format",
                             "{{.OSType}} {{.Architecture}} {{.ServerVersion}}"], check=False)
        if result.returncode:
            raise Blocked("Docker daemon unavailable: " + result.stderr.strip())
        os_name, machine, version = result.stdout.split()
        arch = {"aarch64": "arm64", "x86_64": "amd64"}.get(machine, machine)
        require(os_name == "linux", "Linux Docker required")
        self.arch = arch
        run.report["daemon"] = {"context": context, "endpoint": endpoint, "os": os_name,
                                "architecture": arch, "machine": machine, "version": version}
        self.images = {}
        self.clean = True

    def cmd(self, *args, **kwargs):
        return self.run.command([*self.cli, *args], **kwargs)

    def image(self, tag):
        if tag in self.images:
            return self.images[tag]
        result = self.cmd("image", "inspect", tag, check=False, quiet=True)
        if result.returncode:
            raise Blocked(f"cached image missing: {tag}")
        image = json.loads(result.stdout)[0]
        config = image["Config"]
        if image["Os"] != "linux" or image["Architecture"] != self.arch:
            raise Blocked(f"{tag} is not daemon-native linux/{self.arch}")
        if config.get("Volumes"):
            raise Blocked(f"{tag} declares volumes; explicit safe binds are needed")
        summary = {key: image[key] for key in ("Id", "Os", "Architecture", "RepoDigests")}
        summary["user"] = config.get("User")
        self.run.report.setdefault("images", {})[tag] = summary
        self.images[tag] = image["Id"]
        return image["Id"]

    @contextmanager
    def container(self, label, image, mounts, env=None, script="true"):
        name = f"boxer-dist-qa-{self.run.id.lower()}-{label}"
        args = ["create", "--pull=never", "--network", "none", "--read-only", "--name", name,
                "--label", "boxer.dist.qa.run=" + self.run.id, "--entrypoint", "/bin/sh"]
        expected = {}
        for source, target, readonly in mounts:
            source = safe_root(Path(source))
            require(source.is_relative_to(self.run.docker) and source.exists(), f"unsafe bind: {source}")
            require(target.startswith("/") and target not in expected, f"invalid mount: {target}")
            args += ["--mount", f"type=bind,source={source},target={target}" + (",readonly" if readonly else "")]
            expected[target] = (str(source), not readonly)
        for key, value in (env or {}).items():
            args += ["-e", f"{key}={value}"]
        args += [image, "-ec", script]
        cid = self.cmd(*args).stdout.strip()
        require(re.fullmatch(r"[0-9a-f]{64}", cid), "unexpected container id")
        evidence = {"name": name, "id": cid, "image": image, "removed": False}
        self.run.report["containers"].append(evidence)
        try:
            state = json.loads(self.cmd("inspect", cid, quiet=True).stdout)[0]
            observed = {m["Destination"]: (m["Source"], m["RW"]) for m in state["Mounts"]}
            evidence["mounts"] = [{key: m[key] for key in ("Type", "Source", "Destination", "RW")}
                                  for m in state["Mounts"]]
            evidence["network"] = state["HostConfig"]["NetworkMode"]
            require(observed == expected and all(m["Type"] == "bind" for m in state["Mounts"])
                    and state["HostConfig"]["ReadonlyRootfs"] and evidence["network"] == "none"
                    and not state["HostConfig"]["PortBindings"], "unsafe effective container configuration")
            yield cid
        finally:
            result = self.cmd("rm", "-f", cid, check=False, timeout=30)
            evidence["removed"] = result.returncode == 0 or "No such container" in result.stderr
            self.clean = self.clean and evidence["removed"]

    def execute(self, label, image, mounts, script, env=None, timeout=120):
        with self.container(label, image, mounts, env, script) as cid:
            return self.cmd("start", "-a", cid, check=False, timeout=timeout)

    def directories(self, label):
        parent = self.run.docker / label
        parent.mkdir()
        mounts = []
        for name, target in (("tmp", "/tmp"), ("prefix", "/qa-prefix")):
            directory = parent / name
            directory.mkdir(mode=0o777)
            directory.chmod(0o777)
            mounts.append((directory, target, False))
        return mounts

    def preflight(self, label, image, plugin, native=(), worker=None):
        if worker:
            mount, binary = worker
            if not plugin_evidence(plugin)["workerCapability"]:
                raise Blocked("this Gateway package lacks BOXER_JQ_WORKER integration")
            env = {"TMPDIR": "/tmp", "KONG_PREFIX": "/qa-prefix", "BOXER_JQ_WORKER": binary}
            mounts = self.directories(label) + [(plugin, "/qa-plugin", True), mount]
            # Prefer the candidate's preflight when updated for protocol 1. Otherwise
            # test its actual executable and Lua entry point without the old libjq ABI.
            if any("BOXER_JQ_WORKER" in (plugin / name).read_text() for name in ("check-kong.sh", "check-kong.lua")):
                script = 'id; uname -m; sh /qa-plugin/check-kong.sh /qa-plugin'
            else:
                script = '''id; uname -m
test "$(kong version | awk 'END {print $NF}')" = "$(cat /qa-plugin/KONG_VERSION)"
test -x "$BOXER_JQ_WORKER" && test ! -w "$BOXER_JQ_WORKER"
printf '.x' | env -i LANG=C "$BOXER_JQ_WORKER" --protocol 1 --mode check --program-bytes 2
test "$(printf '.x{"x":42}' | env -i LANG=C "$BOXER_JQ_WORKER" --protocol 1 --mode single --program-bytes 2)" = 42
resty -I /qa-plugin -e 'local h = require "kong.plugins.boxer.handler"; assert(debug.getinfo(h.access,"S").source=="@/qa-plugin/kong/plugins/boxer/handler.lua"); assert(loadfile("/qa-plugin/kong/plugins/boxer/schema.lua")); require "ngx.pipe"'
echo 'Protocol 1 QA preflight passed'
'''
            return self.execute(label, image, mounts, script, env)
        script = """id; uname -m
command -v luarocks || true
for p in /usr/local/kong/lib/libjq.so.1 /usr/lib/*-linux-gnu/libonig.so.5; do
  if [ -r "$p" ]; then printf 'library %s present\n' "$p"; fi
done
sh /qa-plugin/check-kong.sh /qa-plugin"""
        mounts = self.directories(label) + [(plugin, "/qa-plugin", True), *native]
        return self.execute(label, image, mounts, script, {"TMPDIR": "/tmp", "KONG_PREFIX": "/qa-prefix"})

    def native_libraries(self, donor, raw_output):
        # Copy only the legacy ABI files, never donor Boxer code or a donor image layer.
        image = self.image(donor)
        directory = self.run.docker / "native"
        directory.mkdir()
        triplet = {"arm64": "aarch64-linux-gnu", "amd64": "x86_64-linux-gnu"}.get(self.arch)
        if not triplet:
            raise Blocked("no known legacy libonig path for this architecture")
        paths = ["/usr/local/kong/lib/libjq.so.1", f"/usr/lib/{triplet}/libonig.so.5"]
        mounts = []
        with self.container("native-donor", image, []) as cid:
            for target in paths:
                if f"library {target} present" in raw_output:
                    continue
                local = directory / Path(target).name
                self.cmd("cp", "-L", f"{cid}:{target}", local)
                require(local.is_file() and not local.is_symlink(), "native library is not a regular file")
                local.chmod(0o444)
                mounts.append((local, target, True))
        self.run.report["nativeLibraries"] = {target: {"sha256": digest(local), "donor": image}
                                               for local, target, _ in mounts}
        return mounts

    def install_rock(self, source, image, tar):
        rock = self.run.copy_artifact(source)
        incoming = self.run.docker / "rock-input"
        incoming.mkdir()
        shutil.copyfile(rock, incoming / rock.name)
        tree = self.run.docker / "rock-install"
        tree.mkdir()
        tree.chmod(0o777)
        mounts = self.directories("rock-luarocks") + [(incoming, "/qa-input", True), (tree, "/qa-tree", False)]
        result = self.execute("rock-luarocks", image, mounts,
                              "export HOME=/tmp\ncommand -v luarocks || exit 69\n"
                              + "command -v unzip || exit 70\n"
                              + "luarocks --lua-version=5.1 --tree=/qa-tree install --deps-mode=none "
                              + shlex.quote("/qa-input/" + rock.name))
        if result.returncode == 69:
            raise Blocked("installer image lacks LuaRocks")
        if result.returncode == 70 or "'unzip -n' program not found" in result.stderr:
            raise Blocked("installer image lacks unzip required by LuaRocks")
        require(result.returncode == 0, "offline LuaRocks installation failed")
        plugin = tree / "share/lua/5.1"
        # The F1 binary rock contains the matching bundle metadata under doc/.
        # Read its own metadata; the Lua modules must come from LuaRocks' installation.
        with zipfile.ZipFile(rock) as archive:
            for entry in archive.infolist():
                if not entry.filename.startswith("doc/") or entry.is_dir():
                    continue
                name = PurePosixPath(entry.filename.removeprefix("doc/"))
                require(not name.is_absolute() and ".." not in name.parts and name.parts,
                        "unsafe rock metadata path")
                dest = plugin.joinpath(*name.parts)
                require(not dest.exists(), "rock metadata overlaps installed Lua modules")
                dest.parent.mkdir(parents=True, exist_ok=True)
                dest.write_bytes(archive.read(entry))
        self.run.command(["sh", RELEASE, "verify", plugin])
        evidence = plugin_evidence(plugin)
        expected = plugin_evidence(tar)
        require(all(evidence[key] == expected[key] for key in ("modules", "version", "expectedKong", "build")),
                "rock source, version, Kong target or Lua files differ from tar")
        versions = tree / "lib/luarocks/rocks-5.1/kong-plugin-boxer"
        installed = [p.name for p in versions.iterdir() if p.is_dir()]
        require(len(installed) == 1 and re.fullmatch(re.escape(expected["version"]) + r"-\d+", installed[0]),
                "installed LuaRocks package version differs from tar")
        evidence["rockVersion"] = installed[0]
        self.run.report["artifacts"][rock.name].update(evidence)
        self.run.row("rock.integrity", "PASS", **evidence)
        return plugin


def yaml_json(run, path):
    return json.loads(run.command(["yq", "-o=json", ".", path], quiet=True).stdout)


def environment(bindings):
    return {"apiVersion": "boxer/v1", "kind": "Environment", "metadata": {"name": "sandbox"},
            "spec": {"services": {name: {"provider": "url", "url": url}
                                  for name, url in bindings.items()}}}


def suite(flow, cases):
    return {"apiVersion": "boxer/v1", "kind": "TestSuite",
            "metadata": {"name": flow["metadata"]["name"] + "-qa"},
            "spec": {"composition": flow["metadata"]["name"], "environment": "sandbox",
                     "cases": [{k: v for k, v in case.items() if k not in ("flow", "error")}
                               for case in cases]}}


class Fixtures:
    def __init__(self, run):
        self.dir = run.work / "fixtures"
        self.dir.mkdir()
        self.flows, self.sources = {}, {}
        self.cases = {c["name"]: c for c in FIXTURES["cases"]}
        for label, relative in FIXTURES["flows"].items():
            source = ROOT / relative
            dest = self.dir / (label + ".yaml")
            shutil.copyfile(source, dest)
            self.sources[label] = dest
            self.flows[label] = yaml_json(run, dest)
        self.env = self.dir / "mock-env.json"
        write_json(self.env, environment({name: f"https://{name}.example.invalid"
                                         for name in PORTS if name != "original"}))
        self.suites = {}
        self.positive = {}
        self.live = {}
        for label, flow in self.flows.items():
            cases = [c for c in self.cases.values() if c["flow"] == label]
            filename = self.dir / (label + "-suite.json")
            write_json(filename, suite(flow, cases))
            self.suites[label] = filename
            positives = [c for c in cases if "error" not in c]
            if positives == cases:
                self.positive[label] = filename
            elif positives:
                path = self.dir / (label + "-positive.json")
                write_json(path, suite(flow, positives))
                self.positive[label] = path
            services = {n["id"]: n["service"] for n in flow["spec"]["nodes"] if n["type"] == "call"}
            if flow["spec"].get("upstream"):
                services["service_response"] = flow["spec"]["upstream"]
            for c in cases:
                routes = [{**call, "node": node, "service": services[node], "replies": c["mocks"][node]}
                          for node, call in c["expect"]["calls"].items()]
                self.live[c["name"]] = {**c, "routes": routes}
        original = {"name": "original", "request": {"method": "GET", "path": "/original"},
                    "expect": {"response": {"status": 200, "headers": {"Content-Type": "application/json",
                                "X-QA-Existing": "active"}, "body": {"original": True}}},
                    "routes": [{"node": "original", "service": "original", "method": "GET",
                                "path": "/original", "count": 1,
                                "replies": [{"status": 200, "body": {"original": True}}]}]}
        self.live["original"] = original
        self.bindings = {name: f"http://127.0.0.1:{port}" for name, port in PORTS.items() if name != "original"}
        self.kong_env = self.dir / "kong-env.json"
        write_json(self.kong_env, environment(self.bindings))
        for path in self.dir.iterdir():
            run.report["fixtures"][path.name] = digest(path)

    def make_kong(self, run, boxer):
        dest = run.cache / "kong-output"
        run.command([boxer, "generate", "kong", *self.sources.values(), "--env", self.kong_env, "--out", dest])
        generated = yaml_json(run, dest / "kong.yaml")
        baseline = {"_format_version": "3.0", "services": [{
            "name": "preserved-service", "url": f"http://127.0.0.1:{PORTS['original']}", "retries": 0,
            "routes": [{"name": "preserved-route", "paths": ["/original"], "strip_path": False,
                        "plugins": [{"name": "response-transformer", "config": {"add":
                                     {"headers": ["X-QA-Existing:active"]}}}]}]}]}
        active = deepcopy(generated)
        active.setdefault("services", []).extend(deepcopy(baseline["services"]))
        invalid = deepcopy(active)
        overview = next(r for r in invalid["routes"] if r["name"] == "customer-overview")
        next(n for n in overview["plugins"][0]["config"]["nodes"] if n["id"] == "compose")["jq"] = "["
        data = {"marker": MARKER, "order": list(self.cases), "cases": self.live,
                "portServices": {str(port): svc for svc, port in PORTS.items()}}
        inputs = run.docker / "fixtures"
        inputs.mkdir()
        for name, value in (("cases-live.json", data), ("baseline.json", baseline),
                            ("active.json", active), ("invalid.json", invalid)):
            write_json(inputs / name, value)
        for name in ("mock.conf", "mock.lua", "probe.lua"):
            shutil.copyfile(HERE / name, inputs / name)
        for path in inputs.iterdir():
            path.chmod(0o644)
            run.report["fixtures"][path.name] = digest(path)
            if path.suffix == ".json":
                shutil.copyfile(path, self.dir / path.name)
        return inputs


def seed_go(run, source):
    if source:
        source = workspace_input(source)
        proxy = run.cache / "go-proxy"
        for module, version, _ in (line.split() for line in (ROOT / "contracts/go.sum").read_text().splitlines()):
            version = version.removesuffix("/go.mod")
            for suffix in (".info", ".mod", ".zip"):
                relative = Path(module) / "@v" / (version + suffix)
                file = source / relative
                dest = proxy / relative
                if file.is_file() and not dest.exists():
                    require(file.resolve().is_relative_to(source), "unsafe offline module file")
                    dest.parent.mkdir(parents=True, exist_ok=True)
                    shutil.copyfile(file, dest)
        run.env["GOPROXY"] = proxy.as_uri()
        run.report["offlineModuleSource"] = str(source)


def build_cli(run):
    for tool in ("go", "yq"):
        if not shutil.which(tool):
            raise Blocked(f"{tool} unavailable")
    boxer = run.cache / "boxer"
    result = run.command(["go", "build", "-trimpath", "-buildvcs=false", "-o", boxer, "./cmd/boxer"],
                         cwd=ROOT / "contracts", check=False, timeout=300)
    if result.returncode and ("module lookup disabled" in result.stderr or "no such file" in result.stderr):
        raise Blocked("required offline Go modules unavailable")
    require(result.returncode == 0, "CLI build failed")
    run.report["artifacts"]["cli"] = {"sha256": digest(boxer)}
    run.row("cli.build", "PASS")
    return boxer


def build_editor(run):
    if not shutil.which("node"):
        raise Blocked("Node unavailable")
    out = run.cache / "editor-engine"
    out.mkdir()
    # Build precisely the engine/build.sh Go target in the QA directory.
    env = run.env.copy()
    try:
        run.env.update(GOOS="js", GOARCH="wasm")
        run.command(["go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w",
                     "-o", out / "boxer.wasm", "./cmd/boxer-wasm"], cwd=ROOT / "contracts", timeout=300)
    finally:
        run.env = env
    goroot = Path(run.command(["go", "env", "GOROOT"], quiet=True).stdout.strip())
    runtime = goroot / "lib/wasm/wasm_exec.js"
    if not runtime.exists():
        runtime = goroot / "misc/wasm/wasm_exec.js"
    (out / "worker.js").write_bytes(runtime.read_bytes() + (ROOT / "frontend/b1/engine/worker.js").read_bytes())
    run.report["artifacts"]["wasm"] = {"sha256": digest(out / "boxer.wasm"),
                                      "workerSHA256": digest(out / "worker.js")}
    run.row("wasm.build", "PASS")
    return out


def response_matches(actual, expected):
    headers = {k.lower(): str(v) for k, v in (actual.get("headers") or {}).items()}
    return (actual["status"] == expected["status"] and actual.get("body") == expected["body"]
            and all(headers.get(k.lower(), "").split(";", 1)[0] == v
                    for k, v in expected["headers"].items()))


def simulate_cli(run, boxer, fixtures):
    suites = {}
    for flow, path in fixtures.positive.items():
        output = run.command([boxer, "test", fixtures.sources[flow], "--env", fixtures.env, "--suite", path],
                             check=False)
        suites[flow] = output.returncode == 0
        run.row("cli.suite." + flow, "PASS" if suites[flow] else "FAIL", exit=output.returncode)
    for case in fixtures.cases.values():
        flow, name = case["flow"], case["name"]
        result = run.command([boxer, "simulate", fixtures.sources[flow], "--env", fixtures.env,
                              "--suite", fixtures.suites[flow], "--case", name], check=False)
        trace = [{"node": node, "attempt": int(attempt), "index": int(index)}
                 for node, attempt, index in re.findall(r"mock node=(\S+) attempt=(\d+) index=(-?\d+)", result.stderr)]
        counts = Counter(c["node"] for c in trace)
        wanted = Counter({node: call["count"] for node, call in case["expect"]["calls"].items()})
        actual = {"exit": result.returncode, "trace": trace, "diagnostic": result.stderr}
        if "error" in case:
            ok = result.returncode == 2 and case["error"]["simulation"] in result.stderr
        else:
            actual["response"] = json.loads(result.stdout) if result.returncode == 0 else None
            ok = bool(actual["response"] and response_matches(actual["response"], case["expect"]["response"])
                      and suites[flow])
        ok = ok and counts == wanted and MARKER not in result.stdout + result.stderr
        run.row("cli." + name, "PASS" if ok else "FAIL", expected=case["expect"], actual=actual)


def simulate_editor(run, engine, fixtures):
    jobs = []
    for flow, path in fixtures.positive.items():
        jobs.append({"id": "suite." + flow, "flow": str(fixtures.sources[flow]), "env": str(fixtures.env),
                     "suite": str(path), "caseName": ""})
    for name, case in fixtures.cases.items():
        flow = case["flow"]
        jobs.append({"id": name, "flow": str(fixtures.sources[flow]), "env": str(fixtures.env),
                     "suite": str(fixtures.suites[flow]), "caseName": name})
    path = run.work / "wasm-jobs.json"
    write_json(path, jobs)
    result = run.command(["node", HERE / "editor.mjs", engine, ROOT / "frontend/b1/engine/index.ts", path])
    actual = {item["id"]: item for item in map(json.loads, result.stdout.splitlines())}
    for flow in fixtures.positive:
        value = actual.get("suite." + flow, {})
        count = sum(c["flow"] == flow and "error" not in c for c in fixtures.cases.values())
        run.row("editor.suite." + flow, "PASS" if value.get("reply") == {"passed": count} else "FAIL",
                actual=value, expected=count)
    for name, case in fixtures.cases.items():
        value = actual.get(name, {})
        if "error" in case:
            trace = value.get("trace")
            expected = [{"node": node, "attempt": attempt, "index": -1}
                        for node, call in case["expect"]["calls"].items()
                        for attempt in range(1, call["count"] + 1)]
            cli = run.report["rows"].get("cli." + name, {}).get("actual", {})
            ok = (case["error"]["simulation"] in value.get("error", "")
                  and trace == expected == cli.get("trace") and MARKER not in json.dumps(value))
            run.row("editor." + name, "PASS" if ok else "FAIL", actual=value,
                    expectedTrace=expected, expectedError=case["error"]["simulation"])
        else:
            ok = bool(value.get("reply") and response_matches(value["reply"], case["expect"]["response"])
                      and run.report["rows"]["editor.suite." + case["flow"]]["status"] == "PASS")
            run.row("editor." + name, "PASS" if ok else "FAIL", actual=value,
                    expected=case["expect"], callsEvidence="TestSuite (no raw trace API)")


def static_capabilities(run, boxer, fixtures, engine):
    sources = ROOT / "contracts/composition/testdata/targets"
    decisions = {"handler": {"kong": (4, "spec.onError.jq"), "go": (0, "")},
                 "extra": {"kong": (4, "inputs.body"), "go": (0, "")},
                 "repeated": {"kong": (4, "endpoint.path"), "go": (4, "")}}
    env = ROOT / "docs/composition/examples/environment.yaml"
    for name, targets in decisions.items():
        for target, (code, message) in targets.items():
            out = run.cache / f"capability-{name}-{target}"
            args = [boxer, "generate", target, sources / (name + ".yaml"), "--env", env, "--out", out]
            if target == "go":
                args += ["--module", "example.invalid/qa"]
            result = run.command(args, check=False)
            ok = result.returncode == code and message in result.stderr and (out.exists() == (code == 0))
            run.row(f"capability.{name}.{target}", "PASS" if ok else "FAIL",
                    expectedExit=code, actualExit=result.returncode, outputExists=out.exists(), diagnostic=result.stderr)
    # Same invalid jq in source and the installed Kong declarative configuration.
    flow = deepcopy(fixtures.flows["overview"])
    next(n for n in flow["spec"]["nodes"] if n["id"] == "compose")["jq"] = "["
    source = run.work / "fixtures" / "invalid-jq.json"
    write_json(source, flow)
    run.report["fixtures"][source.name] = digest(source)
    for target in ("kong", "go"):
        out = run.cache / f"invalid-{target}"
        args = [boxer, "generate", target, source, "--env", fixtures.env, "--out", out]
        if target == "go":
            args += ["--module", "example.invalid/qa"]
        result = run.command(args, check=False)
        run.row(f"capability.invalid-jq.{target}", "PASS" if result.returncode == 2 and not out.exists() else "FAIL",
                actualExit=result.returncode, diagnostic=result.stderr, outputExists=out.exists())
    if engine:
        jobs = [{"id": "invalid-jq", "flow": str(source), "env": str(fixtures.env),
                 "suite": str(fixtures.suites["overview"]), "caseName": "active-only"}]
        path = run.work / "invalid-jq-wasm-job.json"
        write_json(path, jobs)
        result = run.command(["node", HERE / "editor.mjs", engine, ROOT / "frontend/b1/engine/index.ts", path])
        value = json.loads(result.stdout)
        run.row("capability.invalid-jq.editor", "PASS" if "error" in value else "FAIL", actual=value)


def verify_live(run, case, actual, row_name):
    response = actual["response"]
    raw = response["body"]
    try:
        body = json.loads(raw)
    except (TypeError, ValueError):
        body = raw
    calls = actual["receipts"].get("calls") or []
    wanted = Counter({(r["node"], r["service"], r["method"], r["path"]): r["count"] for r in case["routes"]})
    found = Counter((c["node"], c["service"], c["method"], c["path"]) for c in calls)
    issues = []
    if found != wanted or actual["receipts"].get("pending") != 0 or any(c["caseId"] != case["name"] for c in calls):
        issues.append("call set/count or receipt group mismatch")
    if any(c["credentialsForwarded"] for c in calls):
        issues.append("unexpected forwarded credential")
    if case.get("requestBody") and any(c.get("body") != case["requestBody"] for c in calls if c["node"] == "service_response"):
        issues.append("forwarded order body mismatch")
    if MARKER in json.dumps(actual):
        issues.append("synthetic marker leaked")
    if "error" in case:
        # Each runtime generates its own request ID. Validate it separately.
        actual["errorBody"] = ({k: v for k, v in body.items() if k != "requestId"}
                               if isinstance(body, dict) else raw)
        expected = case["error"]["http"]
        ok = (isinstance(body, dict) and isinstance(body.get("requestId"), str) and body["requestId"]
              and response_matches({**response, "body": body}, {
                  "status": expected["status"], "headers": {"Content-Type": "application/json"},
                  "body": {"code": expected["code"], "requestId": body["requestId"]}}))
    else:
        expected = case["expect"]["response"]
        ok = response_matches({**response, "body": body}, expected)
    if not ok:
        issues.append("response differs from fixed expectation")
    run.row(row_name, "FAIL" if issues else "PASS", expected=expected, expectedCalls=case["expect"].get("calls"),
            actual=actual, issues=issues)


class HostMocks:
    def __init__(self):
        self.condition = threading.Condition()
        self.servers = []
        self.case = None
        self.calls = []
        self.active = 0

    @contextmanager
    def start(self):
        try:
            for service in PORTS:
                server = ThreadingHTTPServer(("127.0.0.1", 0), MockHandler)
                server.service = service
                server.mocks = self
                thread = threading.Thread(target=server.serve_forever, kwargs={"poll_interval": 0.05}, daemon=True)
                thread.start()
                self.servers.append((server, thread))
            yield {s.service: f"http://127.0.0.1:{s.server_port}" for s, _ in self.servers if s.service != "original"}
        finally:
            for server, thread in self.servers:
                server.shutdown()
                thread.join()
                server.server_close()

    def select(self, case):
        with self.condition:
            require(self.condition.wait_for(lambda: self.active == 0, timeout=3), "previous Mock did not drain")
            self.case, self.calls = case, []

    def receipt(self):
        with self.condition:
            self.condition.wait_for(lambda: self.active == 0, timeout=3)
            return {"calls": list(self.calls), "pending": self.active, "caseId": self.case["name"]}


class MockHandler(BaseHTTPRequestHandler):
    def respond(self):
        mocks = self.server.mocks
        raw = self.rfile.read(int(self.headers.get("Content-Length", "0")))
        try:
            body = json.loads(raw) if raw else None
        except ValueError:
            body = "<invalid JSON>"
        with mocks.condition:
            case = mocks.case
            route = next((r for r in case["routes"] if
                          (r["service"], r["method"], r["path"]) == (self.server.service, self.command, self.path)), None)
            node = route["node"] if route else "unexpected"
            count = sum(c["service"] == self.server.service and c["method"] == self.command and c["path"] == self.path
                        for c in mocks.calls)
            mocks.calls.append({"caseId": case["name"], "node": node, "service": self.server.service,
                                "method": self.command, "path": self.path, "attempt": count + 1, "body": body,
                                "credentialsForwarded": any(self.headers.get(h) for h in ("Authorization", "Cookie", "X-Api-Key"))})
            mocks.active += 1
        try:
            reply = route["replies"][count] if route and count < len(route["replies"]) else {"status": 404, "body": {"error": "unexpected mock call"}}
            time.sleep(reply.get("delayMs", 0) / 1000)
            data = json.dumps(reply["body"]).encode()
            self.send_response(reply["status"])
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
        except (BrokenPipeError, ConnectionResetError):
            pass
        finally:
            with mocks.condition:
                mocks.active -= 1
                mocks.condition.notify_all()

    do_GET = respond
    do_POST = respond

    def log_message(self, *_):
        pass


@contextmanager
def go_server(run, binary):
    stdout = run.work / "go-server.stdout"
    stderr = run.work / "go-server.stderr"
    with stdout.open("w") as out, stderr.open("w") as err:
        proc = subprocess.Popen([str(binary), "-addr", "127.0.0.1:0"], cwd=binary.parent,
                                stdout=out, stderr=err, env=run.env)
        try:
            deadline = time.monotonic() + 15
            while time.monotonic() < deadline:
                require(proc.poll() is None, "generated Go service exited")
                first = stdout.read_text().splitlines()
                if first:
                    match = re.fullmatch(r"127\.0\.0\.1:(\d+)", first[0])
                    require(match, "generated Go service did not bind loopback")
                    yield int(match[1])
                    return
                time.sleep(0.05)
            raise RuntimeError("generated Go service startup timeout")
        finally:
            if proc.poll() is None:
                proc.terminate()
                try:
                    proc.wait(timeout=5)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait()
    if MARKER in stdout.read_text() + stderr.read_text():
        run.row("go.log-mask", "FAIL", reason="synthetic marker found in server log")
        for path in (stdout, stderr):
            path.write_text(path.read_text().replace(MARKER, "[masked]"))
    else:
        run.row("go.log-mask", "PASS")


def run_go(run, boxer, fixtures):
    mocks = HostMocks()
    with mocks.start() as bindings:
        env = run.work / "fixtures" / "go-env.json"
        write_json(env, environment(bindings))
        run.report["fixtures"][env.name] = digest(env)
        module = run.cache / "generated-go"
        run.command([boxer, "generate", "go", *fixtures.sources.values(), "--env", env,
                     "--module", "example.invalid/distribution-qa", "--out", module])
        server = module / "server"
        run.command(["go", "build", "-trimpath", "-buildvcs=false", "-o", server, "./cmd/server"], cwd=module, timeout=300)
        run.report["artifacts"]["generatedGo"] = {"sha256": digest(server)}
        with go_server(run, server) as port:
            for name, case in fixtures.live.items():
                if name == "original":
                    continue
                mocks.select(case)
                conn = HTTPConnection("127.0.0.1", port, timeout=10)
                try:
                    headers = {"Content-Type": "application/json", "X-Request-Id": name,
                               "Authorization": "Bearer " + MARKER, "Cookie": "sentinel=" + MARKER, "X-Api-Key": MARKER}
                    body = json.dumps(case["requestBody"]) if "requestBody" in case else None
                    conn.request(case["request"]["method"], case["request"]["path"], body=body, headers=headers)
                    response = conn.getresponse()
                    actual = {"status": response.status, "headers": dict(response.getheaders()), "body": response.read().decode()}
                finally:
                    conn.close()
                verify_live(run, case, {"response": actual, "receipts": mocks.receipt()}, "go." + name)


def worker_settings(worker):
    return {"BOXER_JQ_WORKER": worker[1],
            "KONG_NGINX_MAIN_ENV": "BOXER_AGGREGATE_SERVICES; env BOXER_JQ_WORKER"}


def kong_phase(run, docker, image, inputs, fixtures, label, phase, plugin=None, native=(), worker=None):
    env = {"KONG_DATABASE": "off", "KONG_PREFIX": "/qa-prefix", "TMPDIR": "/tmp",
           "KONG_DECLARATIVE_CONFIG": "/qa/" + ("active.json" if plugin else "baseline.json"),
           "KONG_PLUGINS": "bundled,boxer" if plugin else "bundled",
           "KONG_NGINX_HTTP_INCLUDE": "/qa/mock.conf", "KONG_NGINX_MAIN_ENV": "BOXER_AGGREGATE_SERVICES",
           "BOXER_AGGREGATE_SERVICES": json.dumps(fixtures.bindings, separators=(",", ":")),
           "KONG_NGINX_WORKER_PROCESSES": "1", "KONG_ANONYMOUS_REPORTS": "off", "KONG_LOG_LEVEL": "notice",
           "KONG_PROXY_LISTEN": "127.0.0.1:8000", "KONG_ADMIN_LISTEN": "127.0.0.1:8001",
           "KONG_ADMIN_GUI_LISTEN": "off", "KONG_STATUS_LISTEN": "off"}
    mounts = docker.directories(label) + [(inputs, "/qa", True)]
    if plugin:
        mounts += [(plugin, "/qa-plugin", True), *native]
        env["KONG_LUA_PACKAGE_PATH"] = "/qa-plugin/?.lua;;"
        if worker:
            mounts.append(worker[0])
            env.update(worker_settings(worker))
    script = """trap 'kong stop >/dev/null 2>&1 || true' EXIT
kong start
resty /qa/probe.lua """ + shlex.quote(phase)
    result = docker.execute(label, image, mounts, script, env, timeout=150)
    logs = run.docker / label / "prefix/logs/error.log"
    error_log = logs.read_text(errors="replace") if logs.is_file() else ""
    output = result.stdout + result.stderr + error_log
    run.row(f"{label}.log-mask", "PASS" if MARKER not in output else "FAIL")
    if error_log:
        (run.work / (label + "-kong-error.log")).write_text(error_log.replace(MARKER, "[masked]"))
    observed = [json.loads(line.removeprefix("QA_RESULT ")) for line in result.stdout.splitlines() if line.startswith("QA_RESULT ")]
    for item in observed:
        value = item["value"]
        if item["kind"] == "inventory":
            installed = value["phase"] == "installed"
            enabled = (value.get("enabled") or {}).get("enabled_plugins", [])
            if isinstance(enabled, dict):
                enabled = [k for k, v in enabled.items() if v]
            instances = Counter(value.get("instances") or [])
            expected_instances = Counter({"response-transformer": 1, **({"boxer": len(fixtures.flows)} if installed else {})})
            source = value.get("source") or {}
            if installed:
                evidence = plugin_evidence(plugin)
                path_ok = (source.get("handler") == "@/qa-plugin/kong/plugins/boxer/handler.lua"
                           and source.get("schema") == "@/qa-plugin/kong/plugins/boxer/schema.lua"
                           and source.get("version") == evidence["version"]
                           and source.get("worker") == (worker[1] if worker else None)
                           and source.get("aggregateEnv") is True
                           and {"nodes", "mode", "plan", "plan_hash"}.issubset(value["schemaFields"]))
                enabled_ok = "boxer" in enabled and "boxer-jq" not in enabled and value["schema"] == 200
            else:
                # Detached still has Boxer available until the process is restarted without the mount.
                detached = value["phase"] == "detached"
                path_ok = detached or not any(source.get(k) for k in ("handler", "schema", "worker"))
                enabled_ok = detached or ("boxer" not in enabled and "boxer-jq" not in enabled and value["schema"] == 404)
            ok = (path_ok and enabled_ok and value["bundledSchema"] == 200 and value["pluginsStatus"] == 200
                  and value["enabledStatus"] == 200 and instances == expected_instances and "response-transformer" in enabled)
            run.row(f"{label}.{value['phase']}.inventory", "PASS" if ok else "FAIL", actual=value)
        elif item["kind"] == "case":
            name = value["caseId"]
            verify_live(run, fixtures.live[name], value, f"{label}.{value['phase']}.{name}")
        elif item["kind"] == "invalid-jq":
            run.row(f"{label}.invalid-jq", "PASS" if value["status"] == 400 else "FAIL", actual=value)
        elif item["kind"] == "detach":
            run.row(f"{label}.detach", "PASS" if value["status"] == 201 else "FAIL", actual=value)
    require(result.returncode == 0, f"Kong phase {phase} exited {result.returncode}")
    required = 2 if phase != "installed" else 6 + len(fixtures.cases)
    require(len(observed) == required, f"missing Kong observations: got {len(observed)}, expected {required}")


def verify_package(run, docker, image, inputs, fixtures, name, plugin, native, worker=None):
    run.attempt(name + ".traffic", lambda: kong_phase(run, docker, image, inputs, fixtures,
                name + "-traffic", "installed", plugin, native, worker))
    # The only installed tree belongs to this run. Remove it after detaching and
    # re-create a bundled-only process from the original image, without the mount.
    require(plugin.is_relative_to(run.docker), "refusing to remove package outside run")
    if docker.clean:
        directory = run.docker / "rock-install" if name == "rock" else plugin
        shutil.rmtree(directory)
        run.row(name + ".remove-tree", "PASS", removed=str(directory))
    else:
        run.row(name + ".remove-tree", "BLOCKED", reason="container cleanup incomplete")
        return
    run.attempt(name + ".removed", lambda: kong_phase(run, docker, image, inputs, fixtures,
                name + "-removed", "removed"))


def remove_disposable(path):
    safe_root(path)
    require(path.is_relative_to(QA), "cleanup target outside QA")
    # Go's extracted module directories default to read-only. Change permissions
    # only on the unique scratch tree that is already approved for removal.
    for directory, _, _ in os.walk(path, followlinks=False):
        root = Path(directory)
        if not root.is_symlink():
            root.chmod(root.stat().st_mode | 0o700)
    shutil.rmtree(path)


def finish(run, docker):
    if docker:
        leftover = docker.cmd("ps", "-aq", "--filter", "label=boxer.dist.qa.run=" + run.id, check=False, timeout=15)
        clean = docker.clean and leftover.returncode == 0 and not leftover.stdout.strip()
    else:
        clean = True
    run.report["cleanup"] = {"containersRemoved": clean}
    if clean:
        for path in (run.docker, run.cache):
            try:
                remove_disposable(path)
                run.report["cleanup"][str(path)] = "removed"
            except OSError as exc:
                (path / "DELETED_SAFE.md").write_text(
                    f"Boxer F1-03/F7-01 {run.id}\nOnly this run's disposable files. "
                    "Recheck mounts, then remove this directory.\n")
                run.report["cleanup"][str(path)] = str(exc)
    else:
        (run.docker / "KEEP.md").write_text(
            f"Boxer F1-03/F7-01 {run.id}\nRecheck the run-labeled containers and binds before removal.\n")
    (run.work / "KEEP.md").write_text(
        f"Boxer F1-03/F7-01 {run.id}\nKeep the artifact checksums, fixtures and acceptance evidence; "
        "review when the candidate is replaced.\n")
    rows = run.report["rows"]
    def verdict(names):
        states = [r["status"] for n, r in rows.items() if any(n.startswith(prefix) for prefix in names)]
        return "FAIL" if "FAIL" in states else "BLOCKED" if not states or "BLOCKED" in states else "PASS"
    run.report["V03"] = verdict(("tar.", "rock.", "tar-", "rock-", "kong.", "baseline.", "parity.runner"))
    run.report["V12"] = "NOT_RUN" if run.report["v03Only"] else verdict(
        ("cli.", "editor.", "wasm.", "go.", "capability.", "parity.", "kong.", "tar-traffic."))
    run.report["finishedUTC"] = datetime.now(timezone.utc).isoformat()
    result = run.work / "result.json"
    result.write_text(json.dumps(run.report, indent=2, ensure_ascii=False).replace(MARKER, "[masked]") + "\n")
    print(f"V03={run.report['V03']} V12={run.report['V12']} evidence={result}", flush=True)
    return 0 if run.report["V03"] == "PASS" and run.report["V12"] in ("PASS", "NOT_RUN") and clean else 1


def execute(run, args):
    docker = None
    try:
        run.tools()
        tar = run.attempt("tar.integrity", lambda: run.install_tar(args.tar))
        docker = run.attempt("kong.docker", lambda: Docker(run, args.context))
        image, native, ready, rock, worker = None, [], False, None, None
        if docker:
            image = run.attempt("kong.image", lambda: docker.image(args.image))
        if tar and image:
            if args.worker_dir:
                worker = run.attempt("tar.worker-integrity", lambda: stage_worker(run, args.worker_dir, docker.arch))
                raw = run.attempt("tar.worker-preflight", lambda: docker.preflight("worker-preflight", image, tar, worker=worker)) if worker else None
                raw_label = "tar.worker-preflight"
            else:
                raw = run.attempt("tar.raw-preflight", lambda: docker.preflight("raw-preflight", image, tar))
                raw_label = "tar.raw-preflight"
            if raw:
                raw_output = raw.stdout + raw.stderr
                ready = raw.returncode == 0
                run.row(raw_label, "PASS" if ready else "BLOCKED", exit=raw.returncode, actual=raw_output)
                if not args.worker_dir and not ready and args.native_libs_from and "Missing /usr/local/kong/lib/libjq.so.1" in raw_output:
                    supplied = run.attempt("tar.native-libraries", lambda: docker.native_libraries(args.native_libs_from, raw_output))
                    if supplied:
                        native = supplied
                        trial = run.attempt("tar.supplemented-preflight",
                                            lambda: docker.preflight("supplemented-preflight", image, tar, native))
                        if trial:
                            ready = trial.returncode == 0
                            run.row("tar.supplemented-preflight", "PASS" if ready else "BLOCKED",
                                    exit=trial.returncode, actual=trial.stdout + trial.stderr)
            if args.rock and ready:
                rock = run.attempt("rock.integrity", lambda: docker.install_rock(
                    args.rock, docker.image(args.rock_installer) if args.rock_installer else image, tar))
                if rock:
                    result = run.attempt("rock.preflight", lambda: docker.preflight("rock-preflight", image, rock, native, worker))
                    if result:
                        run.row("rock.preflight", "PASS" if result.returncode == 0 else "BLOCKED", exit=result.returncode)
                        if result.returncode:
                            rock = None
                    else:
                        rock = None
            else:
                run.row("rock.integrity", "BLOCKED", reason="no rock artifact supplied or preflight unavailable")
        else:
            run.row("tar.raw-preflight", "BLOCKED", reason="tar or local base image unavailable")
            run.row("rock.integrity", "BLOCKED", reason="tar/base preconditions unavailable")
        run.attempt("cli.dependencies", lambda: seed_go(run, args.modules_from))
        fixtures = run.attempt("cli.fixtures", lambda: Fixtures(run))
        boxer = run.attempt("cli.build", lambda: build_cli(run))
        if boxer and fixtures:
            inputs = run.attempt("kong.generate", lambda: fixtures.make_kong(run, boxer))
            if ready and inputs and plugin_evidence(tar)["matchesCheckout"] and plugin_evidence(tar)["branchCapability"]:
                run.attempt("baseline.runtime", lambda: kong_phase(run, docker, image, inputs, fixtures,
                            "baseline", "baseline"))
                if rock:
                    run.attempt("rock.runtime", lambda: verify_package(run, docker, image, inputs, fixtures, "rock", rock, native, worker))
                run.attempt("tar.runtime", lambda: verify_package(run, docker, image, inputs, fixtures, "tar", tar, native, worker))
            else:
                run.row("kong.traffic", "BLOCKED", reason="preflight, matching source/branch-capable artifact or generated config unavailable")
            if not args.v03_only:
                run.attempt("cli.simulate", lambda: simulate_cli(run, boxer, fixtures))
                engine = run.attempt("wasm.build", lambda: build_editor(run))
                if engine:
                    run.attempt("editor.simulate", lambda: simulate_editor(run, engine, fixtures))
                run.attempt("capability.generators", lambda: static_capabilities(run, boxer, fixtures, engine))
                run.attempt("go.runtime", lambda: run_go(run, boxer, fixtures))
                for name, case in fixtures.cases.items():
                    kong = run.report["rows"].get("tar-traffic.installed." + name)
                    go = run.report["rows"].get("go." + name)
                    if kong and go:
                        kstatus = kong["actual"]["response"]["status"]
                        gstatus = go["actual"]["response"]["status"]
                        if kstatus != gstatus or kong["actual"].get("errorBody") != go["actual"].get("errorBody"):
                            run.row("parity." + name, "FAIL", reason="HTTP status or error contract differs",
                                    kongStatus=kstatus, goStatus=gstatus)
                        else:
                            related = [kong, go, run.report["rows"].get("cli." + name),
                                       run.report["rows"].get("editor." + name)]
                            statuses = [r["status"] if r else "BLOCKED" for r in related]
                            run.row("parity." + name, "FAIL" if "FAIL" in statuses else
                                    "PASS" if all(s == "PASS" for s in statuses) else "BLOCKED")
                    else:
                        run.row("parity." + name, "BLOCKED", reason="missing live result")
        else:
            for name in ("kong.traffic", "editor.simulate", "go.runtime", "parity.all"):
                run.row(name, "BLOCKED", reason="CLI or fixtures unavailable")
    except Exception as exc:
        run.row("parity.runner", "FAIL", reason=str(exc))
    finally:
        exit_code = finish(run, docker)
    return exit_code


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tar", required=True, type=Path, help="existing tar.gz and .sha256 sidecar")
    parser.add_argument("--rock", type=Path, help="optional matching .rock and .sha256 sidecar")
    parser.add_argument("--image", default="kong:3.9.1", help="locally cached Kong base")
    parser.add_argument("--rock-installer", help="cached LuaRocks/unzip image for installation only")
    parser.add_argument("--context", help="local Docker context")
    parser.add_argument("--native-libs-from", help="optional cached native dependency donor (legacy tar only)")
    parser.add_argument("--modules-from", type=Path, help="read-only Go module proxy source (cache/download)")
    parser.add_argument("--worker-dir", type=Path, help="unpacked protocol-1 worker with SHA256SUMS and dependencies.txt")
    parser.add_argument("--v03-only", action="store_true", help="run package, Kong and removal checks; skip V12 replay")
    args = parser.parse_args()
    if args.worker_dir and args.native_libs_from:
        parser.error("choose protocol-1 worker or legacy library donor")
    def stop(signum, _):
        raise SystemExit(128 + signum)
    signal.signal(signal.SIGTERM, stop)
    return execute(Run(args), args)


if __name__ == "__main__":
    sys.exit(main())
