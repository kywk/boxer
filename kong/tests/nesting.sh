#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
docker run --rm --pull=never --network none -v "$PWD/kong:/boxer/kong:ro" \
  -e KONG_DATABASE=off -e KONG_PLUGINS=bundled,boxer -e KONG_ANONYMOUS_REPORTS=off \
  -e KONG_NGINX_WORKER_PROCESSES=1 -e 'KONG_LUA_PACKAGE_PATH=/boxer/?.lua;;' \
  -e BOXER_GATEWAY_URL=http://127.0.0.1:8000 -e BOXER_NESTING_ENABLED=1 \
  -e 'KONG_NGINX_MAIN_ENV=BOXER_GATEWAY_URL; env BOXER_NESTING_ENABLED; env BOXER_NESTING_KEY' \
  --entrypoint sh kong/kong-gateway:3.10.0.0 -ec '
    BOXER_NESTING_KEY=$(openssl rand -hex 32)
    export BOXER_NESTING_KEY
    kong start
    resty -I /boxer /boxer/kong/tests/nesting_routes.lua
  '
