#!/usr/bin/env python3
"""Create and authenticate a Boxer candidate manifest using local files only."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
import sys
import tempfile


MANIFEST = "release-manifest.json"
SIGNATURE = MANIFEST + ".sig"
EVIDENCE = {
    "sbom", "provenance", "licenses", "buildTools", "secretScan",
    "vulnerabilityScan", "testReport", "documentation", "distributionReview",
}
FORMATS = {
    "tar.gz", "tar", "rockspec", "rock", "oci-archive", "dockerfile",
    "helm-chart", "zip", "binary", "json", "yaml",
}
MANAGER_COMPONENTS = {"manager-adapter", "manager-integration", "manager-ui"}


class Rejected(Exception):
    def __init__(self, code, message):
        super().__init__(message)
        self.code = code


def require(condition, message, code="invalid_manifest"):
    if not condition:
        raise Rejected(code, message)


def unique_object(pairs):
    result = {}
    for key, value in pairs:
        require(key not in result, f"Duplicate JSON member: {key}", "invalid_json")
        result[key] = value
    return result


def reject_constant(value):
    raise Rejected("invalid_json", f"Unsupported JSON constant: {value}")


def read_json(raw):
    return json.loads(raw.decode("utf-8"), object_pairs_hook=unique_object,
                      parse_constant=reject_constant)


def fields(value, required, label, optional=()):
    require(isinstance(value, dict), f"{label} must be an object")
    missing = set(required) - value.keys()
    require(not missing, f"{label} missing fields: {', '.join(sorted(missing))}", "missing_fields")
    unknown = value.keys() - set(required) - set(optional)
    require(not unknown, f"{label} unknown fields: {', '.join(sorted(unknown))}")


def strings(value, names, label):
    for name in names:
        item = value[name]
        require(isinstance(item, str) and bool(item.strip()), f"{label}.{name} must be a nonempty string")


def string_list(value, label):
    require(isinstance(value, list), f"{label} must be an array")
    for item in value:
        require(isinstance(item, str) and bool(item.strip()), f"{label} must contain nonempty strings")
    require(len(set(value)) == len(value), f"{label} contains duplicates")
    return set(value)


def sha256(value, label):
    require(isinstance(value, str) and re.fullmatch(r"[0-9a-f]{64}", value),
            f"{label} must be a lowercase SHA-256 digest")


def schema_version(value):
    require(isinstance(value, dict) and type(value.get("schemaVersion")) is int
            and value["schemaVersion"] == 1, "Expected schemaVersion 1", "unsupported_schema")


def manifest_header(raw):
    manifest = read_json(raw)
    schema_version(manifest)
    fields(manifest, {"schemaVersion", "release", "sourceCommit", "signerId",
                      "artifacts", "compatibility"}, "manifest")
    strings(manifest, ("release", "sourceCommit", "signerId"), "manifest")
    require(re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", manifest["release"]),
            "release must be a unique identifier")
    require(re.fullmatch(r"(?:[0-9a-f]{40}|[0-9a-f]{64})", manifest["sourceCommit"])
            and any(c != "0" for c in manifest["sourceCommit"]), "sourceCommit must be a full Git SHA")
    return manifest


def bundle_file(root, name):
    require(isinstance(name, str) and name and "\\" not in name and ":" not in name
            and all(ord(c) >= 32 and ord(c) != 127 for c in name),
            f"Unsafe bundle path: {name!r}", "unsafe_path")
    parts = name.split("/")
    require(all(part not in ("", ".", "..") for part in parts),
            f"Unsafe bundle path: {name!r}", "unsafe_path")
    path = root
    for index, part in enumerate(parts):
        path = path / part
        try:
            info = path.lstat()
        except FileNotFoundError:
            raise Rejected("missing_file", f"Missing bundle file: {name}")
        if index < len(parts) - 1:
            require(stat.S_ISDIR(info.st_mode), f"Unsafe bundle directory: {path}", "unsafe_path")
        else:
            require(stat.S_ISREG(info.st_mode) and info.st_nlink == 1,
                    f"Expected a regular file without links: {name}", "unsafe_path")
    require(info.st_size > 0, f"Empty bundle file: {name}", "missing_file")
    return path


def file_facts(path):
    digest = hashlib.sha256()
    size = 0
    with path.open("rb") as stream:
        for block in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(block)
            size += len(block)
    require(size > 0, f"Empty bundle file: {path}", "missing_file")
    return {"sha256": digest.hexdigest(), "size": size}


def validate_compatibility(rows, artifacts, check_file):
    require(isinstance(rows, list) and rows, "Missing compatibility rows", "missing_fields")
    covered = set()
    for row in rows:
        fields(row, {"kongVersion", "kongEdition", "baseImageDigest", "os", "arch", "libc",
                     "topology", "pluginId", "workerId", "protocol", "capabilities",
                     "result", "artifactIds", "evidence"}, "compatibility row", {"manager"})
        strings(row, ("kongVersion", "kongEdition", "baseImageDigest", "os", "arch",
                      "libc", "topology", "pluginId"), "compatibility")
        require(re.fullmatch(r"sha256:[0-9a-f]{64}", row["baseImageDigest"]),
                "compatibility.baseImageDigest must be digest-pinned")
        require(row["topology"] in ("traditional", "db-less", "hybrid"), "Unknown Kong topology")
        require(row["result"] == "PASS", "Compatibility row requires PASS", "unsupported_combination")
        require(string_list(row["capabilities"], "compatibility.capabilities"),
                "Missing configuration capabilities", "missing_fields")
        ids = string_list(row["artifactIds"], "compatibility.artifactIds")
        require(ids <= artifacts.keys(), "Compatibility references missing artifact IDs", "missing_dependency")
        require(row["pluginId"] in ids, "Compatibility missing plugin ID", "missing_dependency")
        plugin = artifacts[row["pluginId"]]
        platform = f"{row['os']}/{row['arch']}"
        require(plugin["component"] == "boxer" and plugin["platform"] in ("any", platform),
                "Compatibility plugin does not match its platform or component")
        if row["protocol"] == "legacy":
            require(row["workerId"] is None, "Legacy worker must be identified by null workerId")
        else:
            require(type(row["protocol"]) is int and row["protocol"] == 1, "Unknown worker protocol")
            require(isinstance(row["workerId"], str) and row["workerId"] in ids,
                    "Compatibility missing worker ID", "missing_dependency")
            worker = artifacts[row["workerId"]]
            require(row["os"] == "linux" and worker["component"] == "boxer-jq-worker"
                    and worker["platform"] == platform, "Compatibility worker does not match its platform")
        adapters = {key for key in ids if artifacts[key]["component"] in MANAGER_COMPONENTS}
        if adapters or "manager" in row:
            manager = row.get("manager")
            fields(manager, {"build", "adapterId", "managementApiVersion"}, "compatibility.manager")
            strings(manager, ("build", "adapterId", "managementApiVersion"), "compatibility.manager")
            require(adapters == {manager["adapterId"]}, "Missing or mismatched Manager Adapter")
        for key in ids:
            require(set(artifacts[key]["dependencies"]) <= ids,
                    f"Compatibility row missing dependencies of {key}", "missing_dependency")
        check_file(row["evidence"], "compatibility.evidence")
        covered.update(ids)
    require(covered == artifacts.keys(), "Artifacts missing a PASS compatibility row", "unsupported_combination")


def validate_contents(manifest, root, *, creating=False):
    checked = {}

    def check_file(ref, label, *, artifact=False):
        if not artifact:
            fields(ref, {"filename"}, label, {"sha256", "size"})
        name = ref["filename"]
        require(isinstance(name, str), f"{label}.filename must be a string")
        require(name.rsplit("/", 1)[-1].lower() not in (MANIFEST, SIGNATURE),
                f"{label} references the manifest or signature", "unsafe_path")
        if not creating:
            require("sha256" in ref and "size" in ref, f"{label} missing digest or size", "missing_fields")
        if "sha256" in ref:
            sha256(ref["sha256"], label + ".sha256")
        if "size" in ref:
            require(type(ref["size"]) is int and ref["size"] > 0, f"{label}.size must be a positive integer")
        if name not in checked:
            checked[name] = file_facts(bundle_file(root, name))
        actual = checked[name]
        for key in ("sha256", "size"):
            if creating and key not in ref:
                ref[key] = actual[key]
            require(ref[key] == actual[key], f"{label} {key} mismatch: {name}",
                    "digest_mismatch" if key == "sha256" else "size_mismatch")

    entries = manifest["artifacts"]
    require(isinstance(entries, list) and entries, "Missing artifacts", "missing_fields")
    artifacts = {}
    filenames = set()
    for item in entries:
        fields(item, {"id", "component", "version", "format", "platform", "filename",
                      "dependencies", "evidence", "reviewResult"}, "artifact", {"sha256", "size", "ociRef"})
        strings(item, ("id", "component", "version", "format", "platform", "filename"), "artifact")
        key = item["id"]
        require(key not in artifacts, f"Duplicate artifact ID: {key}")
        require(item["filename"] not in filenames, f"Duplicate artifact filename: {item['filename']}")
        require(item["format"] in FORMATS, f"Unknown artifact format: {item['format']}", "unsupported_format")
        require(re.fullmatch(r"(?:any|multi|[A-Za-z0-9._-]+/[A-Za-z0-9._-]+)", item["platform"]),
                f"Invalid artifact platform: {key}")
        if item["format"] == "oci-archive" or "ociRef" in item:
            ref = item.get("ociRef")
            require(item["format"] == "oci-archive" and isinstance(ref, str)
                    and re.fullmatch(r"[^@\s]+@sha256:[0-9a-f]{64}", ref),
                    f"OCI archive requires a digest-pinned reference: {key}")
        require(item["reviewResult"] == "PASS", f"Distribution review requires PASS: {key}", "review_incomplete")
        dependencies = string_list(item["dependencies"], f"{key}.dependencies")
        require(key not in dependencies, f"Self dependency: {key}", "missing_dependency")
        check_file(item, key, artifact=True)
        fields(item["evidence"], EVIDENCE, f"{key}.evidence")
        for kind, ref in item["evidence"].items():
            check_file(ref, f"{key}.evidence.{kind}")
        artifacts[key] = item
        filenames.add(item["filename"])
    for key, item in artifacts.items():
        require(set(item["dependencies"]) <= artifacts.keys(),
                f"Artifact references missing dependencies: {key}", "missing_dependency")
    validate_compatibility(manifest["compatibility"], artifacts, check_file)


def outside_bundle(path, root, label):
    path = path.resolve(strict=True)
    require(path.is_file() and not path.is_relative_to(root),
            f"{label} must be a file outside the bundle", "invalid_trust")
    return path


def trusted_key(args, root, manifest):
    policy = read_json(outside_bundle(args.trust, root, "Trust policy").read_bytes())
    schema_version(policy)
    fields(policy, {"schemaVersion", "signerId", "publicKeySha256", "revoked",
                    "revokedReleases"}, "trust policy")
    strings(policy, ("signerId",), "trust policy")
    sha256(policy["publicKeySha256"], "trust.publicKeySha256")
    require(type(policy["revoked"]) is bool, "trust.revoked must be a boolean", "invalid_trust")
    revoked_releases = string_list(policy["revokedReleases"], "trust.revokedReleases")
    require(manifest["signerId"] == policy["signerId"], "Untrusted signer", "invalid_trust")
    require(not policy["revoked"] and manifest["release"] not in revoked_releases,
            "Revoked signer or release", "revoked")
    key = args.public_key.resolve(strict=True)
    require(key.is_file(), "Missing public key", "invalid_trust")
    require(hashlib.sha256(key.read_bytes()).hexdigest() == policy["publicKeySha256"],
            "Public key fingerprint mismatch", "invalid_trust")
    return key


def openssl(arguments, raw, error_code):
    result = subprocess.run(["openssl", "dgst", "-sha256", *arguments],
                            input=raw, capture_output=True)
    require(result.returncode == 0, "OpenSSL signature operation failed", error_code)
    return result.stdout


def verify_signature(raw, key, signature):
    openssl(["-verify", str(key), "-signature", str(signature)], raw, "invalid_signature")


def write_new(path, data, *, verify=None):
    # Place a complete file atomically, without overwriting an existing candidate.
    with tempfile.NamedTemporaryFile(dir=path.parent, prefix=".manifest-", delete=False) as stream:
        temporary = Path(stream.name)
        try:
            stream.write(data)
            stream.close()
            if verify is not None:
                verify(temporary)
            os.link(temporary, path)
        finally:
            temporary.unlink()


def run(args):
    root = args.bundle.resolve(strict=True)
    require(root.is_dir(), "Bundle must be a directory", "missing_file")
    stage = args.command
    if stage == "create":
        require(not os.path.lexists(root / MANIFEST) and not os.path.lexists(root / SIGNATURE),
                "Candidate already has a manifest or signature", "already_exists")
        manifest = manifest_header(args.receipt.read_bytes())
        validate_contents(manifest, root, creating=True)
        raw = (json.dumps(manifest, indent=2, ensure_ascii=False) + "\n").encode("utf-8")
        write_new(root / MANIFEST, raw)
    else:
        raw = bundle_file(root, MANIFEST).read_bytes()
        manifest = manifest_header(raw)
        key = trusted_key(args, root, manifest)
        if stage == "verify":
            require(manifest["release"] == args.expected_release
                    and manifest["sourceCommit"] == args.expected_source_commit,
                    "Unexpected release or source commit", "unexpected_release")
            verify_signature(raw, key, bundle_file(root, SIGNATURE))
            validate_contents(manifest, root)
        else:
            require(not os.path.lexists(root / SIGNATURE),
                    "Candidate already has a signature", "already_exists")
            validate_contents(manifest, root)
            private_key = outside_bundle(args.private_key, root, "Signing key")
            signature = openssl(["-sign", str(private_key)], raw, "signing_failed")
            write_new(root / SIGNATURE, signature, verify=lambda path: verify_signature(raw, key, path))
    return {"stage": stage, "status": "PASS", "release": manifest["release"],
            "sourceCommit": manifest["sourceCommit"], "manifestSha256": hashlib.sha256(raw).hexdigest(),
            "artifacts": len(manifest["artifacts"]), "compatibility": len(manifest["compatibility"])}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    commands = parser.add_subparsers(dest="command", required=True)
    for name in ("create", "sign", "verify"):
        command = commands.add_parser(name)
        command.add_argument("--bundle", type=Path, required=True)
        if name == "create":
            command.add_argument("--receipt", type=Path, required=True)
        else:
            command.add_argument("--public-key", type=Path, required=True)
            command.add_argument("--trust", type=Path, required=True)
            if name == "sign":
                command.add_argument("--private-key", type=Path, required=True)
            else:
                command.add_argument("--expected-release", required=True)
                command.add_argument("--expected-source-commit", required=True)
    args = parser.parse_args()
    try:
        print(json.dumps(run(args), ensure_ascii=False))
    except Rejected as error:
        print(json.dumps({"stage": args.command, "status": "FAIL", "code": error.code,
                          "message": str(error)}, ensure_ascii=False), file=sys.stderr)
        return 1
    except (OSError, ValueError, RecursionError) as error:
        print(json.dumps({"stage": args.command, "status": "FAIL", "code": "input_error",
                          "message": str(error)}, ensure_ascii=False), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
