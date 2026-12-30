#!/bin/sh
# Build the three native ARM64 programs with the WSL Debian 12 cross toolchain.
set -eu

repo=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
root=${HMI_AARCH64_ROOT:-"$repo/.cache/cross-aarch64"}
build=${HMI_BUILD_DIR:-"$repo/.cache/build-aarch64"}
native=${HMI_NATIVE_DIR:-"$repo/bin"}
toolchain="$repo/linux/gateway/aarch64-debian12.cmake"

if [ ! -x "$root/bin/hmi-aarch64-gcc" ] || [ ! -d "$root/sysroot" ]; then
    echo "ARM64 toolchain not prepared. Run: sh tools/setup-arm64-toolchain.sh" >&2
    exit 1
fi
if [ -n "${HMI_LVGL_SOURCE:-}" ]; then
    lvgl=$(CDPATH= cd -- "$HMI_LVGL_SOURCE" && pwd)
    set -- -DCMAKE_TOOLCHAIN_FILE="$toolchain" -DCMAKE_BUILD_TYPE=Release \
        -DHMI_AARCH64_ROOT="$root" -DFETCHCONTENT_SOURCE_DIR_LVGL="$lvgl"
else
    set -- -DCMAKE_TOOLCHAIN_FILE="$toolchain" -DCMAKE_BUILD_TYPE=Release \
        -DHMI_AARCH64_ROOT="$root"
fi

jobs=${HMI_JOBS:-$(nproc)}
cmake -S "$repo/linux/lvgl-hmi" -B "$build" "$@"
cmake --build "$build" --parallel "$jobs" \
    --target lvgl96-drm-test hmi-splash hmi-resource-import

mkdir -p "$native"
for pair in "rock3c-lvgl-hmi:lvgl-status-arm64" \
    "hmi-splash:hmi-splash-arm64" \
    "hmi-resource-import:hmi-resource-import-arm64"; do
    source_file=${pair%%:*}
    target_file=${pair#*:}
    readelf -h "$build/$source_file" | grep -q 'AArch64'
    install -m 0755 "$build/$source_file" "$native/$target_file"
done
sha256sum "$native/lvgl-status-arm64" "$native/hmi-splash-arm64" \
    "$native/hmi-resource-import-arm64"
