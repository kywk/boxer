#!/bin/sh
set -eu
cd "$(dirname "$0")"
plugin=$(cd ../../../contracts && go run ./cmd/boxer-jq-config export < ../kong/tests/boxer-jq/delegation.yaml)
docker run -i --rm --pull=never --network none \
  -v "$PWD/../../plugins/boxer-jq:/opt/kong/plugins/boxer-jq:ro" -v "$PWD:/test:ro" \
  -e KONG_DATABASE=off -e KONG_PLUGINS=bundled,boxer-jq \
  -e 'KONG_LUA_PACKAGE_PATH=/opt/?.lua;;' -e KONG_NGINX_HTTP_INCLUDE=/test/mock.conf \
  -e KONG_NGINX_WORKER_PROCESSES=1 -e KONG_ANONYMOUS_REPORTS=off \
  --entrypoint sh kong/kong-gateway:3.10.0.0 -ec '
  cat > /tmp/dual.yaml
  kong version
  kong start
  resty /test/test.lua || { tail -25 /usr/local/kong/logs/error.log; exit 1; }
  kong stop' <<EOF
$plugin
EOF
