#!/bin/sh
set -eu
. /boxer-chart/common.sh

artifact_roots "$1" "$2"

# The carrier uses the same verified, extracted packages as the prebuilt image.
# Stage each tree inside the dedicated emptyDir so an init retry can recover.
install_tree() {
    source=$1
    destination=$2
    if [ -d "$destination" ]; then
        cmp -s "$source/SHA256SUMS" "$destination/SHA256SUMS" || fail 'Existing staged package differs from carrier'
        verify_tree "$destination"
        return
    fi

    stage="$destination.partial"
    if [ -d "$stage" ]; then
        chmod -R u+rwX "$stage"
        rm -rf "$stage"
    fi
    mkdir -p "$stage"
    cp -R "$source/." "$stage/"
    verify_tree "$stage"
    mv "$stage" "$destination"
}

install_tree "$plugin_root" "/boxer-install/plugins/$plugin_version"
install_tree "$worker_root" "/boxer-install/workers/$worker_version"
