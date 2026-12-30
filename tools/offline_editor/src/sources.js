// Offline editor only. Entity storage and the encrypted credential have their
// own database; project import/export cannot replace the HA connection.
(() => {
  "use strict";
  const ids = /^[a-z0-9_]+\.[a-z0-9_]+$/;
  const empty = () => Object.create(null);
  const defaults = () => ({ url: "", cache: true, retry: true, remember: true, mode: "mock", scope:"project" });
  const diag=window.OfflineDiagnostics;
  let needs={ids:[],enumerate:false}, planTimer;
  function setNeeds(plan) {
    if (plan.enumerate===needs.enumerate && plan.ids.join(",")===needs.ids.join(",")) return;
    needs=plan;
    clearTimeout(planTimer);
    planTimer=setTimeout(()=>link?.resubscribe?.(),160);
  }
  const invalid = message => { throw new Error(message); };
  let config = defaults(), db, update, dialog, mode = "mock", statusText = "", storageError = "";
  let frozen = empty(), mock = empty(), overrides = empty(), clock, savedAt = 0;
  let link, reconnect, attempt = 0, clockTimer, cacheTimer, changes = empty(), credentialsEpoch = 0;
  let vaultMode = "", startupURL = "", resumePending = false;
  let startupRevision = 0;
  const hotTimers = new Map();
  const connected = () => mode === "live" && link?.ready === true;
  let pendingStore;
  const base = () => mode === "mock" ? mock : frozen;
  // Only local panel.* defaults may fill gaps in HA/snapshots. In particular,
  // an HA entity removed by state_changed must never resurrect a mock value.
  const read = id => id === "panel.datetime" ? clock
    : overrides[id] || base()[id] || (id.startsWith("panel.") ? mock[id] : undefined);
  function snapshot() {
    const states = { ...base(), ...overrides, "panel.datetime": clock };
    if (mode !== "mock") {
      for (const id in mock) if (id.startsWith("panel.") && !states[id]) states[id] = mock[id];
    }
    return states;
  }
  function sourceStatus() {
    const count = Object.keys(snapshot()).length;
    const label = connected() ? "HA 实时" : mode === "mock" ? "模拟" : "离线快照";
    return { mode, connected: connected(), count, summary: label + " · " + count + " 个实体" };
  }
  function publish() {
    const detail = sourceStatus();
    window.dispatchEvent(new CustomEvent("offline-source-status", { detail }));
    if (dialog?.open) draw();
  }
  function emit(keys) {
    const delta = empty();
    for (const id of keys) delta[id] = read(id) || null;
    update?.(delta);
    if (dialog?.open) {
      if (Object.hasOwn(delta, ui("entity").value)) {
        currentValue();
        if (!editing) fillEntity(ui("entity").value);
      }
      if (keys.length > 1 || keys[0] !== "panel.datetime") deferList();
    }
  }
  function replace(next, change = () => {}) {
    const before = snapshot();
    for (const timer of hotTimers.values()) clearTimeout(timer);
    hotTimers.clear();
    overrides = empty();
    change();
    mode = next;
    const after = snapshot();
    const keys = new Set([...Object.keys(before), ...Object.keys(after)]);
    emit([...keys].filter(id => before[id] !== after[id]));
    publish();
  }
  const reset = () => replace(mode);
  function tick() {
    const d = new Date(), iso = d.toISOString();
    clock = { entity_id: "panel.datetime", state: Math.floor(+d / 1000), available: true,
      last_changed: iso, last_updated: iso,
      attributes: { friendly_name: "本机日期时间", unit_of_measurement: "s",
        year: d.getFullYear(), month: d.getMonth() + 1, day: d.getDate(), weekday: d.getDay() || 7,
        hour: d.getHours(), minute: d.getMinutes(), second: d.getSeconds() } };
    if (update) emit(["panel.datetime"]);
    clockTimer = setTimeout(tick, 1000 - d.getMilliseconds());
  }

  // Never serialize connection settings with state snapshots. Discard common
  // credential-bearing attributes, including HA signed camera thumbnail URLs.
  const privateField = /(^|_)(access_token|refresh_token|token|password|passphrase|api_key|secret|authorization|credentials?)($|_)/i;
  function filter(key, value) {
    if (privateField.test(key) || ["__proto__", "constructor", "prototype"].includes(key)) return undefined;
    if (typeof value === "string" && /[?&](?:access_token|authSig|token|api_key)=/i.test(value)) return undefined;
    return value;
  }
  function entity(id, input) {
    if (!ids.test(id) || !input || typeof input !== "object" || !Object.hasOwn(input, "state"))
      invalid("请检查实体 ID 和 state 字段");
    const state = input.state, attrs = input.attributes ?? {};
    if ((state !== null && !["number", "boolean", "string"].includes(typeof state)) ||
        typeof attrs !== "object" || Array.isArray(attrs)) invalid(id + " 的状态须为标量，属性须为对象");
    const e = { entity_id: id, state, attributes: attrs,
      available: input.available !== false && ![null, "unknown", "unavailable"].includes(state) };
    for (const field of ["last_changed", "last_updated"])
      if (typeof input[field] === "string") e[field] = input[field];
    return e;
  }
  function entries(input, fromHA = false) {
    const out = empty();
    if (!input || typeof input !== "object") invalid("需要实体数组或以实体 ID 为键的对象");
    for (const [key, value] of Object.entries(input)) {
      const id = Array.isArray(input) ? value?.entity_id : key;
      if (typeof id !== "string") invalid("实体缺少 entity_id");
      if (id === "panel.datetime" || (fromHA && id.startsWith("panel."))) continue;
      out[id] = entity(id, value);
    }
    return out;
  }
  function database() {
    return new Promise((resolve, reject) => {
      const req = indexedDB.open("rock3c-offline-sources-v1", 1);
      req.onupgradeneeded = () => {
        for (const name of ["info", "snapshot", "mock"]) req.result.createObjectStore(name);
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
  }
  function load(name, key) {
    return new Promise((resolve, reject) => {
      const store = db.transaction(name).objectStore(name), req = key ? store.get(key) : store.getAll();
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
  }
  function store(info = {}, updates, clear = false, name = "snapshot") {
    if (!db) return;
    let tx;
    try {
      tx = db.transaction(["info", name], "readwrite");
      pendingStore = new Promise(resolve => {
        tx.oncomplete = () => resolve(true);
        tx.onabort = () => { storageFailure(); resolve(false); };
      });
      const settings = tx.objectStore("info"), data = tx.objectStore(name);
      for (const [k, v] of Object.entries(info)) v == null ? settings.delete(k) : settings.put(v, k);
      if (clear) data.clear();
      for (const [id, e] of Object.entries(updates || {}))
        e ? data.put(JSON.parse(JSON.stringify(e, filter)), id) : data.delete(id);
      tx.commit?.();
      return pendingStore;
    } catch {
      try { tx?.abort(); } catch {}
      storageFailure();
      return false;
    }
  }
  function storageFailure() {
    storageError = "浏览器存储不可用或空间不足。更改可能无法保留，请导出备份。";
    if (dialog) ui("storage").textContent = storageError;
  }
  function persist(extra = {}) {
    return store({ ...extra, config: { ...config, url: config.remember ? config.url : "", mode: mode === "mock" ? "mock" : "snapshot" } });
  }
  function flush() {
    clearTimeout(cacheTimer);
    cacheTimer = null;
    if (Object.keys(changes).length) store({ savedAt }, changes);
    changes = empty();
  }
  function cacheAll() {
    clearTimeout(cacheTimer);
    cacheTimer = null;
    changes = empty();
    store({ savedAt: config.cache ? savedAt : null }, config.cache ? frozen : null, true);
  }
  function normalize(input) {
    let u;
    try { u = new URL(input.trim()); } catch { invalid("请填写完整的 HA 地址，例如 wss://ha.example.com"); }
    if (!["http:", "https:", "ws:", "wss:"].includes(u.protocol) || u.username || u.password ||
        u.search || u.hash || !u.hostname) invalid("仅支持不含凭据和查询参数的 HTTP(S) 或 WS(S) 地址");
    u.protocol = ["https:", "wss:"].includes(u.protocol) ? "wss:" : "ws:";
    u.pathname = u.pathname.replace(/\/+$/, "");
    if (!u.pathname.endsWith("/api/websocket")) u.pathname = u.pathname.replace(/\/$/, "") + "/api/websocket";
    return u.href;
  }
  // AES-GCM binds a saved credential to its precise WebSocket endpoint.
  // Legacy passphrase records have no key. Only an explicitly saved automatic
  // record contains a non-extractable CryptoKey, cloned directly by IndexedDB.
  const utf8 = text => new TextEncoder().encode(text);
  const kind = vault => !vault ? "" : vault.key ? "auto" : "manual";
  async function credential(url, password, token, saved, automatic = false) {
    if (!crypto.subtle) invalid("保存凭据需 HTTPS 或 localhost");
    if (!token && saved?.url !== url) invalid("该服务器没有已保存的凭据，请输入令牌");
    if (!token) automatic = kind(saved) === "auto";
    const iv = token ? crypto.getRandomValues(new Uint8Array(12)) : saved.iv;
    let key, salt;
    const algorithm = {name:"AES-GCM", length:256};
    if (automatic) {
      key = token ? await crypto.subtle.generateKey(algorithm, false, ["encrypt","decrypt"]) : saved.key;
      if (key.extractable !== false || key.algorithm.name !== algorithm.name) invalid("本地密钥无效");
    } else {
      if (!password || (token && password.length < 8)) invalid("请输入至少 8 位的本地口令");
      salt = token ? crypto.getRandomValues(new Uint8Array(16)) : saved.salt;
      const seed = await crypto.subtle.importKey("raw", utf8(password), "PBKDF2", false, ["deriveKey"]);
      key = await crypto.subtle.deriveKey({ name: "PBKDF2", hash: "SHA-256", salt, iterations: 600000 },
        seed, algorithm, false, ["encrypt", "decrypt"]);
    }
    const args = { name: "AES-GCM", iv, additionalData: utf8(url) };
    if (token) return { url, iv, ...(automatic ? {key} : {salt}), bytes: await crypto.subtle.encrypt(args, key, utf8(token)) };
    try { return new TextDecoder().decode(await crypto.subtle.decrypt(args, key, saved.bytes)); }
    catch { invalid(automatic ? "无法读取已保存的令牌，请重新填写" : "请检查本地口令或重新填写令牌"); }
  }

  // Wait for the first layout dependency pass before replacing the snapshot.
  // Projects and their imports never supply connection settings or consent.
  async function resume() {
    if (!resumePending) return;
    resumePending = false;
    const epoch = ++credentialsEpoch, url = startupURL;
    try {
      const saved = await load("info","vault");
      if (kind(saved) !== "auto" || url !== config.url || normalize(url) !== url) invalid("请重新确认 HA 地址");
      const token = await credential(url, "", null, saved);
      if (epoch === credentialsEpoch && startupURL === url) connect(url, token, undefined, epoch);
    } catch {
      if (epoch !== credentialsEpoch) return;
      pauseStartup();
      statusText = "无法读取保存的凭据，已暂停自动恢复连接";
      diag.fail({stage:"autoCredential",url});
      publish();
    }
  }
  function pauseStartup() {
    startupRevision++;
    resumePending = false;
    startupURL = "";
    store({startup:null});
    if (dialog) vaultLabel();
  }

  // One connection generation owns all requests, timers and service replies.
  // A reconnect never replays device operations or carries over permissions.
  function drop() {
    clearTimeout(reconnect);
    reconnect = null;
    const session = link;
    link = undefined;
    if (!session) return;
    session.sub?.close();
    clearTimeout(session.timeout);
    clearInterval(session.heartbeat);
    for (const task of session.pending.values()) task.fail(new Error("HA 已断开，操作结果未知"));
    session.pending.clear();
    session.ws.close();
  }
  function disconnect(next = "snapshot") {
    pauseStartup();
    diag.reset();
    attempt = 0;
    drop();
    store({ savedAt: config.cache ? savedAt : null,
      config: { ...config, url: config.remember ? config.url : "", mode: next } }, changes);
    clearTimeout(cacheTimer);
    cacheTimer = null;
    changes = empty();
    statusText = "";
    replace(next);
  }
  function request(session, body, assigned) {
    return new Promise((resolve, reject) => {
      const id = ++session.seq;
      assigned?.(id);
      const timeout = setTimeout(() => {
        session.pending.delete(id);
        reject(new Error("HA 请求超时，请核对实际状态"));
      }, 12000);
      session.pending.set(id, {
        done(value) { clearTimeout(timeout); resolve(value); },
        fail(error) { clearTimeout(timeout); reject(error); }
      });
      try { session.ws.send(JSON.stringify({ ...body, id })); }
      catch {
        session.pending.delete(id);
        clearTimeout(timeout);
        reject(new Error("HA 连接不可用"));
      }
    });
  }
  function eventDelta(delta) {
    const keys = Object.keys(delta);
    if (!keys.length) return;
    let countChanged = false;
    for (const id of keys) {
      const e = delta[id];
      if (!!e !== !!frozen[id]) countChanged = true;
      if (e) frozen[id] = e; else delete frozen[id];
      if (config.cache) changes[id] = e;
    }
    savedAt = Date.now();
    if (config.cache && !cacheTimer) cacheTimer = setTimeout(flush, 500);
    emit(keys.filter(id => !overrides[id]));
    if (countChanged) publish();
  }
  function connect(url, token, vault, epoch, revision = startupRevision) {
    drop();
    statusText = "正在连接 Home Assistant…";
    replace("snapshot");
    let ws;
    try { ws = new WebSocket(url); }
    catch { statusText = "浏览器阻止了连接"; diag.fail({stage:"connect",url});publish();return; }
    const s = link = { ws, seq: 0, pending: new Map(), ready: false };
    let phase="connect";
    ws.onopen=()=>{phase="handshake"};
    let authSent = false, authorized = false, queued = empty();
    function fail(message, retry = false, stage = phase) {
      if (link !== s) return;
      drop();
      flush();
      statusText = message;
      if (config.retry && retry) {
        const seconds = Math.min(60, 2 ** Math.min(6, ++attempt));
        statusText += " · " + seconds + " 秒后重连";
        reconnect = setTimeout(() => connect(url, token, vault, epoch, revision), seconds * 1000);
      }
      diag.fail({stage,url,retry:config.retry && retry});
      replace("snapshot");
    }
    s.timeout = setTimeout(() => fail("HA 连接超时，请检查地址与权限", true, "timeout"), 25000);
    ws.onclose = () => fail(s.ready?"连接中断，已回退至快照":"未能完成 HA 连接", true);
    function activate(next,description) {
      if (link!==s) return;
      diag.reset();
      statusText=description;
      if (s.ready) {
        // Keep simulated values and the preview session during re-subscription.
        for(const id of Object.keys(frozen))if(!id.startsWith("panel.") && !next[id])next[id]=null;
        eventDelta(next);
        publish();
        return;
      }
      for(const id of Object.keys(frozen)) if(id.startsWith("panel."))next[id]=frozen[id];
      phase="lost";
      clearTimeout(s.timeout);
      s.ready=true;
      attempt=0;
      savedAt=Date.now();
      replace("live",()=>{frozen=next});
      cacheAll();
      if (vault!==undefined && epoch===credentialsEpoch) {
        const nextMode = kind(vault);
        const endpoint = revision === startupRevision && nextMode === "auto" ? url : "";
        // Commit the credential, consent and successful endpoint together.
        Promise.resolve(persist({vault, startup:endpoint || null})).then(ok=>{
          if (!ok || epoch !== credentialsEpoch) return;
          vaultMode=nextMode;
          if (revision === startupRevision) startupURL=endpoint;
          if(dialog)vaultLabel();
        });
        vault=undefined;
      }
      s.heartbeat=setInterval(()=>{
        request(s,{type:"ping"}).catch(()=>fail("HA 心跳超时",true,"heartbeat"));
      },30000);
    }
    function subscribe(){
      phase="subscribe";
      const unpack = delta=>{
        const out=empty();
        for(const [id,v] of Object.entries(delta))
          if(!id.startsWith("panel."))out[id]=v===null?null:entity(id,v);
        return out;
      };
      s.sub=OfflineSubscriptions.create({
        request:(msg,id)=>request(s,msg,id),
        initial:(data,target)=>activate(unpack(data),target.ids===null
          ?"全量实时订阅 · "+target.reason
          :target.ids.length ? "按项目订阅 "+target.ids.length+" 个 · 初次收到 "+Object.keys(data).length+" 个 HA 实体"
          :"已连接 · 当前项目尚未引用 HA 实体"),
        delta:d=>eventDelta(unpack(d)),
        onError:err=>fail("HA 实体订阅失败，请检查权限或切换全量兼容模式",!err.rejected,"subscribe")
      });
      s.resubscribe=(force=false)=>s.sub.set(needs.enumerate?null:needs.ids,"模板枚举了所有实体",force);
      s.resubscribe();
    }
    async function sync() {
      if(config.scope!=="all")return subscribe();
      phase="subscribe";
      // Subscribe before fetching the baseline so no changes are missed.
      await request(s, { type: "subscribe_events", event_type: "state_changed" },id=>s.legacy=id);
      if (link !== s) return;
      phase="sync";
      const all = await request(s, { type: "get_states" });
      if (link !== s) return;
      const next = entries(all, true);
      for (const id of Object.keys(frozen)) if (id.startsWith("panel.")) next[id] = frozen[id];
      for (const [id, e] of Object.entries(queued)) {
        if (e && e.last_updated && e.last_updated < next[id]?.last_updated) continue;
        if (e) next[id] = e; else delete next[id];
      }
      queued = null;
      activate(next,"全量兼容 · 已订阅 HA 实体变化");
    }
    ws.onmessage = event => {
      if (link !== s) return;
      try {
        const msg = JSON.parse(event.data, filter);
        if (msg.type === "auth_required" && !authSent) {
          authSent = true;
          ws.send(JSON.stringify({ type: "auth", access_token: token }));
        } else if (msg.type === "auth_invalid") {
          if (url === startupURL) pauseStartup();
          fail("HA 认证失败，请重新输入令牌",false,"auth");
        }
        else if (msg.type === "auth_ok" && authSent && !authorized) {
          authorized = true;
          sync().catch(() => fail("无法读取或订阅实体，请检查 HA 账户权限"));
        } else if (msg.type === "result" || msg.type === "pong") {
          const task = s.pending.get(msg.id);
          if (!task) return;
          s.pending.delete(msg.id);
          if (msg.success === true || msg.type === "pong") task.done(msg.result);
          else task.fail(Object.assign(new Error("HA 拒绝请求，请核对服务参数和账户权限"),{rejected:true}));
        } else if (msg.type==="event" && s.sub) {
          s.sub.receive(msg.id,msg.event);
        } else if (msg.type === "event" && s.legacy && msg.id === s.legacy && msg.event?.event_type === "state_changed") {
          const { entity_id: id, new_state } = msg.event.data;
          if (!ids.test(id) || id.startsWith("panel.")) return;
          const e = new_state == null ? null : entity(id, new_state);
          if (queued) queued[id] = e; else eventDelta({ [id]: e });
        }
      } catch { fail("HA 响应格式无效",false,"protocol"); }
    };
  }

  const duration = seconds => [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, seconds % 60]
    .map(v => String(v).padStart(2, "0")).join(":");
  function seconds(raw) {
    if (/^\d+:\d{1,2}:\d{1,2}$/.test(raw)) {
      const [h, m, s] = raw.split(":").map(Number);
      if (s < 60 && m < 60) return h * 3600 + m * 60 + s;
    }
    if (Number.isFinite(+raw) && +raw >= 0) return Math.floor(+raw);
    invalid("计时器需要秒数或 HH:MM:SS");
  }
  function changedEntity(id, state, attributes, old) {
    const now = new Date().toISOString();
    return entity(id, { state, attributes, last_updated: now,
      last_changed: state === old?.state && old.last_changed ? old.last_changed : now });
  }
  function scheduleTimer(id) {
    clearTimeout(hotTimers.get(id));
    hotTimers.delete(id);
    const e = overrides[id];
    if (e?.state !== "active") return;
    const delay = Date.parse(e.attributes.finishes_at) - Date.now();
    if (!Number.isFinite(delay)) return;
    hotTimers.set(id, setTimeout(() => {
      if (delay > 2147483647) return scheduleTimer(id);
      overrides[id] = simulate(id, "timer.finish", {});
      hotTimers.delete(id);
      emit([id]);
    }, Math.min(delay, 2147483647)));
  }
  function simulate(id, service, data) {
    const old = read(id), a = { ...old?.attributes };
    let value = old?.state;
    const op = service.split(".")[1];
    const on = value === true || value === "on" ||
      (id.startsWith("climate.") && old?.available && value !== "off");
    if (["turn_on", "turn_off", "toggle"].includes(op)) {
      const enabled = op === "toggle" ? !on : op === "turn_on";
      value = typeof value === "boolean" ? enabled : (enabled ? "on" : "off");
      if (id.startsWith("climate.") && enabled) value = a.hvac_modes?.find(v => v !== "off") || "cool";
      if (enabled && id.startsWith("light.")) {
        for (const key of ["brightness", "color_temp", "color_temp_kelvin", "rgb_color", "hs_color", "effect"])
          if (Object.hasOwn(data, key)) a[key] = data[key];
        if (data.brightness_pct != null) a.brightness = Math.round(Math.min(100, Math.max(0, data.brightness_pct)) * 255 / 100);
      }
    } else if (service.startsWith("timer.")) {
      const left = () => value === "active" && a.finishes_at
        ? Math.max(0, Math.ceil((Date.parse(a.finishes_at) - Date.now()) / 1000))
        : seconds(a.remaining ?? a.duration ?? 0);
      switch (op) {
        case "start":
        case "change": {
          const sec = op === "change" ? Math.max(0, left() + Number(data.duration || 0))
            : seconds(data.duration ?? (value === "paused" ? a.remaining : a.duration) ?? 0);
          if (op !== "change" && data.duration != null) a.duration = duration(sec);
          a.finishes_at = new Date(Date.now() + sec * 1000).toISOString();
          a.remaining = duration(sec);
          value = "active";
          break;
        }
        case "pause":
          a.remaining = duration(left());
          delete a.finishes_at;
          value = "paused";
          break;
        case "cancel":
        case "finish":
          delete a.finishes_at;
          delete a.remaining;
          value = "idle";
          break;
        default: return;
      }
    } else {
      switch (op) {
        case "select_option": value = data.option; break;
        case "set_value": value = data.value; break;
        case "set_temperature":
          if (data.hvac_mode != null) value = data.hvac_mode;
          for (const key of ["temperature", "target_temp_high", "target_temp_low"])
            if (Object.hasOwn(data, key)) a[key] = Number(data[key]);
          break;
        case "set_hvac_mode": value = data.hvac_mode; break;
        case "set_swing_mode":
        case "set_fan_mode":
        case "set_preset_mode":
        case "set_swing_horizontal_mode":
        case "set_humidity":
        case "set_percentage":
          a[op.slice(4)] = data[op.slice(4)];
          if (op === "set_percentage") value = Number(data.percentage) > 0 ? "on" : "off";
          break;
        case "oscillate": a.oscillating = data.oscillating; break;
        case "set_cover_position": a.current_position = data.position; value = +data.position ? "open" : "closed"; break;
        case "open_cover": a.current_position = 100; value = "open"; break;
        case "close_cover": a.current_position = 0; value = "closed"; break;
        case "press": value = new Date().toISOString(); break;
        default: return;
      }
    }
    if (value == null && !old) value = "off";
    if (!id.startsWith("panel.") && typeof value === "number") value = String(value);
    return changedEntity(id, value, a, old);
  }
  async function dispatch(service, target, data, allow = false) {
    if (service === "toggle") service = "homeassistant.toggle";
    target = typeof target === "string" || Array.isArray(target) ? { entity_id: target } : target ?? {};
    data ??= {};
    const targets = [target.entity_id, data.entity_id].flat().filter(v => v != null)
      .flatMap(v => String(v).split(",")).map(v => v.trim());
    if (allow === true) {
      if (!connected()) invalid("HA 未连接，操作未发送");
      if (!ids.test(service)) invalid("服务名须为 domain.service");
      if (service.startsWith("panel.") || targets.some(id => id.startsWith("panel.")))
        invalid("静态编辑器不能操作本机设备");
      const [domain, action] = service.split(".");
      return request(link, { type: "call_service", domain, service: action, target, service_data: data });
    }
    const delta = empty();
    for (const id of new Set(targets)) {
      if (!ids.test(id) || id === "panel.datetime") continue;
      const e = simulate(id, service, data);
      if (e) delta[id] = e;
    }
    const keys = Object.keys(delta);
    if (!keys.length) return { simulated: true, note: "仅记录模拟调用，未修改状态" };
    Object.assign(overrides, delta);
    for (const id of keys) if (id.startsWith("timer.")) scheduleTimer(id);
    emit(keys);
    return { simulated: true, changed: keys };
  }
  async function importSnapshot(doc) {
    const data = entries(doc?.entities ?? doc?.states ?? doc);
    if (!Object.keys(data).length) invalid("没有可导入的实体");
    credentialsEpoch++;
    pauseStartup();
    diag.reset();
    drop();
    attempt = 0;
    statusText = "已导入离线快照";
    savedAt = Date.parse(doc?.saved_at) || Date.now();
    replace("snapshot", () => { frozen = data; });
    cacheAll();
    persist();
    await pendingStore;
  }
  function exportSnapshot() {
    if (!confirm("快照可能包含个人信息和设备状态，请妥善保管。确定导出？")) return;
    const doc = { version: 1, saved_at: new Date().toISOString(), entities: snapshot() };
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([JSON.stringify(doc, filter, 2)], { type: "application/json" }));
    a.download = "hmi-entities.json";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 30000);
  }

  let listTimer, formBusy = false, editing = false;
  const ui = id => dialog.querySelector("#os-" + id);
  const text = (id, value) => { ui(id).textContent = value; };
  const notice = (str = "") => text("notice", str);
  function draw() {
    const info = sourceStatus();
    text("summary", info.summary);
    text("status", statusText || (mode === "mock"
      ? "模拟实体仅保存在此浏览器，可在下方增删和修改。"
      : "当前使用快照，实体不会随设备更新。"));
    text("when", mode === "snapshot" && savedAt ? "最近更新 " + new Date(savedAt).toLocaleString() : "");
    for (const name of ["live", "mock", "snapshot"])
      ui(name).setAttribute("aria-pressed", String(name === mode));
    text("live", connected() ? "HA 实时" : "连接 HA");
    ui("refresh").disabled = !connected();
    ui("repair").hidden = !diag.available();
    ui("disconnect").disabled = !link && !reconnect && !startupURL;
    ui("delete").hidden = mode !== "mock";
    text("apply", mode === "mock" ? "保存模拟实体" : "临时覆盖");
    text("hint", mode === "mock" ? "模拟值保存在本浏览器。其他来源缺少的 panel.* 实体也会使用这里的值。"
      : "修改只影响当前会话，不写回设备或缓存。切换来源或重置预览后恢复。");
    text("storage", storageError);
    list();
    currentValue();
  }
  function list() {
    const search = ui("search").value.trim().toLowerCase();
    const records = snapshot(), box = ui("results");
    const keys = Object.keys(records).filter(id => !search || id.toLowerCase().includes(search)
      || String(records[id]?.attributes?.friendly_name ?? "").toLowerCase().includes(search)).sort();
    text("matches", keys.length > 150 ? "显示前 150 个 / " + keys.length : "共 " + keys.length + " 个");
    const frag = document.createDocumentFragment();
    for (const id of keys.slice(0, 150)) {
      const e = records[id], item = document.createElement("button");
      item.type = "button";
      const caption = document.createElement("b"), value = document.createElement("span"), key = document.createElement("small");
      caption.textContent = e.attributes?.friendly_name || id;
      value.textContent = (overrides[id] ? "模拟 · " : "") + String(e.state);
      key.textContent = id;
      item.title = id + " · " + value.textContent;
      item.append(caption, value, key);
      if (id === ui("entity").value) item.className = "active";
      item.onclick = () => loadEditor(id);
      frag.append(item);
    }
    box.replaceChildren(frag);
  }
  function deferList() {
    if (listTimer) return;
    listTimer = setTimeout(() => {
      listTimer = null;
      if (dialog.open) list();
    }, 300);
  }
  function currentValue() {
    const id = ui("entity").value.trim(), e = read(id);
    ui("apply").disabled = formBusy || id === "panel.datetime";
    ui("delete").disabled = !mock[id];
    text("current", e ? "当前值 " + String(e.state) + (overrides[id] ? "（模拟）" : "") +
      (e.last_updated ? " · " + new Date(e.last_updated).toLocaleString() : "") : "可新增模拟值");
  }
  function fillEntity(id) {
    const e = read(id);
    const doc = e ? { state: e.state, attributes: e.attributes } : { state: "on", attributes: { friendly_name: "示例开关" } };
    ui("json").value = JSON.stringify(doc, filter, 2);
  }
  function loadEditor(id) {
    editing=false;
    ui("entity").value = id;
    fillEntity(id);
    currentValue();
    list();
    notice();
  }
  async function apply() {
    const id = ui("entity").value.trim();
    if (id === "panel.datetime") invalid("日期时间由浏览器时钟提供");
    const doc = entity(id, JSON.parse(ui("json").value, filter));
    const e = changedEntity(id, doc.state, doc.attributes, read(id));
    e.available = doc.available;
    clearTimeout(hotTimers.get(id));
    hotTimers.delete(id);
    if (mode === "mock") {
      delete overrides[id];
      mock[id] = e;
      store({}, { [id]: e }, false, "mock");
    } else {
      overrides[id] = e;
    }
    emit([id]);
    publish();
    if (mode === "mock") await pendingStore;
    notice(mode === "mock" ? "已更新模拟实体" : "已应用临时值");
  }
  function vaultLabel() {
    const save = ui("saveToken").checked, automatic = ui("unlockMode").value === "auto";
    ui("unlockOptions").hidden = !save;
    ui("autoNote").hidden = !save || !automatic;
    ui("unlock").hidden = !save || (automatic && (vaultMode!=="manual" || !!ui("token").value.trim()));
    ui("key").placeholder = automatic ? "输入原口令以转换" : "至少 8 位";
    text("restoreHint", !automatic ? "每次打开编辑器后，输入本地口令并点击「连接并同步」。"
      : !startupURL && vaultMode === "auto" ? "已暂停自动恢复连接。点击「连接并同步」可重新启用。"
      : "连接成功后，下次打开编辑器时将自动连接 HA。手动断开后暂停。");
    ui("forget").hidden = !vaultMode;
    ui("token").placeholder = vaultMode ? "留空使用已保存的令牌" : "长期访问令牌";
    ui("saveToken").disabled = !db || !crypto.subtle;
  }
  function forget(remove = true) {
    credentialsEpoch++;
    if (remove) store({ vault: null, startup:null });
    startupURL = "";
    resumePending = false;
    vaultMode = "";
    ui("unlockMode").value = "manual";
    ui("saveToken").checked = false;
    ui("token").value = ui("key").value = "";
    vaultLabel();
  }
  async function startConnection() {
    if (formBusy) return;
    diag.reset();
    let url;
    try{url=normalize(ui("url").value)}
    catch(err){diag.fail({stage:"address"});draw();throw err}
    const save = ui("saveToken").checked, key = ui("key").value;
    const automatic = save && ui("unlockMode").value === "auto";
    if (url.startsWith("ws:") && !confirm("WS 会以明文发送令牌和状态。请优先使用 WSS。"+
      (automatic ? "每次启动编辑器都会自动发送令牌至 "+url+"。确定只在可信局域网内使用？" : "确定仅在可信局域网连接？"))) return;
    formBusy = true;
    resumePending = false;
    const epoch = ++credentialsEpoch;
    ui("connection").disabled = true;
    try {
      let token = ui("token").value.trim();
      ui("token").value = ui("key").value = "";
      if (!token && !vaultMode) invalid("请输入 Home Assistant 长期访问令牌");
      if (!token) token = await credential(url, key, null, await load("info", "vault"));
      const vault = save ? await credential(url, key, token, null, automatic) : null;
      if (!dialog.open || epoch !== credentialsEpoch) return;
      const { remember, cache, retry } = config;
      config = { url, remember, cache, retry, scope:ui("scope").value };
      ui("url").value = url;
      attempt = 0;
      connect(url, token, vault, epoch);
      ui("ha").open = false;
    } catch(err){
      diag.fail({stage:"credential",url});
      draw();
      throw err;
    } finally {
      formBusy = false;
      vaultLabel();
      ui("connection").disabled = false;
      currentValue();
    }
  }
  function makeUI() {
    dialog = document.createElement("dialog");
    dialog.id = "offlineSources";
    dialog.setAttribute("aria-label", "数据源");
    dialog.innerHTML = `
      <div class="os-row"><h3>数据源</h3><b id="os-summary"></b><i></i><button id="os-close">关闭</button></div>
      <div class="os-row os-modes">
        <button id="os-mock">模拟实体</button><button id="os-snapshot">离线快照</button>
        <button id="os-live">HA 实时</button><i></i>
        <button id="os-import">导入快照</button><input type="file" id="os-file" accept=".json,application/json" hidden>
        <button id="os-export">导出快照</button><button id="os-clear">清除缓存</button>
      </div>
      <div class="os-row"><span id="os-status" role="status"></span><small id="os-when"></small><i></i>
        <button id="os-repair" hidden>查看修复建议</button><button id="os-refresh">刷新实体</button><button id="os-disconnect">断开连接</button></div>
      <details id="os-ha"><summary>连接 Home Assistant</summary>
        <fieldset id="os-connection">
          <div class="os-row">
            <label>服务器地址（含端口）<input id="os-url" spellcheck="false" autocomplete="off" placeholder="ws://homeassistant.local:8123"></label>
            <label>访问令牌<input id="os-token" type="password" autocomplete="new-password"></label>
            <label id="os-unlock">本地口令<input id="os-key" type="password" autocomplete="new-password" placeholder="至少 8 位"></label>
          </div>
          <div class="os-row">
            <label>订阅范围
              <select id="os-scope">
                <option value="project">按项目需要</option>
                <option value="all">全量兼容</option>
              </select>
            </label>
            <small>连接时生效。按项目跟随布局、脚本和模板依赖，遍历全部实体时会订阅全部。查找其他实体或使用旧版 HA 可选全量兼容。</small>
          </div>
          <div class="os-row">
            <label><input type="checkbox" id="os-remember">记住地址</label>
            <label><input type="checkbox" id="os-retry">断线重连</label>
            <label><input type="checkbox" id="os-cache">缓存实体快照</label>
            <label><input type="checkbox" id="os-saveToken">本地加密保存令牌</label>
            <i></i><button id="os-forget">删除凭据</button><button class="primary" id="os-connect">连接并同步</button>
          </div>
          <div id="os-unlockOptions" hidden>
            <div class="os-row">
              <label>恢复方式
                <select id="os-unlockMode">
                  <option value="manual">手动恢复连接</option>
                  <option value="auto">自动恢复连接</option>
                </select>
              </label>
              <small id="os-restoreHint"></small>
            </div>
            <small id="os-autoNote" hidden>仅适合可信的个人浏览器。同一站点的脚本也能使用本地密钥读取令牌。自动恢复只同步实体，设备操作默认关闭。</small>
          </div>
        </fieldset>
        <small>浏览器直连 HA，建议使用 WSS 和独立的低权限账户。请允许浏览器访问局域网。断线后回退到快照，设备操作需在实时预览中单独启用。保存令牌会同时记住地址。实体快照以明文保存在本机。</small>
      </details>
      <div class="os-row"><span id="os-notice" role="status"></span><span id="os-storage" role="alert"></span></div>
      <div class="os-grid">
        <div>
          <div class="os-row"><input id="os-search" type="search" placeholder="搜索实体 ID 或名称" aria-label="搜索实体 ID 或名称"><small id="os-matches"></small></div>
          <div id="os-results"></div>
        </div>
        <div>
          <div class="os-row"><input id="os-entity" spellcheck="false" placeholder="switch.demo" aria-label="实体 ID"><button id="os-read">重新读取</button><button id="os-new">新增</button></div>
          <small id="os-current"></small>
          <label>实体状态与属性 · JSON<textarea id="os-json" spellcheck="false"></textarea></label>
          <small id="os-hint"></small>
          <div class="os-row"><button id="os-reset">重置临时值</button><i></i><button id="os-delete">删除实体</button><button id="os-apply" class="primary"></button></div>
        </div>
      </div>`;
    document.body.append(dialog);
    dialog.onkeydown = event => {
      event.stopPropagation();
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "s") event.preventDefault();
    };
    function bind(id, fn) {
      ui(id).onclick = async () => {
        notice();
        try { await fn(); }
        catch (err) { notice(err instanceof SyntaxError ? "JSON 语法错误，请核对引号和逗号。" : err.message); }
      };
    }
    bind("close", () => dialog.close());
    dialog.onclose = () => {
      ui("token").value = ui("key").value = "";
      ui("results").replaceChildren();
    };
    bind("snapshot", () => { credentialsEpoch++; disconnect(); loadEditor(""); });
    bind("mock", () => { credentialsEpoch++; disconnect("mock"); loadEditor(""); });
    bind("disconnect", async () => {
      credentialsEpoch++;
      disconnect();
      await pendingStore;
      loadEditor("");
      notice("已断开，使用本机快照");
    });
    bind("live", () => { ui("ha").open = true; ui("url").focus(); });
    bind("connect", startConnection);
    bind("repair",()=>diag.open());
    bind("forget", () => { forget(); notice("已删除浏览器保存的凭据，当前连接不受影响"); });
    bind("refresh", async () => {
      const s = link;
      if (!connected()) return;
      if(s.sub){s.resubscribe(true);return;}
      const previous = { ...frozen };
      let fresh;
      try{fresh=entries(await request(s, { type: "get_states" }), true)}
      catch(err){if(link===s){diag.fail({stage:"sync",url:config.url});draw();throw err}return}
      if (link !== s) return;
      diag.reset();
      ui("repair").hidden=true;
      // Retain any events delivered while the refresh was in flight.
      const delta = empty();
      for (const id of new Set([...Object.keys(fresh), ...Object.keys(previous)]))
        if (!id.startsWith("panel.") && frozen[id] === previous[id]) delta[id] = fresh[id] || null;
      eventDelta(delta);
      notice("已刷新实体");
    });
    bind("clear", async () => {
      if (!confirm("将断开连接并清除本浏览器的 HA 地址、令牌和实体快照，保留模拟实体。继续？")) return;
      diag.reset();
      drop();
      attempt = 0;
      clearTimeout(cacheTimer);
      cacheTimer = null;
      changes = empty();
      forget(false);
      savedAt = 0;
      config = defaults();
      statusText = "";
      replace("mock", () => { frozen = empty(); });
      store({ config, vault: null, startup:null, savedAt: null }, null, true);
      fillSettings();
      loadEditor("");
      await pendingStore;
      notice("已清除 HA 地址、令牌和快照");
    });
    bind("export", exportSnapshot);
    bind("import", () => ui("file").click());
    ui("file").onchange = async event => {
      const file = event.target.files[0];
      event.target.value = "";
      if (!file) return;
      try {
        if (file.size > 64 * 1024 * 1024) invalid("快照超过 64 MiB");
        if ((link || Object.keys(frozen).length) && !confirm("将断开实时连接并替换当前快照，继续？")) return;
        await importSnapshot(JSON.parse(await file.text(), filter));
        loadEditor("");
      } catch (err) { notice(err instanceof SyntaxError ? "文件不是有效的 JSON 快照" : err.message); }
    };
    bind("apply", apply);
    bind("new", () => { loadEditor(""); ui("entity").focus(); });
    bind("read", () => loadEditor(ui("entity").value.trim()));
    bind("reset", () => { reset(); loadEditor(ui("entity").value.trim()); });
    bind("delete", () => {
      const id = ui("entity").value.trim();
      if (mode !== "mock" || !mock[id] || !confirm("确定删除 " + id + "？")) return;
      delete mock[id];
      delete overrides[id];
      clearTimeout(hotTimers.get(id));
      hotTimers.delete(id);
      store({}, { [id]: null }, false, "mock");
      emit([id]);
      publish();
      loadEditor("");
    });
    ui("search").oninput = list;
    ui("json").oninput = () => {editing=true};
    ui("entity").oninput = currentValue;
    ui("token").oninput = vaultLabel;
    ui("unlockMode").onchange = () => {
      if (ui("unlockMode").value !== "auto") pauseStartup();
      vaultLabel();
    };
    ui("saveToken").onchange = () => {
      if (ui("saveToken").checked) {
        config.remember = ui("remember").checked = true;
        persist();
      } else forget();
      vaultLabel();
    };
    for (const name of ["remember", "cache", "retry"]) {
      ui(name).onchange = () => {
        config[name] = ui(name).checked;
        if (name === "remember" && !config.remember) forget();
        if (name === "cache") cacheAll();
        if (name === "retry" && !config.retry && !link) disconnect(mode);
        persist();
      };
    }
    fillSettings();
    loadEditor("");
  }
  function fillSettings() {
    ui("url").value = config.url;
    ui("scope").value = config.scope;
    for (const key of ["remember", "cache", "retry"]) ui(key).checked = config[key];
    ui("saveToken").checked = !!vaultMode;
    ui("unlockMode").value = vaultMode || "manual";
    vaultLabel();
  }
  function open() {
    if (!dialog) makeUI();
    dialog.showModal();
    draw();
  }
  function stop() {
    credentialsEpoch++;
    drop();
    clearTimeout(clockTimer);
    for (const t of hotTimers.values()) clearTimeout(t);
    hotTimers.clear();
    flush();
    window.removeEventListener("pagehide", flush);
    update = null;
  }
  async function init(onChange) {
    tick();
    try {
      db = await database();
      const [prefs, stored, recalled, simulated, vault, startup] = await Promise.all([
        load("info", "config"), load("info", "savedAt"), load("snapshot"), load("mock"), load("info", "vault"), load("info","startup")
      ]);
      config = { ...defaults(), ...prefs };
      vaultMode = kind(vault);
      if (vaultMode === "auto" && config.remember && startup && startup === config.url && startup === vault.url && config.mode === "snapshot") {
        startupURL = startup;
        resumePending = true;
      }
      savedAt = stored || 0;
      frozen = entries(recalled);
      mock = entries(simulated);
      mode = config.mode === "snapshot" ? "snapshot" : "mock";
    } catch { storageFailure(); }
    update = onChange;
    window.addEventListener("pagehide", flush);
    publish();
  }
  window.OfflineSources = Object.freeze({ init, open, snapshot, dispatch, reset, stop,
    connected, status: sourceStatus, importSnapshot, setNeeds, resume });
})();

