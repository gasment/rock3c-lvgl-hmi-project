# 全局资源 R0～R7

在布局编辑器打开「全局 CSS」左侧的「资源管理」。文件先放在板端 `/home/rock3c-lvgl-hmi-assets/` 下，保持服务用户可读。填写 ID 和相对路径，点「添加」「校验并刷新」「应用到草稿」，最后保存布局。也可在容器属性点击「新增资源并引用」，应用时自动引用最后添加的资源。使用已有高级样式时，先检查属性旁的覆盖提示。

资源定义保存在 v4 布局的 `resources` 字段中，字段值是 YAML 文本。ID 在整个布局内唯一，区分大小写，只允许 1～96 位英文字母、数字、下划线和短横线。保留值 `none` 用于移除背景。字体、图片和三维模型共用 ID 空间。

[三维模型](model_3d/README.md)使用离线转换的 `.hmi3d`，例如 `bedroom_3d: {path: model/Bedroom.live.hmi3d}`。登记后在「三维模型」属性栏选择资源。预览和板端读取同一份校验过的模型，保存的布局只引用资源 ID。

~~~yaml
resources:
  ui:
    path: font/DIN.otf
    fallback: [zh]
  zh:
    path: font/NotoSansCJK.ttc
    face_index: 2
  day:
    path: image/day.webp
  night:
    path: image/night.svg
~~~

`face_index` 从 0 开始。常用 TTF、OTF、TTC、OTC、WOFF 和 WOFF2 由板端 FreeType 提取单一可缩放字面。回退列表最多四个独立字体，禁止重复、嵌套和自引用。静态图片支持 JPEG、PNG、SVG、WebP。请给 SVG 指定明确的尺寸或 viewBox。SVG 导入时保留矢量源，固有宽高用于适应内容和计算比例。普通图像、背景和按钮矩阵键内图标按实际尺寸和 fit、position_image 确定矢量变换后再栅格化。GIF、动态 WebP、WebP 精灵图和带 animateTransform 的 SVG 使用下文的播放配置。

例如板端文件 `/home/rock3c-lvgl-hmi-assets/icon/setting_item/network.svg` 应填写 `icon/setting_item/network.svg`。只有资源根目录内确实存在 `assets` 子目录时才写这一层。

## 引用

容器 YAML 可配置如下。基础字段与样式冲突时，`styles.container` 优先于 `style`，两者都优先于基础字段。

~~~yaml
width: 480
height: 240
font: ui
font_size: 24
src: day
fit: cover
position_image: center
~~~

背景支持 contain（默认）、cover、fill、none、scale-down。位置支持水平和垂直关键字及 0～100 的整数百分比。默认居中且不重复。空白容器本身没有文字，字体用于继承，资源列表提供字体样例。[文本控件](label/README.md)可直接通过 font 引用全局字体 ID。

也可在全局 CSS 配置以下样式，容器填 `class: card`。引用只接受注册 ID。可通过既有 set-css-variable 动作把变量值切换到另一个 ID。

~~~css
:root { --wall: resource(day); --face: ui; }
.card {
  background-image: var(--wall);
  background-size: cover;
  background-position: 50% 50%;
  font-family: var(--face);
  font-size: 24px;
}
~~~

按实体动态选图时，可将 `src` 换为以下配置。字体的 `font` 同样可以返回资源 ID。支持主部件默认态，不允许给固定缓存视图添加依赖运行期异步加载的资源。

~~~yaml
entity: panel.theme_current
src: |
  [[[ return entity.state === "dark" ? "night" : "day"; ]]]
~~~

静态引用的未知 ID、类型不符和路径越界会阻止保存。模板运行时返回无效 ID 时保留此前内容。更新源文件后重新校验并保存，布局才切换到新版本。保存时同时提交资源清单，复制布局到另一块板时还需复制原始素材到对应位置。

## 分页编辑

资源管理和全局 CSS 分别保存标签名、内容和顺序。可新增、重命名或确认删除，至少保留一页。旧布局自动显示为单页。每个资源页各自填写完整的 `resources` 映射，跨页 ID 不可重复。CSS 按页拼接，后页遵循普通层叠规则。容器 YAML、资源 YAML 与 CSS 共用编辑器，支持回车自动缩进、Tab 和 Shift+Tab 调整缩进、缩进线和基础语法提示。实际可用属性以保存时转译结果为准。

## 动图

[图像控件](image/README.md)和容器背景使用同一个播放器。animation.autoplay 设置自动启动，animation.enabled 控制播放使能，默认均为 true。已有的 animation.playing 可以继续使用，与 autoplay 二选一。

以下资源页引用板上的现有图标。普通 GIF 和动态 WebP 按源帧时长播放。文件名符合 `_sprite_fw50_fh50_fc60_fps30.webp` 这类后缀时自动识别精灵图。其他文件可显式填写参数，帧从左至右，逐行排列。

~~~yaml
resources:
  fan:
    path: icon/status_item/fan_animate_50x50.svg
  fanGif:
    path: icon/status_item/fan.gif
  sheet:
    path: icon/status_item/fan_animate_50x50_sprite_fw50_fh50_fc60_fps30.webp
    type: sprite
    frame_width: 50
    frame_height: 50
    frame_count: 60
    fps: 30
~~~

容器 YAML 示例如下。把 `fan_box` 换成实际控件 ID。同一素材在不同控件中独立计时。

~~~yaml
src: fan
animation:
  playing: true
  speed: 1
  loop: auto
  start_frame: 0
  hidden_behavior: pause
tap_action:
  action: animation
  target: fan_box
  operation: toggle
~~~

- `playing` 和 `speed` 支持静态值、CSS 变量和 JS 模板。速度范围为 0～16 倍，起始帧从 0 开始。
- `loop` 默认 auto，沿用资源循环设置。true 无限循环，false 播放一次，正整数指定总次数。隐藏策略支持 pause 暂停、restart 复位和 continue 按时间推进。
- 动态 SVG 支持多层及嵌套 animateTransform、独立 transform-origin 和 animate 的 opacity 动画。导入时保留矢量图层，按 60 Hz 生成矩阵表。加载时按控件尺寸生成图层纹理，宽高变化后异步替换并保持播放进度。板端用 NanoVG 变换，动画自身的放大仍会对纹理进行采样。源文件上限 2 MiB，最多 32 层，组合时间轴最长 60 秒。仅覆盖部分 SMIL 语法。fill-box 采用 librsvg 测量的图层墨迹边界，变换前超出视口的内容可能被裁切，错开起点或有限与无限重复混用时按整体时间轴循环。
- 每个动图最多 3600 帧。GIF 和普通动态 WebP 在保存时预合成完整帧，精灵图共享图集，SVG 共享图层。大幅面长动画需留意解码后内存，不支持流式播放。

### SVG 透明度动画

将 `<animate>` 直接放在需要淡入淡出的图形或 `<g>` 内。图像控件照常引用资源 ID，启停、倍速和循环沿用 animation 配置。下例每两秒完成一次淡入、保持和淡出。

~~~xml
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 40">
  <g opacity="0">
    <circle cx="20" cy="20" r="16" fill="#247ADE"/>
    <animate attributeName="opacity" values="0;1;1;0"
             begin="0s" dur="2s" fill="freeze" repeatCount="indefinite"
             keyTimes="0; 0.24166; 0.81668; 1"/>
  </g>
</svg>
~~~

- 每个元素可有一个 opacity 动画，可以与 animateTransform 叠加。取值为 0～1 或 0%～100%，支持 values、from/to、begin、dur、repeatCount、fill、keyTimes、calcMode（linear、discrete、spline）和 keySplines。动画运行时替换该元素的初始透明度，有限动画结束后 fill="freeze" 保持末值，默认恢复初值。初值请写在元素的 opacity 属性或内联样式中。
- 仅支持直接作用于父元素的 opacity 动画。暂不支持 href 定位、填充或描边颜色、fill-opacity、stroke-opacity、路径变形等 animate 属性。
- 含透明度动画的资源按帧、按图层各存一个透明度字节，整表补齐到 4 字节。父子动画和控件透明度相乘。多层重叠时按图层分别合成，可能与浏览器先合并整组再应用透明度的结果有差异。资源列表用各层透明度总和最大的帧作缩略图，播放仍遵循 start_frame。

## 动图换图过渡

在图像样式下设置 `transition: background-image 400ms ease-in-out`，随后通过模板或按键状态修改资源 ID。普通图像、独立按钮及两种按钮矩阵共用这一机制。过渡期间新旧资源各自播放，图层和帧数据仍来自共享缓存。资源预算需要容纳新旧两幅图，板端还会临时使用 GPU 合成缓冲。未配置过渡时直接切换。参见[图片与动图切换](dynamic-styles.md#图片与动图切换)。

## 运行与限制

- 网关通过受限目录读取原文件，按内容、格式和字面索引计算 SHA-256。网关处理 GIF 合成和 SVG 时间轴，hmi-resource-import 负责 WebP、静态图层及字体解码。预览只读取规范化后的图片和字面。预览与板端使用同一 SVG 渲染器。场景协议传递 ID、类型、哈希、尺寸和动画元数据，字体另有回退关系。SVG 使用独立的缓存版本，升级后重新编译场景时自动更新。
- 最多 256 个资源，单文件 64 MiB，单图最长边 8192，普通静态位图导入上限 8388608 像素，SVG 生成的整组图层和时间表合计最多 64 MiB，规范化后合计上限 256 MiB。缓存目录位于服务数据目录的 resource-cache 下。导入时每小时最多一次清理未被当前修订引用且超过一天的旧缓存。
- 面板有两个后台图片线程，最多八个在途任务。图片按版本、目标宽高、缩放方式与对齐参数复用。输出缓冲区和在途预留合计 64 MiB，引用中的缓冲区保留，其他按最近使用情况淘汰。显存及 FreeType 内存另计。超预算时保留已显示内容，检查面板日志中的 RESOURCE_BUDGET。
- 字体实例由 LVGL 线程按字体 ID 和字号创建，单场景上限 256 个实例，生命周期跟随场景进程。首次创建和字形生成仍可能占用 UI 时间。
- 编辑器仅在校验时统计当前解析结果，动态表达式的其他分支不在该计数中。浏览器和板端的字形抗锯齿与图像插值可能不同。
