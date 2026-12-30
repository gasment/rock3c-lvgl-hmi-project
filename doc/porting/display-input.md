# 显示与触摸移植

[返回移植指南](README.md) · [一体屏](#route-a) · [独立触摸](#route-b) · [画布和坐标](#geometry) · [唤醒与验收](#test)

先确定三个量。**物理模式**指 DRM 扫描输出的像素尺寸与刷新率，**逻辑画布**指控件使用的坐标空间，**触摸量程**来自 evdev 的绝对坐标轴。三者不一定相同。原板示例为物理 800 × 1280 竖屏、逻辑 1280 × 800 横屏、原生竖屏触摸。

<a id="probe"></a>
## 1. 从系统输出查到应用入口

在目标板检查设备。假设已从[设备清单](README.md)找到 `card1` 和 `event4`，以下编号仅作示例。`modetest`、`udevadm`、`evtest` 按需使用。检查触摸时只触碰测试区域，结束按 Ctrl+C，不要独占抓取。

~~~sh
card=/dev/dri/card1
touch=/dev/input/event4
modetest -D "$card" -c -e -p
udevadm info --query=property --name="$touch"
evtest "$touch"
~~~

- 找到 `connected` 的 connector、可用模式及刷新率、encoder、可用 CRTC 和 plane。`renderD*` 不能代替负责扫描输出的 `card*`。不要持久化上一次启动时的数字 connector ID。
- 记录触摸的 `ID_INPUT_TOUCHSCREEN`、`ID_PATH`、设备名称和序列号（若有）。读取 `ABS_X/Y` 或 `ABS_MT_POSITION_X/Y` 的 minimum 和 maximum，确认按下、移动、抬起均有事件并以 `SYN_REPORT` 分帧。
- 分别确认设备存在、服务账户有权限、显示资源未被桌面或其他显示服务占用。生产路径直接访问 DRM/KMS，Xorg 和 Weston 的旋转、校准与背光设置不会自动传入应用。

### 两条路线都要检查的源码

| 顺序 | 入口 | 当前行为 | 新板应满足 |
| --- | --- | --- | --- |
| 1 | [网关 panelDevices / runAttempt](../../backend/panel_status.go) | 取首个已连接的 `card*-DSI-*` 和名称含 `GT9271` 的输入。未找到卡时报 `no DSI`。启动主场景时强制 `LVGL_TEST_GPU_ROTATE=270` | 通过稳定标识选择目标屏和配对的输入设备，在启动时解析实际节点。把同一选择传给两个子进程 |
| 2 | [独立启动画面 splash.c](../../linux/lvgl-hmi/splash.c) | `display()` 只查 DSI，取 `modes[0]`，校验 800 × 1280，创建 32 位 dumb buffer。`put()` 和 `input()` 独立旋转 | 按选定模式创建缓冲，正确处理 pitch、绘制方向、失败页按钮和触摸映射。验证设置 CRTC 和释放 DRM master |
| 3 | [主场景 main.c](../../linux/lvgl-hmi/main.c) | `lv_linux_drm_set_file(display, argv[2], -1)` 让驱动自动选连接器 | 多输出时显式指定目标连接器。若需指定 mode 或 CRTC，检查 LVGL 的 DRM 实现并在项目补丁中落实。两阶段须使用相同输出和时序 |
| 4 | [末帧交接 handoff.c](../../linux/lvgl-hmi/handoff.c) | `handoff_begin()` 按 `800 × 1280 × 4` 字节读取 `handoff.rgb`，按 800 × 1280 上传纹理，着色器交换红蓝通道 | 与 `splash.c` 的 `pixels`、`capture()` 同步宽高、行顺序、色序和字节数。横竖屏互换时总字节数可能完全相同，仍须改纹理宽高 |
| 5 | [输入读取](../../linux/lvgl-hmi/touch_source.h)、[手势](../../linux/lvgl-hmi/swipe.inc) | 读取原始绝对坐标，LVGL 对控件执行旋转，手势另取旋转后的逻辑点 | 两处命中同一逻辑位置。启动画面要用同样的换算 |

建议在新板适配代码中集中保存连接器标识、物理模式、旋转、逻辑尺寸、触摸标识和校准数据，由网关统一解析。现有网关只传递部分信息，添加这些字段需要修改启动参数或进程间协议。`HMI_TEST_TOUCH` 只在 `HMI_PANEL_ACCEPTANCE=1` 时覆盖设备，不能作为正式设备配置。

<a id="route-a"></a>
## 2. 路线 A · MIPI-DSI 和触摸一体屏

### A1. 先确认面板由谁驱动

| 目标板现状 | 做法 |
| --- | --- |
| 原厂系统已经点亮，DRM 有对应 DSI 输出 | 保留原厂面板、供电和背光驱动。跳过原板的内核补丁、外置面板模块及加载服务，核对启动时设备就绪顺序 |
| 有 DSI 主控，没有当前屏驱动 | 按目标板和屏厂资料配置主控到面板的端点、数据通道数、像素格式、视频模式、时序、供电、复位、初始化与休眠指令、背光。先验证系统冷启动和反复亮灭 |
| 另有 DSI 转接芯片 | 核对桥接驱动、端点及下游输出。以 DRM 实际枚举的类型选择连接器，若显示为 HDMI 等类型，同时参考路线 B |

原板使用双通道 RGB888 Burst、专用 [面板模块](../../linux/rock3c-system/rock3c_panel.c) 和 [DCS 补丁](../../linux/rock3c-dsi-kernel/0001-waveshare-live-dcs.patch)。只有新板存在同一驱动限制时，才评估对应逻辑。原板的 [安装脚本](../../linux/rock3c-system/install.sh) 会处理 extlinux 启动配置，不能直接用于其他系统。

### A2. 选择唯一的触摸事件提供者

1. **内核驱动已发布 evdev。** 直接使用目标设备。移除新板对 [面板加载服务](../../linux/rock3c-system/board/rock3c-panel.service) 和 [原板触摸服务](../../linux/rock3c-system/board/rock3c-touch.service) 的依赖，修改网关选取规则。保留应用侧的输入权限和唤醒监听。
2. **控制器走 I²C，内核没有驱动。** 优先适配目标控制器驱动。确需用户态桥接时，参考 [rock3c-touch.c](../../linux/rock3c-touch.c) 的分帧、抬起和 uinput 输出。原程序写死 `/dev/i2c-3`、`0x5d`、GT9271 寄存器和 800 × 1280 校验，遇到已被内核接管的设备会退出。换芯片须同时适配识别、读帧、应答、触点跟踪和异常恢复。
3. **一体屏的触摸实际走 USB。** 保留 A1 的显示方案，触摸按 [B2](#usb) 配对。

原触摸服务检查 `rock3c_output=dsi`、依赖 `rock3c-panel.service`，并等待 `/sys/class/backlight/rock3c-waveshare/brightness` 和 `/dev/uinput`。沿用用户态桥接时应改为等待新板真实依赖。原服务的 `TOUCH_ROTATION=0` 表示桥接器保留原生坐标，后续 LVGL 负责旋转。

### A3. 对照安装方向接入应用

- 原生竖屏 800 × 1280，安装方向与原板一致，可先保留 270° 路径。仍要检查触摸驱动是否已交换或反转坐标轴。
- 原生横屏 1280 × 800，走 0° 路径。去掉网关强制 270°，同时调整启动画面的帧缓冲与交接，参考下文横屏示例。
- 其他方向和分辨率，按[画布和坐标](#geometry)统一处理。验证背光熄灭时触控芯片有电且能上报第一次按下。

<a id="route-b"></a>
## 3. 路线 B · HDMI 和独立触摸

### B1. 统一选屏

1. 从系统读取 HDMI 的连接状态和可用模式。核对外屏先上电、后上电和同时连接其他屏三种情况。建议首轮固定一个物理接口和一种经验证的输出模式。
2. 修改 `panelDevices()`。例如从 `card1-HDMI-A-1` 对应的输出找到 `/dev/dri/card1`，再解析本次启动的连接器 ID。不能只改 [外设检测](../../backend/peripherals.go)，该页可列出多种接口，实际启动另有筛选。
3. 修改 `splash.c` 的 DSI 限制与首模式选择，主场景也选择同一输出。若屏支持 1280 × 800 横屏，可先以该模式验证 1:1 显示。若屏只提供 16:9 模式，见[等比显示示例](#geometry)。
4. 对无屏启动和显示热插拔制定恢复策略。建议在断开时取消触点、释放旧输出，重连后重新解析模式、重建缓冲并恢复场景。当前代码不能保证自动完成这套流程，固定安装版本至少应明确重连后如何重启显示链路。

<a id="usb"></a>
### B2. 把触摸绑定到正确屏幕

- **USB HID 触摸。** 按 `ID_INPUT_TOUCHSCREEN=1` 和绝对轴能力过滤，再用序列号或固定 USB 端口的 `by-path` 配对。复合设备可能同时暴露鼠标、键盘和触摸。只选能提供绝对坐标与触点状态的接口。
- **独立 I²C 触摸。** 由目标板驱动提供 evdev，按设备路径和控制器标识配对。若需桥接，按 A2 处理。
- **没有触摸。** 显式跳过触摸初始化，另备管理和故障恢复入口。`setup_touch()` 收到空路径时会尝试 `/dev/input/event9`，不能靠传空字符串关闭。键鼠可参与唤醒，当前触屏输入路径不提供通用鼠标指针操作。

启动时把解析出的设备同时传给 Splash 和主场景。[输入规则](../../linux/gateway/90-rock3c-lvgl-hmi-input.rules) 使用 udev 属性授权，[网关](../../backend/input.go) 读取 `/run/udev/data/`。使用其他设备管理器时也要替换这条发现路径。`setup_touch()` 只在初始化时打开设备，USB 重插后旧文件描述符可能失效。需在拔出时取消手势、释放按下状态，重连时重新查找设备、查询量程并打开，或明确采用受控重启恢复。网关也要同步更新唤醒监听。

### B3. 横屏 1280 × 800 的最小修改示例

| 项目 | 原板 | 目标横屏 |
| --- | --- | --- |
| 物理宽高 | 800 × 1280 | 1280 × 800 |
| Splash 像素寻址 | `pixels[x][H-1-y]` | 采用 `pixels[H][W]`，按 `pixels[y][x]` 写入。扫描输出逐行按实际 pitch 拷贝。同步改 `draw()` 的局部刷新行列和偏移，先全帧验证再恢复局部更新 |
| 交接纹理宽高 | 800、1280 | 1280、800，保持与保存的帧方向一致 |
| 主场景显示旋转 | 270° | 0°，不注入旧旋转参数 |
| 触摸 | `(rawY, 799 - rawX)` 对应逻辑点 | 先把两轴分别映射至 0～1279、0～799，按安装方向校准，保持横屏方向 |
| 背光 | 原板背光驱动 | 有独立控制接口时另接适配。无可控电源时关闭自动息屏，见[背光分支](peripherals.md#backlight) |

<a id="geometry"></a>
## 4. 画布和坐标

### 先做轴校准，再统一命中位置

`setup_touch()` 读取多点轴最大值用于诊断，实际 `touch_read()` 直接交给 LVGL。不要只修改 `main.c` 中未被调用的 `map_touch()`。应让 `touch_feed()` 之后的控件、手势和独立 Splash 共享同一套转换。输入使用单点轴时查询对应的 `ABS_X/Y`，多点使用 `ABS_MT_POSITION_X/Y`。

~~~text
u = clamp((rawX - minX) / (maxX - minX), 0, 1)
v = clamp((rawY - minY) / (maxY - minY), 0, 1)
px = round(u * (physicalWidth  - 1))
py = round(v * (physicalHeight - 1))
~~~

使用浮点运算并拒绝无效量程。需要交换轴或镜像时，在归一化后、乘像素尺寸前完成。保留 LVGL 自动旋转时，控件输入传入旋转前的坐标，手势分支 `lv_display_rotate_point()` 独立得到逻辑坐标；Splash 自行执行等价换算。内核、触摸桥和应用只能各自承担约定好的变换，避免重复处理。

### 分辨率改变时选一种策略

**保留原布局。** 首选显示器支持的 1280 × 800 模式。若输出固定为 1920 × 1080，需要新增等比合成或验证可用的硬件平面缩放，现有代码不会自动加黑边。以旋转后的横屏为例，缩放比 `min(1920/1280, 1080/800) = 1.35`，内容区 1728 × 1080，左右各留 96 像素。触摸中心 `(960,540)` 应命中逻辑 `(640,400)`。

~~~text
有效区域   96 <= px < 1824，0 <= py < 1080
逻辑 X     floor((px - 96) / 1.35)
逻辑 Y     floor(py / 1.35)
~~~

忽略从黑边开始的触摸。已经按下的手指移出有效区时要取消或结束对应操作，避免卡在按下状态。缩放和偏移取自最终输出矩形，启动画面、交接纹理和主场景采用相同策略。

**改为目标原生画布。** 若需要铺满新屏并增加可用布局面积，应统一修改以下边界，并为原布局提供尺寸迁移方案。

| 层次 | 重点检查 |
| --- | --- |
| 浏览器 | [编辑器标题](../../backend/web/editor.html)、[画布缩放](../../backend/web/workspace.js)、[样式](../../backend/web/workspace.css)、[手势范围](../../backend/web/gestures.js) |
| 后端 | [动画距离](../../backend/editor/document.go)、[键盘](../../backend/editor/keyboard.go)、[Toast](../../backend/editor/toast.go)、[手势](../../backend/gestures.go)、[场景校验](../../backend/scene/program.go) |
| 渲染 | [手势边界](../../linux/lvgl-hmi/swipe.inc)、[Toast](../../linux/lvgl-hmi/toast.inc)、[图层缓冲](../../linux/lvgl-hmi/lv_conf.h)、`main.c` 离屏尺寸、[三维离屏测试](../../linux/lvgl-hmi/model3d/check.inc) |

`main.c` 可解析 90° 和 270°，现有 GPU 合成路径对 0° 和 270° 有专门处理。新方向需复核图层、弹窗、过渡、裁剪和三维热点。不要全局替换数字 800 或 1280，部分值属于时长或独立的限制。

<a id="test"></a>
## 5. 唤醒与验收

[输入规则](../../linux/gateway/90-rock3c-lvgl-hmi-input.rules) 通过 `LVGL_HMI_INPUT` 标记设备并给服务用户读权限。[网关](../../backend/input.go) 独立枚举设备，负责活动检测。[共享唤醒时刻](../../backend/input_gate.go) 经 `HMI_INPUT_FD` 交给 [C 端输入门控](../../linux/lvgl-hmi/input_gate.h)。移植保留单调时钟、`SYN_REPORT` 分帧、丢帧取消和唤醒后直到全部抬起的拦截。

- [ ] 启动、保存、服务恢复时，Splash 与主场景在同一屏，方向和颜色相同，交接不拉伸。检查 `VISIBLE → HMI_PREPARED → COMPLETE → HMI_PRESENTED`。
- [ ] 在隔离环境模拟加载失败。默认 180 秒超时后显示失败页，额外保护息屏 30 秒。核对临时控制台按钮命中和目标系统的恢复入口。
- [ ] 点击四角、中心、边缘小控件，连续拖动滑条，测试横向手势、滚动、长按、双指取消及三维热点。检查按下和抬起是否成对。
- [ ] 息屏后第一触只唤醒，松开再点才能执行。设备能唤醒但点不动时，检查渲染器选中的 `TOUCH_DEV`、权限和轴范围。
- [ ] 独立触摸重插、HDMI 晚上电、双屏及设备编号变化后，能按约定恢复，触摸不串到另一屏。

下一步阅读[外设与系统功能](peripherals.md)和[构建、部署和验收](build-deploy.md)。
