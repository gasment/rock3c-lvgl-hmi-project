# LVGL 布局编辑器 E0–E2 与显隐调度 V0–V4

### 三维模型

[Blender 建模、GLB 交付与预检规范](model_3d/README.md)及[卧室交付清单示例](model_3d/Bedroom.model.yaml)。在资源管理登记 `.hmi3d`，添加「三维模型」并选择资源。控件支持双轴拖动、日夜光照、设备状态及热点动作，文档包含卧室样例。

### 下拉选项（0.3.0-64）

[Dropdown 配置与示例](dropdown/README.md)包含固定列表、数值范围、实体动态列表、选项样式、浮层开合、乐观回读和 Action 事件。

### 控件动态实体（0.3.0-61）

控件的 `entity` 可以填写固定实体 ID、CSS 变量或返回实体 ID 的 JS 模板。动态选择发生在控件属性求值之前，同一控件中的模板继续使用 `entity.state`、`entity.attributes` 和 `entity.entity_id`。切换选择后，绑定模块跟踪新实体，未被其他表达式读取的旧实体不再触发更新。

例如，多个灯共用弹窗时，先用 `set-css-variable` 把目标灯的完整 ID 写入 `--control-public-light-src`，再打开弹窗。滑条的读取和写入可以这样配置。

```yaml
entity: var(--control-public-light-src, none)
value: |
  [[[
    const brightness = Number(entity?.attributes?.brightness ?? 0);
    return Math.round(brightness * 100 / 255);
  ]]]
slide_action:
  action: call-service
  service: light.turn_on
  target:
    entity_id: '[[[ return cssVar("--control-public-light-src", "none"); ]]]'
  data:
    brightness_pct: '[[[ return trigger.value; ]]]'
```

弹窗尚未选择设备时，可以在全局 CSS 中声明初值。

```css
:root {
  --control-public-light-src: none;
}
```

控件也支持直接写 `entity: none` 或在选择模板中返回字符串 `"none"`。此时旧实体解除订阅，内容和样式模板继续执行，`entity` 为 `undefined`，可用 `entity?.state ?? "--"` 处理。直接读取实体时，文本清空，开关回到关闭显示，滑条回到最小值，动态列表进入空状态。选择变量仍会触发更新。

依赖默认实体的设备操作会被拦截，动作目标模板返回 `none` 也会终止当前动作链。仍可执行设置变量、打开弹窗等不依赖该目标的动作。仅小写 `none` 表示未绑定，`no_src` 仍会报错。`var(--变量名, none)` 的后备值只在变量解析失败时生效，不能替换已定义的 `no_src`。

需要按条件选择时，替换控件顶层的 `entity` 即可。选择模板可以读取 `states`、`variables`、`computed` 和 `cssVar()`，此时本控件的 `entity` 尚未确定。返回完整 ID，不能返回实体对象或属性路径。

```yaml
entity: |
  [[[
    return cssVar("--floor") === "2f" ? "light.upstairs" : "light.downstairs";
  ]]]
```

独立的 `text.entity`、`show_container.entity`、轮播消息实体引用也可动态选择。此功能不改变自动化的触发实体或 `target.entity_id` 的语法。

### 嵌套容器手势（0.3.0-60）

在「手势」标签页中，给子区域的滑动规则指定 `within` 和 `require_end_inside: true`。默认只按起点所在的控件树匹配。启用后，松手位置还要落在该容器的当前矩形内。左边和上边包含在内，右边和下边不包含。滑出后又滑回，以松手位置为准。无需在条件模板中写固定屏幕坐标。

```yaml
gestures:
  - id: previous_floor
    gesture: swipe_right
    within: lights
    require_end_inside: true
    priority: 10
    condition:
      template: '[[[ return cssVar("--floor") === "second"; ]]]'
    action: {action: set-css-variable, variable: --floor, value: first}
  - id: previous_page
    gesture: swipe_right
    within: controls
    condition:
      template: '[[[ return cssVar("--page") === "public"; ]]]'
    action: {action: set-css-variable, variable: --page, value: room}
```

假设 `lights` 位于 `controls` 内。在照明区内右滑且当前是二楼时，第一条规则切回一楼。如果在照明区外松手，或第一条规则的条件不成立，则继续判断下一条规则。是否切回房间页仍取决于父级的起点、方向、距离、时长和条件。一次滑动最多执行一条规则。省略 `require_end_inside` 或设为 `false` 可保持原行为。已经开始的滚动、长按以及离开屏幕的触摸仍按现有规则取消手势。

### 场景容量（0.3.0-60）

画布上方的「容量」显示草稿中占比最高的一项，达到 80% 时变色。点击可查看各项用量，按动态或静态路由排序，用 ID 或名称搜索，点选条目可跳到容器树或弹窗层。统计包含隐藏页面、弹窗和已预留的列表行，内部标签的路由计入所属控件。统计随草稿更新，无需保存或重启面板。

动态路由上限为 16,384 条，静态路由为 32,768 条，SCN 描述为 3 MiB，用户场景节点为 2,048 个。矩阵按键、文本与 CSS 展开也有独立上限。每个原生属性一般占一条路由，一个 CSS 声明可能产生多条。模板、变量和实体绑定都可能占用动态路由。无须改写已有配置。数据量有明确上限时，可给[动态按钮矩阵](dynamic_buttonmatrix/README.md)设置 `capacity` 减少预留。只改 `max_rows` 会影响可视行数，预留量保持不变。

[加密数字密码键盘](textarea/README.md)使用独立保存的 PIN 在网关校验。

0.3.0-10 新增[按钮矩阵](buttonmatrix/README.md)，支持逐键绑定、权重、单选和多选、动作和状态样式。

[折线图](line_chart/README.md)支持多序列、动态数据、端点读数与分段样式。

[滚动选项 roller](roller/README.md)支持固定列表、数值范围、动态列表和触屏反馈音。

新增控件请先阅读[控件开发规范](widget-development.md)，按[空白容器](blank/blank.go)的方式注册。

资源管理、全局 CSS 分页、编辑器快捷键及动图配置见[全局资源 R0～R7](resources.md)。

## 空白容器的裁剪和滚动

在「容器属性 → 子元素布局」分别设置水平、垂直溢出。旧布局两轴均默认 hidden。例如需要纵向滚动列表时，给父容器限定高度，让子元素的实际总高度超过可用高度。Flex 列表可用下面的配置。

~~~yaml
width: 320
height: 180
overflow_x: hidden
overflow_y: auto
layoutMode: flex
layout: {direction: column, wrap: nowrap, gap: 8}
~~~

| 模式 | 行为 |
|---|---|
| hidden | 裁剪超出边界的内容，禁止该轴手势滚动。 |
| clip | 严格裁剪。板端与 hidden 一样禁止滚动，浏览器还禁止程序滚动。 |
| auto | 内容超出时允许该轴滚动并显示滚动条。 |
| scroll | 允许滚动并常显该轴滚动条，内容未超出时没有位移。 |
| visible | 双轴均为 visible 时允许子元素越界显示，仍受上级裁剪。另一轴为 hidden、auto 或 scroll 时，本轴按 auto 处理。与 clip 搭配会在预览和保存时报错。 |

高级样式可写 `style: {overflow: hidden auto}` 或分别写 `overflow-x`、`overflow-y`。双值简写顺序是 X、Y。同层单轴声明优先于简写，styles.container 优先于 style，二者均覆盖基础字段。支持全局 CSS 选择器。溢出模式为静态枚举，宽高仍可用百分比、calc 和 CSS 变量。开启适应内容可能让该轴随内容增大，因而无需滚动。

板端使用 LVGL 原生矩形裁剪、触摸滚动和覆盖式滚动条，不增加包装对象。双轴可滚动时一次手势由 LVGL 判定主方向。宽高、子元素或显隐变化后按最终布局保留有效偏移，超出范围的部分收回。编辑器支持滚轮，实时预览支持触摸平移。编辑器和预览按 LVGL 的尺寸和位置绘制覆盖式滚动条，不占用内容宽度，不接收点击。

## 滚动条

空白容器、弹窗、固定按钮矩阵和动态按钮矩阵共用「容器属性 → 滚动条」。下列片段合并到控件 YAML。两种矩阵的 `styles.scrollbar` 与 `styles.items` 同级，固定矩阵需要设置 `row_height` 才会启用滚动视口。

~~~yaml
overflow_y: auto
show_scrollbar: true
styles:
  scrollbar:
    width: 6px
    background-color: var(--scrollbar-color, #94a3b8)
    opacity: 0.75
    border-radius: 3px
    padding: 4px 2px
~~~

- `show_scrollbar` 默认 true。设为 false 只隐藏滑块，滚动和当前偏移保留。支持布尔值、实体绑定、CSS 变量或返回布尔值的模板，例如 `show_scrollbar: '[[[ return entity?.state === "on"; ]]]'`。显示时继续遵循各轴的 auto、scroll、hidden 等规则。
- 不写样式时使用板端原有的 4px 厚度、2px 圆角、#94a3b8、60% 不透明度和零间距。指定纯色会使用颜色自身的透明度。显式 opacity 与所填颜色的 alpha 相乘。只设 opacity 时直接调整默认颜色的不透明度。
- `width` 设定纵条宽度及横条高度，长度自动跟随可视比例。支持统一 `border-radius`、纯色 `background` 或 `background-color`、`opacity`、`border` 和边框宽度、颜色、实线样式。尺寸使用 px，颜色可用 RGBA。支持统一 CSS 变量和 JS 模板。
- `padding` 和四向 `padding-*` 控制滑块距边缘的距离。纵条靠右，横条靠下。纵条使用上下留白和右侧偏移，横条使用左右留白和底部偏移。它们不改变内容内距或按键间距。

## 自动化和配置导入导出

工具栏「自动化」读取网关当前规则。与资源管理一样，可新增、重命名、切换及确认删除标签。每页独立编写一份 YAML，支持 `automations`、`interval`、`computed` 数组，空页不生成规则。各页按顺序合并，规则 ID 跨页唯一。保存前会校验整套规则。出错时弹窗保留输入，原有规则继续运行。

「保存并启用」或在自动化弹窗按 Ctrl+S 会立即替换网关自动化并重建运行状态，无需保存布局。取消会放弃弹窗内的修改。原有无标签配置以单页打开。规则和动作使用[统一调度器](../Actions.md)。

~~~yaml
automations:
  - id: theme_changed
    entity: panel.theme_current
    on_value:
      action:
        - action: set_css_variable
          variable: --theme-name
          value: '[[[ return trigger.to; ]]]'
interval:
  - id: update_runtime
    interval: 30s
    entity: panel.runtime
    action:
      - action: set_css_variable
        variable: --runtime
        value: '[[[ return entity.state; ]]]'
~~~

「导出配置」下载 JSON，包含格式版本 version、草稿所基于的修订 baseRevision、当前布局草稿 layout（含容器树、CSS、资源声明和标签页）和网关已保存的 automation。不会保存或下发布局。资源原文件、设备账号、网关连接设置及运行时状态不在导出范围内。手写在 YAML 或脚本中的内容会原样导出。

退出预览，在「导入配置」中选择可信的 v1 JSON 备份（v4 布局）。默认只替换布局草稿，可另外勾选自动化，也可单独导入自动化。所选内容全部校验通过后才会替换草稿。跨设备恢复时，先把字体、图片等放在目标设备上资源声明对应的路径中。

- 布局导入保留当前设备修订号，支持撤销和重做。确认无误后点「保存并应用」。布局本身上限 4 MiB。
- 自动化会在独立弹窗中打开，检查全部标签后点「保存并启用」才会替换当前规则。取消仅放弃脚本导入。若规则依赖新布局，可先保存布局，再次导入时只勾选自动化。

登录管理后台，在概览的 LVGL 面板卡片选择「打开布局编辑器」。同源地址为 `/editor`。没有布局时，板端显示深色空场景。1280 × 800 是物理显示区域的逻辑尺寸，不写入任何预置画布、页面或容器。删除所有元素也可以保存。

## 容器树

- 左栏搜索框按控件 ID 或 YAML 的 `name` 同时搜索容器树和弹窗层，包含折叠和临时隐藏的后代。忽略大小写，按精确匹配、前缀匹配、部分匹配排序。每项显示图标、名称、ID 和所属层级路径。
- 点击结果或用 ↑↓ 选择并按回车，会切换到对应标签页，展开祖先并滚动到该控件，同步选中其属性。定位保留临时隐藏和无关分支的折叠状态。重新聚焦可继续使用上次关键词，Esc 清空搜索。
- 标题前的图标区分空白容器、文本和图像。悬停可查看名称、类型和 ID。点击左侧箭头折叠或展开分支，折叠仅收起树中的后代，浏览器按 UID 记住状态。
- 点击右侧眼睛临时隐藏或显示单个控件。隐藏父级会隐藏整个分支，子级的眼睛暂时禁用。恢复父级后，之前单独隐藏的子级仍保持隐藏。隐藏时仍保留布局占位，可从树中选中并编辑属性。
- 切换到弹窗层编辑时，背景沿用容器树的临时隐藏状态。隐藏或恢复弹窗及其遮罩不会改变背景控件的显隐。实时预览使用实际显隐条件，退出预览后恢复编辑时的隐藏状态。浏览器按 UID 记住临时隐藏与折叠状态，均不写入 YAML、保存结果或撤销历史。
- 在编辑模式拖动标题，横线表示插入同级前后，高亮整行表示成为该容器的末尾子级。拖到树下方空白或「移到根层末尾」可移出父级。文本和图像只能作为同级排序的参照。在 flex 和 grid 子项上默认按上下半区排序，按住 Alt 再拖到可嵌套子项中央可移入。
- 拖拽换到绝对定位父级时，会按当前画布位置换算相对像素坐标。进入 flex 或 grid 时清除原父级的显式坐标和指定格，按目标布局重新排布。画布普通拖动可调整排布，按住 Alt 再拖动可改为绝对定位。移动连同子树一起生效，可以撤销和重做。禁止循环嵌套、超过 16 层或将底层或顶层根元素、页面、弹窗移入其他父级。

## 控件剪贴板

1. 在容器树、弹窗层或画布上选中控件，点「复制控件」或按 Ctrl+C。剪贴板会记录当时的完整子树，包括折叠和临时隐藏的子控件。临时隐藏、折叠等编辑状态不复制。
2. 切换到目标树，选中接收容器或弹窗，点「粘贴」或按 Ctrl+V。选中叶子时粘贴到同级。容器树中点击画布空白处可粘贴到根层。整个弹窗只能粘贴成新的全局弹窗，普通控件需要选中已有弹窗或其中的容器。
3. 连续粘贴会在同一级生成多个副本。要在刚粘贴的容器内继续粘贴，先重新点选它。一次撤销或重做处理一棵完整子树。「同级副本」直接在原件后创建副本，不会覆盖剪贴板。

每次粘贴为各级控件生成新 ID 和 UID。禁用控件、动画、软键盘、弹窗和页面导航等动作中指向子树内部的静态目标会随之更新，外部目标、按钮键名、实体、资源和 CSS 变量保持原值。导航矩阵与其页面一起复制时分配新的显隐组，单独复制矩阵时去掉需要独占组的 `page_group`。请自行检查动态拼接的 JS 目标、独立自动化、全局手势和全局 CSS 中的 ID 选择器。

跨父级时，最外层副本适应目标布局，内部相对位置不变。Flex 或 Grid 使用自动排布，固定槽位不足时拒绝粘贴。绝对布局保留可见坐标，完全越界的数值坐标会移回可见区域。弹窗内控件继承弹窗图层。带 `action_role` 的页面或弹窗仅允许在对应根层创建。

剪贴板只在当前编辑器标签页内有效，刷新即清空。macOS 可用 Cmd 组合键。预览模式、弹出的配置窗口及文本输入区域不接管复制粘贴快捷键。右侧「复制参数」仍用于单独复制 YAML 到系统剪贴板。

## 创建与调整

- 先选择空白容器、[文本](label/README.md)或[图像](image/README.md)，「＋ 新增」在根层创建。「＋ 子级」在可嵌套的当前容器内创建。属性里的父容器可调整归属，位置相对新父级计算。↑、↓ 调整同级顺序，同层绝对定位按 z 排序，同值沿用树顺序。
- 拖动画布元素定位，用右下角控制点调尺寸。拖动会将受影响的坐标或尺寸写成像素。百分比、auto 和 calc 可在属性或 YAML 中填写。在自动排布的元素上拖动会写入绝对坐标。
- 根元素在「图层」中选择 `bottom`（底层）、`main`（默认主层）或 `top`（顶层）。编辑画布、实时预览和 LVGL 都按此顺序从下往上绘制。`z` 只调整同一父级、同一图层内的顺序。子元素随根元素所在层，属性栏只读。底层和顶层根元素如需移入父容器，先切回主层。弹窗必须在顶层。
- 使用 `layer: bottom` 时，主屏背景自动透明，默认底色移到底层。主层中自定义的不透明控件仍会遮住底层。没有底层元素时主屏保持不透明。旧的 `top: true` 继续生效，同时配置时以 `layer` 为准。
- 两条分栏手柄支持拖动、键盘左右键和双击复位，浏览器记住宽度。容器树和属性栏默认分别为 332、406 px。窗口较窄时保留画布可用宽度。
- 「容器属性」和「容器 YAML」编辑同一份配置。[文本控件](label/README.md)统一使用 `styles.text` 和 `styles.container`。其他控件的基础属性写入 YAML，显式 CSS 优先于基础定位和布局，`styles.container` 优先于 `style`。覆盖项旁会标出实际生效的值。删除覆盖声明即可恢复基础值。「复制参数」复制当前 YAML，粘贴到目标容器时保留目标的 ID、UID、父级和子树。简单标量编辑尽量保留注释，新增嵌套项等需要重新序列化的情形可能丢失注释及排版。原始 YAML 直接保存保留文本。
- 编辑态可选中显隐条件为假的容器。预览默认订阅草稿的实时显隐条件，切换「模拟全部隐藏」「模拟全部显示」可以反复检查分组、错峰和反向。模拟只影响当前窗口，仍遵守 CSS 的 display: none。选回「实时条件」恢复后端最新状态。退出预览后断开草稿订阅。
- 保存或 Ctrl+S 提交整个草稿，保存成功增加修订号，面板运行中触发 Splash。其他窗口已保存时拒绝覆盖。旧版布局继续运行，在编辑器选择新建并保存后才会替换旧布局。

## 示例

在「全局 CSS」写入 `:root { --surface: #234364; }`，在根容器 YAML 填写以下配置。切换到深色主题时显示容器。

```yaml
name: 顶部面板
x: 20
y: 20
width: calc(100% - 40px)
height: 160
layer: top
layoutMode: flex
layout:
  direction: row
  wrap: wrap
  gap: 12
style:
  background-color: var(--surface)
  border-radius: 16px
  padding: 12px
show_container:
  entity: panel.theme_current
  equals: dark
  fallback: light
enterEffect: fade
enterDuration: 400
exitEffect: left
exitDuration: 360
```

`layoutMode` 取 absolute、flex 或 grid。位置、轨道和跨行跨列示例见[统一布局](layout/README.md)。fitWidth、fitHeight 使用原生内容尺寸。显隐还可用布尔值、变量、all / any / not 组合条件，或多行模板。

```yaml
show_container: |
  [[[
    return states["panel.theme_current"]?.state === "dark";
  ]]]
```

动画可选 none、fade、rise、zoom、left、right、top、bottom，另有入场 cover-right 和离场 sink-right。使用 enterDistance、exitDistance、exitDrop、enterScale、exitScale 调整位移和缩放。

显隐动画带缩放时，默认以控件当前边框盒的中心为原点，宽高变化时中心随之更新。需要从左上角缩放时，在控件外层样式中指定 `transform-origin: 0 0`。此设置也作用于该控件自身的旋转与缩放。

## 显隐调度

新保存的布局默认独立调度。入场和离场均可指定延迟，单位为毫秒。以下参数可加入任一容器 YAML，同一组使用相同调度模式。

```yaml
visibilityMode: stagger
visibilityGroup: toolbar
staggerMs: 60
enterDelay: 0
exitDelay: 0
enterEffect: rise
enterDuration: 300
exitEffect: fade
exitDuration: 200
```

- independent 独立响应，无需组名。
- exclusive 协调同组进退场。入场等到组内最长剩余离场时间减去 mixDuration 后开始，最短等待为零。显示哪一项由各自的显隐条件决定，模式本身不替用户改变条件。
- stagger 对同一提交中同组同方向的变化按场景顺序错峰，各元素额外延迟为序号从零起乘以自己的 staggerMs。建议同组使用相同间隔。分批到达的请求独立计算。
- 进入时建立布局占位，离场完成后释放。自适应父级的 fitGrowLead 正值提前占位，负值推迟显示。fitShrinkDelay 正值延长退场后的占位，负值缩短离场。父级动画期间暂停子级独立调度，保留最新目标。display: none 与条件显隐同时生效，任一禁止显示即隐藏。
- 旧 SCN2 编译产物沿用全场退场等待。重新保存后生成 SCN3，若需要继续协调，给对应元素设置同名 exclusive 组。浏览器按 SCN3 参数和同一组时钟用例模拟切换。浏览器使用浮点插值和 requestAnimationFrame，板端使用 LVGL 定时器和定点插值，帧时间与内容自适应尺寸以上板为准。

### 实时预览

编辑器向 `POST /api/styles/preview?live=1` 提交未保存草稿。服务器以 NDJSON 返回首帧节点、显隐结果和变量。实体更新经绑定引擎求值，随后只发变化的显隐结果，变量变化时发送变量表，空记录作为保活。普通编辑仍使用单次预览。切换预览模式不修改实体、布局或板端服务。

同一草稿的增量变化保留 DOM 与正在播放的动画。修改文档会重新编译并重建预览。多个浏览器窗口分别持有独立的草稿订阅。

## 按控件 ID 禁用和启用

控件和自动化的动作链均可调用 `widget_disabled`。每次指定一个控件 ID，`value` 接受布尔值或返回布尔值的 JS 模板。例如在另一个控件的点击动作中暂时禁用登录按钮。

```yaml
tap_action:
  - action: widget_disabled
    target: login_button
    value: true
  - action: delay
    duration: 3000
  - action: widget_disabled
    target: login_button
    value: false
```

模板示例 `value: '[[[ return !entity.state; ]]]'` 适用于触发方绑定了布尔实体的情况。模板在动作执行时求值一次。需持续跟随实体时，在目标控件的 `disabled` 字段上绑定。

`false` 解除动作设置的禁用。目标自身的禁用配置、动态绑定和矩阵各键的禁用仍生效。只操作指定控件，普通父容器不会递归禁用子控件。控件 ID 不存在或值类型错误会终止本次动作链。动作状态随场景重建清空，Web 预览独立生效。

## 结构与验证

v4 文档以 children 保存逻辑树，每项有 uid、id、type、yaml 和可选 children。前端从 GET /api/editor/widgets 读取目录，本版开放 blank、label 和 image。内部 group 和 component 展开时不增加原生对象。保存时 Lower 生成供 CSS 编译和原生构建共用的节点，内部 root 是路由标识。SCN3 在原有 22 个布局与动画参数之后追加组编号、模式、入场延迟、离场延迟、错峰间隔。面板不执行 HTML 或 JS。POST /api/panel 仅供管理员执行 start、stop、restart。停止仅在本轮网关运行期间生效，网关服务重启后面板自动启动。

在项目根目录运行 `go test ./...`、`sh tests/editor.sh`、`sh tests/p6/check.sh`。浏览器回归需在独立 Node 目录安装 playwright 和 @sparticuz/chromium 并配置系统依赖，将 tests/editor.mjs 复制到该目录，设置 E2_BROWSER 为脚本绝对路径后运行 `go test -count=1 ./backend -run TestEditorBrowser`。浏览器用例连接本机临时网关，结束后销毁临时数据。
