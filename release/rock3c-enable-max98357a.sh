#!/bin/bash
set -euo pipefail

boot=/boot/extlinux/extlinux.conf
profile=rock3c-dsi
board=/proc/device-tree/compatible
card=MAX98357A
action=${1:-check}
die() { printf '错误：%s\n' "$*" >&2; exit 1; }

case "$action" in
    check|apply|restore|test) ;;
    -h|--help) printf '用法：%s [check|apply|restore|test]\n' "$0"; exit 0 ;;
    *) die '可用操作为 check、apply、restore、test。' ;;
esac

grep -azFxq 'radxa,rock-3c' "$board" || die '当前设备不是 ROCK 3C。'
if [[ "$action" == test ]]; then
    command -v aplay >/dev/null || die '试音需要 alsa-utils。'
    command -v python3 >/dev/null || die '生成试音需要 Python 3。'
    if [[ ! -r /proc/asound/"$card"/pcm0p/info ]]; then
        aplay -l >&2 || true
        die "尚未发现 $card 的播放设备。确认已执行 apply 并重启，或检查当前用户的声卡权限。"
    fi
    printf '向 %s 播放约 1 秒低音量测试音。\n' "$card"
    python3 - <<'PY' | aplay -q -D "plughw:CARD=$card,DEV=0" -t raw -f S16_LE -r 48000 -c 2
import math
import struct
import sys

rate = 48000
frames = bytearray()
for i in range(rate):
    fade = min(1.0, i / 960, (rate - 1 - i) / 960)
    sample = round(2400 * fade * math.sin(2 * math.pi * 440 * i / rate))
    frames.extend(struct.pack("<hh", sample, sample))
sys.stdout.buffer.write(frames)
PY
    printf '试音播放完成。\n'
    exit 0
fi

[[ -r "$boot" ]] || die "无法读取 $boot。"
if [[ "$action" != check ]]; then
    [[ "$EUID" == 0 ]] || die "请以 sudo 执行 $action。"
    exec 9>/var/lib/rock3c-display/config.lock
    flock -x 9
fi

default=$(awk 'tolower($1) == "default" { print $2 }' "$boot")
[[ "$default" == "$profile" ]] || die "默认启动项为 $default，预期为已验收的 $profile。"
active=$(awk -v profile="$profile" '
    tolower($1) == "label" { active = ($2 == profile) }
    active && (tolower($1) == "fdt" || tolower($1) == "devicetree") { print $2 }
' "$boot")
case "$active" in
    /*-system-dsi.dtb|/*-system-dsi-i2c4-uart4.dtb) base=$active ;;
    /*-system-dsi-max98357a.dtb|/*-system-dsi-i2c4-uart4-max98357a.dtb) base=${active%-max98357a.dtb}.dtb ;;
    *) die "无法识别当前 DSI 启动项的设备树：$active。" ;;
esac
[[ -s "$active" && -s "$base" ]] || die '找不到当前 DTB 或原始 DTB。'
target=${base%.dtb}-max98357a.dtb

staging=
boot_tmp=
cleanup() {
    if [[ -n "$boot_tmp" ]]; then rm -f -- "$boot_tmp"; fi
    if [[ -n "$staging" ]]; then
        rm -f -- "$staging/max98357a.dts" "$staging/max98357a.dtbo" "$staging/new.dtb"
        rmdir -- "$staging"
    fi
}
trap cleanup EXIT

switch_dtb() {
    local next="$1"
    boot_tmp=$(mktemp "$boot.max98357a.XXXXXX")
    awk -v profile="$profile" -v next_dtb="$next" '
        tolower($1) == "label" { active = ($2 == profile) }
        active && (tolower($1) == "fdt" || tolower($1) == "devicetree") {
            print "    " $1 " " next_dtb
            changed++
            next
        }
        { print }
        END { if (changed != 1) exit 1 }
    ' "$boot" >"$boot_tmp" || die 'DSI 启动项应恰好包含一条设备树指令。'
    chmod --reference="$boot" "$boot_tmp"
    mv -- "$boot_tmp" "$boot"
    boot_tmp=
    sync
}

if [[ "$action" == restore ]]; then
    if [[ "$active" != "$base" ]]; then
        switch_dtb "$base"
        printf '已恢复原 DTB：%s。重启后生效。\n' "$base"
    else
        printf '当前已使用原 DTB：%s\n' "$base"
    fi
    exit 0
fi

for tool in dtc fdtget fdtoverlay; do
    command -v "$tool" >/dev/null || die '请安装 device-tree-compiler。'
done

label_path() {
    fdtget -t s "$base" /__symbols__ "$1" || die "原 DTB 缺少标签 $1。"
}

i2s=$(label_path i2s3_2ch)
i2c3=$(label_path i2c3)
gpio3=$(label_path gpio3)
panel=/dsi@fe070000/panel@0
[[ $(fdtget -t s "$base" "$panel" compatible) == waveshare,rock3c-10.1-dsi-touch-a &&
   $(fdtget -t s "$base" "$i2c3" status) == okay &&
   $(fdtget -t x "$base" "$panel" waveshare,mcu-i2c-bus) == "$(fdtget -t x "$base" "$i2c3" phandle)" ]] ||
    die '原 DTB 不符合已验收的微雪 DSI 和 I²C3 配置。'
[[ $(fdtget -t s "$base" "$i2s" status) == disabled ]] ||
    die '原 DTB 的 I2S3 已被启用，避免覆盖现有声卡。'

gpio_config="${HMI_DATA_DIR:-/var/lib/rock3c-lvgl-hmi}/gpio.json"
if [[ "$action" == apply && -f "$gpio_config" ]]; then
    command -v python3 >/dev/null || die '检查 HMI GPIO 配置需要 Python 3。'
    python3 - "$gpio_config" <<'PY'
import json
import sys
with open(sys.argv[1], encoding="utf-8") as source:
    config = json.load(source)
conflicts = {item["gpio"] for key in ("inputs", "outputs") for item in config.get(key) or ()}
conflicts &= {99, 100, 101, 102}
if conflicts:
    sys.exit("HMI 正在使用音频所需 GPIO，请先在「输入输出」移除：" + ", ".join(map(str, sorted(conflicts))))
PY
fi

staging=$(mktemp -d)
cat >"$staging/max98357a.dts" <<'DTS'
/dts-v1/;
/plugin/;

/ {
    compatible = "radxa,rock-3c";
};

&{/} {
    amp: max98357a-codec {
        compatible = "maxim,max98357a";
        #sound-dai-cells = <0>;
        sdmode-gpios = <&gpio3 6 0>;
        pinctrl-names = "default";
        pinctrl-0 = <&amp_sdmode>;
    };

    max98357a-sound {
        compatible = "simple-audio-card";
        simple-audio-card,name = "MAX98357A";
        simple-audio-card,format = "i2s";
        simple-audio-card,bitclock-master = <&amp_cpu>;
        simple-audio-card,frame-master = <&amp_cpu>;
        simple-audio-card,mclk-fs = <256>;

        amp_cpu: simple-audio-card,cpu {
            sound-dai = <&i2s3_2ch>;
        };

        simple-audio-card,codec {
            sound-dai = <&amp>;
        };
    };
};

&pinctrl {
    max98357a {
        amp_sdmode: max98357a-sdmode {
            rockchip,pins = <3 6 0 &pcfg_pull_down>;
        };
    };
};

&i2s3_2ch {
    status = "okay";
    pinctrl-names = "default";
    pinctrl-0 = <&i2s3m0_sclk &i2s3m0_lrck &i2s3m0_sdo>;
};
DTS

dtc -@ -I dts -O dtb -o "$staging/max98357a.dtbo" "$staging/max98357a.dts"
new="$staging/new.dtb"
fdtoverlay -i "$base" -o "$new" "$staging/max98357a.dtbo"

verify_prop() {
    local node="$1" property="$2" mode="$3"
    [[ $(fdtget -t "$mode" "$base" "$node" "$property") == "$(fdtget -t "$mode" "$new" "$node" "$property")" ]] ||
        die "合并改变了基线节点 $node 的 $property 属性。"
}
verify_prop "$panel" compatible s
verify_prop "$panel" waveshare,mcu-i2c-bus x
verify_prop "$i2c3" status s
verify_prop "$i2c3" pinctrl-0 x
verify_prop /hdmi@fe0a0000 status s
if [[ "$base" == *-i2c4-uart4.dtb ]]; then
    for label in i2c4 uart4; do
        path=$(label_path "$label")
        verify_prop "$path" status s
        verify_prop "$path" pinctrl-0 x
    done
fi

pins=()
for label in i2s3m0_sclk i2s3m0_lrck i2s3m0_sdo; do
    path=$(label_path "$label")
    pins+=("$(fdtget -t x "$base" "$path" phandle)")
done
[[ $(fdtget -t s "$new" "$i2s" status) == okay &&
   $(fdtget -t x "$new" "$i2s" pinctrl-0) == "${pins[*]}" &&
   $(fdtget -t s "$new" /max98357a-sound simple-audio-card,name) == "$card" &&
   $(fdtget -t x "$new" /max98357a-codec sdmode-gpios) == "$(fdtget -t x "$base" "$gpio3" phandle) 6 0" ]] ||
    die 'I2S3 播放引脚、ALSA 声卡或 SD/MODE 校验失败。'

printf 'I2S3-M0 校验通过。BCLK Pin 12 / LRCLK Pin 35 / DIN Pin 40 / SD Pin 38。\n'
printf '原 DTB：%s\n音频 DTB：%s\n' "$base" "$target"
if [[ "$action" == check ]]; then
    printf '检查完成。启动配置未修改。\n'
    exit 0
fi

if [[ -e "$target" ]]; then
    cmp -s -- "$new" "$target" || die "已存在内容不同的音频 DTB：$target。"
else
    install -m 0644 -- "$new" "$target"
fi
if [[ "$active" != "$target" ]]; then
    switch_dtb "$target"
fi
printf '音频 DTB 已选中。执行 sudo reboot，重启后用 test 试音。\n'
