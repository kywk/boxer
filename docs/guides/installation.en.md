# Install, verify and roll back Boxer on Kong

[繁體中文](installation.md) · [Architecture](../architecture/overview.en.md) · [Validation matrix](../requirements/validation.en.md)

These instructions cover internal candidates. Check the [tested configurations](../requirements/scope.en.md) first. An existing Kong image can load Boxer if the platform allows read-only modules and isolated worker processes. Otherwise assemble a pinned [OCI image](../../kong/distribution/README.md) or use the [Helm chart](../../charts/boxer/README.md) (Chinese). Installing a plugin instance through the Admin API alone cannot put the code on a node.

## Stage the OSS 3.9.1 candidate

Run from a clean checkout with Python 3.9+. This packages the Lua modules, verifies both formats and extracts the tar into a new directory. It leaves running nodes untouched.

```sh
set -eu
base="$HOME/workspace/tests/boxer/release"
mkdir -p "$base"
test "$(cd "$base" && pwd -P)" = "$base"
out=$(mktemp -d "$base/run.XXXXXX")
export TMPDIR="$out"
release=scripts/composition/release.sh
KONG_EXPECTED_VERSION=3.9.1 sh "$release" package boxer "$out"
sh "$release" verify "$out/boxer-0.6.0.tar.gz"
sh "$release" verify "$out/kong-plugin-boxer-0.6.0-1.all.rock"
sh "$release" install "$out/boxer-0.6.0.tar.gz" "$out/installed"
printf '%s\n' "$out"
```

1. Choose **one** module tree. Mount `installed/boxer-0.6.0` read-only at `/opt/boxer/plugins/0.6.0` or install the rock in an isolated LuaRocks tree. For the tar, prepend `/opt/boxer/plugins/0.6.0/?.lua` to the Lua search path and keep the default double-semicolon suffix. Add `boxer` to the enabled plugins, preserving `bundled` and existing entries.
2. Obtain the [Linux worker](../../worker/README.md) for the target CPU. Verify its digest, mount the complete version directory read-only at `/opt/boxer/workers/0.1.0-dev` and run its `self-test.sh` as the Gateway user. Check that the mount permits execution.
3. Set `BOXER_AGGREGATE_SERVICES` to a JSON object mapping logical service names to exact approved origins. Use HTTPS or loopback HTTP on 127.0.0.1. Exclude credentials, paths, queries and duplicate keys. Replace the example origins before live traffic. Restrict DNS, egress and Admin access.
4. Keep both variables in the Nginx main environment. Merge the following example with any existing directives. On the Gateway, run the tar preflight as the non-root Gateway user and confirm protocol 1. For DB-less sites, convert the generated YAML to JSON, for example with `yq -o=json '.' kong.yaml > kong.json`, and stage the same file at `/deploy/kong.json` for validation and loading.

```sh
root=/opt/boxer/plugins/0.6.0
export BOXER_JQ_WORKER=/opt/boxer/workers/0.1.0-dev/boxer-jq-worker
export KONG_NGINX_MAIN_ENV='BOXER_AGGREGATE_SERVICES; env BOXER_JQ_WORKER'
sh "$root/check-kong.sh"
resty --main-conf 'env BOXER_JQ_WORKER; env BOXER_AGGREGATE_SERVICES;' -I "$root" "$root/kong/plugins/boxer/check-config.lua" /deploy/kong.json
```

For writable Linux staging prefixes, `sh scripts/composition/release.sh deploy ARCHIVE PARENT VERSION SOURCE_COMMIT SHA256` performs preflight and refuses conflicting contents. Follow its JSON result, then make the installed directory read-only. Use digests from a trusted manifest. Local checksums only detect corruption.

## Worker protocol 1

The operator sets an absolute executable path. Protect the executable, parent directories and dependencies from writes by the Gateway user. Reject symlinks. A configured worker failure must stop that evaluation. The separately versioned `boxer-jq` plugin handles [HTTP body transformations](jq-delegation.en.md).

- Each evaluation starts a local Linux process through `ngx.pipe` with `LANG=C` and `--protocol 1 --mode <check|single|first|array> --program-bytes <N>`. Send N UTF-8 program bytes followed by one JSON value and EOF. Omit the value for `check`.
- Accept complete LF-delimited JSON only after exit 0. `check` emits nothing, `single` requires one value, `first` takes the first and `array` accepts 0–64 values. The host checks the assembled array size. Discard partial output. Codes 2, 3, 4 and 5 indicate compilation, input, evaluation and limit errors respectively. Treat other failures as environmental.
- Require seccomp before compilation, 128 MiB address space, one second each of CPU and wall time, disabled core dumps, a 4,096-byte program limit and 256 KiB each for JSON input and output. Allow at most four children per Nginx worker. Enforce the shorter remaining graph deadline and reap timed-out processes. Keep programs and payloads out of arguments and logs.

## Roll out or recover

1. Record the exact commit, build metadata, artifact digests, active configuration, service references, node list and compatible rollback configuration. Verify the signed manifest, provenance, SBOM, licensing and platform evidence before distribution.
2. On an isolated node, check the loaded module path, protected `GET /schemas/plugins/boxer`, Route binding, origins and [live traffic](../requirements/validation.en.md#traffic-probes). Repeat for every required node before enabling new features.
3. Use a single writer for Traditional, verify each data plane for Hybrid, and switch complete site configurations for DB-less. Stop on any mismatch or unknown result. Isolate affected nodes and compare ownership and fingerprints before reverting. Resolve concurrent changes manually.
4. Restore compatible configuration, plugin, worker and image. Repeat preflight and traffic checks before resuming traffic. For removal, protect aggregate routes first and release all instance, delegation and worker references. Use the same deployment arguments with `remove` and `--confirmed-unused` only after those checks.

The [distribution checklist](../../scripts/distribution/README.md) and [cluster recovery guide](../../charts/boxer/RECOVERY.md) provide detailed operator procedures in Chinese.
