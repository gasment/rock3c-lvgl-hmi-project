#!/bin/sh
# ROCK 3C blue LED. Standalone, no HMI or device-tree changes.
#   sudo sh rock3c-blue-led.sh             wait 120 s, then switch off once
#   sudo sh rock3c-blue-led.sh --install   schedule switch-off on future boots
#   sudo sh rock3c-blue-led.sh --uninstall remove the boot timer and service
set -eu

led=/sys/class/leds/user-led1
program=/usr/local/sbin/rock3c-blue-led
unit=rock3c-blue-led
units=/etc/systemd/system

require_root() {
    if [ "$(id -u)" != 0 ]; then
        echo "Please run with sudo." >&2
        exit 1
    fi
}

switch_off() {
    if [ ! -e "$led/trigger" ] || [ ! -e "$led/brightness" ]; then
        echo "Missing LED: $led" >&2
        exit 1
    fi
    printf 'none\n' > "$led/trigger"
    printf '0\n' > "$led/brightness"
}

install_timer() {
    # Only enable for future boots. Starting an OnBootSec timer on an
    # already-running system could fire it immediately.
    umask 022
    if [ ! "$0" -ef "$program" ]; then
        install -D -m 0755 -- "$0" "$program"
    fi
    cat > "$units/$unit.service" <<EOF
[Unit]
Description=Turn off the ROCK 3C blue status LED
After=systemd-udev-trigger.service

[Service]
Type=oneshot
ExecStart=$program --timer-fired
EOF
    cat > "$units/$unit.timer" <<EOF
[Unit]
Description=Keep the ROCK 3C blue LED under kernel control for two minutes after boot

[Timer]
OnBootSec=120s
AccuracySec=1s
Unit=$unit.service

[Install]
WantedBy=timers.target
EOF
    systemctl daemon-reload
    systemctl enable "$unit.timer"
    echo "Enabled for future boots. Current LED state unchanged."
}

if [ "$#" -gt 1 ]; then
    echo "Usage: $0 [--install|--uninstall]" >&2
    exit 2
fi
case "${1-}" in
    '')
        require_root
        sleep 120
        switch_off
        ;;
    --install)
        require_root
        install_timer
        ;;
    --timer-fired)
        # The boot timer has already waited. Do not add another 120 s.
        require_root
        switch_off
        ;;
    --uninstall)
        require_root
        if [ -f "$units/$unit.timer" ]; then
            systemctl disable --now "$unit.timer"
        fi
        rm -f -- "$units/$unit.timer" "$units/$unit.service" "$program"
        systemctl daemon-reload
        echo "Uninstalled. The kernel default returns on next boot."
        ;;
    *)
        echo "Usage: $0 [--install|--uninstall]" >&2
        exit 2
        ;;
esac
