#!/bin/sh
set -eu
root=$(cd "$(dirname "$0")/../../.." && pwd)
config=$(yq -o=json '.' "${1:-$root/lab/b3/gateway/kong.yaml}")
printf '%s' "$config" | docker run -i --rm --pull=never --network none \
  -v "$root/kong/plugins/boxer:/boxer/kong/plugins/boxer:ro" -v "$root/lab/b3/gateway:/lab:ro" \
  -e KONG_DATABASE=off -e KONG_PLUGINS=bundled,boxer \
  -e 'KONG_LUA_PACKAGE_PATH=/boxer/?.lua;;' -e KONG_NGINX_HTTP_INCLUDE=/lab/mock.conf \
  -e KONG_NGINX_MAIN_ENV=BOXER_AGGREGATE_SERVICES \
  -e 'BOXER_AGGREGATE_SERVICES={"orders":"http://127.0.0.1:9101","catalog":"http://127.0.0.1:9102"}' \
  -e KONG_NGINX_WORKER_PROCESSES=1 -e KONG_ANONYMOUS_REPORTS=off \
  --entrypoint sh kong/kong-gateway:3.10.0.0 -ec '
  cat >/tmp/config.json
  kong version
  kong start
  resty /lab/test.lua || { tail -20 /usr/local/kong/logs/error.log; exit 1; }
  kong stop'
