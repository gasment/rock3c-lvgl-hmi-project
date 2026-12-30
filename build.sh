#!/bin/sh
set -eu
cd "$(dirname "$0")"
if [ -x .tools/usr/lib/go-1.26/bin/go ]; then
    PATH="$PWD/.tools/usr/lib/go-1.26/bin:$PATH"
    export PATH
fi
export GOCACHE="${GOCACHE:-$PWD/.cache/go-build}" GOMODCACHE="${GOMODCACHE:-$PWD/.cache/go-mod}"
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/hmi-gateway ./backend
