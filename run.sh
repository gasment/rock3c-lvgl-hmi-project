#!/bin/sh
set -eu
cd "$(dirname "$0")"
test -x ./bin/hmi-gateway || { echo "请先运行 ./build.sh" >&2; exit 1; }
exec ./bin/hmi-gateway serve "$@"
