# 滚动选项 roller

在布局编辑器中新增「滚动选项」，以下各段可分别粘贴到单个控件的 YAML 中。板端使用原生 `lv_roller`，只创建一个控件。配置时在 `options`、`range` 和 `items_path` 中选一项。

## 固定列表

```yaml
name: 风速
width: 180
height: 220
visible_rows: 5
infinite: true
tick_sound: ratchet
options:
  - {id: auto, text: 自动}
  - {id: low, text: 低风}
  - {id: medium, text: 中风}
  - {id: high, text: 高风}
selected: auto
styles:
  container: {background: transparent, padding: 0px}
  items:
    default: {font-size: 20px, color: '#8293AA', text-align: center}
    selected: {font-size: 24px, color: '#247ADE'}
    selected_pressed: {color: '#155CC3'}
  indicator:
    default: {background: '#247ADE20', border-radius: 12px}
on_change:
  - action: toast
    message: '[[[ return "风速 " + trigger.roller.text; ]]]'
```

同名同值可简写为 `options: [自动, 低风, 中风, 高风]`。固定 ID 应唯一且静态，显示文字可以绑定实体或使用模板。ID 最长 128 字节，文字最长 512 字节，均为单行。

## 数值范围

```yaml
name: 空调目标温度
width: 180
height: 220
range: {min: 17, max: 30, step: 0.5, suffix: ' °C'}
selected: {entity: climate.demo_ac, path: entity.attributes.temperature}
sync_timeout: 3000
tick_sound: ratchet
on_change:
  - action: call-service
    service: climate.set_temperature
    target: {entity_id: climate.demo_ac}
    data:
      temperature: '[[[ return trigger.value; ]]]'
```

按正步长从 min 开始，保留不超过 max 的值。最多 3 位小数。`digits` 设置最少整数位，`decimals` 设置显示小数位，不能丢失步进精度。`prefix` 和 `suffix` 仅作为显示文字。上例选中 24.5 时，`trigger.value` 是数字 24.5，`trigger.roller.text` 是带单位的字符串。

## 动态列表

```yaml
name: 运行模式
width: 180
height: 220
entity: climate.demo_ac
items_path: entity.attributes.hvac_modes
max_options: 16
common_row:
  id: '[[[ return item; ]]]'
  text: '[[[ return ({cool:"制冷",heat:"制热",dry:"除湿",fan_only:"送风",auto:"自动",off:"关闭"})[item] ?? item; ]]]'
selected: {entity: climate.demo_ac}
empty_text: 暂无模式
optimistic: true
tick_sound: true
on_change:
  - action: call-service
    service: climate.set_hvac_mode
    target: {entity_id: climate.demo_ac}
    data:
      hvac_mode: '[[[ return trigger.roller.id; ]]]'
```

支持实体中的数组或对象。行模板可读 `item`、`key`、`index`。对象通常用 `id: '[[[ return key; ]]]'`，用 `item.name` 等字段取文字。数组顺序会改变时建议指定稳定 ID。动态列表默认最多 64 项，三类列表上限均为 256 项。跳过空 ID、空文字和重复 ID 的后续项。列表变更后按 ID 对齐，空列表显示 `empty_text` 并暂停交互。

## 交互、样式和反馈

- `selected` 可以是初始 ID、实体、`var(--name)` 或 JS 模板。绑定时默认等待数据源确认。只写 `sync_timeout: 3000` 即可先显示新选项，超时回到绑定值。显式 `optimistic: false` 优先。只写 `optimistic: true` 时等待 3000 ms。
- `visible_rows` 默认 5，范围为 1～31，建议奇数。`row_height` 可指定行高，最小受字体行高约束。`height: auto` 时按行数计算高度，未指定行高则以 44 px 为基准。`anim_duration` 默认 200 ms。`infinite` 控制循环，`disabled` 支持绑定。
- `styles.container` 设置外框，`styles.indicator` 设置中间高亮区，`styles.items` 设置文字。后两组支持 `default`、`pressed`、`focused`、`disabled`。文字另支持 `selected`、`selected_pressed`、`selected_focused`、`selected_disabled`。请在 `default` 和 `selected` 中设置字体和字号。
- 点相邻项或拖动松手后选项变化时触发一次 `on_change`。点击或长按当前中间项分别走 `tap_action` 和 `hold_action`。外部数据更新不会回写动作。预览按拖动距离吸附，板端使用 LVGL 的惯性算法，快速甩动时落点可能不同。
- `trigger.roller` 提供 `index`、`id`、`text`、`value`、`key`、`item`、`from`、`to`、`source`。其中 `index` 为从 0 开始的源下标，`from` 和 `to` 都是选项对象。`source` 为 `tap` 或 `drag`。`trigger.value` 在数值模式返回数字，其他模式返回选项 ID。
- `tick_sound` 默认 `false`。`true` 或 `touch` 沿用当前触屏音源，`ratchet` 使用 deb 内置的 12 ms 柔和棘轮音，无需上传文件。两种音效共用 `panel.audio_touch_enabled` 和 `panel.audio_touch_volume`。板端沿用系统音频输出，需要安装已有的播放依赖 `alsa-utils`，自定义 MP3 还需要 `mpg123`。
- 棘轮音跟随手动拖动及板端原生惯性滚动，按选项越过中线发声，最短间隔 12 ms。连续滚动复用同一播放通道，空闲约 96 ms 后释放。过快时合并事件，不追补漏掉的格数。`tick_sound: true` 仍只在手动拖动跨格时触发，最短间隔 120 ms。
- 按下时仍播放系统触屏提示音。第一格棘轮音可中断尚未结束的按下音，等播放器释放声卡后再播放，最多等待 50 ms。普通播报、试音或队列繁忙时跳过跨格音，避免松手后补播。网页预览每次按下时读取触屏设置，浏览器本地播放，音效未就绪时跳过。编辑、数据回读和超时回滚均不产生跨格音。
