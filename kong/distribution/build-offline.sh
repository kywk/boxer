#!/bin/sh
# A single-platform build from a base already loaded into the local Docker engine.
set -eu
umask 022

if [ "$#" -ne 4 ]; then
  echo "Usage: $0 BOXER_ARCHIVE WORKER_DIR OUTPUT_DIR amd64|arm64" >&2
  exit 2
fi
case "$4" in amd64|arm64) ;; *) echo "Unsupported architecture: $4" >&2; exit 2 ;; esac
here=$(CDPATH= cd "$(dirname "$0")" && pwd -P)
kong_image=${KONG_IMAGE:-kong:3.9.1}
kong_version=${KONG_VERSION:-3.9.1}
worker_version=${WORKER_VERSION:-0.1.0-dev}
arch=$4

# Resolve the local image ID before building, so a missing/tag-changed base cannot trigger a pull.
base_id=$(docker image inspect --format '{{.Id}}' "$kong_image")
platform=$(docker image inspect --format '{{.Os}}/{{.Architecture}}' "$base_id")
[ "$platform" = "linux/$arch" ] || { echo "Local base platform is $platform" >&2; exit 1; }
mkdir "$3"
out=$(CDPATH= cd "$3" && pwd -P)
docker image inspect --format '{"configDigest":{{json .Id}},"platform":"{{.Os}}/{{.Architecture}}","repoDigests":{{json .RepoDigests}}}' "$base_id" > "$out/base.json"

boxer_version=$(python3 -B "$here/prepare.py" "$out/context" "$1" "$2" "$arch" \
  --kong-version "$kong_version" --worker-version "$worker_version")

# The legacy local builder resolves FROM by image ID without a registry lookup.
# The Dockerfile has only assembly instructions and does not execute target binaries.
DOCKER_BUILDKIT=0 docker build --pull=false --network=none --no-cache --force-rm \
  --platform "linux/$arch" --iidfile "$out/image-id" \
  --build-arg "KONG_IMAGE=$base_id" --build-arg "TARGETARCH=$arch" \
  --build-arg "BOXER_VERSION=$boxer_version" --build-arg "WORKER_VERSION=$worker_version" \
  --build-arg "BOXER_PLUGINS=${BOXER_PLUGINS:-bundled,boxer}" \
  --build-arg "BOXER_EXTRA_LUA_PATH=${BOXER_EXTRA_LUA_PATH:-;}" \
  --label "org.opencontainers.image.base.name=$kong_image" "$out/context"

image_id=$(cat "$out/image-id")
docker image save --output "$out/image.tar" "$image_id"
python3 -B "$here/oci-info.py" "$out/image.tar" --arch "$arch" > "$out/image-platforms.json"
(cd "$out" && if command -v sha256sum >/dev/null 2>&1; then sha256sum image.tar; else shasum -a 256 image.tar; fi) > "$out/image.tar.sha256"
printf 'Image: %s\nArchive: %s/image.tar\n' "$image_id" "$out"
