#!/bin/bash
set -euo pipefail

boot=/boot/extlinux/extlinux.conf
profile=rock3c-dsi
action=${1:-check}
die() { printf '错误：%s\n' "$*" >&2; exit 1; }

case $action in
    check|apply|restore) ;;
    *) die "用法：$0 [check|apply|restore]" ;;
esac

grep -azFxq 'radxa,rock-3c' /proc/device-tree/compatible || die '当前设备不是 ROCK 3C'
[[ -r $boot ]] || die "无法读取 $boot"
for tool in fdtget; do
    command -v "$tool" >/dev/null || die '缺少设备树工具，请安装 device-tree-compiler'
done
if [[ $action != check ]]; then
    [[ $EUID == 0 ]] || die "请运行 sudo $0 $action"
    exec 9>/var/lib/rock3c-display/config.lock
    flock -x 9
fi

default=$(awk 'tolower($1) == "default" { print $2 }' "$boot")
[[ $default == "$profile" ]] || die "默认启动项为 $default，请先切到已验收的 $profile"

active_dtb=$(awk -v profile="$profile" '
    tolower($1) == "label" { active = ($2 == profile) }
    active && (tolower($1) == "fdt" || tolower($1) == "devicetree") { print $2 }
' "$boot")
case "$active_dtb" in
    /*-system-dsi.dtb) base=$active_dtb ;;
    /*-system-dsi-i2c4-uart4.dtb) base=${active_dtb%-i2c4-uart4.dtb}.dtb ;;
    *) die "DSI 启动项使用了未识别的 DTB：$active_dtb" ;;
esac
[[ -s $base && -s $active_dtb ]] || die '找不到启动项对应的设备树'
target=${base%.dtb}-i2c4-uart4.dtb
panel=/dsi@fe070000/panel@0
[[ $(fdtget -t s "$base" "$panel" compatible) == waveshare,rock3c-10.1-dsi-touch-a ]] ||
    die '未在基础 DTB 中找到已验收的微雪面板节点'

boot_tmp=
staging=
cleanup() {
    if [[ -n $boot_tmp ]]; then rm -f -- "$boot_tmp"; fi
    if [[ -n $staging ]]; then
        rm -f -- "$staging/peripherals.dts" "$staging/peripherals.dtbo" "$staging/new.dtb"
        rmdir -- "$staging"
    fi
}
trap cleanup EXIT

switch_dtb() {
    local next=$1
    boot_tmp=$(mktemp "$boot.i2c4-uart4.XXXXXX")
    awk -v profile="$profile" -v next_dtb="$next" '
        tolower($1) == "label" { active = ($2 == profile) }
        active && (tolower($1) == "fdt" || tolower($1) == "devicetree") {
            print "    " $1 " " next_dtb
            changed++
            next
        }
        { print }
        END { if (changed != 1) exit 1 }
    ' "$boot" >"$boot_tmp" || die 'DSI 启动项有多个或缺少设备树指令'
    chmod --reference="$boot" "$boot_tmp"
    mv -- "$boot_tmp" "$boot"
    boot_tmp=
    sync
}

if [[ $action == restore ]]; then
    if [[ $active_dtb == "$base" ]]; then
        printf 'DSI 启动项已使用基线设备树。\n'
    else
        switch_dtb "$base"
        printf '已恢复 DSI 启动项的基线 DTB，重启后生效。\n'
    fi
    exit 0
fi

command -v dtc >/dev/null && command -v fdtoverlay >/dev/null ||
    die '缺少设备树编译或合并工具，请安装 device-tree-compiler'
i2c_path=$(fdtget -t s "$base" /__symbols__ i2c4) || die '基础 DTB 缺少 i2c4 标签'
uart_path=$(fdtget -t s "$base" /__symbols__ uart4) || die '基础 DTB 缺少 uart4 标签'
i2c_pins=$(fdtget -t s "$base" /__symbols__ i2c4m0_xfer) || die '基础 DTB 缺少 I²C4-M0 pinctrl'
uart_pins=$(fdtget -t s "$base" /__symbols__ uart4m1_xfer) || die '基础 DTB 缺少 UART4-M1 pinctrl'

staging=$(mktemp -d)
cat >"$staging/peripherals.dts" <<'DTS'
/dts-v1/;
/plugin/;

&i2c4 {
    status = "okay";
    pinctrl-names = "default";
    pinctrl-0 = <&i2c4m0_xfer>;
};

&uart4 {
    status = "okay";
    pinctrl-names = "default";
    pinctrl-0 = <&uart4m1_xfer>;
};
DTS
dtc -@ -I dts -O dtb -o "$staging/peripherals.dtbo" "$staging/peripherals.dts"
new="$staging/new.dtb"
fdtoverlay -i "$base" -o "$new" "$staging/peripherals.dtbo"
[[ $(fdtget -t s "$new" "$i2c_path" status) == okay &&
   $(fdtget -t s "$new" "$uart_path" status) == okay &&
   $(fdtget -t x "$new" "$i2c_path" pinctrl-0) == "$(fdtget -t x "$new" "$i2c_pins" phandle)" &&
   $(fdtget -t x "$new" "$uart_path" pinctrl-0) == "$(fdtget -t x "$new" "$uart_pins" phandle)" &&
   $(fdtget -t s "$new" "$panel" compatible) == "$(fdtget -t s "$base" "$panel" compatible)" &&
   $(fdtget -t s "$new" /hdmi@fe0a0000 status) == "$(fdtget -t s "$base" /hdmi@fe0a0000 status)" ]] ||
    die '新 DTB 的外设或显示节点校验失败'

printf 'I²C4-M0：SDA 27，SCL 28\nUART4-M1：RX 16，TX 18\n'
if [[ $action == check ]]; then
    printf '合并和校验通过。当前启动 DTB：%s\n' "$active_dtb"
    printf '执行 apply 后使用：%s\n' "$target"
    exit 0
fi
if [[ -e $target ]]; then
    cmp -s -- "$new" "$target" || die "已存在内容不同的 DTB：$target"
else
    install -m 0644 -- "$new" "$target"
fi
if [[ $active_dtb != "$target" ]]; then
    switch_dtb "$target"
fi
printf 'DSI 启动项已切换到外设 DTB，重启后生效。基线文件仍可用 restore 恢复。\n'
