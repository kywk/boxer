"""Run with python3 -B test-boxer.py OUTPUT_DIR after release.sh package boxer.
Set TMPDIR to an isolated test directory and put luajit and luarocks on PATH.
"""
import io
import json
import os
from pathlib import Path
import subprocess
import sys
import tarfile
import tempfile
from unittest.mock import patch

import boxer


def rejects(fn, *args):
    try:
        fn(*args)
    except ValueError:
        return
    raise AssertionError(f"{fn.__name__} accepted invalid input")


def test(out, tmp):
    tar, = out.glob("boxer-[0-9]*.tar.gz")
    rock, = out.glob("kong-plugin-boxer-*.all.rock")
    version = tar.name[6:-7]
    name = "boxer-" + version
    release = Path(__file__).resolve().with_name("release.sh")
    subprocess.run([release, "verify", rock], check=True)
    subprocess.run([release, "install", tar, tmp / "legacy"], check=True)
    legacy = tmp / "legacy" / name
    info = json.loads((legacy / "build.json").read_bytes())
    commit = subprocess.check_output(["git", "-C", release.parent, "rev-parse", "HEAD"], text=True).strip()
    assert info["sourceCommit"] == commit
    subprocess.run(["luarocks", "--tree=" + str(tmp / "lr"), "--only-server=file://" + str(tmp),
                    "install", "--deps-mode=none", rock], cwd=tmp, check=True)
    lua = tmp / "lr/share/lua/5.1"
    assert {k: boxer.digest(v) for k, v in boxer.tree(lua).items()} == info["modules"]

    shadow = subprocess.run(["luajit", legacy / "check-kong.lua", legacy, "boxer", version,
                             str(lua / "?.lua")], capture_output=True)
    assert shadow.returncode and b"shadow:" in shadow.stderr

    # Only replace the Gateway process. Exercise the actual verification and publication paths.
    boxer.status = {}
    for archive, prefix in ((tar, tmp / "a"), (rock, tmp / "b")):
        args = (archive, prefix, version, commit, boxer.digest(archive.read_bytes()))
        dest = prefix / name
        rejects(boxer.operate, "deploy", *args[:-1], "0" * 64)
        with patch.dict(os.environ, PATH="/usr/bin:/bin", KONG_PLUGINS="bundled,custom",
                        KONG_LUA_PACKAGE_PATH="/custom/?.lua;;"):
            with patch("boxer.subprocess.Popen") as launch:
                process = launch.return_value.__enter__.return_value
                process.communicate.return_value = (b"Kong executable missing", None)
                process.returncode = 1
                rejects(boxer.operate, "deploy", *args)
                assert not dest.exists()
                process.returncode = 0
                boxer.operate("deploy", *args)
                assert boxer.tree(dest) == boxer.tree(legacy)
                os.environ.update(boxer.status["settings"])
                boxer.operate("deploy", *args)
                assert launch.call_count == 3
                assert boxer.status["settings"] == {
                    "KONG_PLUGINS": "bundled,custom,boxer",
                    "KONG_LUA_PACKAGE_PATH": str(dest) + "/?.lua;/custom/?.lua;;",
                }
        rejects(boxer.operate, "remove", *args)
        handler = dest / "kong/plugins/boxer/handler.lua"
        original = handler.read_bytes()
        handler.write_bytes(b"changed")
        rejects(boxer.operate, "deploy", *args)
        rejects(boxer.operate, "remove", *args, "--confirmed-unused")
        assert handler.read_bytes() == b"changed"
        handler.write_bytes(original)
        boxer.operate("remove", *args, "--confirmed-unused")
        assert not dest.exists()

    for path, kind in (("/file", tarfile.REGTYPE), (name + "/../file", tarfile.REGTYPE),
                       (name + "/link", tarfile.SYMTYPE), (name + "/file", tarfile.REGTYPE)):
        data = io.BytesIO()
        with tarfile.open(fileobj=data, mode="w:gz") as bundle:
            bundle.addfile(tarfile.TarInfo(name + "/file"))
            member = tarfile.TarInfo(path)
            member.type = kind
            bundle.addfile(member)
        rejects(boxer.unpack, data.getvalue(), name, False)


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(dir=os.environ["TMPDIR"]) as folder:
        test(Path(sys.argv[1]).resolve(), Path(folder))
    print("Boxer packaging and staged lifecycle passed")
