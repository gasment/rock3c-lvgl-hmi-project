#!/bin/sh
set -eu

project=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
cd "$project"
out=${HMI_PACKAGE_DIR:-bin}
native=${HMI_NATIVE_DIR:-bin}
version=$(sed -n 's/^backend=//p' VERSION)
dpkg --validate-version "$version"
if [ -x .tools/usr/lib/go-1.26/bin/go ]; then
    export PATH="$PWD/.tools/usr/lib/go-1.26/bin:$PATH"
fi
export GOCACHE="${GOCACHE:-$PWD/.cache/go-build}"
export GOMODCACHE="${GOMODCACHE:-$PWD/.cache/go-mod}"

stage=$(mktemp -d)
trap 'rm -rf -- "$stage"' EXIT
root="$stage/root"
service=rock3c-lvgl-hmi
app="$root/opt/$service"
src=linux/gateway
models=${HMI_ASSISTANT_MODELS:-"$src/device-assistant"}
font=${HMI_SPLASH_FONT:-"$project/.local/splash.ttf"}
for required in "$font" "$models/encoder.rknn" "$models/tables.bin" "$models/vocab.txt" "$models/LICENSE-BGE.txt" "$models/SHA256SUMS" backend/ai/npu/forecast.rknn backend/calendar/local_data.go; do
    [ -s "$required" ] || { echo "Missing $required. See BUILD.md" >&2; exit 1; }
done
(cd "$models" && sha256sum -c SHA256SUMS)
install -d "$app/device-assistant"
install -m 0644 "$models/encoder.rknn" "$models/tables.bin" "$models/vocab.txt" \
    "$models/LICENSE-BGE.txt" "$models/SHA256SUMS" "$app/device-assistant/"
install -d "$app/bin" "$root/DEBIAN" "$root/usr/lib/systemd/system" \
    "$root/etc/polkit-1/rules.d" "$root/usr/lib/udev/rules.d" "$root/usr/share/doc/$service"
# PIN and optional RKNN inference use cgo. Keep the Go resolver and user lookup.
if [ "$(uname -m)" = aarch64 ]; then
    cc=${CC:-cc}
else
    cross=${HMI_AARCH64_ROOT:-"$project/.cache/cross-aarch64"}
    if [ ! -f "$cross/sysroot/usr/include/openssl/evp.h" ]; then
        echo "Missing ARM64 libssl-dev. Run: sh tools/setup-arm64-toolchain.sh" >&2
        exit 1
    fi
    cc="$cross/bin/hmi-aarch64-gcc --sysroot=$cross/sysroot"
fi
GOOS=linux GOARCH=arm64 CGO_ENABLED=1 CC="$cc" go build -tags=pin_openssl,netgo,osusergo -trimpath -ldflags='-s -w' -o "$app/bin/hmi-gateway" ./backend
readelf -d "$app/bin/hmi-gateway" | grep -Fq '[libcrypto.so.3]'
GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o "$app/bin/panel-link" ./linux/lvgl-hmi/client
for file in "$native/lvgl-status-arm64" "$native/hmi-splash-arm64" "$native/hmi-resource-import-arm64"; do
    readelf -h "$file" | grep -q AArch64 || exit 1
done
HMI_NATIVE_DIR="$native" sh linux/rock3c-gpio-bias/build.sh
install -m 0644 "$native/hmi_gpio_bias.ko" "$app/hmi_gpio_bias.ko"
install -m 0755 "$native/lvgl-status-arm64" "$app/bin/rock3c-lvgl-hmi"
install -m 0755 "$native/hmi-resource-import-arm64" "$app/bin/hmi-resource-import"
install -m 0755 "$native/hmi-splash-arm64" "$app/bin/hmi-splash"
install -m 0644 "$font" "$app/bin/splash.ttf"
install -m 0755 "$src/enter-temporary-console" "$src/read-uart-activity" \
    linux/rock3c-peripherals/set-display-performance "$app/bin/"
install -m 0644 "$src/"*.service "$src/"*.timer "$root/usr/lib/systemd/system/"
install -m 0644 "$src/"5*.rules "$root/etc/polkit-1/rules.d/"
install -m 0644 "$src/"90*.rules "$root/usr/lib/udev/rules.d/"
install -Dm0644 "$src/default" "$root/etc/default/$service"
install -Dm0644 VERSION "$app/VERSION"
install -m 0644 "$src/README.md" "$root/usr/share/doc/$service/README.md"
install -m 0755 "$src/postinst" "$src/prerm" "$src/postrm" "$root/DEBIAN/"
printf '/etc/default/%s\n' "$service" >"$root/DEBIAN/conffiles"
cat >"$root/DEBIAN/control" <<CONTROL
Package: $service
Version: $version
Architecture: arm64
Maintainer: ROCK 3C LVGL HMI project
Section: embedded
Priority: optional
Installed-Size: $(du -sk "$root" | awk '{print $1}')
Depends: adduser, init-system-helpers, systemd, udev, kmod, acl, polkitd, network-manager, kbd, libssl3, libdrm2, libgbm1, libegl1, libgles2, libfreetype6, libstdc++6, libwebp7, libwebpdemux2, libgdk-pixbuf-2.0-0, librsvg2-2
Recommends: alsa-utils, mpg123 (>= 1.31), i2c-tools, iw
Description: ROCK 3C LVGL HMI backend and hardware gateway
 Includes the browser administration console, entity services and hardware integration.
CONTROL

mkdir -p "$out"
archive="${service}_${version}_arm64.deb"
dpkg-deb --root-owner-group --build "$root" "$stage/$archive"
install -m 0644 "$stage/$archive" "$out/$archive"
(cd "$out" && sha256sum "$archive" >"$archive.sha256" && printf '%s\n' "$PWD/$archive")
