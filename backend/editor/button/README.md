# 独立按钮 button

[静态 SVG 着色](../image/README.md#静态单色-svg-着色)使用 `styles.image.default.image-color`，按下和选中时可以分别在 `styles.image.pressed`、`styles.image.checked` 中覆盖。

在编辑器中添加「按钮」。配置对应[按钮矩阵](../buttonmatrix/README.md)里的一个键，保存时生成一个只有一个键的原生 `lv_buttonmatrix`。一张图像、最多四段文本和一条线均在键内绘制，不创建子控件。按钮的 width 和 height 指定控件尺寸，也可使用 fitWidth、fitHeight。

图像、四个文本槽和线条可直接在各自状态下配置背景、边框、圆角、内距、外阴影和尺寸。例如 `styles.text3.default` 可写 `{background-color: red, padding: 4px 8px, border-radius: 8px}`。详见[键内元素的容器样式](../buttonmatrix/README.md#键内元素的容器样式)。

## Grid 示例

将 still 换成资源管理里已声明的图像 ID。

```yaml
width: 220
height: 84
checkable: true
checked: false
image: {src: still, width: 32, height: 32}
text: 运行时长
text2: {entity: panel.runtime}
text3: 秒
text4: '>'
layout_item: {image: icon, text: title, text2: value, text3: unit, text4: arrow}
styles:
  layout:
    display: grid
    grid-template-columns: 48px 1fr 36px
    grid-template-rows: 1fr 1fr
    grid-template-areas: '"icon title arrow" "icon value unit"'
  container:
    default: {background-color: '#334155', border-radius: 12px, padding: 6px}
    checked: {background-color: '#2563eb'}
    pressed: {background-color: '#475569'}
    disabled: {background-color: '#64748b'}
  image:
    pressed: {opacity: 0.5}
  text:
    default: {justify-self: start, color: '#ffffff'}
  text4:
    default: {justify-self: center, color: '#ffffff'}
  text3:
    default: {font-size: 14px, color: '#94a3b8'}
  text2:
    default: {justify-self: start, color: '#cbd5e1'}
    checked: {color: '#ffffff'}
```

## 键内线条

在顶层写 `line: {direction: vertical, length: 28}`，在 `styles.line.default` 配置 `stroke`、`stroke-width` 和 `stroke-linecap`。按钮用 `styles.layout` 布局，`layout_item.line` 设置网格区域或排序。也支持 `line.points`，详见[键内线条](../buttonmatrix/README.md#键内线条)。

## Flex 示例

默认使用水平 Flex 居中，间距 8px。order 相同时按 image、text、text2、text3、text4、line 排列。切换布局时移除 Grid 专属的区域引用和 justify-self。

```yaml
text: 运行时长
text2: {entity: panel.runtime}
layout_item:
  text2: {order: -1}
styles:
  layout: {display: flex, flex-direction: column, gap: 4px}
  text2:
    default: {color: '#2563eb'}
```

## 状态与动作

七组样式均支持 default、pressed、checked、disabled、focused、focus_key、edited、checked_pressed、checked_disabled。图像可另用 image.states 配置 checked、pressed、disabled 资源，并通过 image.animation 控制动图。

checkable 开启后点击可切换选中。静态 checked 用于初始化，动态 checked 由数据源驱动，需通过动作写回实体。text、text2、text3、text4 可独立使用实体、JS 模板或 CSS 变量。可跳过中间槽位直接配置 text4。只显示图像时省略文本字段。

动态绑定 `checked` 时，只需在顶层填写 `sync_timeout: 3000` 即可开启[乐观更新](../buttonmatrix/README.md#乐观更新)。点击后先切换选中样式，超时未确认就回到最近的回读值。显式 `optimistic: false` 优先。两个字段都省略时等待数据源确认。

点击和长按使用 tap_action、hold_action、hold_trigger_time（默认 500 ms）。也可单独使用 value_changed_action。动作模板中的 trigger.button.id 为控件 ID。整体显隐使用 show_container。无需填写 rows、styles.items 或 one_checked。
