#!/bin/sh
set -eu
dir=$PWD/.cache/style-native
test -f "$dir/build/liblvgl.a" || sh tests/style-native.sh
export HMI_SCENE_OUTPUT="$dir"
go test -count=1 ./backend -run '^TestWidgetRouting$'
go test -count=1 ./linux/lvgl-hmi/client -run '^TestWidgetsPipe$'
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/scene.c linux/lvgl-hmi/buttonmatrix.c linux/lvgl-hmi/resources.c linux/lvgl-hmi/visibility.c linux/lvgl-hmi/style_native.c \
   tests/p6/widgets.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/widgets"
timeout 5 "$dir/widgets" <"$dir/widgets.bin"
