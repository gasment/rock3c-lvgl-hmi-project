# 全局 Toast

在布局编辑器顶部打开 **Toast**，修改 YAML 后点「应用到草稿」。进入预览并点击配置了动作的控件即可试用。保存布局后生效。未配置时也能调用，导出布局包含这份全局设置。

## 调用

```yaml
tap_action:
  - action: toast
    type: info
    message: '[[[ return "正在连接 " + cssVar("--setting-wifi-ssid"); ]]]'
    duration: 0
  - action: set-css-variable
    variable: --connecting
    value: "yes"
```

显示命令收到板端回执或进入队列后，执行链立即继续。计时器独立于 Action 工作线程。上例会立即写入变量，提示一直保留到被替换或关闭。可由连接结果自动化更新提示。

```yaml
action: toast
type: success
message: 已连接
duration: 2000
position: top
offset_x: -60
offset_y: 20
mode: replace
```

- `message` 必填，纯文本或返回字符串的 JS 模板，最多 1024 个 UTF-8 字节。长消息换行，超出固定高度或最大高度的部分裁剪。
- `type` 默认 info，可选 success、warning、error。用 `icon` 指定图片资源 ID，`none` 取消类型图标。
- `position` 可选 top、center、bottom。上下位置按全局 `offset` 留边，居中时忽略这项留边。
- `offset_x` 和 `offset_y` 在上述位置基础上移动，三个位置都生效。单位为整数像素。X 向右为正，范围 −1280 到 1280。Y 向下为正，范围 −800 到 800。移动超出屏幕的部分会被裁剪。
- Action 可单独覆盖任一轴，支持返回整数的 JS 模板。省略的轴继承全局值，填 0 可取消该轴的全局偏移。每条消息单独保存偏移。例中若全局 `offset: 40`，提示会向左移 60px，上边缘距屏幕顶部 60px。
- `duration` 为入场后的停留毫秒数，范围 0 到 600000。0 表示常驻。动作也接受 `2s` 等时长。
- `mode: replace` 替换当前消息并清空等待队列。`queue` 按顺序等待，最多 16 条。相同文本、图标、类型及位置合并，当前提示重新计时，等待中的提示更新停留时间。满队列再追加新消息会按 Action 失败规则中止该执行链。
- `action: toast_close` 关闭当前提示，退场后显示下一条。加 `clear: true` 一并清空等待队列。没有当前消息时关闭操作可重复执行。

## 全局配置

```yaml
toast:
  position: bottom
  offset: 40
  offset_x: 0
  offset_y: 0
  width: auto
  min_width: 120
  max_width: 800
  height: auto
  min_height: 64
  max_height: 240
  icon_size: 28
  duration: 2500
  mode: replace
  enterEffect: rise
  enterDuration: 180
  exitEffect: fade
  exitDuration: 140
  styles:
    container:
      background: '#243044'
      border-radius: 18px
      padding: 0px 20px
      gap: 12px
    text:
      color: '#ffffff'
      text-align: center
      # font-family: ha_light
      # font-size: 22px
    image:
      opacity: 1
  types:
    success:
      # icon: ok_icon
      styles:
        container: {background-color: '#137553'}
        text: {color: '#ffffff'}
    warning:
      styles:
        container: {background-color: '#985407'}
    error:
      styles:
        container: {background-color: '#b83242'}
```

`width` 和 `height` 可以独立设为 `auto` 或整数像素，省略时仍为 420 × 64。`min_width`、`max_width` 默认 100、1280，`min_height`、`max_height` 默认 32、800。限制使用正整数像素，最小值不能超过最大值，固定尺寸也受限制。

自动宽度计入文字、图标、间距和内边距。先确定宽度，再按换行结果确定自动高度。顶部和底部定位还会为 `offset` 留出空间。偏移使用整数像素。

动效复用容器显隐驱动，支持 enter/exit 的 Effect、Duration、Distance、Scale、Drop。样式经统一 CSS 转译，可引用全局变量和 JS 模板。字体放在公共 styles.text，类型下覆盖容器样式以及文字颜色、字号、字距和对齐。类型背景优先于公共背景。使用图标或字体前先在资源管理注册。

板端在 LVGL 系统层复用一个容器、一张图像和一个标签。提示位于弹窗和键盘上方，点击穿透，无独立遮罩，不出现在容器树。板端和各预览会话各有独立队列，重载场景或关闭预览时丢弃。
