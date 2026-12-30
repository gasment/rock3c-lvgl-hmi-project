# LVGL 控件开发规范

### 动态样式

普通样式、部件状态样式和矩阵键内样式统一通过 [CSS 动态绑定](dynamic-styles.md) 转译。控件只声明可用属性和部件，模板解析、依赖追踪、求值和增量更新由公共模块负责。

### 滚动视口

对使用统一 overflow 视口的控件，声明 `Definition.Scrollbar` 即可启用 `show_scrollbar` 和 `styles.scrollbar` 配置与属性面板。视口由容器或矩阵宿主管理，样式指向 LV_PART_SCROLLBAR。新宿主类型应同步验证场景部件路由、触摸滚动和前端滑块几何。

### 统一布局接口

注册 `Children: true` 的控件通过通用编译流程自动接入[统一布局](layout/README.md)。使用 `layout.ResolveBox` 处理当前元素相对于父级的位置，`layout.New` 生成子级布局计划，`layout.Compare` 做稳定排序，`Plan.Place` 计算网格占位。普通控件复用现有渲染和属性面板，不在控件代码中解析坐标、重复分配网格或增加定时器。内部绘制型内容可以复用 Item 和 Cell，绘制适配与控件命中仍由宿主负责。测试覆盖带内边距的父级、显式零坐标、拖拽、恢复自动排布、跨格和父级改宽。

适用于 v4 编辑文档。当前产品注册空白容器、[文本控件](label/README.md)、[折线控件](line/README.md)、[折线图](line_chart/README.md)、[图像控件](image/README.md)、[按钮](button/README.md)、[按钮矩阵](buttonmatrix/README.md)和[开关](switch/README.md)。空项目的 children 为空数组，不生成默认画布。

含内部子项的控件通过 Definition.Structures、Parts 和 Preview 声明能力。子项使用局部 ID 和 Anchor.Item，复用统一动作、绑定、显隐和 CSS 转译。专用浏览器适配器在 widgetAdapters 注册，按键无需扩展容器树。

## 一、新增控件的最小改动

1. 在 `backend/editor/<type>/` 建立同名 Go 包，独立存放该控件的定义、专用声明、示例和测试。可拆分多个文件。目录名、包名与持久化的 Type 一致，使用合法的 Go 包名，匹配 `^[a-z][a-z0-9_]{0,47}$`。若 Type 是 Go 关键字，包名追加 widget，例如 switch 目录使用 switchwidget。保留 group、component 和 widget。已保存的 Type、属性名和含义要保持兼容。
2. 参照 [blank/blank.go](blank/blank.go) 提供返回 [widget.Definition](widget/definition.go) 的 Definition 函数。每次返回独立的数据，不保存运行状态。控件包依赖契约包，避免反向导入 editor。
3. 在 [registry.go](registry.go) 导入包，在 newRegistry 调用中按展示顺序追加一次定义。生产目录由 GET /api/editor/widgets 发布。浏览器根据目录提供类型选择、新建、复制、父级筛选和属性栏。单类型时隐藏选择器。不得在 workspace.js、场景构建器或网关添加按具体 Type 分支的业务逻辑。
4. 补齐下文的正反例和集成测试。注册错误在启动时暴露。用户文档中的未知类型、叶节点嵌套和错误字段应在预览或保存时返回可定位的错误。

实际叶控件见 [label/label.go](label/label.go)。下例仅演示最小声明，未在产品注册。

```go
package caption

import "rock3c_lvgl_hmi/backend/editor/widget"

func Definition() widget.Definition {
    return widget.Definition{
        Type: "caption", Label: "标题", Prefix: "title", Widget: "label",
        Children: false,
        Root:   widget.Defaults{X: 32, Y: 32, Width: 240, Height: 40},
        Nested: widget.Defaults{X: 8, Y: 8, Width: 140, Height: 32},
        Fields: []widget.Field{{Property: "text", Label: "文字"}},
    }
}
```

| 声明 | 约束 |
| --- | --- |
| Type、Label、Prefix | 稳定类型、界面名称、新建 ID 前缀。复制时按类型重新生成 ID 与 UID。改 Label 不需改 Type。 |
| Widget | 对应原生 data-widget。可用种类以 [scene.NativeWidget](../scene/program.go) 为准。测试专用视图和读数通道不得用于产品控件。 |
| Children | 只有 box、button 允许声明可嵌套。单文本直接落为 label。group、component 属于逻辑树，展开时不增加承载对象。 |
| Root、Nested | 根层与子级的新建参数，宽高为正数，Style 使用 CSS 属性。只在创建时写入 YAML，加载旧文档不注入新默认值。 |
| Fields | Property 同时是 YAML 顶层键和原生路由属性，Label 用于属性面板。类型由 scene.FieldType 决定。Initial 只用于新建，Choices 由 scene.FieldChoices 提供，枚举值需与原生路由顺序一致。禁止重复和覆盖公共属性。 |

### 基础容器配置

图像控件及后续所有图像类控件必须保留共享基础容器配置。通过同一个 lowerWidget 和属性面板提供位置、宽高与适应内容、层级与根元素图层选择、背景、边框、圆角、阴影、内边距、透明度、显隐及动画、tap_action 和 hold_action。单元素直接映射原生对象，关闭子级布局和嵌套。不能通过额外包裹空白容器取得这些能力。使用已有资源 ID、缩放、定位和动图播放器入口，独立配置启动意图和播放使能，避免为单个控件创建计时器或资源缓存。新增时应验证动静图切换、停播首帧、使能恢复和多实例共享。

## 二、公共基础设施

编辑器基础字段和原始 YAML 共用同一份配置。已有 YAML 样式覆盖基础值时保留优先级和提示。网关使用 [editor.Lower](document.go) 展开逻辑树，再由 [compileScene](../styles.go) 统一编译动作、CSS、绑定和原生场景。预览与保存共用这条路径。客户端提交的原生指令不能作为可信输入。

| 能力 | 控件作者如何接入 | 统一处理边界 |
| --- | --- | --- |
| 动态绑定 | 在 Fields 声明 text、value、checked 或 disabled 中适用于该原生对象的属性。 | bindFields 构造 binding.Source，builder.bind 分配连续编号和 root 页锚点。引擎负责依赖、执行、类型和错误。禁止自行订阅、轮询、执行 JS 或分配路由编号。 |
| 显隐 | 使用 show_container、enterEffect、exitEffect、visibilityMode、visibilityGroup、enterDelay、exitDelay、staggerMs。 | 通过 visible 锚点进入[统一显隐驱动](visibility-design.md)。保持布局、分组和打断逻辑一致。不得直接写 hidden 或另开动画定时器。根元素共用 layer（bottom、main、top），子级随父级。兼容旧 top 布尔值，控件不得自行改挂图层。 |
| 动作 | 交互使用 tap_action、hold_action，hold_trigger_time 默认 500 ms。自动化使用 action。 | 通过 compileWidgetActions 和[统一调度器](../Actions.md)。最多并发 4 个任务，列表按序执行，遇错停止。不得直接调用服务、另建执行队列或重复判定长按。 |
| 触摸 | 普通点击和长按由动作掩码自动接入。新增拖动或原生输入通过 [touch_bind](../../linux/lvgl-hmi/touch_manager.inc) 与 [PreviewTouch.bind](../web/touch.js) 适配。 | 一次按下只归属一个控件。统一管理计时、位移、捕获和取消。控件负责视觉反馈、数值转换和提交。 |
| CSS | 通过全局 CSS、class、style 和 styles.container 表达样式，使用 var(--name) 引用变量。 | 交由 csslv.Compile 和 scene.CompileResources 校验、路由。优先复用已有 LVGL 原生属性和已获准的兼容实现。禁止单独解析 CSS 或静默丢弃不支持的效果。 |

示例控件的 YAML 可写成

```yaml
entity: panel.theme_current
text: |
  [[[
    return entity.state;
  ]]]
show_container: true
enterEffect: fade
style:
  color: var(--accent)
tap_action:
  action: none
```

预先在全局 CSS 的 :root 声明 --accent。text 也可换为静态字符串、`{entity: panel.theme_current}`、`{entity: light.desk, path: entity.attributes.friendly_name}` 或 `var(--title)`。省略 path 读取 entity.state。模板和实体结果须符合目标类型。text 接受字符串和可直接显示的数值、布尔标量，long_mode 为 label 专用静态枚举，value 为整数，checked 和 disabled 为布尔值。字段缺省时不创建绑定。显隐条件沿用专用条件语法。

字体与图片只使用[全局资源 ID](resources.md)。资源、动图、显隐和控件字段共用锚点编号入口。每个完整锚点只能有一个写入来源。浏览器预览用 textContent 呈现 text，value、checked 和 disabled 同步到 data 属性。新增有特殊外观或行为的控件需单独验证预览和实机的一致性。

### 触摸接入与回归

- 全局手势按按下时命中的控件和祖先链筛选。通用字段 `touch.gesture` 可取 `auto`、`block`、`allow`，最近的显式策略优先。仅控制全局滑动识别，保留控件原有动作。新增独占输入组件应在原生 swipe_ready 和预览 PreviewSwipes 同步声明。原生交互掩码的 32、64 位值分别表示阻止和允许，均不产生点击监听。
- 起点为已禁用的普通控件时，全局滑动交给最近可用的父级。按接收方匹配 `target`、`within` 和 `trigger.widget`，不携带禁用按键的 `trigger.button`。原起点的 `exclude`、显式 `block` 仍生效。输入框、键盘和弹窗边界保留拦截，启用的读写滑条仍独占拖动。手势过程中切换禁用状态会取消本次识别。

- 主场景与 Splash 共用 [touch_source.h](../../linux/lvgl-hmi/touch_source.h) 读取完整触摸帧。唤醒门控必须在分发前执行。LVGL 负责主场景坐标旋转和原生滚动，控件只在必要时转为自身局部坐标。
- 点击、长按、拖动共用 [touch.h](../../linux/lvgl-hmi/touch.h) 的状态机与场景事件循环。单轴拖动声明方向，越过阈值后取消长按。矩阵先发送按键快照再提交选中，保留 value_changed 的按下、松开和重复设置。键盘、输入框和遮罩通过原生事件适配，焦点与文本编辑继续使用原有接口。
- 预览使用 PreviewTouch.bind 的 begin、tap、hold、drag、release、finish 回调。finish 在正常结束和取消时均可能调用，只用于清理。预览会话或设备授权变化时不得提交旧操作。编辑态的拖拽、缩放和树操作走编辑器原有入口。
- 取消包括失去捕获、滚动接管、控件禁用或隐藏、弹窗切换及输入重置。验证取消后无额外提交，下一次独立按下可立即生效。实时写入已提交的值维持原有同步规则。禁止控件自行监听 evdev、另开长按定时器或逐帧发送原始轨迹。

## 三、特殊实现与性能边界

- 优先选择单个满足需求的原生对象。原生能力不足时，先记录最小复现、预期和实际差异、候选方案、额外对象数、内存与帧耗时风险、动态更新限制及回退方式。新增辅助对象、自绘、栅格化、有损转译、私有业务路径或特例优化前取得用户明确同意。
- 公共能力缺失时，先核对现有接口并说明影响范围。获准后在相应公共模块补齐接口和测试，控件仅声明需求。不得以测试场景、具体 ID 或特定数量为条件绕过通用路径。
- 保留 v4 的 ID、UID、组件命名空间、层级和对象数校验。配置迁移需提供旧文档样例和回退方法。不要把当前显示名、数组下标或原生对象指针当作持久标识。

## 四、提交前检查

- 以 [registry_test.go](registry_test.go) 为参考，覆盖注册冲突、未知类型、父子限制、空节点、静态和动态源、类型错误、CSS、显隐与动作路由。测试专用定义只放在测试中。新增产品控件时更新浏览器测试的目录预期。
- 在项目根目录执行以下回归。浏览器集成需配置项目的 Chromium、Playwright 和资源导入工具，确认 TestEditorBrowser 与 TestResourcePipeline 实际运行。

```sh
go vet ./...
go test ./...
go test -race ./backend/editor/...
sh tests/editor.sh
sh tests/p6/check.sh
sh tests/actions/check.sh
```

- 检查空画布、创建和复制、嵌套与换父级、撤销、YAML 往返、保存重载、预览和错误提示。内容不可解析成可执行 HTML。旧控件无语义变更时对比同一输入生成的原生场景。
- 涉及渲染或交互成本时，按本轮授权另建实机测试副本，和既有基线比较帧耗时、漏 vblank、输入首帧与内存。未经授权不安装、不改实机服务、不重启。

## 五、回滚
