#!/bin/sh
set -eu
cd "$(dirname "$0")/../.."
docker run --rm --pull=never --network none -v "$PWD/kong:/boxer/kong:ro" \
  --entrypoint sh kong/kong-gateway:3.10.0.0 -ec '
    umask 077
    cd /tmp
    openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=test-ca \
      -keyout ca.key -out ca.crt 2>/dev/null
    for name in server client wrong; do
      openssl req -newkey rsa:2048 -nodes -subj /CN=$name \
        -keyout $name.key -out $name.csr 2>/dev/null
      echo "subjectAltName=DNS:$name" > ext
      if [ "$name" = server ]; then echo "subjectAltName=DNS:127.0.0.1,IP:127.0.0.1" > ext; fi
      openssl x509 -req -days 1 -in $name.csr -CA ca.crt -CAkey ca.key \
        -CAcreateserial -extfile ext -out $name.crt 2>/dev/null
    done
    resty -I /boxer --http-include /boxer/kong/tests/auth.conf /boxer/kong/tests/auth.lua > /tmp/result
    grep "^PASS D5 " /tmp/result
  '
