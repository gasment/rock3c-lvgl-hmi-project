# ROCK 3C 显示和触摸系统模块

部署包适用于使用 extlinux 的 Radxa OS ARM64 ROCK 3C。包内提供原厂
`6.1.84-10-rk2410-nocsf` 的预编译模块和静态 ARM64 触摸程序。其他
内核需要对应的 Radxa 内核头文件、`make` 和 `gcc`，安装程序会重新构建模块。
硬件包括 ROCK 3C 和微雪 10.1-DSI-TOUCH-A。先断电接好经过验证的 DSI 排线和屏幕供电。

## 部署

先安装正式 rock3c-dsi-kernel deb，再解压并进入 `rock3c-display-system` 目录，执行以下命令。

```sh
sudo ./install.sh dsi
sudo reboot
```

`install.sh hdmi` 也可用于首次部署。安装程序备份当前 extlinux 配置，
保留原厂启动项，生成独立的 DSI 和 HDMI 启动项。DSI 使用实测通过的
Burst 双 lane RGB888 原生时序 `800×1280`，通过 DRM 发布 Right Side Up，供 GDM 登录界面读取，
并为原厂 Xorg 设置 XRandR right 的 `1280×800` 横屏设置。HDMI 使用原厂设备树。
两种模式保留现有输入设备，DSI 模式额外由 systemd 启动 GT9271 触摸程序。
已有 bring-up 测试配置时，安装程序从 `extlinux.conf.pre-waveshare` 读取原厂启动项。

```sh
rock3c-displayctl status
sudo rock3c-displayctl output hdmi
sudo reboot
```

切回正式 DSI 使用 `sudo rock3c-displayctl output dsi` 后重启。回退到同一块 DSI 屏的原厂内核，用 `sudo rock3c-displayctl output dsi-stock` 后重启。
恢复部署前的启动配置并卸载服务：

```sh
sudo rock3c-displayctl uninstall
sudo reboot
```

## Qt HMI 接口

DSI 模式可在 HMI 的外设设置中选 `/sys/class/backlight/rock3c-waveshare`。
运行 HMI 后端的 Linux 用户应在 `video` 组。包内 udev 规则为该组授予背光写权限。

| 对象 | 接口 |
| --- | --- |
| 亮度 | `brightness` 和 `actual_brightness`，范围 0–255；HMI 实体 `panel.screen_brightness` 使用 0–100%。 |
| 渐变 | `fade_ms`，0–60000 毫秒，默认 300；HMI `number.set_value` 可在 `data` 中传 `fade_ms`。 |
| 开关 | `bl_power`，0 为开、4 为关；`resume_brightness` 提供上次非零亮度。 |
| 面板状态 | `panel_state`，`on`、`blank`、`sleep` 或 `off`。 |
| 输入 | 标准 evdev/libinput 触摸设备 `Waveshare GT9271 (ROCK 3C)`，最多 10 点。 |
| 系统状态 | `rock3c-displayctl status` 返回 JSON，含实际输出、下次启动项、亮度、渐变、面板和触摸状态。 |

正式 DSI 内核下，亮度归零或关屏先让背光渐暗，再在视频模式发送 Display Off。恢复时发送 Display On，随后渐亮。DSI 持续扫描。原厂内核配合 Weston 时继续使用 DRM DPMS，关屏停流，恢复时重新初始化面板和链路。`scanout_active` 可查询扫描状态，`live_dcs_enabled` 可查询快速开关屏是否启用。

```sh
sudo rock3c-displayctl fade 800
sudo rock3c-displayctl brightness 35
sudo rock3c-displayctl power off
sudo rock3c-displayctl power on
```

触摸服务默认输出 GT9271 的原生坐标，由 Xorg 的 libinput 校准矩阵统一旋转。该规则只匹配这块触摸屏。升级会将旧包的默认触摸方向迁移为原生坐标，并保留手工配置。若需要从手工配置迁移，把 /etc/default/rock3c-touch 的 TOUCH_ROTATION 设为 0，再运行安装脚本并重启。

Wayland 合成器可使用同一原生触摸设备。包内提供 Weston DSI 横屏配置示例 /usr/local/lib/rock3c-display/weston.ini，由 Weston 统一映射显示和触摸。

## 首次启动检查

确认 DSI 模式下有 `card*-DSI-1` 且无 HDMI 连接器，原厂桌面方向正确。
确认触摸、键盘、鼠标均可用。执行亮度 0、50 和电源开关，
用 `status` 检查快速模式下 `live_dcs:true`，关显和开显时 `scanout:true`。切换 HDMI 并重启后确认
系统只枚举 HDMI 输出且键盘、鼠标继续工作。
如果任一步失败，可以从 U-Boot 选择原有启动项，再进行回退。

## 从桌面切换到 DSI 文本控制台

在原厂系统通过 SSH 执行 bash remove-desktop.sh --plan 查看 APT 计划，安装包已经提供该脚本。HDMI 和 DSI 配置均可执行。确认后，用
sudo bash remove-desktop.sh --apply 清理 KDE Plasma、GDM、SDDM 和
仅供这套桌面使用的依赖。脚本保留 Radxa 硬件元包及其 Xorg 核心依赖，
保留 Qt、DRM、Mesa、Wayland、输入及媒体运行库。用户目录不修改。

应用后默认进 multi-user.target，并启用 tty1。DSI 部署、启动成功后，本地控制台才会出现在 DSI 屏上。
串口控制台和 extlinux 的 DSI/HDMI 启动项沿用原配置。脚本不会重启。
保留 tty1 作为现场维护入口。之后可让运行 Weston 和 Qt Quick 的服务使用独立 VT
并通过 logind 或 seatd 获取 DRM/KMS 和输入设备，退出后切回 tty1。
