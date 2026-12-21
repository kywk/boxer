#!/bin/sh
# Stage a new GUI tree. Never edit the supplied Manager or editor.
set -eu
here=$(CDPATH='' cd "$(dirname "$0")" && pwd)
gui=${1:?usage: install.sh GUI NEW_DIRECTORY [EDITOR_DIST]}
out=${2:?missing output directory}
editor=${3:-"$here/preview"}
fail() { echo "$*" >&2; exit 1; }
case "$(cat "$gui/build.sha1")" in
  22ddfed3bd5a52dd5f3b65d7dc888e95158685e0) entry=index.DAqz7G8e.3_10_0_0.js; mode=enterprise ;;
  3430b0b56d335b570efbf30878bb7973c5ab22bd) entry=index-Bu3lGFbP.js; mode=oss ;;
  *) fail 'Unsupported Manager build' ;;
esac
  grep -Fq "/__km_base__/assets/$entry" "$gui/index.html" &&
  grep -q '</body>' "$gui/index.html" &&
  ! grep -q 'boxer-manager-' "$gui/index.html" || fail 'Manager build mismatch or already installed'
[ -f "$editor/index.html" ] || fail 'Missing Editor index.html'
[ -z "$(find "$editor" -type l -print)" ] || fail 'Editor symlinks unsupported'
host=host.js
if [ "$#" -gt 3 ]; then
  [ "$#" -eq 7 ] && [ "$4" = --managed ] || fail 'Expected EDITOR_DIST --managed GUI_WORKSPACE WORKSPACE_ID TARGET_ID'
  for id in "$5" "$6" "$7"; do
    case "$id" in ''|*[!a-zA-Z0-9_-]*) fail 'Invalid managed mapping' ;; esac
  done
  [ "$mode" != oss ] || [ "$5" = default ] || fail 'OSS requires default workspace'
  grep -q '</body>' "$editor/index.html" || fail 'Missing Editor body'
  host=managed.js
  mode="$mode,$5,$6,$7"
fi
mkdir "$out"
cp -R "$gui/." "$out/"
# Unique path avoids the Manager 90-day JS cache.
folder=boxer-manager-$(date +%s)-$$
mkdir "$out/$folder"
cp "$here/$host" "$here/protocol.js" "$here/graph.js" "$out/$folder/"
cp -R "$editor" "$out/$folder/editor"
if [ "$host" = managed.js ]; then
  sed "s|</body>|<script type=\"module\" src=\"../managed.js?$mode\"></script></body>|" "$editor/index.html" > "$out/$folder/editor/index.html"
fi
sed "s|</body>|<script type=\"module\" src=\"/__km_base__/$folder/$host?$mode\"></script></body>|" "$gui/index.html" > "$out/index.html"
echo "$folder"
