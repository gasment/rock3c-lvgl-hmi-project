# ROCK 3C 初始化与部署

本指南记录了从空白 SD 卡到 LVGL 面板首次运行的实测流程，适用于 ROCK 3C、微雪 10.1-DSI-TOUCH-A 和下文指定的 Radxa OS 镜像。其他启动方式请参阅 [Radxa 官方文档](https://docs.radxa.com/rock3/rock3c)。

> [!IMPORTANT]
> 这是全新安装流程。烧录会清空 SD 卡，后续步骤涉及删除用户文件和卸载桌面。请先备份数据，并保留可用的串口控制台。已有面板只需升级应用时，请直接阅读[升级说明](../../release/README.md#已有设备升级)。

**操作顺序**　[烧录与串口](#烧录与串口) → [系统初始化](#系统初始化) → [SSH 与组装](#ssh-与组装) → [显示与外设](#显示与外设) → [服务与优化](#服务与优化) → [重启验收](#重启验收)

## 烧录与串口

准备 SD 卡、读卡器、USB 转串口工具和一台电脑。以下以 Windows 上的 MobaXterm 为例。

1. **下载系统镜像。** 打开[资源下载汇总 | Radxa Docs](https://docs.radxa.com/rock3/rock3c/download)，选择采用 6.1 内核的 [rock-3c_bookworm_kde_b1](https://github.com/radxa-build/rock-3c/releases/download/rsdk-b1/rock-3c_bookworm_kde_b1.output_512.img.xz)。解压出 IMG 文件，确认文件名包含 `rock-3c_bookworm_kde_b1.output_512`。
   配套 DSI 内核包依赖指定版本的原厂内核。若官方下载内容变更或链接失效，可使用同版本的离线镜像。安装前按[部署说明](../../release/README.md)核对内核及软件包版本。

2. **烧录 SD 卡。** 使用 [balenaEtcher](https://github.com/balena-io/etcher/releases/download/v1.18.11/balenaEtcher-Setup-1.18.11.exe) 将 IMG 写入 SD 卡。确认写入完成后，将卡插入已断电的 ROCK 3C。

3. **连接调试串口。** 将 USB 转串口工具（如 CH343）接到 ROCK 3C 的 UART 引脚。只接 GND、TX、RX，**不要连接 VCC**。线色以图中线材为例，接线时以引脚标识为准。

   ![ROCK 3C 调试串口接线，红色供电线悬空](assets/image-20261212120227-1xuzuw8.png)

   | ROCK 3C 引脚 | 串口工具引脚 | 图中线色 |
   | --- | --- | --- |
   | GND（Pin 6） | GND | 黑色 |
   | TX（Pin 8） | RXD | 白色 |
   | RX（Pin 10） | TXD | 绿色 |

4. **设置串口会话。** 在 MobaXterm 中新建 Serial 会话，选择 USB 转串口工具对应的 COM 口，波特率设为 **1500000**。图中的 COM7 仅为示例。

   ![MobaXterm 串口与波特率设置](assets/image-20261212120747-mlmynt7.png)

5. **查看启动信息。** 先通过 USB 给 ROCK 3C 供电，等待数秒，再将串口工具的 USB 端接入电脑。打开 Serial 会话，确认终端开始输出启动信息。

   如果换行显示异常，打开会话的 **Terminal settings → Expert settings → Terminal features**，分别尝试 CR 和 LF 补齐选项，每次修改后重新打开串口会话。

   ![MobaXterm 终端的 CR 和 LF 换行选项](assets/image-20261212121120-gjh6dox.png)

## 系统初始化

6. **首次登录。** 等待串口显示 `rock-3c login:`，使用该镜像的默认用户名 `radxa` 和密码 `radxa` 登录。

7. **修改登录密码。** 在串口终端执行以下命令。

   ```bash
   sudo passwd radxa
   ```

   按提示设置新密码，执行 `exit` 退出，再用新密码登录，确认修改成功。

8. **清理多余账户。** 实测镜像还包含非 root 用户 `rock`。以下命令会删除该账户及其拥有的文件。仅在确认没有需要保留的数据时执行。

   ```bash
   sudo deluser --remove-all-files rock
   ```

9. **连接 Wi-Fi。** 先扫描附近的无线网络。

   ```bash
   nmcli device wifi
   ```

   将下方的 `<ssid>` 和 `<passwd>` 分别替换为网络名称和密码，替换时连同尖括号一起去掉。

   ```bash
   sudo nmcli device wifi connect <ssid> password <passwd> 
   ```

   看到 `device 'wlan0' successfully activated` 后，执行 `ip a` 查看并记下板端 IP 地址，后续用于 SSH 登录。

10. **设置时区与时间同步。**

    - 设置上海时区。

      ```bash
      sudo timedatectl set-timezone Asia/Shanghai
      ```

    - 可选配置 NTP 服务器。请将示例地址换成实际服务器地址。逐行输入时跳过说明性注释，结束标记 EOF 单独占一行。

      ```bash
      sudo mkdir -p /etc/systemd/timesyncd.conf.d
      sudo tee /etc/systemd/timesyncd.conf.d/99-custom-ntp.conf > /dev/null <<'EOF'
      ###以下逐行复制输入，注意修改IP地址（不要复制#注释）
      [Time]
      NTP=
      NTP=192.168.1.1   #换成你自己的ntp服务器，或者使用公共ntp服务器
      FallbackNTP=
      EOF

      sudo systemctl restart systemd-timesyncd
      timedatectl timesync-status  #检查是否生效
      ```

## SSH 与组装

11. **可选更新 OpenSSH。** 以下是实测时使用的 OpenSSH 10.6p2 源码安装步骤。若沿用系统自带的 SSH 服务，可直接进入第 12 步。

    请在**串口控制台**操作。安装会写入系统目录并重启 SSH 服务，在验证新连接前请保持串口可用。

    ```bash
    sudo apt update
    sudo apt install -y build-essential libssl-dev zlib1g-dev libpam0g-dev libselinux1-dev libkrb5-dev
      
    cd /tmp
    curl -fLO https://cdn.openbsd.org/pub/OpenBSD/OpenSSH/portable/openssh-10.6p2.tar.gz
    tar -xzf openssh-10.6p2.tar.gz
    cd openssh-10.6p2

    ###一下逐行复制
    ./configure \
      --prefix=/usr \
      --sysconfdir=/etc/ssh \
      --with-pam \
      --with-selinux \
      --with-ssl-engine \
      --with-privsep-path=/run/sshd

    make -j"$(nproc)"
    sudo make install
    sudo systemctl daemon-reload
    sudo systemctl restart ssh
    sudo systemctl status ssh
    /usr/sbin/sshd -V
    /usr/bin/ssh -V
    ```

12. **验证 SSH 登录。** 在电脑上使用板端 IP 地址和新密码登录。确认连接正常后，将 ROCK 3C 关机并断电，再开始组装。

13. **完成组装。** 检查屏幕排线、触摸连接和独立供电，重新上电。等待系统启动后，再通过 SSH 登录。

## 显示与外设

从 [release 目录](../../release/)获取文件。以下步骤中的上传目录均为板端的 `/home/radxa/`。执行脚本前请确认来源可信，并核对[校验清单](../../release/SHA256SUMS)。

> [!NOTE]
> 第 14 步保留了实测时的 HMI 包名 `0.3.0-1`。使用当前发布包时，请按实际下载的文件名执行，版本可在[安装说明](../../release/README.md)中核对。下文部分命令会授予所有用户脚本写权限，请只在可信的初始化环境中使用。

14. **安装 DSI 显示驱动和 LVGL 面板。** 先上传以下三个文件。

    - `rock3c-dsi-kernel_6.1.84-10+qthmi1_arm64.deb`
    - `rock3c-lvgl-hmi_0.x.x-xxx_arm64.deb`
    - `rock3c-display-system-arm64.tar.gz`

    依次执行以下命令。安装完成后先不要重启。

      ```bash
      cd /home/radxa/
      sudo apt update
      sudo apt install ./rock3c-dsi-kernel_6.1.84-10+qthmi1_arm64.deb
      sudo apt install ./rock3c-lvgl-hmi_0.3.0-1_arm64.deb
      tar -xf rock3c-display-system-arm64.tar.gz && cd rock3c-display-system
      sudo ./install.sh dsi
      #先不要重启
      ```

15. **卸载桌面及其依赖。** 清理过程可能需要几分钟，请等待脚本结束。为避免误删 GPU 依赖，请勿在此后直接运行 `apt autoremove`。

    ```bash
    cd /home/radxa/rock3c-display-system/
    sudo chmod 777 remove-desktop.sh
    sudo ./remove-desktop.sh --apply
    ```

16. **启用 I²C4 和 UART4。** 上传 `rock3c-enable-i2c4-uart4.sh`，确认检查通过后再应用。

    ```bash
    cd /home/radxa/
    sudo chmod 777 rock3c-enable-i2c4-uart4.sh
    sudo ./rock3c-enable-i2c4-uart4.sh check
    sudo ./rock3c-enable-i2c4-uart4.sh apply
    ```

17. **启用 I²S3 音频。** 上传 `rock3c-enable-max98357a.sh`，确认检查通过后再应用。

    ```bash
    cd /home/radxa/
    sudo chmod 777 rock3c-enable-max98357a.sh
    sudo ./rock3c-enable-max98357a.sh check
    sudo ./rock3c-enable-max98357a.sh apply
    ```

18. **启用 NPU。** 上传 `rock3c-enable-npu.sh`，确认检查通过后再应用。

    ```bash
    cd /home/radxa/
    sudo chmod 777 rock3c-enable-npu.sh
    sudo ./rock3c-enable-npu.sh check
    sudo ./rock3c-enable-npu.sh apply
    ```

## 服务与优化

19. **初始化 HMI 服务。** 按提示设置管理后台密码。示例使用 admin 作为管理员用户名，可在首次初始化时自定义。

    ```bash
    sudo -u rock3c-lvgl-hmi /opt/rock3c-lvgl-hmi/bin/hmi-gateway init -data /var/lib/rock3c-lvgl-hmi -user admin
    sudo systemctl enable --now rock3c-lvgl-hmi.service rock3c-lvgl-hmi-uart.timer
    ```

20. **按需优化。** 以下各项可独立选择。含有恢复或回退命令的代码块请分段使用，避免刚启用就撤销。

    - **临时禁用交换空间。** 这项设置在重启后失效。如需在验收时禁用交换空间，可在第 21 步重启后执行。

      上传 `board-swap.sh`，然后执行以下命令。

      ```bash
      cd /home/radxa/
      sudo chmod 777 board-swap.sh
      sudo ./board-swap.sh disable  #enable为恢复启用
      ```

    - **按需停用固件更新服务。** 停用后会影响自动检查固件更新。停用与恢复命令分别列在同一个代码块中，请按需选择。

      ```bash
      #停用
      sudo systemctl stop fwupd.service
      sudo systemctl disable --now fwupd-refresh.timer
      sudo systemctl mask fwupd.service fwupd-refresh.service
      #恢复
      sudo systemctl unmask fwupd.service fwupd-refresh.service
      sudo systemctl enable --now fwupd-refresh.timer
      sudo systemctl start fwupd.service
      ```

    - **减少 SD 卡日志写入。** 示例将运行日志保存在内存中，上限为 16 MiB。重启后无法通过这份内存日志回查上次启动。末尾的回退命令仅在需要撤销时执行。

      ```bash
      sudo install -d /etc/systemd/journald.conf.d
      sudo tee /etc/systemd/journald.conf.d/90-hmi-journal.conf >/dev/null <<'EOF'
      [Journal]
      Storage=volatile
      RuntimeMaxUse=16M
      RuntimeKeepFree=8M
      RateLimitIntervalSec=30s
      RateLimitBurst=1000
      ForwardToSyslog=no
      EOF

      sudo systemctl restart systemd-journald
      #验证：
      sudo systemctl show systemd-journald -p ActiveState -p MemoryCurrent
      sudo journalctl --disk-usage
      sudo ls -ld /run/log/journal /var/log/journal
      sudo cat /etc/systemd/journald.conf.d/90-hmi-journal.conf

      #回退
      sudo rm /etc/systemd/journald.conf.d/90-hmi-journal.conf
      sudo systemctl restart systemd-journald
      ```

    - **开机两分钟后关闭蓝灯。** 前两分钟保留内核心跳，随后自动熄灭蓝灯。

      上传 `rock3c-blue-led.sh`，安装后从下次开机开始生效。

      ```bash
      cd /home/radxa/
      sudo chmod 777 rock3c-blue-led.sh
      sudo ./rock3c-blue-led.sh --install
      ```

      如需取消开机定时关灯，执行以下命令卸载脚本。

      ```bash
      sudo /usr/local/sbin/rock3c-blue-led --uninstall
      ```

## 重启验收

21. **重启 ROCK 3C 并逐项检查。**

    - 确认屏幕正常显示，触摸位置与画面一致，背光可以调节。
    - 在电脑浏览器中访问板端 IP 地址的 8765 端口，用第 19 步设置的账号登录，在「概览」中确认 LVGL 面板正在运行。
    - 按实际启用的外设检查 I²C、串口、音频和 NPU。如已安装蓝灯脚本，确认开机约两分钟后蓝灯熄灭。
