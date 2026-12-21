#!/bin/sh
set -eu

case "${1:-} ${2:-}" in
    "kong docker-start"|"kong start"|"kong prepare"|"kong reload") ;;
    *) exec /docker-entrypoint.sh "$@" ;;
esac

if [ "${KONG_DATABASE:-}" = off ] && [ "${KONG_ROLE:-}" != data_plane ]; then
    : "${BOXER_JQ_WORKER:?Missing Boxer worker}"
    [ -z "${KONG_DECLARATIVE_CONFIG_STRING:-}" ] || {
        echo 'Boxer requires a read-only declarative JSON file, not an inline string' >&2
        exit 1
    }
    case "${KONG_DECLARATIVE_CONFIG:-}" in
        /*.json) ;;
        *) echo 'Boxer requires an absolute KONG_DECLARATIVE_CONFIG ending in .json' >&2; exit 1 ;;
    esac
    root=${KONG_LUA_PACKAGE_PATH%%;*}
    root=${root%/\?.lua}
    resty --main-conf 'env BOXER_JQ_WORKER; env BOXER_AGGREGATE_SERVICES;' \
        -I "$root" "$(dirname "$0")/site.lua" "$KONG_DECLARATIVE_CONFIG" \
        "$root/kong/plugins/boxer/check-config.lua"
fi
exec /docker-entrypoint.sh "$@"
