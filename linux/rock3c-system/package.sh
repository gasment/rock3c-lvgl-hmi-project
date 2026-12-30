#!/bin/bash
set -euo pipefail

cd -- "$(dirname -- "$0")"
if (( $# != 4 )); then
    printf '用法: %s <内核版本> <rock3c_panel.ko 绝对路径> <rock3c-touch 绝对路径> <压缩包绝对路径>\n' "$0" >&2
    exit 2
fi
version=$1
module=$2
touch=$3
archive=$4
[[ $version =~ ^[[:alnum:]_.+-]+$ ]]
[[ -s $module && -x $touch ]]
[[ $(modinfo -F vermagic "$module" | cut -d' ' -f1) == "$version" ]]
staging=$(mktemp -d)
trap 'rm -rf -- "$staging"' EXIT
name=rock3c-display-system
target="$staging/$name"
mkdir -p "$target/modules/$version" "$target/bin" "$target/source"
cp -- install.sh remove-desktop.sh rock3c-displayctl profiles.awk README.md "$target/"
cp -a -- board "$target/board"
cp -- Makefile rock3c_panel.c ../rock3c-touch.c "$target/source/"
install -m 0644 "$module" "$target/modules/$version/rock3c_panel.ko"
install -m 0755 "$touch" "$target/bin/rock3c-touch"

# Share the timings and initialization bytes with the verified board bring-up.
# DT rotation=90 advertises "Right Side Up", which Mutter maps to XRandR right.
awk '/^\/dts-v1\/;/ {copy=1} /^DTS$/ && copy {exit} copy {print}' ../rock3c-dsi-test.sh |
    sed -e 's/compatible = "simple-panel-dsi";/compatible = "waveshare,rock3c-10.1-dsi-touch-a";\
        waveshare,mcu-i2c-bus = <\&i2c3>;\
        rotation = <90>;/' \
        -e 's/dsi,flags = <0xc11>;/dsi,flags = <0xc13>;/' >"$target/board/rock3c-dsi.dts"
grep -q 'waveshare,rock3c-10.1-dsi-touch-a' "$target/board/rock3c-dsi.dts"
dtc -@ -I dts -O dtb -o "$target/board/rock3c-dsi.dtbo" "$target/board/rock3c-dsi.dts"
tar -C "$staging" -czf "$archive" "$name"
sha256sum "$archive"
