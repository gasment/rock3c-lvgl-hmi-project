#!/bin/bash
set -euo pipefail
if [[ $# != 2 || ! -s $1 || ! -s $2 ]]; then
    printf '用法：%s <原厂 Module.symvers> <正式 vmlinux.symvers>\n' "$0" >&2
    exit 2
fi
LC_ALL=C diff -u \
    <(awk '$3 == "vmlinux" { print $2, $1 }' "$1" | LC_ALL=C sort) \
    <(awk '$3 == "vmlinux" && $2 != "dw_mipi_dsi_rock3c_live_display" { print $2, $1 }' "$2" | LC_ALL=C sort)
if ! awk '$3 == "vmlinux" && $2=="dw_mipi_dsi_rock3c_live_display" && $4=="EXPORT_SYMBOL_GPL" { found=1 } END {exit !found}' "$2"; then
    printf '正式镜像缺少可选面板接口导出。\n' >&2
    exit 1
fi
printf '原厂 vmlinux 导出符号 CRC 一致，新增了可选面板接口。\n'
