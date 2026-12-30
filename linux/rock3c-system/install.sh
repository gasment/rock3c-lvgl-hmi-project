#!/bin/bash
set -euo pipefail

store=/usr/local/lib/rock3c-display
state=/var/lib/rock3c-display
boot=/boot/extlinux/extlinux.conf
version=$(uname -r)
payload=$(cd -- "$(dirname -- "$0")" && pwd)
output=${1:-dsi}
fast_kernel="/boot/vmlinuz-$version-rock3c-dsi"
if [[ ! -s $fast_kernel ]]; then fast_kernel=; fi

die() { printf '错误：%s\n' "$*" >&2; exit 1; }
[[ $EUID == 0 ]] || die '使用 sudo ./install.sh [dsi|hdmi]'
[[ $output == dsi || $output == hdmi ]] || die '输出选项为 dsi 或 hdmi'
[[ $(uname -m) == aarch64 ]] || die '部署包仅适用于 ARM64'
grep -azFxq 'radxa,rock-3c' /proc/device-tree/compatible || die '当前不是 ROCK 3C'
[[ -s $boot ]] || die '系统没有 extlinux 启动配置'

dtb_dir="/usr/lib/linux-image-$version/rockchip"
if grep -azFxq 'radxa,rock-3c-aic8800ds2' /proc/device-tree/compatible; then
    stock_dtb="$dtb_dir/rk3566-rock-3c-aic8800ds2.dtb"
else
    stock_dtb="$dtb_dir/rk3566-rock-3c.dtb"
fi
[[ -s $stock_dtb ]] || die "找不到原厂设备树 $stock_dtb"
dsi_dtb="$dtb_dir/rk3566-rock-3c-system-dsi.dtb"

if ! command -v fdtoverlay >/dev/null || ! command -v fdtget >/dev/null; then
    apt-get --no-remove install -y device-tree-compiler
fi
for dependency in depmod modinfo systemctl; do
    command -v "$dependency" >/dev/null || die "找不到 $dependency"
done
[[ -x $payload/bin/rock3c-touch ]] || die '部署包缺少 ARM64 触摸程序'

staging=$(mktemp -d)
trap 'rm -f -- "$staging/panel.dtb" "$staging/profiles.conf" "$staging/current.conf"; if [[ -d $staging/module ]]; then rm -rf -- "$staging/module"; fi; rmdir -- "$staging"' EXIT
module="$payload/modules/$version/rock3c_panel.ko"
if [[ ! -s $module ]]; then
    headers="/lib/modules/$version/build"
    [[ -s $headers/Module.symvers ]] ||
        die "此内核没有预编译模块，请先安装 linux-headers-$version"
    command -v make >/dev/null && command -v gcc >/dev/null ||
        die '构建当前内核的模块需要 make 和 gcc'
    mkdir "$staging/module"
    cp -- "$payload/source/Makefile" "$payload/source/rock3c_panel.c" "$staging/module/"
    make -C "$headers" M="$staging/module" modules
    module="$staging/module/rock3c_panel.ko"
fi
vermagic=$(modinfo -F vermagic "$module")
[[ ${vermagic%% *} == "$version" ]] || die '面板模块和当前运行内核不匹配'

fdtoverlay -i "$stock_dtb" -o "$staging/panel.dtb" "$payload/board/rock3c-dsi.dtbo"
[[ $(fdtget -t s "$staging/panel.dtb" /dsi@fe070000/panel@0 compatible) == waveshare,rock3c-10.1-dsi-touch-a &&
   $(fdtget -t s "$staging/panel.dtb" /hdmi@fe0a0000 status) == disabled &&
   $(fdtget -t s "$stock_dtb" /dsi@fe070000 status) == disabled &&
   $(fdtget -t s "$stock_dtb" /hdmi@fe0a0000 status) == okay ]] ||
    die 'DSI/HDMI 的独占设备树校验失败'

install -d -m 0755 "$state"
exec 9>"$state/config.lock"
flock -x 9
cp -- "$boot" "$staging/current.conf"
stock_conf="$state/stock.conf"
origin="$state/original.conf"
if [[ ! -f $origin ]]; then
    baseline="$staging/current.conf"
    # The earlier board bring-up script preserved the factory configuration here.
    if grep -Eiq '^[[:space:]]*default[[:space:]]+waveshare-test([[:space:]]|$)' "$baseline"; then
        [[ -s $boot.pre-waveshare ]] || die '缺少原厂启动备份，无法生成独立 HDMI 启动项'
        baseline="$boot.pre-waveshare"
    fi
    awk -v profile="$output" -v fast_kernel="$fast_kernel" -v dsi_dtb="$dsi_dtb" -v hdmi_dtb="$stock_dtb" \
        -f "$payload/profiles.awk" "$baseline" "$staging/current.conf" >"$staging/profiles.conf" ||
        die '无法识别原厂 extlinux 配置'
    install -m 0644 "$baseline" "$stock_conf"
    install -m 0644 "$staging/current.conf" "$origin"
else
    awk -v profile="$output" -v fast_kernel="$fast_kernel" -v dsi_dtb="$dsi_dtb" -v hdmi_dtb="$stock_dtb" \
        -f "$payload/profiles.awk" "$stock_conf" "$staging/current.conf" >"$staging/profiles.conf" ||
        die '无法更新 extlinux 显示启动项'
fi

install -d -m 0755 "$store"
install -D -m 0644 "$module" "/lib/modules/$version/extra/rock3c_panel.ko"
install -m 0644 "$staging/panel.dtb" "$dsi_dtb"
install -m 0755 "$payload/bin/rock3c-touch" "$store/rock3c-touch"
install -m 0755 "$payload/rock3c-displayctl" /usr/local/sbin/rock3c-displayctl
install -m 0644 "$payload/profiles.awk" "$store/profiles.awk"
install -m 0644 "$payload/board/"*.rules /etc/udev/rules.d/
install -m 0644 "$payload/board/"*.service /etc/systemd/system/
# Replace old packaged defaults, preserving explicit local overrides.
touch_conf=/etc/default/rock3c-touch
touch_uses_native=true
if [[ -f $touch_conf ]]; then
    touch_rotation=$(awk '/^[[:space:]]*TOUCH_ROTATION[[:space:]]*=/ {
        value=$0; sub(/^[^=]*=/, "", value); gsub(/[[:space:]"\047]/, "", value)
    } END { print value }' "$touch_conf")
    case $touch_rotation in
        0|'') ;;
        *) touch_uses_native=false ;;
    esac
fi
if [[ ! -e $touch_conf ]] ||
    cmp -s "$touch_conf" <(printf '%s\n' \
        '# The factory X11 session expects the logical 1280x800 coordinate space.' 'TOUCH_ROTATION=90') ||
    cmp -s "$touch_conf" <(printf '%s\n' \
        '# The factory X11 session expects the logical 1280x800 coordinate space.' 'TOUCH_ROTATION=270'); then
    install -D -m 0644 "$payload/board/rock3c-touch.conf" "$touch_conf"
    install -m 0644 "$payload/board/rock3c-touch.conf" "$state/installed-touch.conf"
    touch_uses_native=true
fi
install -D -m 0644 "$payload/board/rock3c-xorg.conf" /etc/X11/xorg.conf.d/81-rock3c-dsi.conf
xorg_touch_conf=/etc/X11/xorg.conf.d/82-rock3c-touch.conf
if $touch_uses_native; then
    install -m 0644 "$payload/board/rock3c-xorg-touch.conf" "$xorg_touch_conf"
else
    rm -f -- "$xorg_touch_conf"
fi
install -D -m 0644 "$payload/board/weston.ini" "$store/weston.ini"
printf '%s\n' "$dsi_dtb" "$stock_dtb" "$version" >"$state/paths"
depmod "$version"
systemctl daemon-reload
systemctl enable rock3c-panel.service rock3c-touch.service

tmp_boot=$(mktemp "$boot.rock3c.XXXXXX")
chmod --reference="$boot" "$tmp_boot"
cat "$staging/profiles.conf" >"$tmp_boot"
mv -f -- "$tmp_boot" "$boot"
sync
printf '部署完成，下一次启动使用 %s。原启动项保留。执行 sudo reboot 生效。\n' "$output"

