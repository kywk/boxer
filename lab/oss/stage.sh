#!/bin/sh
# Run from a dedicated workspace, with an unmodified Manager GUI and built Editor.
set -eu
src=$(cd "$(dirname "$0")/../.." && pwd -P)
case "$(pwd -P)" in "$HOME"/workspace/tests/boxer/*) ;; *) exit 1;; esac
test -s ui/frontend/b1/dist/engine/boxer.wasm
test -s ui/frontend/b1/dist/engine/worker.js
mkdir -p docker/kong docker/postgres
cp "$src/lab/oss/compose.yaml" .
cp "$src/lab/oss/flow.yaml" "$src/lab/oss/kong.yaml" "$src/lab/oss/mock.conf" "$src/lab/oss/index.html" docker/kong/
if [ ! -e .env ]; then
  (umask 077
   printf 'POSTGRES_PASSWORD=%s\nEDITOR_PASSWORD=%s\n' "$(openssl rand -hex 24)" "$(openssl rand -hex 10)" > .env)
fi
build=$(mktemp -d "$PWD/image.XXXXXX")
mkdir -p "$build/manager/oss"
integration="$src/frontend/manager-integration"
cp "$integration/protocol.js" "$integration/graph.js" "$integration/i18n.js" "$build/manager/"
cp "$integration/oss/server.mjs" "$build/manager/oss/"
cp -R "$src/kong/plugins/boxer" "$build/"
cp "$src/lab/oss/Dockerfile" "$src/lab/oss/check-jq" "$build/"
sh "$integration/install.sh" original "$build/gui" ui/frontend/b1/dist
docker build -t boxer-local/kong-editor:3.9.1 "$build"
