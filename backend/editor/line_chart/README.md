# 折线图 line_chart

在布局编辑器选择「折线图」。属性面板提供槽位、量程、间距、模板变量和基础样式，容器 YAML 可直接填写[旧 Qt 折线图示例](../../testdata/line-chart.md)。旧文档三份配置已纳入 [Go 集成测试](../../line_chart_test.go)。使用其中的温度对比示例前，需要在全局资源中注册字体 ID `ha_light`。

## 可直接预览的双线示例

```yaml
name: 温度趋势
width: 560
height: 220
min: 10
max: 35
layout: {gap: auto}
show_name: true
show_state: true
styles:
  container: {background: 'var(--container-bg, #ffffff)', padding: 26px, border-radius: 18px}
  x_axis: {width: 1px, color: '#94a3b8'}
  line:
    width: 3px
    line_1: {color: '#247ade'}
    line_3: {color: '#de7724'}
  point: {size: 8px, border-width: 1px, border-color: white}
  name: {color: 'var(--string-color, #475569)', font-size: 16px}
  state: {color: 'var(--string-color, #334155)', font-size: 15px}
points:
  - {name: '08:00', value: 23.3, value_line_3: 15.8}
  - name: '10:00'
    value: 25.6
    value_line_3: 17
    state_display_line_1: '[[[ return variables.point_value.toFixed(1) + " °C"; ]]]'
    styles:
      line_1: {width: 5px}
      point_line_1: {size: 12px}
      state_line_1: {color: '#247ade', transform: translateY(-3px)}
  - {name: '12:00', value: 27.8, value_line_3: null}
  - {name: '14:00', value: 26.1, value_line_3: 18.8}
  - {name: '16:00', value: 24.8, value_line_3: 17.2}
```

## 从实体属性取数

以下示例假定实体的 `attributes.detail` 为按时间排序的数组，每项有 `date` 和 `value`。请替换为实际实体和属性。图表只显示配置给它的数据，历史记录由数据源提供。

```yaml
name: 最近三次采样
entity: sensor.daily_readings
range:
  padding_top: 15%
  padding_bottom: 15%
  step: 5
variables: {unit: kWh}
show_state: true
styles:
  container: {padding: 32px}
  point:
    color: '[[[ return variables.point_value > 20 ? "#e98244" : "#247ade"; ]]]'
points:
  - &sample
    name: '[[[ return entity?.attributes?.detail?.at(variables.point_index - 3)?.date ?? ""; ]]]'
    value: '[[[ return entity?.attributes?.detail?.at(variables.point_index - 3)?.value ?? null; ]]]'
    state_display: '[[[ return variables.point_value == null ? "" : variables.point_value.toFixed(1) + " " + variables.unit; ]]]'
  - *sample
  - *sample
```

## 纵轴自动量程

编辑器在「纵轴量程」中提供上下限、上方留白、下方留白和取整步长。省略 `range` 时沿用原有量程。三项均可独立配置，支持静态值、CSS 变量和 JS 模板。

- `range.padding_top` 和 `range.padding_bottom` 默认为 0。百分比按留白前的纵轴跨度计算，两侧使用相同跨度。纯数字使用数据单位，例如 `2` 表示向外增加 2。留白不能为负数，容器的像素内距仍由 `styles.container.padding` 控制。
- `range.step` 为正数，可用小数，如 `0.5`。留白后，自动下限向下取整，自动上限向上取整，到以 0 为基准的步长倍数。省略或清空则不取整。步长只影响范围，端点数值和读数精度保持不变。
- `min` 或 `max` 指定的边界不参与留白和取整。只固定一侧时，先将固定值代入范围，再对自动侧计算留白。全空且无手动边界时保留 0～1。所有数值相同时，沿用原有算法先向上扩展数值绝对值的 10%（至少 1），再计算留白和步长。

例如两条线的数值合计覆盖 12.13～21.42，上下各留 15% 后范围为 10.7365～22.8135，以步长 5 向外取整得到 10～25。

## 字段与覆盖顺序

- `point_count` 范围为 1～128，默认取非空 `points` 的长度，未提供数据时为 7。未填满的槽位补空。各线共用等距横轴，`layout.gap` 支持自动平分或居中的固定像素间距。
- `min`、`max` 可分别省略，按所有有效读数计算。固定边界需满足下限小于上限。超出量程时位置限制在边界，读数保留原值。无数据默认 0 到 1。
- `value` 是 `value_line_1` 的简写，显式编号优先。支持最多 16 条线，编号取正安全整数，允许跳号。保留空槽、`null`、空串、不可用或非数值结果会断开此线两侧的线段。零值有效。孤立点仍显示。
- `name` 是整个槽位的名称。`show_name` 默认开启，`show_state` 默认关闭。显示开关优先使用点内编号字段 `show_state_line_N`，其次为槽位通用字段，最后取全局值。读数依次选用 `state_display_line_N`、`state_display`、数值本身。
- 线样式从低到高为 `styles.line`、`styles.line.line_N`、点内 `styles.line`、点内 `styles.line.line_N`、点内 `styles.line_N`。每段使用左端点样式。圆点和读数依次使用全局、点内、点内编号样式。映射列表后项覆盖前项。
- `line` 和 `x_axis` 支持 color、width、opacity。`point` 支持 color、size、opacity、border-width、border-color。点颜色默认继承折线。线宽或直径设为 0 可分别关闭。
- `name` 和 `state` 支持 font 或 font-family（资源 ID）、font-size、font-weight、font-style、letter-spacing、color、opacity、margin-left、margin-right、margin-top 及 translate 位移。读数重叠时可单独移动或隐藏。`extra_styles` 仅对浏览器图表生效，可使用 `.chart-text`、`.chart-name`、`.chart-state`。
- 模板按统一绑定模块执行。`binding` 优先于 `entity`。`variables.point_index` 从 0 开始，`variables.line_index` 是实际编号，`variables.point_value` 是本次已求出的数值或 null。名称模板取编号最小的一条线。全图模板使用顶层变量。支持 CSS 变量与模板返回的变量引用。
- 整图沿用公共定位、图层、显隐、动效和交互。用 `show_container` 或 `container_show` 设置条件。修改数据只刷新图表，不启动额外动效或轮询。多图和复杂动态样式共享现有场景限制，每个场景最多 4096 个动态锚点和 32768 个静态锚点。

## 在父容器内定位

`styles.flex_item.order` 可用于 Flex、Grid 自动排布。旧 Qt 的二维槽位对齐通过现有 Grid 实现。图表不填写 `x` 和 `y`，父空白容器设置 `layoutMode: grid` 和 `layout: {columns: 2}`，即可在图表使用 `styles.flex_item` 下的 `justify-self`、`align-self`。显式坐标优先。原生 Flex 只能用父级 `layout.align_items` 统一控制交叉轴，自动排布时填写旧版单项对齐会收到提示。

## 实现与回退

一个原生 `lv_chart` 持有全部序列，使用 scatter 模式指定横轴位置并保留线段索引。绘制事件在同一对象内设置逐段画笔，补画轴线、圆点、文字和超出固定间距边界的线段。图表不会为点位增加子控件。浏览器复用 Qt 几何计算，接收相同的后台求值结果。像素尺寸按 LVGL 整数像素处理，字体度量与浏览器可能存在差异。

回退旧程序前先导出布局，在副本中移除新增的 `line_chart` 节点和关联动作，或恢复迁移前的布局。原有 `line` 折线和历史原生 chart 场景保持独立。
