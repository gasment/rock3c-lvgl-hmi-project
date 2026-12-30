# 统一 Action 调度器

动作和自动化的 JS 模板可调用 [helpers.isLegal 和 helpers.state](binding/README.md#helpersislegal) 校验与读取当前步骤的实体状态和属性。例如 `helpers.isLegal("panel.runtime", float, 0)` 校验运行时长，`helpers.state("sensor.host.attributes.mem_used_percent_raw", "--")` 读取内存占用率。每一步都使用该步骤的实体快照。

## 实体首次触发与主题预览

在 automations 条目里把 `trigger_on_initial_state: true` 写在 entity 同级。仅适用于实体 on_value，支持 attribute。未配置或 false 保持原行为。启用时等待首次非 null 值，0、false 和空字符串均为有效值。首次 trigger.from 为 null，trigger.to 为初始值。此后仅在值变化时触发。设备规则在服务启动、自动化保存重载后重新初始化，会话规则在新会话创建时初始化。初始动作也走统一调度器，避免把不希望自动执行的设备命令配置成首次触发。

对 `panel.input_gpioN`，`on_value` 使用应用反转设置后的实体状态。启用反转时低电平为 `true`，高电平为 `false`。保存反转选项引起的状态变化也会触发规则。订阅实体状态时，实体缺失、初始化未稳定和 `unavailable` 都不会触发，也不会覆盖上次稳定电平。`trigger_on_initial_state: true` 在首次稳定时触发一次，包括首次为 `false` 的情况。默认仅建立初值。之后从不可用恢复时，只有电平与上次稳定值不同才触发。显式订阅 `attribute`（如 `error`）和定时规则保持原有行为。

持续模式下，`panel.output_gpioN` 的 `switch.turn_on`、`switch.turn_off` 以实体开关状态为准。反转后，开启输出低电平，关闭输出高电平。输入和输出均可通过 `entity.attributes.level` 读取物理电平。脉冲模式详见下文。

全局 CSS 按组定义配色。控件始终引用 `background-color: var(--surface)` 和 `color: var(--ink)`。新增颜色只编辑 CSS，自动化只传组选项。

```css
:root[data-theme="light"] {
  --surface: #f2f4f8;
  --ink: #10151f;
}
:root[data-theme="dark"] {
  --surface: #10151f;
  --ink: #f2f4f8;
}
```

将下面的规则放入自动化标签页。迁移时删除旧的逐色写入规则，并清除同名持久化覆盖。

```yaml
automations:
  - id: theme_sync
    entity: panel.theme_current
    trigger_on_initial_state: true
    action_mode: latest
    on_value:
      action:
        action: js
        code: |
          [[[
            setCssGroup("theme", trigger.to);
          ]]]
```

实时预览工具栏的主题按钮仅覆盖当前预览的 panel.theme_current 和 theme.name。监听 panel.theme_current 的 on_value 规则会在此草稿内模拟，动作和模板读取预览主题。CSS 写入仅保留在预览会话，服务调用及持久化操作只模拟。退出后丢弃覆盖，再进入时跟随面板。panel.theme 仍表示实际配置模式。固定配色不会自动反转。

## 滑条

[Slider 的配置和示例](editor/slider/README.md) 覆盖 `tap_action`、`hold_action` 和读写模式专用的 `slide_action`。轻点和长按不改变数值，拖动使用 `trigger.value` 读取数值，`trigger.from` 为按下时的值。实时写入按间隔限频，松手仅补发尚未送出的最终值。原生运行时与 Web 预览使用相同的滑条事件校验及调度。

## 按钮矩阵

矩阵的 tap_action、hold_action、hold_trigger_time、action_mode 和 value_changed_action 逐字段继承到键。键可用 `{action: none}` 屏蔽某个入口。每键合并后原生 value_changed_action 与 tap/hold 互斥。原生普通键按下触发，click_trig 或 popover 在释放触发，no_repeat 关闭原生重复。项目长按沿用 500 ms 默认阈值。

动作中 `[[[ return trigger.button.id; ]]]` 返回局部键 ID，index、row、column 从 0 开始，行分隔符不计入序号。调度按会话、实例、键和事件隔离，沿用并发 4、列表顺序和失败停止。IPC 第四字为键号加一，零保留给普通节点，原生事件操作码为 14。

### 矩阵按键快照

`trigger.widget.id` 是矩阵控件 ID。`trigger.button` 与 `trigger.button.to` 都描述触发键，`trigger.button.from` 描述本次操作前已勾选的可见键。无勾选时为 `null`，重复点击单选键时两者 ID 相同。用 `trigger.button.from?.id ?? ""` 处理空选。

| 字段 | 含义 |
| --- | --- |
| id | 局部键 ID，动态矩阵为索引字符串 |
| index、row、column | 从零起算的数字索引 |
| text、text2、text3、text4 | 触发时的四段显示文本，缺失时为空字符串。第四段可用 `trigger.button.text4`、`trigger.button.to.text4` 和 `trigger.button.from?.text4` 读取 |
| image | 按勾选状态解析的图像资源 ID，不含瞬时按压图。无图时为空字符串 |
| checked | 布尔值，表示事件发生时该键是否勾选 |
| key | 动态矩阵的原始对象键名（字符串）或数组下标（数字）。同样支持 `trigger.button.from?.key`、`trigger.button.to.key`，固定矩阵不提供 |
| item | 动态矩阵对应的原始对象值或数组项，固定矩阵为 null |

```yaml
tap_action:
  - action: set-css-variable
    variable: --navi-previous
    value: '[[[ return trigger.button.from?.id ?? ""; ]]]'
  - action: set-css-variable
    variable: --navi-current
    value: '[[[ return trigger.button.to.id; ]]]'
```

- 点击在释放时读取勾选结果。长按达到阈值、按下触发的原生事件可能早于勾选变化。外部绑定的勾选默认按已生效的绑定读取。矩阵开启[乐观更新](editor/buttonmatrix/README.md#乐观更新)后，受控可勾选键在点击和释放触发的原生事件中用 `to.checked` 读取本次目标状态，`from` 取点击前的可见选中项。超时回滚不会产生新动作。
- 只移动焦点的 `selected_button` 不改变勾选历史。多选时优先返回最近勾选且仍可见的键，否则取按排列顺序第一个可见勾选键。取消勾选时 `to` 仍为触发键，`to.checked` 为 false。
- 隐藏重置遵循 `reset_on_hide`，保留外部受控勾选。外部更新不派发点击动作。队列或延迟步骤使用派发时的快照。
- 动态列表由网关按画面版本匹配数据，保存最近 8 个不同版本。若事件在网关接收之前版本已过期，拒绝该事件以免误选。已进入调度队列的动作不受后续版本淘汰影响。

### 控制动图

统一调度器支持以下操作。target 填写挂载动图的控件 ID，同一素材的其他实例不受影响。play 从暂停位置继续，pause 保留当前帧，stop 复位并停止，restart 复位并播放，toggle 切换播放状态。seek 使用毫秒定位，time_ms 范围为 0～16777215。动作完成表示已下发控制，不等待动画结束。参见[资源与动图配置](editor/resources.md)。

~~~yaml
action: animation
target: fan_box
operation: seek
time_ms: 350
~~~

网关为每个动作列表分配一个执行槽。面板控件、设备自动化、会话自动化、预览和已有的 `POST /api/command` 共享调度器。控件配置在保存、预览和网关启动时编译。

## 控件 YAML

```yaml
entity: light.living_room
hold_trigger_time: 650
tap_action:
  action: toggle
hold_action:
  - action: perform-action
    perform_action: light.turn_on
    target:
      entity_id: light.living_room
    data:
      brightness_pct: 80
  - action: delay
    duration: 300
  - action: set_css_variable
    variable: --last-operation
    value: hold
```

`hold_trigger_time` 单位是毫秒，省略时取 500，接受 1 至 2147483647 的整数。tap 默认 queued，hold 默认 single。控件的 `action_mode` 可同时覆盖这两个入口的默认模式。按住达到阈值时触发一次长按，松手不再点击。未配置长按时仍可在松手时点击。任一轴移动超过 12 个逻辑像素、丢失按压、滚动接管或隐藏时取消。

在编辑器「容器属性 → 交互动作」选择动作类型，可直接填写服务名、目标、延时、CSS 变量名及其值。列表和模板可在参数 YAML 或整份容器 YAML 中编辑。进入预览后在画布上点击、长按。预览调用相同的后端调度器，默认模拟外部调用。退出时取消该草稿的任务，设备操作授权随连接结束。

### 从当前位置预览

首次进入或切换编辑目标后，编辑器沿所选控件的祖先查找页面和弹窗，并尝试从 `show_container` 推断导航变量。支持 `{variable: --section, equals: network}`、`all` 及 `[[[ return cssVar("--section", "home") === "network"; ]]]` 这类直接相等判断。复杂脚本、实体状态和其他显隐条件照常求值。若无法推断，可在预览内手动导航一次。

编辑目标未变时，再次进入会沿用上次的页面、弹窗、主题和会话 CSS 覆盖值。全局样式仍从当前草稿加载。已初始化的实体规则不会因再次进入而重复初始化，后续状态变化仍可触发。退出后恢复编辑选择、缩放和滚动位置。

点击「重置预览」会丢弃会话覆盖值、导航和主题切换，从默认首页重新执行初始化，并关闭设备操作。状态仅保存在当前标签页的内存中，刷新即清除。通过动作显式写入 CSS 的文本也会保留，请按需清空。

### 页面和弹窗

根层容器可设置 `action_role: page`。第一个页面初始显示，其他页面等待导航。普通容器不参与页面互斥。导航显隐与原有条件同时生效。

新弹窗从编辑器「弹窗层」创建，详见[全局弹窗](editor/popup/README.md)。全场景共享一个弹窗位，打开另一个会关闭原弹窗。默认隐藏，支持模板和动作控制。非全屏自动拦截底层输入。旧布局中的 `action_role: popup` 仍保留原有置顶行为，没有自动遮罩。

```yaml
tap_action:
  - action: navigate
    navigation_path: /settings
  - action: open-popup
    popup: confirm
hold_action:
  action: close-popup
```

这里的 settings 和 confirm 分别对应页面、弹窗容器 ID。面板通过继承的 Unix SOCK_SEQPACKET 套接字传送 16 字节事件和回执，每个渲染进程独立使用一个通道。场景节点数量字段最高位标记交互扩展，每个节点增加掩码和阈值两个 32 位字。无交互的场景保持原格式。渲染线程按帧或输入事件非阻塞处理。网关校验场景版本、任务编号、节点和事件序号，按请求编号匹配回执。界面回执表示 LVGL 已接受并提交状态变化，动画完成和 KMS 翻页另行统计。拒绝、断连或 3 秒未收到回执会终止列表。

## 自动化

沿用 `PUT /api/automation` 的 JSON 文档，下面是对应的配置结构。状态触发可在 `on_value` 下直接列出动作，也可以使用 `on_value.action` 或 `on_value.then`。周期触发使用 `interval[].action` 或 `interval[].then`。同一位置只允许选用一种写法。未指定模式时，状态触发排队，周期触发沿用上一次运行未结束时跳过本次的行为。

```json
{
  "automations": [{
    "id": "remember-theme",
    "entity": "panel.theme_current",
    "action_mode": "latest",
    "on_value": {
      "action": [
        {"action":"set-css-variable","variable":"--last-theme","value":"[[[ return trigger.to; ]]]"},
        {"action":"delay","duration":100},
        {"action":"js","code":"[[[ setCssVar('--observed', entity.state); ]]]"}
      ]
    }
  }],
  "interval": [{
    "id":"count",
    "interval":"10s",
    "action":{"action":"set_css_variable","variable":"--count","value":"[[[ return Number(cssVar('--count',0))+1; ]]]"}
  }]
}
```

- 单个动作对象、直接列表和 `{action: multi-actions, actions: [...]}` 使用同一顺序语义。动作名支持连字符和下划线。支持 `none`、`toggle`、`call-service`、`perform-action`、`wifi-scan`、`delay`、`set-css-variable`、`javascript` 和 `js`。
- 服务目标依次读取 entity、binding、target.entity_id、data.entity_id。未指定目标时可回退到绑定实体。HA 以服务响应为完成条件，后续实体状态通知可能更晚到达。已有服务端命令不会因后续步骤失败而回滚。
- CSS 值支持字符串、布尔值、有限数值和 null。null 清除所选层的覆盖。普通写入默认遵循规则作用域，控件默认 device。设备级 persist 为 true 时保存到磁盘并清除此变量的设备临时覆盖。会话变量不能持久化，系统变量 `--hmi-current-page` 只读。预览默认模拟服务调用并隔离写入。
- `navigate` 仅供会话和控件。控件、会话和设备自动化都可以使用 `open-popup`、`popup`、`close-popup`。设备自动化需要当前面板已接入动作通道。未接入 more-info、url、assist、fire-dom-event 等扩展。

## 条件和执行链

自动化弹窗的「新增条件示例页」会创建可编辑的独立标签，保存并启用后才生效。实时预览使用已保存的自动化和当前布局草稿，支持实体、CSS 变量和周期规则。切换主题只影响当前预览。预览模拟设备服务和持久化写入，CSS、导航及弹窗操作作用于当前预览。保存自动化会重载运行中的规则并清除预览内的临时变量。

下面的示例在亮屏时先重置设置菜单，再返回主页。如果延时期间息屏，`restart` 会取消上次的执行链。

```yaml
automations:
  - id: menu_init
    entity: panel.backlight
    trigger_on_initial_state: true
    action_mode: restart
    on_value:
      - if:
          condition: {entity: panel.backlight, state: "on"}
          then:
            - action: set-css-variable
              variable: --setting-menu-current
              value: about
            - delay: 300ms
            - set_css_variable: {variable: --navi-current, value: home}
          else:
            - stop: 息屏时保留当前页面
```

同一动作列表也可放入控件的 `tap_action`、`hold_action` 或按钮的 `value_changed_action`。后者与点击、长按互斥。属性面板可选动作模板，再通过参数 YAML 编辑整条链。键内动作可以访问 `trigger.button.id`。

```yaml
tap_action:
  - condition:
      and:
        - entity: panel.backlight
          state: "on"
        - not: {variable: --locked, value: true}
  - choose:
      - condition: {variable: --navi-current, value: home}
        then:
          - set_css_variable: {variable: --navi-current, value: setting}
      - condition:
          or:
            - entity: light.desk
              attribute: brightness
              state: 255
            - template: '[[[ return states["light.desk"]?.state === "on"; ]]]'
        then:
          - action: toggle
            entity: light.desk
          - wait_until:
              condition: {entity: light.desk, state: "off"}
              timeout: 5s
              on_timeout:
                - set_css_variable: {variable: --hint, value: 未确认}
                - stop: 等待设备回执超时
    default:
      - set_css_variable: {variable: --navi-current, value: home}
  - set_css_variable: {variable: --hint, value: 完成}
```

| 写法 | 执行规则 |
| --- | --- |
| `if` | 必填 `condition` 和 `then`，可选 `else`。分支结束后继续外层列表。 |
| `choose` | 按顺序执行首个匹配项的 `then`，均未命中时执行可选的同级 `default`。也可在 `choose` 内写 `cases` 和 `default`。 |
| `condition`、`stop` | 单独的条件为假或执行 stop 时，整个任务正常结束，包括外层循环和剩余动作。stop 可带文本说明。 |
| `repeat` | `count` 为 1～63 的整数，重复执行 `then`，总步数仍受限。 |
| `while` | 每轮开始重新读取 `condition`，为真时执行 `then`。条件持续为真会耗尽步数。等待外部变化请用 `wait_until`。 |
| `wait_until` | 先检查一次，再由实体、主题或变量通知唤醒。可省略 `timeout`，此时受整链时限约束。单步超时默认失败，有 `on_timeout` 则执行该分支，分支成功后继续。任务取消或整链超时不会进入该分支。 |
| `delay` | 支持毫秒数、`300ms` 或 `1.5s` 等时长，最大 30 秒。等待超时支持 1～180000 毫秒或等值时长。 |

条件中的实体 `state` 按类型比较，字符串 `"on"` 与布尔值 `true` 有区别。可选的 `attribute` 支持 `details.brightness` 或 `attributes.details.brightness`。CSS 变量与 `value` 按文本比较，`null` 可匹配缺失值。逻辑组合支持 `and`、`or`、`not` 和嵌套，直接列出条件等同于 `and`。逻辑判断短路求值，未选分支只在保存时检查语法。

复杂判断可用 `template` 或直接写 `'[[[ return ...; ]]]'`。必须返回布尔值，条件内禁止调用写变量、切换变量组和派发动作的接口。条件读取当步的状态，`trigger` 保留原始触发信息。等待条件应读取当前实体或 CSS 变量，单靠时间、随机数和固定的 `trigger.to` 不会触发重算。预览模拟设备命令时仍须等实际实体状态变化，不能假设命令一定成功。

```yaml
hold_action:
  - repeat:
      count: 2
      then:
        - set_css_variable: {variable: --flash, value: true}
        - delay: 150ms
        - set_css_variable: {variable: --flash, value: false}
        - delay: 150ms
  - while:
      condition: '[[[ return Number(cssVar("--remaining", 0)) > 0; ]]]'
      then:
        - action: js
          code: '[[[ setCssVar("--remaining", Number(cssVar("--remaining")) - 1); ]]]'
```

## 模板与子动作

参数和完整动作支持多行 `[[[ ... ]]]`。参数模板返回值，完整动作模板返回对象或列表。脚本在保存时编译，每个任务按需创建独立 Goja 运行环境，每步更新实体及 CSS 快照。`entity` 和 `states` 表示该步可见的实体，`trigger.kind/from/to/entity` 记录原始触发，`variables` 供本次任务跨步使用。

网关编译模板时分析读取范围，现有 YAML 无需增加依赖声明。直接比较 `cssVar("--page")` 或读取 `trigger`、`variables` 时可跳过实体表。固定 ID 和固定 helper 属性路径按需读取。动态键、枚举、别名及无法判定的表达式保留完整视图。一个步骤的多个参数共享同一份观察结果，下一步及 `wait_until` 重新检查时可看到新状态。模板内修改实体副本不会改写网关或其他任务。

动态访问使用按版本共享的只读 HA 数据。变更、删除和重连会更新后续视图，已运行步骤继续使用原视图。预览的主题和 CSS 覆盖仅作用于自身会话。仅需判断 CSS 变量是否等于常量时，也可直接写 `condition: {variable: --page, value: home}`。

```yaml
action: javascript
code: |
  [[[
    const next = Number(cssVar("--clicks", 0)) + 1;
    setCssVar("--clicks", next);
    if (next === 10) {
      runAction({action: "set-css-variable", variable: "--hint", value: "ready"});
    }
  ]]]
```

`cssVar`、`setCssVar`、`setCssGroup` 和 `runAction` 也可通过 `helpers` 使用。JS 成功返回后提交变量写入。`runAction` 仅用于独立 JS 步骤，子动作按调用顺序插入下一步之前，复用当前任务预算。动态产生的动作按数据校验，不二次编译生成的 JS 字符串。

## 调度和诊断

- 全局最多 4 个活动列表，等待最多 64 个，每来源最多等待 8 个。可调度任务中每连续处理 3 个交互任务后让一个普通任务先执行。运行中任务不会被优先级抢占。
- 同来源串行。queued 依次排队，single 拒绝重复触发。latest 只保留最后一个排队任务，普通列表继续执行，旧任务正在执行或随后进入 repeat、while、wait_until 时会取消。restart 直接取消该来源已有任务，待退出后启动最新任务。配置替换、会话关闭和会话过期取消对应任务。
- 对同一目标的写操作互斥，多个目标一次取得。HA 区域、设备及未知范围的调用与所有 HA 写入互斥。JS 可动态访问变量，因此模板求值和 CSS 写回期间保留整个 CSS 域。延时和服务等待期间释放 CSS 域。锁的范围为单步，跨步没有事务隔离。
- 配置中所有分支合计最多 64 步，嵌套最多 16 层。运行时控制节点、循环体每次执行和 JS 子动作合计最多 64 步。嵌套动作共用一个执行槽和一份变量上下文。delay 和 wait_until 等待时保留该槽，释放资源锁。避免四个任务同时等待还在队列中的动作。单次 JS 预算 25 ms，服务请求 10 秒，列表自开始运行起 180 秒。现有同步本机驱动无法强行中断，调用返回后再检查超时，期间保留槽位和资源锁。
- 任一步失败、取消或超时后停止。管理员可读 `GET /api/actions/status` 查看运行数、队列长度、峰值、累计结果和最近 100 条记录。记录包含来源、事件、动作名、步骤、等待和执行耗时，不记录动作参数。

## GPIO 命名脉冲

在管理后台的「输入输出 → 输出」选择脉冲模式，编辑序列后「应用到条目」，再「保存并应用」。旧条目保持持续输出。脉冲模式使用物理电平，不支持输出反转、启动恢复上次电平或后台直接设置高低电平。启用时立即切换到空闲电平，启动不会重发命令。后台命令下拉列表只允许执行已保存的序列。

弹窗默认使用「表单」。先填写空闲电平、启动保护和帧前后空闲时间，再用「新增片段」设置名称、电平、时长及可选的最短和最长时间。命令行的「＋」追加片段，选择框从左到右执行，「×」只移除该步骤。同一片段可重复使用，改名会同步更新命令引用。删除片段前需移除所有引用。

勾选「启用输入反馈」后选择输入实体，设置采样、确认超时和额外重试次数。在命令行选择自定义命令的预期反馈。表单和 YAML 共用波形预览，切换时校验并同步，错误留在当前模式修正。只切换视图会保留原始 YAML。修改表单后会重新生成 YAML，注释和排版不会保留。保存清单时后端存储结构化参数。

以下示例仅对应 PY32 的 15/50 ms 固件，GPIO97 输出，GPIO104 读取低有效反馈。升级网关不会自动替换已保存的协议参数。先在输入条目设置 GPIO104 上拉并反转。下面的内容可直接放入 GPIO97 的脉冲弹窗「YAML」页，省略外层 `pulse` 键。

```yaml
idle: low
startup_guard_ms: 500
idle_before_ms: 110
idle_before_mode: remaining
idle_after_ms: 60
symbols:
  S: {level: high, duration_ms: 15, min_ms: 9, max_ms: 24}
  L: {level: high, duration_ms: 50, min_ms: 40, max_ms: 65}
  G: {level: low, duration_ms: 15, min_ms: 9, max_ms: 24}
commands:
  turn_on: [S, G, L]
  turn_off: [L, G, S]
  toggle: [L, G, L]
feedback:
  entity: panel.input_gpio104
  precheck: auto
  samples: 3
  interval_ms: 5
  timeout_ms: 300
  retries: 1
```

命令名区分大小写，可用中文，不限制为三个动作。每条序列引用一个或多个已定义片段，时长为正整数毫秒。`min_ms`、`max_ms` 可选。启动保护、帧前后空闲时间默认 0。编辑器显示的单次时长含前后空闲，不含启动保护、反馈采样和重试。

```yaml
tap_action:
  action: call-service
  service: gpio_output
  target:
    entity_id: panel.output_gpio97
  data: turn_on
```

矩阵可将最后一行改为 `data: '[[[ return trigger.button.id; ]]]'`。命令必须返回字符串。目标是单个本机 GPIO 输出。调用方不能传入任意波形。未定义命令、时序越界、反馈失败均使当前动作链停止。Web 预览沿用「允许设备操作」权限，默认只模拟。HA 原生开关使用开关命令，命名服务在 HMI 本机执行。

标准 `switch.turn_on`、`switch.turn_off`、`switch.toggle` 和上述同名序列共用执行器。每次显式调用都会发送一次。若省略 toggle 序列，则根据稳定反馈选择相反的开关命令。缺少反馈或选中的序列时返回失败。

### 帧前空闲和脉宽诊断

- `idle_before_mode: fixed`（默认）每次等待完整的 `idle_before_ms`。`remaining` 在持有同一引脚、确认空闲电平时只补足缺口。启动保护可计入首次空闲。帧尾恢复空闲后先完整保留 `idle_after_ms`，随后才从帧前等待中抵扣已空闲的时间，包括帧后反馈耗时。发生执行错误或读回不一致时下次完整等待。
- 上例连续帧至少间隔 60 + 110 = 170 ms。三次稳定采样约需 10 ms，紧接上一条成功命令只需再等约 100 ms。长时间空闲后一次开关的标称时长为 15 + 15 + 50 + 60 + 10 = 150 ms，实际还受调度、I/O 和反馈变化影响。
- 输出条目的「脉宽诊断」和输出实体 `attributes.last_timing` 展示最近一次命令。`guard_us`、`idle_wait_us`、`idle_saved_us`、`precheck_us`、`feedback_us` 分别是启动等待、帧前等待、已复用时间、前置反馈和帧后反馈的累计微秒数。`prechecks` 是前置确认窗口次数。`sequence`、`count`、`segments` 只记录最后一次发送，超过 64 段保留前 63 段及末段。`actual_us` 按本段写入前到下次写入返回计时，包含软件和系统调用开销。相邻同电平片段仍按配置分段。判断物理脉宽请以逻辑分析仪为准。

### 反馈与重试

- `feedback` 可省略。无反馈时输出实体为 `unknown`，只确认波形执行结果。配置后采用本机 GPIO 输入实体的逻辑值，输入反转只生效一次。启动未稳定或读取失败时实体不可用。输出状态订阅跳过无反馈和不可用阶段。
- 默认每隔 5 ms 连续读取 5 次一致电平，单个确认窗口最长 300 ms。`feedback.precheck: always`（默认）每次发送前都确认当前状态。`auto` 仅在翻转、重试或输入有已知异常时前置采样。两种模式均在发送后等待稳定反馈。`turn_on` 预期 true，`turn_off` 预期 false，`toggle` 锁定首次发送前状态的反值。其他命令默认只检查反馈稳定性。需要确认目标的自定义命令可在 feedback 下加 `expect: {start: true, stop: false}`，并自行在 commands 中定义 start 和 stop。
- 按需模式下，显式 `toggle` 首发仍使用配置序列，重试改发锁定目标对应的 `turn_on` 或 `turn_off`，缺少相应命令则停止。省略 `commands.toggle` 时，`switch.toggle` 从首次发送开始就根据反馈选择固定开关序列，可减少长脉冲耗时。
- `retries` 表示额外发送次数，默认 0，范围 0～10。配置为 2 时最多发送三次。只有明确目标且超时后反馈稳定但仍不匹配才重试。重发前再次确认，若迟到的反馈已达到目标则结束。输入读取失败、未稳定、波形异常或任务取消都不重试。任务取消会等待已开始的波形结束并回到空闲。同一 GPIO 串行执行，发送时不能保存 GPIO 清单。
- 沿用 Action 单次服务 10 秒预算。保存时按启动保护加上所有尝试的单次波形时长及每次两个反馈超时窗口校验。该预算必须小于 10000 ms。命令数量受已有配置请求大小约束。
- 输出实体属性含 `mode`、`busy`、`feedback_entity`、`last_command`、`last_result`、`attempts`、`last_duration_ms`、`timing_error`，失败时含 `last_error`。中间脉冲不会作为开关状态发布。

Linux 用户态计时无法保证硬实时。PY32 的短脉冲若被延长到长脉冲区间，可能被解码为翻转。计时异常只能阻止后续执行，无法撤销已发出的边沿。反馈线反映 MCU 控制状态，不能验证机械触点，断线也可能被上拉读成关闭。建议在实测脉宽、反馈可靠性和延迟之前保持 retries 为 0。

## 本地回归

```sh
go test ./... -count=1
go vet ./...
go test -race ./backend -run 'TestAction|TestAutomation|TestHomeAssistant|TestGatewayWithoutPanel' -count=5
sh tests/editor.sh
sh tests/actions/check.sh
sh tests/p6/check.sh
```
