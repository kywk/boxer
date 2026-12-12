#!/bin/sh
# Build from tracked sources, excluding local settings, DB dumps and test artifacts.
set -eu
cd "$(git rev-parse --show-toplevel)"
git diff --quiet HEAD -- frontend contracts server codegen kong scripts || {
  echo "Commit source changes before packaging" >&2
  exit 1
}
rev=$(git rev-parse --short=12 HEAD)
target="boxer-$rev-$(go env GOOS)-$(go env GOARCH)"
mkdir -p dist
out="$PWD/dist/$target.tar.gz"
test ! -e "$out" || { echo "Already exists: $out" >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
git archive --format=tar -o "$tmp/src.tar" HEAD frontend contracts server codegen kong
tar -xf "$tmp/src.tar" -C "$tmp"
cd "$tmp"
dest="$tmp/$target"
mkdir -p "$dest/bin" "$dest/kong/plugins"
(cd frontend && npm ci --no-audit --no-fund && npm run build)
cp -R frontend/dist "$dest/web"
cp -R kong/plugins/boxer "$dest/kong/plugins/"
cp kong/README.md "$dest/kong/"
cp server/auth.md server/testing.md "$dest/"
(cd server && CGO_ENABLED=0 go build -trimpath -o "$dest/bin/boxer" .)
(cd codegen && CGO_ENABLED=0 go build -trimpath -o "$dest/bin/boxer-codegen" ./cmd)
printf '%s\n' "$rev" > "$dest/REVISION"
tar -czf "$target.tar.gz" "$target"
mv "$target.tar.gz" "$out"
cd "$(dirname "$out")"
shasum -a 256 "$target.tar.gz" | tee "$target.tar.gz.sha256"
