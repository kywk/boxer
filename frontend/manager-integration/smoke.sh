#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
docker run --rm --pull=never --network none \
  -v "$PWD/kong:/boxer/kong:ro" -v "$PWD/frontend/manager-integration:/integration:ro" \
  -e KONG_DATABASE=off -e KONG_PLUGINS=bundled,boxer -e 'KONG_LUA_PACKAGE_PATH=/boxer/?.lua;;' \
  -e KONG_NGINX_WORKER_PROCESSES=1 -e KONG_ANONYMOUS_REPORTS=off \
  --entrypoint sh kong/kong-gateway:3.10.0.0 -ec '
    kong version
    cd /usr/local/kong
    sh /integration/install.sh gui /tmp/staged
    cp -R /tmp/staged/. gui/
    kong start
    resty /integration/probe.lua
  '
