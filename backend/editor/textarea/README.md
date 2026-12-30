# 输入框、全局键盘和数字验证

布局编辑器的控件列表提供「输入框」和「加密数字密码键盘」。输入框使用原生 lv_textarea，所有输入框共用一份顶层软键盘。加密数字密码键盘在容器内独立工作。没有输入框的场景不会创建软键盘。

## 输入框

以下 YAML 可直接贴入输入框控件。提交时把普通文本写入会话变量。

```yaml
width: 400
height: 60
placeholder: 请输入名称
one_line: true
password: false
max_length: 128
keyboard:
  enabled: true
  mode: text
  auto_show: true
  auto_hide: true
  avoid_overlap: auto
  enter_key: done
styles:
  container:
    default: {background: '#ffffff', border-radius: 10px, padding: 10px, border: '1px solid #94a3b8'}
    focused: {border-color: '#247ade'}
  text:
    default: {font-size: 20px, color: '#172033', align-self: center}
  placeholder:
    default: {color: '#64748b'}
  cursor:
    focused: {border-color: '#247ade'}
on_submit:
  - action: set-css-variable
    scope: session
    variable: --display-name
    value: '[[[ return trigger.text; ]]]'
```

- 单行输入框默认在扣除边框和内距的内容区垂直居中。可在属性面板的「文字垂直对齐」或 styles.text.default.align-self 选择 start（顶部）、center（居中）、end（底部），可在 focused 和 disabled 中覆盖。占位文字、光标和正文共用位置。多行框保留从顶部开始的滚动排版。
- text、disabled 支持统一动态绑定。绑定值变化会覆盖本地编辑值。程序写入不会触发 on_change。普通输入框绑定动态 text 时，在重新获得焦点或自身、父容器、弹窗重新显示时恢复最近一次收到的绑定值。提交被拒绝且实体未变化时，下一次打开会丢弃本地草稿。静态文本与未绑定输入框保留本地编辑。max_length 支持 1–256 个字符，默认 128。
- on_focus、on_blur、on_change、on_submit 使用统一 Action，可填单动作或列表。没有配置事件时按键编辑在本机完成。普通框通过 trigger.text 读取事件发生时的内容。password 为 true 或 mode 为 password 时仅支持单行，不允许预填，默认不传明文。显式开启 expose_password 后仅 on_change 和 on_submit 的 trigger.text 带明文。此设置不适用于数字验证键盘。
- mode 允许 text、password、number、decimal、ip、email、url。模式决定键位，数据格式由业务校验。enter_key 允许 done、next、search、send、go、newline。next 按编译后的场景顺序寻找后续可用输入框，newline 需要 one_line 为 false。搜索和发送由 on_submit 定义。
- auto_show 控制从关闭状态自动拉起，auto_hide 控制完成和点击外部时收回。Hide 可手动关闭。avoid_overlap 默认 auto，临时上移输入框所在的根元素或弹窗，收回时恢复。none 关闭避让。切换焦点不重复播放打开动画。
- 两个 Action 分别为 `{action: show-keyboard, target: textarea_1}` 和 `{action: hide-keyboard}`。在弹窗内可先执行 open-popup，再指定弹窗内的输入框。编辑模式不接管输入，实时预览支持操作。

密码框自身、所在容器、页面或弹窗开始隐藏时，板端和实时预览会清空输入框并恢复 placeholder。仅收起软键盘、失焦、禁用或被另一弹窗遮挡时保留输入。清空不触发 on_change，不改动已写入的 CSS 变量。

## Wi-Fi 密码写入会话变量

输入框保持遮挡，开启后每次编辑都将完整明文写入当前会话。会话内模板和预览页可读取该值，关闭弹窗不会自动清除。避免持久化，切换网络时注意清除旧密码。

```yaml
password: true
expose_password: true
on_change:
  action: set-css-variable
  scope: session
  variable: --setting-wifi-password
  value: '[[[ return trigger.text; ]]]'
```

连接按钮读取选中的 SSID 和当前会话密码。连接异步执行，最终结果查看 panel.wifi_connection 的 attributes.status 和 attributes.error。

```yaml
tap_action:
  action: perform-action
  perform_action: switch.turn_on
  entity: panel.wifi_connection
  data:
    ssid: '[[[ return cssVar("--setting-wifi-ssid", ""); ]]]'
    password: '[[[ return cssVar("--setting-wifi-password", ""); ]]]'
```

需要显式清除上述会话变量时，在读取密码之后或下次打开弹窗之前执行以下动作。scope 应与写入时一致。

```yaml
- action: set-css-variable
  scope: session
  variable: --setting-wifi-password
  value: null
```

## 全局设置

编辑器顶部「键盘」打开 YAML 配置，应用到草稿后还需保存布局。高度为 160–600 px，默认 340。repeat_delay 为 120–2000 ms，repeat_interval 为 25–500 ms。Shift 单击切换大小写，双击锁定。按住 Del 连续删除，左右滑动 Space 移动光标。符号页用 #+= 切换第二组符号。不包含拼音。

```yaml
keyboard:
  height: 340
  layout: qwerty
  enterEffect: bottom
  enterDuration: 220
  exitEffect: bottom
  exitDuration: 180
  popover: true
  repeat_delay: 400
  repeat_interval: 60
  styles:
    container: {background: '#dce2ec', padding: 8px, gap: 6px}
    items:
      container:
        default: {background: '#ffffff', border-radius: 10px}
        pressed: {background: '#bedaff'}
      text:
        default: {color: '#172033', font-size: 24px}
```

## 加密数字密码键盘

在「键盘 → 数字密码管理」输入独立密码 ID、新 PIN 和当前管理员密码。设置或删除立即生效，布局撤销不会修改 PIN。仅在可信连接下操作。没有出厂 PIN，示例 admin 是自定义 ID。位数需与配置一致，保留前导零。布局导出不包含 PIN，迁移到新设备后要单独设置。

```yaml
width: 360
height: 460
password_id: admin
length: 6
auto_submit: true
clear_on_error: true
styles:
  container: {background: '#e2e8f0', padding: 12px, gap: 8px}
  indicator:
    default: {background: '#94a3b8'}
    filled: {background: '#247ade'}
    error: {background: '#dc2626'}
  items:
    container:
      default: {background: '#ffffff', border-radius: 12px}
      pressed: {background: '#bfdbfe'}
    text:
      default: {color: '#172033', font-size: 24px}
on_success:
  - action: close-popup
on_error:
  - action: none
```

长度 4–12 位。C 清空，Del 退格，OK 确认。auto_submit 关闭时必须手动确认。示例放在验证弹窗内，普通页面请按需替换成功动作。建议将受保护的动作直接写入 on_success。该控件只控制这条动作链，不改变其他入口的权限。

自动提交或点击 OK 提交后，指示点暂时切换为左右往返的条形动效，表示网关正在校验。动效沿用 filled 配色，返回结果后恢复指示点。此时键盘忽略重复按键，校验通过后才触发成功动作。无需重新设置已有 PIN。

网关在数据目录 pins 下独立保存加盐 scrypt 摘要。连续错误 5 次按密码 ID 暂停 30 秒，计数保存在进程内。实时预览与面板共用 PIN 和失败计数，预览中的设备动作仍由「允许设备操作」控制。
