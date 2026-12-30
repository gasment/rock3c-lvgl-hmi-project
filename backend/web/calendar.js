'use strict';

// Share the admin page's request, active tab and entity copy helpers.
(() => {
  const path = 'sensors/calendar';
  const el = id => document.getElementById('calendar-' + id);
  const form = el('sensor-form'), fields = form.elements;
  const sources = {local: '内置离线历表', api: '自定义 API'};
  const mappings = [
    ['lunar_year', '干支年'], ['zodiac', '生肖'], ['lunar_month', '农历月'], ['lunar_day', '农历日'],
    ['solar_term', '节气'], ['festival', '节日'], ['is_holiday', '法定假日'], ['is_workday', '工作日']
  ];
  const paths = mappings.map(([name, title]) => {
    const label = document.createElement('label');
    const key = document.createElement('small');
    const input = document.createElement('input');
    key.textContent = name;
    input.name = 'map_' + name;
    input.placeholder = 'data.days[0].' + name;
    input.spellcheck = false;
    input.autocapitalize = 'off';
    label.append(title, key, input);
    el('mapping').append(label);
    return [name, input];
  });
  let loaded = false, dirty = false, busy = false, polling = false, timer, version = 0;
  const visible = () => active === 'sensors' && !document.hidden;
  const apiMode = () => fields.enabled.checked && fields.source.value === 'api';
  const json = value => value == null ? '—' : JSON.stringify(value, null, 2);
  const yesNo = value => value == null ? '未知' : value ? '是' : '否';
  const stamp = value => value ? new Date(value).toLocaleString('zh-CN', {hour12: false}) : '—';

  function notice(text = '', failed = false) {
    el('notice').textContent = text;
    el('notice').classList.toggle('error-text', failed);
  }

  function controls() {
    fields.enabled.disabled = el('save').disabled = !loaded || busy;
    el('fields').disabled = !loaded || busy || !fields.enabled.checked;
    el('refresh').disabled = busy || polling;
    el('api-options').hidden = el('test').hidden = !apiMode();
    el('test').disabled = busy;
    for (const field of el('api-options').querySelectorAll('input, select, textarea')) {
      field.disabled = !apiMode();
    }
    el('body-field').hidden = fields.body.disabled = !apiMode() || fields.method.value !== 'POST';
  }

  function settings(config) {
    const api = config.api || {};
    fields.enabled.checked = config.enabled;
    fields.source.value = config.source;
    fields.fallback.checked = config.fallback;
    fields.url.value = api.url || '';
    fields.method.value = api.method || 'GET';
    fields.headers.value = Object.keys(api.headers || {}).length ? json(api.headers) : '';
    fields.body.value = api.body || '';
    fields.timeout_ms.value = api.timeout_ms ?? 5000;
    fields.retries.value = api.retries ?? 2;
    fields.retry_interval_ms.value = api.retry_interval_ms ?? 60000;
    for (const [key, input] of paths) input.value = api.mapping?.[key] || '';
    el('hidden-note').hidden = ![fields.url, fields.body, fields.headers].some(field => field.value.includes('********'));
    loaded = true;
    dirty = false;
  }

  function draft() {
    const config = {enabled: fields.enabled.checked, source: fields.source.value, fallback: fields.fallback.checked};
    if (!apiMode()) return config; // Leave the saved API and its credentials intact.
    let headers;
    try {
      headers = JSON.parse(fields.headers.value.trim() || '{}');
      if (!headers || typeof headers !== 'object' || Array.isArray(headers) ||
          Object.values(headers).some(value => typeof value !== 'string')) throw Error();
    } catch {
      fields.headers.focus();
      throw Error('请求头请填写 JSON 对象，每项的值都应为字符串。');
    }
    config.api = {
      method: fields.method.value, url: fields.url.value.trim(), headers,
      body: fields.method.value === 'POST' ? fields.body.value : '',
      timeout_ms: fields.timeout_ms.valueAsNumber, retries: fields.retries.valueAsNumber,
      retry_interval_ms: fields.retry_interval_ms.valueAsNumber,
      mapping: Object.fromEntries(paths.map(([name, input]) => [name, input.value.trim()]).filter(([, v]) => v))
    };
    return config;
  }

  function readings({config, status: s}) {
    const attrs = s.attributes || {};
    const fallback = s.available && s.error && attrs.source === 'local' && config.source === 'api';
    el('state').textContent = !config.enabled ? '已禁用' : fallback ? '已回退' :
      s.pending ? '更新中' : s.available ? '可用' : '不可用';
    el('state').dataset.state = !config.enabled || s.pending ? '' : s.available && !fallback ? 'online' : 'failed';
    el('date').textContent = s.date || '—';
    el('lunar').textContent = attrs.lunar_text || '—';
    el('festival').textContent = attrs.festival || '—';
    el('holiday').textContent = yesNo(attrs.is_holiday);
    el('workday').textContent = yesNo(attrs.is_workday);
    el('origin').textContent = (sources[attrs.source] || attrs.source || '—') + (s.cached ? ' · 当天缓存' : '');
    el('updated').textContent = stamp(s.updated_at);
    el('attempt').textContent = [s.attempt ? '第 ' + s.attempt + ' 次' : '',
      s.next_retry_at ? '下次重试 ' + stamp(s.next_retry_at) : ''].filter(Boolean).join(' · ');
    el('attempt-row').hidden = !el('attempt').textContent;
    el('failure').textContent = s.error || '';
    el('failure-row').hidden = !s.error;
    el('attributes').textContent = json(s.attributes);
  }

  function schedule(ms = 30000) {
    clearTimeout(timer);
    if (visible()) timer = setTimeout(refreshCalendar, ms);
  }

  async function refreshCalendar() {
    clearTimeout(timer);
    if (!visible() || busy || polling) return;
    polling = true;
    const generation = version;
    el('refresh').disabled = true;
    let delay = 30000;
    try {
      const data = await request(path);
      if (generation !== version) return;
      if (!dirty) settings(data.config);
      readings(data);
      if (data.status.pending || data.status.next_retry_at) delay = 3000;
    } catch (error) {
      if (generation !== version) return;
      el('state').textContent = '读取失败';
      el('state').dataset.state = 'failed';
      el('failure').textContent = error.message;
      el('failure-row').hidden = false;
    } finally {
      polling = false;
      controls();
      if (!busy) schedule(generation === version ? delay : 1500);
    }
  }

  async function send(test) {
    if (!loaded || busy || !form.reportValidity()) return;
    let config;
    try { config = draft(); }
    catch (error) { notice(error.message, true); return; }
    busy = true;
    version++;
    clearTimeout(timer);
    controls();
    notice(test ? '正在测试…' : '正在保存…');
    el('preview').hidden = true;
    try {
      if (test) {
        const result = await request(path + '/test', 'POST', config);
        el('raw').textContent = json(result.preview);
        el('mapped').textContent = json(result.attributes);
        el('preview').hidden = false;
        notice(result.error || '测试成功', !!result.error);
      } else {
        const data = await request(path, 'PUT', config);
        settings(data.config);
        readings(data);
        notice('已保存并应用');
      }
    } catch (error) {
      notice(error.message, true);
    } finally {
      busy = false;
      controls();
      schedule(1500);
    }
  }

  form.addEventListener('input', () => {
    dirty = true;
    el('preview').hidden = true;
    notice('尚未保存');
    controls();
  });
  form.addEventListener('submit', event => { event.preventDefault(); send(false); });
  el('test').addEventListener('click', () => send(true));
  el('refresh').addEventListener('click', refreshCalendar);
  el('copy').addEventListener('click', event => copyEntityID('panel.calendar', event.currentTarget));
  window.addEventListener('hashchange', refreshCalendar);
  document.addEventListener('visibilitychange', refreshCalendar);
  refreshCalendar();
})();
