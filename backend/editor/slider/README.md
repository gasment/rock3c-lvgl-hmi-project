# Slider 滑动进度条与圆环

元素类型为 `slider`。在编辑器选择「滑动进度条」添加，默认只读。编辑时可拖动定位，进入预览后才能操作滑条。预览默认模拟，只有开启「允许设备操作」才放行设备动作。

## 圆环

编辑器中选择「进度条 → 方向 → 圆环」。只读和读写都用一个原生 `lv_arc`，数值、显隐、动作、写入节流和反馈超时与直线滑条共用。下面的示例可直接试拖，未绑定设备。接入设备时再设置 `entity`、`value` 和 `slide_action`。

```yaml
mode: readwrite
orientation: circular
width: 220
height: 220
min: 17
max: 30
step: 0.5
value: 23.5
arc:
  start_angle: 135
  sweep_angle: 270
  thickness: 16
  rounded: true
reverse: false
write_mode: release
bubble:
  enabled: true
  text: '[[[ return trigger.value + "°C"; ]]]'
styles:
  track:
    default: {background: '#D8E5F6'}
  fill:
    default: {background: '#247ADE'}
  knob:
    default: {background: white, padding: 4px, border-radius: 50%}
```

| 字段 | 默认 | 取值和作用 |
| --- | --- | --- |
| `arc.start_angle` | 135 | 0～359 整数度，0° 向右，90° 向下，270° 向上 |
| `arc.sweep_angle` | 270 | 1～360 整数度，从起点顺时针覆盖的角度 |
| `arc.thickness` | 16 | 1～4096 整数像素，绘制时最多为半径 |
| `arc.rounded` | true | 轨道与填充的端点是否为圆头 |
| `reverse` | false | 设为 true 时从弧段终点逆时针增长，缺口位置不变 |

默认缺口朝下。要从正上方画整圈，使用 `arc: {start_angle: 270, sweep_angle: 360}`。长方形区域按短边画内切圆并居中。环心和缺口可透传触摸，可以叠放独立的数字标签或按钮。触摸扩展也会占用部分内圈空间，若中心按钮较大，可减小 `touch_extend`。

读写圆环从轨道开始拖动，整圈经过接缝时停在极值，避免跳变。轻点、长按使用各自的动作，气泡跟随当前弧端。`knob.enabled: false` 可隐藏手柄，仍可拖动。手柄沿轨道中心线运动，`knob.inside` 和 `knob.inset` 仅适用于直线。只读圆环沿用下方的 `grow` 配置，移除手柄、气泡和写入相关字段即可。

轨道和填充支持纯色、透明度、CSS 变量、JS 模板、过渡及循环动画。圆环端点用 `arc.rounded` 控制，粗细用 `arc.thickness` 控制。轨道和填充不支持渐变、图片、内距、边框、阴影或矩形圆角。手柄和气泡继续使用原有样式。

## 只读条形图

```yaml
mode: readonly
width: 320
height: 14
min: 0
max: 100
step: 1
value: var(--level)
anim_duration: 200
anim_easing: ease-out
grow:
  enabled: true
  duration: 400
  interval: 3000
  easing: ease-out
styles:
  track:
    default: {background: '#334155', border-radius: 7px}
  fill:
    default: {background: '#247ADE', border-radius: 7px}
```

默认使用原生 `lv_bar`。首次显示和父层重新进入时，从 min 生长到目标值。interval 按两次生长开始时间计算，冷却期内重新显示直接呈现当前值，设为 0 可每次触发。隐藏时停止动画。常规更新从当前画面续接，动画时长设为 0 可关闭过渡。只读允许 tap 和 hold，禁止 knob、滑动写入和同步参数。

## 读写滑条

```yaml
mode: readwrite
width: 320
height: 20
min: 16
max: 30
step: 0.5
value: var(--target-temp)
orientation: horizontal
reverse: false
touch_extend: 12
anim_duration: 200
write_mode: release
write_interval: 100
sync_timeout: 3000
bubble:
  enabled: true
  gap: 8
hold_trigger_time: 500
tap_action:
  action: set-css-variable
  variable: --last-gesture
  value: tap
hold_action:
  action: set-css-variable
  variable: --last-gesture
  value: hold
slide_action:
  action: set-css-variable
  variable: --target-temp
  value: '[[[ return trigger.value; ]]]'
styles:
  track:
    default: {background: '#334155'}
  fill:
    default: {background: '#247ADE'}
    disabled: {background: '#94A3B8'}
  bubble:
    default:
      background-color: '#1E293B'
      color: '#FFFFFF'
      padding: 6px 12px
      border-radius: 8px
    pressed:
      background-color: '#247ADE'
  knob:
    default: {background: '#FFFFFF', padding: 4px}
    pressed: {padding: 6px}
```

示例需在全局 CSS 中先定义 `--target-temp: 20;`。原生 `lv_slider` 拖动时直接跟手，外部更新和回滚保留过渡，禁止 grow。动态绑定只提供回读，写设备需在 slide_action 中显式调用服务。

| 手势 | Action | trigger.slider.phase | 行为 |
| --- | --- | --- | --- |
| 轻点 | tap_action | tap | 松手触发，保持原值 |
| 长按 | hold_action | hold | 默认 500 ms，触发一次后锁定到松手 |
| 滑动 | slide_action | drag 或 release | 主轴位移达到 8 px 且超过横向偏移时接管，跨轴优先让给父层滚动 |

每次手势只进入一路。隐藏、禁用或丢失按压会取消未提交的拖动。实时模式已发出的写入不会撤回。

- 默认 `release` 只在松手提交。选 `realtime` 后首次拖动立即提交，后续按 write_interval 限频，默认 100 ms。松手时若最终值与最近发送值不同则立即补发，相同值不会再发 release。实时动作使用 latest 合并待执行请求。
- `trigger.kind` 为 tap、hold 或 slide。`trigger.widget.id` 标识控件。按下时的值为 `trigger.from`，本次值为 `trigger.to`、`trigger.value` 和 `trigger.slider.value`。另有 `trigger.slider.min/max/step/percent`，percent 为 0～100。数值均按配置单位返回。
- 绑定时乐观更新，回读一致即确认。等待期间不一致的回读只更新回滚目标。默认超时 3000 ms 后回到最近回读值。静态值保留本地操作结果，无持久化。外部更新不会触发用户动作。

## 隐藏手柄

```yaml
mode: readwrite
knob:
  enabled: false
bubble:
  enabled: true
  text: '[[[ return trigger.value + "%"; ]]]'
```

`knob.enabled` 默认为 true。设置为 false 后，滑条沿完整填充区响应拖动，气泡跟随填充末端。轻点、长按、滑动、实时或松手写入和回读同步仍可用。此时 `knob.inside`、`knob.inset` 和 `styles.knob` 可保留，重新启用手柄后恢复生效。只读模式仍需省略整个 `knob` 分组。

## 手柄行程

读写模式可在顶层设置 `knob.inside`。默认 false 保持原生端点位置。开启后，手柄沿滑动轴留在轨道内，`knob.inset` 指定手柄边缘与两端的距离，默认 0，接受 0～4096 的整数像素。留白过大时自动缩小，手柄比行程轴还长时按轨道长度限制尺寸。正交方向仍可超出轨道。阴影不计入尺寸。

```yaml
mode: readwrite
width: 400
height: 30
value: 50
knob: {inside: true, inset: 3}
bubble: {enabled: true, gap: 8}
styles:
  track:
    default: {padding: 0px}
  knob:
    default: {padding: -3px -10px, border-radius: 3px, background: '#ffffff'}
    pressed: {padding: -2px -8px}
```

此例手柄常态为 10 × 24px，按下后为 14 × 26px。拖动和气泡跟随实际手柄位置，支持竖向和反向。填充仍采用轨道的内容区，需要完整填充时移除之前为限制手柄添加的轨道内距。手柄尺寸和状态样式继续写在 `styles.knob`。

## 拖动气泡

`bubble.text` 留空时显示原生数值。静态字符串（如 `text: 正在调节`）替换整段文字。可用 JS 模板拼接单位。

```yaml
bubble:
  enabled: true
  gap: 8
  text: |-
    [[[
      return trigger.value + "%";
    ]]]
```

`trigger.value` 是按步长吸附后的实际值。非 0～100 范围要显示相对进度时用 `Math.round(trigger.slider.percent) + "%"`。模板还能读取 `trigger.from`、`trigger.slider.min/max/step`、`entity`、`states` 和 `cssVar`。仅在拖动开始和数值改变时请求后端只读求值，独立于写入模式，不执行动作。首次等待模板时暂不显示气泡，此后等待期间保留上次结果并跟随手柄。连续等待 150ms、模板异常、空返回或输出超过 1024 字节时回退原生数值。一次拖动内保留模板气泡已测得的最大宽高，松手后重置。

预览仅在填充层裁剪轨道圆角，手柄和气泡仍可越过边界。板端使用原生指示器圆角遮罩，避免使用负的轨道内距，LVGL 会跳过这种情况下的圆角遮罩。

读写模式默认开启，沿主轴拖动时显示步长吸附后的实际值，小数位按 min、max 和 step 所需精度确定。轻点、长按、外部更新均不显示。松手、取消、禁用、隐藏时收起。气泡使用顶层原生 label，不接收触摸，避开父容器裁剪。gap 默认 8 px，范围 0～256 px。上方不足时转到下方，左右限制在屏内。

`styles.bubble` 与手柄使用相同的状态分组。常用样式包括背景、颜色、圆角、内距、字号、阴影。字体资源 ID 配置在 `styles.bubble.default.font-family`。只读模式不接受 bubble 和 styles.bubble。属性栏切换模式时，若原有配置不适用，会先要求确认再移除。

## 弹窗进出

弹窗及其嵌套容器里的滑条跟随弹窗整体移动、缩放和淡入淡出。入场时读写滑条按当前值绘制，需要生长的只读条先显示轨道。入场完成后开放交互并启动生长动画。退场时立即取消拖动、收起气泡，滑条保留当前画面随弹窗退出。普通页面保持原有显隐时序。

## 通用配置

- 默认 `min: 0`、`max: 100`、`step: 1`，最多三位小数，按小数位放大后的范围和跨度须在 int32 内。动态值限制在范围内，按 min 起算吸附步长，保留 max 端点。
- value 可写数值、实体、CSS 变量或 JS 模板。省略时优先使用 entity 的 state，否则使用 min。
- orientation 默认 auto，根据宽高自动选 horizontal 或 vertical。圆环需要显式选择 circular。reverse 可反向。touch_extend 默认为 12 px。
- 时间均为毫秒。缓动可选 linear、ease-in、ease-out、ease-in-out。默认 ease-out。
- track、fill、knob 分别对应 MAIN、INDICATOR、KNOB，支持 default、pressed、focused、hovered、disabled 和统一 CSS 动态样式。禁用可使用 disabled 或 widget_disabled。

## 圆环回归

`tests/editor.sh` 验证真实场景协议、弧端命中、父层手势、气泡、动作包、全圈接缝、动态宽度、反向生长及样式过渡。`TestEditorBrowser` 覆盖属性栏和预览交互。

使用已配置的 ARM64 构建目录，可以另外构建离屏探针。以下命令在项目根目录运行。

```sh
mkdir -p .cache/arc-test
HMI_ARC_SCENE="$PWD/.cache/arc-test/scene.bin" HMI_ARC_BENCH="$PWD/.cache/arc-test" \
  go test -count=1 ./backend -run '^TestSliderCircularScene$'
cmake --build "$HMI_BUILD_DIR" --target hmi-slider-arc-test
```

将探针和三个场景文件放在板端同一临时目录，在该目录下运行以下命令。无需占用屏幕或修改服务。

```sh
export EGL_PLATFORM=surfaceless HMI_RESOURCE_CACHE="$PWD"
./hmi-slider-arc-test <scene.bin
./hmi-slider-arc-test horizontal <horizontal.bin
./hmi-slider-arc-test circular <circular.bin
```

第一项读回图像检查像素。后两项均测三个控件同步生长，先预热 60 帧，再测 600 帧。计时包含动画更新、LVGL 绘制和 GPU 完成等待，跳过逐帧截图回读。这里的 `over_budget` 指耗时超过 16.67 ms 的帧数。离屏没有 DRM 翻页或 vblank 事件。
