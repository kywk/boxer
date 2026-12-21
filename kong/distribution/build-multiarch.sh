#!/bin/sh
# Export an OCI index using a pre-staged, digest-pinned local base OCI layout.
set -eu
umask 022

if [ "$#" -ne 5 ]; then
  echo "Usage: $0 BOXER_ARCHIVE WORKER_DIR BASE_OCI_LAYOUT BASE_INDEX_DIGEST OUTPUT_DIR" >&2
  exit 2
fi
here=$(CDPATH= cd "$(dirname "$0")" && pwd -P)
kong_image=${KONG_IMAGE:-kong:3.9.1}
kong_version=${KONG_VERSION:-3.9.1}
worker_version=${WORKER_VERSION:-0.1.0-dev}
base_layout=$(CDPATH= cd "$3" && pwd -P)
base_digest=$4
mkdir "$5"
out=$(CDPATH= cd "$5" && pwd -P)
python3 -B "$here/oci-info.py" "$base_layout" "$base_digest" > "$out/base.json"

boxer_version=$(python3 -B "$here/prepare.py" "$out/context" "$1" "$2" amd64 arm64 \
  --kong-version "$kong_version" --worker-version "$worker_version")

# A named OCI context is resolved locally by BuildKit, including both base platforms.
# Use an existing OCI-export-capable builder and export the candidate without a registry.
docker buildx build --platform linux/amd64,linux/arm64 --network=none --pull=false --no-cache \
  --build-context "boxer-base=oci-layout://$base_layout@$base_digest" \
  --build-arg KONG_IMAGE=boxer-base \
  --build-arg "BOXER_VERSION=$boxer_version" --build-arg "WORKER_VERSION=$worker_version" \
  --build-arg "BOXER_PLUGINS=${BOXER_PLUGINS:-bundled,boxer}" \
  --build-arg "BOXER_EXTRA_LUA_PATH=${BOXER_EXTRA_LUA_PATH:-;}" \
  --label "org.opencontainers.image.base.name=$kong_image" \
  --label "org.opencontainers.image.base.digest=$base_digest" \
  --provenance=false --sbom=false --output "type=oci,dest=$out/image.oci.tar" \
  --metadata-file "$out/buildx.json" "$out/context"

python3 -B "$here/oci-info.py" "$out/image.oci.tar" > "$out/image-platforms.json"
(cd "$out" && if command -v sha256sum >/dev/null 2>&1; then sha256sum image.oci.tar; else shasum -a 256 image.oci.tar; fi) > "$out/image.oci.tar.sha256"
printf 'OCI archive: %s/image.oci.tar\n' "$out"
