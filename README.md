<div align="center">

# ROCK 3C · LVGL HMI

**在浏览器里设计界面，用一块触摸屏控制全屋设备。**

<kbd>ROCK 3C</kbd>　<kbd>Linux ARM64</kbd>　<kbd>Go</kbd>　<kbd>LVGL 9.6</kbd>　<kbd>Home Assistant</kbd>

[项目介绍](#项目介绍)　·　[使用限制](#使用限制与硬件要求)　·　[项目功能](#项目功能)　·　[项目架构](#项目架构)　·　[实现方式](#实现方式)　·　[构建与移植](#构建与移植)

</div>

## 项目介绍

ROCK 3C LVGL HMI 是一套面向智能家居的嵌入式触控面板系统。它把本机传感器、GPIO 和 Home Assistant 中的设备放在同一张可自定义的画布上，让你按房间和使用习惯组织界面。

以卧室为例，首页可以显示温湿度和设备状态，点击房间模型里的灯具就能开关照明，滑动切换到空调页可以调温、选风向或设置定时。在浏览器里调整布局、预览交互，保存后面板就会加载新界面。**日常修改布局无需重新编译应用。**

## 使用限制与硬件要求

> [!IMPORTANT]
> **预编译部署包按 ROCK 3C 和指定触摸屏适配。** 即使同为 RK3566 或 ARM64，其他板卡也请先看[移植指南](doc/porting/README.md)，不要直接运行本项目的内核安装、设备树修改或桌面清理脚本。

### 直接使用部署包的条件

| 项目 | 已验证的配置与限制 |
| --- | --- |
| **主板与系统** | Radxa ROCK 3C（RK3566），Radxa OS（Debian 12 ARM64），使用 extlinux 引导和 systemd。应用包还依赖 udev、NetworkManager 等系统组件。 |
| **内核** | 配套 DSI 内核包要求原厂 `linux-image-6.1.84-10-rk2410-nocsf`，包版本为 `6.1.84-10`。更换内核后还需核对显示和 GPIO 偏置模块。 |
| **显示与触摸** | 微雪 **10.1-DSI-TOUCH-A**，GT9271 触摸控制器，屏幕独立供电。物理分辨率为 800 × 1280，面板横向画布为 1280 × 800。更换屏幕或改用 HDMI 时，需同步适配启动画面、触摸坐标和背光。 |
| **图形环境** | 面板通过 DRM/KMS 直接输出，需要可用的 GBM、EGL 和 OpenGL ES 驱动。运行时需独占目标显示设备，桌面或其他显示服务不能同时占用。 |

应用 `.deb`、DSI 内核和显示触摸服务分开提供。首次安装请按[部署说明](release/README.md)依次配置，安装应用包本身不会启用屏幕和触摸驱动。

### 按需接入的外设与服务

| 功能 | 使用条件 |
| --- | --- |
| **环境感知** | 本机支持 BH1750 光照、SHT2x / SHT30 温湿度和 LD2410B 人体雷达。使用前需启用对应的 I²C 或串口，也可改用 Home Assistant 实体提供数据。 |
| **GPIO 与音频** | GPIO 只能申请未被其他驱动占用的引脚。提示音需要可用的 ALSA 播放设备，可选用 MAX98357A 功放。 |
| **本地控制助手** | 启用 NPU 语义匹配需要适配的设备树、RKNPU 驱动和 RKNN 运行库。基本面板功能无需 NPU。 |
| **智能家居联动** | 本机显示、传感器和 GPIO 可独立运行。读取或控制 Home Assistant 设备需要网络连接和有效授权。 |

### 40PIN IO分配规则
预编译打包版本的设备树只适配以下IO分配规则
![rock3c-40pin](doc/images/readme/rock3c-40pin.png)


## 项目功能

### Web 管理后台

![Web 管理后台概览，展示设备信息、Home Assistant 连接状态和 LVGL 面板管理入口](doc/images/readme/overview.png)

<details>
<summary>查看 GPIO 输入输出与显示设置</summary>

| GPIO 输入输出 | 主题与背光控制 |
| :---: | :---: |
| ![继电器反馈输入和脉冲输出配置](doc/images/readme/gpio.png) | ![自动主题、亮度映射与亮屏条件](doc/images/readme/display.png) |

</details>

| 菜单 | 可以做什么 |
| --- | --- |
| **概览** | 查看系统资源、面板版本、运行布局和运行时长，重启面板。 |
| **外设检测** | 检查显示、触摸、声卡和 NPU，扫描 I²C 设备、查看串口活动。 |
| **输入输出** | 配置 GPIO 上下拉、反转和上电恢复，设置持续输出或脉冲序列、反馈与重试。 |
| **显示设置** | 切换明暗主题，设置自动亮度、息屏时间和触摸或雷达唤醒。 |
| **音频设置** | 选择声卡、调节音量、设置触屏提示音并试听。 |
| **控制助手** | 用中文查询或控制设备，配置授权名单和别名，模拟测试指令，可选 NPU 辅助匹配。 |
| **传感器** | 配置光照、温湿度和人体雷达的数据源与过滤规则，选择离线日历或自定义 API。 |
| **API 管理** | 连接 Home Assistant，查看本机实体状态与属性，选择通过 ESPHome 原生 API 发布的实体。 |
| **系统管理** | 修改设备名和密码，管理性能策略、临时控制台与系统重启，采集并导出 LVGL 渲染数据。 |

### 可视化布局编辑器

![布局编辑器，左侧是容器树，中间是设备控制画布，右侧是所选控件的属性面板](doc/images/readme/editor-main.png)

<details>
<summary>查看全局 CSS 与自动化配置</summary>

| 明暗主题配色 | 自动同步面板主题 |
| :---: | :---: |
| ![用全局 CSS 变量定义不同主题的配色](doc/images/readme/editor-css.png) | ![用 YAML 配置主题变化时执行的动作](doc/images/readme/editor-automation.png) |

</details>

| 功能 | 可以做什么 |
| --- | --- |
| **容器树与弹窗层** | 搜索控件、拖拽排序、折叠或临时隐藏分支，跨层复制整组控件。 |
| **画布与布局** | 缩放画布、拖动定位，借助辅助线排列 Flex 和 Grid 槽位，设置跨行跨列。 |
| **属性与 YAML** | 在表单和 YAML 间同步配置，支持自动缩进、折叠、语法检查和撤销重做。 |
| **资源与主题** | 统一管理字体、图片、动图和三维模型，用全局 CSS 变量切换主题、定义状态样式。 |
| **动态绑定** | 读取本机和 Home Assistant 实体的状态与属性，用 JavaScript 模板和公共计算变量组合数据。 |
| **动画与显隐** | 按条件显示控件，设置页面进出、颜色渐变、位移、尺寸过渡和循环动画。 |
| **自动化与手势** | 用实体变化、定时、点击、长按或滑动触发动作，按条件依次执行延时、设备控制和页面切换。 |
| **全局配置** | 统一设置软键盘和 Toast 消息提示的样式与行为。 |
| **预览与应用** | 切换主题、模拟交互，可单独放行控件操作真实设备。支持查看场景容量、导入导出 JSON 配置和保存上屏。 |

### 板端控件与交互

| 用途 | 控件与典型用法 |
| --- | --- |
| **页面组织** | 用空白容器分区，在弹窗容器里放置调光、定时等二级操作。 |
| **信息展示** | 用文本轮播消息，图像展示设备动效，折线绘制分隔线，折线图展示用电趋势。 |
| **设备控制** | 用按钮、开关和按钮矩阵控制设备，动态按钮矩阵可按实体数据生成列表。 |
| **调节与输入** | 滑动进度条支持水平、垂直和圆环模式，配合滚动选项、下拉选项、输入框和加密数字密码键盘完成设置。 |
| **三维场景** | 拖动三维模型调整视角，点击设备热点执行动作，让房间光照和空调出风跟随实体状态。 |

## 项目架构

浏览器负责管理设备、编辑和预览布局。保存后，ROCK 3C 上的 **Go 网关**负责场景编译、数据求值和动作调度，独立的 **LVGL 进程**负责触摸、动画与绘制。关闭浏览器后，面板仍可独立运行。

```mermaid
flowchart TB
    web["浏览器 · 管理后台与布局编辑器"]
    ha["Home Assistant"]
    io["本机外设 · 传感器、GPIO、背光"]

    subgraph gateway["Go 网关"]
        scene["场景编译 · 统一 CSS 转译与布局"]
        entities["统一实体管理"]
        binding["统一动态绑定 · 模板与显隐条件"]
        action["统一 Action 调度"]
    end

    subgraph panel["LVGL 面板"]
        view["原生控件 · 统一显隐驱动与动画"]
        touch["统一触摸与手势识别"]
    end

    web <-->|编辑与预览| scene
    ha <--> entities
    io <--> entities
    scene -->|绑定规则| binding
    entities -->|状态变化| binding
    action -->|设备控制| entities
    scene -->|布局与样式| view
    binding -->|增量更新| view
    touch -->|交互事件| action
    view -->|GPU 绘制| screen["触摸显示屏"]
    screen -->|触摸输入| touch
```

### 四大统一模块

[控件注册表](backend/editor/registry.go)描述每种控件有哪些属性、部件和交互入口。按钮、滑动条、图表等控件共用以下四个模块。

| 模块 | 负责什么 |
| --- | --- |
| **[统一动态绑定](backend/binding/)** | 追踪模板依赖的实体、属性、CSS 变量和公共计算变量。数据变化时只重新计算受影响的绑定，把结果发送给对应控件或部件。 |
| **[统一显隐驱动](linux/lvgl-hmi/visibility.c)** | 网关计算显隐条件，LVGL 结合父子层级和页面分组，统一安排多个控件的进场、退场与切换方向。 |
| **[统一 Action 调度](backend/action_scheduler.go)** | 控件交互、手势和自动化共用同一个调度器。最多并发执行 4 条动作链，链内按顺序执行，任一步失败即停止该链。 |
| **[统一 CSS 转译](backend/csslv/)** | 将支持的 CSS 声明转换为 LVGL 样式，优先使用原生能力。颜色、渐变等动态样式也通过统一绑定更新。 |

[布局模块](backend/editor/layout/)统一处理绝对定位、Flex 和 Grid，容器与按钮内部图文共用布局规则。[资源模块](backend/editor/resources.md)通过全局 ID 管理字体、图片和三维模型。[触摸模块](linux/lvgl-hmi/touch_manager.inc)协调控件操作、区域滚动与全局手势，确定一次触摸由谁处理。

### 设备与实体接入

本机 GPIO、传感器和背光以 `panel.*` 实体接入，与 Home Assistant 实体共用数据绑定和动作接口。例如，同一个按钮可以读取本机 GPIO 反馈来显示状态，点击时再调用 Home Assistant 服务控制设备。

面板与 Home Assistant 之间有两条可独立启用的连接。通过 **WebSocket**，面板可以订阅家中设备的状态并调用服务。通过 **ESPHome 原生 API**，Home Assistant 可以读取面板上的传感器，或反过来调节屏幕背光。

## 实现方式

### 从画布到屏幕

编辑器使用 HTML 和 CSS 预览布局。保存时，网关把控件树、支持的 CSS 样式和数据绑定编译为场景描述。板端根据场景创建 LVGL 原生控件，通过 NanoVG 和 OpenGL ES 绘制，经 DRM/KMS 直接输出到屏幕，无需在面板上运行浏览器或桌面环境。

### 从一次点击到状态更新

以接入 Home Assistant 的床头灯为例，按钮和三维房间里的灯具可以绑定同一个实体。

1. **触摸**　点击按钮或模型热点，面板将交互事件交给网关。
2. **执行**　网关按配置检查条件，调用 Home Assistant 的灯光服务。
3. **反馈**　灯光状态回传后，绑定模块更新按钮图标和房间光照。通过其他方式开灯时，面板也会跟随更新。

控件可以直接读取实体状态，也可以通过 JavaScript 模板组合多个数据源。网关在图形进程外完成求值，把变化的属性发送到对应控件。板端负责动画、触摸和绘制，状态变化时无需重新加载整页。

### 如何排查画面卡顿

后台支持限时采集板端的实际翻页和渲染数据。可以在屏幕上查看简要帧率，在 Web 端对照帧耗时曲线和漏刷记录，定位切页、滚动或拖动模型时的卡顿。

## 构建与移植

| 我想…… | 从这里开始 |
| --- | --- |
| 从空白 SD 卡开始配置 ROCK 3C | [初始化与部署实测指南](doc/deployment/README.md) |
| 在 ROCK 3C 上全新安装或升级 | [部署包与安装说明](release/README.md) |
| 在开发机运行网关、构建 ARM64 应用包 | [源码构建指南](doc/build/README.md) |
| 更换板卡、适配 DSI 一体屏或 HDMI 独立触摸 | [新板移植指南](doc/porting/README.md) |
| 准备打包所需的推理模型 | [生成 RKNN 模型](doc/build/models.md) |
| 了解源码如何组织 | [管理后台与编辑器](backend/web/) · [控件定义](backend/editor/) · [场景编译](backend/scene/) · [板端渲染](linux/lvgl-hmi/) |

## 项目文档
1. 从0开始部署：https://rock3c-lvgl-hmi-project.netlify.app/deployment/
2. 后端使用说明：https://rock3c-lvgl-hmi-project.netlify.app/%E5%90%8E%E5%8F%B0/%E6%A6%82%E8%A7%88.html
3. 布局编辑器: https://rock3c-lvgl-hmi-project.netlify.app/%E7%BC%96%E8%BE%91%E5%99%A8/%E5%BF%AB%E9%80%9F%E4%B8%8A%E6%89%8B.html
4. 在线布局编辑器使用或自行部署：https://rock3c-lvgl-hmi-project.netlify.app/%E7%BC%96%E8%BE%91%E5%99%A8/%E7%A6%BB%E7%BA%BF%E7%BC%96%E8%BE%91%E5%99%A8.html
5. 移植到其他linux板端的指南：https://rock3c-lvgl-hmi-project.netlify.app/porting/

* 完整项目文档：https://rock3c-lvgl-hmi-project.netlify.app/

## 相关配套硬件开源地址
1. Rock3C IO转接板：https://oshwhub.com/my-two-separate/project_xvalhnbs
2. 86底盒继电器&电源：https://oshwhub.com/my-two-separate/project_erpvobhk

## 更多信息和讨论
https://bbs.hassbian.com/thread-33812-1-1.html
---

项目代码采用 [PolyForm Noncommercial License 1.0.0](LICENSE)。第三方代码、模型及资源的许可与来源见 [第三方声明](THIRD_PARTY_NOTICES.md)。
