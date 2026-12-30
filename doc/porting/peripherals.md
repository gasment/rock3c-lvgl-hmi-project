# 外设与系统功能移植

[返回移植指南](README.md) · [显示与触摸](display-input.md) · [构建与验收](build-deploy.md)

先在新板使用空的硬件配置，再从 Web 管理页逐项启用。下文列出配置文件名便于排查，路径相对网关的 `-data` 目录，原服务使用 `/var/lib/rock3c-lvgl-hmi`。新增硬件类型时同时检查 [外设检测](../../backend/peripherals.go)、[本机实体](../../backend/local_entities.go)、[Web 表单](../../backend/web/admin.html) 和 [管理脚本](../../backend/web/admin.js)，避免出现界面可选但后端无法操作的设备。

<a id="backlight"></a>
## 1. 背光、息屏和唤醒

[硬件读写](../../backend/data.go) 枚举 `/sys/class/backlight/*`，[亮度策略](../../backend/backlight.go) 处理手动调节、光照联动、空闲息屏和唤醒。`backlight-settings.json` 的 `device` 初始值可继承 `settings.json` 的 `backlight`，迁移旧配置时两处都要核对。

| 新板接口 | 适配步骤 |
| --- | --- |
| 有 `max_brightness`、`brightness` 和有效的 `bl_power` | 在 Web 选择新设备。亮度按 0～100% 映射，优先读 `actual_brightness`，否则读 `brightness`。开屏写 `bl_power=0`，关屏写 `4`。实测驱动是否真正响应并能恢复原亮度 |
| 只有亮度可用 | 可保留 `panel.screen_brightness`。缺少可读 `bl_power` 时当前实现不会生成 `panel.backlight`。若节点存在但不起作用，也应显式禁用电源控制或增加适配。需要亮度归零代替息屏时，另行实现非零亮度保存、恢复和状态反馈 |
| 有独立 PWM、GPIO 电源开关或显示器控制接口 | 优先让目标系统提供一致的背光接口。否则实现单独的读写适配，明确开关、亮度、状态回读和失败恢复。显示断电若导致 DRM 断开，还需重建显示链路 |
| HDMI 或其他无可控背光的屏幕 | 不绑定不存在的背光设备，`idle_seconds` 保持 0，停用依赖自动息屏、亮度或背光状态的动作。若要画黑屏，需另做遮盖与唤醒逻辑，不能据此报告显示器已断电 |

原驱动的 `panel_state`、`fade_ms` 和 `resume_brightness` 属于扩展能力。普通背光设备缺少 `fade_ms` 时不要下发渐变参数。原 [背光规则](../../linux/rock3c-system/board/81-rock3c-backlight.rules) 仅匹配 `rock3c-waveshare`，独立显示包省略后需为新节点单独提供最小写权限。该规则中的 `WL_OUTPUT` 是 Weston 映射，不能替代直接 DRM 下的触摸配对。

先测手动调亮、调暗和恢复，再开自动逻辑。光照依赖 `panel.illuminance`，雷达唤醒依赖 `panel.occupancy`。确认息屏不会同时切断所有唤醒源，测试触摸首按拦截及传感器离线时的行为。

## 2. GPIO 输入、持续输出和脉冲

### 2.1 先建立编号表

[GPIO 底层](../../backend/gpio_linux.go) 使用 Linux GPIO 字符设备 v2。原板允许编号 0～159，按整数除法计算 bank，查找芯片 **label** 为 `gpio<bank>` 的 `/dev/gpiochip*`，线偏移为编号对 32 取余。例如逻辑编号 97 对应 label `gpio3`、offset 1。它不代表排针第 97 脚，也不保证设备文件叫 `gpiochip3`。

1. 用 `gpiodetect` 和 `gpioinfo` 查看芯片 label、线名和占用情况。按新板原理图建立“逻辑编号 → 排针 → 芯片标识 → offset → 用途 → 空闲电平”表。保留启动、存储、显示和总线使用的引脚。
2. 若分组相同，仍需验证每条线。若 bank 不等长或 label 命名不同，替换 `openGPIO()` 的查找逻辑。同步修改 `maxGPIO`、Web 表单上限、[GPIO 权限](../../linux/gateway/90-rock3c-lvgl-hmi-gpio.rules) 的父设备匹配及可用线路检查。
3. 若改变逻辑编号，迁移 `gpio.json`、`panel.input_gpio…` 和 `panel.output_gpio…` 的布局引用、自动化、反馈实体及 HA 侧映射。先清空输出配置再逐个核对，避免旧的物理恢复值落到新线路上。

### 2.2 选择偏置实现

| 情况 | 操作 |
| --- | --- |
| 只使用外部电阻或系统已配好 | 输入偏置选 `default`，保持现状。`disabled` 表示主动关闭偏置，在当前实现中仍会调用板级模块 |
| 内核已支持 GPIO v2 上下拉 | [请求结构](../../backend/gpio_linux.go) 已有偏置标志，仍要检查 [配置应用](../../backend/gpio.go) 与 [额外偏置交换](../../backend/gpio_bias_linux.go)，移除对专用设备的调用。用实际电平验证，不只检查请求是否成功 |
| 内核不支持 | 保留外部偏置或为目标板单独开发驱动，界面只展示可用选项。原 [hmi_gpio_bias.c](../../linux/rock3c-gpio-bias/hmi_gpio_bias.c) 校验板型并访问 RK356x GRF/PMUGRF，不能只改 compatible 或内核版本继续使用 |
| 不使用 GPIO | `gpio.json` 不配置任何线路，移除原板偏置模块的[构建和安装依赖](build-deploy.md#package)。如裁掉整个功能，同时调整 Web、实体和系统权限 |

### 2.3 接入后验证

- 输入先观察物理电平，再验证反转后的逻辑状态。给偏置和采样留出稳定时间，确认启动时不会误触发自动化。
- 持续输出在无恢复值时默认物理低电平。反转输出下，`turn_on` 对应低电平，`turn_off` 对应高电平。后台手动电平和恢复值按物理电平处理。首次验证先断开实际负载。
- [脉冲模式](../../backend/gpio_pulse.go) 按用户定义的符号和空闲电平工作。用逻辑分析仪在空闲及系统负载下核对脉宽、空闲区间与反馈重试。重复执行可能改变结果的动作要单独验证。
- [文件描述符保留](../../backend/gpio_fdstore_linux.go) 依赖 systemd。核对服务的 `NotifyAccess` 和 `FileDescriptorStoreMax`，分别验证服务重启、完整停止再启动及断电冷启动。没有相同机制时需要另行解决输出释放和重申请之间的电平变化。

## 3. 传感器与总线

光照、温湿度和雷达均有 `disabled`、`test`、`ha`、`sensor` 四种来源。默认不启用。无本地硬件时可先用测试值验证界面，再切到 HA 实体。只有选择 `sensor` 时才需要对应的本地采集链路。

| 功能与配置 | 原版初始参数 | 换板处理 |
| --- | --- | --- |
| [光照](../../backend/sensors.go) · `sensors.json` 的 `light` | BH1750，I²C 总线初值 0，`0x23`，1000 ms | 从实际设备节点选择总线和地址。不要直接假设传感器都在 I²C4。验证照度、过滤和自动亮度上下限 |
| [温湿度](../../backend/climate_sensor.go) · `climate-sensor.json` | SHT2x，总线 4，`0x40`，10000 ms。SHT30 支持 `0x44` 或 `0x45` | 同协议改型号、总线与地址即可。不同协议补齐读数转换、校验、采样周期、异常恢复与诊断 |
| [人体雷达](../../backend/radar.go) · `radar-sensor.json` | LD2410B，串口 4，256000 波特，8N1，无流控 | 当前 [串口驱动](../../backend/ld2410.go) 打开 `/dev/ttyS%d`。同名设备可改编号。`ttyAMA*`、`ttyUSB*` 或稳定符号链接需要扩展设备选择和路径校验，验证自定义波特率 |

**I²C 分支。** 先用 `i2cdetect -l` 列出适配器。当前 [采集代码](../../backend/i2c_sensors.go) 使用 `/dev/i2c-N` 和 `I2C_SLAVE`，若设备已由内核驱动占用，应选定唯一读数来源。改用 IIO 或 hwmon 时新增读取实现并保留单位与错误反馈。外设页的手动地址扫描独立于正常采样，避免在有屏幕、触控或未知器件的总线上盲扫。

**UART 分支。** 检查引脚复用和串口控制台是否占用目标端口。外设页可列出一些 USB 串口，雷达驱动仍只拼接 `ttyS` 路径。[活动统计](../../linux/gateway/read-uart-activity) 从 `/proc/tty/driver/serial` 读取计数，由 [定时器](../../linux/gateway/rock3c-lvgl-hmi-uart.timer) 触发。其他串口要调整统计和显示映射，或停用该项诊断。收发计数不能代替有效雷达帧验证。

原 [I²C4 和 UART4 脚本](../../linux/rock3c-peripherals/rock3c-enable-i2c4-uart4.sh) 使用 ROCK 3C 的引脚复用。换板只参考启用步骤。每个传感器都要验证断开、重连、异常读数和恢复后第一次有效值，检查依赖它的主题、亮度和自动化。

## 4. 音频

[音频管理](../../backend/audio.go) 的 `audio.json` 默认自动选择，优先 `CARD=MAX98357A,DEV=0`，再从 `/proc/asound/pcm` 选择可播放设备。显式设备失效时不会自动换卡。

| 硬件 | 如何接入 |
| --- | --- |
| USB 声卡、板载 Codec、HDMI 音频 | 用 `aplay -l` 核实播放设备，优先选稳定的 ALSA 卡名与设备号。例如列表中的卡 ID 为 `USB`、设备 0，核对 `plughw:CARD=USB,DEV=0`。测试重启后选卡及 HDMI 热插拔 |
| I²S 功放 | 先由新板系统配置时钟、引脚、声卡和功放使能。原 [MAX98357A 脚本](../../linux/rock3c-peripherals/rock3c-enable-max98357a.sh) 使用原板 I²S 和 SD 引脚。其他功放需调整默认选择和 SD 开关显示 |
| 无音频 | 关闭触屏提示音与播放入口，确认滚轮音和其他声音动作不会反复尝试打开设备 |

检查 `audio` 组、`/usr/bin/aplay` 和 MP3 解码路径 `/usr/bin/mpg123.bin`。分别验收普通播放、[短音播放](../../backend/audio_pcm.go)、[滚轮音](../../backend/audio_ratchet.go)、音量与静音。

## 5. 网络、系统信息和身份

| 环境 | 当前依赖及处理 |
| --- | --- |
| NetworkManager 管理 Wi-Fi | [Wi-Fi 操作](../../backend/wifi.go) 使用 `nmcli`，核对 [polkit 授权](../../linux/gateway/51-rock3c-lvgl-hmi-wifi.rules)。多无线网卡时检查实际选中接口，验证扫描、连接、断线和重连 |
| 只有以太网 | 可保留 Web、HA 和 ESPHome。核对 [链路检测](../../backend/network_entities.go) 的 `device`、`type`、`carrier`、`speed`，桥接或虚拟接口可能不匹配。若裁掉 Wi-Fi，打包默认仍依赖 NetworkManager |
| 使用其他网络管理栈 | 替换连接和扫描逻辑，或关闭管理入口并移除对应授权与包依赖。链路状态另由 `/proc/net/route`、sysfs、`iw` 和 [nl80211](../../backend/wifi_speed_linux.go) 读取，需单独测试 |
| 不同 CPU/GPU 热区 | [系统实体](../../backend/system_entities.go) 查找 `cpu-thermal`、`soc-thermal` 和 `gpu-thermal`。对照 `/sys/class/thermal/thermal_zone*/type` 增加匹配，校验温度单位。缺失时保持不可用，避免误报 0 ℃ |
| 新板名称和 HA 发现 | 用户可配置设备名称。[设备信息](../../backend/device_info.go) 中的机型与默认值、[ESPHome](../../backend/native.go) 默认标识、Web 标题和 Splash 仍有原板文案。manufacturer 取系统 hostname。多板同时使用须验证设备标识唯一、HA 发现和实体绑定 |

产品显示名、协议标识和 Linux 服务名可独立处理。保留旧实体 ID 可减少布局迁移工作。若改服务名，还要同步[安装和授权链路](build-deploy.md#services)。

## 6. NPU 与控制助手

- **没有 NPU 或不使用推理。** 关闭控制助手的 NPU 语义检索，可保留名称和类别匹配。检查 [配置开关](../../backend/assistant_catalog.go)、[运行回退](../../backend/assistant.go) 和 [Web 状态](../../backend/web/assistant.js)。要从发行包完全剔除模型，另按[无 NPU 构建](build-deploy.md#package)处理。
- **另一块 Rockchip 板有 RKNN。** [硬件检测](../../backend/ai/npu/detect.go) 当前检查 `/proc/device-tree/npu@fde40000/status`、`/sys/bus/platform/devices/fde40000.npu`、其下的 DRM render 节点、`/sys/module/rknpu/version` 和 `/lib/aarch64-linux-gnu/librknnrt.so`。按目标板定位真实设备、驱动和库，不要固定 `renderD128`。核对 [推理运行时](../../backend/ai/npu/runtime_linux_arm64.go) 和 [语义运行时](../../backend/deviceassistant/encoder/runtime_linux_arm64.go)，按[模型生成指南](../build/models.md)核对目标芯片，必要时重新转换并验证输出。
- **其他厂商加速器。** 需要新的检测和推理实现，核对输入输出张量、分词、数值精度和相似度。未实现前使用名称匹配。原板 [NPU 启用脚本](../../linux/rock3c-peripherals/rock3c-enable-npu.sh) 不适用于其他平台。

设备节点存在只能证明基础条件。用控制助手的模拟识别验证预期候选、歧义拒绝、黑白名单及断开推理后的表现，同时检查运行推理时画面是否稳定。

## 7. 性能策略与控制台

[系统管理](../../backend/system_management.go) 初次移植建议保留 `factory`。`screen-performance` 通过 [性能服务](../../linux/gateway/rock3c-lvgl-hmi-performance.service) 调用 [调频脚本](../../linux/rock3c-peripherals/set-display-performance)，涉及 CPU `cpufreq/policy*` 和 GPU `devfreq` 的最低频率，停止时尝试还原。换板后重新核对节点、可写范围、温控和恢复，实测功耗后再开放。没有 `panel.backlight` 时还要重新确定策略启停条件。

[临时控制台](../../linux/gateway/enter-temporary-console) 依赖系统虚拟终端、`getty@tty1` 和运行标记。没有虚拟终端的系统应提供独立恢复方式，并同步调整 Web、启动失败页和本机动作。系统重启、临时控制台、偏置模块加载和调频都要核对服务授权范围。

[返回移植指南](README.md) · [继续构建、部署和验收](build-deploy.md)
