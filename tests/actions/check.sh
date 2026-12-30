#!/bin/sh
set -eu
dir=$PWD/.cache/style-native
test -f "$dir/build/liblvgl.a" || sh tests/style-native.sh
cc -std=gnu11 -Wall -Wextra -Werror -DHMI_TEST_BACKDROP -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
  -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/scene.c linux/lvgl-hmi/buttonmatrix.c linux/lvgl-hmi/resources.c linux/lvgl-hmi/visibility.c linux/lvgl-hmi/style_native.c \
  tests/actions/native.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/actions"
HMI_ACTION_TEST="$dir/actions" go test -race ./backend -run '^TestActionNative$' -count=1 -v
