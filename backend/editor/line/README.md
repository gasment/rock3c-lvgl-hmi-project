# 折线 line

在容器树选择「折线」。每个节点对应一个原生 `lv_line`，不允许嵌套。默认尺寸 120 × 60，坐标相对控件左上角，向右、向下为正。N 个点依次连接成 N−1 段，不自动闭合。可在属性栏追加、插入和删除点。调整控件宽高不会缩放点坐标。

单像素分割线只需两个点。水平段的奇数线宽向下对齐半像素，垂直段向右对齐半像素。偶数线宽和斜线保留原坐标。圆头可能延伸到端点外，齐平端点用 butt。预览请按 100% 比例检查。

```yaml
width: 710
height: 3
points: [{x: 0, y: 1}, {x: 710, y: 1}]
styles:
  line: {stroke: 'var(--line-color)', stroke-width: 1px, stroke-linecap: butt}
  container: {background: transparent}
```

```yaml
name: 折线
width: 120
height: 60
points:
  - {x: 4, y: 48}
  - {x: 40, y: 12}
  - {x: 80, y: 42}
  - {x: 116, y: 6}
styles:
  line:
    stroke: 'var(--accent, #62d367)'
    stroke-width: 3px
    stroke-linecap: round
  container:
    background: transparent
```

- `points` 至少两项，每项必须同时提供 `x` 和 `y`。每点消耗两个路由，整个场景共享 32768 个静态、4096 个动态路由及场景大小限制。静态坐标为 -32768 至 32767 的整数像素。动态值按整数求值，超出该范围时截到边界。属性栏可编辑静态坐标，在 YAML 中可将单个坐标改为实体、模板或数值 CSS 变量，例如 `y: '[[[ return Number(states["panel.backlight"]?.state === "on") * 30 + 5; ]]]'`。
- `stroke` 支持颜色和透明度，`stroke-width` 使用像素长度，均支持 CSS 变量。`stroke-linecap` 取 `butt` 或 `round`，映射到 LVGL 的线段端点圆角。
- `fitWidth` 和 `fitHeight` 沿用 LVGL 自尺寸规则，以对应轴最大正坐标为内容尺寸，不额外预留半线宽。负坐标和超出父级的部分可能被裁剪。
- 定位、图层、显隐、动画、点击和长按沿用基础控件接口。交互命中区域是控件矩形。
