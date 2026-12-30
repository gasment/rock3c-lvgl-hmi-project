#!/bin/sh
set -eu
dir=$PWD/.cache/style-native
if ! test -f "$dir/build/liblvgl.a" || ! grep -q 'if(hmi_resolved_size)' "$dir/src/src/core/lv_obj_pos.c" ||
   test "$dir/src/src/core/lv_obj_pos.c" -nt "$dir/build/liblvgl.a"; then
    sh tests/style-native.sh
fi
export E2_SCENE="$dir/editor.bin"
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi tests/input_gate.c \
   "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/input_gate"
timeout 5 "$dir/input_gate"
go test -count=1 ./backend -run '^TestEditorWorkspace$'
python3 -c 'import struct,os
with open(os.environ["E2_SCENE"],"ab") as f:
 for show in (0,1,0):f.write(struct.pack("<III",0,0,show))'
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/scene.c linux/lvgl-hmi/buttonmatrix.c linux/lvgl-hmi/resources.c linux/lvgl-hmi/visibility.c linux/lvgl-hmi/style_native.c \
   tests/editor.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/editor"
timeout 5 "$dir/editor" <"$E2_SCENE"
timeout 5 "$dir/editor" swipe-end <"$E2_SCENE"
HMI_ROUTE_SCENE="$dir/routes.bin" go test -count=1 ./linux/lvgl-hmi/client -run '^TestNativeRouteCapacity$'
timeout 5 "$dir/editor" route-capacity <"$dir/routes.bin"
timeout 5 "$dir/editor" bad <"$dir/routes.bin.bad"
LOOP_SCENE="$dir/loop.bin" go test -count=1 ./backend -run '^TestLoopScene$'
timeout 5 "$dir/editor" loop <"$dir/loop.bin"
TC_SIZE_SCENE="$dir/tc-size.bin" TC_SCENE="$dir/carousel.bin" go test -count=1 ./backend -run '^TestCarouselScene$'
timeout 5 "$dir/editor" carousel <"$dir/carousel.bin"
timeout 5 "$dir/editor" tc-size <"$dir/tc-size.bin"
ROLLER_SCENE="$dir/roller.bin" go test -count=1 ./backend -run '^TestRollerScene$'
timeout 5 "$dir/editor" roller <"$dir/roller.bin"
HMI_DROPDOWN_SCENE="$dir/dropdown.bin" go test -count=1 ./backend -run '^TestDropdown(Scene|Popup)$'
timeout 5 "$dir/editor" dropdown <"$dir/dropdown.bin"
timeout 5 "$dir/editor" dropdown-popup <"$dir/dropdown.bin.popup"
KEY_LINE_SCENE="$dir/keyline.bin" go test -count=1 ./backend -run "^TestKeyLine$"
timeout 5 "$dir/editor" slots-line <"$dir/keyline.bin"
TEXT_SLOTS_SCENE="$dir/slots.bin" go test -count=1 ./backend -run "^TestTextSlots$"
timeout 5 "$dir/editor" slots <"$dir/slots.bin"
timeout 5 "$dir/editor" slots-grid <"$dir/slots.bin.grid"
timeout 5 "$dir/editor" slots-flex <"$dir/slots.bin.flex"
KEYBOARD_SCENE="$dir/keyboard.bin" go test -count=1 ./backend -run "^TestKeyboardScene$"
timeout 5 "$dir/editor" keyboard <"$dir/keyboard.bin"
TOAST_AUTO_SCENE="$dir/auto-toast.bin" go test -count=1 ./backend -run "^TestToastStyles$"
timeout 5 "$dir/editor" auto-toast <"$dir/auto-toast.bin"
PASSWORD_SCENE="$dir/password.bin" go test -count=1 ./backend -run "^TestKeyboardPasswordPopup$"
timeout 5 "$dir/editor" password <"$dir/password.bin"
KEYBOARD_NATIVE="$dir/editor" go test -count=1 ./backend -run "^TestKeyboardScene$" -v
LAYER_SCENE="$dir/layer.bin" go test -count=1 ./backend -run '^TestLayerScene$'
timeout 5 "$dir/editor" layers <"$dir/layer.bin"
TEXT_FLOW_SCENE="$dir/text-flow.bin" go test -count=1 ./backend -run '^TestTextFlow$'
timeout 5 "$dir/editor" text-flow <"$dir/text-flow.bin"
LABEL_SCENE="$dir/label.bin" go test -count=1 ./backend -run '^TestLabelScene$'
timeout 5 "$dir/editor" label <"$dir/label.bin"
DYNAMIC_STYLE_SCENE="$dir/styles.bin" go test -count=1 ./backend -run '^TestDynamicStyle$'
timeout 5 "$dir/editor" styles <"$dir/styles.bin"
POSITION_SCENE="$dir/position.bin" go test -count=1 ./backend -run '^TestPositionTransitionBindings$'
for variant in 0 1; do timeout 5 "$dir/editor" position <"$dir/position.bin$variant"; done
BUTTON_SCENE="$dir/button.bin" go test -count=1 ./backend -run '^TestStandaloneButton$'
timeout 5 "$dir/editor" button <"$dir/button.bin"
CHART_SCENE="$dir/chart.bin" go test -count=1 ./backend -run '^TestLineChart'
timeout 5 "$dir/editor" chart <"$dir/chart.bin"
timeout 5 "$dir/editor" chart-single <"$dir/chart.bin.single"
timeout 5 "$dir/editor" chart-range <"$dir/chart.bin.range"
LINE_SCENE="$dir/line.bin" go test -count=1 ./backend -run '^TestLineScene$'
timeout 5 "$dir/editor" line <"$dir/line.bin"
timeout 5 "$dir/editor" line-two <"$dir/line.bin.two"
timeout 5 "$dir/editor" line-many <"$dir/line.bin.many"
SWITCH_SCENE="$dir/switch.bin" go test -count=1 ./backend -run '^TestSwitchScene$'
timeout 5 "$dir/editor" switch <"$dir/switch.bin"
SLIDER_SCENE="$dir/slider.bin" go test -count=1 ./backend -run "^TestSliderScene$"
timeout 5 "$dir/editor" slider <"$dir/slider.bin"
HMI_ARC_SCENE="$dir/circular.bin" go test -count=1 ./backend -run "^TestSliderCircularScene$"
timeout 5 "$dir/editor" circular <"$dir/circular.bin"
SLIDER_POPUP_SCENE="$dir/slider-popup.bin" go test -count=1 ./backend -run "^TestSliderPopup$"
timeout 5 "$dir/editor" slider-popup <"$dir/slider-popup.bin"
timeout 5 "$dir/editor" toggle <"$dir/switch.bin.toggle"
OVERFLOW_SCENE="$dir/overflow.bin" go test -count=1 ./backend -run '^TestOverflowScene$'
timeout 5 "$dir/editor" overflow <"$dir/overflow.bin"
LAYOUT_SCENE="$dir/layout.bin" go test -count=1 ./backend -run '^TestUnifiedLayoutScene$'
timeout 5 "$dir/editor" layout <"$dir/layout.bin"
MATRIX_SCENE="$dir/matrix.bin" go test -count=1 ./backend -run '^TestButtonMatrixScene$'
timeout 5 "$dir/editor" matrix <"$dir/matrix.bin"
MATRIX_PAGES_SCENE="$dir/pages.bin" go test -count=1 ./backend -run '^TestMatrixPagesScene$'
timeout 5 "$dir/editor" matrix-pages <"$dir/pages.bin"
MATRIX_OPT_SCENE="$dir/optimistic.bin" go test -count=1 ./backend -run '^TestOptimisticMatrixScene$'
timeout 5 "$dir/editor" optimistic <"$dir/optimistic.bin"
FIXED_MATRIX_SCENE="$dir/fixed-matrix.bin" go test -count=1 ./backend -run '^TestFixedMatrixViewport$'
timeout 5 "$dir/editor" fixed-matrix <"$dir/fixed-matrix.bin"
DYNAMIC_MATRIX_SCENE="$dir/dynamic-matrix.bin" go test -count=1 ./backend -run '^TestDynamicButtonMatrix$'
timeout 5 "$dir/editor" dynamic-matrix <"$dir/dynamic-matrix.bin"
DYNAMIC_MATRIX_AUTO=1 DYNAMIC_MATRIX_SCENE="$dir/dynamic-matrix.bin" go test -count=1 ./backend -run '^TestDynamicButtonMatrix$'
DYNAMIC_MATRIX_AUTO=1 timeout 5 "$dir/editor" dynamic-matrix <"$dir/dynamic-matrix.bin"
MATRIX_FIT="$dir/fit.bin" go test -count=1 ./backend -run '^TestMatrixFit$'
timeout 5 "$dir/editor" fit <"$dir/fit.bin"
head -c 200 "$dir/matrix.bin" | timeout 5 "$dir/editor" bad
# Replay the same scene with its original SCN2 record width.
python3 - <<'PY'
import os,struct,pathlib
p=pathlib.Path(os.environ["E2_SCENE"])
data=p.read_bytes()
assert data[:4]==b"SCN3"
old=bytearray(b"SCN2"+data[4:8])
pos=8
for _ in range(struct.unpack_from("<I",data,4)[0]):
    start=pos
    pos+=16
    for _ in range(2):
        pos+=4+struct.unpack_from("<I",data,pos)[0]
    old.extend(data[start:pos+22*4])
    pos+=27*4
old.extend(data[pos:])
p.with_suffix(".legacy").write_bytes(old)
PY
timeout 5 "$dir/editor" <"$dir/editor.legacy"
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/visibility.c linux/lvgl-hmi/style_native.c \
   tests/visibility.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/visibility"
timeout 5 "$dir/visibility"
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/style_native.c \
   tests/style_motion.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/style-motion"
timeout 5 "$dir/style-motion"
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
   -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/style_native.c tests/movie.c \
   "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/movie"
timeout 5 "$dir/movie"
cc -std=c11 -Wall -Wextra -Werror -DLV_CONF_PATH="\"$dir/lv_conf.h\"" -DLV_KCONFIG_IGNORE \
    -I"$dir/src" -I"$dir/src/include" -Ilinux/lvgl-hmi linux/lvgl-hmi/scene.c linux/lvgl-hmi/buttonmatrix.c linux/lvgl-hmi/visibility.c \
    linux/lvgl-hmi/style_native.c tests/image.c "$dir/build/liblvgl.a" -lm -lpthread -o "$dir/image"
timeout 5 "$dir/image" matrix-animation
if [ -n "${HMI_RESOURCE_IMPORT:-}" ]; then
    HMI_IMAGE_NATIVE="$dir/image" go test -count=1 ./backend -run '^TestImage' -v
fi
