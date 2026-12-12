#!/usr/bin/env python3
"""Hybrid CP and two DPs with a disposable shared cluster certificate."""
import os
from pathlib import Path
import subprocess
import tempfile

import smoke as lab


def verify():
    def admin(path, data=None, method=None):
        return lab.api(path, data, node="cp", method=method)

    admin("/routes", {"name": "hello", "paths": ["/hello"]})
    plugin = admin("/routes/hello/plugins", {"name": "boxer", "config": lab.config(lab.PLAN, True)})
    for node in "ab":
        lab.observe(node, "/hello", {"ok": True})
    lab.docker("stop", "-t", "3", lab.containers["b"])
    updated = lab.PLAN.replace('"revision":1', '"revision":2').replace('"ok":true', '"ok":false')
    admin("/plugins/" + plugin["id"], {"config": lab.config(updated, True)}, "PATCH")
    lab.observe("a", "/hello", {"ok": False})
    lab.restart("b")
    lab.observe("b", "/hello", {"ok": False})
    lab.docker("stop", "-t", "3", lab.containers["cp"])
    for node in "ab":
        lab.observe(node, "/hello", {"ok": False})
    lab.require(lab.count() == 0, "unexpected fallback")
    lab.log("Hybrid propagation, restart and CP outage passed")


def certificate(td):
    # Mount a subdirectory. Only this user can traverse the parent on the host.
    certs = Path(td) / "cluster"
    certs.mkdir()
    key = certs / "cluster.key"
    subprocess.run(["openssl", "req", "-new", "-newkey", "rsa:2048", "-nodes",
                    "-x509", "-days", "1", "-subj", "/CN=kong_clustering",
                    "-out", certs / "cluster.crt", "-keyout", key], check=True,
                   stderr=subprocess.PIPE)
    os.chmod(key, 0o444)
    return certs


def main():
    with tempfile.TemporaryDirectory() as td, lab.environment():
        lab.boot(True, hybrid_certs=certificate(td))
        verify()


if __name__ == "__main__":
    main()
