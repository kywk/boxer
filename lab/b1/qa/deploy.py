#!/usr/bin/env python3
"""B1 P0: isolated Gateway, two fixture instances and counted synthetic upstreams."""

import argparse
from contextlib import contextmanager
from datetime import datetime, timezone
import http.client
import json
import os
from pathlib import Path
import secrets
import signal
import socket
import subprocess
import time
import uuid

HERE = Path(__file__).resolve().parent
KONG_IMAGE = "kong/kong-gateway:3.10.0.0"
POSTGRES_IMAGE = "postgres:16.11-alpine"
ZERO = {"customer": 0, "policies": 0, "original": 0, "retry": 0}
CUSTOMER = {"id": "C001", "name": "Alice"}
POLICIES = {"items": [{"id": "P001", "active": True}, {"id": "P002", "active": False}]}


def log(event, **fields):
    print(json.dumps({"time": datetime.now(timezone.utc).isoformat(timespec="seconds"),
                      "event": event, **fields}, ensure_ascii=False), flush=True)


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def request(port, path, data=None, *, method=None, headers=None):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        body = None if data is None else json.dumps(data)
        conn.request(method or ("GET" if data is None else "POST"), path, body,
                     {"Content-Type": "application/json", **(headers or {})})
        response = conn.getresponse()
        raw = response.read()
        try:
            payload = json.loads(raw)
        except (ValueError, UnicodeDecodeError):
            payload = raw.decode("utf-8", errors="replace")
        return response.status, payload, response.getheader("Content-Type", "")
    finally:
        conn.close()


def wait(check, label, timeout=60):
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        try:
            if check():
                return
        except (OSError, http.client.HTTPException):
            pass
        time.sleep(.5)
    raise RuntimeError(f"timeout: {label}")


class Lab:
    def __init__(self, args):
        self.args = args
        self.run = "boxer-b1-qa-" + uuid.uuid4().hex[:12]
        self.network = None
        self.containers = {}
        self.ports = {}
        self.env = os.environ.copy()
        self.env["POSTGRES_PASSWORD"] = self.env["KONG_PG_PASSWORD"] = secrets.token_hex(24)
        self.context = subprocess.check_output(["docker", "context", "show"], text=True).strip()
        self.cli = ["docker", "--context", self.context]

    def docker(self, *args):
        return subprocess.check_output([*self.cli, *args], env=self.env, text=True,
                                       timeout=120).strip()

    @contextmanager
    def environment(self):
        log("preflight", run=self.run, context=self.context,
            server=self.docker("version", "--format", "{{.Server.Version}} {{.Server.Os}}/{{.Server.Arch}}"),
            images={image: self.docker("image", "inspect", "--format", "{{.Id}} {{.Os}}/{{.Architecture}}", image)
                    for image in (self.args.kong_image, self.args.postgres_image)},
            license_supplied=bool(self.env.get("KONG_LICENSE_DATA")))
        self.network = self.docker("network", "create", "--driver", "bridge", "--label",
                                   f"org.boxer.b1.qa={self.run}", self.run)
        try:
            log("network", run=self.run, id=self.network, driver="bridge", published_host="127.0.0.1")
            yield
        finally:
            # Targets are IDs returned by create, and the network is from this run.
            signal.signal(signal.SIGINT, signal.SIG_IGN)
            signal.signal(signal.SIGTERM, signal.SIG_IGN)
            failed = []
            for cid in reversed(list(self.containers.values())):
                try:
                    self.docker("rm", "--force", "--volumes", cid)
                except (subprocess.SubprocessError, OSError):
                    failed.append(cid)
            try:
                self.docker("network", "rm", self.network)
            except (subprocess.SubprocessError, OSError):
                failed.append(self.network)
            log("cleanup", run=self.run, containers=list(self.containers.values()),
                network=self.network, failed=failed)
            require(not failed, f"cleanup failed: {failed}")

    def start(self, name, image, *options, publish=None, command=()):
        bindings = []
        for port, host_port in (publish or {}).items():
            bindings.extend(("-p", f"127.0.0.1:{host_port or ''}:{port}"))
        cid = self.docker("create", "--pull=never", "--network", self.network,
                          "--name", f"{self.run}-{name}", "--network-alias", name,
                          "--label", f"org.boxer.b1.qa={self.run}", *bindings,
                          *options, image, *command)
        self.containers[name] = cid
        self.docker("start", cid)
        for port in publish or {}:
            address = self.docker("port", cid, f"{port}/tcp")
            host, host_port = address.rsplit(":", 1)
            require(host == "127.0.0.1", f"unexpected port binding: {address}")
            self.ports[name, port] = int(host_port)
        log("container", name=name, id=cid,
            ports={str(port): self.url(name, port) for port in publish or {}})
        return cid

    def url(self, name, port):
        return f"http://127.0.0.1:{self.ports[name, port]}"

    def call(self, name, port, path, *args, **kwargs):
        return request(self.ports[name, port], path, *args, **kwargs)

    def api(self, path, data=None, *, status=200):
        actual, body, _ = self.call("gateway", 8001, path, data)
        require(actual == status, f"Admin {path}: expected {status}, got {actual}")
        return body

    def counts(self):
        actual, body, _ = self.call("upstreams", 8083, "/counts")
        require(actual == 200, f"counts HTTP {actual}")
        return body

    def reset(self):
        status, _, _ = self.call("upstreams", 8083, "/reset", method="POST")
        require(status == 204 and self.counts() == ZERO, "reset failed")

    def boot(self):
        upstreams = self.start("upstreams", self.args.kong_image,
                   "--network-alias", "customer-api", "--network-alias", "policy-api",
                   "--network-alias", "original-upstream",
                   "-v", f"{HERE}/upstreams.conf:/tmp/b1-upstreams.conf:ro",
                   "--entrypoint", "/usr/local/openresty/nginx/sbin/nginx",
                   publish={8080: None, 8081: None, 8082: None, 8083: None},
                   command=("-p", "/tmp/", "-c", "/tmp/b1-upstreams.conf", "-g", "daemon off;"))
        wait(lambda: self.counts() == ZERO, "upstreams")
        log("lua_runtime", version=self.docker("exec", upstreams, "resty", "-e",
                                                'print(ngx.config.nginx_version, " ", jit.version, " cjson ", require("cjson")._VERSION)'))
        db = self.start("db", self.args.postgres_image, "-e", "POSTGRES_USER=kong", "-e", "POSTGRES_PASSWORD")
        wait(lambda: subprocess.run([*self.cli, "exec", db, "pg_isready", "-q", "-U", "kong", "-h", "127.0.0.1"],
                                    env=self.env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0,
             "postgres")
        options = ["-e", "KONG_DATABASE=postgres", "-e", "KONG_PG_HOST=db", "-e", "KONG_PG_PASSWORD",
                   "-e", "KONG_PG_USER=kong", "-e", "KONG_ANONYMOUS_REPORTS=off",
                   "-e", "KONG_NGINX_WORKER_PROCESSES=1", "-e", "KONG_PLUGINS=bundled"]
        if self.env.get("KONG_LICENSE_DATA"):
            options += ["-e", "KONG_LICENSE_DATA"]
        migration = self.start("migration", self.args.kong_image, *options, command=("kong", "migrations", "bootstrap"))
        require(self.docker("wait", migration) == "0", "Kong migrations failed")

        # Kong Manager needs the actual host-side Admin API URL in its page config.
        # Reserve two distinct loopback ports before configuring the container.
        with socket.socket() as admin_socket, socket.socket() as manager_socket:
            admin_socket.bind(("127.0.0.1", 0))
            manager_socket.bind(("127.0.0.1", 0))
            admin, manager = admin_socket.getsockname()[1], manager_socket.getsockname()[1]
        self.start("gateway", self.args.kong_image, *options,
                   "-e", "KONG_PROXY_LISTEN=0.0.0.0:8000", "-e", "KONG_ADMIN_LISTEN=0.0.0.0:8001",
                   "-e", "KONG_ADMIN_GUI_LISTEN=0.0.0.0:8002",
                   "-e", f"KONG_ADMIN_GUI_API_URL=http://127.0.0.1:{admin}",
                   "-e", f"KONG_ADMIN_GUI_URL=http://127.0.0.1:{manager}",
                   publish={8000: None, 8001: admin, 8002: manager})
        wait(lambda: self.call("gateway", 8001, "/")[0] == 200, "Kong Admin")
        root = self.api("/")
        config = root["configuration"]
        log("gateway", version=root["version"], role=config.get("role"), router=config.get("router_flavor"),
            gui_api=config.get("admin_gui_api_url"), gui_url=config.get("admin_gui_url"))

    def availability(self):
        admin = self.ports["gateway", 8001]
        licenses, data, _ = request(admin, "/licenses")
        license_count = len(data.get("data", [])) if licenses == 200 and isinstance(data, dict) else None
        workspaces, _, _ = request(admin, "/workspaces")
        workspace_create, reply, _ = request(admin, "/workspaces", {"name": "b1-qa"})
        log("enterprise", licenses_http=licenses, license_count=license_count, workspaces_http=workspaces,
            workspace_create_http=workspace_create,
            license_missing=(isinstance(reply, dict) and "license" in str(reply.get("message", "")).lower()),
            jq_schema_http=request(admin, "/schemas/plugins/jq")[0])
        workspace = "b1-qa" if workspace_create == 201 else "default"
        try:
            status, _, content_type = self.call("gateway", 8002, "/")
            log("manager", http=status, content_type=content_type, workspace=workspace)
        except (OSError, http.client.HTTPException) as exc:
            log("manager", http=None, error=type(exc).__name__, workspace=workspace)
        return "/b1-qa" if workspace_create == 201 else ""

    def fixtures(self, scope):
        def create(path, data):
            return self.api(scope + path, data, status=201)

        for name, port, paths in [("customer-api", 8080, ["/customers/C001"]),
                                  ("policy-api", 8081, ["/customers/C001/policies", "/retry"]),
                                  ("original-upstream", 8082, ["/b1/original"])]:
            service = create("/services", {"name": name, "url": f"http://{name}:{port}", "retries": 0})
            create(f"/services/{service['id']}/routes", {"name": name, "paths": paths, "strip_path": False})

        # Separate routes and plugins make the fixtures suitable for instance handoff.
        instances = []
        for name in ("a", "b"):
            path = f"/b1/{name}"
            route = create("/routes", {"name": f"b1-{name}", "paths": [path]})
            config = {"status_code": 200, "content_type": "application/json", "body": json.dumps({"fixture": name})}
            plugin = create(f"/routes/{route['id']}/plugins", {"name": "request-termination", "config": config})
            saved = self.api(f"{scope}/plugins/{plugin['id']}")
            require(saved["route"]["id"] == route["id"] and saved["enabled"] and
                    all(saved["config"].get(k) == v for k, v in config.items()), "instance readback mismatch")
            instances.append({"route": route["id"], "plugin": plugin["id"], "path": path, "body": {"fixture": name}})
        require(instances[0]["plugin"] != instances[1]["plugin"], "duplicate plugin instance")
        log("instances", workspace=scope.strip("/") or "default", instances=instances)
        return instances

    def verify(self, instances):
        def proxy(path, *args, **kwargs):
            status, body, _ = self.call("gateway", 8000, path, *args, **kwargs)
            return status, body

        before = self.counts()
        require(before == ZERO, f"initial counters: {before}")
        for instance in instances:
            # Traditional routing/plugin changes propagate asynchronously. These
            # service-less paths can be probed without contacting an upstream.
            attempts = []

            def fixture_ready():
                result = proxy(instance["path"])
                attempts.append(result)
                return result == (200, instance["body"])

            try:
                wait(fixture_ready, instance["path"], timeout=20)
            finally:
                log("fixture_probe", path=instance["path"], attempts=attempts)
        after = self.counts()
        log("zero_call_baseline", before=before, after=after, statuses=[200, 200])
        require(after == ZERO, f"unexpected upstream calls: {after}")

        data = {"synthetic": True}
        status, body = proxy("/b1/original?sample=1", data, headers={"X-B1-Marker": "qa"})
        expected = {"upstream": True, "customerId": "C001", "method": "POST", "uri": "/b1/original?sample=1",
                    "body": json.dumps(data), "marker": "qa"}
        counts = self.counts()
        log("original", http=status, response=body, counts=counts)
        require(status == 200 and body == expected and counts == {**ZERO, "original": 1}, "original proxy mismatch")
        require(proxy("/customers/C001") == (200, CUSTOMER), "customer fixture mismatch")
        require(proxy("/customers/C001/policies") == (200, POLICIES), "policies fixture mismatch")
        counts = self.counts()
        log("synthetic_services", customer=CUSTOMER, policies=POLICIES, counts=counts)
        require(counts == {**ZERO, "customer": 1, "policies": 1, "original": 1}, "service counts mismatch")

        self.reset()
        statuses = []
        for attempt, expected_status in enumerate((503, 503, 200, 200), 1):
            status, body = proxy("/retry")
            statuses.append(status)
            require(status == expected_status and body == (
                POLICIES if status == 200 else {"error": "synthetic unavailable", "attempt": attempt}),
                    f"retry attempt {attempt}: {status}, {body}")
        counts = self.counts()
        log("retry_sequence", statuses=statuses, counts=counts)
        require(counts == {**ZERO, "policies": 4, "retry": 4}, "retry counts mismatch")
        self.reset()
        status, body = proxy("/retry")
        counts = self.counts()
        log("retry_reset", first_http=status, response=body, counts=counts)
        require(status == 503 and body == {"error": "synthetic unavailable", "attempt": 1} and
                counts == {**ZERO, "policies": 1, "retry": 1},
                "retry did not restart")
        self.reset()
        log("ready", run=self.run, counters=self.counts())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--kong-image", default=KONG_IMAGE)
    parser.add_argument("--postgres-image", default=POSTGRES_IMAGE)
    parser.add_argument("--hold", action="store_true", help="keep this run active until Enter or Ctrl+C")
    args = parser.parse_args()

    def terminate(*_):
        raise SystemExit(143)

    signal.signal(signal.SIGTERM, terminate)
    lab = Lab(args)
    with lab.environment():
        lab.boot()
        scope = lab.availability()
        instances = lab.fixtures(scope)
        lab.verify(instances)
        if args.hold:
            try:
                input("Enter to clean up this B1 QA run: ")
            except EOFError:
                pass


if __name__ == "__main__":
    main()
