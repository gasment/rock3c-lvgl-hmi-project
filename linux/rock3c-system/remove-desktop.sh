#!/bin/bash
set -euo pipefail
export LC_ALL=C

die() { printf '错误：%s\n' "$*" >&2; exit 1; }
case ${1:---plan} in
    --plan|--apply) [[ $# -le 1 ]] || die '用法：remove-desktop.sh [--plan|--apply]' ;;
    *) die '用法：remove-desktop.sh [--plan|--apply]' ;;
esac
mode=${1:---plan}
if [[ $mode == --apply && $EUID != 0 ]]; then exec sudo -- /bin/bash "$0" --apply; fi
[[ $(dpkg --print-architecture) == arm64 ]] || die '需要 ARM64 的 ROCK 3C 系统'
tr '\0' '\n' </proc/device-tree/compatible | grep -q '^radxa,rock-3c' ||
    die '设备树未识别为 ROCK 3C'
if [[ $mode == --apply && ! -c /dev/tty1 ]]; then
    die '设备缺少 tty1 虚拟控制台'
fi

desktop_seed() {
    case $1 in
        task-desktop|task-kde-desktop|gdm3|sddm|sddm-theme-breeze|gnome-shell|gnome-session|\
        kdeconnect|kde-*|kwin-*|plasma-*|kscreen|kscreenlocker|kinfocenter|systemsettings|\
        polkit-kde-agent-1|xdg-desktop-portal-kde|phonon4qt5settings|\
        kio-extras|qml-module-org-kde-newstuff|qml-module-org-kde-pipewire|\
        libkf5kdelibs4support5|libkf5kdelibs4support5-bin|\
        dolphin|konsole|kate|keditbookmarks|okular|gwenview|ark|kgamma5|akregator|konqueror|\
        baloo-kf5|kaddressbook|kamera|kwrite|korganizer|knotes|kdepim-runtime|kfind|kmail|kpeople-vcard|\
        ktexteditor-katepart|sweeper|kmailtransport-akonadi|libsasl2-modules-kdexoauth2)
            return 0 ;;
        *) return 1 ;;
    esac
}

desktop_only() {
    desktop_seed "$1" && return 0
    case $1 in
        libkf5*|qml-module-org-kde-*|kio|kio-*|kded5|kinit|kactivitymanagerd|kpackagetool5|\
        libkworkspace*|libkscreen*|libksysguard*|libkdecorations*|libkwin*|libplasma*|\
        kglobalaccel|khelpcenter|khotkeys|kmenuedit|ksshaskpass|kwayland-*|ksystemstats|\
        libnotificationmanager*|libtaskmanager*|libkpim*|libokular*|libprocessui*|libprocesscore*|libksgrd*|breeze|breeze-*|drkonqi|milou|bluedevil|powerdevil|powerdevil-data|\
        gir1.2-gdm-*|libgdm*|gnome-shell-*|gnome-session-*|gnome-settings-daemon*|mutter|mutter-common|\
        libmutter-*|gir1.2-mutter-*|gnome-control-center*|gir1.2-gnomedesktop-*|libpam-kwallet*|\
        libreoffice-kf5|libreoffice-plasma|print-manager|sddm-theme-*|ksysguard*|kgamma|kwrited|\
        frameworkintegration|oxygen-sounds|layer-shell-qt|liblayershellqtinterface*|\
        xorg|xorg-docs-core|xserver-xorg-video-all|xserver-xorg-input-all|desktop-base)
            return 0 ;;
        *) return 1 ;;
    esac
}

hmi_runtime() {
    case $1 in
        qt6*|qml6*|qmlscene-qt6|libqt6*|libdrm*|libgbm*|libegl*|libgles*|\
        libgl1*|libglapi*|libglx*|libvulkan*|mesa*|libmali-*|libmali[0-9]*|\
        libinput*|libevdev*|libxkbcommon*|xkb-data|libudev*|libgudev*|\
        gstreamer*|libgst*|libasound*|alsa-*|pipewire*|libpipewire*|wireplumber|\
        libspa-*|libpulse*|pulseaudio*|i2c-tools|libi2c*|libgpiod*|gpiod|\
        fonts-*|fontconfig*|dbus-user-session)
            return 0 ;;
        *) return 1 ;;
    esac
}

gpu_runtime() {
    case $1 in
        libdrm*|libgbm*|libegl*|libgles*|libgl1*|libglapi*|libglx*|libvulkan*|\
        mesa*|libmali*|libmali[0-9]*|libpanfrost*|panfrost*)
            return 0 ;;
        *) return 1 ;;
    esac
}

critical_runtime() {
    case $1 in
        libwayland-client0|libwayland-server0|libegl*|libgles*|libgbm*|libdrm*|\
        libgl1*|libglapi*|libglx*|libvulkan*|mesa*|libmali*|libmali[0-9]*|\
        libqt6core*|libqt6gui*|libqt6qml*|libqt6quick*|libqt6network*|\
        libinput10|libudev1|libxkbcommon0|libevdev2)
            return 0 ;;
        *) return 1 ;;
    esac
}

wayland_runtime() {
    case $1 in
        weston|libweston-*|seatd|libseat*|xwayland|wayland-utils|\
        qt6-wayland|qtwayland5|libqt6wayland*|libqt5wayland*|libqt6wl*|\
        libkf5wayland*|kwayland-*|libva-wayland2)
            return 0 ;;
        *) return 1 ;;
    esac
}

seeds=() keep=()
inventory=$(dpkg-query -W -f='${db:Status-Abbrev}\t${binary:Package}\n')
while read -r status pkg; do
    [[ $status == ii ]] || continue
    if desktop_seed "${pkg%%:*}"; then seeds+=("$pkg"); fi
    if hmi_runtime "${pkg%%:*}" && ! wayland_runtime "${pkg%%:*}"; then keep+=("$pkg"); fi
done <<<"$inventory"

wayland_purge=()
while read -r status pkg; do
    [[ $status == ii ]] || continue
    if wayland_runtime "${pkg%%:*}"; then wayland_purge+=("$pkg"); fi
done <<<"$inventory"

apt_purge() { apt-get --no-install-recommends -o APT::Get::AutomaticRemove=false "$@" ; }
purge=()
if (("${#seeds[@]}")); then
    # Only take desktop-specific orphans from this simulation. The real purge uses an explicit list.
    orphans=$(apt-get -s --no-install-recommends --autoremove purge "${seeds[@]}")
    mapfile -t purge < <(
        printf '%s\n' "${seeds[@]}"
        awk '$1 == "Purg" || $1 == "Remv" {print $2}' <<<"$orphans" |
            while read -r pkg; do
                if desktop_only "${pkg%%:*}"; then printf '%s\n' "$pkg"; fi
            done
    )
    mapfile -t purge < <(printf '%s\n' "${purge[@]}" | sort -u)
    # Simulations may omit the native architecture in output. Deduplicate both spellings.
    mapfile -t purge < <(printf '%s\n' "${purge[@]}" | awk -F: '!seen[$1]++')
    plan=$(apt_purge -s --no-auto-remove purge "${purge[@]}")
    unexpected=()
    while read -r action pkg _; do
        case $action in
            Purg|Remv)
                if ! desktop_only "${pkg%%:*}" || hmi_runtime "${pkg%%:*}" || gpu_runtime "${pkg%%:*}"; then unexpected+=("$pkg"); fi ;;
            Inst|Conf) unexpected+=("$pkg ($action)") ;;
        esac
    done <<<"$plan"
    if (("${#unexpected[@]}")); then
        printf 'APT 计划触及桌面范围以外的软件包：%s\n' "${unexpected[*]}" >&2
        exit 1
    fi
    printf '%s\n' "$plan" | awk '$1 == "Purg" || $1 == "Remv"'
    printf '计划清理 %s 个桌面包。\n' "$(awk '$1 == "Purg" || $1 == "Remv" {n++} END {print n+0}' <<<"$plan")"
else
    printf '未发现需要清理的桌面包。\n'
fi
if (("${#wayland_purge[@]}")); then
    plan=$(apt_purge -s --no-auto-remove purge "${wayland_purge[@]}")
    unexpected=()
    while read -r action pkg _; do
        case $action in
            Purg|Remv)
                if gpu_runtime "${pkg%%:*}" || critical_runtime "${pkg%%:*}"; then
                    unexpected+=("$pkg")
                fi ;;
            Inst|Conf)
                if gpu_runtime "${pkg%%:*}" || critical_runtime "${pkg%%:*}"; then
                    unexpected+=("$pkg ($action)")
                fi ;;
        esac
    done <<<"$plan"
    if (("${#unexpected[@]}")); then
        printf 'Wayland 清理计划触及 GPU/HMI 核心软件包：%s\n' "${unexpected[*]}" >&2
        exit 1
    fi
    purge+=("${wayland_purge[@]}")
    printf 'Wayland/Weston 运行库计划：\n'
    printf '%s\n' "$plan" | awk '$1 == "Purg" || $1 == "Remv"'
    printf '计划清理 %s 个 Wayland/Weston 包（保留 libwayland-client0/server0/egl1 供 Mesa/GBM 使用）。\n' "$(awk '$1 == "Purg" || $1 == "Remv" {n++} END {print n+0}' <<<"$plan")"
fi
printf '保留 %s 个已安装的 HMI 运行依赖。应用后默认启动目标为 multi-user.target，启用 tty1 登录。\n' "${#keep[@]}"
[[ $mode == --apply ]] || exit 0

stamp=$(mktemp -d /var/backups/rock3c-desktop.XXXXXXXX)
dpkg-query -W -f='${db:Status-Abbrev}\t${binary:Package}\t${Version}\n' >"$stamp/packages.tsv"
apt-mark showmanual >"$stamp/manual.txt"
systemctl get-default >"$stamp/default-target.txt"
printf '%s\n' "${purge[@]}" >"$stamp/purge.txt"
printf '%s\n' "${keep[@]}" >"$stamp/hmi-runtime.txt"

# tty1 is available before DSI is installed. When the panel service is
# already installed, order the console after it without requiring it.
if systemctl cat rock3c-panel.service >/dev/null 2>&1; then
    install -d -m 0755 /etc/systemd/system/getty@tty1.service.d
    cat >/etc/systemd/system/getty@tty1.service.d/81-rock3c-panel.conf <<'UNIT'
[Unit]
After=rock3c-panel.service
UNIT
fi
systemctl daemon-reload
systemctl enable getty@tty1.service
systemctl set-default multi-user.target
if systemctl is-active --quiet display-manager.service; then
    systemctl stop display-manager.service
fi
if (( "${#keep[@]}" )); then apt-mark manual "${keep[@]}" >/dev/null; fi
if (( "${#purge[@]}" )); then
    apt_purge -y --no-auto-remove purge "${purge[@]}"
fi
systemctl start getty@tty1.service
if command -v chvt >/dev/null; then
    chvt 1 || printf '本次未能切换虚拟终端，重启后进入 tty1。\n' >&2
fi
printf 'tty1 登录服务已启动。卸载前的清单保存在 %s。\n' "$stamp"
