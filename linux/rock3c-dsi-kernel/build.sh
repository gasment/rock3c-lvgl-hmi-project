#!/bin/bash
set -euo pipefail
project=$(cd "$(dirname "$0")" && pwd)
if [[ $# != 4 ]]; then
    printf '用法：%s <Radxa 内核源码> <构建目录> <原厂 .config> <原厂 Module.symvers>\n' "$0" >&2
    exit 2
fi
kernel=$(realpath "$1")
build=$(realpath -m "$2")
config=$(realpath "$3")
vendor_symbols=$(realpath "$4")
release=6.1.84-10-rk2410-nocsf
test -s "$config" && test -s "$vendor_symbols"
if git -C "$kernel" apply --check "$project/0001-waveshare-live-dcs.patch"; then
    git -C "$kernel" apply "$project/0001-waveshare-live-dcs.patch"
else
    git -C "$kernel" apply --reverse --check "$project/0001-waveshare-live-dcs.patch"
fi
mkdir -p "$build"
cp "$config" "$build/.config"
args=(-C "$kernel" O="$build" ARCH=arm64 CROSS_COMPILE="\${CROSS_COMPILE:-aarch64-linux-gnu-}" CC="\${KERNEL_CC:-aarch64-linux-gnu-gcc-12}" LOCALVERSION=-10-rk2410-nocsf)
export KBUILD_BUILD_VERSION=10
make "\${args[@]}" olddefconfig
test "$(make -s "\${args[@]}" kernelrelease)" = "$release"
make -j "\${KERNEL_JOBS:-12}" "\${args[@]}" Image
"$project/verify-abi.sh" "$vendor_symbols" "$build/vmlinux.symvers"
"$project/package.sh" "$build"
