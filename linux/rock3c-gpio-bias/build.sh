#!/bin/sh
set -eu
repo=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
release=6.1.84-10-rk2410-nocsf
headers=${HMI_GPIO_HEADERS:-"$repo/.cache/headers-$release"}
cross=${HMI_AARCH64_ROOT:-"$repo/.cache/cross-aarch64"}/bin/hmi-aarch64-
if [ "$(uname -m)" = aarch64 ]; then
    headers=${HMI_GPIO_HEADERS:-"/usr/src/linux-headers-$release"}
    cross=
fi
out=${HMI_NATIVE_DIR:-"$repo/bin"}
mkdir -p "$out"
out=$(CDPATH= cd -- "$out" && pwd)
if [ ! -f "$headers/include/config/kernel.release" ] ||
   [ "$(cat "$headers/include/config/kernel.release")" != "$release" ]; then
    echo "Missing ROCK 3C Linux headers for $release in $headers" >&2
    exit 1
fi
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cp -a "$headers" "$work/kernel"
mkdir "$work/module"
cp "$repo/linux/rock3c-gpio-bias/"*.c "$repo/linux/rock3c-gpio-bias/Makefile" "$work/module/"
# The board headers ship ARM64 host tools. Rebuild only in a disposable copy.
cd "$work/kernel"
cc -O2 -o scripts/basic/fixdep scripts/basic/fixdep.c
cc -O2 -o scripts/mod/modpost scripts/mod/modpost.c scripts/mod/file2alias.c scripts/mod/sumversion.c
make ARCH=arm64 CROSS_COMPILE="$cross" M="$work/module" modules
"$cross"readelf -h "$work/module/hmi_gpio_bias.ko" | grep -q AArch64
cd "$repo"
install -m 0644 "$work/module/hmi_gpio_bias.ko" "$out/hmi_gpio_bias.ko"
