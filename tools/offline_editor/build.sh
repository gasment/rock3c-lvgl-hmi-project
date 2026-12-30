#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
if [[ -x .tools/usr/lib/go-1.26/bin/go ]]; then export PATH="$PWD/.tools/usr/lib/go-1.26/bin:$PATH"; fi
export GOCACHE="${GOCACHE:-$PWD/.cache/go-build}" GOMODCACHE="${GOMODCACHE:-$PWD/.cache/go-mod}"
out=tools/offline_editor
mkdir -p .cache/offline-core
python3 "$out/build.py" core
gofmt -w .cache/offline-core/*.go
GOOS=js GOARCH=wasm CGO_ENABLED=0 go build -overlay=.cache/offline-core/overlay.json -trimpath -ldflags='-s -w' -o .cache/offline-core/editor.wasm ./.cache/offline-core
if [[ ${1:-} != --core ]];then
  python3 "$out/site.py"
fi
