#!/bin/sh
set -eu
cd "$(dirname "$0")"
docker run --rm --pull=never --network none -v "$PWD:/lab:ro" \
  -e KONG_DATABASE=off -e KONG_PLUGINS=bundled,b1 \
  -e 'KONG_LUA_PACKAGE_PATH=/lab/?.lua;;' -e KONG_NGINX_HTTP_INCLUDE=/lab/mock.conf \
  -e KONG_NGINX_WORKER_PROCESSES=1 -e KONG_ANONYMOUS_REPORTS=off \
  --entrypoint sh kong/kong-gateway:3.10.0.0 -ec '
  kong version
  kong start
  resty /lab/test.lua
  grep -E "B1 |error" /usr/local/kong/logs/error.log | sed "s/.*B1 /B1 /;s/, client:.*//"
  kong stop
  ls -l /usr/local/kong/lib/libjq.so.1
  resty /lab/jq.lua'
