#!/bin/sh
# Run from the repository root. Extract the pinned dependency into a separate
# test directory and use LVGL's headless defaults, never a DRM display.
set -eu
dir=$PWD/.cache/style-native
mkdir -p "$dir/src"
if [ ! -f "$dir/src/lvgl.h" ]; then
    archive="$dir/lvgl-v9.6.0.tar.gz"
    if [ ! -s "$archive" ]; then
        curl -fsSL https://codeload.github.com/lvgl/lvgl/tar.gz/refs/tags/v9.6.0 -o "$archive.part"
        mv "$archive.part" "$archive"
    fi
    echo "b20ee3acc1bba13c62d854f9ebd62e4c51e0b443b1e0225892e86442defa84df  $archive" | sha256sum -c -
    tar xzf "$archive" -C "$dir/src" --strip-components=1
fi
if ! grep -q 'static int32_t layout_translation' "$dir/src/src/core/lv_obj_pos.c"; then
    patch -d "$dir/src" -p1 <linux/lvgl-hmi/fit-layout.patch
fi
if ! grep -q 'if(hmi_resolved_size)' "$dir/src/src/core/lv_obj_pos.c"; then
    patch -d "$dir/src" -p1 <linux/lvgl-hmi/size-motion.patch
fi
printf '#ifndef LV_CONF_H\n#define LV_CONF_H\n#endif\n' >"$dir/lv_conf.h"
cmake -S "$dir/src" -B "$dir/build" -DCMAKE_BUILD_TYPE=Release -DLV_BUILD_CONF_PATH="$dir/lv_conf.h" -DCONFIG_LV_BUILD_DEMOS=OFF -DCONFIG_LV_BUILD_EXAMPLES=OFF -DLV_FETCH_DEPENDENCIES=OFF
cmake --build "$dir/build" --target lvgl -j4
HMI_NATIVE_STYLE_TEST="$dir/input" go test ./backend -run '^TestNativeStyles$' -count=1
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/style_native.c \
   tests/style_native.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/check"
"$dir/check" <"$dir/input"
cc -std=c11 -O2 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" tests/style_layers.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/layers"
"$dir/layers"
