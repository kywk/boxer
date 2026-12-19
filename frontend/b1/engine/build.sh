#!/bin/sh
set -eu
here=$(CDPATH= cd "$(dirname "$0")" && pwd)
cd "$here/../../../contracts"
out="$here/../public/engine"
runtime="$(go env GOROOT)/lib/wasm/wasm_exec.js"
if [ ! -f "$runtime" ]; then
  runtime="$(go env GOROOT)/misc/wasm/wasm_exec.js"
fi

mkdir -p "$out"
# Keep generated assets out of Git without changing the repository ignore rules.
if [ ! -e "$out/.gitignore" ]; then
  printf '%s\n' '/.gitignore' '/boxer.wasm' '/worker.js' > "$out/.gitignore"
fi
GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o "$out/boxer.wasm" ./cmd/boxer-wasm
cat "$runtime" "$here/worker.js" > "$out/worker.js"
