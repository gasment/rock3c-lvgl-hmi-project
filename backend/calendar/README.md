# 日历传感器

在后端 Web 的「传感器」页面找到「日历传感器」。默认开启内置历表，无需联网。时间和公历日期取板端系统时区，农历按[香港天文台公历与农历对照表](https://www.hko.gov.hk/tc/gts/time/conversion.htm)发布的公历日期查表。范围为 1901 至 2100 年，干支年与生肖在正月初一变更。后续若天文台更新远期数据，可用 `tools/calendar/generate.py` 重建历表并重新校验。

## 文本控件

```yaml
entity: panel.calendar
text: |
  [[[ return entity?.attributes?.lunar_text ?? "--"; ]]]
```

2026 年 11 月 22 日显示「丙午马年 · 十月十四 · 小雪」。11 月 29 日没有节气，显示「丙午马年 · 十月廿一」。节日单独保存在 `festival` 中。需要同时显示节日时可使用以下模板。

```yaml
entity: panel.calendar
text: |
  [[[
    if (!entity?.available) return "--";
    const a = entity.attributes;
    return [a.lunar_text, a.festival].filter(Boolean).join(" · ");
  ]]]
```

| 字段 | 示例或约定 |
|---|---|
| `state` | 本地日期，如 `2026-11-22`。禁用或无有效数据时为 `unavailable` |
| `attributes.lunar_year`、`zodiac` | 丙午、马 |
| `lunar_month`、`lunar_day` | 十月、十四。闰月包含「闰」，十一、十二月使用「冬月」「腊月」 |
| `solar_term`、`festival` | 当天节气、节日。无信息时为空串 |
| `is_holiday`、`is_workday` | 布尔值或 `null`。离线表不推断法定假日和调休，判断时推荐使用 `=== true` 或 `=== false` |
| `lunar_text` | 干支生肖年、农历月日和当天节气的组合文本 |
| `source` | `local` 表示内置历表，`api` 表示已合入 API 数据，包括读取当日缓存 |

## 自定义 API

1. 选择「自定义 API」。使用 GET 或 POST，在请求地址和 POST 请求体中可用 `{date}`、`{year}`、`{month}`、`{day}`。例如 `https://example.com/calendar?date={date}`。日期为 YYYY-MM-DD，月日均补齐两位。请替换为实际服务的地址。
2. 请求头是 JSON 对象，例如 `{"Authorization":"Bearer YOUR_TOKEN"}`。POST 默认使用 `application/json`。测试会向配置的目标实际发送一次请求，请使用只读查询接口。请求超时可设 200～30000 ms，最多重试 5 次，间隔为 1000～3600000 ms。测试不重试、不改实体、不写入缓存。
3. 先点「测试请求」查看脱敏响应。映射全空时自动读取顶层同名字段。任一映射非空时只读取指定路径，其余农历、生肖和节气由内置表补齐。路径从根对象开始，数组下标从 0 开始。
4. 例如接口返回以下 JSON 时，只需在「节日」中填 `data.days[0].name`，在「法定假日」中填 `data.days[0].holiday`，在「工作日」中填 `data.days[0].work`。

```json
{"data":{"days":[{"name":"元旦","holiday":true,"work":false}]}}
```

5. 确认映射结果后选择「保存并应用」。文本字段最长 128 个字符。节日和节气允许空串或 null，布尔字段支持布尔值、0、1、对应字符串及 null。显式路径不存在或类型不符合时整次请求失败，避免部分字段误用。外部接口提供的年月日应按表中示例返回中文文本。

## 刷新与隐私

- 每日零点切换日期。每分钟检查日期是否因系统校时而改变，同日不重复换算或通知绑定。日期切换时清除昨日的节假日数据。
- 开启回退时，请求期间或请求失败均可读取当天离线值。关闭回退时在取得有效响应前实体不可用。开启回退不影响重试，重试耗尽后可再次保存配置重新发起。Web「刷新状态」只重新读取网关状态。
- 网关将配置写入数据目录的 `calendar.json`，API 成功后将映射结果写入 `calendar-cache.json`。两者权限为 0600。配置文件含明文请求信息，备份时按密钥管理。仅同一天且 API 配置匹配的缓存可复用。管理页用 `********` 保留已存请求地址、请求头值和请求体，改地址后须重填凭证。切回离线或禁用时保留已保存的 API 设置。
- 使用可信的 HTTP(S) 接口，携带凭证时推荐 HTTPS。支持其他局域网设备。限制回环、本机、链路本地等目标，不跟随重定向。响应需为不超过 256 KiB 的 JSON 对象或数组。测试预览会遮蔽常见凭证字段和识别到的请求凭证，避免使用包含无关敏感数据的接口。
- 管理端使用 `GET /api/sensors/calendar` 查看配置和状态，`PUT /api/sensors/calendar` 保存，`POST /api/sensors/calendar/test` 测试。写入和测试均提交配置对象，使用已有的管理员登录会话。
