#!/bin/sh
set -eu
. /boxer-chart/common.sh

# In prebuilt mode these come from the image, in init mode from the Pod.
artifact_roots "$1" "$2"
verify_tree "$plugin_root"
verify_tree "$worker_root"
[ "$(id -u)" != 0 ] || fail 'Run the Gateway with a non-root identity'

if [ -n "$3" ]; then
    KONG_LUA_PACKAGE_PATH="${KONG_LUA_PACKAGE_PATH%;;};$3;;"
    export KONG_LUA_PACKAGE_PATH
fi

# Retain plugins already enabled in the enterprise/base image and add Boxer.
KONG_PLUGINS=$(printf '%s\n' "bundled,boxer,${KONG_PLUGINS:-},$4" | tr ',' '\n' | awk '
    { sub(/^[[:space:]]+/, ""); sub(/[[:space:]]+$/, "") }
    NF && $0 != "off" && !seen[$0]++ {
        printf "%s%s", separator, $0
        separator = ","
    }')
export KONG_PLUGINS

# Check the packaged handler, actual Kong version, Lua module sources and the
# protocol-1 worker as the Gateway user before Kong can listen on any port.
sh "$plugin_root/check-kong.sh" "$plugin_root"
exec sh /boxer-chart/entrypoint.sh kong docker-start
