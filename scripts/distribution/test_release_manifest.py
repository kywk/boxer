#!/usr/bin/env python3
"""One offline intake exercise with disposable files and a test-only key pair."""

import argparse
from contextlib import contextmanager
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile


HERE = Path(__file__).resolve().parent


def json_bytes(value):
    return (json.dumps(value, indent=2) + "\n").encode()


@contextmanager
def replaced(path, content):
    original = path.read_bytes()
    if content is None:
        path.unlink()
    else:
        path.write_bytes(content)
    try:
        yield
    finally:
        path.write_bytes(original)


def exercise(root):
    env = {**os.environ, "TMPDIR": str(root), "TMP": str(root), "TEMP": str(root),
           "PYTHONDONTWRITEBYTECODE": "1", "PYTHONPYCACHEPREFIX": str(root / "pycache"),
           "XDG_CACHE_HOME": str(root / "cache"), "RANDFILE": str(root / "random")}
    bundle = root / "bundle"
    bundle.mkdir()
    receipt_path = root / "receipt.json"
    trust_path = root / "trust.json"
    private_key = root / "test-only.key.pem"
    public_key = root / "test-only.pub.pem"

    def command(args, **kwargs):
        return subprocess.run(args, cwd=root, env=env, capture_output=True, **kwargs)

    def invoke(stage, options, *, failure=None, label=None):
        result = command([sys.executable, "-B", str(HERE / "release_manifest.py"),
                          stage, "--bundle", str(bundle), *options])
        output = result.stdout if result.returncode == 0 else result.stderr
        record = json.loads(output)
        expected = (1, "FAIL") if failure else (0, "PASS")
        actual = (result.returncode, record.get("status"))
        if actual != expected or (failure and record.get("code") != failure):
            raise AssertionError(f"{stage} {label or ''}: expected {expected}/{failure}, got {record}")
        print(f"PASS {label or stage}" + (f" ({failure})" if failure else ""))

    receipt = json.loads((HERE / "receipt.example.json").read_bytes())
    receipt.update(release="test-only-candidate", sourceCommit="1" * 40, signerId="test-only")
    refs = []
    for item in receipt["artifacts"]:
        item.update(version="test-only", reviewResult="PASS")
        refs.extend([item, *item["evidence"].values()])
    row = receipt["compatibility"][0]
    row.update(kongVersion="3.9.1-test-only", baseImageDigest="sha256:" + "2" * 64,
               libc="test-only", capabilities=["synthetic"], result="PASS")
    refs.append(row["evidence"])
    for ref in refs:
        path = bundle / ref["filename"]
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(("Synthetic test file: " + ref["filename"] + "\n").encode())
    receipt_path.write_bytes(json_bytes(receipt))
    create_args = ["--receipt", str(receipt_path)]
    manifest_path = bundle / "release-manifest.json"
    signature_path = bundle / "release-manifest.json.sig"

    # Incomplete receipts must not produce a manifest.
    evidence = receipt["artifacts"][0]["evidence"]
    sbom = evidence.pop("sbom")
    with replaced(receipt_path, json_bytes(receipt)):
        invoke("create", create_args, failure="missing_fields", label="reject missing SBOM declaration")
    evidence["sbom"] = sbom
    receipt["artifacts"][0]["dependencies"] = ["missing-artifact"]
    with replaced(receipt_path, json_bytes(receipt)):
        invoke("create", create_args, failure="missing_dependency", label="reject missing dependency")
    receipt["artifacts"][0]["dependencies"] = []
    row["result"] = "BLOCKED"
    with replaced(receipt_path, json_bytes(receipt)):
        invoke("create", create_args, failure="unsupported_combination", label="reject unverified compatibility")
    row["result"] = "PASS"
    if manifest_path.exists():
        raise AssertionError("Rejected receipt created a manifest")

    invoke("create", create_args)
    invoke("create", create_args, failure="already_exists", label="reject manifest overwrite")
    for args in (["openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048",
                  "-out", str(private_key)],
                 ["openssl", "pkey", "-in", str(private_key), "-pubout", "-out", str(public_key)]):
        command(args, check=True)
    trust = {"schemaVersion": 1, "signerId": receipt["signerId"],
             "publicKeySha256": hashlib.sha256(public_key.read_bytes()).hexdigest(),
             "revoked": False, "revokedReleases": []}
    trust_path.write_bytes(json_bytes(trust))
    trust_args = ["--public-key", str(public_key), "--trust", str(trust_path)]
    verify_args = [*trust_args, "--expected-release", receipt["release"],
                   "--expected-source-commit", receipt["sourceCommit"]]
    invoke("sign", [*trust_args, "--private-key", str(private_key)])
    invoke("verify", verify_args)

    with replaced(signature_path, None):
        invoke("verify", verify_args, failure="missing_file", label="reject missing signature")
    with replaced(manifest_path, manifest_path.read_bytes() + b" "):
        invoke("verify", verify_args, failure="invalid_signature", label="reject changed manifest bytes")
    artifact = bundle / receipt["artifacts"][0]["filename"]
    with replaced(artifact, b"x" * artifact.stat().st_size):
        invoke("verify", verify_args, failure="digest_mismatch", label="reject changed artifact")
    with replaced(bundle / sbom["filename"], None):
        invoke("verify", verify_args, failure="missing_file", label="reject missing evidence file")
    with replaced(trust_path, json_bytes({**trust, "publicKeySha256": "0" * 64})):
        invoke("verify", verify_args, failure="invalid_trust", label="reject untrusted public key")
    with replaced(trust_path, json_bytes({**trust, "revoked": True})):
        invoke("verify", verify_args, failure="revoked", label="reject revoked signer")
    with replaced(trust_path, json_bytes({**trust, "revokedReleases": [receipt["release"]]})):
        invoke("verify", verify_args, failure="revoked", label="reject revoked release")

    # Even a valid signature from the test key cannot authorize an unknown schema.
    manifest = json.loads(manifest_path.read_bytes())
    unknown = json_bytes({**manifest, "schemaVersion": 2})
    signature = command(["openssl", "dgst", "-sha256", "-sign", str(private_key)],
                        input=unknown, check=True).stdout
    with replaced(manifest_path, unknown), replaced(signature_path, signature):
        invoke("verify", verify_args, failure="unsupported_schema", label="reject signed unknown schema")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--work-dir", type=Path, required=True)
    args = parser.parse_args()
    work_dir = args.work_dir.resolve(strict=True)
    workspace = (Path.home() / "workspace").resolve(strict=True)
    if not work_dir.is_dir() or not work_dir.is_relative_to(workspace):
        parser.error("Test directory must resolve under ~/workspace")
    os.umask(0o077)
    with tempfile.TemporaryDirectory(prefix="f8-", dir=work_dir) as run_dir:
        exercise(Path(run_dir))
    print("PASS offline intake; disposable fixtures and test key removed")


if __name__ == "__main__":
    main()
