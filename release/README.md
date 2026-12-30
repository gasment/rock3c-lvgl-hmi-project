# ROCK 3C LVGL HMI · 0.3.0-70 部署包

适用于采用 extlinux 的 Radxa OS ARM64 ROCK 3C 和微雪 10.1-DSI-TOUCH-A。显示系统压缩包包含触摸服务。应用包包含管理后台、布局编辑器、LVGL 渲染器和本地控制助手模型，不包含个人布局、设备凭据或用户素材。

## 已有设备升级

已安装配套 DSI 内核和 0.3.0-66 起使用的触摸服务时，只需升级应用。先备份配置，再把应用包和同名的 `.sha256` 文件放在同一目录执行以下命令。升级期间面板可能短暂中断，无需重新初始化账户。

~~~sh
sha256sum -c rock3c-lvgl-hmi_0.3.0-70_arm64.deb.sha256
sudo apt install ./rock3c-lvgl-hmi_0.3.0-70_arm64.deb
systemctl is-active rock3c-lvgl-hmi.service
~~~

## 全新安装

### 0. 准备文件并核对原始系统

断电确认 DSI 排线、触摸连接和屏幕独立供电。准备 SSH 和串口或其他可恢复的控制台。把本目录的 `SHA256SUMS` 和其中列出的文件上传到板端同一个目录。

~~~sh
sha256sum -c SHA256SUMS
dpkg --print-architecture
uname -r
test -s /boot/extlinux/extlinux.conf
dpkg-query -W linux-image-6.1.84-10-rk2410-nocsf
~~~

预期架构为 `arm64`，原厂运行内核为 `6.1.84-10-rk2410-nocsf`，其 Debian 包版本为 `6.1.84-10`。正式 DSI DEB 明确依赖这版原厂内核。版本不符时，先换用对应的原厂系统或内核再继续。

### 1. 清理桌面，保留本地控制台

在板端 SSH 中执行。可在 DSI 尚未点亮时先查看并执行桌面清理。

~~~sh
tar -xzf rock3c-display-system-arm64.tar.gz
bash rock3c-display-system/remove-desktop.sh --plan
~~~

确认 APT 计划后再应用。此步骤会停止桌面登录管理器，设置 `multi-user.target` 并启用 tty1。

~~~sh
sudo bash rock3c-display-system/remove-desktop.sh --apply
systemctl get-default
~~~

### 2. 安装正式 DSI 内核和显示系统

仍在上传目录执行。显示安装脚本会保留原厂启动项。

~~~sh
sudo apt update
sudo apt install ./rock3c-dsi-kernel_6.1.84-10+qthmi1_arm64.deb
sudo ./rock3c-display-system/install.sh dsi
sudo reboot
~~~

重连后确认屏幕显示 tty1。核对 DSI 输出、快速关显、扫描状态和触摸服务。

~~~sh
rock3c-displayctl status
systemctl is-active rock3c-panel.service rock3c-touch.service
ls /sys/class/backlight/rock3c-waveshare
~~~

预期输出为 DSI，状态中 `live_dcs`、`scanout` 均为 `true`。如果没有显示，先检查独立供电和排线，再看 `sudo journalctl -b -k` 中的面板探测日志。保留的原厂启动项可用于恢复。

### 3. 安装后端并初始化账号

回到上传目录执行。DEB 会安装 systemd 单元、Polkit、udev 规则及硬件辅助工具，建立独立服务账号和数据目录。首次安装时由下面的命令显式启动网关和 UART 采集定时器。

~~~sh
sudo apt install ./rock3c-lvgl-hmi_0.3.0-70_arm64.deb
sudo -u rock3c-lvgl-hmi /opt/rock3c-lvgl-hmi/bin/hmi-gateway init -data /var/lib/rock3c-lvgl-hmi -user admin
sudo systemctl enable --now rock3c-lvgl-hmi.service rock3c-lvgl-hmi-uart.timer
systemctl is-active rock3c-lvgl-hmi.service rock3c-lvgl-hmi-uart.timer
sudo journalctl -b -u rock3c-lvgl-hmi.service --no-pager -n 80
~~~

初始化会要求输入两次管理员密码，长度至少十个字符。在电脑打开板端的 8765 端口，使用设置的管理账号登录。后台应显示版本 `0.3.0-70`，可在概览中核对 LVGL 面板状态。如需修改监听地址或端口，编辑 `/etc/default/rock3c-lvgl-hmi` 后重启网关。

在显示设置选择 `/sys/class/backlight/rock3c-waveshare`，依次测试亮度、归零、恢复、自动息屏及输入唤醒。按需配置 HA 和 ESPHome，后者启用后默认监听 6053，实体在「API 管理 → 实体清单」按需勾选。可用 `radxa` 通过 SFTP 上传音频等资源到 `/home/rock3c-lvgl-hmi-assets`。

### 4. 按需接入 I²C4、UART4、MAX98357A 和 NPU

先完成 DSI 基础验收。按 I²C4/UART4 → MAX98357A → NPU 的顺序执行，跳过不需要或已完成的步骤。每步检查通过再应用，最后统一重启。已启用 NPU 的设备不要从头重复执行前两个脚本。

NPU 脚本使用 Python 3.9 及以上版本和板端 Radxa DKMS 0.1.27 提供的 `rk3568-npu-enable.dtbo`。若 `check` 提示缺失或校验失败，请先核对当前内核对应的覆盖文件。

~~~sh
sudo apt install device-tree-compiler python3
sudo bash ./rock3c-enable-i2c4-uart4.sh check
sudo bash ./rock3c-enable-i2c4-uart4.sh apply
sudo bash ./rock3c-enable-max98357a.sh check
sudo bash ./rock3c-enable-max98357a.sh apply
sudo bash ./rock3c-enable-npu.sh check
sudo bash ./rock3c-enable-npu.sh apply
sudo reboot
~~~

重连后按所装硬件检查 `i2cdetect -l`、`ls -l /dev/ttyS4`、`aplay -l`，功放可执行 `bash ./rock3c-enable-max98357a.sh test` 试音。原厂镜像若缺 I²C 检测或音频工具，安装 `i2c-tools` 和 `alsa-utils`。新包默认推荐这些工具。

启用 NPU 后再次运行 `sudo bash ./rock3c-enable-npu.sh check`，确认运行中 NPU 为 `okay`。需要撤销时执行 `sudo bash ./rock3c-enable-npu.sh restore` 并重启。如无法正常启动，可在 U-Boot 选择 `ROCK 3C DSI (without NPU)`，保留此前的总线和功放配置。

## 可选工具 · 开机两分钟后关闭蓝灯

[rock3c-blue-led.sh](rock3c-blue-led.sh) 通过 Linux 的 `/sys/class/leds/user-led1` 控制蓝色指示灯。前 120 秒保持内核原有的心跳闪烁，随后关闭触发器并熄灯。脚本执行后退出，不影响绿色电源灯，不依赖 HMI，也不修改设备树。

**安装到板端**　将脚本复制到 ROCK 3C，进入脚本所在目录执行以下命令。

~~~sh
sudo sh ./rock3c-blue-led.sh --install
systemctl is-enabled rock3c-blue-led.timer
~~~

返回 `enabled` 表示定时器已启用。安装不会改变当前灯态。从下次开机起，systemd 按系统启动时间计时，约 120 秒后关灯。

**本次开机手动运行**　无需安装。以下命令从执行时开始等待 120 秒，关灯后返回。等待期间请保持终端连接，按 Ctrl+C 可取消本次等待。手动运行不会重置已启动的开机定时器。

~~~sh
sudo sh ./rock3c-blue-led.sh
~~~

**检查关灯结果**　等待结束后，触发器列表应选中 `[none]`，亮度应为 `0`。

~~~sh
cat /sys/class/leds/user-led1/trigger
cat /sys/class/leds/user-led1/brightness
~~~

**卸载与恢复**　卸载会移除定时器、服务和已安装的脚本。下次重启恢复系统默认行为。

~~~sh
sudo /usr/local/sbin/rock3c-blue-led --uninstall
~~~

如需卸载后立即恢复心跳闪烁，可执行以下命令。

~~~sh
echo heartbeat | sudo tee /sys/class/leds/user-led1/trigger
~~~

## 部署文件

| 文件 | 用途 |
| --- | --- |
| [HMI 应用包](rock3c-lvgl-hmi_0.3.0-70_arm64.deb) | 安装或升级面板应用 |
| [DSI 内核](rock3c-dsi-kernel_6.1.84-10+qthmi1_arm64.deb) | 适配指定版本的原厂内核 |
| [显示系统](rock3c-display-system-arm64.tar.gz) | 显示驱动、触摸服务与安装工具 |
| [I²C4 与 UART4](rock3c-enable-i2c4-uart4.sh) | 启用传感器总线和串口 |
| [MAX98357A](rock3c-enable-max98357a.sh) | 启用音频功放 |
| [NPU](rock3c-enable-npu.sh) | 启用神经网络处理器并保留回退启动项 |
| [蓝灯定时关闭](rock3c-blue-led.sh) | 可选，开机 120 秒后熄灭蓝色指示灯 |
| [交换空间工具](board-swap.sh) | 可选的性能诊断工具，正常安装无需运行 |
| [SHA256SUMS](SHA256SUMS) | 校验上述八个文件 |

源码与外部资源说明见[第三方声明](../THIRD_PARTY_NOTICES.md)。
