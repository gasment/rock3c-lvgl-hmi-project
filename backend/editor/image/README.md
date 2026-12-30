# 图像控件 image

容器树选择「图像」，在根层点「＋ 新增」，或选中空白容器后点「＋ 子级」。一个控件对应一个原生 lv_image，不加外层空白容器。静态图使用 lv_image_set_src，动图复用统一资源模块的播放器和原有绘制回调。控件之间共享已解码素材，各自维护进度。

## 图像与基础容器属性

在[全局资源管理](../resources.md)注册图像后，从「图像 ID」选择。只接受资源 ID，也可以通过实体、JS 模板或 CSS 变量取得 ID。静态图支持 JPG、PNG、SVG 和 WebP，动图支持 GIF、动态 WebP、WebP 精灵图、SVG animateTransform 及 [SVG 透明度动画](../resources.md#svg-透明度动画)。动静图可在同一控件切换。用 none 清空图像。

控件沿用基础容器的位置、尺寸、置顶、层级、背景色、内边距、边框、圆角、阴影、透明度、显隐动画、点击和长按。可以放入父级 Flex 或 Grid，不承载子控件。适应内容宽度或高度按资源尺寸计算，动图使用单帧尺寸。图像和 CSS background-image 共用一个资源槽，style 和 styles.container 中的同名样式优先。

缩放 fit 支持 contain、cover、fill、none、scale-down，默认 contain。position_image 默认为 center，支持水平、垂直位置和百分比。

## 图像循环动画

在图像属性栏填写「图像循环」，或在 YAML 的 `style.image-animation` 中写预设、CSS 变量、JS 模板。透明度循环与资源自身的动图播放独立。若要同时改变图像背景，另设 `style.animation`。详见[背景和图像循环动画](../dynamic-styles.md#背景和图像循环动画)。

```yaml
entity: vacuum.room
src: vacuum_status_dot
style:
  image-animation: |
    [[[ return entity?.state === "cleaning" ? "pulse 2s ease-in-out infinite" : "none"; ]]]
```

## 静态单色 SVG 着色

在属性栏的「静态 SVG 着色」输入颜色、CSS 变量或 JS 模板。独立图像可以这样写。

```yaml
src: device_wifi_device
style:
  image-color: var(--icon-color)
```

先注册图像 ID，在全局 CSS 或各主题组定义 `--icon-color`。切换颜色时复用同一份图像，只更新绘制颜色。也可直接填 `'#2479DB'`、`'#A0BFF780'` 或 `rgba(36,121,219,0.5)`。

- `none` 恢复资源原色，可以在某个状态中显式取消公共着色。省略属性时按现有样式规则继承公共值，未配置时显示原图。
- 颜色的透明度与原图每个像素的透明度、控件透明度相乘。用 `transparent` 隐去图案，仍保留占位、背景和交互。
- 使用透明底的单色 SVG。该属性会统一着色所有非透明像素，包括实色底和多色图案。系统不自动检测颜色数量。
- 动画 SVG 即使暂停也保留自身颜色，PNG、JPG、WebP 和 GIF 等资源同样保持原色。动态切回静态 SVG 时，自动使用当前颜色。

独立按钮使用 `styles.image.<状态>`，固定和动态按钮矩阵使用 `styles.items.image.<状态>`。单键覆盖写在对应键的 `styles.image.<状态>` 下。示例见[按键图标着色](../buttonmatrix/README.md#按键图标着色)。

## 播放控制

| YAML 参数 | 默认 | 行为 |
| --- | --- | --- |
| animation.autoplay | true | 启动时自动播放。false 时先显示起始帧，可由 action 启动。 |
| animation.enabled | true | 播放使能。false 时停止推进时间，保留进度。恢复时按当前播放意图继续。暂停或停止的动图不会因使能恢复而自行启动。 |
| animation.playing | 未指定 | 兼容原有播放状态配置。可替代 autoplay，二者不能同时出现。 |
| animation.start_frame | 0 | 从零计数，超过素材长度时使用最后一帧。 |
| animation.loop | auto | 沿用素材设置。true 无限循环，false 一次，正整数指定总次数。 |
| animation.speed | 1 | 0～16 倍，0 暂停计时。 |
| animation.hidden_behavior | pause | 隐藏时暂停，restart 回到起始帧，continue 按经过时间推进。 |

enabled 与 playing 支持布尔值、布尔实体属性、CSS 变量和 JS 模板。未得到有效的动态开关值时默认关闭。使能只控制计时，不控制显隐。禁用时仍可通过动作指定播放意图、复位或定位帧。静态图保持显示，不启动播放计时。

## 示例

假定已注册动图 fan，控件 ID 为 image_1。下面的配置在首次点击后播放，再次点击暂停。

```yaml
src: fan
width: 80
height: 80
fit: contain
position_image: center
animation:
  autoplay: false
  enabled: true
  loop: true
  start_frame: 0
  hidden_behavior: pause
tap_action:
  action: animation
  target: image_1
  operation: toggle
```

自动播放且由实体控制使能时，可改用下列配置。若实体状态是字符串 on 或 off，请使用模板显式比较。

```yaml
src: fan
entity: fan.living_room
animation:
  autoplay: true
  enabled: |-
    [[[ return entity.state === "on"; ]]]
```

若实体的属性已返回注册的资源 ID，可写 `src: {entity: sensor.panel_icon, path: entity.attributes.icon_id}`。动态值也须经过全局资源 ID 和类型校验。

静态图和动图互换、动图之间切换均可使用 `style.transition: background-image 280ms ease-in-out`。同一静态 SVG 的动态着色用 `image-color 180ms ease-out`。参见[样式过渡](../dynamic-styles.md#样式过渡)。
