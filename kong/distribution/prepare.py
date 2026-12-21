"""Prepare a build context from verified F1 and F2 artifacts."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import struct
import sys

sys.dont_write_bytecode = True
HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parents[1] / "scripts" / "composition"))
import boxer


def checksums(data):
    entries = {}
    for line in data.splitlines():
        digest, name = line.split(maxsplit=1)
        name = name.removeprefix("*").removeprefix("./")
        boxer.require(re.fullmatch(r"[0-9a-f]{64}", digest) and name not in entries,
                      "Invalid or duplicate checksum entry")
        entries[name] = digest
    return entries


def checked_archive(path, checksum_file):
    data = path.read_bytes()
    digest = boxer.digest(data)
    boxer.require(checksums(checksum_file.read_text()).get(path.name) == digest,
                  f"Archive checksum mismatch: {path.name}")
    return data, digest


def plugin_package(path, kong_version, expected_commit):
    match = re.fullmatch(r"boxer-([0-9]+(?:\.[0-9]+)+)\.tar\.gz", path.name)
    binary = match is None
    if binary:
        match = re.fullmatch(r"kong-plugin-boxer-([0-9]+(?:\.[0-9]+)+)-1\.all\.rock", path.name)
    boxer.require(match, "Expected a Boxer tar or all.rock")
    version = match[1]
    data, digest = checked_archive(path, path.with_name(path.name + ".sha256"))
    files = boxer.unpack(data, "boxer-" + version, binary)
    info = json.loads(files["build.json"])
    commit = info["sourceCommit"]
    boxer.require(re.fullmatch(r"[0-9a-f]{40}", commit) and
                  (not expected_commit or commit == expected_commit),
                  "Boxer source commit mismatch")
    boxer.validate(files, version, commit)
    boxer.require("kong/plugins/boxer/check-config.lua" in files, "Missing Boxer config checker")
    boxer.require(info["kong"] == kong_version, "Boxer package Kong version mismatch")
    return files, {"version": version, "sourceCommit": commit, "file": path.name, "sha256": digest}


def worker_package(directory, version, arch):
    name = f"boxer-jq-worker-{version}-linux-{arch}"
    archive = directory / (name + ".tar.gz")
    sidecar = archive.with_name(archive.name + ".sha256")
    data, digest = checked_archive(archive, sidecar if sidecar.is_file() else directory / "archives.sha256")
    files = boxer.unpack(data, name, False)
    required = {"boxer-jq-worker", "dependencies.txt", "self-test.sh", "NOTICE", "SHA256SUMS"}
    boxer.require(required <= files.keys(), "Incomplete worker package")
    actual = {key: boxer.digest(value) for key, value in files.items() if key != "SHA256SUMS"}
    boxer.require(checksums(files["SHA256SUMS"].decode()) == actual,
                  f"Worker file checksum mismatch: {name}")
    platform = files["dependencies.txt"].decode().splitlines()[0].split()
    boxer.require({f"worker={version}", "protocol=1", f"linux/{arch}"} <= set(platform),
                  f"Worker version, protocol or platform mismatch: {name}")
    elf = files["boxer-jq-worker"]
    machine = {"amd64": 62, "arm64": 183}[arch]
    boxer.require(len(elf) >= 20 and elf[:6] == b"\x7fELF\x02\x01" and
                  struct.unpack_from("<H", elf, 18)[0] == machine,
                  f"Worker ELF architecture mismatch: {name}")
    return files, {"version": version, "protocol": 1, "platform": f"linux/{arch}",
                   "file": archive.name, "sha256": digest}


def write_payload(directory, files, executables):
    for name, data in files.items():
        target = directory / name
        target.parent.mkdir(parents=True, exist_ok=True)
        with target.open("xb") as output:
            output.write(data)
        target.chmod(0o555 if name in executables else 0o444)


def main():
    os.umask(0o022)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("context", type=Path)
    parser.add_argument("plugin", type=Path)
    parser.add_argument("workers", type=Path)
    parser.add_argument("architectures", nargs="+", choices=("amd64", "arm64"))
    parser.add_argument("--kong-version", default="3.9.1")
    parser.add_argument("--worker-version", default="0.1.0-dev")
    parser.add_argument("--source-commit", default=os.environ.get("BOXER_SOURCE_COMMIT"))
    args = parser.parse_args()
    boxer.require(re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", args.worker_version),
                  "Invalid worker version")
    plugin, plugin_info = plugin_package(args.plugin, args.kong_version, args.source_commit)
    workers = {arch: worker_package(args.workers, args.worker_version, arch)
               for arch in args.architectures}

    # Verify all inputs before creating a context. Never build from a source checkout.
    args.context.mkdir()
    write_payload(args.context / "plugin", plugin, {"check-kong.sh"})
    for arch, (files, _) in workers.items():
        write_payload(args.context / "workers" / arch, files, {"boxer-jq-worker", "self-test.sh"})
    metadata = {"kongVersion": args.kong_version, "plugin": plugin_info,
                "workers": {arch: info for arch, (_, info) in workers.items()}}
    manifest = args.context / "assembly.json"
    manifest.write_text(json.dumps(metadata, indent=2) + "\n")
    manifest.chmod(0o444)
    for name in ("entrypoint.sh", "site.lua"):
        shutil.copyfile(HERE.parents[1] / "charts/boxer/files" / name, args.context / name)
    shutil.copyfile(HERE / "Dockerfile", args.context / "Dockerfile")
    print(plugin_info["version"])


if __name__ == "__main__":
    try:
        main()
    except (OSError, ValueError, KeyError) as error:
        sys.exit(str(error))
