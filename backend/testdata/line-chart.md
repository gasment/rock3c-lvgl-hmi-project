# 折线图兼容性测试示例

```yaml
name: 每日用电
point_count: 5
min: 0
max: 40
show_state: true
layout:
  gap: auto
styles:
  container:
    background: var(--container-bg, white)
    border-radius: 16px
    padding: 24px
  line:
    color: "#247ADD"
    width: 3px
  point:
    size: 9px
  name:
    font-size: 16px
  state:
    font-size: 15px
points:
  - {name: "12-01", value: 18}
  - {name: "12-02", value: 26}
  - {name: "12-03", value: null}
  - {name: "12-04", value: 28}
  - {name: "12-05", value: 24}
```

```yaml
name: 温度对比
point_count: 4
min: 10
max: 35
show_name: true
show_state: true
layout:
  gap: 100px
styles:
  container:
    padding: 26px
    background: var(--container-bg, white)
    border-radius: 16px
    border: "1px solid #E1EAF5"
  line:
    width: 3px
    opacity: 0.95
    line_1:
      color: "#2178DF"
    line_2:
      color: "#E98244"
  point:
    size: 8px
    border-width: 1px
    border-color: white
  x_axis:
    color: "#8094AC"
    width: 1px
    opacity: 0.8
  state:
    font: ha_light
    font-size: 15px
  name:
    font-size: 16px
points:
  - name: "08:00"
    value_line_1: 23.3
    value_line_2: 15.8
    state_display_line_2: >-
      [[[ return variables.point_value?.toFixed(1) + " °C"; ]]]
  - name: "12:00"
    value_line_1: 26.2
    value_line_2: 19.4
    state_display_line_1: "26.2 °C"
    show_state_line_2: false
    styles:
      line_1:
        width: 5px
      point_line_1:
        size: 12px
      state_line_1:
        color: "#2178DF"
        font-weight: bold
  - {name: "16:00", value_line_1: 24.6, value_line_2: null}
  - {name: "20:00", value_line_1: 22.7, value_line_2: 17.5}
```

```yaml
name: 最近六天用电
entity: sensor.daily_power
point_count: 6
min: 0
show_state: true
variables:
  days: 6
styles:
  container:
    padding: 22px
  point:
    size: 8px
    color: >-
      [[[ return variables.point_value >= 20 ? "#2178DF" : "#69CB91"; ]]]
points:
  - &daily_point
    name: |-
      [[[
        const detail = entity?.attributes?.detail ?? {};
        const count = variables.days;
        const date = Object.keys(detail).sort().slice(-count)
          .at(variables.point_index - count);
        return date ? date.slice(5) : "";
      ]]]
    value_line_1: |-
      [[[
        const detail = entity?.attributes?.detail ?? {};
        const count = variables.days;
        const date = Object.keys(detail).sort().slice(-count)
          .at(variables.point_index - count);
        const raw = date ? detail[date] : null;
        if (raw == null || String(raw).trim() === "") return null;
        const value = Number(raw);
        return Number.isFinite(value) ? value : null;
      ]]]
    state_display_line_1: >-
      [[[ return variables.point_value == null ? "" : variables.point_value.toFixed(2); ]]]
  - *daily_point
  - *daily_point
  - *daily_point
  - *daily_point
  - *daily_point
```
