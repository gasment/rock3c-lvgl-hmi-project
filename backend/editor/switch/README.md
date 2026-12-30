# 开关 switch

控件使用一个原生 `lv_switch`。容器、轨道和手柄对应 MAIN、INDICATOR 和 KNOB。下面的配置可粘贴到开关属性的 YAML，实体 ID 需要换成实际可控制的实体。

```yaml
width: 72
height: 40
entity: light.desk
checked: {entity: light.desk}
disabled: false
anim_duration: 180
sync_timeout: 3000
tap_action:
  action: toggle
styles:
  container:
    default:
      background: transparent
      border-radius: 999px
      padding: 2px
    focused:
      outline: '2px solid #38bdf8'
  track:
    default:
      background: '#64748b'
      border-radius: 999px
    checked:
      background: 'var(--switch-on, #14b8a6)'
    disabled:
      background: '#475569'
  knob:
    default:
      padding: -4px
      background: '#ffffff'
      border-radius: 999px
    pressed:
      padding: -2px
    checked_pressed:
      padding: -1px
    disabled:
      background: '#94a3b8'
```

## 交互与同步

- `checked` 和 `disabled` 默认均为 false，可填写布尔值、实体引用或返回布尔值的模板。直接读取实体 state 时支持 on 和 off。已有顶层 entity 时，也可以写 `checked: '[[[ return entity?.state === "on"; ]]]'`。
- 当 tap_action 是单个 toggle 且目标是唯一的固定实体时，省略 checked 或填写布尔值都会自动跟随该实体。例如 `tap_action: {action: toggle, entity: switch.desk}` 会订阅 switch.desk。显式 checked 实体、模板或 CSS 变量优先。动作列表包含多步、目标为模板或涉及多个实体时，请明确配置 checked。
- 没有自动关联时，静态 checked 指定本地初始值，重载场景恢复初始值。控制设备须显式配置 tap_action。Web 模拟动作不会写入真实设备，若无状态确认会超时回滚。
- 短按松开后立即切换。等待期间，反向回传只更新回滚值，匹配的回传结束等待。连续点击以最后一次为准并重新计时。动作失败也等待超时，届时恢复最近收到的有效状态。回滚不重复发送动作，之后的实体变化仍会生效。
- `sync_timeout` 控制等待时间，默认 3000 毫秒，范围 1–600000。仅动态 checked 使用。`anim_duration` 控制手柄滑动时长，默认 180 毫秒，范围 0–10000，0 关闭动画。
- 配置 hold_action 后，达到 hold_trigger_time（默认 500 毫秒）触发长按，不额外切换。禁用时不能操作。

## 样式

三个部件分别支持 default、checked、pressed、checked_pressed、disabled、checked_disabled、focused、hovered。未覆盖的属性沿用基础样式。颜色可使用全局 CSS 变量。

容器 padding 控制轨道内缩。手柄 padding 沿用 LVGL 的外扩语义，负值内缩。例如高度 40px 的横向开关，手柄 padding 为 -4px 时直径为 32px。轨道不接受独立 padding。启用动画后手柄位置连续变化，状态色随状态切换。
