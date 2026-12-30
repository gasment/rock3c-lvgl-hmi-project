// Browser WebSocket failures do not expose TLS, DNS or HTTP status to JS.
// Report the last known stage, never guess an error code or retry over WS.
(() => {
  "use strict";
  const byId = id => document.getElementById(id);
  const localAccess = "点编辑器地址栏左侧的站点图标，允许「本地网络」访问。若刚更改权限，保存草稿并刷新页面。";
  const extensions = "用相同地址在无痕窗口（InPrivate）对比。若只有普通窗口失败，检查广告拦截插件的拦截记录。确认误拦后，仅为本站添加例外并刷新。";
  const proxy = "若使用反向代理，检查 /api/websocket 路径和 WebSocket 升级转发。";
  const steps = {
    address: ["服务器地址无效", "url",
      "填写完整的 HA 地址，例如 https://ha.example.com 或 http://homeassistant.local:8123。编辑器会补齐 /api/websocket。",
      "地址中不要包含账号、密码、令牌或查询参数。长期访问令牌请单独填写。"],
    permission: ["请允许访问本地网络", "url", localAccess,
      "确认浏览器所在设备可以访问 HA。授权局域网访问后，仍需使用与 HA 端口匹配的协议。"],
    credential: ["请检查本地连接凭据", "key",
      "首次连接或更换服务器时，请填写 HA 长期访问令牌。选择手动恢复连接并保存时，另设至少 8 位的本地口令。",
      "使用已保存的令牌时，请填回原服务器地址并留空令牌栏。从手动恢复连接切换到自动恢复连接时，需输入一次原口令。"],
    autoCredential: ["无法自动恢复连接", "token",
      "请确认使用保存令牌时的浏览器配置和 HA 地址，并允许本站存储本地数据。",
      "重新填写 HA 长期访问令牌，选择恢复方式后点击「连接并同步」。"],
    auth: ["Home Assistant 拒绝了认证", "token",
      "已收到 HA 的认证响应。请检查令牌是否已撤销、过期或来自其他服务器。",
      "在对应 HA 用户的个人资料 → 安全中创建长期访问令牌，复制完整内容到「访问令牌」，无需 Bearer 前缀。"],
    subscribe: ["无法订阅实体变化", "scope",
      "检查 HA 账号能否读取项目引用的实体，并核对实体 ID。",
      "若 HA 不支持按项目订阅，可把「订阅范围」改为「全量兼容」，再连接并同步。这会读取账号可见的所有实体。"],
    sync: ["实体同步失败", "url",
      "打开 HA，确认账号可查看实体。若仍处于实时模式，可先点击「刷新实体」。",
      "若 HA 刚启动，请等待实体加载完毕，再重新连接。"],
    protocol: ["未收到有效的 HA 响应", "url",
      "核对地址和端口，确认连接的是 HA 的 WebSocket 接口，且没有跳转到代理登录页。", proxy],
    heartbeat: ["Home Assistant 响应超时", "url",
      "之前已建立连接。请检查 HA 是否重启、电脑是否刚从睡眠中恢复，以及局域网是否正常。",
      "若总在空闲后掉线，检查反向代理的 WebSocket 空闲超时设置。", extensions],
    lost: ["与 Home Assistant 的连接已中断", "url",
      "请确认网络仍能访问 HA，并检查服务器是否重启或正在更新。",
      extensions,
      "重连后先确认设备的实际状态。若需要操作设备，请在预览中重新开启「允许设备操作」。"],
    offline: ["浏览器当前处于离线状态", "url",
      "请恢复与 HA 所在网络的连接。若使用开发者工具，请确认未启用离线模拟。",
      "连接恢复前，可在「数据源」中使用模拟实体或已有快照。"]
  };
  let dialog, title, tag, list, status, action, last;

  function diagnose(problem) {
    const { stage, tls, denied, local } = problem;
    if (navigator.onLine === false && !["address", "credential", "autoCredential", "auth"].includes(stage)) return steps.offline;
    if (denied) return steps.permission;
    if (Object.hasOwn(steps, stage)) return steps[stage];
    if (tls == null) return ["无法连接 Home Assistant", "url",
      "请核对 HA 地址及端口。HTTP 对应 WS，HTTPS 对应 WSS。", localAccess, extensions, proxy];
    const protocol = tls
      ? "当前使用 WSS。先在浏览器中用 HTTPS 打开相同主机和端口，确认能正常访问，证书受信任且与主机名匹配。"
      : "当前使用 WS。确认 HA 平时通过 HTTP 访问。若用 HTTPS 打开 HA，请填写对应的 HTTPS 或 WSS 地址。";
    const secure = tls
      ? "若该端口只提供 HTTP，WSS 握手会失败。优先使用已有的 HTTPS 入口。仅在可信内网，可手动改填 ws://主机:端口。"
      : "HTTPS 页面可能被浏览器限制连接 WS。可在开发者工具的控制台查看拦截原因，优先使用 WSS。";
    return [stage === "timeout" ? "连接 Home Assistant 超时" :
      stage === "handshake" ? "未完成 HA 握手" : "无法连接 Home Assistant", "url",
      protocol, secure, ...(local ? [localAccess] : []), extensions, proxy];
  }
  function make() {
    const add = (name, parent, text) => {
      const el = document.createElement(name);
      if (text) el.textContent = text;
      parent.append(el);
      return el;
    };
    dialog = add("dialog", document.body);
    dialog.id = "offlineDiagnostics";
    dialog.setAttribute("aria-labelledby", "od-title");
    dialog.setAttribute("aria-describedby", "od-steps");
    dialog.onkeydown = e => {
      e.stopPropagation();
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") e.preventDefault();
    };
    tag = add("small", dialog);
    title = add("h2", dialog);
    title.id = "od-title";
    list = add("ol", dialog);
    list.id = "od-steps";
    status = add("p", dialog);
    const footer = add("div", dialog);
    const dismiss = add("button", footer, "关闭");
    dismiss.onclick = () => dialog.close();
    action = add("button", footer);
    action.className = "primary";
    action.autofocus = true;
    action.onclick = () => {
      const field = diagnose(last)[1];
      dialog.close();
      if (!byId("offlineSources")?.open) window.OfflineSources.open();
      byId("os-ha").open = true;
      const id = field === "key" && byId("os-unlock").hidden ? "token" : field;
      byId("os-" + id).focus();
    };
  }
  function render() {
    const [label, field, ...hints] = diagnose(last);
    title.textContent = label;
    tag.textContent = "Home Assistant · " + (last.stage === "address" ? "地址检查" :
      last.tls == null ? "连接诊断" : last.tls ? "WSS" : "WS");
    list.replaceChildren(...hints.map(text => {
      const li = document.createElement("li");
      li.textContent = text;
      return li;
    }));
    const messages = [];
    if (last.retry) messages.push("正在自动重连，关闭提示不会停止重连。");
    if ((last.tls === false && last.stage !== "address") || (last.tls && ["connect", "handshake", "timeout"].includes(last.stage)))
      messages.push("WS 会明文传输令牌，仅在可信局域网中手动选择。");
    status.textContent = messages.join(" ");
    status.hidden = !messages.length;
    action.textContent = field === "scope" ? "检查订阅范围" : field === "url" ? "检查连接设置" : "修改凭据";
  }
  function open() {
    if (!last) return;
    if (!dialog) make();
    render();
    if (!dialog.open) dialog.showModal();
  }
  async function checkPermission(problem) {
    if (!navigator.permissions || !problem.local) return;
    for (const name of ["local-network", "local-network-access"]) {
      try {
        const { state } = await navigator.permissions.query({ name });
        if (last !== problem) return;
        if (state === "denied") {
          problem.denied = true;
          if (dialog?.open) render();
        }
        return;
      } catch { /* Unsupported permission name. */ }
    }
  }
  function fail({stage, url, retry}) {
    // Never keep raw input, credentials, a response body or an error string.
    let tls, local = false;
    if (url) {
      try {
        const u = new URL(url);
        tls = u.protocol === "https:" || u.protocol === "wss:";
        const host = u.hostname.replace(/^\[|\]$/g, "");
        local = /^(?:10\.|127\.|192\.168\.|172\.(?:1[6-9]|2\d|3[01])\.|169\.254\.|localhost$|::1$|f[cd][\da-f]{2}:|fe[89ab][\da-f]:)|\.local\.?$/i.test(host);
      } catch { if (!["credential", "autoCredential"].includes(stage)) stage = "address"; }
    }
    const first = !last;
    last = {stage, tls, local, retry: !!retry};
    if (first || dialog?.open) open();
    if (["connect", "handshake", "timeout"].includes(stage)) void checkPermission(last);
  }
  function reset() {
    last = null;
    if (dialog?.open) dialog.close();
  }
  window.OfflineDiagnostics = Object.freeze({ fail, reset, open,
    available: () => !!last, showing: () => !!dialog?.open });
})();
