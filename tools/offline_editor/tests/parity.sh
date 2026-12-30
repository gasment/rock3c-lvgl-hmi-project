#!/usr/bin/env bash
set -eu
cd "$(dirname "$0")/../../.."
export OFFLINE_CAPTURE="$(realpath "${1:?Pass a browser capture JSON file}")"
if [[ -x .tools/usr/lib/go-1.26/bin/go ]]; then export PATH="$PWD/.tools/usr/lib/go-1.26/bin:$PATH"; fi
export GOCACHE="${GOCACHE:-$PWD/.cache/go-build}" GOMODCACHE="${GOMODCACHE:-$PWD/.cache/go-mod}"
mkdir -p .cache/offline-core
python3 - <<'PY'
import json,pathlib
p=pathlib.Path.cwd()
(p/'.cache/offline-core/parity.json').write_text(json.dumps({'Replace':{str(p/'backend/zz_offline_parity_test.go'):str(p/'tools/offline_editor/tests/parity.go.txt')}}))
PY
CGO_ENABLED=0 go test -overlay=.cache/offline-core/parity.json -vet=off ./backend -run '^TestOfflineParity$' -count=1 -v
