# 动态按钮矩阵

滚动条使用顶层 `show_scrollbar` 与 `styles.scrollbar`，详见[通用滚动条配置](../README.md#滚动条)。关闭显示仍可滑动。

控件顶层可配置 `reset_on_hide: true`，默认关闭。矩阵自身或上级容器隐藏、所在弹窗关闭时清除本地勾选，包括静态初始勾选。再次显示时不重新套用初始值。由实体、变量或模板控制的勾选继续跟随绑定。重置不触发动作或选中动画，不修改 CSS 变量。编辑器容器树临时隐藏不触发重置。

在编辑器新增“动态按钮矩阵”（`dynamic_buttonmatrix`）。内部滚动视口承载单个原生 LVGL 按钮矩阵，每行一个键，按数组顺序或对象键名自然排序加载。

- 顶层 `capacity` 是「数据容量」，允许 1～64 的整数，省略时沿用 64。按容量预留按键、动作和逐行绑定，超过容量的项不显示。明确最多有 8 项的列表可设 `capacity: 8` 以减少场景大小和内存占用。行模板仍可通过 `list` 读取原始完整数据。
- `row_height` 固定行高，单位为像素，允许 1～4096，新建控件默认 56。行间距单独计入内容高度。数据少时保持行高并在底部留白。
- 清空行高后，`max_rows` 决定可视行数，允许 1～64，缺省 32。行数少时均分高度，超出部分纵向滚动。例如 `capacity: 8` 配合 `max_rows: 4` 可在 4 行视口内滚动浏览最多 8 项。
- `overflow_y` 支持 auto（默认，超出后滚动）、scroll（常显滚动条）、hidden（裁剪且不滚动）。X 轴始终关闭。需要固定视口时关闭适应内容高度。
- 可滚动模式下原生 VALUE_CHANGED 在松开时触发，禁用长按重复。滚动开始后取消当前按压。更新旧版布局后需重新保存布局，以生成含视口参数的新场景。

图标颜色通过 `styles.items.image.default.image-color` 设置。支持 `item`、`key`、`index` 和 `list`，见[按键图标着色](../buttonmatrix/README.md#按键图标着色)。

## Wi-Fi 选取

```yaml
entity: panel.wifi_scan
items_path: entity.attributes.networks
empty_text: |
  [[[
    if (entity?.state === "scanning") return "正在扫描…";
    if (entity?.state === "error") return "扫描失败，请重试";
    return "暂无可用网络";
  ]]]
row_height: 44
overflow_y: auto
width: 380
height: 400
one_checked: true
common_row:
  text: '[[[ return item.ssid; ]]]'
  text2: '[[[ return item.signal + "%"; ]]]'
  checkable: true
  tap_action:
    - action: set_css_variable
      variable: --wifi-ssid
      value: '[[[ return trigger.button.text; ]]]'
    - action: set_css_variable
      variable: --wifi-index
      value: '[[[ return String(trigger.button.index); ]]]'
styles:
  empty:
    color: 'var(--string-color, #94a3b8)'
    font-size: 18px
    text-align: center
    align-content: center
  container:
    row-gap: 6px
  items:
    layout:
      display: flex
      justify-content: space-between
      align-items: center
    container:
      default: {padding: 8px, border-radius: 10px}
      checked: {background-color: '#247ADE'}
    text2:
      default: {color: '#a0b8cf'}
```

扫描由外部按钮的 `tap_action: {action: wifi-scan}` 或自动化触发。列表订阅扫描结果，按信号降序展示。示例只保存选择，不发起连接。模板中的 `item` 为当前记录，`index` 从 0 起，`list` 为原始数组。其他实体可通过 `items_path` 读取 `entity.state` 或 `entity.attributes` 下的数组或对象。

动作可通过 `trigger.button.item.ssid` 和 `trigger.button.item.signal` 直接读取原始数据，即使 `text` 经过格式化也不影响结果。上一次选中的网络用 `trigger.button.from?.item?.ssid` 读取。详见[矩阵按键快照](../../Actions.md#矩阵按键快照)。重扫后索引可能变化，长期引用应保存 SSID。单选如需跟随 SSID，可在顶层配置

```yaml
checked_button: |
  [[[
    const i = (entity?.attributes?.networks ?? []).findIndex(n => n.ssid === cssVar("--wifi-ssid"));
    return i >= 0 && i < 64 ? String(i) : "";
  ]]]
```

如果设了较小的 `capacity`，上例中 `i < 64` 也应改为对应的上限。受控选中由绑定决定。未绑定时，主文本变化会清除原位置的勾选。

## 乐观更新

与[固定矩阵](../buttonmatrix/README.md#乐观更新)共用根级配置。只写 `sync_timeout: 3000`（毫秒）即可开启，显式 `optimistic: false` 优先。两个字段都省略时关闭。单选绑定根级 `checked_button`，返回行索引字符串，空选返回空字符串。多选设置 `one_checked: false`，用 `common_row.checked` 模板逐行返回布尔值。可读取 `item`、`key`、`index`、`list`。各行单独回读和超时，列表缩短或目标行主文本变化时取消该位置的预测。行 ID 按索引分配，建议主文本使用稳定且可区分的名称。

例如列表内每条记录带 `name` 和 `entity_id` 时可用下面的写法。

```yaml
entity: sensor.device_list
items_path: entity.attributes.devices
one_checked: false
optimistic: true
sync_timeout: 3000
common_row:
  text: '[[[ return item.name; ]]]'
  checked: '[[[ return states[item.entity_id]?.state === "on"; ]]]'
  tap_action:
    action: call-service
    service: switch.toggle
    target: {entity_id: '[[[ return trigger.button.item.entity_id; ]]]'}
```

## 空列表提示

在动态矩阵属性的「空列表提示」中编辑。顶层 `empty_text` 可直接写静态文字，也可用多行 JS 模板。模板使用矩阵的 `entity`、`states` 和全局变量，没有单行的 `item` 或 `index`。省略时显示「暂无列表数据 · 等待扫描或实体更新」。设为 `empty_text: ""` 关闭提示，模板返回空字符串也可暂时隐藏。

`styles.empty` 与 `styles.items` 同级，不分按键状态。可使用文本样式、字体资源 ID、透明度、CSS 变量和模板。默认水平和垂直居中。水平对齐用 `text-align`，垂直对齐用 `align-content`。适应内容的轴按提示文字自身尺寸计算。

列表路径缺失或容量范围内的项均为空时才显示。内部使用一个无点击事件的原生标签，不计入行数，不参与选中与动作，编辑画布和实时预览同步显示。扫描时若仍有上次的结果，优先展示这些结果。

## 一图四文本

将下列字段合并到上例。先在资源管理中注册图标 ID。键内布局和分状态样式沿用固定矩阵，外层只使用 `common_row` 映射，不写 `rows`、键 ID、宽度或隐藏条件。

```yaml
common_row:
  image:
    src: '[[[ return item.signal >= 50 ? "wifi_strong" : "wifi_weak"; ]]]'
    width: 24
    height: 24
  text3: '[[[ return item.signal >= 50 ? "强" : "弱"; ]]]'
  text4: '[[[ return String(index + 1); ]]]'
  layout_item: {image: icon, text: title, text2: value, text3: level, text4: rank}
styles:
  items:
    layout:
      display: grid
      grid-template-columns: 32px 48px 1fr 36px
      grid-template-rows: 1fr 1fr
      grid-template-areas: '"rank icon title level" "rank icon value level"'
    text4:
      default: {justify-self: center, align-self: center, color: '#247ade'}
    text3:
      default: {justify-self: center, color: '#94a3b8'}
      checked: {color: '#ffffff'}
```

## 每行线条

`common_row.line` 设置[键内线条](../buttonmatrix/README.md#键内线条)，`common_row.layout_item.line` 设置区域或排序。使用 `styles.items.line` 定义公共状态样式，`common_row.styles.line` 逐属性覆盖。例如可在 `common_row` 下增加 `line: {direction: vertical, length: 30}`，也可在 `line.points` 的 x 或 y 中使用 `'[[[ return item.signal; ]]]'` 读取当前行的数据。动态列表按 `capacity` 预留行，每行每点使用两条绑定，只有有数据的行会执行行模板。

## 按行计算样式

`styles.items` 与 `common_row.styles` 下的 `container`、`image`、`text`、`text2`、`text3`、`text4`、`line` 均可在样式值的 JS 模板中读取 `item`、`key`、`index`、`list`。同一组、同一状态、同一属性由 `common_row.styles` 覆盖。仅引用行变量的声明按行计算，空行跳过求值。普通 CSS 变量、静态样式和不依赖行的模板仍在各行间共享。

支持 `default`、`checked`、`pressed`、`disabled`、`focused`、`focus_key`、`edited`、`checked_pressed` 和 `checked_disabled`。状态名称和键内布局 `styles.items.layout` 保持静态。列表外框、滚动条和空列表提示没有单行上下文。

例如，给 AP 列表里的第四段文字按状态着色，选中后覆盖颜色。合并到现有配置时保留 `common_row.text4` 和原有布局。

```yaml
styles:
  items:
    text4:
      default:
        color: |
          [[[ return item?.status === "active" ? "#69CB91" : "#E63838"; ]]]
common_row:
  styles:
    text4:
      checked:
        color: '[[[ return index === 0 ? "#FFFFFF" : "var(--string-color, #eeeeee)"; ]]]'
```

## 键内元素背景

图像、文本和线条均支持[键内元素的容器样式](../buttonmatrix/README.md#键内元素的容器样式)。公共状态写在 `styles.items`，同状态下 `common_row.styles` 的属性优先。以下片段按当前行状态改变文字底色。

```yaml
styles:
  items:
    text4:
      default:
        background-color: '[[[ return item?.status === "active" ? "#167651" : "#B52F39"; ]]]'
        padding: 2px 6px
        border-radius: 8px
```

## 对象数据源与三文本 Grid

`items_path` 可以指向 `entity.state` 或 `entity.attributes` 下的数组或对象，支持多层属性。使用原生对象即可，不需要另建 HA 模板传感器或手动序列化。对象按键名区分大小写自然升序排列，连续数字按数值比较，数字相同时短串在前，例如设备2、设备02、设备10。数组顺序不变。均取前 `capacity` 个位置，null 项占用位置并隐藏。空对象、空数组、缺失路径或标量显示空列表提示。

| 行模板变量 | 对象 | 数组 |
| --- | --- | --- |
| `key` | 原始字符串键名 | 数字下标 |
| `index` | 排序后从 0 开始的位置 | 数字下标 |
| `item` | 当前键的值 | 当前数组元素 |
| `list` | 原始只读对象 | 原始只读数组 |

行模板可用 `list[key]` 读取当前值。对象的 `Object.keys(list)` 顺序不一定与矩阵的自然排序相同。按键动作中使用 `trigger.button.key`、`trigger.button.item` 或对应的 `from?.key`、`to.key`。按键 ID 及 `checked_button` 仍使用行索引字符串。记录设备身份时应保存键名或稳定的业务 ID，增删行后原索引可能指向其他设备。

以下示例直接读取 `offline_device`，每个键值包含 `hostname` 和 `ip`。把 entity 换成实际实体 ID。使用中文时可在各文本的 default 下填入已登记的 font-family 资源 ID。

```yaml
name: 离线设备列表
entity: sensor.offline_count
items_path: entity.attributes.offline_device
width: 420
height: 320
row_height: 72
overflow_y: auto
empty_text: 暂无离线设备
common_row:
  checkable: false
  text: '[[[ return key; ]]]'
  text2: '[[[ return item.hostname || "--"; ]]]'
  text3: '[[[ return item.ip || "--"; ]]]'
  layout_item: {text: device, text2: hostname, text3: ip}
styles:
  container:
    padding: 8px
    row-gap: 6px
    border-radius: 16px
    background-color: 'var(--sub-container-bg, #10151c)'
  items:
    layout:
      display: grid
      grid-template-columns: 84px 1fr
      grid-template-rows: 1fr 1fr
      grid-template-areas: |
        "device hostname"
        "device ip"
      column-gap: 10px
      row-gap: 2px
    container:
      default:
        padding: 8px
        border-radius: 12px
        background-color: 'var(--container-bg, #243045)'
    text:
      default: {justify-self: center, align-self: center, color: '#ef6666'}
    text2:
      default: {justify-self: start, align-self: end, color: 'var(--string-color, #ffffff)', text-overflow: ellipsis}
    text3:
      default: {justify-self: start, align-self: start, color: 'var(--muted-color, #94a3b8)'}
```
