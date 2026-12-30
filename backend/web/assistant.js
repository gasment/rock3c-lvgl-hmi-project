'use strict';

// Only a direct submit can run an instruction. Status polling never sends,
// replays or confirms an instruction and never touches the permission draft.
(() => {
  const el = id => document.getElementById('assistant-' + id);
  const node = (tag, text) => Object.assign(document.createElement(tag), {textContent:text});
  const visible = () => active === 'assistant' && !document.hidden;
  const read = path => request('assistant/' + path);
  const pageSize = 10, limit = 512;
  const engines = {off:'未启用', loading:'正在加载模型', exact:'名称与类别匹配', npu:'NPU 语义检索'};
  const states = {ready:'已就绪', simulated:'模拟结果', confirm:'待确认', rejected:'未执行',
    cancelled:'已取消', error:'失败', sent:'已发送', ok:'完成', expired:'已过期'};
  const intents = {on:'开启', off:'关闭', query:'查询', set_temperature:'设置温度', set_brightness:'调节亮度', set_percentage:'调节风速',
    set_hvac_mode:'切换空调模式', set_fan_mode:'设置空调风速档位', set_fan_percentage:'设置空调风速百分比', select_option:'设置选项',
    timer_start:'启动定时器', timer_pause:'暂停定时器', timer_resume:'继续定时器', timer_cancel:'取消定时器'};
  const domains = {light:'灯光', switch:'开关', sensor:'传感器', binary_sensor:'二值传感器',
    fan:'风扇', climate:'温控', panel:'本机实体', text_sensor:'文本传感器', number:'数值', select:'选择',
    input_boolean:'辅助开关', input_number:'辅助数值', input_select:'辅助选择', timer:'定时器',
    cover:'窗帘与门窗', vacuum:'扫地机', media_player:'媒体播放器'};
  const examples = document.querySelectorAll('#assistant .assistant-examples button');
  const granted = new Map(), aliases = new Map(), defaults = new Set();
  const denied = new Map();
  let rules = [], invalid = '', previousControls = new Set();
  let saved, diag, rows = [], filtered = [], page = 0, dirty = false, busy = false, loading = false;
  let timer, reading = false, freshness = 0, pollError = '', pinned = false, shown;
  let pending, expiryTimer, consumedToken;

  function notice(text = '', error = false) {
    el('notice').textContent = text;
    el('notice').classList.toggle('error-text', error);
  }
  function controls() {
    const simulated = el('debug').checked;
    const locked = !saved || loading || busy || !!pending;
    el('options').disabled = el('scope').disabled = locked;
    el('refresh').disabled = busy || loading || reading;
    el('reload').disabled = loading || busy || !!pending;
    el('reset').disabled = locked || !dirty;
    el('save').disabled = locked || !dirty || !!invalid;
    // An administrator may still switch off a saved NPU setting after hardware loss.
    el('npu').disabled = diag?.npu_available !== true && !(saved?.enabled && el('npu').checked);
    const reason = !saved ? '尚未读取配置' : dirty ? '请先保存或还原配置' : !saved.enabled ? '请先启用控制助手并保存' :
      !saved.devices?.some(d => !denied.has(d.id)) ? '请先授权至少一个未被排除的设备' : pending ? '请确认或取消上条指令' :
      busy || diag?.busy ? '正在处理…' : diag?.engine === 'loading' ? '模型正在加载…' : '';
    el('input').disabled = el('debug').disabled = locked || !!reason;
    for (const target of examples) target.disabled = el('input').disabled;
    el('send').disabled = el('input').disabled || !el('input').value.trim();
    el('hint').textContent = pending ? '请核对下方指令，确认后会操作真实设备。' : reason || (simulated ? '仅查看识别结果，不发布反馈或操作设备。' :
      '查询会发布反馈。网页控制指令须在本会话内再次确认，确认后会操作真实设备。');
    el('send').textContent = simulated ? '模拟识别' : '发送指令';
    el('confirm').disabled = el('cancel').disabled = !pending || busy;
    el('latest').hidden = !pinned || !!pending || busy;
  }

  // Only '*' is special. Avoid constructing backtracking regular expressions
  // from user input, including patterns with many consecutive wildcards.
  function matches(pattern, id) {
    let i = 0, j = 0, star = -1, retry = 0;
    while (i < id.length) {
      if (pattern[j] === '*') { star = j++; retry = i; }
      else if (pattern[j] === id[i]) { i++; j++; }
      else if (star >= 0) { i = ++retry; j = star + 1; }
      else return false;
    }
    while (pattern[j] === '*') j++;
    return j === pattern.length;
  }
  function readRules() {
    const unique = new Set();
    invalid = '';
    for (const [i, line] of el('blocked').value.split('\n').entries()) {
      const rule = line.trim().toLowerCase();
      if (!rule) continue;
      if (rule.length > 255 || (rule !== '*' && !/^[a-z0-9_*]+\.[a-z0-9_*]+$/.test(rule))) {
        invalid = '第 ' + (i + 1) + ' 行格式无效，请填写不超过 255 字符的实体 ID 或通配规则。';
        break;
      }
      unique.add(rule);
      if (unique.size > limit) { invalid = '黑名单最多 512 项。'; break; }
    }
    el('blocked').setAttribute('aria-invalid', String(!!invalid));
    el('block-error').textContent = invalid;
    if (invalid) return;
    rules = [...unique];
    const patterns = rules.filter(rule => rule.includes('*'));
    denied.clear();
    for (const {id} of rows) {
      const key = id.toLowerCase();
      const hit = patterns.find(rule => matches(rule, key)) || (unique.has(key) && key);
      if (hit) denied.set(id, hit);
    }
  }
  function updateRules() {
    readRules();
    filter(false);
    changed();
  }
  function counts() {
    const allowed = [...granted.keys()].filter(id => !denied.has(id));
    const controlled = allowed.filter(id => granted.get(id)).length;
    el('block-count').textContent = invalid ? '规则有误，保留上次有效预览' :
      rules.length + ' 条规则 · 命中 ' + denied.size + ' 项 · 覆盖白名单 ' + (granted.size - allowed.length) + ' 项';
    el('count').textContent = '查询 ' + allowed.length + ' / ' + limit + ' · 控制 ' + controlled +
      ' · 同类默认 ' + allowed.filter(id => defaults.has(id)).length +
      (granted.size > allowed.length ? ' · 白名单占用 ' + granted.size : '');
    el('grant').disabled = !!invalid || !filtered.some(d => !denied.has(d.id) && !granted.has(d.id));
    el('revoke').disabled = !!invalid || !filtered.some(d => !denied.has(d.id) && granted.has(d.id));
    el('matched').textContent = '匹配 ' + filtered.length + ' 项';
  }
  function changed() {
    dirty = true;
    notice(invalid || '尚未保存', !!invalid);
    counts();
    controls();
  }
  function check(text, name, checked) {
    const input = Object.assign(document.createElement('input'), {type:'checkbox', checked});
    input.setAttribute('aria-label', name + ' · ' + text);
    const label = node('label', '');
    label.className = 'check';
    label.append(input, text);
    return label;
  }
  function deviceRow(d) {
    const item = node('li', ''), info = node('div', ''), actions = node('div', '');
    const name = d.name || d.id;
    const title = node('strong', name);
    const hit = denied.get(d.id);
    if (hit) {
      const state = node('span', '已排除');
      state.className = 'state-tag';
      state.dataset.state = 'failed';
      title.append(state);
    }
    if (!d.available) {
      const state = node('span', d.missing ? '未找到' : '不可用');
      state.className = 'state-tag';
      title.append(state);
    }
    info.append(title, node('code', d.id));
    if (hit) {
      const hint = node('small', hit.includes('*') ? '命中 ' + hit + '，请在黑名单中修改' : '按实体 ID 排除');
      hint.className = 'assistant-hit';
      info.append(hint);
    }
    const caption = [...new Set([d.area, d.device, d.category].filter(v => v && v !== name))].join(' · ');
    if (caption) info.append(node('small', caption));
    if (d.feedback_entity) info.append(node('small', '状态反馈 · ' + d.feedback_entity));
    if (Array.isArray(d.options) && d.options.length) {
      const list = d.options.join('、');
      if (list.length > 60) {
        const details = node('details', '');
        details.className = 'assistant-choices';
        details.append(node('summary', '查看 ' + d.options.length + ' 个可选值'), node('div', list));
        info.append(details);
      } else {
        const note = node('small', '可选值 · ' + list);
        note.className = 'assistant-choices';
        info.append(note);
      }
    }
    actions.className = 'inline-controls';
    const query = check('查询', name, granted.has(d.id));
    const write = check('控制', name, granted.get(d.id) === true);
    const preferred = check('同类默认', name, defaults.has(d.id));
    preferred.title = '需先授权控制。同区域同类设备中只选一个，泛称控制时优先使用。';
    const block = check('排除', name, !!hit);
    block.firstChild.disabled = !!invalid || !!hit?.includes('*');
    block.firstChild.onchange = () => {
      const id = d.id.toLowerCase();
      const next = block.firstChild.checked ? [...rules, id] : rules.filter(rule => rule !== id);
      el('blocked').value = next.join('\n');
      updateRules();
    };
    const input = Object.assign(document.createElement('input'), {type:'text', spellcheck:false,
      value:aliases.get(d.id) || '', placeholder:'别名，用逗号分隔'});
    input.setAttribute('aria-label', name + ' · 别名');
    const sync = () => {
      query.firstChild.disabled = !!hit || !!invalid;
      input.disabled = !!hit || !!invalid || !query.firstChild.checked;
      write.firstChild.disabled = !!hit || !!invalid || (!d.controllable && !write.firstChild.checked);
      if (!write.firstChild.checked) defaults.delete(d.id);
      preferred.firstChild.checked = defaults.has(d.id);
      preferred.firstChild.disabled = !!hit || !!invalid || !write.firstChild.checked ||
        (!d.controllable && !preferred.firstChild.checked);
    };
    query.firstChild.onchange = () => {
      if (query.firstChild.checked) granted.set(d.id, false);
      else {
        granted.delete(d.id);
        write.firstChild.checked = false;
      }
      sync();
      changed();
    };
    write.firstChild.onchange = () => {
      query.firstChild.checked = true;
      granted.set(d.id, write.firstChild.checked);
      sync();
      changed();
    };
    preferred.firstChild.onchange = () => {
      if (preferred.firstChild.checked) defaults.add(d.id);
      else defaults.delete(d.id);
      changed();
    };
    input.oninput = () => {
      aliases.set(d.id, input.value);
      changed();
    };
    if (!d.controllable) write.title = '当前设备不支持控制';
    sync();
    actions.append(query, write, preferred, block);
    item.append(info, actions, input);
    return item;
  }
  function filter(reset = true) {
    if (reset) page = 0;
    const keyword = el('search').value.trim().toLowerCase();
    const access = el('access').value, domain = el('domain').value;
    filtered = rows.filter(d => {
      if (domain && domain !== d.domain) return false;
      if (access === 'blocked' && !denied.has(d.id)) return false;
      if (access === 'overridden' && (!denied.has(d.id) || !granted.has(d.id))) return false;
      if (access && !['blocked','overridden'].includes(access) && denied.has(d.id)) return false;
      if (access === 'control' && !granted.get(d.id)) return false;
      if (access === 'default' && !defaults.has(d.id)) return false;
      if (access === 'read' && !granted.has(d.id)) return false;
      if (access === 'none' && granted.has(d.id)) return false;
      return !keyword || [d.id, d.name, d.device, d.area, d.category, d.feedback_entity, aliases.get(d.id)]
        .some(v => v && v.toLowerCase().includes(keyword));
    });
    const total = Math.ceil(filtered.length / pageSize);
    page = Math.max(0, Math.min(page, total - 1));
    el('devices').replaceChildren(...filtered.slice(page * pageSize, (page+1) * pageSize).map(deviceRow));
    el('pages').hidden = total <= 1;
    el('prev').disabled = !page;
    el('next').disabled = page + 1 >= total;
    el('page').textContent = (page + 1) + ' / ' + total;
    counts();
  }
  function batch(grant) {
    // Individual edits can change an access or alias filter without a page turn.
    filter(false);
    const targets = filtered.filter(d => !denied.has(d.id) && granted.has(d.id) !== grant);
    if (!targets.length) return;
    if (grant && granted.size + targets.length > limit) return notice('最多授权 512 个设备，请缩小筛选范围。', true);
    const question = grant ? '为 ' + targets.length + ' 个设备添加查询权限？' :
      '移除 ' + targets.length + ' 个设备的查询与控制权限？';
    if (!confirm(question + '包含筛选结果的所有页，保存后生效。')) return;
    for (const d of targets) {
      if (grant) granted.set(d.id, false);
      else {
        granted.delete(d.id);
        defaults.delete(d.id);
      }
    }
    filter();
    changed();
  }
  function catalog(devices) {
    const index = new Map(devices.filter(d => !d.missing).map(d => [d.id, d]));
    for (const id of granted.keys()) {
      if (!index.has(id)) index.set(id, {id, domain:id.split('.')[0], missing:true});
    }
    rows = [...index.values()];
    readRules();
    const field = el('domain'), current = field.value;
    const options = [...new Set(rows.map(d => d.domain).filter(Boolean))].sort();
    field.replaceChildren(new Option('全部类型', ''), ...options.map(d => new Option(domains[d] || d, d)));
    if (options.includes(current)) field.value = current;
    filter(false);
  }
  function restore(data) {
    saved = data;
    dirty = false;
    el('enabled').checked = saved.enabled;
    el('npu').checked = saved.npu_enabled;
    el('floor').value = saved.location?.floor || '';
    el('room').value = saved.location?.room || '';
    el('blocked').value = (saved.blocked || []).join('\n');
    granted.clear();
    aliases.clear();
    defaults.clear();
    for (const d of saved.devices || []) {
      granted.set(d.id, !!d.control);
      if (d.control && d.default) defaults.add(d.id);
      aliases.set(d.id, (d.aliases || []).join('，'));
    }
    notice();
    catalog(rows);
    previousControls = new Set([...granted.keys()].filter(id => granted.get(id) && !denied.has(id)));
    controls();
  }
  function settingsDraft() {
    if (granted.size > limit) throw new Error('最多授权 512 个设备。');
    const devices = [...granted].map(([id, control]) => {
      const names = [...new Set((aliases.get(id) || '').split(/[,，]/).map(v => v.trim()).filter(Boolean))];
      if (names.length > 8 || names.some(n => [...n].length > 30)) {
        throw new Error(id + ' 最多 8 个别名，每个不超过 30 个字符。');
      }
      return {id, control, default:control && defaults.has(id), aliases:names};
    });
    const location = {floor:el('floor').value.trim(), room:el('room').value.trim()};
    return {enabled:el('enabled').checked, npu_enabled:el('npu').checked, location, devices, blocked:rules};
  }

  function trace(result) {
    const details = el('result'), steps = el('steps');
    details.replaceChildren();
    steps.replaceChildren();
    const field = (label, text, detail) => {
      if (!text) return;
      const value = node('dd', text);
      if (detail) value.append(node('small', detail));
      details.append(node('dt', label), value);
    };
    field('目标实体', result.id);
    field('意图', intents[result.intent] || result.intent);
    field('服务', result.service);
    if (result.data && Object.keys(result.data).length) field('参数', JSON.stringify(result.data));
    for (const t of result.targets || []) {
      field('状态读取', (t.name || t.id) + ' · ' + (t.state ?? '未知'), t.name && t.id);
    }
    for (const c of result.candidates || []) {
      field('候选设备', (c.name ? c.name + ' · ' : '') + c.id +
        (Number.isFinite(c.score) ? ' · 综合分 ' + c.score.toFixed(3) : ''), c.detail);
    }
    for (const s of result.steps || []) {
      const li = node('li', (s.name || '处理') + (Number.isFinite(s.ms) ? ' · ' + s.ms.toFixed(2) + ' ms' : ''));
      if (s.detail) li.append(node('small', s.detail));
      steps.append(li);
    }
    el('trace').hidden = !details.children.length && !steps.children.length;
  }
  function render(result = {}) {
    const data = result || {};
    shown = JSON.stringify(data);
    el('state').textContent = states[data.status] || data.status || '';
    el('state').dataset.state = ['error','rejected'].includes(data.status) ? 'failed' : data.status === 'ok' ? 'running' : '';
    el('output-label').textContent = pinned ? '本次调试' : '最近反馈';
    el('stamp').textContent = [data.request_id ? '#' + data.request_id : '',
      ({web:'网页', entity:'实体', native:'ESPHome'})[data.source] || data.source,
      data.status && data.at ? new Date(data.at).toLocaleString('zh-CN', {hour12:false}) : ''].filter(Boolean).join(' · ');
    el('request').textContent = data.text || '';
    el('output').textContent = data.message || '暂无反馈';
    trace(data);
  }

  function clearPending() {
    clearInterval(expiryTimer);
    pending = null;
    el('confirmation').hidden = true;
  }
  function offer(token, restored = false) {
    pending = {token, until:Date.now()+30000};
    el('confirmation').hidden = false;
    const update = () => {
      const seconds = Math.ceil((pending.until-Date.now()) / 1000);
      if (seconds <= 0) {
        consumedToken = pending.token;
        clearPending();
        el('state').textContent = states.expired;
        el('run-error').textContent = '确认已超时，请重新发送指令。';
        controls();
      } else el('expiry').textContent = restored ? '从发起请求时起 30 秒内有效' : seconds + ' 秒后过期';
    };
    update();
    expiryTimer = setInterval(update, 500);
  }
  async function run(decision) {
    if (busy || loading) return;
    const confirmAction = decision !== undefined;
    const debug = el('debug').checked;
    const text = el('input').value.trim();
    if (confirmAction ? !pending || Date.now() >= pending.until : !text || el('send').disabled) return;
    const body = confirmAction ? {token:pending.token, cancel:decision === 'cancel'} : {text, debug};
    if (confirmAction) consumedToken = pending.token;
    clearPending();
    busy = true;
    pinned = true;
    freshness++;
    el('run-error').textContent = '';
    render({text, message:confirmAction ? '正在提交…' : '正在识别…'});
    controls();
    try {
      const result = await request(confirmAction ? 'assistant/confirm' : 'assistant/run', 'POST', body);
      pinned = debug && !confirmAction;
      if (!confirmAction && !debug && result.status === 'confirm' && result.token) {
        pinned = true;
        offer(result.token);
      }
      render(result);
      if (!confirmAction) el('trace').open = true;
    } catch (e) {
      render({text, message:'未收到处理结果'});
      el('run-error').textContent = e.message + (confirmAction && decision !== 'cancel' ? '。请核对设备状态后再操作。' : '');
    } finally {
      busy = false;
      controls();
      poll();
    }
  }

  function paintStatus() {
    el('engine').textContent = pollError ? '状态不可用' : (engines[diag?.engine] || '正在连接') + (diag?.busy ? ' · 处理中' : '');
    el('engine').dataset.state = pollError ? 'failed' : diag?.engine === 'npu' ? 'running' : '';
    el('index').textContent = diag ? '已索引 ' + (diag.indexed ?? 0) + ' 项' : '';
    el('warning').textContent = [...new Set([pollError, diag?.warning,
      diag?.npu_available === false ? diag.npu_detail || 'NPU 不可用，使用名称与类别匹配。' : ''].filter(Boolean))].join(' · ');
    if (!pinned && !pending && !busy && diag && shown !== JSON.stringify(diag.last || {})) render(diag.last);
    controls();
  }
  async function poll() {
    clearTimeout(timer);
    if (!visible() || reading || busy) return;
    const revision = freshness;
    reading = true;
    controls();
    try {
      const data = await read('status');
      if (revision === freshness) {
        diag = data;
        pollError = '';
        const current = data.last?.status === 'confirm' && data.last.token;
        if (!busy && pending && current !== pending.token) {
          clearPending();
          pinned = false;
          if (data.last?.status === 'confirm' && !current && data.last.source === 'web') {
            el('run-error').textContent = '本次确认已过期或失效，请重新发送指令。';
          }
        }
        if (!busy && !dirty && !pinned && !pending && current && current !== consumedToken) {
          render(data.last);
          offer(current, true);
        }
      }
    } catch (e) {
      if (revision === freshness) pollError = e.message;
    } finally {
      reading = false;
      paintStatus();
      if (visible() && !busy) {
        const delay = diag?.busy || diag?.engine === 'loading' ? 1000 : 4000;
        timer = setTimeout(poll, revision === freshness ? delay : 0);
      }
    }
  }
  async function load(refresh = false) {
    if (loading || busy || pending) return;
    loading = true;
    controls();
    try {
      if (!saved || (!dirty && !refresh)) restore(await read('settings'));
      el('catalog-warning').textContent = '正在读取设备…';
      const data = await read(refresh ? 'devices?refresh=1' : 'devices');
      catalog(data.devices || []);
      el('catalog-warning').textContent = data.warning || '';
    } catch (e) {
      el('catalog-warning').textContent = e.message;
    } finally {
      loading = false;
      controls();
    }
  }
  async function save() {
    if (!dirty || busy || loading || pending || invalid) return;
    let draft;
    try { draft = settingsDraft(); }
    catch (e) { return notice(e.message, true); }
    const added = draft.devices.filter(d => d.control && !previousControls.has(d.id) && !denied.has(d.id)).length;
    if (added && !confirm('将为 ' + added + ' 个设备新增或恢复控制权限。本机和 ESPHome 写入的文本指令通过校验后直接执行，只有网页调试需要二次确认。继续保存？')) return;
    busy = true;
    freshness++;
    controls();
    try {
      restore(await request('assistant/settings', 'PUT', draft));
      pinned = false;
      shown = null;
      el('debug').checked = true;
      el('run-error').textContent = '';
      notice('已保存并应用');
    } catch (e) {
      notice(e.message, true);
    } finally {
      busy = false;
      controls();
      poll();
    }
  }

  for (const button of document.querySelectorAll('#assistant .entity-copy')) {
    button.onclick = () => copyEntityID(button.textContent, button);
  }
  for (const button of examples) {
    button.onclick = () => {
      el('debug').checked = true;
      el('input').value = button.textContent;
      controls();
      el('input').focus();
    };
  }
  el('floor').oninput = el('room').oninput = changed;
  el('options').onchange = () => {
    if (el('enabled').checked && !saved.enabled && diag?.npu_available === false) el('npu').checked = false;
    changed();
  };
  el('grant').onclick = () => batch(true);
  el('blocked').oninput = updateRules;
  el('revoke').onclick = () => batch(false);
  el('search').oninput = el('access').onchange = el('domain').onchange = () => filter();
  el('prev').onclick = () => { page--; filter(false); };
  el('next').onclick = () => { page++; filter(false); };
  el('reset').onclick = () => restore(saved);
  el('save').onclick = save;
  el('refresh').onclick = () => {
    if (!saved) load();
    poll();
  };
  el('reload').onclick = () => load(true);
  el('test').onsubmit = event => { event.preventDefault(); run(); };
  el('input').oninput = el('debug').onchange = controls;
  el('confirm').onclick = () => run('confirm');
  el('cancel').onclick = () => run('cancel');
  el('latest').onclick = () => {
    pinned = false;
    el('run-error').textContent = '';
    render(diag?.last);
    controls();
    poll();
  };
  function activate() {
    clearTimeout(timer);
    if (!visible()) {
      if (active !== 'assistant' && !pending) el('debug').checked = true;
      return;
    }
    poll();
    if (!saved || !dirty) load();
  }
  window.addEventListener('hashchange', activate);
  document.addEventListener('visibilitychange', activate);
  activate();
})();
