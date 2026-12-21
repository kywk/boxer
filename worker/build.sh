#!/bin/sh
# Run inside a disposable Alpine Linux builder with /out mounted.
set -eu
arch=$1
version=$2
case "$(uname -m):$arch" in aarch64:arm64|x86_64:amd64) ;; *) exit 1;; esac
case "$version" in ''|*[!A-Za-z0-9.+-]*) exit 1;; esac

apk add --no-cache gcc linux-headers musl-dev=1.2.5-r13 jq-dev=1.8.2-r0 \
    jq-doc=1.8.2-r0 oniguruma-dev=6.9.10-r0 libseccomp-dev=2.6.2-r0 libseccomp-static=2.6.2-r0
name=boxer-jq-worker-$version-linux-$arch
mkdir /out/"$name"
cd /out/"$name"
gcc -std=c11 -Wall -Wextra -Werror -O2 -fstack-protector-strong -static -s \
    -Wl,-z,noexecstack /src/*.c -ljq -lonig -lseccomp -lm -o boxer-jq-worker
if readelf -l -d boxer-jq-worker | grep -Eq 'INTERP|NEEDED'; then exit 1; fi
{
    echo "worker=$version protocol=1 linux/$arch Linux>=4.14 seccomp-filter required"
    echo 'Static musl, jq, Oniguruma and libseccomp. No host libc required.'
    apk info -v | grep -E '^(musl-dev|jq-dev|oniguruma-dev|libseccomp-static|gcc|linux-headers)-[0-9]' | sort
} > dependencies.txt
cp /usr/share/doc/jq/COPYING jq-COPYING
cp /src/NOTICE /src/self-test.sh .
sha256sum boxer-jq-worker dependencies.txt jq-COPYING NOTICE self-test.sh > SHA256SUMS
cd ..
tar czf "$name.tar.gz" "$name"
