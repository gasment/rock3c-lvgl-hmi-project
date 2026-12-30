#!/bin/sh
# Prepare the WSL-hosted Debian 12 AArch64 cross toolchain and sysroot.
# No root privileges are required; everything is extracted under .cache.
set -eu

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
manifest="$repo/tools/arm64-toolchain.packages"
root=${HMI_AARCH64_ROOT:-"$repo/.cache/cross-aarch64"}
downloads=${HMI_AARCH64_DOWNLOADS:-"$repo/.cache/arm64-debs"}
mirror=${HMI_DEBIAN_MIRROR:-https://deb.debian.org/debian}

if [ "$(uname -m)" != "x86_64" ]; then
    echo "This toolchain is built for an x86-64 host and an AArch64 target." >&2
    exit 1
fi
for tool in sha256sum dpkg-deb curl python3 pkg-config readelf; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        echo "Missing required host tool: $tool" >&2
        exit 1
    fi
done
if [ ! -f "$manifest" ]; then
    echo "Missing package manifest: $manifest" >&2
    exit 1
fi

mkdir -p "$downloads"
rm -rf "$root/toolchain" "$root/sysroot"
mkdir -p "$root/toolchain" "$root/sysroot" "$root/bin"

download_package() {
    role=$1
    sha=$2
    path=$3
    file="$downloads/${path##*/}"
    if [ ! -f "$file" ] || ! printf '%s  %s\n' "$sha" "$file" | sha256sum -c --status 2>/dev/null; then
        printf 'Downloading %s\n' "${path##*/}"
        tmp="$file.tmp.$$"
        curl -fLsS --retry 3 --connect-timeout 15 "$mirror/$path" -o "$tmp"
        printf '%s  %s\n' "$sha" "$tmp" | sha256sum -c --status
        mv "$tmp" "$file"
    fi
    case "$role" in
        target) dest=sysroot ;;
        host|emu) dest=toolchain ;;
        *) echo "Unknown package role: $role" >&2; exit 1 ;;
    esac
    dpkg-deb -x "$file" "$root/$dest"
}

while read -r role sha path rest; do
    [ -n "${role:-}" ] || continue
    case "$role" in \#*) continue ;; esac
    download_package "$role" "$sha" "$path"
done < "$manifest"

# Debian's multiarch development packages contain absolute symlinks such as
# libm.so -> /lib/aarch64-linux-gnu/libm.so.6. Inside a sysroot on a different
# host those must become relative, otherwise -lm falls back to libm.a.
python3 - "$root/sysroot" <<'PY'
import os
import sys

root = os.path.abspath(sys.argv[1])
changed = 0
for dirpath, dirnames, filenames in os.walk(root):
    for name in dirnames + filenames:
        path = os.path.join(dirpath, name)
        if not os.path.islink(path):
            continue
        target = os.readlink(path)
        if not os.path.isabs(target):
            continue
        relative = os.path.relpath(root + target, dirpath)
        os.unlink(path)
        os.symlink(relative, path)
        changed += 1
print(f"Repaired {changed} absolute symlinks in the sysroot")
PY

write_wrapper() {
    name=$1
    target=$2
    cat >"$root/bin/$name" <<EOF
#!/bin/sh
set -eu
root=\$(CDPATH= cd -- "\$(dirname -- "\$0")/.." && pwd)
export PATH="\$root/toolchain/usr/bin:\$PATH"
export LD_LIBRARY_PATH="\$root/toolchain/usr/lib/x86_64-linux-gnu\${LD_LIBRARY_PATH:+:\$LD_LIBRARY_PATH}"
export GCC_EXEC_PREFIX="\$root/toolchain/usr/lib/gcc-cross/"
exec "\$root/toolchain/usr/bin/$target" "\$@"
EOF
    chmod 0755 "$root/bin/$name"
}

write_wrapper hmi-aarch64-gcc aarch64-linux-gnu-gcc-12
write_wrapper hmi-aarch64-g++ aarch64-linux-gnu-g++-12
for tool in ar as ld nm objcopy objdump ranlib readelf strip; do
    write_wrapper "hmi-aarch64-$tool" "aarch64-linux-gnu-$tool"
done

cat >"$root/bin/hmi-aarch64-pkg-config" <<EOF
#!/bin/sh
set -eu
root=\$(CDPATH= cd -- "\$(dirname -- "\$0")/.." && pwd)
export PKG_CONFIG_SYSROOT_DIR="\$root/sysroot"
export PKG_CONFIG_LIBDIR="\$root/sysroot/usr/lib/aarch64-linux-gnu/pkgconfig:\$root/sysroot/usr/share/pkgconfig"
unset PKG_CONFIG_PATH
exec "$(command -v pkg-config)" "\$@"
EOF
chmod 0755 "$root/bin/hmi-aarch64-pkg-config"

check_dir="$root/.check.$$"
mkdir -p "$check_dir"
trap 'rm -rf -- "$check_dir"' EXIT
cat >"$check_dir/check.c" <<'EOF'
#include <math.h>
volatile double value = 1.0;
int main(void) { return cos(value) > 2.0; }
EOF
"$root/bin/hmi-aarch64-gcc" --sysroot="$root/sysroot" "$check_dir/check.c" \
    -o "$check_dir/check" -lm
readelf -h "$check_dir/check" | grep -q 'AArch64'
readelf -d "$check_dir/check" | grep -q 'libm\.so\.6'
echo "AArch64 toolchain ready: $root"
echo "  compiler wrappers: $root/bin"
echo "  sysroot:            $root/sysroot"
