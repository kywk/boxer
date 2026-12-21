"""Offline Boxer packaging and staged installation. Invoked by release.sh."""
import hashlib
import io
import json
import os
from pathlib import Path
import re
import shutil
import signal
import stat
import subprocess
import sys
import tarfile
import tempfile
import zipfile


def require(condition, hint):
    if not condition:
        raise ValueError(hint)


def digest(data):
    return hashlib.sha256(data).hexdigest()


def tree(root):
    require(root.is_dir() and not root.is_symlink(), "Expected a real version directory")
    files = {}
    for path in sorted(root.rglob("*")):
        require(not path.is_symlink(), "Remove links from version directory")
        if path.is_dir():
            require(any(path.iterdir()), "Unexpected empty directory")
            continue
        require(path.is_file() and path.stat().st_nlink == 1, "Expected regular files")
        files[path.relative_to(root).as_posix()] = path.read_bytes()
    return files


def inventory(root, commit, source, listing):
    sources = tree(Path(source))
    expected = set(Path(listing).read_text().rstrip("\0").split("\0"))
    require(sources.keys() == expected, "Archived sources differ from Git tree")
    files = tree(root)
    info = dict(sourceCommit=commit, version=files["VERSION"].decode().strip(),
                kong=files["KONG_VERSION"].decode().strip(),
                sources={k: digest(v) for k, v in sources.items()},
                modules={k: digest(v) for k, v in files.items() if k.endswith(".lua")
                         and k.startswith("kong/plugins/boxer/")})
    (root / "build.json").write_text(json.dumps(info, indent=2) + "\n")


def lua_table(entries):
    return "{\n" + "".join(f'  ["{key}"] = ' +
                            (lua_table(val) if isinstance(val, dict) else json.dumps(val))
                            + ",\n" for key, val in entries.items()) + "}"


def rock(root):
    files = tree(root)
    info = json.loads(files["build.json"])
    version = info["version"] + "-1"
    name = "kong-plugin-boxer-" + version
    modules = {k[:-4].replace("/", "."): k for k in info["modules"]}
    tar = root.parent / (root.name + ".tar.gz")
    spec = f'''package = "kong-plugin-boxer"
version = "{version}"
source = {{ url = "file://{tar.name}", dir = "{root.name}", md5 = "{hashlib.md5(tar.read_bytes()).hexdigest()}" }}
description = {{ summary = "Boxer Kong plugin", license = "NOASSERTION" }}
dependencies = {{ "lua >= 5.1, < 5.2" }}
build = {{ type = "builtin", modules = {lua_table(modules)} }}
'''.encode()
    specfile = root.parent / (name + ".rockspec")
    archive = root.parent / (name + ".all.rock")
    specfile.write_bytes(spec)
    # LuaRocks binary format uses MD5 internally. Trust only the external SHA-256.
    manifest = {}
    with zipfile.ZipFile(archive, "x", zipfile.ZIP_DEFLATED) as z:
        files[specfile.name] = spec
        for key, data in files.items():
            member = key if key == specfile.name else ("lua/" if key in info["modules"] else "doc/") + key
            z.writestr(member, data)
            node = manifest
            *parents, leaf = member.split("/")
            for part in parents:
                node = node.setdefault(part, {})
            node[leaf] = hashlib.md5(data).hexdigest()
        z.writestr("rock_manifest", "rock_manifest = " + lua_table(manifest) + "\n")
    for path in (archive, specfile):
        Path(str(path) + ".sha256").write_text(f"{digest(path.read_bytes())}  {path.name}\n")


def unpack(data, name, binary):
    # Validate all entries in memory. Never delegate filesystem writes to an extractor.
    files, seen = {}, set()

    def check(key):
        require(all(re.fullmatch(r"[\w.-]+", p, re.ASCII) and p not in (".", "..")
                    for p in key.split("/")), "Unsafe member path")
        require(key.lower() not in seen, "Duplicate member")
        seen.add(key.lower())

    if binary:
        spec = "kong-plugin-" + name + "-1.rockspec"
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            for item in z.infolist():
                key = item.orig_filename
                check(key)
                require(stat.S_IFMT(item.external_attr >> 16) in (0, stat.S_IFREG), "Unsafe rock member")
                if key in ("rock_manifest", spec):
                    continue
                prefix, _, path = key.partition("/")
                require(path and prefix == ("lua" if path.startswith("kong/") and path.endswith(".lua")
                                            else "doc"), "Unexpected rock layout")
                files[path] = z.read(item)
        require({"rock_manifest", spec} <= seen, "Incomplete rock")
    else:
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as tar:
            for item in tar:
                check(item.name)
                root, _, path = item.name.partition("/")
                require(root == name and (item.isdir() or item.isfile()), "Unsafe tar member")
                if item.isfile():
                    require(path, "Missing file name")
                    files[path] = tar.extractfile(item).read()
    return files


def validate(files, version, commit):
    sums = "".join(f"{digest(files[k])}  ./{k}\n" for k in sorted(files) if k != "SHA256SUMS")
    require(files["SHA256SUMS"] == sums.encode(), "Restore matching SHA256SUMS and files")
    info = json.loads(files["build.json"])
    require(files["COMPONENT"] == b"boxer\n" and files["VERSION"] == (version + "\n").encode()
            and info["version"] == version and info["sourceCommit"] == commit
            and files["KONG_VERSION"] == (info["kong"] + "\n").encode(), "Check source, version and Kong pin")
    modules = {k: digest(v) for k, v in files.items() if k.startswith("kong/") and k.endswith(".lua")}
    require(modules == info["modules"] and all(k.startswith("kong/plugins/boxer/") for k in modules)
            and all("kong/plugins/boxer/" + m + ".lua" in modules for m in ("worker", "schema", "handler")),
            "Rebuild complete Boxer module tree")


def settings(dest):
    plugins = [p.strip() for p in (os.getenv("KONG_PLUGINS") or "bundled").split(",")]
    entry = str(dest) + "/?.lua"
    paths = (os.getenv("KONG_LUA_PACKAGE_PATH") or ";").split(";")
    return {"KONG_PLUGINS": ",".join(dict.fromkeys(plugins + ["boxer"])),
            "KONG_LUA_PACKAGE_PATH": ";".join([entry] + [p for p in paths if p != entry])}


def probe(root, dest):
    status.update(stage="preflight", category="dependency")
    config = settings(dest)
    with subprocess.Popen(["sh", str(root / "check-kong.sh"), str(root)],
                          stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                          start_new_session=True) as proc:
        try:
            output = proc.communicate(timeout=30)[0].decode(errors="replace")
        except subprocess.TimeoutExpired:
            os.killpg(proc.pid, signal.SIGKILL)
            proc.communicate()
            status["category"] = "timeout"
            raise ValueError("Check Gateway and worker startup time")
    if proc.returncode:
        for marker, category in (("Expected Kong", "version"), ("shadow", "shadow"),
                                 ("worker probe", "isolation"), ("requires Linux", "platform"), ("Unsupported Linux", "platform")):
            if marker in output:
                status["category"] = category
                break
        raise ValueError(output.strip() or "Check Gateway dependencies and file permissions")
    status.update(stage="deploy" if root != dest else "preflight", settings=config)


def operate(command, archive, parent, version, commit, expected, *flags):
    required = ("--confirmed-unused",) if command == "remove" else ()
    require(flags == required,
            "Confirm route protection, disabled plugin and no remaining references before removal")
    data = archive.read_bytes()
    status.update(stage="verify", category="checksum", sha256=digest(data))
    require(status["sha256"] == expected, "Check trusted artifact SHA-256")
    if command == "verify":
        with zipfile.ZipFile(io.BytesIO(data)) as z:
            info = json.loads(z.read("doc/build.json"))
        version, commit = info["version"], info["sourceCommit"]
    require(re.fullmatch(r"[0-9]+(?:\.[0-9]+)+", version) and re.fullmatch("[0-9a-f]{40}", commit),
            "Supply handler version and full source commit")
    name = "boxer-" + version
    binary = archive.name.endswith(".all.rock")
    require(archive.name == ("kong-plugin-" + name + "-1.all.rock" if binary else name + ".tar.gz"),
            "Check artifact name and expected version")
    status["category"] = "archive"
    files = unpack(data, name, binary)
    validate(files, version, commit)
    if command == "verify":
        return
    dest = Path(parent).resolve() / name
    require(not re.search(r"[;?\n]", str(dest)), "Use a safe Lua search path")
    status.update(stage=command, category="destination", directory=str(dest))
    if command == "deploy":
        dest.parent.mkdir(parents=True, exist_ok=True)
    lock = dest.with_name("." + name + ".install-lock")
    lock.mkdir()
    try:
        if dest.exists() or dest.is_symlink():
            require(tree(dest) == files, "Existing installation differs. Keep it and select another prefix")
            if command == "remove":
                shutil.rmtree(dest)
            else:
                probe(dest, dest)
        else:
            require(command == "deploy", "Installation missing")
            with tempfile.TemporaryDirectory(dir=dest.parent) as tmp:
                root = Path(tmp) / name
                for key, data in files.items():
                    target = root / key
                    target.parent.mkdir(parents=True, exist_ok=True)
                    with target.open("xb") as stream:
                        stream.write(data)
                (root / "check-kong.sh").chmod(0o755)
                probe(root, dest)
                require(tree(root) == files, "Staged files changed during preflight")
                root.rename(dest)
    finally:
        lock.rmdir()


def main(command, path, *args):
    root = Path(path)
    if command == "inventory":
        inventory(root, *args)
    elif command == "rock":
        rock(root)
    elif command == "preflight":
        require(not root.is_symlink(), "Use the real installation directory")
        root = root.resolve()
        files = tree(root)
        info = json.loads(files["build.json"])
        status["manifestSha256"] = digest(files["SHA256SUMS"])
        validate(files, info["version"], info["sourceCommit"])
        probe(root, root)
    elif command == "verify":
        sha, filename = Path(path + ".sha256").read_text().strip().split()
        require(filename == root.name, "Wrong checksum file")
        operate(command, root, None, None, None, sha)
    else:
        require(command in ("deploy", "remove"), "Unknown command")
        operate(command, root, *args)


if __name__ == "__main__":
    status = dict(stage=sys.argv[1], category="input", platform=os.uname().sysname + "/" + os.uname().machine)
    try:
        main(*sys.argv[1:])
    except Exception as error:
        print(json.dumps(dict(status, hint=str(error))), file=sys.stderr)
        sys.exit(1)
    if sys.argv[1] not in ("inventory", "rock"):
        print(json.dumps(dict(status, category="ok")))
