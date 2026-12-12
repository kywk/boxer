#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
docker run --rm --pull=never --network none \
  -v "$PWD/kong:/boxer/kong:ro" \
  -v "$PWD/contracts/fixtures/b01.json:/boxer/b01.json:ro" \
  -e BOXER_GATEWAY_URL=http://127.0.0.1:8000 -e KONG_NGINX_MAIN_ENV=BOXER_GATEWAY_URL \
  -e B01_ONLY -e KONG_DATABASE=off -e KONG_PLUGINS=bundled,boxer \
  -e 'KONG_LUA_PACKAGE_PATH=/boxer/?.lua;;' \
  -e KONG_NGINX_WORKER_PROCESSES=1 -e KONG_ANONYMOUS_REPORTS=off \
  -e KONG_PROXY_ERROR_LOG=/tmp/proxy.log -e KONG_LOG_LEVEL=notice \
  --entrypoint sh kong/kong-gateway:3.10.0.0 -ec '
    if [ "${B01_ONLY:-}" != 1 ]; then resty -I /boxer /boxer/kong/tests/rejection.lua; fi
    kong start
    resty /boxer/kong/tests/smoke.lua || { grep -E "error|boxer" /tmp/proxy.log; exit 1; }
    if [ "${B01_ONLY:-}" != 1 ]; then resty -I /boxer /boxer/kong/tests/dynamic.lua; fi
    if [ "${B01_ONLY:-}" != 1 ]; then resty -I /boxer /boxer/kong/tests/program.lua; fi
    if [ "${B01_ONLY:-}" != 1 ]; then resty -I /boxer /boxer/kong/tests/nesting.lua; fi
  '
