# CSS 动态样式

控件 YAML 的样式属性可以填写静态值、CSS 变量或完整的 `[[[ ... ]]]` 模板。JS 在后端统一绑定引擎执行。返回一个属性值即可，不能拼接多条 CSS 声明。多行 JS 推荐使用 YAML 的 `|-`，单行模板用引号包围。含 `#` 的 CSS 颜色或变量回退值也要加引号。

## 文本控件

```yaml
entity: panel.ha_api_connected
text: HA
styles:
  text:
    font-size: 23px
    color: |-
      [[[
        if (entity?.state === true) return "#67CC96";
        if (entity?.state === false) return "#F21212";
        return "var(--string-color, #94A3B8)";
      ]]]
  container:
    opacity: '[[[ return entity?.available ? 1 : 0.6; ]]]'
    padding: '[[[ return entity?.state ? "4px 8px" : "2px 6px"; ]]]'
```

`panel.ha_api_connected` 的状态为布尔值。HA 实体若返回字符串，应按其实际值判断，如 `entity?.state === "on"`。模板也可读 `states["panel.runtime"]?.state`、`computed`、`theme` 和 `helpers`。读取 CSS 变量可返回 `"var(--ink)"`，也可写 `cssVar("--ink", "#ffffff")`、`helpers.cssVar("--ink")` 或 `helpers.css("var(--ink)")`。依赖跟随本次执行分支更新。

## 全局 CSS

在控件上设置 `class: status` 和 `entity`，移除会覆盖同一属性的行内样式。选择器命中多个控件时分别求值。下面的模板语法是本项目扩展，浏览器预览由后端提供计算结果。

```css
:root {
  --online: #67cc96;
  --offline: #f21212;
  --space: 4px 10px;
  --shadow: 0px 4px 10px rgba(0,0,0,0.25);
}
.status {
  color: [[[ return entity?.state ? "var(--online)" : "var(--offline)"; ]]];
  padding: var(--space);
  box-shadow: var(--shadow);
}
```

全局变量定义仍使用 CSS 值、变量引用和主题分组。需要把公共计算结果写入变量时使用自动化的 set_css_variable。`--hmi-js-` 前缀为内部预览保留。

## 按钮与开关

动态值放在对应状态的属性内。下面的片段适用于独立按钮。矩阵的公共设置放在 styles.items，下级字段相同。单键覆盖写在 rows 内该键的 styles 下。entity 来自所属控件。

```yaml
entity: panel.ha_api_connected
text: HA
text2: 连接状态
styles:
  layout: {display: flex, gap: 6px}
  container:
    default:
      background: '[[[ return entity?.state ? "#226644" : "#473333"; ]]]'
  text2:
    pressed:
      color: 'var(--online, #67CC96)'
```

开关沿用 styles.container、styles.track、styles.knob 的状态分组。手柄 padding 可返回负像素值。

## 转译范围

| 属性 | 运行时值与限制 |
| --- | --- |
| 文字、背景、边框、轮廓和折线颜色 | 支持透明度。颜色和不透明度共用一次 JS 求值。原生矩形背景的 background 模板可返回纯色或双色 linear-gradient。色标可以引用全局 CSS 变量。 |
| width、height、min/max 尺寸、left、top | 数字视为 px，JS 可在像素与整数百分比之间切换。控件本体的 left、top 也可用完整 var() 在 px 和整数百分比之间切换。宽高直接引用 var() 时沿用保存时的单位。auto 及混合单位布局在保存时确定。 |
| padding、margin、gap、圆角 | 可返回一个长度或 CSS 简写字符串。普通主对象支持分角，开关部件和矩阵键容器只允许统一圆角。 |
| border、outline、box-shadow | 支持 none、实线边框和单个外阴影。动态阴影整体返回时写明颜色。 |
| 字体、图像 | font-family 和 background-image 引用已注册 ID。支持字号 1～256px、字重、字间距、文字对齐与装饰，图片适配与位置沿用控件约束。[image-color](image/README.md#静态单色-svg-着色) 对静态 SVG 使用统一着色，支持 CSS 变量、JS 模板和 none。 |
| 其他 | 支持 opacity、stroke-width、stroke-linecap、flex-grow、布局对齐、transform-origin、单个 rotate / translate / scale 等已有原生映射。 |

模板占据整个属性值。组合多个变量时可以返回 `"1px solid var(--online)"`。控件和部件原有属性白名单不变。布局模式、Flex 方向和换行、Grid 轨道和占位、overflow、矩阵键内布局模板仍在保存时确定。模板语法错误在编译时报告，运行时返回值按目标属性校验。

动态尺寸使用新增的原生长度路由。网关和 LVGL 程序应同步更新。已有静态样式和旧场景路由保持原格式。

## 双色渐变

在空白容器的「背景色 / 双色渐变」输入框中填写完整表达式，或在 YAML 的 background 中设置。若已有 background-color，请用 background 替换它。分组配置使用 styles.container.background。保留 background-image 用于资源 ID。

~~~yaml
style:
  background: linear-gradient(136deg, var(--ac-start, #155CC3), var(--ac-end, #549AF1))
  border-radius: 24px
~~~

也可以让 JS 返回整个背景。以下示例使用设备的当前主题。若需要网页独立切换主题，建议将起止颜色配置到已有的主题变量组中，用上面的纯 CSS 写法。

~~~yaml
entity: panel.theme_current
style:
  background: |
    [[[
      return entity?.state === "dark"
        ? "linear-gradient(136deg, #335D92, #4B7CBB)"
        : "linear-gradient(136deg, var(--ac-start, #155CC3), var(--ac-end, #549AF1))";
    ]]]
~~~

- 角度从正上方顺时针计算。支持小数、负数、deg、turn、rad、grad 及 to right、to bottom right 等方向，省略时向下。指向角落的关键词会随宽高比调整。
- 支持两个色标，各自可带 0%～100% 的位置和透明度，如 linear-gradient(136deg, rgba(21,92,195,.6) 10%, #549AF1 90%)。按 LVGL 的 8 位位置精度取整。重合色标在 GPU 上约有一个像素的过渡。
- 颜色、方向或整段渐变可以来自 CSS 变量。需要在纯色和渐变之间切换时，可在 background 上声明过渡，或者让 background 的 JS 模板返回完整字符串。
- 适用于具有 LVGL 原生背景的对象、矩阵按键及键内图文和线条的背景。滚动条仍使用纯色。多重背景、三色及以上渐变、径向渐变不在本次范围内。

## 样式过渡

从 0.3.0-53 开始，过渡写在目标样式的 `transition` 属性。控件显示后，实体、CSS 变量、JS 模板或交互状态改变样式时开始过渡。普通属性可在编辑器「样式过渡」输入框中填写。分状态控件把时间配置放在 `default` 里，在各个状态配置目标值。在实时预览中验证。

### 空调背景

下面的示例可以直接放进空白容器。模式来自 HA 实体，也可以将 `background` 换成 `var(--ac-background)`，由现有自动化更新变量。

~~~yaml
entity: climate.room_ac
style:
  transition: background 320ms ease-in-out, opacity 180ms ease-out
  background: |
    [[[
      if (entity?.state === "cool") return "linear-gradient(136deg, #155CC3, #549AF1)";
      if (entity?.state === "heat") return "linear-gradient(115deg, #C85529, #FAAB62)";
      return "#4D5D68";
    ]]]
  opacity: '[[[ return entity?.available ? 1 : 0.6; ]]]'
~~~

### 图片与动图切换

`ac_cool`、`ac_heat` 和 `ac_off` 是资源管理中登记的图像 ID，可以混用带出风动画的 SVG 和静态关机图。保持控件目标宽高不变，源文件尺寸可以不同。新图准备好后才开始交叉淡化。加载失败时保留上一张成功显示的图。

播放中的两幅图在过渡期间各自推进，暂停的图像保持当前帧。反向切换复用原来的播放进度。切换过程最多保留两个播放器，第三个不同的资源等待本次过渡完成后按最新请求加载。

~~~yaml
entity: climate.room_ac
width: 240
height: 140
src: |
  [[[
    if (entity?.state === "cool") return "ac_cool";
    if (entity?.state === "heat") return "ac_heat";
    return "ac_off";
  ]]]
animation:
  enabled: true
  loop: true
style:
  transition: background-image 400ms ease-in-out
~~~

### 尺寸过渡

在控件本体的 `transition` 中分别声明 `width`、`height`。可和颜色、透明度、位移等写在同一行。未声明的轴保持即时变化。每个轴可设置不同时长、缓动和延迟。

~~~yaml
entity: panel.ha_api_connected
width: '[[[ return entity?.state ? "50%" : 90; ]]]'
height: var(--card-height)
style:
  transition: width 300ms ease-out, height 180ms linear 30ms
~~~

独立按钮使用 `style.transition`，普通文本使用 `styles.container.transition`。按键内部的图文部件没有独立外框布局过渡。父布局接管的轴（例如 Grid 拉伸）按布局规则分配。

~~~yaml
x: 50%
'y': 280
width: auto
height: 30
style:
  transform: translateX(-50%)
  transition: width 200ms ease-in-out
text2:
  carousel:
    size_mode: current
    interval: 6000
    duration: 300
    messages: [送风, '关机倒计时 01:20']
~~~

`auto` 仍在编辑时选定，内容改变后按新测量值过渡。轮播所需的空间变大时随入场扩展，变小时等旧文本退场结束才开始收缩。建议扩宽时长不超过文字入场时长，停留时间要足够完成收缩。外框尺寸改变会更新布局及触摸区域，文字不缩放。动画由本地时钟推进，途中变更目标从当前尺寸继续。首次显示及隐藏期间直接采用目标尺寸。

### 位移过渡

保留原始 x、y，用 transform 在原点和偏移位置之间移动。下面的图像关机上移 20px，开机回到原位。原来的 src 绑定可以保留，图片交叉淡化和移动分别计时。

~~~yaml
x: 26
y: 150
entity: climate.demo_ac
style:
  transition: background-image 1000ms ease-in-out, transform 400ms ease-in-out
  transform: |
    [[[
      return entity?.state === "off" ? "translateY(-20px)" : "none";
    ]]]
~~~

- 每次返回一个 translate(20px, -10px)、translateX(20px)、translateY(-10px) 或 none。百分比以控件自身宽高为基准。可以写成 transform: var(--offset)，变量保存完整函数。位移保留 Flex / Grid 原有占位。
- 直接修改绝对坐标时用 left 和 top，分别对应 x 和 y。样式中显式设置的值优先。普通控件的百分比以父容器内容区为基准，弹窗继续采用百分比中心锚点。同轴叠加 translate 时，最终位置包含两者。
- 在控件本体设置，矩阵键内虚拟部件不单独移动。旋转、缩放和多个变换函数串联尚不支持过渡。首次定位和隐藏期间直接更新目标，显示后再次修改才执行过渡。显隐动画期间由显隐驱动接管本体平移。
- 编辑画布直接定位，在实时预览中检查动画。板端按原生整数像素定位。

~~~yaml
style:
  transition: left 300ms ease-out, top 450ms ease-in-out
  left: var(--panel-x)
  top: '[[[ return entity?.state === "off" ? 130 : 150; ]]]'
~~~

### 矩阵按键

固定矩阵和动态矩阵的按键共用 `styles.items`。独立按钮直接把以下 `container`、`text`、`image` 放到 `styles` 下。单键覆盖也写在键自己的 `styles` 下。动态矩阵可在目标样式中读取 `item`、`index` 和 `key`。`transition.checked` 继续控制选中指示器，指示器运动期间由它接管键背景，避免重复动画。

~~~yaml
styles:
  items:
    container:
      default:
        background: '#334155'
        transition: background 240ms ease-in-out
      checked:
        background: linear-gradient(136deg, #155CC3, #549AF1)
    text:
      default:
        color: '#C9D6E9'
        transition: color 180ms linear
      checked:
        color: white
    image:
      default:
        image-color: '#A0BFF7'
        transition: image-color 180ms ease-out, background-image 240ms linear
      checked:
        image-color: white
~~~

### 语法和边界

- 写法为 `属性 时长 [缓动] [延迟]`，多项用逗号分隔。YAML 行内映射中带逗号的整个值需要加引号。
- 可选 `linear`、`ease`（默认）、`ease-in`、`ease-out`、`ease-in-out`。时长 0～60s，延迟 0～4095ms，支持 ms 和 s，按毫秒取整。`none` 禁用整组，`0ms` 禁用对应属性。
- 文字用 `color`，边框用 `border-color`，轮廓用 `outline-color`，线条用 `stroke`，整体透明度用 `opacity`。仅适用于部件本身支持的属性。`background-color` 用于纯色，双色线性渐变或纯色与渐变互换请使用 `background`，同一背景通道以最后一条为准。
- `image-color` 适用于静态 SVG 着色，切换静态或动态资源 ID 用 `background-image`。支持动态 SVG、GIF、动态 WebP、WebP 精灵图。首次加载、切换至 `none`、改变目标尺寸不触发换图过渡。
- 时间声明使用常量。JS 模板和 CSS 变量写在目标值上。尚不支持 `all`、`cubic-bezier()`、`steps()`、长写属性和 `@keyframes`。

## 背景和图像循环动画

`animation` 控制背景，`image-animation` 只控制图片本身的不透明度。两者可同时使用，分别接受预设、CSS 变量或返回完整动画声明的 JS 模板。更新实体或变量时重新求值，动画帧由本地时钟驱动。相同配置重复下发不会从头播放。

独立图像示例，扫地机清扫时呼吸，返回时脉冲，故障时闪烁，其余时间保持静态。

~~~yaml
entity: vacuum.demo
src: vacuum_status_dot
style:
  image-color: '[[[ return entity?.state === "error" ? "red" : "var(--vac-cleaning)"; ]]]'
  image-animation: |
    [[[
      switch (entity?.state) {
        case "cleaning": return "breathe 2s ease-in-out infinite";
        case "returning": return "pulse 1.5s ease-in-out infinite";
        case "error": return "blink 1s infinite";
        default: return "none";
      }
    ]]]
~~~

独立按钮和单键覆盖用 `styles.image.default.image-animation`。固定和动态矩阵可以用下面的公共样式。动态矩阵的模板也能读取 `item`、`key` 和 `index`。在全局 CSS 中定义 `:root { --icon-loop: pulse 2s ease-in-out infinite; }` 后可直接引用。

~~~yaml
styles:
  items:
    image:
      default:
        image-animation: var(--icon-loop)
      pressed:
        image-animation: none
~~~

图片资源原有的 `animation.enabled` 等字段继续控制动图播放。样式中的 `image-animation: none` 仅取消图像透明度循环，保留资源本身的播放状态。

独立按钮跟随 HA 定时器状态的例子，替换实体 ID，预先在全局 CSS 中定义 `--ac-fill`。

~~~yaml
entity: timer.demo_ac
text: 定时
checkable: true
checked: '[[[ return entity?.state === "active"; ]]]'
styles:
  container:
    default:
      background: transparent
      transition: background 200ms ease-out
    checked:
      background: var(--ac-fill)
      animation: breathe 2s ease-in-out infinite
~~~

固定和动态按钮矩阵的公共样式写到 `styles.items.container.checked`，单键覆盖写到键内 `styles.container.checked`。空白容器直接写到 `style.animation`。只作用于背景，文字、边框和图标不随背景变暗。背景可以是纯色或渐变，可用变量或模板更新。完全透明的背景看不到动画。

- `breathe` 将原有不透明度从 100% 降到约 50% 再恢复，`pulse` 降到 0% 再恢复，`blink` 前半周期显示、后半周期隐藏。
- 周期是一次完整往返，范围 100ms～60s。必须写 `infinite`。缓动可省略，默认 `ease`，另支持 `linear`、`ease-in`、`ease-out`、`ease-in-out`。`blink` 不使用缓动。用 `animation: none` 取消当前状态继承的循环。
- 编辑画布显示静态样式，进入预览后播放。板端隐藏时停止。相同动画下切换配色保留相位，可与 `transition` 叠加。每个属性支持一条预设，尚不支持自定义 `@keyframes`。
