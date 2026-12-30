#!/bin/bash
set -euo pipefail
if [[ $EUID != 0 ]]; then exec sudo -- /bin/bash "$0" "$@"; fi

printf '%s\n' '--- Active graphical session ---'
session=$(loginctl show-seat seat0 -p ActiveSession --value)
if [[ -n $session ]]; then
    loginctl show-session "$session" -p Name -p Class -p Type -p State -p Display -p VTNr
fi
active_vt=$(cat /sys/class/tty/tty0/active 2>/dev/null || true)

printf '\n%s\n' '--- DSI rotation in active X11 session ---'
found=false
while read -r pid; do
    [[ -r /proc/$pid/cmdline ]] || continue
    mapfile -d '' -t args <"/proc/$pid/cmdline"
    auth= vt= display=
    for ((i=1; i<${#args[@]}; i++)); do
        case ${args[i]} in
            -auth) auth=${args[i+1]:-} ;;
            vt[0-9]*) vt=tty${args[i]#vt} ;;
            :[0-9]*) display=${args[i]} ;;
        esac
    done
    [[ -n $auth && ( -z $active_vt || -z $vt || $active_vt == "$vt" ) ]] || continue
    for socket in /tmp/.X11-unix/X*; do
        [[ -S $socket ]] || continue
        candidate=:${socket##*/X}
        [[ -z $display || $display == "$candidate" ]] || continue
        output=$(DISPLAY="$candidate" XAUTHORITY="$auth" xrandr --current --prop 2>/dev/null) || continue
        if grep -E '^DSI-[0-9]+ connected' <<<"$output"; then
            awk '/^DSI-[0-9]+ connected/ {dsi=1; next}
                 /^[^[:space:]]/ {dsi=0}
                 dsi && /panel orientation:/ {print}' <<<"$output"
            if command -v xinput >/dev/null; then
                printf '\n%s\n' '--- GT9271 X11 transformation ---'
                DISPLAY="$candidate" XAUTHORITY="$auth" xinput list-props 'Waveshare GT9271 (ROCK 3C)' 2>&1 |
                    grep -E 'Coordinate Transformation Matrix|Calibration Matrix|Device Node|unable to find' || true
            fi
            found=true
            break
        fi
    done
    if $found; then break; fi
done < <(pgrep -x Xorg || true)
if ! $found; then printf '%s\n' 'DSI XRandR unavailable in this session'; fi

printf '\n%s\n' '--- Installed display and active touch settings ---'
grep -H -E 'Rotate|^TOUCH_ROTATION=' /etc/X11/xorg.conf.d/81-rock3c-dsi.conf /etc/default/rock3c-touch 2>/dev/null || true
systemctl show rock3c-touch.service -p ActiveState
ps -eo args | awk '$1 == "/usr/local/lib/rock3c-display/rock3c-touch"'
