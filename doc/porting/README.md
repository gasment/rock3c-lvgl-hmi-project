# 新板移植指南

适用于将本项目移到另一块 Linux 板卡，或保留 ROCK 3C 但更换显示器、触摸控制器、系统镜像。当前实现以 **ROCK 3C / RK3566、Debian 12 ARM64、systemd、微雪 10.1-DSI-TOUCH-A** 为参照。文中源码路径相对仓库根目录。新板示例用于指导适配，尚未在这些目标硬件上验证。

**优先让目标板自己的系统把屏幕、触摸和外设驱动起来，再接入 HMI。** Web 后台、编辑器、HA 通信、模板、自动化、动作调度和大部分控件可以复用。主要工作集中在 Linux 设备发现、显示与输入坐标、硬件访问权限、原生依赖和打包。即使两块板都是 RK3566，也要核对设备树、内核和驱动接口。

| 你的硬件 | 先读 | 最容易漏掉的地方 |
| --- | --- | --- |
| MIPI-DSI 屏，触摸集成在屏上 | [路线 A · 一体屏](display-input.md#route-a) | 触摸可能另走 I²C 或 USB。确认由谁驱动，背光关闭后还能否收到触摸 |
| HDMI 显示器，独立 USB 或 I²C 触摸 | [路线 B · 独立触摸](display-input.md#route-b) | 系统能显示 HDMI 桌面后，网关、启动画面和 LVGL 仍需统一选屏、方向和触摸映射 |
| 接口不变，只换分辨率或旋转方向 | [画布和坐标](display-input.md#geometry) | 启动画面、最后一帧交接、手势、编辑器和截图测试各有独立假设 |
| 只换 GPIO、传感器、音频、网络或 NPU | [外设与系统功能](peripherals.md) | 运行时不启用某项功能，打包脚本仍可能要求对应模块和模型 |
| 换发行版、CPU 架构、图形驱动或服务管理器 | [构建、部署和验收](build-deploy.md) | ARM64 只说明指令集。要核对系统库、GPU 用户态驱动、内核 ABI 和服务权限 |

## 1. 先分清交付边界

| 层次 | 当前实现 | 新板处理 |
| --- | --- | --- |
| 启动与内核 | [DSI 内核补丁及构建](../../linux/rock3c-dsi-kernel/)、[DSI 试验脚本](../../linux/rock3c-dsi-test.sh) | 由目标板的系统镜像、引导程序、内核和设备树提供。先保留可启动的旧入口和串口或远程恢复手段 |
| 显示和触摸系统包 | [面板驱动、启动项与服务](../../linux/rock3c-system/)、[GT9271 读取器](../../linux/rock3c-touch.c) | 原板独立部署。目标板已能提供 DRM 与 evdev 时，通常可以省去整套原板服务 |
| 板级外设 | [ROCK 3C 外设脚本](../../linux/rock3c-peripherals/) | 按新板原理图、引脚复用和驱动重新配置。不要沿用原板 DT 修改、引脚编号或启动参数 |
| 应用 | [Go 网关与 Web](../../backend/)、[LVGL 渲染器](../../linux/lvgl-hmi/)、[应用打包](../../linux/gateway/package.sh) | 为目标系统重建，复用业务层。应用 deb 不安装上述 DSI 内核或触摸系统包，但会包含 **GPIO 偏置内核模块**、功耗脚本、服务与权限规则 |

原板 `install.sh hdmi` 只切换原板的系统启动配置。当前仓库没有通过一个环境变量完成全链路 HDMI 切换的入口。新板不要执行原板的安装、桌面清理、设备树修改或提频脚本。

## 2. 开工前采集新板信息

在目标板执行以下只读检查。命令按 Linux sysfs 和常用工具编写，缺少某项工具时可从系统镜像的设备信息中补齐。先确认当前启动的内核与板型，再记录设备与用途之间的关系。

~~~sh
uname -m
uname -r
cat /etc/os-release
ps -p 1 -o comm=
if [ -r /proc/device-tree/model ]; then
    tr -d '\000' </proc/device-tree/model
    echo
fi
ls -l /dev/dri/ /dev/input/by-path/ /sys/class/backlight/ 2>/dev/null
for c in /sys/class/drm/card*-*; do
    [ -r "$c/status" ] || continue
    printf '%s  ' "$c"
    cat "$c/status"
    [ ! -r "$c/modes" ] || cat "$c/modes"
done
for n in /sys/class/input/event*/device/name; do
    [ -r "$n" ] || continue
    printf '%s  ' "$n"
    cat "$n"
done
ls -l /dev/gpiochip* /dev/i2c-* /dev/ttyS* /dev/serial/by-id/ 2>/dev/null
cat /proc/asound/pcm 2>/dev/null
~~~

把以下信息记到新板的适配说明中，后续测试都用同一份记录。

- **显示**　带输出接口的 DRM card、连接器名称、可用模式、实际刷新率、GPU 驱动、物理安装方向、是否有桌面合成器占用。`modes` 只列尺寸，刷新率和当前路由再用 [DRM 检查](display-input.md#probe) 确认。
- **触摸**　控制器、总线、内核驱动、设备标识、X/Y 最小值与最大值、方向、绑定哪块屏、息屏后是否继续上报。
- **外设**　背光节点及量程、GPIO 芯片和线偏移、总线号、设备地址、串口、声卡、网卡、热区和 NPU。注明哪些硬件缺席、哪些改由 HA 提供。
- **构建**　CPU 架构、用户态 ABI、目标系统库、内核版本与模块策略、服务账户及设备组。记录移植前的启动方式和恢复步骤。

## 3. 模块改动清单

**必核** 表示每个本地显示版本都要核对，接口一致时可保留原实现。**条件** 表示按目标功能选择。**可复用** 表示在接口和逻辑画布保持一致时，通常只需回归测试。

| 范围 | 功能 | 主要源码入口 | 处理要点 |
| --- | --- | --- | --- |
| 必核 | 屏幕与触摸发现、子进程启动 | [panel_status.go](../../backend/panel_status.go)、[peripherals.go](../../backend/peripherals.go) | 统一实际选屏与外设诊断，移除对屏种、控制器名称和固定方向的隐含依赖 |
| 必核 | 启动画面、接管与重载 | [splash.c](../../linux/lvgl-hmi/splash.c)、[handoff.c](../../linux/lvgl-hmi/handoff.c) | 连接器、模式、缓冲区尺寸和格式、方向、失败时的触控 |
| 必核 | 上屏、GPU、刷新 | [main.c](../../linux/lvgl-hmi/main.c)、[drm-poll.patch](../../linux/lvgl-hmi/drm-poll.patch)、[CMakeLists.txt](../../linux/lvgl-hmi/CMakeLists.txt) | DRM/KMS、GBM、EGL、GLES、翻页事件、刷新周期、GPU 内存预算 |
| 必核 | 触摸、手势和唤醒 | [touch_source.h](../../linux/lvgl-hmi/touch_source.h)、[input.go](../../backend/input.go)、[input_gate.go](../../backend/input_gate.go) | 设备配对、坐标变换、时间戳、释放与取消、唤醒首触拦截 |
| 必核 | 背光和息屏 | [data.go](../../backend/data.go)、[backlight.go](../../backend/backlight.go) | 明确可调亮度、可开关和无控制三种情况，保证存在可用的唤醒路径 |
| 必核 | 工具链、运行库、安装 | [交叉构建](../../linux/gateway/build-native-aarch64.sh)、[打包](../../linux/gateway/package.sh)、[服务](../../linux/gateway/rock3c-lvgl-hmi.service)、[安装后处理](../../linux/gateway/postinst) | sysroot、架构、强制资源、内核模块、服务依赖和权限 |
| 条件 | 变更逻辑画布 | [编辑器](../../backend/web/workspace.js)、[布局编译](../../backend/editor/)、[手势](../../backend/gestures.go)、[场景](../../backend/scene/program.go) | 同步浏览器、后端校验与渲染器的尺寸、边界和已有布局 |
| 条件 | GPIO、反馈、脉冲与偏置 | [gpio_linux.go](../../backend/gpio_linux.go)、[gpio.go](../../backend/gpio.go)、[偏置模块](../../linux/rock3c-gpio-bias/) | 重做编号到物理线的映射，核对偏置、启动电平、重启保持和反馈 |
| 条件 | 光照、温湿度、雷达 | [i2c_sensors.go](../../backend/i2c_sensors.go)、[ld2410.go](../../backend/ld2410.go) | 现有驱动换总线可先配参数，换协议须增加适配 |
| 条件 | 声音、Wi-Fi、网卡 | [audio.go](../../backend/audio.go)、[wifi.go](../../backend/wifi.go)、[network_entities.go](../../backend/network_entities.go) | ALSA 设备、网络管理栈、链路读取和授权 |
| 条件 | 热区、系统控制、设备标识 | [system_entities.go](../../backend/system_entities.go)、[system_management.go](../../backend/system_management.go)、[device_info.go](../../backend/device_info.go) | 热区名、调频、控制台、重启、机型与服务名 |
| 条件 | NPU 和控制助手 | [detect.go](../../backend/ai/npu/detect.go)、[语义编码器](../../backend/deviceassistant/encoder/)、[assistant.go](../../backend/assistant.go) | 检测路径、推理运行库、模型目标和无 NPU 的构建路径 |
| 可复用 | 业务逻辑与控件 | [HA](../../backend/ha.go)、[动态绑定](../../backend/binding/)、[CSS 转译](../../backend/csslv/)、[自动化](../../backend/automation.go)、[动作调度](../../backend/action_scheduler.go)、[控件绘制](../../linux/lvgl-hmi/scene.c) | 保持实体 ID、单位、可用性、事件和场景协议稳定。检查布局内引用的本机实体是否仍有对应硬件 |

## 4. 推荐的移植顺序

1. **跑通目标板系统。** 让系统独立完成开机、显示和触摸上报，验证可回退。多屏先只接目标屏。
2. **做最小应用包。** 先处理 [构建时的硬依赖](build-deploy.md#package)，使用新的数据目录和空 GPIO 配置。用 `HMI_PANEL=0` 验证 Web、布局保存和预览，暂缓真实设备联动。
3. **跑通显示闭环。** 按 [屏幕类型](display-input.md) 验证启动画面、首帧交接、触摸、保存重载、超时和恢复。优先保留 1280 × 800 逻辑画布。
4. **逐项接入外设。** 参考 [外设分支](peripherals.md)，每增加一项都检查设备权限、诊断、本机实体和缺失时的表现。
5. **完成发行验证。** 走一遍 [全新安装、升级与回退](build-deploy.md#acceptance)，记录实测结果，再为目标板发布单独的包和适配说明。

新板通过验收的依据是目标系统上的实际结果。原板的构建成功、浏览器预览和离屏测试各自只能覆盖部分链路。

[原版源码构建指南](../build/README.md) · [显示与触摸](display-input.md) · [外设与系统功能](peripherals.md) · [构建与验收](build-deploy.md)
