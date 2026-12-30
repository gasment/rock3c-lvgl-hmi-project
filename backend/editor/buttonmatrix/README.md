# 按钮矩阵 buttonmatrix

动作模板可用 `trigger.button.from?.id` 读取之前勾选的键，用 `trigger.button.to.id` 或 `trigger.button.id` 读取触发键。两者都提供四段文本、图像资源 ID 和勾选状态。详见[矩阵按键快照](../../Actions.md#矩阵按键快照)。

控件顶层可配置 `reset_on_hide: true`，默认关闭。矩阵自身或上级容器隐藏、所在弹窗关闭时清除本地勾选，包括静态初始勾选。再次显示时不重新套用初始值。由实体、变量或模板控制的勾选继续跟随绑定。重置不触发动作或选中动画，不修改 CSS 变量。编辑器容器树临时隐藏不触发重置。

## 乐观更新

在矩阵根级填写 `sync_timeout` 即可开启乐观更新，允许 1～600000 的整数，单位毫秒。显式 `optimistic: false` 优先。只写 `optimistic: true` 时等待 3000 毫秒。两个字段都省略时关闭。仅对动态绑定选中状态的键生效。启用后，受控键省略 `checkable` 时允许点击预测，显式 false 时只显示回读。静态键的原生行为不变。

单选使用根级 `one_checked: true` 和动态 `checked_button`，返回键 ID 字符串或空字符串。示例中的 `climate.demo` 需替换成实际实体。

```yaml
entity: climate.demo
one_checked: true
sync_timeout: 3000
checked_button: '[[[ return ["cool", "heat"].includes(entity?.state) ? entity.state : ""; ]]]'
rows:
  - - {id: cool, text: 制冷}
    - {id: heat, text: 制热}
tap_action:
  action: call-service
  service: climate.set_hvac_mode
  target: {entity_id: climate.demo}
  data: {hvac_mode: '[[[ return trigger.button.id; ]]]'}
```

多选使用 `one_checked: false`，为每个键单独绑定布尔值 `checked`。同一矩阵可同时包含本地键和受控键。

```yaml
optimistic: true
one_checked: false
rows:
  - - id: desk
      text: 台灯
      checked: '[[[ return states["switch.desk"]?.state === "on"; ]]]'
    - id: fan
      text: 风扇
      checked: '[[[ return states["switch.fan"]?.state === "on"; ]]]'
tap_action:
  action: call-service
  service: switch.toggle
  target:
    entity_id: '[[[ return "switch." + trigger.button.id; ]]]'
```

- 有效点击释放时立即更新选中样式和已有选中动画。单选共用一个等待目标，多选各键独立。连续操作以最后一次为准并重新计时。重复点击已确认的单选键仍派发动作，不新建等待。
- 目标值回读后结束等待。期间其他回读只更新回滚值。超时回到最新有效回读，不重发动作。没有请求序号的实体在确认后继续以实际回读为准。
- 隐藏矩阵、禁用矩阵或目标键、取消目标键的可勾选性会取消预测。长按动作、拖动取消、滚动不会预测。可乐观勾选的键使用释放触发的原生 VALUE_CHANGED，关闭原生重复。
- `trigger.button.checked` 和 `trigger.button.to.checked` 是本次点击的目标值，`trigger.button.from` 取点击前的可见勾选。预测不修改实体或 CSS 变量，仍需配置写入动作。若 Action 使用 `setCssGroup("ac-mode", trigger.button.id)` 提前切换配色，变量组需由业务自行同步。也可以用按键独立的 checked 样式，让颜色随选中一起回滚。

## 固定行高和纵向滚动

滚动条使用顶层 `show_scrollbar` 与 `styles.scrollbar`，详见[通用滚动条配置](../README.md#滚动条)。关闭显示仍可滑动。

在「容器属性 → 按钮矩阵」设置「固定行高 (px)」「列宽 (px / fr)」和「纵向溢出」。YAML 的 `row_height`、`column_width`、`overflow_y` 与 `rows` 同级。这里控制整行按键的高度，按键内部的图文分区仍用 `styles.items.layout.grid-template-rows`。

```yaml
width: 320
height: 140
row_height: 60
overflow_y: auto
styles:
  container: {padding: 6px, row-gap: 8px, column-gap: 8px}
rows:
  - [{id: a, text: A}, {id: b, text: B, width: 2}]
  - [{id: c, text: C}]
  - [{id: d, text: D}, {id: e, text: E}]
```

- `row_height` 可填 1～4096 的整数像素或逐行数组。留空或删除时沿用原来的等高分配，不创建滚动视口。设置后每行高度固定，行数由 `rows` 决定，每行独立分配列宽。行数较少时下方留白。
- `overflow_y` 默认 `auto`，内容溢出后才纵向滚动。`scroll` 常显滚动条，`hidden` 仅裁剪。横向不滚动。示例中三行共 180px，加两处行距和上下内距后共 208px，最大滚动距离为 68px。
- 固定视口请关闭「适应内容高度」。启用 `fitHeight: true` 时视口会随全部行展开，仍保留固定行高。
- 固定行高时复用动态矩阵的原生视口，内部仍为一个 lv_buttonmatrix。允许滚动时自动启用 `click_trig` 和 `no_repeat`，原生值变化动作在有效松手时触发，滑动不会触发点击或勾选。

## 独立行高与列宽

```yaml
width: 320
height: 140
row_height: [48, 80]
column_width: [[80, 1fr], [1fr, 2fr, 60]]
overflow_y: auto
styles:
  container: {padding: 6px, row-gap: 8px, column-gap: 8px}
rows:
  - [{id: a, text: A}, {id: b, text: B}]
  - [{id: c, text: C}, {id: d, text: D}, {id: e, text: E}]
```

示例中第一行高 48px，列宽为 80、220px。第二行高 80px，先为最后一列预留 60px，其余空间按 1:2 分配，最终列宽为 77、155、60px。含间距和内距共高 148px，可向下滚动 8px。

- 两个字段可以单独使用。`row_height` 数组长度须与行数相同，每项为 1～4096 的整数。
- 每行按键数相同时可用一维数组共用列宽，如 `column_width: [80, 1fr]`。二维数组每行对应 `rows` 的一行，内部项数须与该行按键数相同。
- 列宽支持整数像素（`80` 或 `80px`，范围 1～4096）及 `1fr`～`99fr`。扣除内距、边框、列距和固定列后，按比例分配剩余宽度。全部使用固定列时，多余空间留在行尾。若固定列总宽超过可用宽度，固定列按比例缩小，`fr` 列没有剩余空间。
- 配置 `column_width` 后优先使用列宽，删除该字段即可恢复各键的 `width` 权重。键内图文的网格仍由 `styles.items.layout` 设置。
- 在属性面板中移动、复制或删除整行，行高与逐行列宽会跟随。增删按键使各行列数不同时，共用列宽会自动展开为二维数组。

## 适应内容尺寸

`fitWidth: true` 和 `fitHeight: true` 可分别或同时开启。未开启的轴沿用配置尺寸。矩阵仍是一个原生控件，通过 LVGL 的自尺寸事件测量按键内的图像、文本和布局。

- 宽度按各行的固定列、比例列或原有按键宽度权重计算，取能容纳所有行的最小宽度。未指定固定行高时，高度按最高按键等分给每一行，再计入行间距。两轴都包含相应的内距和外框。
- 例如两行各一张图，高度分别为 50 和 40，每键上下内距各 2，行间距 8，外框上下内距各 5，矩阵高度为 `(50 + 4) × 2 + 8 + 10 = 126`。
- 隐藏按键仍保留矩阵槽位。空内容没有固有尺寸，需要保留占位时可指定固定尺寸。若希望 Flex 随宽度换行，请给定宽度并开启适应内容高度。

## 按键样式与共享布局

每个键可分别填写 `text`、`text2`、`text3`、`text4`，允许跳过中间槽位。第四段文字用 `styles.items.text4` 指定公共状态样式，用单键的 `styles.text4` 覆盖。用 `layout_item.text4` 设置 Flex 顺序或指定 Grid 区域。

矩阵外框用 `styles.container`。在 `styles.items` 中设置共享布局 layout 和七组公共样式 container、image、text、text2、text3、text4、line。单键用 `layout_item` 指定区域或顺序，在自己的 `styles` 下按相同分组覆盖。编辑器的公共样式输入框从 default、checked 等状态写起，单键「按键样式」输入框从 container、image、text、text2、text3、text4、line 写起。

同一状态按属性合并，键内优先。例如公共 default 设置左右内距，单键 default 只改左内距时仍继承公共右内距。选中时公共 checked 可以覆盖单键 default，单键 checked 的同名属性优先级更高。公共样式不会额外创建图文元素。

```yaml
width: 360
height: 110
styles:
  container: {padding: 4px, column-gap: 8px}
  items:
    layout:
      display: grid
      grid-template-columns: 56px 1fr
      grid-template-rows: 1fr 1fr
      grid-template-areas: |
        "icon title"
        "icon value"
    container:
      default: {background-color: transparent, padding: 0px, padding-left: 5px, padding-right: 5px, border-radius: 10px}
      checked: {background-color: 'var(--bt-pressed-bg, #2563eb)'}
      pressed: {background-color: transparent}
    image:
      default: {justify-self: center, opacity: 0.7}
      checked: {opacity: 1}
    text:
      default: {font-family: body, font-size: 20px, color: 'var(--string-color, #ffffff)', justify-self: start, align-self: center, margin-left: 5px}
    text2:
      default: {font-family: body, font-size: 14px, color: 'var(--string-color, #ffffff)', justify-self: start, align-self: center, margin-left: 5px}
rows:
  - - id: home
      checkable: true
      image: {src: navi_home, width: 40, height: 40}
      text: 首页
      text2: {entity: panel.runtime}
      layout_item: {image: icon, text: title, text2: value}
      styles:
        container:
          default: {padding-left: 10px}
          checked_pressed: {background-color: '#1d4ed8'}
        image:
          pressed: {top: 2px}
        text:
          disabled: {color: '#999999'}
        text2:
          checked: {color: '#99ddff'}
          pressed: {left: 2px}
    - id: control
      text: 控制
      checkable: true
      layout_item: {text: {grid-column: '1 / 3', grid-row: '1 / 3'}}
      styles:
        container:
          default: {background-color: '#374151'}
          checked: {background-color: '#15803d'}
        text:
          default: {font-family: body, color: '#ffffff'}
```

示例需要注册 navi_home 和 body 资源。七组共享按键状态，分别按属性叠加。覆盖顺序从低到高为 default、checked、focused、focus_key、edited、pressed、disabled、checked_pressed、checked_disabled。未声明的属性保留此前命中的值。不同键互不继承。焦点、键盘和编辑态由原生输入设备决定，浏览器用键盘焦点及 Enter 或空格按下模拟。

- container 支持背景色、边框、圆角、单个外阴影及四边 padding。矩阵按钮间距在外框用 row-gap、column-gap 设置。
- image、text、text2、text3、text4、line 支持 opacity 和相对偏移 left、right、top、bottom。Grid / Flex 下支持 margin 及 align-self，Grid 还支持 justify-self，对齐值为 start、center、end。偏移只移动自身，外距参与排版。四边简写顺序为上右下左。状态样式优先于 layout_item 中的静态位置属性。
- 图像资源、尺寸、动画和替换图仍配置在键的 image 中。图像样式不改变资源 ID。四段文本各自支持 color、font-family、font-size、font-weight、letter-spacing、text-align、text-decoration，可将一段文本设为 MDI 字体并使用 YAML 双引号 Unicode 转义。
- Grid 和 Flex 均支持一图、四文本和一条线。Grid 轨道支持整数 px、整数 fr、auto、repeat。暂不接受 minmax()。区域名是 grid-area 的简写，可改用 grid-column、grid-row 和 span。Flex 默认依次排列 image、text、text2、text3、text4、line，可用 layout_item 下各元素的 order 调整。元素按原键边界裁剪，不增加 LVGL 子对象。
- 配置 styles.items.layout 时移除 content。未使用模板时可继续使用 content 排版。

Flex 示例

```yaml
styles:
  items:
    layout:
      display: flex
      flex-direction: row
      justify-content: center
      align-items: center
      gap: 6px
rows:
  - - id: home
      text: 首页
      text2: 在线
      text3: '>'
      text4: '[[[ return "1"; ]]]'
      image: {src: navi_home}
      layout_item:
        text4: {order: -1}
      styles:
        text4:
          default: {font-size: 16px, color: '#94a3b8'}
          pressed: {color: '#ffffff'}
```

支持 row、column 和对应的 -reverse，flex-wrap 默认 nowrap，可设 wrap。order 小的先排，同值时图片在前。justify-content 和 align-content 支持 start、center、end、space-between、space-around、space-evenly。间距可用 gap、row-gap、column-gap，取 0～1024 整数像素。

## 键内元素的容器样式

`image`、`text`、`text2`、`text3`、`text4`、`line` 可以直接在各自的状态下填写背景、内距和尺寸。独立按钮使用 `styles.text3.default`，两种矩阵共用 `styles.items.text3.default`。固定矩阵单键在 `rows` 的按键里用 `styles.text3.default`，动态矩阵用 `common_row.styles.text3.default`。同一状态按属性覆盖，无需再套 `container`。

```yaml
width: 340
height: 76
styles:
  items:
    layout: {display: flex, justify-content: space-between, align-items: center}
    text3:
      default:
        color: white
        text-align: center
        background-color: red
        border: '1px solid #FFFFFF66'
        border-radius: 12px
        padding: 3px 10px
        min-width: 74px
        height: 32px
      checked:
        background-color: 'var(--bt-pressed-bg, #247ADE)'
rows:
  - - id: network
      checkable: true
      text: 网络
      text3: 状态
```

- `background` 支持纯色和 `none`。`background-color` 可写带透明度的颜色。`border` 使用实线或 `none`，可分写 `border-color`、`border-width`、`border-style`。`border-radius` 为统一圆角。`box-shadow` 支持单层外阴影。颜色、内距和尺寸等支持 CSS 变量与 JS 模板，动态行还可以使用 `item`、`key`、`index`。
- `padding` 支持简写和四边分写。省略宽高时，按内容加内距、边框测量。`width`、`height`、`min-width`、`max-width`、`min-height`、`max-height` 按包含内距和边框的外框计算，使用非负像素，暂不支持百分比。`margin` 在外框以外，阴影不占布局空间。键自身的 `width` 仍是行内权重。
- 图像按 `image.width`、`image.height` 绘制。线条的长度、方向、点坐标仍在 `line` 配置。扩大外框可让内容居中，不拉伸原图或折线。内容过大时板端按矩形裁剪，圆角修饰背景和边框，不提供圆角遮罩。整键仍裁剪越界绘制，阴影需要预留边距。
- 板端在原键的绘制过程中绘制矩形，复用原有触摸和状态。大量动态读数优先用纯色背景，需要时再加边框和阴影。

## 键内线条

每键可选一个 `line`，和图文一样使用 `layout_item.line` 参与 Flex 排序或 Grid 定位。线条按键边界裁剪，随原键滚动，触摸仍交给原键。未指定共享布局时，加入线条会将整个矩阵切换为默认水平 Flex（居中、间距 8px）。使用过旧 `content` 排版时，先移除该字段并明确设置 `styles.items.layout`。

```yaml
width: 320
height: 64
styles:
  items:
    layout:
      display: grid
      grid-template-columns: 1fr 16px 1fr
      grid-template-rows: 1fr
      grid-template-areas: '"title divider value"'
    line:
      default: {stroke: 'var(--line-color, #94a3b8)', stroke-width: 2px, stroke-linecap: round}
      checked: {stroke: '#247ADE'}
rows:
  - - id: room
      checkable: true
      text: 客厅
      text2: 已启用
      line: {direction: vertical, length: 28}
      layout_item: {text: title, line: divider, text2: value}
```

- 直线使用 `direction`（`horizontal` 或 `vertical`）和 `length`（1～32767 整数像素）。默认水平、64px、白色、1px、平头。线宽决定短边占位，圆头可伸出端点。`stroke-linecap` 允许 `round` 和 `butt`。
- 折线使用下例替换上例的 `line`，并按需增大对应 Grid 列宽。`points` 至少两点，坐标相对线条布局框左上角，支持实体、CSS 变量和 JS 模板。坐标沿用[独立折线](../line/README.md)的整数范围与像素对齐规则，每个点使用两条绑定。`width` 和 `height` 是可选的固定占位尺寸（1～32767 整数像素），省略时按对应轴最大正坐标计算，最小 1px。占位不缩放点坐标。固定占位能避免动态数据引起相邻图文移动。
- 样式入口为 `styles.items.line`，单键 `styles.line` 按状态覆盖。颜色、线宽、端点、透明度、外距、偏移和自身对齐沿用统一 CSS 与动态绑定。

```yaml
line:
  width: 64
  height: 24
  points:
    - {x: 0, y: 18}
    - {x: 24, y: 6}
    - {x: 44, y: 14}
    - {x: 64, y: 2}
```

## 单选指示器动画

在矩阵 YAML 顶层配置 `transition.checked`。属性栏的「选中动画 · YAML」输入框对应整个 `transition`，在该输入框中从 `checked:` 开始填写。未配置时保持原生即时切换。

```yaml
one_checked: true
checked_button: home
transition:
  checked:
    effect: [move, scale]
    duration: 280
    easing: ease-out
    scale: 0.85
rows:
  - - id: home
      text: Home
      checkable: true
      styles:
        container:
          default: {background-color: transparent, border-radius: 20px}
          checked: {background-color: 'var(--bt-pressed-bg, #2563eb)'}
  - - {id: control, text: Control, checkable: true}
```

- `effect` 必填，可用单个名称或无重复的列表。move 从当前背景位置飞向目标，适应不同键宽。fade 在旧键与新键间交叉淡化。scale 先缩小再放大。move 与 fade 同用时，背景在移动途中淡出后淡入。图文和触摸区域保持原位。
- `duration` 为 1～5000 毫秒，默认 250。`easing` 支持 linear、ease-in、ease-out（默认）、ease-in-out。`scale` 是收缩时的尺寸比例，取值 0.001～1，默认 0.85，仅在包含 scale 时生效。
- 只支持 `one_checked: true`。可点击切换的键需声明 `checkable: true`。静态初始值、空选和首次选中直接显示。动态绑定 `checked_button` 后以数据源返回的键 ID 为准。背景采用 `styles.items.container.checked` 与目标键 `styles.container.checked` 合并后的样式，按下样式仍由 pressed 和 checked_pressed 控制。
- 动画期间依旧只有一个 LVGL 对象。场景帧时钟驱动指示器，连续移动从当前绘制位置改向。调整矩阵尺寸时板端直接落到新布局。该配置只控制选中指示器，不解析任意 CSS transition 或 @keyframes。

## 按键图标着色

`image-color` 只作用于[静态 SVG 图案](../image/README.md#静态单色-svg-着色)。图标外框的背景仍用 `background-color`。下面的固定矩阵以 CSS 变量指定公共颜色，按下时使用白色，第二个键默认使用原图。

```yaml
styles:
  items:
    image:
      default: {image-color: 'var(--icon-color, #2479DB)'}
      pressed: {image-color: white}
rows:
  - - id: wifi
      image: {src: device_wifi_device}
    - id: ap
      image: {src: device_ap}
      styles:
        image:
          default: {image-color: none}
```

动态矩阵可以在每个状态按行求值。以下片段用于已有 `common_row.image` 的列表。

```yaml
styles:
  items:
    image:
      default:
        image-color: |
          [[[
            return item?.status === "active" ? "#69CB91" : "#E63838";
          ]]]
      disabled: {image-color: '#94A3B880'}
```

## 逐键图像

先在资源管理注册图像。选中按键，在属性栏选择图像资源、尺寸、适配方式和动画开关。高级配置放在按键的 image 映射，和文本、动作共用同一个键 ID。纯图键可以省略 text。纯文本键不分配图像播放器。每个矩阵仍只创建一个 LVGL 对象。

```yaml
width: 400
height: 128
content: {layout: column, gap: 6, align: center, justify: center}
rows:
  - - id: light
      text: Light
      checkable: true
      image:
        src: light_off
        width: 48
        height: 48
        states: {checked: light_on, pressed: light_press, disabled: none}
    - id: fan
      text: Fan
      content: {layout: row}
      image:
        src: fan_spin
        fit: contain
        animation:
          enabled: true
          playing: '[[[ return states["fan.room"].state === "on"; ]]]'
          loop: true
          speed: 1.5
          hidden_behavior: pause
```

示例要求注册 light_off、light_on、light_press 和 fan_spin，并提供 fan.room 实体。src 和 states 下的图像可直接用资源 ID、实体、JS 模板或 var(--icon)。禁用图、按压图、勾选图、默认图按优先级匹配。none 明确隐藏图片，缺省时回退。动态图使用[统一资源调度](../resources.md)，每键独立播放，支持 enabled、playing 或 autoplay、loop、speed、start_frame、hidden_behavior。按键本身沿用 tap、hold 和原生事件。图像没有独立的动作目标。

宽高默认 32 px，范围 1～4096。fit 支持 contain、cover、fill、none 和 scale-down。content 支持 column、column-reverse、row、row-reverse 和 overlay，gap 默认 4 px，align 和 justify 可填 start、center、end。逐键覆盖矩阵默认值。图文超出按键边界时裁剪，图片和文字都存在时才留间距。



## 基础配置

编辑器选择「按钮矩阵」即创建一个原生 lv_buttonmatrix，初始两行四键。树中只有一个节点，支持位置、尺寸、显隐动画、根层置顶、字体资源 ID 和动作。按键不是独立容器，不能嵌入其他控件。属性栏选行或键可增删、复制、排序，编辑模式点击键选中它，实时预览运行隔离动作。

```yaml
width: 301
height: 80
one_checked: true
checked_button: auto_mode
style: {column-gap: 3px}
rows:
  - - {id: off_mode, text: Off, checkable: true}
    - id: auto_mode
      text: Auto
      width: 2
      checkable: true
      styles:
        container:
          checked: {background-color: '#2563eb'}
          checked_pressed: {background-color: '#1d4ed8'}
    - {id: on_mode, text: On, checkable: true}
```

- rows 按行排列。键 ID 在矩阵内唯一，1～96 个英文字母、数字、下划线或短横线。改名同步静态选择引用，模板和外部实体值需自行核对。最大 64 行、256 键，整个场景最多 4096 键。每个文本槽位最多 1024 UTF-8 字节，每矩阵 64 KiB，场景累计 512 KiB。空字符串、单个换行符和 NUL 不可用作键文本。
- width 是同一行的权重 1～15。text、text2、text3、text4、width、hidden、disabled、checkable、checked 支持实体、属性、三括号模板和 CSS 变量。hidden 仍占位。整组 disabled 可动态绑定。键的 click_trig、no_repeat、popover、recolor 为静态开关。
- selected_button 表示当前选择位置，独立于勾选。one_checked 开启后可用 checked_button 指定键 ID 或空选，不能同时逐键声明 checked。静态值仅初始化，动态绑定以数据源为准。多选可逐键绑定 checked。受控键不会自动写回实体，需通过动作改变数据源。
- [动作](../../Actions.md)支持矩阵默认值和逐键覆盖。长按默认 500 ms。长按后有效释放仍会触发原生勾选。点击与原生事件不要在同一键上混用。需要单次释放时执行原生动作，可同时开启 click_trig 和 no_repeat。
- [示例布局](../../testdata/buttonmatrix/mode.json)包含完整 v4 JSON。浏览器预览使用 DOM，字体度量、触摸扩展区、弹出提示和硬件焦点以板端为准。

按键背景、文字、图标和线条的样式过渡写在对应部件的 default 下，例如 `styles.items.text.default.transition`。按键和内部元素的背景也支持双色渐变。固定和动态矩阵的图像过渡写在 `styles.items.image.default.transition`，独立按钮写在 `styles.image.default.transition`。例如 `background-image 300ms ease-in-out` 同时适用于静态图、分层 SVG、GIF、动态 WebP 和精灵图。参见[样式过渡](../dynamic-styles.md#样式过渡)。

## 自动翻页显隐组

固定按钮矩阵在「单选」下提供「自动翻页显隐组」，对应根级 `page_group`。留空或删除即关闭。全局 CSS 先设置初始页，例如 `:root { --tab: overview; }`。

```yaml
one_checked: true
page_group: tabs
checked_button: var(--tab)
tap_action:
  action: set-css-variable
  variable: --tab
  value: '[[[ return trigger.button.id; ]]]'
rows:
  - - {id: overview, text: 概览, checkable: true}
    - {id: settings, text: 设置, checkable: true}
```

两页继续使用原有显隐条件。下面是概览页的配置，设置页只需将 `equals` 改为 `settings`。手势直接将同一 CSS 变量更新为目标键 ID。

```yaml
visibilityGroup: tabs
visibilityMode: exclusive
show_container:
  variable: --tab
  equals: overview
enterEffect: left
exitEffect: left
enterDistance: 200
exitDistance: 200
enterDuration: 200
exitDuration: 200
mixDuration: 200
```

- 同一组只允许一个固定单选矩阵指定。使用直接的 `checked_button: var(--变量名)`，页面的 `show_container.variable` 使用同一变量，`equals` 对应键 ID。可以有多个元素共用同一个键 ID。
- 页序依据矩阵 rows 从上到下、每行从左到右。跨页点击、滑动或自动化写入变量都以新旧页序判断方向。前进时旧页向左退出，新页从右进入。后退时相反。首尾循环跳转按实际键序比较。乐观高亮不提前改变页面。
- 仅同一次显隐提交中匹配的离场和入场自动调整 left、right。首次显示、单独隐藏、淡入淡出等继续遵守原配置。保留原来的时长、距离、延迟与混合时间。相同进出时长下将 mixDuration 设为此时长即可同步开始，默认 0 会先退场再入场。
- 手势仍由统一触摸模块在松手后触发。功能仅用于固定按钮矩阵，动态按钮矩阵、独立按钮及未指定的普通显隐组维持原逻辑。
