#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-2.0-only
set -euo pipefail

work_dir="$HOME/rock3c-dsi-test"
kernel=$(uname -r)
dtb_dir="/usr/lib/linux-image-$kernel/rockchip"
base_dtb="$dtb_dir/rk3566-rock-3c-aic8800ds2.dtb"
test_dtb="$dtb_dir/rk3566-rock-3c-waveshare-test.dtb"
boot_conf="/boot/extlinux/extlinux.conf"
backup="$boot_conf.pre-waveshare"
test_label="waveshare-test"
mode="800x1280"
i2c_bus=3
mcu=0x45
default_fade_ms=300

die() { printf '错误：%s\n' "$*" >&2; exit 1; }

usage() {
    cat <<'EOF'
用法：bash rock3c-dsi-test.sh <prepare|deps|install|check|test|desktop|desktop-check|video-mode|touch|brightness|rollback>
  prepare   生成 DTBO 和测试 DTB，缺少设备树编译器时通过 apt 安装
  deps      安装与本机 libdrm2 匹配的 modetest 和 I²C 工具
  install   备份 extlinux 配置并设置测试启动项，随后手动重启
  check     检查活动设备树、DSI 模式和屏幕 MCU，并记录日志
  test      显示 800×1280 彩条，按 Enter 或 Ctrl+C 退出
  desktop   启动或接管桌面，登录前后保持顺时针 90°，按 Enter 退出
  desktop-check  只读检查当前桌面方向、登录会话和输入设备
  video-mode <burst|default>  切换测试 DTB 的 DSI 视频分包模式，重启生效
  touch [90|270|0]  启用 GT9271 测试，默认映射到 1280×800，Ctrl+C 退出
  brightness <0-100> [渐变毫秒]  调光，默认 300 ms，亮度 0 会关闭 DSI
  rollback  恢复 extlinux 备份，随后手动重启
EOF
}

require_board() {
    [[ $kernel == 6.1.84-10-rk2410-nocsf ]] || die "此脚本已校验的内核为 6.1.84-10-rk2410-nocsf，当前为 $kernel"
    grep -azFxq 'radxa,rock-3c-aic8800ds2' /proc/device-tree/compatible ||
        die '设备树板型不是 radxa,rock-3c-aic8800ds2'
}

prepare() {
    [[ -r $base_dtb ]] || die "找不到原始 DTB $base_dtb"
    local tool need_packages=0
    for tool in dtc fdtoverlay fdtget; do
        command -v "$tool" >/dev/null || [[ -x /usr/sbin/$tool ]] || need_packages=1
    done
    if ((need_packages)); then
        sudo apt-get --no-remove install device-tree-compiler
    fi

    mkdir -p "$work_dir"
    cat >"$work_dir/rock3c-waveshare-test.dts" <<'DTS'
/dts-v1/;
/plugin/;

/* DSI1/VP0 wiring follows the Radxa ROCK 3C 10HD overlay. */
&{/} {
    ws_test_vcc: vcc-mipi {
        compatible = "regulator-fixed";
        regulator-name = "vcc_mipi";
        regulator-min-microvolt = <3300000>;
        regulator-max-microvolt = <3300000>;
        vin-supply = <&vcc3v3_sys>;
        gpio = <&gpio0 23 0>;
        enable-active-high;
        regulator-always-on;
    };
};

&video_phy1 { status = "okay"; };
&dsi1_in_vp0 { status = "okay"; };
&hdmi_in_vp0 { status = "disabled"; };
&hdmi { status = "disabled"; };
&route_dsi1 {
    status = "disabled";
    connect = <&vp0_out_dsi1>;
};

&i2c3 {
    status = "okay";
    pinctrl-names = "default";
    pinctrl-0 = <&i2c3m1_xfer>;
};

&dsi1 {
    status = "okay";
    #address-cells = <1>;
    #size-cells = <0>;

    panel@0 {
        compatible = "simple-panel-dsi";
        reg = <0>;
        power-supply = <&ws_test_vcc>;
        width-mm = <135>;
        height-mm = <216>;
        dsi,lanes = <2>;
        dsi,format = <0>;
        dsi,flags = <0xc11>;
        /* Waveshare 10.1-DSI-TOUCH-A 2-lane DCS table.
         * GPL-2.0, Copyright (C) 2024 Waveshare International Limited.
         * raspberrypi/linux 51e43025ca86f6f36d104c5460981796fc7c8faa
         */
        panel-init-sequence = [
            15 00 02 e0 00
            15 00 02 e1 93
            15 00 02 e2 65
            15 00 02 e3 f8
            15 00 02 80 01
            15 00 02 e0 01
            15 00 02 00 00
            15 00 02 01 38
            15 00 02 03 10
            15 00 02 04 38
            15 00 02 0c 74
            15 00 02 17 00
            15 00 02 18 af
            15 00 02 19 00
            15 00 02 1a 00
            15 00 02 1b af
            15 00 02 1c 00
            15 00 02 35 26
            15 00 02 37 09
            15 00 02 38 04
            15 00 02 39 00
            15 00 02 3a 01
            15 00 02 3c 78
            15 00 02 3d ff
            15 00 02 3e ff
            15 00 02 3f 7f
            15 00 02 40 06
            15 00 02 41 a0
            15 00 02 42 81
            15 00 02 43 1e
            15 00 02 44 0d
            15 00 02 45 28
            15 00 02 55 02
            15 00 02 57 69
            15 00 02 59 0a
            15 00 02 5a 2a
            15 00 02 5b 17
            15 00 02 5d 7f
            15 00 02 5e 6a
            15 00 02 5f 5b
            15 00 02 60 4f
            15 00 02 61 4a
            15 00 02 62 3d
            15 00 02 63 41
            15 00 02 64 2a
            15 00 02 65 44
            15 00 02 66 43
            15 00 02 67 44
            15 00 02 68 62
            15 00 02 69 52
            15 00 02 6a 59
            15 00 02 6b 4c
            15 00 02 6c 48
            15 00 02 6d 3a
            15 00 02 6e 26
            15 00 02 6f 00
            15 00 02 70 7f
            15 00 02 71 6a
            15 00 02 72 5b
            15 00 02 73 4f
            15 00 02 74 4a
            15 00 02 75 3d
            15 00 02 76 41
            15 00 02 77 2a
            15 00 02 78 44
            15 00 02 79 43
            15 00 02 7a 44
            15 00 02 7b 62
            15 00 02 7c 52
            15 00 02 7d 59
            15 00 02 7e 4c
            15 00 02 7f 48
            15 00 02 80 3a
            15 00 02 81 26
            15 00 02 82 00
            15 00 02 e0 02
            15 00 02 00 42
            15 00 02 01 42
            15 00 02 02 40
            15 00 02 03 40
            15 00 02 04 5e
            15 00 02 05 5e
            15 00 02 06 5f
            15 00 02 07 5f
            15 00 02 08 5f
            15 00 02 09 57
            15 00 02 0a 57
            15 00 02 0b 77
            15 00 02 0c 77
            15 00 02 0d 47
            15 00 02 0e 47
            15 00 02 0f 45
            15 00 02 10 45
            15 00 02 11 4b
            15 00 02 12 4b
            15 00 02 13 49
            15 00 02 14 49
            15 00 02 15 5f
            15 00 02 16 41
            15 00 02 17 41
            15 00 02 18 40
            15 00 02 19 40
            15 00 02 1a 5e
            15 00 02 1b 5e
            15 00 02 1c 5f
            15 00 02 1d 5f
            15 00 02 1e 5f
            15 00 02 1f 57
            15 00 02 20 57
            15 00 02 21 77
            15 00 02 22 77
            15 00 02 23 46
            15 00 02 24 46
            15 00 02 25 44
            15 00 02 26 44
            15 00 02 27 4a
            15 00 02 28 4a
            15 00 02 29 48
            15 00 02 2a 48
            15 00 02 2b 5f
            15 00 02 2c 01
            15 00 02 2d 01
            15 00 02 2e 00
            15 00 02 2f 00
            15 00 02 30 1f
            15 00 02 31 1f
            15 00 02 32 1e
            15 00 02 33 1e
            15 00 02 34 1f
            15 00 02 35 17
            15 00 02 36 17
            15 00 02 37 37
            15 00 02 38 37
            15 00 02 39 08
            15 00 02 3a 08
            15 00 02 3b 0a
            15 00 02 3c 0a
            15 00 02 3d 04
            15 00 02 3e 04
            15 00 02 3f 06
            15 00 02 40 06
            15 00 02 41 1f
            15 00 02 42 02
            15 00 02 43 02
            15 00 02 44 00
            15 00 02 45 00
            15 00 02 46 1f
            15 00 02 47 1f
            15 00 02 48 1e
            15 00 02 49 1e
            15 00 02 4a 1f
            15 00 02 4b 17
            15 00 02 4c 17
            15 00 02 4d 37
            15 00 02 4e 37
            15 00 02 4f 09
            15 00 02 50 09
            15 00 02 51 0b
            15 00 02 52 0b
            15 00 02 53 05
            15 00 02 54 05
            15 00 02 55 07
            15 00 02 56 07
            15 00 02 57 1f
            15 00 02 58 40
            15 00 02 5b 30
            15 00 02 5c 00
            15 00 02 5d 34
            15 00 02 5e 05
            15 00 02 5f 02
            15 00 02 63 00
            15 00 02 64 6a
            15 00 02 67 73
            15 00 02 68 07
            15 00 02 69 08
            15 00 02 6a 6a
            15 00 02 6b 08
            15 00 02 6c 00
            15 00 02 6d 00
            15 00 02 6e 00
            15 00 02 6f 88
            15 00 02 75 ff
            15 00 02 77 dd
            15 00 02 78 2c
            15 00 02 79 15
            15 00 02 7a 17
            15 00 02 7d 14
            15 00 02 7e 82
            15 00 02 e0 04
            15 00 02 00 0e
            15 00 02 02 b3
            15 00 02 09 61
            15 00 02 0e 48
            15 00 02 37 58
            15 00 02 2b 0f
            15 00 02 e0 00
            15 00 02 e6 02
            15 00 02 e7 0c
            05 78 01 11
            05 3c 01 29
        ];
        panel-exit-sequence = [05 14 01 28 05 78 01 10];

        display-timings {
            native-mode = <&ws_timing>;
            ws_timing: timing0 {
                clock-frequency = <70000000>;
                hactive = <800>;
                hfront-porch = <40>;
                hsync-len = <20>;
                hback-porch = <20>;
                vactive = <1280>;
                vfront-porch = <20>;
                vsync-len = <20>;
                vback-porch = <4>;
            };
        };

        port {
            ws_panel_in: endpoint { remote-endpoint = <&ws_dsi_out>; };
        };
    };

    ports {
        #address-cells = <1>;
        #size-cells = <0>;
        port@1 {
            reg = <1>;
            ws_dsi_out: endpoint { remote-endpoint = <&ws_panel_in>; };
        };
    };
};
DTS

    dtc -@ -I dts -O dtb -o "$work_dir/rock3c-waveshare-test.dtbo" \
        "$work_dir/rock3c-waveshare-test.dts"
    fdtoverlay -i "$base_dtb" -o "$work_dir/${test_dtb##*/}" \
        "$work_dir/rock3c-waveshare-test.dtbo"
    validate_dtb "$work_dir/${test_dtb##*/}"
    printf '已生成测试 DTB 和 DTS：%s\n' "$work_dir"
}

validate_dtb() {
    local dtb=$1
    [[ $(fdtget -t s "$dtb" / compatible) == radxa,rock-3c-aic8800ds2* ]] &&
    [[ $(fdtget -t s "$dtb" /dsi@fe070000 status) == okay ]] &&
    [[ $(fdtget -t u "$dtb" /dsi@fe070000/panel@0 dsi,lanes) == 2 ]] &&
    [[ $(fdtget -t s "$dtb" /i2c@fe5c0000 status) == okay ]] ||
        die '合并后的 DTB 校验失败'
}

write_test_boot_config() {
    awk -v label="$test_label" -v dtb="$test_dtb" '
        FNR == NR {
            key = tolower($1)
            if (key == "default") {
                defaults++
                original = $2
            }
            if (key == "label") {
                if (!first) first = $2
                if ($2 == label) conflict = 1
            }
            next
        }
        FNR == 1 {
            if (!original) original = first
            if (!original || defaults > 1 || conflict) exit 1
            print "default " label
        }
        {
            key = tolower($1)
            if (key != "default") print
            if (key == "label") {
                in_entry = ($2 == original)
                if (in_entry) matches++
                next
            }
            if (!in_entry) next
            if (key == "menu" && tolower($2) == "label") next
            if (key == "menu" && tolower($2) == "default") next
            if (key == "fdtoverlays" || key == "devicetree-overlay") overlays++
            if (key == "fdt" || key == "fdtdir" || key == "devicetree" || key == "devicetreedir") next
            if (key == "append") {
                args++
                if ($0 ~ /(^|[[:space:]])(systemd.unit|drm_kms_helper.fbdev_emulation|rock3c_waveshare_test)=/) incompatible = 1
                entry = entry $0 " systemd.unit=multi-user.target drm_kms_helper.fbdev_emulation=0 rock3c_waveshare_test=1\n"
                next
            }
            if (key == "linux" || key == "kernel") kernel_lines++
            entry = entry $0 "\n"
        }
        END {
            if (matches != 1 || args != 1 || kernel_lines != 1 || overlays || incompatible) exit 1
            print "\nlabel " label
            print "    menu label Waveshare DSI test"
            print "    fdt " dtb
            printf "%s", entry
        }
    ' "$1" "$1"
}

install_test() {
    local source_dtb="$work_dir/${test_dtb##*/}"
    [[ -r $source_dtb ]] || die '请先运行 prepare'
    validate_dtb "$source_dtb"
    if grep -Eiq '^[[:space:]]*label[[:space:]]+waveshare-test([[:space:]]|$)' "$boot_conf"; then
        die '测试启动项已存在。如需重新安装，请先 rollback'
    fi
    write_test_boot_config "$boot_conf" >"$work_dir/extlinux.test.conf" ||
        die '无法安全复制默认启动项，请检查 extlinux 配置'
    if [[ -e $backup ]] && ! cmp -s "$boot_conf" "$backup"; then
        die "已有备份 $backup，且与当前启动配置不同，请先核对"
    fi
    sudo cp -an -- "$boot_conf" "$backup"
    sudo install -m 0644 -- "$source_dtb" "$test_dtb"
    sudo cp -a -- "$boot_conf" "$boot_conf.waveshare.new"
    sudo tee "$boot_conf.waveshare.new" <"$work_dir/extlinux.test.conf" >/dev/null
    sudo mv -f -- "$boot_conf.waveshare.new" "$boot_conf"
    sudo sync
    printf '测试启动项已设为默认，原启动项已保留。执行 sudo reboot 后再运行 check。\n'
}

has_test_tool() { command -v "$1" >/dev/null || [[ -x /usr/sbin/$1 ]]; }

modetest_path() {
    if command -v modetest; then return; fi
    local standalone=/usr/local/libexec/rock3c-dsi-test/modetest
    [[ -x $standalone ]] && printf '%s\n' "$standalone"
}

install_standalone_modetest() (
    set -e
    [[ $(dpkg --print-architecture) == arm64 ]] || die '独立 modetest 仅适用于 ARM64'
    if ! command -v curl >/dev/null; then sudo apt-get --no-remove install curl; fi

    local tmp deb checksum link_report
    tmp=$(mktemp -d)
    deb="$tmp/libdrm-tests_2.4.114-1+b1_arm64.deb"
    trap 'rm -f -- "$deb" "$tmp/modetest"; rmdir -- "$tmp"' EXIT
    checksum='c93a250a477ef662cb659f39e1aec50bc6c750d5b20303672752aba3c7044a6b'
    curl -fL --retry 2 --connect-timeout 10 --max-time 90 \
        "https://deb.debian.org/debian/pool/main/libd/libdrm/${deb##*/}" -o "$deb"
    printf '%s  %s\n' "$checksum" "$deb" | sha256sum -c -
    dpkg-deb --fsys-tarfile "$deb" | tar -xO ./usr/bin/modetest >"$tmp/modetest"
    chmod 0755 "$tmp/modetest"
    link_report=$(LC_ALL=C ldd -r "$tmp/modetest" 2>&1) || die "$link_report"
    if grep -Eq 'not found|undefined symbol' <<<"$link_report"; then die "$link_report"; fi
    sudo install -D -m 0755 -- "$tmp/modetest" /usr/local/libexec/rock3c-dsi-test/modetest
    printf '独立 modetest 已安装，链接检查通过，保留现有 libdrm2。\n'
)

install_test_tools() {
    if ! has_test_tool i2ctransfer || ! has_test_tool i2cset; then
        sudo apt-get --no-remove install i2c-tools
    fi
    if modetest_path >/dev/null; then return; fi

    local version
    version=$(dpkg-query -W -f='${Version}' libdrm2) || die '无法读取本机 libdrm2 的版本'
    [[ -n $version ]] || die '无法读取本机 libdrm2 的版本'
    if apt-cache madison libdrm-tests |
        awk -F '|' -v version="$version" '{gsub(/[[:space:]]/, "", $2); if ($2 == version) found = 1} END {exit !found}'
    then
        sudo apt-get --no-remove install "libdrm-tests=$version"
    else
        printf 'APT 无匹配的 libdrm-tests %s，使用 Debian 独立 modetest。\n' "$version"
        install_standalone_modetest
    fi
}

require_test_tools() {
    modetest_path >/dev/null && has_test_tool i2ctransfer && has_test_tool i2cset ||
        die '缺少点亮测试工具，请先运行 deps'
}

require_test_boot() {
    grep -Eq '(^|[[:space:]])rock3c_waveshare_test=1([[:space:]]|$)' /proc/cmdline ||
        die '当前没有从 waveshare-test 启动'
    [[ $(tr -d '\0' </proc/device-tree/dsi@fe070000/status) == okay ]] ||
        die '运行中的设备树未启用 DSI1'
    [[ -c /dev/i2c-3 ]] || die '没有 /dev/i2c-3'
}

read_mcu() {
    local reg value
    [[ ! -L /sys/bus/i2c/devices/3-0045/driver ]] || die '屏幕 MCU 已绑定内核驱动'
    for reg in 0x98 0x97 0x99; do
        sudo i2ctransfer -y "$i2c_bus" "w1@$mcu" "$reg" || return 1
        sleep 0.02
        value=$(sudo i2ctransfer -y "$i2c_bus" "r1@$mcu") || return 1
        printf 'MCU %s = %s\n' "$reg" "$value"
    done
}

find_dsi() {
    local connector
    for connector in /sys/class/drm/card*-DSI-*; do
        [[ -r $connector/status && $(<"$connector/status") == connected ]] || continue
        grep -Fxq "$mode" "$connector/modes" || continue
        printf '%s\n' "$connector"
        return
    done
    return 1
}

check_test() {
    require_test_tools
    require_test_boot
    local connector dsi_ok=1 mcu_ok=1
    # Query KMS first so the kernel populates the connector mode list in sysfs.
    sudo "$(modetest_path)" -M rockchip -c -p
    if connector=$(find_dsi); then
        printf 'DRM %s，模式 %s\n' "${connector##*/}" "$mode"
    else
        printf '未检测到已连接且支持 %s 的 DSI 输出。\n' "$mode"
        dsi_ok=0
    fi
    read_mcu || mcu_ok=0
    sudo journalctl -k -b --no-pager | grep -Ei 'dsi|drm|panel|vop|phy|defer' | tail -60 || true
    ((dsi_ok && mcu_ok))
}

mcu_write() { sudo -n i2cset -y "$i2c_bus" "$mcu" "$1" "$2" b; }

current_pwm() {
    local value
    sudo -n i2ctransfer -y "$i2c_bus" "w1@$mcu" 0x96 || return
    sleep 0.02 || return
    value=$(sudo -n i2ctransfer -y "$i2c_bus" "r1@$mcu") || return
    [[ $value =~ ^0x[0-9a-fA-F]{2}$ ]] || return 1
    printf '%d\n' "$((value))"
}

uptime_ms() {
    local uptime rest
    read -r uptime rest </proc/uptime || return
    printf -v "$1" '%d' "$((10#${uptime/./} * 10))"
}

run_pwm_fade() {
    local bus=$1 address=$2 from=$3 to=$4 duration=$5 start now elapsed next last=$3 interval
    local -a write_pwm=(i2cset -y "$bus" "$address" 0x96)
    if (( duration == 0 || from == to )); then
        "${write_pwm[@]}" "$to" b
        return
    fi

    uptime_ms start || return
    while :; do
        uptime_ms now || return
        elapsed=$((now - start))
        ((elapsed < duration)) || break
        next=$(((from * (duration - elapsed) + to * elapsed + duration / 2) / duration))
        if ((to == 0 && next == 0)); then next=1; fi
        if ((next != last)); then
            "${write_pwm[@]}" "$next" b || return
            last=$next
        fi
        interval=$((duration - elapsed))
        if ((interval > 20)); then interval=20; fi
        printf -v interval '0.%03d' "$interval"
        sleep "$interval" || return
    done
    "${write_pwm[@]}" "$to" b
}

fade_backlight() {
    local functions
    functions=$(declare -f uptime_ms run_pwm_fade) || return
    sudo -n bash -c "$functions"$'\nrun_pwm_fade "$@"' pwm-fade "$i2c_bus" "$mcu" "$@"
}

power_panel() {
    mcu_write 0x96 0
    mcu_write 0x94 0x03
    mcu_write 0x95 0x00
    sleep 0.02
    mcu_write 0x95 0x10
    sleep 0.02
    mcu_write 0x95 0x11
    sleep 0.06
    mcu_write 0x95 0x13
    sleep 0.06
}

wait_for_dsi_output() {
    local connector=$1 attempts=$2 expected=${3:-enabled} i
    for ((i=0; i<attempts; i++)); do
        if [[ $(<"$connector/enabled") == "$expected" ]]; then return; fi
        sleep 0.1
    done
    return 1
}

enable_backlight() {
    mcu_write 0x95 0x17
    mcu_write 0x96 128
}

test_screen() {
    require_test_tools
    require_test_boot
    [[ -t 0 ]] || die '请在交互式 SSH 终端运行 test'
    local connector name output connector_id
    sudo -v
    output=$(sudo "$(modetest_path)" -M rockchip -c)
    connector=$(find_dsi) || die "未找到支持 $mode 的 DSI 输出"
    name=${connector##*/}
    name=${name#*-}
    [[ $(<"$connector/enabled") == disabled ]] ||
        die 'DSI 已在输出，请重启到测试启动项后再运行'
    connector_id=$(awk -v name="$name" '$1 ~ /^[0-9]+$/ && $3 == "connected" && $4 == name {print $1; exit}' <<<"$output")
    [[ $connector_id =~ ^[0-9]+$ ]] || die "无法获取 $name 的 connector ID"
    read_mcu || die '屏幕 MCU 没有应答，请核对排线、I²C 和供电'
    power_panel

    # modetest runs in the foreground. Turn the backlight on once KMS connects the output.
    (
        if wait_for_dsi_output "$connector" 100; then
            enable_backlight
            printf '\n背光已开启。观察彩条，按 Enter 或 Ctrl+C 退出。\n'
            exit 0
        fi
        printf '\n等待 DRM 输出超时。请退出后运行 check。\n' >&2
        exit 1
    ) &
    worker=$!
    trap 'kill "$worker" 2>/dev/null || true; wait "$worker" 2>/dev/null || true; mcu_write 0x96 0 || true' EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM
    printf '开始测试 %s，connector ID %s，模式 %s\n' "$name" "$connector_id" "$mode"
    sudo -n "$(modetest_path)" -M rockchip -s "$connector_id:$mode"
}

finish_desktop_test() {
    local connector
    if connector=$(find_dsi) && [[ $(<"$connector/enabled") == enabled ]]; then
        brightness_power 0 || printf '关闭 DSI 输出失败，请检查桌面和显示状态。\n' >&2
    else
        sudo -v && mcu_write 0x96 0 ||
            printf '关闭背光失败。\n' >&2
    fi
    sudo systemctl stop display-manager.service ||
        printf '停止桌面服务失败。\n' >&2
}

test_desktop() (
    require_test_tools
    require_test_boot
    [[ -t 0 ]] || die '请在交互式 SSH 终端运行 desktop'
    command -v xrandr >/dev/null || die '找不到 xrandr，请安装 x11-xserver-utils'
    [[ $(systemctl show -p LoadState --value display-manager.service) == loaded ]] ||
        die '系统里没有可启动的 display-manager.service'
    local connector
    sudo -v
    sudo -n "$(modetest_path)" -M rockchip -c >/dev/null
    connector=$(find_dsi) || die "未找到支持 $mode 的 DSI 输出"
    if systemctl is-active --quiet display-manager.service; then
        wait_for_desktop_orientation "$connector" || die '无法旋转当前桌面'
        printf '已接管现有桌面的屏幕方向。按 Enter 停止方向跟踪。\n'
        watch_desktop_orientation "$connector"
        exit
    fi
    [[ $(<"$connector/enabled") == disabled ]] ||
        die 'DSI 已在输出，请先退出彩条测试'
    read_mcu || die '屏幕 MCU 没有应答，请核对排线、I²C 和供电'
    power_panel

    trap finish_desktop_test EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM
    trap 'exit 129' HUP
    if ! sudo -n systemctl start display-manager.service ||
       ! wait_for_dsi_output "$connector" 200; then
        sudo journalctl -u display-manager.service -b -n 30 --no-pager
        die '桌面未能启用 DSI 输出'
    fi
    wait_for_desktop_orientation "$connector" || die '无法旋转桌面'
    enable_backlight
    printf '桌面已按 1280×800 横屏输出，登录后会自动恢复该方向。按 Enter 结束测试。\n'
    watch_desktop_orientation "$connector"
)

ensure_desktop_orientation() {
    [[ $(<"$1/enabled") == enabled ]] || return 1
    local output=${1##*/} current
    output=${output#*-}
    current=$(xorg_randr "$output" --current) || return 1
    if awk -v output="$output" '
        $1 == output && $2 == "connected" && /1280x800[+-][0-9]+[+-][0-9]+ right([[:space:]]|$)/ {found=1}
        END {exit !found}
    ' <<<"$current"; then
        return
    fi
    xorg_randr "$output" --output "$output" --rotate right || return 1
    printf '%s 桌面输出已顺时针旋转 90°。\n' "$output"
}

wait_for_desktop_orientation() {
    local i
    for ((i=0; i<20; i++)); do
        if ensure_desktop_orientation "$1"; then return; fi
        sleep 0.25
    done
    return 1
}

watch_desktop_orientation() (
    local worker
    (
        while sleep 1; do
            ensure_desktop_orientation "$1" || true
        done
    ) &
    worker=$!
    trap 'kill "$worker" 2>/dev/null || true; wait "$worker" 2>/dev/null || true' EXIT
    trap 'exit 130' INT
    trap 'exit 143' TERM
    trap 'exit 129' HUP
    read -r || true
)

xorg_randr() {
    local output=$1 x_pid auth display vt arg socket i active_vt
    local -a args displays
    shift
    active_vt=$(cat /sys/class/tty/tty0/active 2>/dev/null || true)
    for x_pid in $(pgrep -x Xorg || true); do
        auth=''
        display=''
        vt=''
        displays=()
        mapfile -d '' -t args < <(sudo -n cat "/proc/$x_pid/cmdline" 2>/dev/null)
        for ((i=1; i<${#args[@]}; i++)); do
            arg=${args[i]}
            if [[ $arg == -auth ]]; then
                auth=${args[i+1]:-}
            elif [[ $arg =~ ^:[0-9]+$ ]]; then
                display=$arg
            elif [[ $arg =~ ^vt[0-9]+$ ]]; then
                vt=tty${arg#vt}
            fi
        done
        [[ -n $auth ]] || continue
        [[ -z $active_vt || -z $vt || $active_vt == "$vt" ]] || continue
        if [[ -n $display ]]; then
            displays+=("$display")
        else
            for socket in /tmp/.X11-unix/X*; do
                [[ -S $socket ]] && displays+=(":${socket##*/X}")
            done
        fi
        for display in "${displays[@]}"; do
            if sudo -n env DISPLAY="$display" XAUTHORITY="$auth" xrandr --current 2>/dev/null |
                awk -v output="$output" '$1 == output && $2 == "connected" {found=1} END {exit !found}'; then
                sudo -n env DISPLAY="$display" XAUTHORITY="$auth" xrandr "$@"
                return
            fi
        done
    done
    return 1
}

check_desktop() {
    sudo -v
    printf '\n-- 显示管理器与当前虚拟终端 --\n'
    systemctl show -p Id -p ActiveState -p SubState -p MainPID display-manager.service || true
    cat /sys/class/tty/tty0/active 2>/dev/null || true

    printf '\n-- seat0 登录会话 --\n'
    loginctl show-seat seat0 -p ActiveSession -p Sessions -p CanGraphical || true
    local session connector output
    while read -r session; do
        [[ -n $session ]] || continue
        loginctl show-session "$session" -p Id -p Name -p Class -p Type -p State \
            -p Active -p Display -p VTNr -p Remote || true
        printf '\n'
    done < <(loginctl list-sessions --no-legend | awk '$4 == "seat0" {print $1}')

    printf '\n-- DRM 与 XRandR 实际方向 --\n'
    if connector=$(find_dsi); then
        output=${connector##*/}
        output=${output#*-}
        printf '%s enabled=%s\n' "$output" "$(<"$connector/enabled")"
        xorg_randr "$output" --current | awk '$1 == "Screen" || $2 == "connected"' ||
            printf '无法通过 XRandR 读取 DSI 会话。\n'
    else
        printf '当前未发现可用的 DSI 接口。\n'
    fi

    printf '\n-- 内核输入设备 --\n'
    awk '/^[NH]:/ {print}' /proc/bus/input/devices
    printf '\n-- 属于 seat0 的输入设备 --\n'
    loginctl seat-status seat0 --no-pager | grep -E 'seat0|input|event[0-9]+' || true

    printf '\n-- 登录服务和 Xorg 输入日志 --\n'
    sudo journalctl -u display-manager.service -b -n 35 --no-pager || true
    for output in /var/log/Xorg.*.log /var/lib/sddm/.local/share/xorg/Xorg.*.log; do
        sudo -n test -f "$output" || continue
        printf '%s\n' "$output"
        sudo -n grep -Ei 'Adding input device|libinput|systemd-logind|No input driver|Permission denied|\(EE\)' "$output" | tail -30 || true
    done
}

set_test_video_mode() (
    local selected=$1 flags panel=/dsi@fe070000/panel@0 source_dtb temporary
    case $selected in
        default) flags=c11 ;;
        burst) flags=c13 ;;  # Add MIPI_DSI_MODE_VIDEO_BURST (bit 1).
        *) die '用法：video-mode <burst|default>' ;;
    esac
    source_dtb="$work_dir/${test_dtb##*/}"
    [[ -r $source_dtb && -r $test_dtb ]] || die '请先生成并安装测试启动项'
    grep -Fq "fdt $test_dtb" "$boot_conf" || die '当前启动配置没有引用测试 DTB'
    validate_dtb "$source_dtb"
    [[ $(fdtget -t x "$source_dtb" "$panel" dsi,flags) == c11 ]] ||
        die '原始测试 DTB 的 DSI 标志与基线不一致'
    temporary=$(mktemp "$work_dir/video-mode.XXXXXX")
    trap 'rm -f -- "$temporary"' EXIT
    cp -- "$source_dtb" "$temporary"
    if [[ $selected == burst ]]; then
        fdtput -t x "$temporary" "$panel" dsi,flags "$flags"
    fi
    validate_dtb "$temporary"
    [[ $(fdtget -t x "$temporary" "$panel" dsi,flags) == "$flags" ]] ||
        die '测试 DTB 的 DSI 标志校验失败'
    sudo install -m 0644 -- "$temporary" "$test_dtb.new"
    sudo mv -f -- "$test_dtb.new" "$test_dtb"
    sudo sync
    printf '已设置 DSI 视频模式 %s（0x%s）。重启后生效。\n' "$selected" "$flags"
)

test_touch() (
    local rotation=$1 source binary temporary
    case $rotation in 0|90|270) ;; *) die '用法：touch [90|270|0]' ;; esac
    require_test_boot
    source="$(dirname -- "$0")/rock3c-touch.c"
    [[ -r $source ]] || die '请把 rock3c-touch.c 和脚本放在同一目录'
    command -v cc >/dev/null || die '找不到 C 编译器 cc'
    mkdir -p "$work_dir"
    binary="$work_dir/rock3c-touch"
    if [[ ! -x $binary || $source -nt $binary ]]; then
        temporary=$(mktemp "$work_dir/touch-bin.XXXXXX")
        trap 'rm -f -- "$temporary"' EXIT
        cc -std=gnu11 -Wall -Wextra -Werror -O2 "$source" -o "$temporary"
        mv -f -- "$temporary" "$binary"
        trap - EXIT
    fi
    exec sudo "$binary" "$rotation"
)

brightness_power() (
    local percent=$1 duration=${2:-$default_fade_ms} connector output pwm sequence from
    [[ $percent =~ ^([0-9]{1,2}|100)$ ]] || die '亮度必须是 0 到 100 的整数'
    [[ $duration =~ ^[0-9]{1,9}$ ]] || die '渐变时长必须是非负整数，单位毫秒'
    percent=$((10#$percent))
    duration=$((10#$duration))
    require_test_boot
    [[ ! -L /sys/bus/i2c/devices/3-0045/driver ]] || die '屏幕 MCU 已绑定内核驱动'
    sudo -v || die '无法取得背光控制权限'
    mkdir -p "$work_dir" || die '无法创建测试工作目录'
    exec 9>"$work_dir/brightness.lock" || die '无法打开亮度锁'
    flock -x 9 || die '无法锁定亮度操作'
    connector=$(find_dsi) || die '找不到 DSI 输出，请先启动 desktop'
    output=${connector##*/}
    output=${output#*-}
    xorg_randr "$output" --current >/dev/null || die '找不到正在控制 DSI 的 X11 桌面'

    if ((percent == 0)); then
        sequence=$(od -An -v -tx1 /proc/device-tree/dsi@fe070000/panel@0/panel-exit-sequence) ||
            die '运行中的设备树缺少面板退出序列'
        if [[ ! $sequence =~ 05[[:space:]]+14[[:space:]]+01[[:space:]]+28[[:space:]]+05[[:space:]]+78[[:space:]]+01[[:space:]]+10 ]]; then
            die '运行中的面板退出序列没有预期的 DCS Display Off 和 Sleep In'
        fi
        if [[ $(<"$connector/enabled") == enabled ]]; then
            from=$(current_pwm) || die '无法读取屏幕 MCU 的当前 PWM'
            fade_backlight "$from" 0 "$duration" || die '渐暗失败'
            xorg_randr "$output" --output "$output" --off || die '关闭 DSI 输出失败'
            wait_for_dsi_output "$connector" 30 disabled || die 'DSI 输出仍处于启用状态'
        else
            mcu_write 0x96 0 || die '写入背光 PWM 失败'
        fi
        mcu_write 0x95 0x13 || die '关闭背光使能失败'
        printf '亮度 0%%，%s 输出已关闭。\n' "$output"
        exit
    fi

    if [[ $(<"$connector/enabled") != enabled ]]; then
        mcu_write 0x96 0 || die '写入背光 PWM 失败'
        from=0
        xorg_randr "$output" --output "$output" --mode "$mode" --rotate right --pos 0x0 --primary ||
            die '恢复 DSI 输出失败'
        wait_for_dsi_output "$connector" 30 || die 'DSI 未恢复输出，背光保持关闭'
    else
        from=$(current_pwm) || die '无法读取屏幕 MCU 的当前 PWM'
    fi
    pwm=$(((percent * 255 + 50) / 100))
    mcu_write 0x95 0x17 || die '启用背光失败'
    fade_backlight "$from" "$pwm" "$duration" || die '亮度渐变失败'
    printf '亮度 %s%%（PWM %s，渐变 %s ms），%s 已启用。\n' "$percent" "$pwm" "$duration" "$output"
)


rollback() {
    [[ -f $backup ]] || die "找不到启动配置备份 $backup"
    sudo cp -a -- "$backup" "$boot_conf.waveshare.new"
    sudo mv -f -- "$boot_conf.waveshare.new" "$boot_conf"
    sudo sync
    printf '已恢复原启动配置，执行 sudo reboot 生效。\n'
}

case ${1:-help} in
    help|-h|--help) usage ;;
    prepare) require_board; prepare ;;
    deps) require_board; install_test_tools ;;
    install) require_board; install_test ;;
    check)
        require_board
        mkdir -p "$work_dir"
        log="$work_dir/check-$(date +%Y%m%d-%H%M%S).log"
        printf '检查日志：%s\n' "$log"
        check_test 2>&1 | tee "$log"
        ;;
    test) require_board; test_screen ;;
    desktop) require_board; test_desktop ;;
    desktop-check)
        require_board
        mkdir -p "$work_dir"
        log="$work_dir/desktop-check-$(date +%Y%m%d-%H%M%S).log"
        printf '桌面诊断日志：%s\n' "$log"
        check_desktop 2>&1 | tee "$log"
        ;;
    video-mode) require_board; set_test_video_mode "${2:-}" ;;
    touch) require_board; test_touch "${2:-90}" ;;
    brightness) require_board; brightness_power "${2:-}" "${3:-$default_fade_ms}" ;;
    rollback) require_board; rollback ;;
    *) usage >&2; exit 2 ;;
esac

