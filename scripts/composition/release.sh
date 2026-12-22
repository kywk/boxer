#!/bin/sh
# Package the sources in this checkout and install the resulting immutable bundles.
set -eu
umask 022
export COPYFILE_DISABLE=1

fail() {
  printf '%s\n' "$*" >&2
  exit 1
}

usage() {
  cat >&2 <<'EOF'
Usage:
  release.sh package boxer|boxer-jq OUTPUT_DIR
  release.sh package editor OUTPUT_DIR VERSION
  release.sh package cli OUTPUT_DIR VERSION
  release.sh package manager-ui OUTPUT_DIR VERSION [UI_PROJECT]
  release.sh verify ARCHIVE.tar.gz|ARCHIVE.all.rock|INSTALLED_DIR
  release.sh install ARCHIVE.tar.gz INSTALL_PARENT
  release.sh deploy ARCHIVE INSTALL_PARENT VERSION SOURCE_COMMIT SHA256
  release.sh preflight INSTALLED_DIR
  release.sh remove ARCHIVE INSTALL_PARENT VERSION SOURCE_COMMIT SHA256 --confirmed-unused

Boxer package/deploy/preflight/remove and rock verification require boxer.py and Python 3.9+.
Deploy runs as the Gateway user and prints proposed settings without editing Kong.
Remove only after protecting routes, disabling Boxer and checking all references.

KONG_EXPECTED_VERSION defaults to 3.10.0.0. GOOS/GOARCH select the CLI platform.
CLI and UI builds use local dependency caches only. UI_PROJECT defaults to frontend/b1.
EOF
  exit 2
}

stage=
lock=
publishing=
cleanup() {
  if [ -n "$publishing" ] && [ ! -e "$publishing" ]; then
    rm -f "$publishing.sha256"
  fi
  [ -z "$stage" ] || rm -rf "$stage"
  [ -z "$lock" ] || rmdir "$lock"
}
trap cleanup EXIT
trap 'exit 1' HUP INT TERM

safe_label() {
  case "$1" in
    ''|[!A-Za-z0-9]*|*[!A-Za-z0-9._-]*) fail "Invalid package label: $1" ;;
  esac
}

sha256() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$@"
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$@"
  else
    fail 'Need sha256sum or shasum'
  fi
}

# Use relative paths, so the same manifest is verified after relocation.
tree_sums() (
  cd "$1" || exit 1
  special=$(find . ! -type f ! -type d -print) || exit 1
  [ -z "$special" ] || fail "Bundle contains links or special files: $special"
  files=$(find . -type f ! -path './SHA256SUMS' -print) || exit 1
  [ -n "$files" ] || fail 'Empty bundle'
  printf '%s\n' "$files" | LC_ALL=C sort | while IFS= read -r file; do
    sha256 "$file" || exit 1
  done
)

verify_tree() {
  [ -f "$1/SHA256SUMS" ] || fail "Missing manifest: $1/SHA256SUMS"
  actual=$(tree_sums "$1") || fail "Cannot hash bundle: $1"
  [ "$actual" = "$(cat "$1/SHA256SUMS")" ] || fail "Bundle checksum mismatch: $1"
  printf 'Verified files: %s\n' "$1"
}

verify_archive() (
  cd "$(dirname "$1")" || exit 1
  archive=$(basename "$1")
  case "$archive" in *.tar.gz) ;; *) fail 'Expected a .tar.gz bundle' ;; esac
  safe_label "${archive%.tar.gz}"
  [ -f "$archive" ] && [ -f "$archive.sha256" ] || fail "Missing archive or checksum: $archive"
  actual=$(sha256 "$archive")
  [ "$actual" = "$(cat "$archive.sha256")" ] || fail "Archive checksum mismatch: $archive"
  printf 'Verified archive: %s\n' "$archive"
)

acquire_lock() {
  mkdir "$1" || fail "Package operation already in progress: $1"
  lock=$1
}

handler_version() {
  sed -nE "s/.*VERSION[[:space:]]*=[[:space:]]*['\"]([^'\"]+)['\"].*/\1/p" "$1"
}

install_bundle() {
  archive=$(cd "$(dirname "$1")" && printf '%s/%s\n' "$(pwd -P)" "$(basename "$1")")
  verify_archive "$archive"
  name=$(basename "$archive" .tar.gz)
  mkdir -p "$2"
  parent=$(cd "$2" && pwd -P)
  dest="$parent/$name"
  acquire_lock "$parent/.$name.install-lock"
  [ ! -e "$dest" ] && [ ! -L "$dest" ] || fail "Already installed: $dest"
  stage=$(mktemp -d "$parent/.install-XXXXXX")

  # Require a single versioned bundle directory and regular files/directories.
  tar -tzf "$archive" > "$stage/members"
  awk -v root="$name" '
    $0 != root && index($0, root "/") != 1 { exit 1 }
    { sub(/\/$/, "") }
    /(^|\/)\.\.?(\/|$)/ || /\/\// || seen[$0]++ { exit 1 }
    END { if (NR == 0) exit 1 }
  ' "$stage/members" || fail 'Unexpected archive member path'
  tar -tvzf "$archive" > "$stage/types"
  awk 'substr($1,1,1) != "-" && substr($1,1,1) != "d" { exit 1 }' "$stage/types" || fail 'Unexpected archive member type'
  tar --no-same-owner --no-same-permissions -xzf "$archive" -C "$stage"
  verify_tree "$stage/$name"
  installed_component=$(cat "$stage/$name/COMPONENT")
  case "$installed_component" in boxer|boxer-jq|cli|manager-ui|editor) ;; *) fail 'Unknown bundle component' ;; esac
  mv "$stage/$name" "$dest"
  printf 'Installed: %s\n' "$dest"
  case "$installed_component" in
    boxer|boxer-jq)
      printf 'Kong plugin: %s\nLua search path entry: %s/?.lua\n' "$installed_component" "$dest"
      ;;
  esac
}

package_plugin() {
  plugin_dir="$payload/kong/plugins/$component"
  mkdir -p "$plugin_dir"
  # Include every Lua module in this plugin, including nested modules and workers.
  (
    cd "$repo/kong/plugins/$component"
    [ -z "$(find . -type l -print)" ] || fail 'Plugin source contains symlinks'
    files=$(find . -type f \( -name '*.lua' -o -name 'README.md' -o -name 'LICENSE*' -o -name 'NOTICE*' -o -name 'COPYING*' \) -print)
    printf '%s\n' "$files" | while IFS= read -r file; do
      mkdir -p "$plugin_dir/$(dirname "$file")"
      cp "$file" "$plugin_dir/$file"
    done
  )
  [ -f "$plugin_dir/handler.lua" ] && [ -f "$plugin_dir/schema.lua" ] || fail 'Incomplete plugin'
  [ "$(handler_version "$plugin_dir/handler.lua")" = "$version" ] || fail 'Plugin version changed during packaging'
  [ -s "$plugin_dir/worker.lua" ] || fail "Missing $component worker.lua"
  if [ "$component" = boxer ]; then
    cp "$repo/kong/README.md" "$payload/README.md"
  fi
  cp "$repo/scripts/composition/check-kong.sh" "$repo/scripts/composition/check-kong.lua" "$payload/"
  printf '%s\n' "$kong_version" > "$payload/KONG_VERSION"
  cat > "$payload/BUILDINFO.txt" <<EOF
source=kong/plugins/$component
handler_version=$version
expected_kong_version=$kong_version
runtime=Kong and its Lua/OpenResty modules
native_requirements=provided by the selected Kong installation; run check-kong.sh
EOF
  {
    printf '\nLua modules (direct string requires)\n'
    find "$plugin_dir" -type f -name '*.lua' -exec sed -nE "s/.*require[[:space:]]*\(?[[:space:]]*['\"]([^'\"]+)['\"].*/\1/p" {} + | LC_ALL=C sort -u
    printf '\nNative paths, libraries and symbols referenced by the Lua files\n'
    for dependency in /usr/bin/prlimit /usr/local/bin/luajit /usr/local/kong/lib/libjq.so.1 libseccomp.so.2 CRYPTO_memcmp; do
      if find "$plugin_dir" -type f -name '*.lua' -exec grep -lF "$dependency" {} + | grep -q .; then
        printf '%s\n' "$dependency"
      fi
    done
  } >> "$payload/BUILDINFO.txt"
  cat > "$payload/Dockerfile" <<EOF
ARG KONG_IMAGE=kong/kong-gateway:$kong_version
FROM \${KONG_IMAGE}
COPY . /opt/boxer/
ENV KONG_LUA_PACKAGE_PATH="/opt/boxer/?.lua;;" \\
    KONG_PLUGINS="bundled,$component"
EOF
}

prepare_go() {
  export GOWORK=off GOTOOLCHAIN=local GOPROXY=off GONOPROXY=none GOSUMDB=off CGO_ENABLED=0
  cp -R "$repo/contracts" "$stage/contracts"
  [ -z "$(find "$stage/contracts" -type l -print)" ] || fail 'Go source contains symlinks'
  mkdir -p "$payload/build"
  (cd "$stage/contracts" && cp go.mod go.sum "$payload/build/" && go mod verify)
}

check_go_locks() {
  for file in go.mod go.sum; do
    cmp -s "$stage/contracts/$file" "$payload/build/$file" || fail "Changed $file during build"
  done
}

package_cli() {
  prepare_go
  mkdir -p "$payload/bin" "$payload/examples"
  (
    cd "$stage/contracts"
    go build -mod=readonly -trimpath -buildvcs=false -o "$payload/bin/" ./cmd/boxer ./cmd/boxer-jq-config
  )
  check_go_locks
  cp "$repo/docs/composition/examples/"*.yaml "$repo/kong/tests/boxer-jq/delegation.yaml" "$payload/examples/"
  (
    cd "$payload"
    printf 'source=contracts/cmd/boxer,contracts/cmd/boxer-jq-config\nrelease=%s\n' "$version"
    go version
    go version -m bin/*
  ) > "$payload/BUILDINFO.txt"
}

package_ui() {
  prepare_go
  # Preserve relative imports and engine/build.sh's path to contracts.
  ui="$stage/frontend/b1"
  shared="$stage/frontend/manager-integration"
  mkdir -p "$ui" "$shared"
  cp "$repo/frontend/manager-integration/protocol.js" "$repo/frontend/manager-integration/graph.js" \
    "$repo/frontend/manager-integration/i18n.js" "$shared/"
  tar -C "$project" --exclude='node_modules' --exclude='dist' --exclude='.git' \
    --exclude='public/engine' --exclude='.env*' --exclude='.npmrc' --exclude='.DS_Store' -cf "$stage/ui-source.tar" .
  tar -xf "$stage/ui-source.tar" -C "$ui"
  [ -z "$(find "$ui" -type l -print)" ] || fail 'UI source contains symlinks'
  (
    cd "$ui"
    test -f package.json && test -f package-lock.json || fail 'UI requires package.json and package-lock.json'
    npm ci --offline --no-audit --no-fund --engine-strict
    if [ "$component" = editor ]; then
      GOFLAGS='-mod=readonly -buildvcs=false' npm_config_offline=true npm run build:editor
      dist=editor/dist
      grep -q '</body>' "$dist/index.html" || fail 'Missing Editor body for Manager --managed'
    else
      GOFLAGS='-mod=readonly -buildvcs=false' sh engine/build.sh
      rm -f public/engine/.gitignore
      npm_config_offline=true npm run build -- --base=./
      dist=dist
    fi
    [ -s "$dist/index.html" ] || fail "UI build did not produce $dist/index.html"
    for asset in boxer.wasm worker.js; do
      [ -s "$dist/engine/$asset" ] && cmp -s "public/engine/$asset" "$dist/engine/$asset" ||
        fail "Missing or changed $dist/engine/$asset"
    done
    cp -R "$dist" "$payload/web"
    cp package.json package-lock.json "$payload/build/"
  )
  check_go_locks
  {
    printf 'source=%s\nrelease=%s\nbase=./\n' "${project#"$repo/"}" "$version"
    go version
    printf 'node='; node --version
    printf 'npm='; npm --version
  } > "$payload/BUILDINFO.txt"
}

package_bundle() {
  component=$1
  output=$2
  shift 2
  script_dir=$(cd "$(dirname "$0")" && pwd -P)
  repo=$(cd "$script_dir/../.." && pwd -P)

  case "$component" in
    boxer|boxer-jq)
      [ "$#" -eq 0 ] || usage
      version=$(handler_version "$repo/kong/plugins/$component/handler.lua")
      safe_label "$version"
      kong_version=${KONG_EXPECTED_VERSION:-3.10.0.0}
      safe_label "$kong_version"
      name="$component-$version"
      ;;
    cli)
      [ "$#" -eq 1 ] || usage
      version=$1
      safe_label "$version"
      export GOWORK=off GOTOOLCHAIN=local
      target_os=$(go env GOOS)
      target_arch=$(go env GOARCH)
      safe_label "$target_os"
      safe_label "$target_arch"
      name="boxer-cli-$version-$target_os-$target_arch"
      ;;
    manager-ui|editor)
      if [ "$component" = editor ]; then [ "$#" -eq 1 ] || usage; fi
      [ "$#" -ge 1 ] && [ "$#" -le 2 ] || usage
      version=$1
      safe_label "$version"
      project=$(cd "$repo/${2:-frontend/b1}" && pwd -P)
      case "$project" in "$repo/frontend"|"$repo/frontend/"*) ;; *) fail 'UI_PROJECT must be within this checkout frontend directory' ;; esac
      name="boxer-$component-$version"
      ;;
    *) usage ;;
  esac

  mkdir -p "$output"
  output=$(cd "$output" && pwd -P)
  archive="$name.tar.gz"
  acquire_lock "$output/.$name.package-lock"
  for file in "$output/$archive" "$output/$archive.sha256"; do
    [ ! -e "$file" ] && [ ! -L "$file" ] || fail "Already exists: $file"
  done
  stage=$(mktemp -d "$output/.package-XXXXXX")
  payload="$stage/$name"
  notices="LICENSE LICENSE.txt LICENSE.md NOTICE NOTICE.txt NOTICE.md COPYING COPYING.txt COPYING.md"
  if [ "$component" = boxer ]; then
    # Freeze plugin inputs, excluding untracked and ignored checkout files.
    commit=$(git -C "$repo" rev-parse HEAD)
    set -- kong/plugins/boxer kong/README.md scripts/composition/check-kong.sh scripts/composition/check-kong.lua
    changes=$(git -C "$repo" status --porcelain -- "$@" $notices)
    [ -z "$changes" ] || fail "Commit Boxer source changes before packaging"
    tracked=$(git -C "$repo" ls-tree --name-only "$commit" -- $notices)
    for notice in $tracked; do set -- "$@" "$notice"; done
    mkdir "$stage/source"
    git -C "$repo" ls-tree -rz --name-only "$commit" -- "$@" > "$stage/sources"
    git -C "$repo" archive "$commit" -- "$@" > "$stage/source.tar"
    tar -xf "$stage/source.tar" -C "$stage/source"
    repo="$stage/source"
    [ -z "$(find "$repo" -type l -print)" ] || fail 'Boxer source contains symlinks'
    rock=kong-plugin-boxer-$version-1
    for suffix in rockspec all.rock rockspec.sha256 all.rock.sha256; do
      [ ! -e "$output/$rock.$suffix" ] && [ ! -L "$output/$rock.$suffix" ] ||
        fail "Already exists: $output/$rock.$suffix"
    done
  fi
  mkdir "$payload"
  printf '%s\n' "$component" > "$payload/COMPONENT"
  printf '%s\n' "$version" > "$payload/VERSION"
  case "$component" in
    boxer|boxer-jq) package_plugin ;;
    cli) package_cli ;;
    manager-ui|editor) package_ui ;;
  esac
  for notice in $notices; do
    if [ -f "$repo/$notice" ]; then cp "$repo/$notice" "$payload/"; fi
  done
  if [ "$component" = boxer ]; then
    python3 "$script_dir/boxer.py" inventory "$payload" "$commit" "$repo" "$stage/sources"
  fi
  tree_sums "$payload" > "$payload/SHA256SUMS"
  (
    cd "$stage"
    # Keep host-specific extended attributes and ACLs out of the portable archive.
    tar --no-xattrs --no-acls -czf "$archive" "$name"
    sha256 "$archive" > "$archive.sha256"
  )
  if [ "$component" = boxer ]; then
    python3 "$script_dir/boxer.py" rock "$payload"
    mv "$stage/$rock".* "$output/"
    cat "$output/$rock".*.sha256
  fi
  publishing="$output/$archive"
  mv "$stage/$archive.sha256" "$publishing.sha256"
  mv "$stage/$archive" "$publishing"
  publishing=
  printf 'Package: %s\n' "$output/$archive"
  cat "$output/$archive.sha256"
}

[ "$#" -gt 0 ] || usage
command=$1
shift
case "$command" in
  package) [ "$#" -ge 2 ] || usage; package_bundle "$@" ;;
  deploy|remove|preflight) exec python3 "$(dirname "$0")/boxer.py" "$command" "$@" ;;
  verify)
    case "${1:-}" in *.rock) exec python3 "$(dirname "$0")/boxer.py" verify "$@" ;; esac
    [ "$#" -eq 1 ] || usage
    if [ -d "$1" ]; then verify_tree "$1"; else verify_archive "$1"; fi
    ;;
  install) [ "$#" -eq 2 ] || usage; install_bundle "$@" ;;
  *) usage ;;
esac
