# Dropdown 下拉选项

控件类型为 `dropdown`。单选，收起时只显示当前值。列表可向上、下、左、右展开，超出可视行数时纵向滚动。三个例子可以直接粘贴到控件 YAML，接入设备前请替换实体 ID。

## 固定选项

```yaml
name: 风速
width: 224
height: 56
direction: auto
visible_rows: 4
row_height: 48
list_gap: 6
list_width: auto
options:
  - {id: auto, text: 自动}
  - {id: low, text: 低风}
  - {id: medium, text: 中风}
  - {id: high, text: 高风}
selected: auto
close_on_select: true
close_on_outside: true
show_scrollbar: true
symbol:
  enabled: true
list_animation:
  enterEffect: fade
  enterDuration: 150
  exitEffect: fade
  exitDuration: 100
styles:
  container:
    default: {background: '#F0F5FD', border-radius: 14px}
    opened: {background: '#DFEBFF'}
  text:
    default: {color: '#304760', font-size: 20px}
  symbol:
    default: {color: '#2479DB'}
  list:
    default: {background: '#FFFFFF', border-radius: 14px}
  items:
    default: {color: '#33475B', font-size: 20px}
    selected: {background: '#DFEBFF', color: '#185FB6'}
    pressed: {background: '#EDF4FF'}
on_change:
  - action: toast
    message: '[[[ return "已选择 " + trigger.dropdown.text; ]]]'
```

同名同值时可写 `options: [自动, 低风, 中风, 高风]`。ID 应唯一，显示文字可绑定。选项文字为单行。

### 纯图标选项

在资源管理中先注册字体 ID `mdi`。`styles.text.default` 控制收起时的占位符和当前选项，`styles.items.default` 控制展开列表的选项文字。两处分别设置字体和水平居中。单行垂直居中由行高和字体度量决定。需要在 Action 中引用稳定名称时可给每个图标配置独立 ID。

```yaml
width: 70
height: 50
row_height: 40
placeholder: "\U000F146D"
symbol: {enabled: false}
styles:
  container:
    default: {padding: 0px}
  text:
    default: {font-family: mdi, font-size: 35px, text-align: center}
  items:
    default: {font-family: mdi, font-size: 35px, text-align: center}
    selected: {background: '#247ADE', color: white}
options:
  - {id: first, text: "\U000F1472"}
  - {id: second, text: "\U000F1473"}
  - {id: third, text: "\U000F1474"}
```

## 数值范围

```yaml
name: 设定温度
width: 200
height: 54
range: {min: 17, max: 30, step: 0.5, suffix: ' °C'}
selected: {entity: climate.room, path: entity.attributes.temperature}
sync_timeout: 3000
on_change:
  - action: call-service
    service: climate.set_temperature
    target: {entity_id: climate.room}
    data:
      temperature: '[[[ return trigger.value; ]]]'
```

## 动态列表

```yaml
name: 空调模式
width: 230
height: 56
entity: climate.room
items_path: entity.attributes.hvac_modes
max_options: 16
common_row:
  id: '[[[ return item; ]]]'
  text: '[[[ return ({cool:"制冷",heat:"制热",dry:"除湿",fan_only:"送风",auto:"自动",off:"关闭"})[item] ?? item; ]]]'
selected: {entity: climate.room}
placeholder: 请选择模式
empty_text: 暂无可用模式
optimistic: true
sync_timeout: 3000
on_change:
  - action: call-service
    service: climate.set_hvac_mode
    target: {entity_id: climate.room}
    data:
      hvac_mode: '[[[ return trigger.dropdown.id; ]]]'
```

- `options`、`range`、`items_path` 三选一。动态列表支持数组或对象。行模板使用 `item`、`key`、`index`。对象可用 `id: '[[[ return key; ]]]'`，文字可用 `item.name`。请使用稳定 ID，避免重排后选错。单列表最多 256 项。
- `selected` 支持固定 ID、数值、实体、CSS 变量和 JS 模板。绑定时只写 `sync_timeout: 3000` 即可先显示选择，超时未确认则回到绑定值。显式 `optimistic: false` 优先。只写 `optimistic: true` 时等待 3000 ms。两个字段都省略时等待数据源确认。数据源更新和超时回滚不触发 `on_change`。
- 省略 `selected`、设为空串或 `null` 时显示 `placeholder`。绑定值未匹配时也显示该提示。无选项时显示 `empty_text`，不展开、不触发点击或长按。空列表文字支持动态绑定，暂不支持轮播。
- `direction` 支持 `auto/top/bottom/left/right`。默认可见 5 行，行高 44 px，列表间距 4 px。行高不能小于字体实际行高。列表动画支持 `none/fade/zoom/top/bottom`。外部点按关闭时吞掉该次操作。关闭 `close_on_select` 可连续点选。
- `styles.container/text/symbol` 可按 `default/opened/pressed/focused/disabled` 配置。`symbol.closed/opened` 可使用静态 Unicode 图标，配合资源字体。`styles.list.default` 设置列表整体背景，`styles.items` 设置 `default/pressed/selected/selected_pressed`，选中项共用默认字体和字号。滚动条使用 `styles.scrollbar`。
- 主体支持 `tap_action` 和 `hold_action`。列表开合触发 `on_open`、`on_close`，用户选中新 ID 时触发 `on_change`。滚动本身不改变选项。需要保证先后顺序的操作放入同一个 Action 列表。
- `trigger.dropdown` 提供 `id/text/index/value/key/item/from/to/source`。下标从 0 开始，未选择时为 -1。`from` 和 `to` 都是选项快照。`source` 可为 `tap`、`select`（选择后关闭）、`outside`（外部点按关闭）或 `auto`（自动收起）。数值范围的 `trigger.value` 是数字，其他模式为 ID。
