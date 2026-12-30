# 构建、部署和验收

[返回移植指南](README.md) · [显示与触摸](display-input.md) · [外设适配](peripherals.md) · [原版构建命令](../build/README.md)

以原版源码树为起点，给新板使用独立的构建目录和发布包。下文命令沿用原包名、服务名及目录。若已更名，请同时替换对应的检查命令。没有完成目标板适配前，不要直接安装原板 deb。

## 1. 选择构建路线

| 目标 | 可以沿用 | 需要修改或验证 |
| --- | --- | --- |
| Debian 12 ARM64、systemd、兼容的系统库 | [工具链准备](../../tools/setup-arm64-toolchain.sh)、[依赖清单](../../tools/arm64-toolchain.packages)、[CMake 工具链](../../linux/gateway/aarch64-debian12.cmake) | 核对 GPU 用户态库与内核驱动、DRM 权限、内核模块及板级服务。不同板卡使用相同 CPU 架构也要经过这些步骤 |
| ARM64，换 Debian 发行版本或其他 Linux 发行版 | Go 业务、场景协议和大部分 C/C++ 代码 | 换成目标发行版 sysroot，核对 libc、C++ ABI、动态加载器、OpenSSL、图形和图像库。更新包名和安装脚本。非 Debian 系统使用其原生打包方式 |
| x86_64、ARM32 等其他架构 | Web、与平台无关的 Go 模块和 LVGL 控件逻辑 | 更换交叉编译器、CMake 处理器、Go 目标、ELF 校验、产物名及包架构。复查 ioctl 常量、结构体对齐、输入时间戳、内存映射、跨进程数据和板级代码的构建条件 |
| 无 systemd、udev 或 polkit | 网关及子进程协议可作为起点 | 另做启动顺序、目录所有权、输入权限、设备变化监听、受限系统操作、定时任务和 GPIO 句柄保留。只转换服务文件无法覆盖这些行为 |
| 只有 framebuffer、仅桌面窗口或缺少可用的 GLES 驱动 | 可先启用 Web 和编辑器 | 要完整上屏需新增显示后端，替换或适配 KMS 翻页、独立 Splash、图层合成、输入和性能计时。当前没有通过启动参数切换为纯软件渲染的实现 |

### 图形环境先验条件

[渲染配置](../../linux/lvgl-hmi/lv_conf.h) 启用 Linux DRM 和 NanoVG，关闭 `LV_USE_DRAW_SW`。[原生构建](../../linux/lvgl-hmi/CMakeLists.txt) 基于 LVGL 9.6.0、项目补丁和链接器 `--wrap`，涉及 DRM 翻页、事件处理与 EGL 配置。更换 LVGL 版本、链接器或 GPU 驱动时逐项核对。`HMI_LVGL_SOURCE` 指向已应用完整补丁的独立 LVGL 源码。

- 确认能够创建 GBM/EGL 上下文、分配及扫描输出缓冲区，并在目标卡上完成 KMS 翻页。启动画面还会创建 dumb buffer。
- [末帧交接](../../linux/lvgl-hmi/handoff.c) 与 [图层合成](../../linux/lvgl-hmi/transition_gl.c) 使用 `#version 300 es` 着色器。完整路径需要验证 GLES 3.0 及相关功能。仅凭安装了 `libgles2` 或初始化时看到 OpenGL ES 字样无法判定。
- 检查日志中的实际 `GL_RENDERER`，排除意外落到软件实现。先跑普通控件，再测弹窗、动图和三维。CMake 的 `HMI_MODEL_WIDGET` 只控制三维控件编译，关闭它不能去掉主渲染器的 GLES 依赖。

<a id="package"></a>
## 2. 处理应用包的硬依赖

[package.sh](../../linux/gateway/package.sh) 包含构建、校验、安装文件和 Debian 元数据四部分。以下裁剪是**移植时需要实施的源码修改**。原脚本没有现成的无 GPIO 模块或无 RKNN 打包选项。

### 2.1 GPIO 偏置

- **目标板不需要原板偏置模块。** 从打包脚本去掉调用 [模块构建脚本](../../linux/rock3c-gpio-bias/build.sh) 和安装 `hmi_gpio_bias.ko` 的步骤。脚本还用通配符复制服务和规则，需排除 [加载单元](../../linux/gateway/rock3c-lvgl-hmi-gpio-bias.service)，同步清理 [系统授权](../../linux/gateway/52-rock3c-lvgl-hmi-system.rules)、[专用设备规则](../../linux/gateway/90-rock3c-lvgl-hmi-gpio.rules) 及 [卸载逻辑](../../linux/gateway/prerm)。若仍用标准 GPIO，请保留对应的 gpiochip 权限，调整[偏置处理](peripherals.md)。
- **保留专用模块。** 原构建脚本固定校验 `6.1.84-10-rk2410-nocsf` 和 AArch64。`HMI_GPIO_HEADERS` 只改变查找目录。移植前先验证模块针对目标 SoC 的实现，再按目标内核版本、配置、符号表、架构和模块签名策略重新构建。检查模块的 vermagic 和实际加载结果。

### 2.2 RKNN

原包要求 `backend/ai/npu/forecast.rknn`，还会检查 `HMI_ASSISTANT_MODELS` 下的 `encoder.rknn`、`tables.bin`、`vocab.txt`、`LICENSE-BGE.txt`、`SHA256SUMS`，校验后安装语义模型。缺失时在网关启动前就会构建失败。

若准备发布无 RKNN 的 ARM64 包，可按下列步骤在移植分支实现。

1. [预测模块](../../backend/ai/npu/runtime_linux_arm64.go) 用 `go:embed` 嵌入预测模型。[语义编码器](../../backend/deviceassistant/encoder/runtime_linux_arm64.go) 也有原生实现。二者的文件名限制为 Linux ARM64，当前通过 cgo 选择原生路径。仅删打包中的文件检查仍会触发嵌入依赖。
2. 给两组原生文件和对应的 [预测替代实现](../../backend/ai/npu/stub.go)、[编码器替代实现](../../backend/deviceassistant/encoder/stub.go) 设置互斥的构建条件。例如新增 `no_rknn` 标签，原生文件用 `cgo && !no_rknn`，两个替代文件用 `!linux || !arm64 || !cgo || no_rknn`，保留原生文件名的平台约束。
3. 在无 RKNN 分支给网关的 Go 编译标签加入新标签，同步跳过模型预检、校验和安装。保留离线历表和启动字体。不要仅为去掉模型就对整个生产网关关闭 cgo，原版 [PIN 校验](../../backend/pin_scrypt_openssl.go) 依赖 OpenSSL。
4. 检查外设页和控制助手均正确反映不可用状态。分别构建带模型与不带模型的版本，验证名称匹配和语义模式，不让缺少加速器影响基本操作。

### 2.3 其他编译产物与资源

| 目标 | 默认行为 | 新板检查 |
| --- | --- | --- |
| 网关 | `GOOS=linux GOARCH=arm64 CGO_ENABLED=1`，标签 `pin_openssl,netgo,osusergo`，检查 `libcrypto.so.3` | Debian 12 编译时用目标架构的 `libssl-dev`，运行时依赖 `libssl3`。同时准备 `backend/calendar/local_data.go` |
| [panel-link](../../linux/lvgl-hmi/client/) | 同架构，关闭 cgo | 保留本机回环与显示密钥访问，核对与网关、渲染器的版本匹配 |
| LVGL、Splash、资源导入器 | [原生编译脚本](../../linux/gateway/build-native-aarch64.sh) 构建三个目标，检查 AArch64 并把 `lvgl-status-arm64` 安装为 `rock3c-lvgl-hmi` | 换架构时同步更新脚本与打包的二次校验。核对 FreeType、WebP、GdkPixbuf、librsvg 等运行库，测试实际使用的字体、图片和动画 |
| 启动字体、用户资源 | `HMI_SPLASH_FONT` 默认为 `.local/splash.ttf`，应用资源默认在 `/home/rock3c-lvgl-hmi-assets` | 确保字体覆盖所需字形，用户资源另行部署，核对路径大小写、读取权限及[分发许可](../../THIRD_PARTY_NOTICES.md) |

## 3. 构建和检查产物

按[原版构建指南](../build/README.md)准备 Go、日历和依赖。开发机从仓库根目录运行以下回归。`build.sh` 构建当前主机架构且禁用 cgo，不能替代正式应用包。

~~~sh
for n in 0 1 2; do python3 tests/p6/generate.py "$n"; done
go test ./...
go vet ./...
sh build.sh
sh tests/style-native.sh
sh tests/editor.sh
sh tests/p6/check.sh
sh tests/actions/check.sh
~~~

以下示例适用于保留 Debian 12 ARM64 工具链和原包名的移植分支。先完成第 2 节适配并准备保留的资源。切换工具链或新板型号时更换 `target`，避免复用旧的 CMake 检测结果。

~~~sh
set -eu
target=example-board
export HMI_BUILD_DIR="$PWD/.cache/build-$target"
export HMI_NATIVE_DIR="$PWD/bin/$target/native"
export HMI_PACKAGE_DIR="$PWD/bin/$target/packages"
sh linux/gateway/build-native-aarch64.sh
sh linux/gateway/package.sh
version=$(sed -n 's/^backend=//p' VERSION)
pkg="rock3c-lvgl-hmi_${version}_arm64.deb"
(cd "$HMI_PACKAGE_DIR" && sha256sum -c "$pkg.sha256")
deb="$HMI_PACKAGE_DIR/$pkg"
dpkg-deb -f "$deb" Package Version Architecture Depends Recommends
dpkg-deb -c "$deb"
check=$(mktemp -d)
dpkg-deb -R "$deb" "$check"
for f in "$check"/opt/rock3c-lvgl-hmi/bin/*; do
    if file "$f" | grep -q ELF; then
        readelf -h "$f" | grep -E 'Class:|Machine:'
        readelf -d "$f" | grep NEEDED || true
    fi
done
~~~

核对解包后的 `DEBIAN`、服务、udev、polkit 和程序清单。裁剪功能后检查对应程序、启动入口与卸载动作是否一并处理。动态加载的 RKNN 库、GPU 驱动和外部命令仍要在目标系统单独检查。发布时把板型写进发布目录与兼容性说明，防止两个同名包混用。

### 单独验证渲染器

安装目标板包后，可以在启用受管显示前单独检查图形环境。以下命令假设原服务账户和路径不变，`card1` 为已核实的显示卡。先确认没有其他进程接管屏幕，第二条测试会在屏幕上显示 10 秒测试画面，仅在隔离环境执行。

~~~sh
renderer=/opt/rock3c-lvgl-hmi/bin/rock3c-lvgl-hmi
sudo -u rock3c-lvgl-hmi "$renderer" --offscreen
sudo -u rock3c-lvgl-hmi "$renderer" --drm /dev/dri/card1 10 kms
~~~

离屏测试使用 pbuffer，不验证 KMS 和触摸。第二条测试检查 DRM 基础显示、`GL_RENDERER`、`KMS_MODESET` 与 `KMS_SUMMARY`，不包含受管场景的启动交接。`--drm` 后的数字是独立测试秒数，不能用它指定刷新率。受管运行时网关传入的 `60` 也不表示屏幕固定 60 Hz。

<a id="services"></a>
## 4. 服务、权限和首次运行

| 检查点 | 迁移内容 |
| --- | --- |
| [主服务](../../linux/gateway/rock3c-lvgl-hmi.service) | `After=rock3c-panel.service rock3c-touch.service` 是顺序约束，不能保证设备已经就绪。替换为实际需要的单元、设备就绪检测和超时重试。网关负责拉起 Splash、panel-link 与渲染器，不要另起第二个常驻渲染服务 |
| [服务常量](../../backend/rock3c_services.go) | 统一核对账户、控制台标记、GPIO 句柄名、串口统计文件和输入属性。若更名，核对 [panelDir](../../backend/panel_status.go) 的 `/opt/rock3c-lvgl-hmi/bin/`、[偏置服务名](../../backend/gpio_bias_linux.go)、unit、默认文件、权限规则、维护脚本及旧安装迁移 |
| [安装后处理](../../linux/gateway/postinst) | 服务账户为 `rock3c-lvgl-hmi`，按存在情况加入 video、render、i2c、dialout、gpio、audio。新建资源目录优先给 `radxa`，否则给服务账户。按新板用户调整上传权限，已有目录另行检查 |
| [输入授权](../../linux/gateway/90-rock3c-lvgl-hmi-input.rules) | 检查 `setfacl`、`LVGL_HMI_INPUT`、触摸和唤醒设备。输入、DRM、背光、GPIO、串口和声卡按实际功能分别授权，使用服务账户验证 |
| [系统管理](../../backend/system_management.go) | 原版通过 systemd 与 polkit 控制特定服务。`HMI_SYSTEMD_MANAGEMENT=0` 可关闭该管理入口及偏置模块按需启动，仍需单独处理网络与其他外设 |
| [升级](../../linux/gateway/postinst) 和 [卸载](../../linux/gateway/postrm) | 升级会尝试重启已有服务。删除 UART 或 GPIO 相关组件后同步调整 `postinst`、`prerm`、`postrm`。测试中保留独立恢复通道 |

### 分阶段启用

1. **先检查安装计划。** 在隔离的新板系统中从 deb 所在目录执行 `apt-get -s install ./文件名.deb`。核对架构、依赖及将被移除的包，确认后再用 `sudo apt install ./文件名.deb` 安装移植包。升级前备份应用数据和资源，避免在运行中的原设备直接试装。
2. **先验证后台。** 新装时在 `/etc/default/rock3c-lvgl-hmi` 保留所需端口并设置下面三项。默认服务监听 `0.0.0.0:8765`，示例限制到本机，远程调试可用端口转发。`HMI_PANEL=0` 只关闭受管显示，仍需确保没有旧自动化和硬件输出配置。

~~~ini
HMI_BIND=127.0.0.1
HMI_PORT=8765
HMI_PANEL=0
HMI_SYSTEMD_MANAGEMENT=0
~~~

3. **首次初始化。** 主服务有 `ConditionPathExists=/var/lib/rock3c-lvgl-hmi/account.json`。只在全新安装且没有账户时执行 `init`，按提示设置密码。已有账户升级不要重复初始化。

~~~sh
sudo -u rock3c-lvgl-hmi /opt/rock3c-lvgl-hmi/bin/hmi-gateway init -data /var/lib/rock3c-lvgl-hmi -user admin
sudo systemctl enable --now rock3c-lvgl-hmi.service
systemctl status rock3c-lvgl-hmi.service --no-pager
journalctl -u rock3c-lvgl-hmi.service -b -n 100 --no-pager
~~~

4. **接管屏幕。** 先核对 Web 登录、布局保存、资源导入和预览。按[显示路线](display-input.md)确认 DRM 空闲后，将 `HMI_PANEL` 改为 `1`，在维护窗口重启应用服务。保留回环访问，`panel-link` 需要连接本机网关。测试开机和保存时的交接。
5. **逐项启用外设。** 仅在保留串口统计时启用 `rock3c-lvgl-hmi-uart.timer`。待系统管理授权、控制台和恢复方式验证后再决定是否启用 `HMI_SYSTEMD_MANAGEMENT=1`。最后导入已检查过的布局和资源，重新配置本机设备。跨板不直接搬用旧机的 GPIO 状态、账户、令牌和设备身份。

<a id="acceptance"></a>
## 5. 验收与回退

| 测试 | 通过条件 |
| --- | --- |
| 新装与冷启动 | 没有依赖原板预装文件。账户初始化后能登录，应用能够等到设备就绪，没有连续重启或权限错误 |
| 显示和输入 | 走完[专项检查](display-input.md#test)，包括保存重载、超时、横竖方向、首触和重连 |
| 场景与资源 | 同一布局在浏览器和实机检查文本基线、字体、图像、弹窗、键盘、动图、触摸和三维热点，验证资源导入失败时可诊断 |
| 外设 | 每项验证有设备、无设备和恢复三种情况，检查状态、单位、可用性以及是否误触发自动化。输出先用空载或模拟测试 |
| 性能 | 相同完整布局下各记录 60 秒连续切页、滚动和三维拖动。记录分辨率、刷新率、驱动、温度、内存、活动 FPS、P95、最大渲染耗时与漏刷 |
| 升级与回退 | 配置、资源和账户保留。能切回已验证的目标板系统与应用包，并恢复匹配的数据备份。断电恢复后确认 GPIO、背光、网络、设备标识和控制台状态 |

在 Web 的 **LVGL 性能诊断** 中采集动态场景并导出 CSV。对 60 Hz 屏可沿用活动帧率接近 60 FPS、`missed_vblank=0` 的目标，每刷新周期约 16.67 ms。其他屏按实际模式核算预算。数据缺失或 `dropped` 非零时应先查采集完整性。静止时显示会回填目标帧率，复核 `active_fps`、`render_p95`、`render_max` 和逐帧序列。三维拖动还要对照触摸与姿态更新频率。

[采集端](../../linux/lvgl-hmi/performance.inc) 默认周期 16666667 ns，[模式设置](../../linux/lvgl-hmi/main.c) 可根据时序更新。换用其他 modeset 路径时确认周期确实更新。[后端](../../backend/performance.go) 有每次采集秒数乘 120 的样本上限，接入更高刷新率时须复核。

### 常见故障

| 现象 | 优先排查 |
| --- | --- |
| 有 HDMI 桌面，应用报 `no DSI` | `panelDevices()` 的 DSI 筛选，接着检查 Splash 的连接器和固定模式限制 |
| 能显示启动画面，主场景无法接管 | DRM master、连接器与模式一致性、GPU 驱动、着色器、`panel-link` 回环通信及首帧事件 |
| 只有交接瞬间错位、偏色 | `handoff.rgb` 宽高、行序、色序与 `glTexImage2D` 参数 |
| 触摸只能亮屏，或重插后点不动 | 网关活动监听与 LVGL 实际打开的节点分别检查，核对重新打开、ACL 和坐标范围 |
| Web 正常，但应用不显示 | 检查 `HMI_PANEL`、连接器、账户权限、桌面占用及临时控制台标记 |
| 不用 GPIO 或 NPU 仍构建失败 | 核对模块编译、模型预检与 `go:embed` 是否按同一构建条件裁剪 |
| root 可用，服务用户失败 | 对照实际设备节点、用户组、udev、ACL、polkit 和资源目录权限，避免将整个网关改成 root 运行 |

[返回移植指南](README.md) · [原版构建指南](../build/README.md)
