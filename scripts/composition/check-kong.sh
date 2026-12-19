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

# The known native dependencies are checked whenever referenced by the packaged Lua.
needs() {
  [ "$plugin" = boxer-jq ] || find "$plugin_dir" -type f -name '*.lua' -exec grep -lF "$1" {} + | grep -q .
}

jq=0
seccomp=0
if needs /usr/bin/prlimit; then
  [ "$(uname -s)" = Linux ] || fail 'The jq worker requires Linux'
  [ -x /usr/bin/prlimit ] || fail 'Missing /usr/bin/prlimit'
  /usr/bin/prlimit --version
fi
if needs /usr/local/bin/luajit; then
  [ -x /usr/local/bin/luajit ] || fail 'Missing /usr/local/bin/luajit'
  /usr/local/bin/luajit -v
fi
if needs libjq.so.1; then
  jq=1
  libjq=/usr/local/kong/lib/libjq.so.1
  [ -r "$libjq" ] || fail "Missing $libjq"
  ls -l "$libjq"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$libjq"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$libjq"
  fi
fi
if needs libseccomp.so.2; then seccomp=1; fi

resty -I "$root" "$root/check-kong.lua" "$root" "$plugin" "$version" "$jq" "$seccomp"

if [ "$plugin" = boxer-jq ]; then
  # Exercise the actual worker, jv ABI and seccomp policy with its production limits.
  worker="$plugin_dir/worker.lua"
  [ -r "$worker" ] || fail 'Missing boxer-jq worker.lua'
  program='.trace += ["probe"]'
  result=$(printf '%s%s' "$program" '{"trace":[]}' | env -i LANG=C \
    /usr/bin/prlimit --as=134217728 --cpu=1 --core=0 -- /usr/local/bin/luajit \
    "$worker" "${#program}" 0 0 0) || fail 'Native worker probe failed'
  [ "$result" = '{"trace":["probe"]}' ] || fail 'Unexpected native worker output'
  printf 'Native worker probe: %s\n' "$result"
fi
printf 'Dependency preflight passed: %s %s\n' "$plugin" "$version"
