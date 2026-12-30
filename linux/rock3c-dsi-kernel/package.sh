#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")"
[[ $# == 1 ]] || { printf '用法：%s <编译输出目录的绝对路径>\n' "$0" >&2; exit 2; }
out=$1
release=6.1.84-10-rk2410-nocsf
image="$out/arch/arm64/boot/Image"
[[ $out = /* && -s $image ]]
[[ $(<"$out/include/config/kernel.release") == "$release" ]]
magic=$(od -An -tx1 -j56 -N4 "$image" | tr -d '[:space:]')
[[ $magic == 41524d64 ]] || { printf '需要未压缩的 ARM64 Image\n' >&2; exit 1; }
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
install -D -m 0644 "$image" "$root/boot/vmlinuz-$release-rock3c-dsi"
install -D -m 0644 README.md "$root/usr/share/doc/rock3c-dsi-kernel/README.md"
install -m 0644 0001-waveshare-live-dcs.patch "$root/usr/share/doc/rock3c-dsi-kernel/"
install -d "$root/DEBIAN" ../../bin
cat > "$root/DEBIAN/prerm" <<'REMOVE'
#!/bin/sh
set -eu
if [ "$1" = remove ] && [ -r /boot/extlinux/extlinux.conf ] &&
    grep -Fq '/boot/vmlinuz-6.1.84-10-rk2410-nocsf-rock3c-dsi' /boot/extlinux/extlinux.conf; then
    /usr/local/sbin/rock3c-displayctl remove-fast-kernel
fi
REMOVE
chmod 0755 "$root/DEBIAN/prerm"
cat > "$root/DEBIAN/control" <<'CONTROL'
Package: rock3c-dsi-kernel
Version: 6.1.84-10+qthmi1
Architecture: arm64
Maintainer: Qt HMI project
Depends: linux-image-6.1.84-10-rk2410-nocsf (= 6.1.84-10)
Section: kernel
Priority: optional
Description: ROCK 3C kernel image for Qt HMI fast DSI display control
 Provides the dedicated DSI boot image with video-mode display on and off.
 Uses the installed Radxa module ABI and preserves the stock boot image.
CONTROL
archive="../../bin/rock3c-dsi-kernel_6.1.84-10+qthmi1_arm64.deb"
dpkg-deb --root-owner-group --build "$root" "$archive"
(cd ../../bin && sha256sum "${archive##*/}" > "${archive##*/}.sha256")
