# 文本消息轮播

将要轮播的一个文本字段改为 `carousel` 映射，原有静态文本、实体、CSS 变量和 JS 模板写法都可以继续用。每个槽位独立播放。下面是独立按钮的配置片段，保留原来的 `styles`、位置和高度。只有第二个文本会上移。

```yaml
width: auto
entity: timer.example
text: "\U000F0349"
text2:
  carousel:
    interval: 5000
    duration: 300
    effect: slide-up
    easing: ease-in-out
    size_mode: current
    messages:
      - id: timer
        show: {entity: timer.example, equals: active}
        text: |
          [[[
            const time = cssVar("--control-ac-timer-remaining")
            return time ? "关机倒计时: " + time : ""
          ]]]
      - id: mode
        text: 空调运行中
        show: |
          [[[
            const mode = states["climate.demo_ac"]?.state
            return !!mode && !["off", "unknown", "unavailable"].includes(mode)
          ]]]
    empty_text: 暂无定时
```

如果倒计时结束后仍要显示其他消息，移除原按钮上限定 timer 为 active 的 `show_container`。只需要隐藏单条消息时用 `messages[].show`。保留图标的 `text`、`layout_item` 及 `styles.layout`（例如 `30px 1fr`）即可。按钮的 x 坐标不动，宽度跟随当前消息。未配置 `empty_text` 时空槽默认显示空串，整个控件的显隐仍由 `show_container` 决定。

## 根据有效消息数控制整个控件

将下面的配置写在控件顶层，与 `text2` 同级。`min_messages` 默认为 1，零条时隐藏，一条时静态显示，两条起自动轮播。改为 2 就只在可以轮播时显示。请替换已有的 `show_container`，不要重复定义。

```yaml
show_container:
  carousel: text2
  min_messages: 1
```

统计使用同一批消息的求值结果。`show` 为假、默认跳过的空白值及模板异常不计入，`empty_text` 也不计入。`skip_empty: false` 时显式保留的空消息计数。配置中的 `messages` 仍需有 1～32 项。模板返回拼接后的 `"实时功耗: undefined W"` 仍然是非空字符串，缺数据时应返回 `""`。

可与已有的显隐规则组合。下例要求定时器运行且至少有一条有效消息。

```yaml
show_container:
  all:
    - entity: timer.example
      equals: active
    - carousel: text2
      min_messages: 1
```

每个控件的显隐条件可以引用自身的一个轮播槽。文本用 `text`，独立按钮用 `text` 到 `text4`。固定矩阵需另写 `item: room` 指定键 ID，动态矩阵需写 `item: '0'` 指定从 0 开始的行号。条件控制整个矩阵。输入框和 Roller 分别可引用 `placeholder`、`empty_text`，统计其消息内容，不代表输入框或选项列表本身是否为空。

## 支持范围

- 独立文本的 `text`，独立按钮、固定矩阵 `rows` 内每个按键和动态矩阵 `common_row` 的 `text`、`text2`、`text3`、`text4`。多文本沿用 Flex / Grid。动态行模板仍可读 `item`、`key`、`index`、`list`。动作中的 `trigger.button.text2` 等返回当前消息。
- 动态矩阵及 Roller 的 `empty_text`，输入框 `placeholder`。输入值和 Roller 可选项不轮播。图表数据标签不在本轮范围。
- Toast 动作的 `message` 及读写 Slider 的 `bubble.text`。Toast 在动作触发时求值，气泡在拖动请求时求值。轮播不延长它们的显示时间，Toast 停留期间不会阻塞动作链。
- 编辑画布静止，可从属性面板浏览消息，实时预览与板端自动运行。Toast 等动作配置可在 YAML 中编辑。

## 选项

| 字段 | 默认值 | 含义 |
|---|---|---|
| messages | 必填 | 1～32 条，支持字符串简写或 `{id, text, show, interval}`。只有 text 必填，显式 id 需唯一 |
| interval | 5000 | 停留 100～86400000 ms，单条可覆盖。完整周期还包括切换时长 |
| duration | 300 | 0～5000 ms，0 直接切换 |
| delay | 0 | 首条额外停留 0～86400000 ms，用于错峰 |
| effect | slide-up | slide-up、slide-down、slide-left、slide-right、fade、none |
| easing | ease-in-out | linear、ease、ease-in、ease-out、ease-in-out |
| size_mode | current | auto 在切换期间按新旧消息的较大尺寸排版，退场结束再收窄。max 预留最长文本的空间 |
| skip_empty | true | 跳过空串、空白或返回 null 的消息 |
| pause_on_hide | true | 隐藏时暂停，重新显示后继续。设为 false 可在首次绘制后继续轮换 |
| empty_text | 空串 | 没有可用消息时显示，支持动态文本 |

`show` 复用显隐条件，支持布尔值、实体或变量 equals、all / any / not、返回布尔值的 JS。当前消息失效会立即选下一条，同一消息内容更新不会重播入场。单条有效时停留，不需要额外的 interval 自动化。每个槽位由一个绑定生成消息快照，动画由本地帧时钟驱动，不逐帧运行模板。

合并模板上限 16 KiB。每个槽的消息快照含控制字段，沿用文本路由的字节预算。普通标签最多 4096 字节，按键单槽、气泡、Toast 各 1024 字节，Roller 空提示限单行 512 字节。消息较长时请控制条数，中文通常每字占 3 个 UTF-8 字节。

需要平滑伸缩时，在控件本体设置 [尺寸过渡](dynamic-styles.md#尺寸过渡)。独立按钮示例为 `style: {transition: width 200ms ease-in-out}`，搭配 `width: auto` 和 `size_mode: current`。
