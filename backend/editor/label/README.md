# 文本控件 label

文字颜色、字号、字重、字间距和对齐支持 [CSS 变量和 JS 模板](../dynamic-styles.md)。模板使用控件顶层 entity。

容器树中选择「文本」，点「＋ 新增」在根层创建，也可选中空白容器后点「＋ 子级」。每条文本对应一个原生 lv_label，不创建额外父对象。控件不能包含子元素。

## 公共属性

文本可直接设置位置、宽高、适应内容、背景、内边距、边框、圆角、阴影、透明度和层级。可以作为父级 Flex 或 Grid 的子项。根元素可选 bottom、main、top 图层。支持 show_container、显隐动画和分组调度，支持 tap_action、hold_action 和 hold_trigger_time。布局子级的设置仅在允许嵌套的控件上显示。

固定高度的文本使用 `styles.container.align-content: center` 垂直居中，`styles.text.text-align` 控制水平方向。单行文字的字体行高超过可用高度时，行框仍然居中。若可用高度小于可见字形，仍需增加高度或减小字号。多行文字超高时从首行开始显示。

## 内容和字体

属性面板的「数据源」可选静态文本、实体、JS 模板和 CSS 变量。静态文本可直接回车换行，保留空格，按纯文本显示。以下例子可粘贴到文本控件的 YAML 页。请先在资源管理中注册字体 ID body_font，或删去 font-family 和 font-size 两行以使用继承字体。

```yaml
name: 主题提示
width: 240
height: 40
text: {entity: panel.theme_current}
long_mode: dots
styles:
  text:
    font-family: body_font
    font-size: 24px
    font-weight: 600
    color: '#ffffff'
    text-align: center
    letter-spacing: 1px
  container:
    background-color: '#263144'
    padding: 4px
    border-radius: 8px
```

其他数据源只需替换相应字段，每次保留一个 text。

```yaml
text: |-
  第一行
  第二行
```

```yaml
text: {entity: light.desk, path: entity.attributes.brightness}
```

```yaml
entity: panel.theme_current
text: |-
  [[[
    return "当前主题 " + entity.state;
  ]]]
```

```yaml
text: var(--room-title, 客厅)
```

- 省略 path 时读取 entity.state。数值和布尔值直接转为文本。需要单位、精度、时间格式或对象展开时在模板中显式转换。结果最多 4096 个 UTF-8 字节。以 `[[[` 或 `var(` 开头的值按动态表达式解释。
- 字体只接受[全局资源](../resources.md)的字体 ID。没有可用字形时请检查主字体和回退字体的覆盖范围。styles.text.font-family 支持资源 ID、实体映射、JS 模板和 CSS 变量。
- styles.text.text-align 支持 auto、left、center、right，控制水平方向。省略时继承。文本滚动期间的起点由 LVGL 决定。

## 样式分组

- `styles.text` 管理文字颜色、字体、字号、字间距、水平对齐和文字装饰。文字内容 `text` 与原生长文本行为 `long_mode` 保留在顶层。
- `styles.container` 管理背景、边框、内外边距、阴影、圆角、整体透明度和布局子项等。背景图使用 `background-image`、`background-size` 和 `background-position`。两个分组都作用于同一个原生 Label。
- `styles.text.font-weight` 支持 normal（400）、bold（700）、1～1000 的整数和 CSS 变量。板端通过 LVGL FreeType 使用可变字体的 wght 轴，固定字重字体请直接引用对应字重资源。
- 兼容旧 `style.text`、`style.container` 和平铺字段。文本同名属性优先采用 `styles.text`。属性面板第一次修改样式时把旧字段合并进新分组，重新序列化可能改变排版或移除注释。只读、修改内容和直接保存原 YAML 均不触发迁移。

## 长文本

| long_mode | 原生模式 | 使用建议 |
| --- | --- | --- |
| wrap | 自动换行，默认值 | 限制宽度，启用 fitHeight 可随行数增高。固定高度时超出部分不可见。 |
| dots | 末尾省略号 | 限制宽高，留足一行及省略号的空间。 |
| scroll | 往返滚动 | 限制宽度，短文本保持静止。 |
| scroll_circular | 循环滚动 | 适合持续展示较长的单行信息。 |
| clip | 直接裁剪 | 超出区域不显示。 |

long_mode 是保存时确定的选项，文本变化由 LVGL 重新计算溢出。启用 fitWidth 会让文本横向扩展，可能无法触发滚动。浏览器使用 HTML 和 CSS 预览，字形度量、断行位置、省略号、滚动速度和间隔可能与 LVGL 不同。板端由原生 label 处理，无额外滚动定时器。
