#!/bin/sh
# Runtime-only swap control for HMI performance tests.
# Usage: sudo ./board-swap.sh status|disable|enable
# The script does not modify /etc/fstab. Reboot restores the system default.
set -eu
STATE=${HMI_SWAP_STATE:-/run/hmi-swap-state}

usage() {
    echo "usage: $0 status|disable|enable" >&2
    exit 2
}

need_root() {
    if [ "$(id -u)" -ne 0 ]; then
        echo "run as root (sudo $0 $1)" >&2
        exit 1
    fi
}

show_status() {
    echo "== /proc/swaps =="
    cat /proc/swaps
    echo "== memory =="
    free -m
    echo "== swap units =="
    systemctl list-units --type=swap --all --no-legend 2>/dev/null || true
    if [ -f "$STATE" ]; then
        echo "== saved swap state =="
        cat "$STATE"
    fi
}

disable_swap() {
    need_root disable
    if [ -f "$STATE" ]; then
        echo "saved swap state already exists: $STATE" >&2
        echo "run '$0 enable' first to avoid losing the original state" >&2
        exit 1
    fi
    umask 077
    : > "$STATE"
    awk 'NR > 1 { print $1, $5 }' /proc/swaps >> "$STATE"
    if [ ! -s "$STATE" ]; then
        echo "no active swap; nothing to disable"
        rm -f "$STATE"
        exit 0
    fi

    used=$(free -m | awk '/^Swap:/ { print $3 }')
    available=$(free -m | awk '/^Mem:/ { print $7 }')
    if [ "${used:-0}" -gt "${available:-0}" ]; then
        echo "warning: swap used (${used}MB) > available RAM (${available}MB)" >&2
        if [ "${HMI_SWAP_FORCE:-0}" != 1 ]; then
            echo "refusing without HMI_SWAP_FORCE=1 (could trigger OOM)" >&2
            rm -f "$STATE"
            exit 1
        fi
    fi

    echo "disabling swap..."
    sync
    if ! swapoff -a; then
        echo "swapoff failed; restoring saved swap state" >&2
        "$0" enable || true
        exit 1
    fi
    if [ "$(awk 'NR > 1 { n++ } END { print n+0 }' /proc/swaps)" -ne 0 ]; then
        echo "swap still active after swapoff; restoring" >&2
        "$0" enable || true
        exit 1
    fi
    echo "swap disabled. saved: $STATE"
    show_status
}

enable_swap() {
    need_root enable
    restored=0
    if [ -f "$STATE" ]; then
        while read -r device priority; do
            [ -n "$device" ] || continue
            if awk 'NR > 1 { print $1 }' /proc/swaps | grep -Fxq "$device"; then
                continue
            fi
            echo "enabling $device (priority ${priority:-0})"
            if [ -n "$priority" ]; then
                if ! swapon -p "$priority" "$device"; then
                    echo "swapon failed for $device" >&2
                    exit 1
                fi
            elif ! swapon "$device"; then
                echo "swapon failed for $device" >&2
                exit 1
            fi
            restored=1
        done < "$STATE"
        rm -f "$STATE"
    fi

    if [ "$restored" -eq 0 ]; then
        # No saved state: restore fstab and enabled swap units, without
        # guessing arbitrary devices.
        swapon -a 2>/dev/null || true
        for unit in $(systemctl list-unit-files --type=swap --state=enabled --no-legend 2>/dev/null | awk '{print $1}'); do
            systemctl start "$unit" 2>/dev/null || true
        done
    fi
    echo "swap enabled"
    show_status
}

case ${1:-status} in
    status) show_status ;;
    disable) disable_swap ;;
    enable) enable_swap ;;
    *) usage ;;
esac
