# 离线布局编辑器

[直接打开在线编辑器](https://lvgl-hmi-offline-editor.netlify.app/) · [绑定资源](#绑定字体图片和模型) · [连接 Home Assistant](#数据源与设备操作) · [从源码构建](#源码构建与回归)

这是一套独立静态站点，可在浏览器里编辑布局、管理资源、运行交互预览和调试实体。无需启动面板网关。预览仍由浏览器绘制，板端性能、驱动和最终像素效果需在设备上确认。

## 部署

源码仓库不含预构建文件。请保留仓库根目录的 `go.mod`、`go.sum` 和 `backend/`，在 Linux 或 WSL 的仓库根目录运行 `bash tools/offline_editor/build.sh`。生成的站点目录及 ZIP 均位于 `tools/offline_editor/`。部署时使用独立域名或子域名的根路径，子目录下的绝对资源路径会失效。

1. 解压 `offline-editor-netlify.zip`，将包含 `index.html` 的目录作为 Netlify 站点根目录上传。已有本地构建目录时可以直接上传 `dist/`。请保留 `_headers`、`editor/`、`editor.wasm` 和其他静态文件。
2. 首次联网打开站点，等待编辑区与静态缓存加载完成。关闭所有旧标签页后重新打开即可使用新版缓存。请在同一浏览器、同一站点地址下访问本地项目。
3. 本机使用时，可在源码根目录运行以下命令。打开 [本机编辑器](http://127.0.0.1:4178/) 即可。请通过 HTTPS 或 localhost 访问，双击 HTML 文件无法正常启动 Worker。

```bash
python3 -m http.server 4178 --bind 127.0.0.1 --directory tools/offline_editor/dist
```

部署包只包含编辑工具。请将私人项目、家庭实体快照和字体图片放在站点目录之外。静态站点本身没有登录页。

自行托管时请提供 HTTPS，保留 WebAssembly 的 `application/wasm` 响应类型，并让 `/sw.js` 每次检查更新。Netlify 会读取 `src/_headers` 在构建时复制到站点根目录的规则，其他静态服务器请按其配置方式设置等效的响应头。不要将不存在的脚本或 WASM 请求重写为首页。

## 开始编辑

- **项目** 可新建、切换、重命名和删除本地项目。「打开 JSON / ZIP」会创建一个新项目。顶栏「导入配置」则可选择将布局、自动化或手势导入当前项目。
- **画布尺寸** 默认 1280 × 800。退出预览，点击画布上方的尺寸按钮，输入宽度和高度，或点 ⇄ 交换横竖方向。每边可填 64～8192 的整数。固定像素坐标保持原值，百分比和自适应布局按新画布重新排版。已知硬件尺寸时，建议先设尺寸再布局。
- **保存和备份** 浏览器会自动暂存布局，也可点「保存到本地」。自动化和手势请在对应窗口单独保存。项目 ZIP 包含画布尺寸、布局、脚本、手势和已登记资源。JSON 沿用板端导入格式，省略画布尺寸和素材。调整离线画布不会改变板端分辨率。
- **帮助** 可以重新打开首次使用说明。取消「不再提示」并关闭说明，下次打开网页会再次提示。
- 浏览器清理站点数据、隐私模式结束、切换域名等情况会影响本地数据。请定期导出项目 ZIP，避免在多个页面同时编辑同一个项目。

## 绑定字体、图片和模型

假设本地有以下文件结构。

```text
我的资源/
  icon/lamp.svg
  font/regular.ttf
```

1. 点击「项目 → 导入文件夹」，选择「我的资源」。如果只选择了其中的 icon 子目录，在导入前把路径前缀填为 `icon`。也可在「资源管理 → 管理本地文件」中添加单个文件。
2. 在资源管理中登记相对路径。已有 JSON 的项目只要路径与文件匹配即可，无需重新命名 ID。

```yaml
resources:
  room_lamp:
    path: icon/lamp.svg
  room_font:
    path: font/regular.ttf
```

3. 新建图像控件，在控件 YAML 中使用全局资源 ID。

```yaml
name: 灯具图标
x: 40
y: 40
width: 64
height: 64
src: room_lamp
```

4. 项目窗口中会列出缺少的文件。补齐后再导出项目 ZIP。原始文件单个最多 64 MiB，项目文件合计最多 256 MiB、1024 个文件，资源清单最多 256 项。兼容常用字体、SVG、PNG、JPEG、GIF、WebP、精灵图及 HMI3D。导入后使用浏览器内的副本，原文件修改后需要重新导入。
5. 交给面板时，将 ZIP 中 `assets/` 里面的内容按相对路径复制到板端资源根目录，导入 JSON。请确认目标板具备对应控件和字体支持。

## 数据源与设备操作

**模拟实体** 适合先做布局。例如新增 `light.demo`，将以下内容粘贴到「实体状态与属性」并保存。

```json
{
  "state": "on",
  "attributes": {
    "friendly_name": "床头灯",
    "brightness": 128
  }
}
```

在文本控件中引用它。

```yaml
entity: light.demo
text: |
  [[[
    if (!entity?.available) return "未知";
    if (entity.state !== "on") return "关闭";
    return "亮度 " + Math.round(entity.attributes.brightness / 255 * 100) + "%";
  ]]]
```

**离线快照** 可导入实体数组或以实体 ID 为键的 JSON 对象。快照、连接设置与项目分开保存。日期时间由浏览器生成，其余本机实体可自行模拟。快照中仍可能包含个人信息，请妥善保管。

**HA 实时** 由当前浏览器直接连接 Home Assistant。在「数据源 → HA 实时」填写地址和长期访问令牌。例如 `wss://ha.example.com/api/websocket`。HTTPS 站点优先使用可信证书的 WSS 入口。若浏览器阻止局域网访问或非加密 WS，可改在本机 localhost 启动编辑器并检查浏览器权限。

- **按项目需要** 是默认订阅范围。编辑器从控件、模板、动作、自动化和手势提取实体引用，并跟随动态绑定调整订阅。空项目可保持连接，添加第一个实体引用后才订阅。状态和属性由 HA 实时推送。临时覆盖的值优先显示，点击「重置临时值」可恢复实时值。
- **全量兼容** 适合浏览全部可见实体、HA 不支持按项目订阅或动作只在点击时才拼出未知实体 ID 的情况。选择后点击「连接并同步」。若模板枚举整个 states 对象，按项目模式也可能订阅全部实体，数据源中会显示原因。
- **连接失败** 时按弹窗中的步骤排查。建议先用相同主机和端口打开 HA，检查 HTTP 对应 WS、HTTPS 对应 WSS，再检查本地网络权限和证书。若相同地址仅在隐私窗口能连接，检查广告拦截插件的记录，确认误拦后仅为本站添加例外。编辑器不会自动降级到明文连接。自动重试期间可关闭弹窗，在「数据源 → 查看修复建议」重新打开。
- 可选择记住地址、缓存实体快照、断线重连。快照以明文保存在本机，随订阅范围更新。「断线重连」处理当前页面的网络中断，刷新或重开页面则按照下面的恢复方式执行。
- 默认模拟控件交互。仅在实时连接、可信站点和可信项目下，才考虑打开预览中的「允许设备操作」。开启后控件和手势可以调用实际 HA 服务。自动化仍按模拟方式运行。断连、离开预览或页面进入后台会撤销授权。
- 静态版无法操作板端 GPIO、验证板端 PIN 或运行系统服务。项目 JSON / ZIP 不包含数据源配置、令牌或实时授权。请勿在控件 YAML 或脚本中写入密码。

### 恢复 HA 连接

在「数据源 → 连接 Home Assistant」勾选「本地加密保存令牌」，选择恢复方式，点击「连接并同步」。首次使用需填写 HA 长期访问令牌。成功后保存在当前浏览器的本站数据里。

- **手动恢复连接** 为默认方式。设置至少 8 位的本地口令。重新打开编辑器后，留空令牌栏，输入本地口令并点击「连接并同步」。旧版凭据继续使用原口令。
- **自动恢复连接** 适用于可信的个人浏览器。打开编辑器后先显示已有快照，再按当前项目恢复订阅。由手动切换为自动时，输入一次原口令或重新填写令牌。切回手动时设置本地口令并连接成功，完成凭据转换。

主动断开、切到模拟实体或离线快照、导入快照均会暂停自动恢复。再次点击「连接并同步」可恢复。关闭数据源弹窗不会断开连接。认证失败或凭据损坏后也会暂停自动恢复，请检查令牌。可用「删除凭据」移除保存的令牌，若还要结束当前会话，请同时断开连接。

自动模式使用 IndexedDB 保存不可导出的 CryptoKey 和加密令牌。同源脚本仍可使用该密钥，避免在共享电脑或不受信任的站点启用。WS 会明文发送令牌，优先使用 WSS。自动恢复后「允许设备操作」保持关闭。

## 源码构建与回归

从项目根目录执行。构建需要 Python 3、Go 1.26 和项目 Go 依赖，优先使用项目自带的 WSL 工具链。构建脚本从原编辑器抽取页面、样式和控件实现，由 Web Worker 运行编译为 WebAssembly 的 Go 布局、CSS 与绑定模块。中间文件写入 `.cache/offline-core`。修改后端预览协议时，请同步检查 `build.py` 和 `site.py` 中的适配点。

```bash
bash tools/offline_editor/build.sh
node tools/offline_editor/tests/actions.cjs
node tools/offline_editor/tests/ha-delta.cjs
node tools/offline_editor/tests/subscriptions.cjs
node tools/offline_editor/tests/diagnostics.mjs
node tools/offline_editor/tests/live.mjs
node tools/offline_editor/tests/restore.mjs
node tools/offline_editor/tests/sources.mjs
```

浏览器测试需要本地可用的 Playwright 和 Chromium，可用环境变量 `CHROMIUM_BIN` 指定可执行文件。完整场景测试使用项目外的私有测试目录，准备包含已登记资源的 `fixture.zip` 和对应的模拟快照 `mock.json`。脚本以完整布局中的绝对定位文本控件为编辑样本，测试结果、截图和 `actual.json` 只写到该测试目录。测试期间不连接实际 HA。

```bash
node tools/offline_editor/tests/site.mjs .cache/offline-check
bash tools/offline_editor/tests/parity.sh .cache/offline-check/actual.json
```

一致性测试用 Go overlay 临时加载测试函数，对比相同输入下的节点、CSS、变量、绑定值和显隐条件。测试目录可能有私人信息，不应发布。
