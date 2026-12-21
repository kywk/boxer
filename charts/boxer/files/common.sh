# Sourced by the init and Gateway containers. The F3 image supplies these paths.
fail() {
    printf 'Boxer preflight: %s\n' "$*" >&2
    exit 1
}

artifact_roots() {
    plugin_version=$1
    worker_version=$2
    [ -n "${KONG_LUA_PACKAGE_PATH:-}" ] || fail 'Missing KONG_LUA_PACKAGE_PATH'
    entry=${KONG_LUA_PACKAGE_PATH%%;*}
    case "$entry" in
        /*/\?.lua) plugin_root=${entry%/\?.lua} ;;
        *) fail 'Expected a Boxer package root as the first Lua search path' ;;
    esac
    case "$KONG_LUA_PACKAGE_PATH" in
        *';;') ;;
        *) fail 'Lua search path must preserve the default search path (;;)' ;;
    esac
    [ "$(cd "$plugin_root" && pwd -P)" = "$plugin_root" ] || fail 'Invalid Boxer package path'
    [ "$(cat "$plugin_root/COMPONENT")" = boxer ] || fail 'Expected the Boxer plugin package'
    [ "$(cat "$plugin_root/VERSION")" = "$plugin_version" ] || fail 'Unexpected Boxer plugin version'

    [ "${BOXER_JQ_WORKER:-}" = "/opt/boxer/workers/$worker_version/boxer-jq-worker" ] || fail 'Unexpected BOXER_JQ_WORKER path or version'
    worker_root=${BOXER_JQ_WORKER%/*}
    [ "$(cd "$worker_root" && pwd -P)" = "$worker_root" ] || fail 'Invalid worker directory'
    [ -f "$BOXER_JQ_WORKER" ] && [ -x "$BOXER_JQ_WORKER" ] || fail 'Worker is missing or not executable'
}

# Hash actual regular files and compare the complete inventory. F1 manifests
# use ./relative paths and F2 uses relative paths without the leading ./.
verify_tree() (
    cd "$1" || fail 'Package directory missing'
    special=$(find . ! -type f ! -type d -print) || fail 'Cannot inspect package tree'
    [ -z "$special" ] || fail 'Package contains links or special files'
    [ -f SHA256SUMS ] || fail 'Missing package SHA256SUMS'
    files=$(find . -type f ! -path './SHA256SUMS' -print) || fail 'Cannot list package files'
    [ -n "$files" ] || fail 'Empty package'
    actual=$(printf '%s\n' "$files" | while IFS= read -r file; do
        sha256sum "$file" || exit 1
    done) || fail 'Cannot hash package files'
    expected=$(awk 'NF != 2 { exit 1 } { sub(/^\.\//, "", $2); print $1 "  ./" $2 }' SHA256SUMS) || fail 'Invalid package manifest'
    [ "$(printf '%s\n' "$actual" | LC_ALL=C sort)" = "$(printf '%s\n' "$expected" | LC_ALL=C sort)" ] || fail "Package checksum mismatch: $1"
    printf 'Verified package %s: %s\n' "$1" "$(sha256sum SHA256SUMS | awk '{print $1}')"
)
