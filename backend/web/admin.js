'use strict';

const sections = new Set(['overview', 'peripherals', 'gpio', 'display-settings', 'audio-settings', 'assistant', 'sensors', 'api', 'system']);
const message = document.querySelector('#message');
const settings = document.querySelector('#connections');
const backlight = document.querySelector('#backlight');
let backlightConfig;
let backlightDirty = false;
let pendingBrightness;
let sendingBrightness = false;
const display = document.querySelector('#display-form');
const displayKeys = ['theme','theme_delay_ms','auto_theme_source','dark_start','dark_end','dark_threshold'];
let displayDirty = false;
let lightAvailable = false;
const lightForm = document.querySelector('#light-sensor-form');
let lightConfig;
const climateForm = document.querySelector("#climate-sensor-form");
let climateConfig;
const radarForm = document.querySelector('#radar-sensor-form');
const radarBluetoothControls = document.querySelectorAll('[data-radar-bluetooth]');
let radarConfig;
let radarReading;
let radarBluetoothPending = false;
const labels = {disabled: '未启用', connecting: '连接中', online: '已连接',
  offline: '离线', auth_failed: '认证失败', listening: '监听中', bind_failed: '端口监听失败'};
const gpioForm = document.querySelector('#gpio-form');
const gpioLists = Object.fromEntries([...gpioForm.querySelectorAll('[data-gpio-list]')]
  .map(list => [list.dataset.gpioList, list]));
const gpioEntryTemplate = document.querySelector('#gpio-entry');
let gpioLevels = {};
let gpioSaving = false;
let active;

async function request(path, method = 'GET', data, signal) {
  const options = {method, cache: 'no-store', signal};
  if (data !== undefined) {
    options.headers = {'Content-Type': 'application/json'};
    options.body = JSON.stringify(data);
  }
  const result = await fetch('/api/' + path, options);
  if (result.status === 401) location.replace('/login');
  const document = await result.json();
  if (!result.ok) throw new Error(document.error || '请求失败');
  return document;
}

function status(text = '', error = false) {
  message.textContent = text;
  message.classList.toggle('error', error);
}

function card(parent, title, content) {
  const element = document.createElement('article');
  const name = document.createElement('h2');
  const value = document.createElement('strong');
  name.textContent = title;
  value.textContent = content;
  element.append(name, value);
  parent.append(element);
}

async function copyEntityID(id, button) {
  try {
    try {
      await navigator.clipboard.writeText(id);
    } catch {
      const field = document.createElement('textarea');
      field.value = id;
      field.readOnly = true;
      field.className = 'entity-copy-field';
      document.body.append(field);
      try {
        field.select();
        if (!document.execCommand('copy')) throw new Error('copy failed');
      } finally {
        field.remove();
        button.focus({preventScroll: true});
      }
    }
    status('已复制 ' + id);
  } catch {
    status('复制失败，可选中 ID 后手动复制', true);
  }
}

const entityTypeLabels = {
  sensor: '传感器', binary_sensor: '二值传感器', text_sensor: '文本传感器',
  switch: '开关', number: '数值', select: '选择', text: '文本输入', light: '灯光', button: '按钮'
};
const systemPower = document.querySelector('#system-power');
const deviceInfo = document.querySelector('#device-info');
const deviceFields = deviceInfo.querySelector('fieldset');
let deviceInfoVersion = 0;
let savedDeviceInfo;
let deviceSaving = false;
const adminPassword = document.querySelector('#admin-password');
const systemButtons = [...document.querySelectorAll('[data-system-button]')];
let systemStatus = {};
let systemActionPending = false;
const entityExposureForm = document.querySelector('#entity-exposure');
let entityType;
let savedExposure = new Set();
let pendingExposure = new Set();

function updateExposureState() {
  const dirty = savedExposure.size !== pendingExposure.size ||
    [...savedExposure].some(id => !pendingExposure.has(id));
  entityExposureForm.querySelector('button[type=submit]').disabled = !dirty;
  document.querySelector('#entity-count').textContent = 'ESPHome 已勾选 ' + pendingExposure.size + ' 项';
}

function selectEntityType(type, focus = false) {
  entityType = type;
  for (const tab of document.querySelectorAll('#entity-tabs [role=tab]')) {
    const selected = tab.dataset.type === type;
    tab.setAttribute('aria-selected', String(selected));
    tab.tabIndex = selected ? 0 : -1;
    document.getElementById(tab.getAttribute('aria-controls')).hidden = !selected;
    if (selected && focus) tab.focus();
  }
}

entityExposureForm.addEventListener('submit', async event => {
  event.preventDefault();
  const button = entityExposureForm.querySelector('button[type=submit]');
  if (button.disabled) return;
  for (const input of entityExposureForm.querySelectorAll('input')) input.disabled = true;
  button.disabled = true;
  try {
    const entities = await request('local-entities', 'PUT', {ids: [...pendingExposure]});
    if (active === 'api') paintLocalEntities(entities);
    status('实体暴露已保存，ESPHome 将在重连时刷新清单');
  } catch (error) {
    status(error.message, true);
  } finally {
    for (const input of entityExposureForm.querySelectorAll('input')) input.disabled = false;
    updateExposureState();
  }
});

function gpioID(row) {
  const field = row.querySelector('[name=gpio]');
  if (!field.validity.valid || !Number.isInteger(field.valueAsNumber)) return '';
  return 'panel.' + row.dataset.direction + '_gpio' + field.valueAsNumber;
}

function paintGPIORow(row) {
  const id = gpioID(row);
  const isSaved = Boolean(id && id === row.dataset.savedID);
  const value = isSaved ? gpioLevels[id] : undefined;
  const isOutput = row.dataset.direction === 'output';
  const pulse = isOutput && row.querySelector('[name=mode]').value === 'pulse';
  const level = value?.attributes?.level ?? value?.state;
  const high = level === true || level === 'on';
  const available = value && value.state !== 'unavailable';
  const copy = row.querySelector('[data-gpio-copy]');
  const state = row.querySelector('[data-gpio-state]');
  const entityState = row.querySelector('[data-gpio-entity-state]');
  const toggle = row.querySelector('[data-gpio-toggle]');
  copy.textContent = id || '—';
  copy.disabled = !id;
  const physical = high ? '高电平' : '低电平';
  state.textContent = pulse && value?.attributes?.busy ? '发送中' : (available || typeof value?.attributes?.level === 'boolean') ? physical :
    value?.attributes?.error || (isSaved ? '未就绪' : '待应用');
  entityState.textContent = value ? '实体 ' + (value.state === 'unknown' ? '无反馈' : available ? value.state : '不可用') : '';
  entityState.dataset.state = !available ? 'failed' :
    (value.state === true || value.state === 'on') ? 'online' : 'off';
  toggle.hidden = !isOutput || pulse;
  toggle.disabled = !available || gpioSaving || row.dataset.pending === 'true' || row.dataset.savedMode === 'pulse' || pulse;
  if (pulse) GPIOPulse.paint(row, value, gpioSaving || !isSaved);
  toggle.textContent = high ? '设置为低电平' : '设置为高电平';
  toggle.dataset.action = high ? 'gpio.set_low' : 'gpio.set_high';
}

function addGPIORow(kind, entry) {
  const row = gpioEntryTemplate.content.firstElementChild.cloneNode(true);
  row.dataset.direction = kind === 'outputs' ? 'output' : 'input';
  row.dataset.savedID = entry?.id ?? '';
  row.querySelector('[name=name]').value = entry?.name ?? '';
  const restore = row.querySelector('[name=restore]');
  restore.disabled = kind !== 'outputs';
  restore.checked = Boolean(entry?.restore);
  restore.closest('[data-gpio-restore]').hidden = restore.disabled;
  const bias = row.querySelector('[name=bias]');
  bias.disabled = kind !== 'inputs';
  bias.closest('[data-gpio-bias]').hidden = bias.disabled;
  bias.value = entry?.bias || 'default';
  const inverted = row.querySelector('[name=inverted]');
  inverted.checked = Boolean(entry?.inverted);
  row.querySelector('[data-gpio-polarity]').textContent = kind === 'outputs' ? '（低电平开启）' : '（低电平为真）';
  const mode = row.querySelector('[name=mode]');
  row.dataset.savedMode = mode.value = entry?.mode || 'continuous';
  row.querySelector('[data-output-mode]').hidden = kind !== 'outputs';
  if (kind === 'outputs') GPIOPulse.init(row, entry);
  const showStartWarning = () => {
    const pulse = mode.value === 'pulse';
    inverted.disabled = inverted.closest('label').hidden = pulse;
    restore.disabled = restore.closest('label').hidden = kind !== 'outputs' || pulse;
    row.querySelector('[data-edit-pulse]').hidden = !pulse;
    row.querySelector('[data-pulse-actions]').hidden = !pulse;
    if (!pulse) row.querySelector('[data-pulse-diagnostics]').hidden = true;
    row.querySelector('[data-gpio-start-warning]').hidden = kind !== 'outputs' || pulse || !inverted.checked;
  };
  mode.addEventListener('change', () => {showStartWarning(); paintGPIORow(row);});
  inverted.addEventListener('change', showStartWarning);
  showStartWarning();
  const number = row.querySelector('[name=gpio]');
  number.value = entry?.gpio ?? '';
  number.addEventListener('input', () => paintGPIORow(row));
  const copy = row.querySelector('[data-gpio-copy]');
  copy.addEventListener('click', () => copyEntityID(gpioID(row), copy));
  row.querySelector('[data-gpio-remove]').addEventListener('click', () => row.remove());
  async function runCommand(action, data) {
    if (gpioSaving || row.dataset.pending === 'true' || gpioID(row) !== row.dataset.savedID) return;
    row.dataset.pending = 'true';
    paintGPIORow(row);
    try {
      await request('command', 'POST', {binding: row.dataset.savedID, action, data});
      if (action === 'gpio_output') status('已执行 ' + data.command);
    } catch (error) {
      status(error.message, true);
    } finally {
      // A failed command can contain the most useful timing sample.
      try { readGPIOLevels(await request('gpio')); }
      catch (error) { status(error.message, true); }
      delete row.dataset.pending;
      if (row.isConnected) paintGPIORow(row);
    }
  }
  row.querySelector('[data-gpio-toggle]').addEventListener('click', event => runCommand(event.currentTarget.dataset.action));
  row.querySelector('[data-pulse-send]').addEventListener('click', () =>
    runCommand('gpio_output', {command: row.querySelector('[data-pulse-command]').value}));
  gpioLists[kind].append(row);
  paintGPIORow(row);
  return row;
}

function readGPIOLevels(data) {
  gpioLevels = Object.fromEntries([...data.inputs, ...data.outputs].map(entry => [entry.id, {
    state: entry.state ?? entry.level ?? 'unavailable',
    attributes: entry,
  }]));
  gpioForm.querySelectorAll('.gpio-entry').forEach(paintGPIORow);
}

function paintGPIO(data) {
  readGPIOLevels(data);
  for (const [kind, list] of Object.entries(gpioLists)) {
    list.replaceChildren();
    for (const entry of data[kind]) addGPIORow(kind, entry);
  }
  gpioForm.querySelector('[type=submit]').disabled = false;
}

for (const button of gpioForm.querySelectorAll('[data-gpio-add]')) {
  button.addEventListener('click', () => {
    if (!gpioSaving) addGPIORow(button.dataset.gpioAdd).querySelector('[name=name]').focus();
  });
}

gpioForm.addEventListener('submit', async event => {
  event.preventDefault();
  if (gpioSaving) return;
  for (const row of gpioLists.outputs.children) {
    if (row.querySelector('[name=mode]').value === 'pulse' && !row.pulseConfig) {
      status('请先为 ' + gpioID(row) + ' 配置脉冲序列', true);
      row.querySelector('[data-edit-pulse]').focus();
      return;
    }
  }
  const data = Object.fromEntries(Object.entries(gpioLists).map(([kind, list]) => [
    kind, [...list.children].map(row => ({
      name: row.querySelector('[name=name]').value.trim(),
      gpio: row.querySelector('[name=gpio]').valueAsNumber,
      ...(row.querySelector('[name=mode]').value === 'pulse'
        ? {mode: 'pulse', pulse: row.pulseConfig}
        : {inverted: row.querySelector('[name=inverted]').checked,
          ...(kind === 'outputs' ? {restore: row.querySelector('[name=restore]').checked}
            : {bias: row.querySelector('[name=bias]').value})}),
    })),
  ]));
  gpioSaving = true;
  const enabled = [...gpioForm.elements].filter(field => !field.disabled);
  enabled.forEach(field => { field.disabled = true; });
  try {
    paintGPIO(await request('gpio', 'PUT', data));
    status('GPIO 清单已保存并应用');
  } catch (error) {
    status(error.message, true);
  } finally {
    gpioSaving = false;
    enabled.forEach(field => { field.disabled = false; });
    gpioForm.querySelectorAll('.gpio-entry').forEach(paintGPIORow);
  }
});

const entityDetail = document.getElementById('entity-detail');
const detailRefresh = document.getElementById('entity-detail-refresh');
const detailStatus = document.getElementById('entity-detail-status');
const detailValues = document.getElementById('entity-detail-values');
const detailState = document.getElementById('entity-detail-state');
const detailAttrs = document.getElementById('entity-detail-attributes');
const detailTimes = document.getElementById('entity-detail-times');
let detailRequest;

function entityValue(value) {
  if (typeof value === 'string' && value.trim()) return value;
  return JSON.stringify(value, null, 2) ?? '—';
}

function detailRow(list, key, value) {
  const term = document.createElement('dt');
  const description = document.createElement('dd');
  term.textContent = key;
  description.textContent = value;
  list.append(term, description);
  return description;
}

function clearEntityDetail() {
  detailRequest?.abort();
  detailRequest = undefined;
  detailValues.hidden = true;
  detailState.textContent = '';
  detailAttrs.replaceChildren();
  detailTimes.replaceChildren();
  detailStatus.textContent = '';
}

async function readEntityDetail() {
  if (!entityDetail.open) return;
  clearEntityDetail();
  const controller = new AbortController();
  detailRequest = controller;
  const id = entityDetail.dataset.id;
  detailRefresh.disabled = true;
  detailStatus.classList.remove('error-text');
  detailStatus.textContent = '正在读取…';
  try {
    const v = await request('local-entities/' + encodeURIComponent(id), 'GET', undefined, controller.signal);
    if (!entityDetail.open || detailRequest !== controller) return;
    const badge = document.getElementById('entity-detail-availability');
    const stateless = v.type === 'button' && v.state == null;
    badge.dataset.state = v.available ? 'online' : 'offline';
    badge.textContent = stateless ? '' : v.available ? '可用' : '不可用';
    detailState.textContent = stateless ? '按钮无持续状态' : entityValue(v.state);
    for (const [key, label] of [['last_changed', '状态变化'], ['last_updated', '最近更新']]) {
      if (v[key] && !stateless) {
        const time = new Date(v[key]).toLocaleString('zh-CN', {hour12:false});
        detailRow(detailTimes, label + ' · ' + key, time).title = v[key];
      }
    }
    for (const [key, value] of Object.entries(v.attributes ?? {})) {
      detailRow(detailAttrs, key, entityValue(value));
    }
    if (!detailAttrs.childElementCount) detailAttrs.textContent = '暂无属性';
    detailStatus.textContent = '';
    detailValues.hidden = false;
  } catch (error) {
    if (entityDetail.open && detailRequest === controller) {
      detailStatus.classList.add('error-text');
      detailStatus.textContent = '读取失败，' + error.message;
    }
  } finally {
    if (detailRequest === controller) {
      detailRefresh.disabled = false;
      detailRequest = undefined;
    }
  }
}

function openEntityDetail(id, name) {
  entityDetail.dataset.id = id;
  document.getElementById('entity-detail-title').textContent = name + ' · 实体详情';
  document.getElementById('entity-detail-id').textContent = id;
  entityDetail.showModal();
  readEntityDetail();
}

detailRefresh.addEventListener('click', readEntityDetail);
document.getElementById('entity-detail-close').addEventListener('click', () => entityDetail.close());
entityDetail.addEventListener('close', () => {
  if (!entityDetail.open) clearEntityDetail();
});

function paintLocalEntities(entities) {
  const tabs = document.querySelector('#entity-tabs');
  const panels = document.querySelector('#entity-type-panels');
  tabs.replaceChildren();
  panels.replaceChildren();
  savedExposure = new Set(entities.filter(entity => entity.esphome).map(entity => entity.id));
  pendingExposure = new Set(savedExposure);
  const types = Object.keys(entityTypeLabels).filter(type => entities.some(entity => entity.type === type));
  for (const [index, type] of types.entries()) {
    const tab = document.createElement('button');
    tab.type = 'button';
    tab.id = 'entity-tab-' + type;
    tab.dataset.type = type;
    tab.setAttribute('role', 'tab');
    tab.setAttribute('aria-controls', 'entity-panel-' + type);
    tab.textContent = entityTypeLabels[type];
    tab.addEventListener('click', () => selectEntityType(type));
    tab.addEventListener('keydown', event => {
      const next = {ArrowLeft: (index + types.length - 1) % types.length,
        ArrowRight: (index + 1) % types.length, Home: 0, End: types.length - 1}[event.key];
      if (next === undefined) return;
      event.preventDefault();
      selectEntityType(types[next], true);
    });
    tabs.append(tab);

    const panel = document.createElement('section');
    panel.id = 'entity-panel-' + type;
    panel.setAttribute('role', 'tabpanel');
    panel.setAttribute('aria-labelledby', tab.id);
    const list = document.createElement('ul');
    list.className = 'entity-list';
    for (const {name, purpose, id, esphome} of entities.filter(entity => entity.type === type)) {
      const row = document.createElement('li');
      const info = document.createElement('div');
      const title = document.createElement('strong');
      title.textContent = name;
      const description = document.createElement('p');
      description.textContent = purpose;
      info.append(title, description);

      const code = document.createElement('button');
      code.type = 'button';
      code.className = 'entity-copy';
      code.textContent = id;
      code.title = '点击复制实体 ID';
      code.setAttribute('aria-label', '复制 ' + id);
      code.addEventListener('click', () => copyEntityID(id, code));
      const detail = document.createElement('button');
      detail.type = 'button';
      detail.className = 'entity-detail-open';
      detail.textContent = '详情';
      detail.setAttribute('aria-label', '详情 · ' + id);
      detail.setAttribute('aria-haspopup', 'dialog');
      detail.addEventListener('click', () => openEntityDetail(id, name));
      const actions = document.createElement('span');
      actions.className = 'entity-actions';
      actions.append(code, detail);

      const label = document.createElement('label');
      label.className = 'check';
      const check = document.createElement('input');
      check.type = 'checkbox';
      check.checked = esphome;
      check.setAttribute('aria-label', name + ' ESPHome 实体');
      check.addEventListener('change', () => {
        if (check.checked) pendingExposure.add(id);
        else pendingExposure.delete(id);
        updateExposureState();
      });
      label.append(check, 'ESPHome 实体');
      row.append(info, actions, label);
      list.append(row);
    }
    panel.append(list);
    panels.append(panel);
  }
  selectEntityType(types.includes(entityType) ? entityType : types[0]);
  updateExposureState();
}

function showAudioVolume() {
  document.querySelector('#audio-volume').value = audioForm.elements.volume.value + '%';
}

function showAudioSD() {
  const device = audioForm.elements.device.value || audioAutoDevice;
  document.querySelector('#audio-sd-row').hidden = device !== 'CARD=MAX98357A,DEV=0';
}

function paintAudio(data, updateForm = false) {
  audioAutoDevice = (data.devices.find(device => device.id === 'CARD=MAX98357A,DEV=0') || data.devices[0])?.id;
  const savedConfigChanged = !savedAudio || ['device', 'volume', 'sd_enabled']
    .some(key => savedAudio[key] !== data.config[key]);
  updateForm ||= !audioDirty && savedConfigChanged;
  if (updateForm) {
    const select = audioForm.elements.device;
    const choices = [new Option('自动 · 优先 MAX98357A', '')];
    for (const device of data.devices) choices.push(new Option(device.name + ' · ' + device.id, device.id));
    if (data.config.device && !data.devices.some(device => device.id === data.config.device)) {
      choices.push(new Option(data.config.device + ' · 未检测到', data.config.device));
    }
    select.replaceChildren(...choices);
    select.value = data.config.device;
    audioForm.elements.volume.value = data.config.volume;
    audioForm.elements.sd_enabled.checked = data.config.sd_enabled;
    savedAudio = data.config;
    audioDirty = false;
    showAudioVolume();
  }
  if (!touchAudioDirty) {
    touchAudioForm.elements.enabled.checked = data.config.touch_enabled;
    touchAudioForm.elements.volume.value = data.config.touch_volume;
    showTouchAudioVolume();
    if (touchAudioForm.elements.source.value !== data.config.touch_source) {
      touchAudioForm.elements.source.value = data.config.touch_source;
    }
  }
  showAudioSD();
  const sdOff = data.active_device === 'CARD=MAX98357A,DEV=0' && !data.config.sd_enabled;
  document.querySelector('#audio-device').textContent = sdOff ? 'MAX98357A · SD 已关闭' :
    data.active_device || '输出未就绪';
  document.querySelector('#audio-state').textContent = data.current
    ? '播放中 · ' + data.current + (data.queued ? ' · 排队 ' + data.queued : '') : '空闲';
  const error = document.querySelector('#audio-error');
  error.textContent = data.error;
  error.hidden = !data.error;
  document.querySelector('#audio-test').disabled = !data.active_device || sdOff;
  document.querySelector('#audio-play button').disabled = !data.active_device || sdOff;
  document.querySelector('#audio-stop').disabled = !data.current;
}

const audioForm = document.querySelector('#audio-form');
const audioPlay = document.querySelector('#audio-play');
const touchAudioForm = document.querySelector('#touch-audio-form');
let touchAudioDirty = false;
function showTouchAudioVolume() {
  document.querySelector('#touch-audio-volume').value = touchAudioForm.elements.volume.value + '%';
}
touchAudioForm.addEventListener('input', () => { touchAudioDirty = true; });
touchAudioForm.elements.volume.addEventListener('input', showTouchAudioVolume);
let audioBusy = false;
let audioPolling = false;
let audioDirty = false;
let savedAudio;
let audioAutoDevice;
audioForm.addEventListener('input', () => { audioDirty = true; });
audioForm.elements.device.addEventListener('change', showAudioSD);
audioForm.elements.volume.addEventListener('input', showAudioVolume);

async function audioAction(task, updateForm = false) {
  if (audioBusy) return;
  audioBusy = true;
  try {
    const data = await task();
    if (active === 'audio-settings') paintAudio(data, updateForm);
    status();
  } catch (error) {
    status(error.message, true);
  } finally {
    audioBusy = false;
  }
}

function sendAudio(action, source) {
  audioAction(async () => {
    await request('audio/playback', 'POST', {action, source});
    return request('audio');
  });
}

audioForm.addEventListener('submit', event => {
  event.preventDefault();
  audioAction(() => request('audio', 'PUT', {
    device: audioForm.elements.device.value, volume: audioForm.elements.volume.valueAsNumber,
    sd_enabled: audioForm.elements.sd_enabled.checked
  }), true);
});
touchAudioForm.addEventListener('submit', event => {
  event.preventDefault();
  audioAction(async () => {
    await request('audio/touch', 'PUT', {
      enabled: touchAudioForm.elements.enabled.checked, source: touchAudioForm.elements.source.value.trim(),
      volume: touchAudioForm.elements.volume.valueAsNumber
    });
    touchAudioDirty = false;
    return request('audio');
  });
});
audioPlay.addEventListener('submit', event => {
  event.preventDefault();
  sendAudio('play', audioPlay.elements.source.value.trim());
});
document.querySelector('#audio-test').onclick = () => sendAudio('test');
document.querySelector('#audio-stop').onclick = () => sendAudio('stop');
document.querySelector('#audio-refresh').onclick = () => audioAction(() => request('audio'), true);

setInterval(async () => {
  if (active !== 'audio-settings' || document.hidden || audioPolling || audioBusy) return;
  audioPolling = true;
  try {
    const data = await request('audio');
    if (active === 'audio-settings' && !audioBusy) paintAudio(data);
  } catch (error) {
    if (active === 'audio-settings' && !audioBusy) status(error.message, true);
  } finally {
    audioPolling = false;
  }
}, 1500);

async function refresh() {
  const tab = active;
  if (tab === 'overview') {
    const data = await request('overview');
    drawPanel(data.panel);
    if (tab !== active) return;
    const summary = document.querySelector('#summary');
    summary.replaceChildren();
    card(summary, '设备名称', data.display_name || data.hostname);
    card(summary, '系统与架构', data.system + ' · ' + data.machine);
    card(summary, '内核版本', data.kernel);
    card(summary, '前端版本', data.frontend_version === 'pending' ? '待接入' : data.frontend_version);
    card(summary, '后端版本', data.backend_version);
    card(summary, 'Home Assistant', labels[data.ha_status] || data.ha_status);
    card(summary, 'ESPHome Native API', labels[data.native_status] || data.native_status);
  } else if (tab === 'peripherals') {
    const data = await request('peripherals');
    if (tab !== active) return;
    paintPeripherals(data);
  } else if (tab === 'gpio') {
    const data = await request('gpio');
    if (tab === active) paintGPIO(data);
  } else if (tab === 'display-settings') {
    const [data, brightness] = await Promise.all([request('display'), request('display/backlight')]);
    if (tab !== active) return;
    displayDirty = false;
    lightAvailable = data.sensor_available;
    paintDisplayFields(data);
    paintBacklight(brightness);
    updateEffectiveTheme(data.effective_theme);
  } else if (tab === 'audio-settings') {
    const data = await request('audio');
    if (tab === active) paintAudio(data, true);
  } else if (tab === 'sensors') {
    const [light, climate, radar] = await Promise.all([
      request('sensors/light'), request('sensors/climate'), request('sensors/radar')
    ]);
    if (tab !== active) return;
    lightConfig = light.config;
    climateConfig = climate.config;
    radarConfig = radar.config;
    for (const [form, config, type] of [
      [lightForm, lightConfig, 'light'], [climateForm, climateConfig, 'climate'], [radarForm, radarConfig, 'radar']
    ]) {
      for (const [name, value] of Object.entries(config)) {
        const field = form.elements[name];
        if (field?.type === 'checkbox') field.checked = value;
        else if (field) field.value = value;
      }
      updateSensorFields(form, type);
    }
    updateClimateAddress(climateConfig.i2c_address);
    paintLightReadout(light.reading);
    paintClimateReadout(climate.reading);
    paintRadarReadout(radar.reading);
    refreshSensorDiagnostics();
  } else if (tab === 'system') {
    const data = await request('system');
    if (tab !== active) return;
    systemPower.elements.power_policy.value = data.power_policy;
    paintSystemStatus(data);
  } else if (tab === 'api') {
    const [data, entities] = await Promise.all([request('settings'), request('local-entities')]);
    if (tab !== active) return;
    paintLocalEntities(entities);
    settings.elements.ha_url.value = data.ha_url;
    settings.elements.ha_token.value = '';
    settings.elements.ha_token.placeholder = data.has_ha_token ? '已设置，留空沿用' : '输入长期访问令牌';
    settings.elements.native_enabled.checked = data.native_enabled;
    settings.elements.native_key.value = data.native_key;
    settings.elements.rotate_key.checked = false;
    const nativeStatus = document.querySelector('#native-status');
    nativeStatus.textContent = (labels[data.native_status] || data.native_status) + ' · ' + data.native_bind + ':' + data.native_port;
    nativeStatus.dataset.state = data.native_status;
    updateHa(data.ha_status);
  }
}

function renderDevices(id, rows, empty) {
  const list = document.getElementById('device-' + id);
  list.replaceChildren();
  for (const {name, detail} of rows.length ? rows : [{name: empty}]) {
    const row = document.createElement('li');
    row.textContent = name;
    if (detail) {
      const description = document.createElement('span');
      description.textContent = detail;
      row.append(description);
    }
    list.append(row);
  }
}

function paintPeripherals(data) {
  renderDevices('display', data.display, '未检测到已连接的 DRM 显示设备');
  renderDevices('uart', data.uart, data.uart_available ? '暂无串口收发活动' : '系统未提供串口计数');
  renderDevices('audio', data.audio, '未检测到 ALSA 播放设备');
  renderDevices('input', data.input, '未检测到 Linux 输入设备');
  const npu = data.npu;
  renderDevices('npu', npu ? [
    {name: (npu.available ? '可用' : '不可用') + ' · 设备树' + (npu.enabled ? '已启用' : '未启用'), detail: npu.detail},
    {name: npu.driver || '未检测到驱动', detail: [npu.device, npu.runtime].filter(Boolean).join(' · ')}
  ] : [], '未检测到 NPU');
  const busName = bus => 'i2c-' + bus.number + (bus.name ? ' · ' + bus.name : '');
  const scannable = data.i2c.filter(bus => bus.can_scan);
  const scanned = data.i2c.filter(bus => Array.isArray(bus.scanned));
  renderDevices('i2c', scanned.map(bus => ({
    name: busName(bus),
    detail: bus.scanned.length ? bus.scanned.join('、') : '已扫描，未发现响应地址'
  })), scannable.length ? '选择总线，扫描后显示响应地址' : '暂无可扫描总线');

  const registered = data.i2c.filter(bus => bus.registered?.length);
  document.getElementById('i2c-registered').hidden = registered.length === 0;
  renderDevices('i2c-registered', registered.map(bus => ({
    name: busName(bus),
    detail: bus.registered.join('、')
  })), '');

  const select = document.getElementById('i2c-bus');
  const selected = select.value;
  select.replaceChildren(...scannable.map(bus => new Option(busName(bus), bus.number)));
  if ([...select.options].some(option => option.value === selected)) select.value = selected;
  document.getElementById('i2c-scan').hidden = select.options.length === 0;
}

function showBacklightFields() {
  const fields = backlight.elements;
  const auto = fields.mode.value === 'auto';
  document.getElementById('manual-brightness').hidden = auto;
  const ready = backlightConfig?.mode === 'manual' && fields.device.value &&
    fields.device.value === backlightConfig.device;
  fields.manual_level.disabled = !ready;
  document.getElementById('manual-brightness-hint').textContent = ready ?
    '滑动即应用。' : '请先保存手动模式和背光设备。';
  document.getElementById('auto-brightness').hidden = !auto;
  fields.mapping.disabled = fields.max_lux.disabled = !auto;
  document.getElementById('test-wake').hidden = !backlightConfig?.wake_test || !fields.wake_test.checked;
  document.getElementById('manual-level').value = fields.manual_level.value + '%';
}

function paintBacklightReadout(entities, error) {
  const power = entities['panel.backlight']?.state;
  const level = entities['panel.screen_brightness']?.state;
  document.getElementById('backlight-status').textContent = power === undefined ? '背光设备未就绪' :
    (power === 'on' ? '已亮屏' : '已息屏') + (level === undefined ? '' : ' · ' + level + '%');
  if (error !== undefined) {
    const message = document.getElementById('brightness-error');
    message.textContent = error || '';
    message.hidden = !error;
  }
}

function paintBacklight(data) {
  const {settings, devices, entities, mapping_error} = data;
  backlightConfig = settings;
  backlightDirty = false;
  const fields = backlight.elements;
  fields.device.replaceChildren(new Option('未配置', ''), ...devices.map(device => new Option(device.split('/').pop(), device)));
  if (settings.device && !devices.includes(settings.device)) {
    fields.device.add(new Option(settings.device + '（不可用）', settings.device));
  }
  for (const [key, value] of Object.entries(settings)) {
    const field = fields[key];
    if (!field || key === 'manual_level') continue;
    if (field.type === 'checkbox') field.checked = value;
    else field.value = value;
  }
  if (!sendingBrightness) {
    const live = entities['panel.screen_brightness']?.state;
    const on = entities['panel.backlight']?.state === 'on';
    fields.manual_level.value = on && live != null ? live :
      settings.manual_level >= 0 ? settings.manual_level : (live ?? 100);
  }
  showBacklightFields();
  paintBacklightReadout(entities, mapping_error);
}

function paintDisplayFields(data) {
  for (const key of displayKeys) {
    const field = display.elements[key];
    if (data[key] != null && field.value !== String(data[key])) field.value = data[key];
  }
  updateDisplayVisibility();
}

function updateDisplayVisibility() {
  document.querySelector('#auto-theme-settings').hidden = display.elements.theme.value !== 'auto';
  document.querySelector('#theme-sensor-status').hidden = lightAvailable || display.elements.auto_theme_source.value !== 'sensor';
}

function updateSensorFields(form, type) {
  const source = form.elements.source.value;
  const groups = [['test-options', source === 'test'],
    ['ha-options', source === 'ha'],
    [type === 'radar' ? 'uart-options' : 'i2c-options', source === 'sensor']];
  if (type !== 'radar') {
    groups.push(['sampling-options', source !== 'disabled']);
  }
  for (const [suffix, show] of groups) {
    const group = document.getElementById(type + '-' + suffix);
    if (!group) continue;
    group.hidden = !show;
    group.querySelectorAll('input, select, textarea').forEach(field => { field.disabled = !show; });
  }
  if (type !== 'radar') {
    const interval = document.getElementById(type + '-update-interval-field');
    if (interval) {
      const show = source !== 'disabled' && source !== 'ha';
      interval.hidden = !show;
      interval.querySelectorAll('input').forEach(field => { field.disabled = !show; });
    }
  }
}

function updateClimateAddress(address = climateForm.elements.i2c_address.value) {
  const {model, i2c_address: field} = climateForm.elements;
  const options = model.value === 'sht2x' ? ['0x40'] : ['0x44', '0x45'];
  field.replaceChildren(...options.map(value => new Option(value, value)));
  if (options.includes(address)) field.value = address;
}

let diagnosticsBusy = false;
async function refreshSensorDiagnostics() {
  if (active !== 'sensors' || document.hidden || diagnosticsBusy) return;
  diagnosticsBusy = true;
  const state = document.getElementById('diag-state');
  try {
    const data = await request('sensors/diagnostics');
    const stamp = ms => ms ? new Date(ms).toLocaleString('zh-CN', {hour12:false}) : '—';
    const rows = Object.entries({light:'光照',temperature:'温度',humidity:'湿度',radar:'雷达'}).map(([key, name]) => {
      const d = data[key], row = document.createElement('tr');
      const lastError = d.last_error ? stamp(d.last_failure_ms) + '\n' + d.last_error : '—';
      const interval = d.samples > 1 ? d.last_interval_ms + ' ms' : '—';
      for (const value of [name,d.samples,key === 'radar' ? '—' : d.filtered_out,d.failures,
        d.consecutive_failures,interval,stamp(d.last_success_ms),lastError]) {
        row.insertCell().textContent = value;
      }
      if (d.consecutive_failures) row.cells[4].className = 'fault';
      return row;
    });
    document.getElementById('diag-rows').replaceChildren(...rows);
    state.textContent = '更新于 ' + new Date().toLocaleTimeString('zh-CN', {hour12:false});
  } catch (error) {
    state.textContent = '诊断更新失败 · ' + error.message;
  } finally {
    diagnosticsBusy = false;
  }
}
setInterval(refreshSensorDiagnostics, 3000);

const sensorStatuses = {stale:'数据超时', disabled: '已禁用', waiting: '等待读数', ready: '有读数', error: '读取失败'};
function readingStatus(reading) {
  return reading.error || sensorStatuses[reading.status] || reading.status;
}
function paintRadarReadout(reading) {
  if (!reading) return;
  radarReading = reading;
  const ha = radarConfig?.source === 'ha';
  for (const row of document.querySelectorAll('[data-radar-uart-only]')) row.hidden = ha;
  document.querySelector('#radar-status').textContent = ha
    ? (reading.status === 'ready' ? '可用' : '不可用')
    : readingStatus(reading);
  const occupancy = reading.targets?.occupancy;
  document.querySelector('#radar-occupancy').textContent =
    occupancy == null ? '—' : occupancy ? '检测到' : '未检测到';
  if (ha) return;
  for (const key of ['moving_target', 'still_target']) {
    const value = reading.targets?.[key];
    document.getElementById('radar-' + key.replaceAll('_', '-')).textContent =
      value == null ? '—' : value ? '检测到' : '未检测到';
  }
  document.querySelector('#radar-bluetooth-state').textContent = reading.bluetooth_error ||
    (reading.bluetooth == null ? '—' : reading.bluetooth ? '已开启' : '已关闭');
  for (const button of radarBluetoothControls) {
    const requestedOn = button.dataset.radarBluetooth === 'switch.turn_on';
    button.disabled = radarBluetoothPending || radarConfig?.source !== 'sensor' || !radarConfig ||
      (reading.bluetooth_error == null && reading.bluetooth === requestedOn);
  }
}

function formatReading(value, unit) {
  return value == null ? '—' : new Intl.NumberFormat(undefined, {maximumFractionDigits: 1}).format(value) + unit;
}

function paintLightReadout(reading) {
  if (!reading) return;
  document.getElementById('light-status').textContent = readingStatus(reading);
  document.getElementById('light-raw').textContent = formatReading(reading.raw, ' lx');
  document.getElementById('light-filtered').textContent = formatReading(reading.filtered, ' lx');
}

function paintClimateReadout(reading) {
  if (!reading) return;
  for (const [name, unit] of [['temperature', ' °C'], ['humidity', '%']]) {
    document.getElementById('climate-' + name + '-raw').textContent = formatReading(reading[name].raw, unit);
    document.getElementById('climate-' + name).textContent = formatReading(reading[name].filtered, unit);
    document.getElementById('climate-' + name + '-status').textContent = readingStatus(reading[name]);
  }
}

function updateEffectiveTheme(theme) {
  const value = theme === 'dark' ? '深色' : '浅色';
  const label = document.querySelector('#effective-theme');
  const text = '当前生效主题 · ' + value;
  if (label.textContent !== text) label.textContent = text;
}

function paintDeviceInfo(info) {
  savedDeviceInfo = info;
  const brand = info.device_name || 'ROCK 3C LVGL HMI';
  document.querySelector('#device-brand').textContent = brand;
  document.title = '设备管理 · ' + brand;
  document.querySelector('#native-friendly-name').textContent = info.native_friendly_name;
  document.querySelector('#native-name').textContent = info.native_name;
  document.querySelector('#device-hostname').textContent = info.hostname;
  document.querySelector('#device-mac').textContent = info.mac;
  for (const name of ['device_name', 'device_id']) {
    deviceInfo.elements[name].value = info[name] || '';
    deviceInfo.elements[name].setCustomValidity('');
  }
  deviceFields.disabled = false;
}

async function loadDeviceInfo() {
  if (deviceSaving) return;
  const version = ++deviceInfoVersion;
  deviceFields.disabled = true;
  try {
    const info = await request('device-info');
    if (version === deviceInfoVersion) paintDeviceInfo(info);
  } catch (error) {
    if (version === deviceInfoVersion && (active === 'system' || active === 'api')) status(error.message, true);
  }
}

deviceInfo.addEventListener('input', event => event.target.setCustomValidity(''));
deviceInfo.addEventListener('submit', async event => {
  event.preventDefault();
  if (deviceFields.disabled || !savedDeviceInfo) return;
  const fields = deviceInfo.elements;
  const device_name = fields.device_name.value.trim();
  const device_id = fields.device_id.value.trim();
  if ([...device_name].length > 30 || /\p{Cc}/u.test(device_name)) {
    fields.device_name.setCustomValidity('设备名称最多 30 个字符，不能包含控制字符');
  }
  if (device_id && !/^[a-z0-9](?:[a-z0-9-]{0,29}[a-z0-9])?$/.test(device_id)) {
    fields.device_id.setCustomValidity('限 31 位小写字母、数字或连字符，首尾不可用连字符');
  }
  if (!deviceInfo.reportValidity()) return;
  const nextName = device_id || 'rock3c-lvgl-hmi';
  if (nextName !== savedDeviceInfo.native_name &&
      !window.confirm('将 ESPHome 节点名从「' + savedDeviceInfo.native_name + '」改为「' + nextName +
        '」？客户端将断开连接，Home Assistant 可能需要重新配置。')) return;
  deviceSaving = true;
  deviceFields.disabled = true;
  try {
    paintDeviceInfo(await request('device-info', 'PUT', {device_name, device_id}));
    status('设备信息已保存并应用');
    if (typeof BroadcastChannel === 'function') {
      const channel = new BroadcastChannel('hmi.device-info');
      channel.postMessage('changed');
      channel.close();
    }
    if (active === 'overview') await refresh();
  } catch (error) {
    status(error.message, true);
  } finally {
    deviceSaving = false;
    deviceFields.disabled = false;
  }
});

function paintSystemStatus(state = systemStatus) {
  systemStatus = state;
  document.querySelector('#system-console-status').textContent = !state.available ? '系统操作不可用' :
    state.temporary_console ? '控制台 · 重启后恢复 HMI' : 'HMI 上屏';
  document.querySelector('#system-performance-status').textContent = state.performance_error ||
    (state.boost_active ? '高性能已启用' : '原厂频率策略');
  for (const button of systemButtons) {
    button.disabled = systemActionPending || !state.available ||
      (state.temporary_console && button.dataset.systemButton === 'panel.temporary_console');
  }
}

function updateHa(value) {
  const status = document.querySelector('#ha-status');
  status.textContent = labels[value] || value;
  status.dataset.state = value;
}

function selectTab() {
  const hash = location.hash.slice(1);
  active = hash === 'local-entities' ? 'api' : sections.has(hash) ? hash : 'overview';
  if (entityDetail.open) entityDetail.close();
  syncAdminStream();
  for (const tab of sections) {
    document.getElementById(tab).hidden = tab !== active;
    const link = document.querySelector('#tabs a[href="#' + tab + '"]');
    if (tab === active) {
      link.setAttribute('aria-current', 'page');
      document.getElementById('current-page').textContent = link.textContent.trim();
    } else link.removeAttribute('aria-current');
  }
  status();
  if (active === 'system' || active === 'api') loadDeviceInfo();
  refresh().catch(error => status(error.message, true));
}

function bindForm(form, path, values) {
  form.addEventListener('submit', async event => {
    event.preventDefault();
    const button = form.querySelector('button');
    button.disabled = true;
    try {
      await request(path, 'PUT', values(form.elements));
      await refresh();
      status('已保存并应用');
    } catch (error) {
      status(error.message, true);
    } finally {
      button.disabled = false;
    }
  });
}
bindForm(systemPower, 'system', fields => ({power_policy: fields.power_policy.value}));
adminPassword.addEventListener('submit', async event => {
  event.preventDefault();
  const button = adminPassword.querySelector('button');
  button.disabled = true;
  try {
    await request('system/password', 'POST', Object.fromEntries(new FormData(adminPassword)));
    adminPassword.reset();
    location.replace('/login');
  } catch (error) {
    status(error.message, true);
  } finally {
    button.disabled = false;
  }
});
for (const button of systemButtons) {
  button.addEventListener('click', async () => {
    const binding = button.dataset.systemButton;
    const reboot = binding === 'panel.system_reboot';
    if (!window.confirm(reboot ? '重启整台设备？' : '切换到 tty1？下次整机重启后会恢复 HMI。')) return;
    systemActionPending = true;
    paintSystemStatus();
    try {
      await request('command', 'POST', {binding, action:'button.press'});
      if (reboot) {
        status('已请求系统重启');
        return;
      }
      paintSystemStatus(await request('system'));
      status('已切换到临时控制台');
    } catch (error) {
      status(error.message, true);
    }
    systemActionPending = false;
    paintSystemStatus();
  });
}
display.addEventListener('input', () => {
  displayDirty = true;
  updateDisplayVisibility();
});
bindForm(display, 'display', fields => ({
  theme: fields.theme.value, theme_delay_ms: fields.theme_delay_ms.valueAsNumber,
  auto_theme_source: fields.auto_theme_source.value,
  dark_start: fields.dark_start.value, dark_end: fields.dark_end.value,
  dark_threshold: fields.dark_threshold.valueAsNumber
}));
lightForm.elements.source.addEventListener('change', () => updateSensorFields(lightForm, 'light'));
climateForm.elements.source.addEventListener('change', () => updateSensorFields(climateForm, 'climate'));
climateForm.elements.model.addEventListener('change', () => updateClimateAddress());
bindForm(lightForm, 'sensors/light', fields => {
  const source = fields.source.value;
  const next = {...lightConfig, source};
  if (source === 'test') next.test_value = fields.test_value.valueAsNumber;
  if (source === 'sensor') {
    next.model = fields.model.value;
    next.i2c_bus = fields.i2c_bus.valueAsNumber;
    next.i2c_address = fields.i2c_address.value;
  }
  if (source === 'ha') next.entity_id = fields.entity_id.value.trim();
  if (source !== 'disabled') next.filter_js = fields.filter_js.value;
  if (source !== 'disabled' && source !== 'ha') next.update_interval_ms = fields.update_interval_ms.valueAsNumber;
  return next;
});
bindForm(climateForm, 'sensors/climate', fields => {
  const source = fields.source.value;
  const next = {...climateConfig, source};
  if (source === 'test') {
    next.test_temperature = fields.test_temperature.valueAsNumber;
    next.test_humidity = fields.test_humidity.valueAsNumber;
  }
  if (source === 'sensor') {
    next.model = fields.model.value;
    next.i2c_bus = fields.i2c_bus.valueAsNumber;
    next.i2c_address = fields.i2c_address.value;
  }
  if (source === 'ha') {
    next.temperature_entity_id = fields.temperature_entity_id.value.trim();
    next.humidity_entity_id = fields.humidity_entity_id.value.trim();
  }
  if (source !== 'disabled') {
    next.temperature_filter_js = fields.temperature_filter_js.value;
    next.humidity_filter_js = fields.humidity_filter_js.value;
  }
  if (source !== 'disabled' && source !== 'ha') next.update_interval_ms = fields.update_interval_ms.valueAsNumber;
  return next;
});
radarForm.elements.source.addEventListener('change', () => updateSensorFields(radarForm, 'radar'));
bindForm(radarForm, 'sensors/radar', fields => {
  const source = fields.source.value;
  const next = {...radarConfig, source};
  if (source === 'test') {
    next.test_moving = fields.test_moving.checked;
    next.test_still = fields.test_still.checked;
    next.test_bluetooth = fields.test_bluetooth.checked;
  } else if (source === 'sensor') {
    next.model = fields.model.value;
    next.uart_bus = fields.uart_bus.valueAsNumber;
    next.baud_rate = fields.baud_rate.valueAsNumber;
    next.data_bits = fields.data_bits.valueAsNumber;
    next.parity = fields.parity.value;
    next.stop_bits = Number(fields.stop_bits.value);
    next.flow_control = fields.flow_control.value === 'true';
  } else if (source === 'ha') {
    next.entity_id = fields.entity_id.value.trim();
  }
  return next;
});
for (const button of radarBluetoothControls) button.addEventListener('click', async () => {
  if (button.disabled || radarBluetoothPending) return;
  radarBluetoothPending = true;
  paintRadarReadout(radarReading);
  try {
    await request('command', 'POST', {
      binding: 'panel.radar_bluetooth',
      action: button.dataset.radarBluetooth,
    });
    const radar = await request('sensors/radar');
    radarConfig = radar.config;
    radarForm.elements.test_bluetooth.checked = radarConfig.test_bluetooth;
    paintRadarReadout(radar.reading);
  } catch (error) {
    status(error.message, true);
  } finally {
    radarBluetoothPending = false;
    paintRadarReadout(radarReading);
  }
});
async function applySliderBrightness() {
  if (sendingBrightness) return;
  sendingBrightness = true;
  try {
    while (pendingBrightness) {
      const update = pendingBrightness;
      pendingBrightness = undefined;
      const result = await request('display/brightness', 'POST', update);
      if (backlightConfig?.device === update.device) backlightConfig.manual_level = result.level;
    }
  } catch (error) {
    pendingBrightness = undefined;
    status(error.message, true);
  } finally {
    sendingBrightness = false;
  }
}

backlight.addEventListener('input', event => {
  if (event.target.name === 'manual_level') {
    const field = event.target;
    if (!field.disabled) {
      pendingBrightness = {device: backlightConfig.device, level: field.valueAsNumber};
      void applySliderBrightness();
    }
  } else {
    backlightDirty = true;
  }
  showBacklightFields();
});
bindForm(backlight, 'display/backlight', fields => ({
  device: fields.device.value, mode: fields.mode.value,
  max_lux: fields.max_lux.valueAsNumber, mapping: fields.mapping.value,
  idle_seconds: fields.idle_seconds.valueAsNumber,
  wake_touch: fields.wake_touch.checked, wake_radar: fields.wake_radar.checked,
  wake_test: fields.wake_test.checked
}));
document.getElementById('test-wake').addEventListener('click', async () => {
  try {
    await request('display/test-wake', 'POST', {});
    status('已触发测试亮屏');
  } catch (error) {
    status(error.message, true);
  }
});
document.getElementById('i2c-scan').addEventListener('submit', async event => {
  event.preventDefault();
  const bus = document.getElementById('i2c-bus');
  if (bus.value === '') return;
  const button = event.currentTarget.querySelector('button');
  button.disabled = true;
  try {
    await request('peripherals/i2c/scan', 'POST', {bus: Number(bus.value)});
    if (active === 'peripherals') await refresh();
    status('I²C 扫描完成');
  } catch (error) {
    status(error.message, true);
  } finally {
    button.disabled = false;
  }
});
bindForm(settings, 'settings', fields => ({
  ha_url: fields.ha_url.value, ha_token: fields.ha_token.value,
  native_enabled: fields.native_enabled.checked, rotate_key: fields.rotate_key.checked
}));
document.querySelector('#rescan').onclick = () => refresh().catch(error => status(error.message, true));
document.querySelector('#logout').onclick = async () => {
  try {
    await request('logout', 'POST', {});
    location.replace('/login');
  } catch (error) {
    status(error.message, true);
  }
};
const panelLabels={ready:'运行中',loading:'加载中',stopped:'已停止',stopping:'停止中',failed:'加载失败',expired:'加载超时',console:'临时控制台',pending:'未启用'};
let panelBusy=false;
function panelDuration(seconds) {
  if (!Number.isInteger(seconds) || seconds < 0) return '—';
  const days = Math.floor(seconds / 86400);
  const time = [Math.floor(seconds / 3600) % 24, Math.floor(seconds / 60) % 60, seconds % 60]
    .map(n => String(n).padStart(2, '0')).join(':');
  return (days ? days + ' 天 ' : '') + time;
}
function drawPanel(p){
  const badge=document.querySelector('#panel-state');
  badge.textContent=panelLabels[p.state]||p.state;
  badge.dataset.state=p.state==='ready'?'running':p.state==='expired'?'failed':p.state;
  document.querySelector('#panel-rev').textContent=p.state==='ready'?'r'+p.revision:'—';
  document.querySelector('#panel-version').textContent=p.lvgl_version||'—';
  document.querySelector('#panel-renderer').textContent=p.renderer||'—';
  document.querySelector('#panel-runtime').textContent=panelDuration(p.runtime_seconds);
  for(const b of document.querySelectorAll('[data-service]')){
    b.disabled=panelBusy||['console','pending','stopping'].includes(p.state)||(b.dataset.service==='start')!==(p.state==='stopped');
  }
}
async function refreshPanel(action){
  if(panelBusy)return;
  const error=document.querySelector('#panel-error');
  panelBusy=true;
  if(action) for(const b of document.querySelectorAll('[data-service]')) b.disabled=true;
  try{
    const p=await request('panel',action?'POST':'GET',action?{action}:undefined);
    panelBusy=false;drawPanel(p);error.hidden=true;
  }catch(e){error.hidden=false;error.textContent=e.message;}
  finally{panelBusy=false}
}
for(const b of document.querySelectorAll('[data-service]')) b.onclick=()=>{
  if(b.dataset.service!=='stop'||confirm('停止显示面板？后台与编辑器仍可使用，启动面板后应用已保存的布局。'))refreshPanel(b.dataset.service)
};
setInterval(()=>{if(!document.hidden&&active==='overview')refreshPanel()},2000);
let stream, streamMode;
function syncAdminStream() {
  const mode = active === 'api' ? 'connection' : 'panel';
  if (mode === streamMode) return;
  stream?.close();
  streamMode = mode;
  const source = new EventSource('/api/live?mode=' + mode);
  stream = source;
  source.onmessage = event => {
    if (source === stream) onAdminMessage(event);
  };
}

function onAdminMessage({data}) {
  const update = JSON.parse(data);
  updateHa(update.home_assistant);
  if (active === 'system' && update.system_management) paintSystemStatus(update.system_management);
  if (active === 'gpio') {
    gpioLevels = update.entities ?? {};
    gpioForm.querySelectorAll('.gpio-entry').forEach(paintGPIORow);
  }
  if (active === 'sensors') {
    paintLightReadout(update.light_sensor);
    paintClimateReadout(update.climate_sensor);
    paintRadarReadout(update.radar_sensor);
  }
  if (active === 'display-settings') {
    lightAvailable = update.light_sensor?.filtered != null;
    updateDisplayVisibility();
    updateEffectiveTheme(update.theme);
    paintBacklightReadout(update.entities, update.backlight_mapping_error);
    if (!backlightDirty && backlightConfig) {
      const fields = backlight.elements;
      for (const [key, id] of Object.entries({mode: 'brightness_mode', idle_seconds: 'screen_idle_timeout',
        wake_touch: 'wake_on_touch', wake_radar: 'wake_on_radar', wake_test: 'wake_test_override'})) {
        const value = update.entities['panel.' + id]?.state;
        if (value === undefined) continue;
        if (fields[key].type === 'checkbox') fields[key].checked = backlightConfig[key] = value === 'on';
        else fields[key].value = backlightConfig[key] = value;
      }
      const liveLevel = update.entities['panel.screen_brightness']?.state;
      if (!sendingBrightness && fields.mode.value === 'manual' &&
          update.entities['panel.backlight']?.state === 'on' && liveLevel != null) {
        fields.manual_level.value = liveLevel;
      }
      showBacklightFields();
    }
    if (!displayDirty) {
      paintDisplayFields(Object.fromEntries(displayKeys.map(key => [key,update.entities['panel.'+key]?.state])));
    }
  }
}
window.addEventListener('hashchange', selectTab);
selectTab();
