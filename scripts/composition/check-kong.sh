#!/bin/sh
# Run inside the target Gateway environment, under its runtime user.
set -eu

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

[ "$#" -le 1 ] || fail 'Usage: check-kong.sh [INSTALLED_PLUGIN_DIR]'
root=$(cd "${1:-$(dirname "$0")}" && pwd -P)
plugin=$(cat "$root/COMPONENT")
version=$(cat "$root/VERSION")
expected=$(cat "$root/KONG_VERSION")
case "$plugin" in boxer|boxer-jq) ;; *) fail "Unknown plugin: $plugin" ;; esac
plugin_dir="$root/kong/plugins/$plugin"
[ -f "$plugin_dir/handler.lua" ] && [ -f "$plugin_dir/schema.lua" ] || fail 'Plugin files missing'

command -v kong >/dev/null 2>&1 || fail 'Kong executable missing'
command -v resty >/dev/null 2>&1 || fail 'OpenResty resty executable missing'
actual=$(kong version)
printf 'Gateway: %s\nPlatform: %s %s\n' "$actual" "$(uname -s)" "$(uname -m)"
[ "$(printf '%s\n' "$actual" | awk 'END {print $NF}')" = "$expected" ] || fail "Expected Kong version $expected"

[ "$(uname -s)" = Linux ] || fail 'The jq worker requires Linux'
case "$(uname -m)" in
  aarch64|arm64|x86_64) ;;
  *) fail 'Unsupported Linux architecture' ;;
esac
if [ "$plugin" = boxer ] && [ "${BOXER_JQ_WORKER+x}" = x ]; then
  [ -f "$BOXER_JQ_WORKER" ] && [ -x "$BOXER_JQ_WORKER" ] || fail 'Missing or non-executable BOXER_JQ_WORKER'
  resty --main-conf 'env BOXER_JQ_WORKER;' -I "$root" "$root/check-kong.lua" \
    "$root" "$plugin" "$version" "${KONG_LUA_PACKAGE_PATH:-}" protocol1 || fail 'Protocol 1 worker probe failed'
  printf 'Dependency preflight passed: %s %s (protocol 1)\n' "$plugin" "$version"
  exit 0
fi

worker="$plugin_dir/worker.lua"
[ -r "$worker" ] && [ -s "$worker" ] || fail "Missing $plugin worker.lua"
[ -x /usr/bin/prlimit ] || fail 'Missing /usr/bin/prlimit'
/usr/bin/prlimit --version
[ -x /usr/local/bin/luajit ] || fail 'Missing /usr/local/bin/luajit'
/usr/local/bin/luajit -v
libjq=/usr/local/kong/lib/libjq.so.1
[ -r "$libjq" ] || fail "Missing $libjq"
ls -l "$libjq"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum "$libjq"
elif command -v shasum >/dev/null 2>&1; then
  shasum -a 256 "$libjq"
fi

resty -I "$root" "$root/check-kong.lua" "$root" "$plugin" "$version" "${KONG_LUA_PACKAGE_PATH:-}"

# Exercise each plugin's own worker with the handler's limits and arguments.
set -- 0 0 0
if [ "$plugin" = boxer ]; then set -- "$@" single; fi
program='.trace += ["probe"]'
result=$(printf '%s%s' "$program" '{"trace":[]}' | env -i LANG=C \
  /usr/bin/prlimit --as=134217728 --cpu=1 --core=0 -- /usr/local/bin/luajit \
  "$worker" "${#program}" "$@") || fail 'Native worker probe failed'
[ "$result" = '{"trace":["probe"]}' ] || fail 'Unexpected native worker output'
printf 'Native worker probe: %s\n' "$result"
printf 'Dependency preflight passed: %s %s\n' "$plugin" "$version"
