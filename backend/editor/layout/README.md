# 统一布局

在父容器的「子元素布局」中选择模式。布局参数写在父容器，子项位置和对齐写在各自的 YAML。空白容器允许嵌套。文本、图像和按钮矩阵可以作为布局子项。矩阵内部的按键继续由原生控件管理。

## 定位优先级

- 未配置 layoutMode 时使用 absolute。x、y 以父容器内容区左上角为原点，单轴缺省为 0。支持像素、整数百分比及 `calc(50% - 8px)`。百分比以父级内容区尺寸为基准。
- flex、grid 内新增子项默认不写 x 和 y。任何一个显式坐标（包括 0）、style.left、style.top 或 position: absolute 都会让该子项退出排布，不占网格。板端使用 LV_OBJ_FLAG_IGNORE_LAYOUT，仍跟随父容器滚动和裁剪。
- 画布普通拖动自动项可调整排布。按住 Alt 再拖动写入 x、y，保留原有单元格配置。点击「恢复自动排布」清除坐标和行内定位覆盖，重新启用单元格配置。只调整尺寸不改变排布。根层和绝对元素按 z 排序。自动项按 layout_item.order 从小到大排列，默认 0，同值按容器树顺序。绝对项绘制在自动项后面。
- 结构配置写在 layoutMode、layout、layout_item 或对应的行内 CSS。styles.container 高于 style，显式行内样式高于基础字段。画布拖动和属性栏修改坐标会同步已有的行内 left、top。命名网格支持全局 CSS 选择器。建议用 ID 或 class 匹配，结构选择器在展开组件后的文档顺序上匹配。

## 可视化操作

选中布局容器或其子控件，在画布上方切换「布局辅助线」。开关保存在浏览器本地。辅助线独立于场景，预览和板端都不显示。关闭常驻辅助线后，拖动期间仍提示目标位置。画布下方显示间距、方向或网格容量，并提示溢出与重叠。

- Flex 按自动项的排布顺序标号，末行剩余空间显示加号。拖动时看插入线，松手后同步修改容器树和排布顺序。反向模式按 LVGL 从最后一个子项开始排布。启用预设行列后，可以关闭「紧凑补位」来保留空格。
- Grid 显示行、列编号和命名区域。拖到空格后按格定位，拖到命名区域采用区域名。同一 Grid 内拖到独立已占格上可交换两项的占位。跨父级移动需要空位。目标与多个控件重叠、超出轨道或位于间距内时不提交。固定行列的网格满格时先扩展轨道或释放已有格。画布换格会同步同级控件的树顺序。容器树内调整同级顺序时会重新分配已有的指定格，自动项继续按顺序填空。
- 可以从容器树拖动控件到画布中的 Flex 或 Grid，也可以直接在画布中跨容器拖动。拖动时按 Esc 取消。绝对定位子项以橙色标记。启用 Flex 预设后，拖入槽位会清除绝对坐标，按住 Alt 拖动可自由定位。其他布局下，同一父级内的绝对项继续按坐标移动。使用「布局定位」切换回自动排布。跨父级进入布局会清除原有坐标和指定格。
- 子项的「布局定位」可调整四边外距，支持负值。对应 CSS 声明优先。Grid 的行列与命名区域互斥，属性面板会在切换时清理另一种写法。指定区域的跨度由父容器定义。使用「清除指定格」恢复按顺序自动填充。

## Flex

```yaml
layoutMode: flex
layout:
  direction: row
  wrap: wrap
  gap: 8
  column_gap: 12
  justify_content: start
  align_items: center
  align_content: start
```

使用 LVGL Flex。方向支持 row、column 和各自的 -reverse，换行支持 wrap、nowrap。justify_content 和 align_content 可选 start、center、end、space-between、space-around、space-evenly。align_items 可选 start、center、end。数值间距按像素处理，row_gap、column_gap 优先于同层 gap。

### Flex 预设槽位

在空白容器或弹窗的「子元素布局」中选择 Flex，填写「预设行数」「预设列数」。例如每行最多 3 个，共 2 行。

```yaml
layoutMode: flex
layout:
  slots:
    rows: 2
    columns: 3
  direction: row
  gap: 8
```

| 预设 | 排布 |
| --- | --- |
| 两项都填 | 按行数 × 列数限制自动项总数。默认逐行填充，`direction: column` 时逐列填充 |
| 只填 `columns: 3` | 每行 3 个，第 4 个从下一行开始，向下扩展 |
| 只填 `rows: 2` | 每列 2 个，第 3 个从下一列开始，向右扩展 |
| 两项均留空或为 0 | 沿用普通 Flex 的 `wrap` 设置 |

- 每个预设值为 1～64 的整数。单轴预设保留方向的 `-reverse` 选项。自动扩展增加排布的行或列，容器的尺寸与滚动仍由原有设置控制。
### 紧凑补位

`layout.slots.compact` 默认为 `true`。已有配置继续使用原生 Flex。

- 从画布或容器树把控件拖到编号槽位，按该位置插入。已有 A、B、C、D，拖 A 到第 6 槽，得到 B、C、D、A。提示栏显示「第 6 槽 → 第 4 位」。同排其他项自动补位，无需手动维护槽号。
- 已占槽位的辅助线和拖放范围跟随子控件实际边界，包含尺寸、外距、间距、对齐和 `flex_grow` 对位置与大小的影响。空槽参考邻近控件和上一行或列估算，空间不足时显示窄条插入区。尚无自动项时按行列均分辅助线。新控件落位后按实际尺寸重新排布。启用预设时按数量换行，尺寸超出可用空间会溢出。
- 板端使用原生 LVGL Flex 换行标记，不增加占位对象。绝对定位项不计入容量。运行时隐藏的控件在隐藏期间不占位置，重新显示时按原顺序插回。因此固定容量校验会计入所有可能显示的自动项。

### 保留空槽

在父容器的「子元素布局」中设定预设行数或列数，取消勾选「紧凑补位」。两轴均未预设时该选项不生效。

```yaml
width: 340
height: 170
layoutMode: flex
layout:
  slots:
    rows: 2
    columns: 3
    compact: false
  direction: row
  gap: 10
  justify_content: center
  align_items: center
style:
  padding: 10px
```

上例为两行三列，扣除内边距与间距后每格为 100 × 70。只有 A、B、C 三个控件时，把 C 拖到右下角，A、B 仍在左上两格，第 3～5 格留空。选中子控件也可以在「布局定位」填写槽位行、列，从 1 开始。以下子项直接放入第 2 行第 3 列。

```yaml
width: 60
height: 30
layout_item:
  grid_row: 2
  grid_column: 3
```

#### 跨行和跨列

选中子控件，在「布局定位 · Flex 固定槽位」填写起始行列，再设置「跨行」「跨列」。子项沿用 Grid 语法，`1 / span 2` 与 `1 / 3` 等价。例如在上面的父容器中，让 A 占第一行前两格，让 B 占第三列上下两格，分别设置以下子控件。

```yaml
# A，拉伸到 210 × 70，包含格间距
layout_item:
  grid_row: 1
  grid_column: 1 / span 2
  justify_self: stretch
  align_self: stretch
```

```yaml
# B，拉伸到 100 × 150
layout_item:
  grid_row: 1 / span 2
  grid_column: 3
  justify_self: stretch
  align_self: stretch
```

- 跨度决定占用的格子。只有设为 `stretch` 的轴拉伸到整个占位区域。无论排布方向，行始终沿上下方向，列始终沿左右方向。
- 同容器拖动保留各自的跨度。拖到已占格会尝试交换起点，交换后两项均须放得下、互不重叠且不挤占其他项。跨容器拖入固定槽位须有连续空位。拖放会把同级控件的位置写入 YAML，重载或隐藏相邻控件时仍保留指定格。
- 未指定的控件依顺序填入空位并跳过已占用区域。「清除指定格」同时移除跨度，恢复单格自动分配。只设列数时可以往下扩行，只设行数时可以往右扩列，每轴至多 64 格。重复占位、越界或剩余空间不足会提示错误。
- 固定模式使用原生 LVGL Grid，无占位对象。辅助线标出整格，控件保留自身宽高。父级 `justify_content` 和 `align_items` 分别控制槽内主轴、交叉轴对齐，支持 `start`、`center` 和 `end`。子级可用 `layout_item.justify_self`、`align_self` 单独覆盖水平和垂直对齐。固定模式不使用 Flex 的 `flex_grow` 和 `align_content`。适应内容的轴按原生内容轨计算，空轨可能收缩。
- 父容器在某方向有明确尺寸且对应的列宽或行高留空时，按该方向的子控件尺寸分配空间。扣除内距和间距后先尝试均分，某列或某行的下限大于均分值时优先满足该下限，其余列或行继续均分剩余空间。两个方向独立生效。
- 每列取可见单列控件的最大外宽，每行取可见单行控件的最大外高，含对应方向的外距。绝对定位控件不参与测量，跨格或 `stretch` 只在对应方向排除。例如跨三列、占一行的标题可撑高所在行，不会撑宽三列。隐藏或调整子控件尺寸后重新分配。
- 例如宽 421px、左右各 10px 内距、无列距时，列内控件宽 84、218、99px 会得到 84、218、99px 三列。父容器宽度改为 520px 后为 141、218、141px。同一列多行取最大外宽。总需求超过可用宽度时保留控件尺寸，超出部分遵循父容器的 `overflow_x`。如需强制等宽，可指定 `column_width: 1fr`。
- 例如高 393px、上下各 10px 内距、无行距、预设 9 行。第一行标题高 70px，第二至四行各有一个 40px 高的控件，其余行留空时，前四行分别占 70、40、40、40px，其余五行均分剩下的 183px。总高度不足时按 `overflow_y` 处理。需要强制等高时使用 `row_height: 1fr`。
- 重新启用紧凑补位后，按 Flex 顺序排布，忽略已存的槽位行列及固定尺寸。绝对定位控件始终不占槽。

#### 混合列宽和行高

在「子元素布局」中预设行数或列数、关闭「紧凑补位」，即可在列宽和行高里混用像素、`fr` 和 `auto`。

```yaml
width: 421
height: 240
styles:
  container:
    padding: 10px
layoutMode: flex
layout:
  slots:
    compact: false
    columns: 3
    rows: 3
    column_width: [84, 1fr, 99]
    row_height: [auto, 1fr, 2fr]
  row_gap: 5
  justify_content: center
  align_items: center
```

- `84` 或 `84px` 表示固定 84 像素。列宽与行高的像素值均为 1～1000000 的整数。
- `auto` 取该列最宽或该行最高的可见子控件尺寸，不计外距。在对应方向跨格的控件和绝对定位控件不参与测量。空轨可收缩至 0。建议用有自身尺寸的控件撑开内容轨。
- `1fr`～`99fr` 按整数权重分配扣除内距、间距、固定尺寸与内容尺寸后的剩余空间。该方向应给父容器明确尺寸。上例的三列宽度为 84、218、99px。第一行内容高 30px 时，后两行分别高 60、120px。
- 单值重复用于全部行或列，例如 `column_width: 1fr` 强制等分列宽，`row_height: 40` 固定每行 40px。多值数量须与预设行数或列数相同。YAML 支持数组，属性面板和 YAML 均可输入空格或逗号分隔的文本，例如 `84 1fr 99`。自动扩展方向只能填单值。
- 留空时按上述下限规则自动分配列宽或行高。显式 `auto` 只取内容尺寸，不会自动分摊余量。没有 `fr` 时，多余空间留在右侧或底部。
- 槽位尺寸和子控件尺寸独立。过宽的控件可能越过槽位边界。需要随槽位伸缩时，在子控件的 `layout_item` 中设置 `justify_self: stretch` 或 `align_self: stretch`。

### Flex 子项示例

```yaml
height: 32
layout_item:
  order: 2
  flex_grow: 1
  margin_top: 2
  margin_right: 0
  margin_bottom: 2
  margin_left: 0
```

`flex_grow` 为 0～255 的整数。0 使用自身尺寸，大于 0 时由 LVGL 按权重分配主轴剩余空间。固定间隔优先用父容器 gap。外距和权重字段仅在自动排布下生效。Grid 忽略 `flex_grow`。单个子项的交叉轴独立对齐使用 Grid，Flex 由父级 `align_items` 统一控制。

## Grid

父容器示例

```yaml
width: 420
height: 200
layoutMode: grid
layout:
  columns: 64px 1fr 2fr
  rows: auto 1fr
  gap: 8
style:
  padding: 12px
```

子项示例

```yaml
height: 38
layout_item:
  grid_column: 2 / span 2
  grid_row: 1
  justify_self: stretch
  align_self: center
```

- columns、rows 支持轨道数、px、1～99 的整数 fr 权重、auto 和单轨重复表达式如 `repeat(3, 1fr)`。每轴最多 64 轨。数字 3 生成三条等分轨，适应内容的轴生成三条 auto。0 或省略表示推算，双轴省略时默认从一列开始。auto 轨依据原生单格内容尺寸计算。
- 行列从 1 起，`2 / 4` 与 `2 / span 2` 等价。先预留行列都指定的子项，再放置单轴指定和全自动子项。按行从左到右填空。重叠、越界和固定容量不足会得到错误。需要叠加的元素请填写绝对坐标。
- justify_self、align_self 支持 start、center、end、stretch，默认 start。stretch 按单元格拉伸，覆盖对应轴尺寸。[矩阵键内图文](../buttonmatrix/README.md) 使用同一套定位和占位规则，内容保留固有尺寸，不支持 stretch。

## CSS 命名区域

父容器的 YAML 可以直接使用 CSS 属性。每行保留引号，多行使用 YAML 的块标量，单行可写 `grid-template-areas: '"icon title"'`。

```yaml
style:
  display: grid
  grid-template-columns: 64px 1fr
  grid-template-rows: 40px 40px
  grid-template-areas: |
    "icon title"
    "icon value"
  gap: 8px
```

图像子项可按下例配置。另两个文本子项分别设置 `grid-area: title` 和 `grid-area: value`。

```yaml
width: 48
height: 48
style:
  grid-area: icon
  justify-self: center
  align-self: center
```

同样可以在全局 CSS 使用选择器。下例假设父容器的 YAML 有 `class: card`，子控件 ID 为 symbol、heading、reading。

```css
.card {
  display: grid;
  grid-template-columns: 64px 1fr;
  grid-template-rows: 40px 40px;
  grid-template-areas:
    "icon title"
    "icon value";
  gap: 8px;
}
.card > #symbol { grid-area: icon; }
.card > #heading { grid-area: title; }
.card > #reading { grid-area: value; }
```

- 属性面板选择 grid 后在「命名区域」输入带引号的行，子项「网格区域名」只填名称。拖动后区域名仍保留，恢复自动排布后重新生效。
- 同一名字须构成连续矩形，名称区分大小写，以空格分隔。用 `.` 表示未命名的格，可供自动排布。行宽必须一致。未指定轨道时根据区域推算轨道数，默认等分，适应内容的轴用 auto。显式轨道不能少于模板所需数量。
- 每个区域只放一个自动排布子项。多个内容共用一个区域时，可用空白容器嵌套。命名区域与显式行列二选一。仅支持静态区域名，不支持 grid-area 斜线简写、动态变量或状态切换模板。编译后为 LVGL 原生行列与跨度，保留原始 YAML 和 CSS 供编辑。

## 接入与测试

`layout.ResolveItem` 供虚拟图文和场景对象共用，读取 order、行列、区域及对齐。`layout.ResolveBox` 处理当前节点定位、尺寸和场景参数。传入已合并的独立样式映射，`layout.New` 生成子布局计划。递归展开逻辑分组，按 `layout.Compare` 稳定排序，再调用 `Plan.Place`。返回切片与输入等长，绝对项为零值 Cell。通过 Cell.CSS 和统一 CSS 转译输出原生样式，Web 读取同一份排布结果。布局变更由 LVGL 自身重排，不需要逐帧计算或额外容器。

`go test ./backend/editor/layout ./backend/csslv` 检查轨道、定位和占位。`sh tests/editor.sh` 运行离屏 LVGL 几何断言。tests/editor.mjs 覆盖属性、拖动和恢复。使用行列数的旧写法请改为 grid。
