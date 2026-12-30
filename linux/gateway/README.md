# ROCK 3C LVGL HMI 网关

此包运行 Go 网关、浏览器管理后台、独立 Splash、panel-link 和 LVGL Status 验证场景。适用已部署 DSI 显示基线的 ROCK 3C ARM64、systemd 和 Radxa OS。持久化配置位于 `/var/lib/rock3c-lvgl-hmi`。管理后台应选定背光设备 rock3c-waveshare，供加载保亮和日常息屏使用。

## 全新安装与 PIN 校验依赖

Debian 12 ARM64 的网关使用系统 libcrypto.so.3，由运行时包 libssl3 提供。deb 已声明该依赖。面板无需安装 openssl 命令或 libssl-dev 开发包。安装前可在 deb 所在目录执行以下命令预演，文件名按实际版本调整。

~~~sh
apt-get -s install ./rock3c-lvgl-hmi_0.3.0-70_arm64.deb
sudo apt install ./rock3c-lvgl-hmi_0.3.0-70_arm64.deb
~~~

可用软件源会提供缺失的依赖。离线且缺库时，请先取得与板端发行版和架构匹配的 libssl3 和其余缺失依赖，在同一条 apt install 命令中列出各个本地 deb。直接使用 dpkg -i 不会下载依赖，缺库可能导致软件包停留在已解包、未配置状态。补齐依赖后再运行 apt install 安装本地包。服务启用按下文的部署流程执行。

## 固定按钮矩阵的行列尺寸

与 `rows` 同级的 `row_height` 可以统一设置为整数像素，也可以用 `[48, 80]` 分别指定各行高度。`column_width` 支持各行共用 `[80, 1fr]`，或按行指定 `[[80, 1fr], [1fr, 2fr, 60]]`。每行列宽项数须与该行按键数一致。未填写列宽时沿用按键的 `width` 权重。

## 按钮文本

动态按钮矩阵的 `styles.items` 和 `common_row.styles` 支持按行计算键容器、图片及四段文本的各状态样式。模板直接读取 `item`、`key`、`index` 和 `list`，例如 `color: '[[[ return item.status === "active" ? "#69CB91" : "#E63838"; ]]]'`。同一属性由 `common_row.styles` 优先覆盖。外层矩阵与共用布局没有单行上下文。

独立按钮、固定和动态按钮矩阵每键可显示一张图和四段独立文本。第四段分别写在按钮的 text4、矩阵单键的 text4 或动态列表的 common_row.text4。矩阵在 styles.items.layout 选择 Flex 或 Grid，styles.items.text4 设置公共状态样式。键内用 layout_item.text4 定位，用 styles.text4 覆盖。独立按钮直接使用 styles.layout 和 styles.text4。动作可读 trigger.button.text4、trigger.button.from?.text4 和 trigger.button.to.text4。已有配置无需迁移。

## GPIO 输出模式

旧配置默认使用持续输出。脉冲模式在「输入输出 → 输出 → 脉冲 → 编辑脉冲序列」配置。默认表单可填写空闲和启动时序，逐条增删片段与命令，并选择反馈输入和重试次数。命令内的「＋」追加片段，片段改名会更新所有引用。也可切换到 YAML 直接填写 idle、symbols、commands 和可选的 feedback。切换时同步参数，修改表单会重新生成 YAML。物理电平由波形定义，启动只设置 idle，禁用输出反转、直接改电平和恢复上次电平。编辑完成先应用到条目，再保存清单。保存可能立即改变空闲电平。

例如为一个低电平空闲的输出设置点动命令：

```yaml
idle: low
symbols:
  high_200: {level: high, duration_ms: 200}
commands:
  press: [high_200]
```

HMI 调用示例：

```yaml
tap_action:
  action: call-service
  service: gpio_output
  target: {entity_id: panel.output_gpio97}
  data: press
```

「帧前等待」默认完整等待（idle_before_mode: fixed）。选择复用空闲时间（remaining）只补足尚未过去的帧前时间，保留启动保护和完整帧后空闲。连续发送时从恢复空闲开始计算，帧间空闲至少为 idle_after_ms 加 idle_before_ms。已保存的配置不会随升级自动切换。

「发送前反馈」默认每次采样（feedback.precheck: always）。按需采样（auto）仅在翻转、重试或反馈有已知异常时前置确认，保留帧后确认。按需模式翻转重试使用首次确定的目标开关命令，缺少相应命令会停止。输出条目的「脉宽诊断」和实体属性 last_timing 提供累计等待、复用、反馈时间和末次波形各片段的软件计时，最多列出 64 段。精确物理脉宽需外部测量。

反馈引用已配置的 GPIO 输入实体，输入反转后按逻辑值确认。无反馈时状态为 unknown。feedback.retries 为额外尝试次数，默认 0。turn_on、turn_off、toggle 自动推导目标，其余命令通过 feedback.expect 指定布尔目标，未指定时只发一次。超时仍稳定不匹配时才重试，时序越界、读取失败或不稳定时停止。波形、启动保护和各次反馈等待合计需小于 10 秒。Linux 用户态无法保证硬实时，在验证设备反馈和实际脉宽前建议关闭重试。

## GPIO 输入与持续输出的反转和输入偏置

「输入输出 → 输入」中的「反转」按引脚保存，默认关闭。勾选后，低电平对应实体 true，高电平对应 false。管理页同时显示物理电平和生效的实体状态。输入和输出条目的 inverted 为布尔值，仅修改反转不会重新申请引脚或改变偏置。输入和输出实体的 attributes.level 表示物理电平，attributes.inverted 表示是否反转。不可用时不提供 level，实体仍为 unavailable。保存反转设置会立即更新实体，状态变化可触发已有自动化。

输出命令按实体状态执行，toggle 只翻转一次。管理页手动设置高、低电平时直接写入所选物理电平。

| 反转 | turn_on（实体 on） | turn_off（实体 off） |
|---|---|---|
| 关闭 | 高电平 | 低电平 |
| 开启 | 低电平 | 高电平 |

在线修改反转保持当前物理电平。启用「启动时恢复上次电平」时仍按实际电平恢复。**新建输出或启动时没有恢复值，默认输出低电平，反转时即为开启。**

在管理后台的「输入输出 → 输入」中为每个 GPIO 选择内部上下拉，保存后立即应用。输入条目的 `bias` 支持 default（省略时同样保持现有偏置）、pull_up（上拉）、pull_down（下拉）和 disabled（禁用内部上下拉）。默认选项不会撤销之前设置的上下拉，若需关闭请选择禁用。输出条目不设置 bias。输入实体的 bias 属性表示请求的配置，实际电平由引脚偏置和外部电路共同决定。

ROCK 3C 的 6.1.84-10-rk2410-nocsf 驱动会忽略 GPIO 字符设备的上下拉请求。首次配置非默认偏置时，网关通过专用 systemd 单元按需加载随包提供的 hmi_gpio_bias.ko，仅允许服务账号操作网关已占用的非中断输入。模块使用 pinctrl 设置并回读偏置。加载外部模块会使内核带有 O 标记，卸载模块不会清除该标记。若模块与内核不匹配或回读失败，保存会报错，启动时对应输入会标为不可用。更换内核后需重新评估驱动和模块兼容性。

启动恢复、新增输入、输出转输入及修改偏置时，先完成 GPIO 申请和偏置配置，再统一等待 20 ms，每隔 5 ms 采样，连续 3 次电平一致才发布。所有待确认输入共用 200 ms 窗口，读取失败会打断连续计数。超时后仅未稳定的输入显示不可用，保留配置，并在后续 100 ms 轮询中通过 3 次连续采样确认恢复。正常输入维持原有 100 ms 单次采样。此机制仅确认初值和异常恢复，不对运行时的按键动作增加防抖延时。

## 重启 LVGL 面板

本机按钮 `panel.lvgl_restart` 与概览中的「重启面板」共用管理流程。执行后面板通过 Splash 重新加载已保存的布局，网关和操作系统继续运行。手动停止的面板会重新启动。面板管理未启用或处于临时控制台时会拒绝操作。

```yaml
tap_action:
  action: call-service
  service: button.press
  target:
    entity_id: panel.lvgl_restart
```

## 从 WSL 交叉编译并打包

首次使用先准备独立的 Debian 12 AArch64 交叉工具链和 sysroot，只写入 `.cache/`，不需要 root：

~~~sh
sh tools/setup-arm64-toolchain.sh
~~~

数字键盘的 PIN 校验在 ARM64 打包时使用 OpenSSL 3 的 scrypt。旧版 sysroot 若缺少 openssl/evp.h，先重新执行上面的准备脚本。ARM64 原生构建需要 C 编译器和 `libssl-dev`，运行依赖 `libssl3` 由 deb 声明。默认开发构建沿用 Go scrypt，可用 `go test -tags=pin_openssl,netgo,osusergo ./backend -run 'Test(PINScryptCompatibility|KeyboardPIN)'` 验证打包实现。两种实现共用原有 PIN 文件格式与参数。

从 0.3.0-47 起，打包还会在副本中交叉编译 GPIO 模块。首次构建时从目标板复制 /usr/src/linux-headers-6.1.84-10-rk2410-nocsf 整个目录（含 .config、Module.symvers 和 scripts）到项目的 .cache/headers-6.1.84-10-rk2410-nocsf，或用 HMI_GPIO_HEADERS 指定其位置。ARM64 原生构建默认直接使用上述 /usr/src 目录。

请先按 [构建说明](../../BUILD.md) 准备离线日历、外部字体和模型，再从项目根目录构建三个原生程序并打包。

~~~sh
sh linux/gateway/build-native-aarch64.sh
./linux/gateway/package.sh
~~~

工具链通过 `linux/gateway/aarch64-debian12.cmake` 使用 `.cache/cross-aarch64` 中的 AArch64 GCC 和 sysroot，包版本清单见 `tools/arm64-toolchain.packages`。`build-native-aarch64.sh` 默认在 `.cache/build-aarch64` 构建，可用 `HMI_BUILD_DIR`、`HMI_NATIVE_DIR` 和 `HMI_LVGL_SOURCE` 指定构建目录、原生程序输出目录或已打补丁的 LVGL 源码副本；未指定时由 CMake 下载并校验 LVGL 9.6.0，再应用 `linux/lvgl-hmi/` 的现有补丁。

同版本调试可用 `HMI_NATIVE_DIR=bin/debug-theme HMI_PACKAGE_DIR=bin/debug-theme ./linux/gateway/package.sh`，分别指定三个 ARM64 程序所在目录及 DEB 输出目录，避免覆盖原包。两项默认均为 `bin`。需要主机已有 CMake、Go 1.26、pkg-config、readelf 和 dpkg-deb，产物及校验值写入输出目录；交叉编译器和 sysroot 由准备脚本生成。

## 在 ARM64 主机原生构建

按 [LVGL 前端说明](../lvgl-hmi/README.md) 准备板上原生构建依赖，在 ARM64 主机构建 `rock3c-lvgl-hmi`、`hmi-splash` 和 `hmi-resource-import`，分别放到 `bin/lvgl-status-arm64`、`bin/hmi-splash-arm64` 和 `bin/hmi-resource-import-arm64`，再执行 `./linux/gateway/package.sh`。通过 HMI_SPLASH_FONT 指定可用的中文 TrueType 字体。此路径用于交叉工具链异常时的对照，板端不再需要日常编译。

## 安装和首次启动

在显示基线已部署的板端，从 DEB 所在目录执行：

~~~sh
sudo apt install ./rock3c-lvgl-hmi_0.3.0-70_arm64.deb
sudo -u rock3c-lvgl-hmi /opt/rock3c-lvgl-hmi/bin/hmi-gateway init -data /var/lib/rock3c-lvgl-hmi -user admin
sudo systemctl enable --now rock3c-lvgl-hmi.service rock3c-lvgl-hmi-uart.timer
~~~

默认监听 `0.0.0.0:8765`。本机面板需能访问 127.0.0.1。修改 /etc/default/rock3c-lvgl-hmi 中的 HMI_PORT 后重启服务即可同步端口。资源目录为 /home/rock3c-lvgl-hmi-assets。升级已有安装时只安装新包，保留数据目录与账号。

## 加载和恢复

服务启动、重启、场景异常退出及保存新布局都会开始加载任务。启动时请确保 DSI 未被其他程序占用。转场持续到新场景完成数据就绪与首帧呈现。180 秒后显示失败信息和临时控制台入口，再保亮 30 秒后恢复后台空闲策略。临时控制台使用现有 panel.temporary_console 实体，网关继续工作，tty1 接管本地显示直到整机重启。实机重启由用户操作。可通过 journalctl -u rock3c-lvgl-hmi 查看 PANEL 事件。仅运行网关时可将 HMI_PANEL=0 写入环境文件后重启服务。
