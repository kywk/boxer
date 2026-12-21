"""Record and verify the index, platform manifests and config digests of a local OCI layout."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import sys
import tarfile


def report(read, pinned, architectures):
    wanted = {f"linux/{arch}" for arch in architectures}

    def blob(digest):
        if not re.fullmatch(r"sha256:[0-9a-f]{64}", digest):
            raise ValueError("Expected SHA-256 OCI digest")
        data = read("blobs/sha256/" + digest.split(":")[1])
        if "sha256:" + hashlib.sha256(data).hexdigest() != digest:
            raise ValueError(f"OCI blob checksum mismatch: {digest}")
        return json.loads(data)

    index_data = read("index.json")
    descriptors = json.loads(index_data)["manifests"]
    if pinned:
        descriptors = [item for item in descriptors if item["digest"] == pinned]
        if len(descriptors) != 1:
            raise ValueError("Base index digest is missing from index.json")
    platforms = {}

    def visit(descriptor):
        digest = descriptor["digest"]
        document = blob(digest)
        if "manifests" in document:
            for child in document["manifests"]:
                visit(child)
        elif "config" in document:
            config_digest = document["config"]["digest"]
            config = blob(config_digest)
            platform = f'{config.get("os")}/{config.get("architecture")}'
            declared = descriptor.get("platform")
            if declared:
                declared_platform = f'{declared.get("os")}/{declared.get("architecture")}'
                if (declared_platform in wanted or platform in wanted) and declared_platform != platform:
                    raise ValueError(f"OCI descriptor platform mismatch: {digest}")
            if platform in wanted:
                if platform in platforms:
                    raise ValueError(f"Duplicate OCI image for {platform}")
                platforms[platform] = {"manifestDigest": digest, "configDigest": config_digest}

    for descriptor in descriptors:
        visit(descriptor)
    if set(platforms) != wanted:
        raise ValueError("Missing required OCI platforms: " + ", ".join(sorted(wanted - platforms.keys())))
    index_digest = pinned or "sha256:" + hashlib.sha256(index_data).hexdigest()
    if not pinned and len(descriptors) == 1 and "manifests" in blob(descriptors[0]["digest"]):
        index_digest = descriptors[0]["digest"]
    return {"indexDigest": index_digest, "platforms": platforms}


def docker_archive_report(read, arch):
    manifests = json.loads(read("manifest.json"))
    if len(manifests) != 1:
        raise ValueError("Expected a single Docker image")
    config_data = read(manifests[0]["Config"])
    config = json.loads(config_data)
    platform = f"linux/{arch}"
    if f'{config["os"]}/{config["architecture"]}' != platform:
        raise ValueError("Docker image platform mismatch")
    return {"indexDigest": None, "platforms": {platform: {
        "manifestDigest": None,
        "configDigest": "sha256:" + hashlib.sha256(config_data).hexdigest(),
    }}}


def archive_report(source, pinned, architectures):
    with tarfile.open(source, "r") as archive:
        def read(path):
            try:
                member = archive.getmember(path)
            except KeyError:
                member = archive.getmember("./" + path)
            return archive.extractfile(member).read()

        try:
            read("index.json")
        except KeyError:
            if pinned or len(architectures) != 1:
                raise ValueError("An OCI index is required for multi-platform images")
            return docker_archive_report(read, architectures[0])
        return report(read, pinned, architectures)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("pinned", nargs="?")
    parser.add_argument("--arch", choices=("amd64", "arm64"), action="append")
    args = parser.parse_args()
    architectures = args.arch or ["amd64", "arm64"]
    try:
        if args.source.is_dir():
            result = report(lambda path: (args.source / path).read_bytes(), args.pinned, architectures)
        else:
            result = archive_report(args.source, args.pinned, architectures)
        print(json.dumps(result, indent=2))
    except (OSError, ValueError, KeyError, tarfile.TarError) as error:
        sys.exit(str(error))
