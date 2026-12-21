#!/bin/sh
set -eu
cd "$(dirname "$0")"
w=./boxer-jq-worker
printf '.x' | "$w" --protocol 1 --mode check --program-bytes 2
result=$(printf '.x{"x":42}' | "$w" --protocol 1 --mode single --program-bytes 2)
test "$result" = 42
code=0
printf 'range(65)null' | "$w" --protocol 1 --mode array --program-bytes 9 || code=$?
test "$code" = 5
