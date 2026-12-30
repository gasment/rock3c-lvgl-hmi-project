# 动态数据绑定协议 v1（P0–P4）

编辑画布按实际依赖复用上一次模板结果。`new Date(指定时间)`、`Date.parse(...)` 和 `Date.UTC(年, 月, 日)` 只做日期运算，编辑其他控件不会因此重新计算。执行到 `new Date()`、`Date.now()`、`Date()` 或 `Math.random()` 时，该模板会在下次草稿求值时重新执行。此机制不会启动额外定时器。需要按分钟刷新时使用 `helpers.timeAgo()` 或 `helpers.timerRemaining()`。

原生场景按最终编码计数，每个场景最多 16,384 条动态路由、32,768 条静态路由、2,048 个用户节点，二进制描述上限 3 MiB。系统 Toast 可另占 3 个节点。SCN 格式不变，超过 4,096 条动态路由需要同步升级网关、panel-link 和渲染器。动态路由用 uint32 槽号寻址，槽号从 0 开始。更新数量的高两位保留给背景刷新和列表修订。每个 WebSocket 消息仍限 24 MiB，包含 JSON 和场景描述等开销，每条文本值最多 4,096 字节。路由数与消息大小分别受限。

含图像的矩阵使用 SCN4 节点扩展 v2。每键在长按毫秒数后追加图宽，零表示纯文本键。非零时继续读取高度、适配、方向、间距、交叉轴和主轴对齐六个 uint32。资源与动画通过带 Item 的固定或动态路由传输，使用 bg_resource、icon_checked、icon_pressed、icon_disabled 和 animation_*。纯文本矩阵保留扩展 v1。网关和渲染器须同步升级。

按钮矩阵的 Anchor.Item 使用矩阵内键 ID。含矩阵的 v4 布局输出 SCN4，无矩阵沿用原协议。每节点在原有选项和可选动作字后增加小端 uint32 扩展字节数，普通节点为零。矩阵扩展 v1 包括标志、选择序号加一、行数、键数、每行键数和行优先键表。每键包含长度前缀的 ID 和文本、权重、控制位、受控位、动作掩码和长按毫秒数。每条静态和动态路由在状态后增加 uint32 子项号，零指整个节点，其余为键序号加一。运行期间仍按原绑定槽增量推送，详情见 [编码器](../scene/buttonmatrix_compile.go)。

P6 新增 [CSS 转译及全局变量](../csslv/README.md)。使用 `"mode":"css","source":"var(--name, fallback)"` 直接订阅，模板可用 `helpers.css("var(--name)")` 参与计算，或直接返回 `"var(--name)"`。支持公共计算变量。依赖键形如 `css:--name`。设备自动化值优先于持久化变量和布局默认值。

主题选择器 `panel.theme` 表示配置值（`auto`、`light`、`dark`）。只读文本传感器 `panel.theme_current` 表示切换延迟结束后实际生效的 `light` 或 `dark`。模板可用 `return states["panel.theme_current"].state` 或 `return theme.name`，两者与独立 Splash 使用同一生效值。

后端 0.3.0-3。网关支持编译、预览、持续订阅及 WebSocket 推送。首个接入实例见 [Status 验证前端](../../linux/lvgl-hmi/README.md)。预览不会写入布局，也不会执行设备动作。

## 公共计算变量

自动化功能框图增加一种只读输出节点，编辑器后续将其序列化为自动化文档的 `computed` 数组。它与 `automations`、`interval` 同级，不进入动作队列。通过已有管理员接口 GET /api/automation 读取完整文档，保留原有字段，合并以下字段后 PUT /api/automation。PUT 是全量替换，直接提交片段会覆盖原有规则。旧客户端也要保留 computed 字段。

```json
{
  "computed": [
    {
      "id": "total_power",
      "mode": "template",
      "type": "float",
      "source": "[[[\n const ids = ['sensor.kitchen_power', 'sensor.room_power'];\n return ids.reduce((sum,id) => sum + helpers.number(states[id]?.state, 0), 0);\n]]]",
      "fallback": 0
    }
  ]
}
```

最多 64 个公共变量，ID 区分大小写，匹配 `^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`，同名拒绝保存。公共变量只读实体及自身配置，不能相互引用。颜色推荐输出 string 再由目标绑定转换。公共变量支持除 color 外的绑定类型。它们可以供多个显示模板用 `computed.total_power` 读取，现有自动化动作脚本环境保持原样。保存时编译校验，运行时按快照先算公共变量，值未变时不唤醒只依赖该变量的模板。

## helpers.timerRemaining

`helpers.timerRemaining(entity, fallback)` 将 HA Timer 的剩余时间显示为 `HH:MM`，不足一分钟按一分钟计，超过一天累计小时。第一个参数支持控件的 `entity`、`states["timer.xxx"]` 或实体 ID 字符串。第二个参数是可选的缺省文本，默认为 `--:--`。

~~~yaml
entity: timer.room_fan
text: '[[[ return helpers.timerRemaining(entity); ]]]'
~~~

也可以在绑定其他设备的控件内直接指定计时器。

~~~yaml
text2: |
  [[[
    return "关机倒计时 " + helpers.timerRemaining("timer.room_fan", "未知");
  ]]]
~~~

- `active` 使用带时区的 `attributes.finishes_at` 与网关当前时间计算差值。结束时间已过时显示 `00:00`。请保持网关和 HA 时钟同步。
- `paused` 读取 `attributes.remaining`，例如 `0:59:01` 显示 `01:00`。暂停期间保持不变。
- `idle` 显示 `00:00`。实体缺失、不可用、状态未知或必需属性无效时显示缺省文本。

实体状态和属性变化立即触发重新计算。仅运行且尚未到期的倒计时订阅自然分钟刷新，同一订阅与 `helpers.timeAgo()` 共享时钟。显示跨档最多延后约一分钟，HA 提前结束或切换为空闲时会随实体更新。无需 `panel.datetime`、自动化、CSS 变量或 `computed`。Action 模板只在执行时求值一次。精确触发动作应以 HA 计时器事件或状态为准。

## helpers.timeAgo

`helpers.timeAgo(timestamp, fallback)` 将带时区的 RFC3339 时间字符串（包括 HA 和本机实体的 `last_changed`、`last_updated`）、Unix 秒数或 JavaScript 毫秒数转换为相对时间。数值绝对值达到 100000000000 时按毫秒解析。无效或缺失时间默认返回 `--`，第二个参数可指定其他字符串。

~~~yaml
entity: panel.output_gpio97
text: |
  [[[
    if (!entity?.available) return "未知";
    const label = entity.state === "on" ? "打开"
                : entity.state === "off" ? "关闭" : "未知";
    return label + " · " + helpers.timeAgo(entity.last_changed);
  ]]]
~~~

未来时间和不足 60 秒显示「刚刚」，之后按已满的分钟、小时或 24 小时显示，如 `15m前`、`3h前`、`2d前`。实体变化立即重新计算。有效调用按需订阅网关的自然分钟边界，显示值跨档时最多延后约一分钟。无需另配 interval、computed 或读取 panel.datetime。板端和实时预览每条订阅复用一个时钟，编辑画布按网关返回的时间增量刷新。Action 模板按执行时刻计算一次。

本机实体的 `last_changed` 和 `last_updated` 由网关在发布时统一维护，格式为 UTC RFC3339 时间。JS 绑定、编辑预览、自动化和 Action 读取同一份时间。状态变化更新两者，仅属性变化只更新后者，重复采样和重新订阅不会重新计时。HA 实体继续使用 HA 提供的时间戳。

网关在数据目录的 `entity_history.json` 保存各实体最近一次时间及状态、属性摘要。重启后只用真实读数比对摘要，不向设备写回状态。同一状态沿用原时间，发生变化时以重启后首次确认的时间为准。服务停止期间发生过几次切换无法推断。启动时临时不可用的读数最多等待 30 秒再确认，期间控件仍读取实际状态。首次升级无记录时，从首次确认开始计时。

普通控制和 GPIO 约 2 秒合并写入一次，高频采样约 5 分钟合并一次，正常退出时写完待保存记录。突然断电可能丢失尚未写入的变化。`panel.datetime`、`panel.runtime` 和无状态按钮仅在内存中计时。历史文件不存放实体原值或原始属性。以上机制不改变原始 SSE 数据结构。

## helpers.isLegal

`helpers.isLegal(path, type, min, max)` 和 `helpers.state(path, fallback)` 在动态绑定、预览、公共计算变量和 Action 模板中共用实体路径。绑定跟踪路径所属的实体，实体或属性暂时缺失时也能在后续更新时重新求值。

- `panel.runtime` 和 `panel.runtime.state` 都读取实体状态。
- `sensor.host.attributes.mem_used_percent_raw` 读取属性。嵌套对象和数组用点号逐级访问，例如 `panel.wifi_scan.attributes.networks.0.ssid` 读取首项的 SSID。
- `isLegal` 返回布尔值。实体不可用、路径缺失、值为 null、纯空白、unknown 或 unavailable 时均返回 false。
- `state` 读取原值，仅在值缺失或为 null 时使用 fallback，省略 fallback 时返回 undefined。它保留 0、false 和空字符串，也不会过滤不可用状态。需要过滤时先用 `isLegal`。

类型可以直接写只读名称或同名字符串。float 和 number 接受有限数值或十进制数字字符串（允许正负号、小数、科学计数法和首尾空白）。int 另要求转换结果为 JS 安全整数。bool 仅接受布尔值，string 仅接受有效字符串。HA 的 "on"、"off" 属于字符串。数值类型可附加有限数值上下限，含边界。只限上界可写 `helpers.isLegal("panel.runtime", float, undefined, 3600)`。

```yaml
text: >-
  [[[
    const id = "panel.wifi_signal_dbm";
    return helpers.isLegal(id, float) ? helpers.state(id) + " dBm" : "--";
  ]]]
```

读取内存占用率并保留一位小数，假设原值已是百分数。

```yaml
text: |
  [[[
    const path = "sensor.host_stats.attributes.mem_used_percent_raw";
    return helpers.isLegal(path, float)
      ? Number(helpers.state(path)).toFixed(1) + "%"
      : "--";
  ]]]
```

## 预览请求

管理员登录后以 application/json 调用 POST /api/bindings/preview。每次 1–64 个绑定，上限 256 KiB，同一网关并发预览返回 429。每次使用当前自动化文档和最新网关快照。revision 只用于关联预览请求，不改变 /api/layout 的版本控制。

```json
{
  "version": 1,
  "revision": 18,
  "bindings": [
    {
      "id": 1,
      "target": {"page":"home","widget":"power","property":"text"},
      "mode": "template",
      "type": "string",
      "source": "[[[ return computed.total_power.toFixed(1) + ' W'; ]]]",
      "fallback": "-- W"
    },
    {
      "id": 2,
      "target": {"page":"home","widget":"power","property":"text_color","part":"main","state":"default"},
      "mode": "template",
      "type": "color",
      "source": "[[[ return computed.total_power > 3000 ? '#FF453A' : '#FFFFFF'; ]]]",
      "fallback": "#FFFFFF"
    },
    {
      "id": 3,
      "target": {"page":"home","widget":"brightness","property":"value"},
      "mode": "entity",
      "entity": "light.living_room",
      "path": "entity.attributes.brightness",
      "type": "int",
      "fallback": 0
    }
  ]
}
```

成功响应包含 version、revision、results 及 computed_errors。每项结果包含数字 id、标准化 value、dependencies，求值失败时另有 error，使用 fallback 或 null。示例中的亮度实体缺失时只有第 3 项回退。编译或结构错误整批返回 400。锚点由 page、widget、property、part、state 组成，后两项默认 main、default。每个锚点及非零 uint32 ID 在文档内唯一，实际 LVGL 属性注册表由 P4 校验。

## 数据和脚本

- static 使用 value。entity 默认读取 entity.state，也支持 entity.entity_id、entity.available、entity.last_changed、entity.last_updated、entity.attributes.brightness 及 entity.attributes.rgb_color.0 这样的点路径。直读不执行 JS。
- template 使用完整的多行 `[[[ ... ]]]`，严格模式函数体，显式 return 标量。可选 entity 字段指定主实体。states[id] 与 hass.states[id] 是同一只读对象，缺失返回 undefined。variables、config 来自该绑定，theme.name 来自网关。支持常用 JS 数组、解构、可选链、空值合并及模板字符串。无 DOM、设备动作或异步返回值。Date 和随机数本身不会触发更新。
- 实体保留原始 state 类型和 attributes，附加 entity_id、last_changed、last_updated 和 available。HA 时间优先原样保留。无源时间时使用本进程首次观察或变化时的 UTC RFC3339Nano，纯属性变化只更新 last_updated。预览间未观察到的中间状态无法还原。state 为 null、unknown 或 unavailable 时 available 为 false。旧 SSE 实体结构保持原样。
- helpers 提供 state(id,fallback)、attr(id,key,fallback)、available(id)、number(value,fallback)、clamp(v,min,max)、map(v,inMin,inMax,outMin,outMax)、formatNumber(v,precision)、localize(entity) 和 colorMix(a,b,ratio)。localize 仅拼接状态与单位，不含 HA 翻译。
- bool 要求布尔值。int 为有符号 32 位整数，float 为有限数，均接受十进制数字字符串。color 输入 #RRGGBB，输出 RGB 整数。string、resource、font、enum 需要不超过 4096 字节且无 NUL 的字符串。资源存在性由后续场景编译器校验。
- 模板上限 16 KiB，调用栈 128，单次 JS 调用软超时 15 ms。每批按实体和属性复用嵌套数据的 JSON 编码，各运行时独立解析和冻结，跨批不复用。每个引擎最多保留 96 个节点各自独占的 Goja 运行时，1024 次后轮换，异常或超时丢弃。只在调用期间关联快照。模板须为纯函数，不依赖或修改 JS 全局状态。仅用于可信管理员模板。执行超时不能限制全部原生函数耗时、内存或编译资源。

## 显示模板超时恢复

- 仅 JS 执行超时会触发补算。每个模板可用新运行时立即重试一次，每批最多额外执行 4 次。仍超时时，持续订阅和编辑草稿分别在上一批结束后等待 100 ms、500 ms、2 s，最多延迟补算三轮。延迟补算不再叠加即时重试，每批最多取 4 个到期任务，同一 CSS 声明的多个属性一起处理。
- 重新读取最新快照，沿用正常的依赖传播。实体提前恢复就取消相应的计时。临时保留同一目标的有效显示值，无有效值或重试耗尽时使用 fallback。动态列表槽位、已切换的实体和已变更的同级输入不复用旧内容。解析失败的动态目标不再供动作使用。实体确实返回空值时按原模板处理。
- 订阅使用 `engine.NextRefresh()` 获取分钟刷新与补算中最早的期限。到期后即使没有新的实体事件，也要用最新快照调用 `Evaluate`。编辑草稿通过 `X-Edit-Refresh-Ms` 通知浏览器。单次求值请求和 Action 不会被定时重放。

## Go 接入

`binding.Compile(doc, public)` 创建单消费者引擎，文档内复用编译程序。保持输入和快照在使用期间不可变。首次 `engine.Evaluate(snapshot)` 返回所有绑定。后续传入完整最新快照和变更 ID，例如 `engine.Evaluate(snapshot, "panel.temperature")`。新增或删除实体时同时传入该 ID 和 `@keys`，主题变化传 `@theme`，全量重置传 `*`。布局、配置或公共变量定义变更后重新编译。

运行时跟踪实际实体访问、缺失项、枚举及 computed 访问。成功后替换依赖，失败时保留上次依赖并合并本次读取。直读输出无变化时省略结果。JS 返回受影响模板的结果，WebSocket 再过滤未变化输出。预览每次独立编译并全算。持续订阅使用两个常驻 Worker 和有界任务队列，公共变量先于控件执行。网关主锁不覆盖 JS 执行。

## 持续订阅

管理员 PUT /api/layout 的 layout 对象可包含 bindings 数组，格式同预览。通过现有布局 revision 校验后保存，语法或锚点冲突返回 400。订阅端不上传脚本。本机面板使用 IPv4 回环、X-HMI-Display-Key 和无 Origin 的 WebSocket 连接 /api/panel/bindings，最多四个连接。

```json
{"op":"subscribe","revision":1,"generation":1,"pages":["status"]}
```

页面变更发送更大 generation，同一代 seq 从 1 开始。snapshot 发送 routes（数字 ID 到锚点）和 values（数字 ID 到标准化数值）。patch 仅推送变化的值或错误状态，errors 和 computed_errors 记录失败。at_us 是开始求值的 Unix 微秒时间，eval_us 为求值时长。重连重新订阅并等待快照。布局版本失配关闭连接，客户端需重载布局。自动化更新重编译并重发快照。

每个连接独立维护最新状态，复用网关的 HA 变更 ID 集合和本机快照。通知采用容量 1 的通道和 5 ms 合并窗口。写入限时两秒，慢连接仅积累变更 ID 和最新值，不阻塞实体生产者。上游 HA 事件仍沿用既有约 100 ms 合并策略。

从根目录按项目 README 配置 Go 1.26 环境后执行 `go test ./...`。协议与引擎用例位于 engine_test.go，管理员接口、HA 时间、自动化配置联调用例位于 ../binding_gateway_test.go。

## 本机日历 panel.calendar

本机日期传感器按日更新。使用 `entity: panel.calendar`，通过 `entity?.attributes?.lunar_text` 读取农历和节气，不依赖秒级时钟。自定义 API 可补充节日、法定假日和调休。[字段、配置示例和缓存规则](../calendar/README.md)。

## 本机日期时间 panel.datetime

`state` 为 Unix 时间戳，单位为秒。`attributes` 中的 `year`、`month`、`day`、`hour`、`minute`、`second` 和 `weekday` 都是整数，按板端系统时区从同一时刻读取。月份为 1～12，小时为 0～23，星期一为 1，星期日为 7。绑定按需订阅秒更新，模板只在需要倒计时时读取时间即可。

下面是 HA 定时器文本控件的示例。请替换 `entity`，并确保面板系统时间准确。

~~~yaml
entity: timer.demo_ac
text: |
  [[[
    if (entity?.state === "idle") return "00:00:00";
    if (entity?.state === "paused") return entity.attributes?.remaining ?? "--:--:--";
    if (entity?.state !== "active") return "--:--:--";
    const end = Date.parse(entity.attributes?.finishes_at);
    const now = Number(states["panel.datetime"]?.state);
    if (!Number.isFinite(end) || !Number.isFinite(now)) return "--:--:--";
    const left = Math.max(0, Math.ceil(end / 1000) - now);
    return [Math.floor(left / 3600), Math.floor(left / 60) % 60, left % 60]
      .map(n => String(n).padStart(2, "0")).join(":");
  ]]]
~~~

`Date.parse` 的结果单位为毫秒。转换到秒后再与 `panel.datetime` 相减，跨天时无需额外处理。
