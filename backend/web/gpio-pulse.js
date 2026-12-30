'use strict';

const GPIOPulse = (() => {
  const dialog = document.querySelector('#pulse-dialog');
  const text = dialog.querySelector('#pulse-yaml');
  const preview = dialog.querySelector('#pulse-preview');
  const duration = dialog.querySelector('#pulse-duration');
  const wave = dialog.querySelector('polyline');
  const error = dialog.querySelector('#pulse-error');
  const ok = dialog.querySelector('#pulse-ok');
  const ui = dialog.querySelector('#pulse-ui');
  const source = dialog.querySelector('#pulse-source');
  const symbols = ui.querySelector('#pulse-symbols');
  const commands = ui.querySelector('#pulse-commands');
  const feedback = ui.querySelector('#pulse-feedback');
  const feedbackFields = ui.querySelector('#pulse-feedback-fields');
  const uiMode = dialog.querySelector('#pulse-ui-mode');
  const yamlMode = dialog.querySelector('#pulse-yaml-mode');
  const automatic = new Map([['turn_on','开启'],['turn_off','关闭'],['toggle','翻转']]);
  let owner, edited, nextKey;
  const example = `idle: low
startup_guard_ms: 500
idle_before_ms: 110
idle_after_ms: 60
symbols:
  S: {level: high, duration_ms: 15, min_ms: 9, max_ms: 24}
  L: {level: high, duration_ms: 50, min_ms: 40, max_ms: 65}
  G: {level: low, duration_ms: 15, min_ms: 9, max_ms: 24}
commands:
  turn_on: [S, G, L]
  turn_off: [L, G, S]
  toggle: [L, G, L]
`;

  function choices(select, config) {
    const previous = select.value;
    const names = Object.keys(config?.commands || {});
    select.replaceChildren(...names.map(k => new Option(k, k)));
    if (names.includes(previous)) select.value = previous;
  }

  const field = (parent, name) => parent.querySelector('[name="' + name + '"]');
  const element = (tag, cls) => {
    const node = document.createElement(tag);
    if (cls) node.className = cls;
    return node;
  };

  function button(label, title, handler, cls) {
    const node = element('button', cls);
    node.type = 'button';
    node.textContent = label;
    node.title = title;
    node.setAttribute('aria-label', title);
    node.onclick = handler;
    return node;
  }

  function control(name, title, value, type = 'text') {
    const el = element(type === 'select' ? 'select' : 'input');
    el.name = name;
    el.setAttribute('aria-label', title);
    if (type !== 'select') el.type = type;
    if (type === 'number') {
      el.min = name === 'duration_ms' ? 1 : 0;
      el.max = 9999;
      if (name !== 'duration_ms') el.placeholder = '可选';
    }
    el.value = value ?? '';
    return el;
  }

  function uniqueName(list, prefix) {
    const names = new Set([...list.children].map(row => field(row, 'name').value));
    let i = 1;
    while (names.has(prefix + i)) i++;
    return prefix + i;
  }

  // A step keeps a row key while editing. Temporary empty/duplicate names
  // must not redirect a reference to a different physical waveform.
  function stepOptions(select, key) {
    select.replaceChildren(...[...symbols.children].map(row =>
      new Option(field(row, 'name').value || '未命名', row.dataset.key)));
    if (key != null) select.value = key;
  }

  function addSymbol(name, spec) {
    const row = element('div', 'pulse-symbol');
    row.dataset.key = String(nextKey++);
    function labeled(input) {
      const label = element('label'), caption = element('span');
      caption.textContent = input.getAttribute('aria-label');
      label.append(caption, input);
      row.append(label);
    }
    const input = control('name', '片段名', name);
    labeled(input);
    const level = control('level', '电平', '', 'select');
    level.append(new Option('高电平', 'high'), new Option('低电平', 'low'));
    level.value = spec.level;
    labeled(level);
    for (const [key, title] of [['duration_ms','时长'], ['min_ms','最短'], ['max_ms','最长']])
      labeled(control(key, title, spec[key], 'number'));
    row.append(button('删除', '删除片段', () => {
      const used = [...commands.querySelectorAll('[name=step]')].find(s => s.value === row.dataset.key);
      if (used) {
        const cmd = field(used.closest('.pulse-command'), 'name').value;
        error.textContent = '命令「' + cmd + '」仍引用此片段，请先移除或替换。';
        used.focus();
        return;
      }
      row.remove();
      refreshSteps();
      formChanged();
    }, 'pulse-delete'));
    symbols.append(row);
    return input;
  }

  function refreshSteps() {
    for (const select of commands.querySelectorAll('[name=step]')) stepOptions(select, select.value);
    for (const add of commands.querySelectorAll('.pulse-add-step')) add.disabled = !symbols.childElementCount;
  }

  function addStep(steps, key) {
    const pair = element('span', 'pulse-step');
    const select = control('step', '执行片段', '', 'select');
    stepOptions(select, key);
    pair.append(select, button('×', '移除此步骤', () => {
      pair.remove();
      formChanged();
    }));
    steps.insertBefore(pair, steps.lastElementChild);
    return select;
  }

  function addCommand(name, sequence, expected) {
    const row = element('div', 'pulse-command');
    const input = control('name', '命令名', name);
    input.placeholder = '命令名';
    const steps = element('div', 'pulse-steps');
    const add = button('＋', '追加片段', () => {
      addStep(steps).focus();
      formChanged();
    }, 'pulse-add-step');
    add.disabled = !symbols.childElementCount;
    steps.append(add);
    for (const key of sequence) addStep(steps, key);
    const expect = control('expect', '预期反馈', '', 'select');
    expect.className = 'pulse-expect';
    expect.append(new Option('仅确认稳定', ''), new Option('预期开启', 'true'), new Option('预期关闭', 'false'));
    expect.value = expected == null ? '' : String(expected);
    row.append(input, steps, expect, button('删除', '删除命令', () => {
      row.remove();
      formChanged();
    }, 'pulse-delete'));
    commands.append(row);
    updateExpectation(row);
    return input;
  }

  function updateExpectation(row) {
    const mode = automatic.get(field(row, 'name').value);
    const select = field(row, 'expect');
    select.hidden = !feedback.checked;
    select.disabled = !!mode;
    if (mode) select.value = '';
    select.options[0].textContent = mode ? '自动 · ' + mode : '仅确认稳定';
  }

  const baseTimes = ['startup_guard_ms','idle_before_ms','idle_after_ms'];
  const feedbackTimes = ['samples','interval_ms','timeout_ms','retries'];
  function loadForm(config) {
    nextKey = 1;
    const f = config.feedback;
    for (const key of ['idle', ...baseTimes]) field(ui, key).value = config[key] ?? '';
    field(ui,'idle_before_mode').value = config.idle_before_mode ?? 'fixed';
    field(ui,'precheck').value = f?.precheck ?? 'always';
    feedback.checked = !!f;
    feedbackFields.hidden = !f;
    for (const key of feedbackTimes) {
      const value = f?.[key];
      field(ui, key).value = key !== 'retries' && value === 0 ? '' : value ?? '';
    }
    const entity = field(ui, 'entity');
    entity.replaceChildren(new Option('选择 GPIO 输入', ''));
    for (const row of gpioLists.inputs.children) {
      const id = gpioID(row);
      if (id) entity.add(new Option(id + ' · ' + field(row,'name').value, id));
    }
    if (f && ![...entity.options].some(o => o.value === f.entity))
      entity.add(new Option(f.entity + ' · 未配置', f.entity));
    entity.value = f?.entity || '';
    symbols.replaceChildren();
    commands.replaceChildren();
    const keys = new Map();
    for (const [name, spec] of Object.entries(config.symbols)) {
      addSymbol(name, spec);
      keys.set(name, symbols.lastElementChild.dataset.key);
    }
    for (const [name, seq] of Object.entries(config.commands))
      addCommand(name, seq.map(k => keys.get(k)), f?.expect?.[name]);
    edited = false;
  }

  function numbers(parent, names) {
    const values = {};
    for (const name of names) {
      const input = field(parent, name);
      if (!input.validity.valid) throw Error('请检查数值范围和整数格式 · ' + name);
      if (input.value !== '') values[name] = input.valueAsNumber;
    }
    return values;
  }

  function readForm() {
    const config = {idle: field(ui,'idle').value, ...numbers(ui, baseTimes)};
    config.idle_before_mode = field(ui,'idle_before_mode').value;
    const keys = new Map(), specs = new Map(), seqs = new Map(), expected = new Map();
    for (const row of symbols.children) {
      const name = field(row, 'name').value;
      if (specs.has(name)) throw Error('片段名称重复 · ' + name);
      keys.set(row.dataset.key, name);
      specs.set(name, {level: field(row, 'level').value, ...numbers(row, ['duration_ms','min_ms','max_ms'])});
    }
    for (const row of commands.children) {
      const name = field(row, 'name').value;
      if (seqs.has(name)) throw Error('命令名称重复 · ' + name);
      seqs.set(name, [...row.querySelectorAll('[name=step]')].map(s => keys.get(s.value)));
      const value = field(row, 'expect').value;
      if (value && !automatic.has(name)) expected.set(name, value === 'true');
    }
    config.symbols = Object.fromEntries(specs);
    config.commands = Object.fromEntries(seqs);
    if (feedback.checked) {
      config.feedback = {entity: field(ui,'entity').value, ...numbers(ui, feedbackTimes)};
      config.feedback.precheck = field(ui,'precheck').value;
      if (expected.size) config.feedback.expect = Object.fromEntries(expected);
    }
    return config;
  }

  function schema(obj, label, keys) {
    if (!obj || typeof obj !== 'object' || Array.isArray(obj)) throw Error(label + ' 应为键值表。');
    if (keys) {
      const extra = Object.keys(obj).find(k => !keys.includes(k));
      if (extra !== undefined) throw Error(label + ' 不支持字段 ' + extra);
    }
  }

  function validate(config) {
    schema(config, '脉冲配置', ['idle','idle_before_mode', ...baseTimes, 'symbols','commands','feedback']);
    if (config.idle_before_mode !== undefined && !['fixed','remaining'].includes(config.idle_before_mode))
      throw Error('idle_before_mode 必须为 fixed 或 remaining。');
    schema(config.symbols, 'symbols');
    schema(config.commands, 'commands');
    const nameOK = v => v && v.trim() === v && !/\p{Cc}/u.test(v);
    const {idle, idle_before_ms: before = 0, idle_after_ms: after = 0, symbols, commands} = config || {};
    const level = v => v === 'low' || v === 'high';
    const ms = v => Number.isSafeInteger(v) && v >= 0 && v < 10000;
    if (!level(idle) || !ms(before) || !ms(after) || !ms(config.startup_guard_ms ?? 0))
      throw Error('请填写 idle 和非负整数的空闲时间。');
    if (!Object.keys(commands).length)
      throw Error('commands 至少需要一个命名序列。');
    for (const [key, s] of Object.entries(symbols || {})) {
      schema(s, '片段 ' + key, ['level','duration_ms','min_ms','max_ms']);
      if (!nameOK(key) || !level(s.level) || !ms(s.duration_ms) || !s.duration_ms ||
          !ms(s.min_ms ?? 0) || s.min_ms > s.duration_ms ||
          !ms(s.max_ms ?? 0) || (s.max_ms && s.max_ms < s.duration_ms))
        throw Error('请检查片段 ' + key + ' 的电平、时长和容差。');
    }
    for (const [name, seq] of Object.entries(commands)) {
      if (!nameOK(name) || !Array.isArray(seq) || !seq.length)
        throw Error('命令需包含名称和非空片段列表。');
      for (const key of seq) {
        if (typeof key !== 'string' || !Object.hasOwn(symbols || {}, key))
          throw Error('命令 ' + name + ' 引用了未知片段 ' + key);
      }
    }
    const f = config.feedback;
    if (f !== undefined) {
      schema(f, 'feedback', ['entity','precheck',...feedbackTimes,'expect']);
      if (f.precheck !== undefined && !['always','auto'].includes(f.precheck))
        throw Error('feedback.precheck 必须为 always 或 auto。');
      if (f.expect !== undefined) schema(f.expect,'feedback.expect');
      if (typeof f.entity !== 'string' || !/^panel\.input_gpio\d+$/.test(f.entity) || !ms(f.retries ?? 0) || f.retries > 10)
        throw Error('请配置反馈输入实体和 0～10 次额外重试。');
      if (!feedbackTimes.every(k => f[k] === undefined || ms(f[k])) ||
          ((f.samples || 5) - 1) * (f.interval_ms || 5) >= (f.timeout_ms || 300))
        throw Error('反馈采样窗口必须小于确认超时。');
    }
    for (const [key, expected] of Object.entries(f?.expect || {})) {
      if (!Object.hasOwn(commands, key) || automatic.has(key) || typeof expected !== 'boolean')
        throw Error('feedback.expect 仅接受已有自定义命令及布尔值，检查 ' + key);
    }
    for (const [name, seq] of Object.entries(commands)) {
      const times = automatic.has(name) || Object.hasOwn(f?.expect || {},name) ? 1 + (f?.retries || 0) : 1;
      const frame = seq.reduce((sum,k) => sum + symbols[k].duration_ms, before + after);
      if ((config.startup_guard_ms || 0) + times * (frame + (f ? 2 * (f.timeout_ms || 300) : 0)) >= 10000)
        throw Error('命令 ' + name + ' 含反馈和重试的总时间预算须小于 10000 ms。');
    }
  }

  function render() {
    try {
      const config = ui.hidden ? CodeEditor.yaml.load(CodeEditor.textOf(text)) : readForm();
      validate(config);
      const {idle, idle_before_ms: before = 0, idle_after_ms: after = 0, symbols, commands} = config;
      choices(preview, config);
      const steps = commands[preview.value].map(k => symbols[k]);
      const total = steps.reduce((sum, s) => sum + s.duration_ms, before + after);
      let t = 0;
      const points = [];
      function segment(value, length) {
        const y = value === 'high' ? 10 : 44;
        const x = () => 22 + 575 * t / total;
        points.push([x(), y]);
        t += length;
        points.push([x(), y]);
      }
      segment(idle, before);
      for (const step of steps) segment(step.level, step.duration_ms);
      segment(idle, after);
      wave.setAttribute('points', points.join(' '));
      const span = config.idle_before_mode === 'remaining' && before ? (total - before) + '～' + total : total;
      duration.textContent = '单次 ' + span + ' ms · 图示含完整空闲，不含启动和反馈等待';
      error.textContent = '';
      ok.disabled = false;
      return config;
    } catch (e) {
      error.textContent = e.message;
      wave.removeAttribute('points');
      duration.textContent = '';
      ok.disabled = true;
    }
  }

  function showMode(asYaml) {
    ui.hidden = asYaml;
    source.hidden = !asYaml;
    uiMode.setAttribute('aria-pressed', String(!asYaml));
    yamlMode.setAttribute('aria-pressed', String(asYaml));
    dialog.querySelector('#pulse-body').scrollTop = 0;
  }

  function syncText(config) {
    if (ui.hidden || !edited) return;
    text.value = CodeEditor.yaml.dump(config);
    text.refreshCode(owner);
    edited = false;
  }

  function formChanged() {
    edited = true;
    render();
  }

  ui.addEventListener('input', event => {
    const input = event.target;
    if (input === feedback) {
      feedbackFields.hidden = !feedback.checked;
      for (const row of commands.children) updateExpectation(row);
    } else if (input.name === 'name') {
      const row = input.closest('.pulse-command');
      if (row) updateExpectation(row);
      else refreshSteps();
    }
    formChanged();
  });
  ui.querySelector('#pulse-add-symbol').onclick = () => {
    const input = addSymbol(uniqueName(symbols, 'S'), {level:'high',duration_ms:40});
    refreshSteps();
    formChanged();
    input.focus();
    input.select();
  };
  ui.querySelector('#pulse-add-command').onclick = () => {
    const input = addCommand(uniqueName(commands, 'command_'), []);
    formChanged();
    input.focus();
    input.select();
  };
  uiMode.onclick = () => {
    if (!ui.hidden) return;
    const config = render();
    if (!config) return;
    loadForm(config);
    showMode(false);
  };
  yamlMode.onclick = () => {
    if (ui.hidden) return;
    const config = render();
    if (!config) return;
    syncText(config);
    showMode(true);
  };

  function init(row, entry) {
    row.pulseConfig = entry?.pulse;
    choices(row.querySelector('[data-pulse-command]'), row.pulseConfig);
    row.querySelector('[data-edit-pulse]').onclick = () => {
      owner = row;
      preview.replaceChildren();
      dialog.querySelector('h2').textContent = '脉冲序列 · ' + (gpioID(row) || '新输出');
      CodeEditor.attach(text, {nested: true});
      text.value = row.pulseYaml ?? (row.pulseConfig ? CodeEditor.yaml.dump(row.pulseConfig) : example);
      text.refreshCode(row);
      showMode(true);
      const config = render();
      if (config) {
        loadForm(config);
        showMode(false);
      }
      dialog.showModal();
    };
  }

  text.addEventListener('input', () => queueMicrotask(() => { if (ui.hidden) render(); }));
  preview.onchange = render;
  dialog.querySelector('#pulse-cancel').onclick = () => dialog.close();
  ok.onclick = () => {
    const config = render();
    if (!config) return;
    syncText(config);
    owner.pulseYaml = CodeEditor.textOf(text);
    owner.pulseConfig = config;
    owner.dataset.pulseDirty = 'true';
    choices(owner.querySelector('[data-pulse-command]'), config);
    paintGPIORow(owner);
    dialog.close();
  };
  dialog.onclose = () => { if (!dialog.open) owner = null; };

  function diagnostics(row, a, hidden) {
    const panel = row.querySelector('[data-pulse-diagnostics]');
    const timing = a.last_timing;
    panel.hidden = hidden || !timing;
    if (panel.hidden) return;
    const signature = JSON.stringify(timing);
    if (panel.timingSignature === signature) return;
    panel.timingSignature = signature;
    const ms = us => Number((us / 1000).toFixed(3));
    const parts = timing.segments;
    const title = timing.sequence || '未发帧';
    panel.querySelector('summary').textContent = '脉宽诊断 · ' + title +
      (parts.some(s => s.out_of_range) ? ' · 超出容差' : '');
    panel.querySelector('[data-pulse-times]').textContent =
      '启动等待 ' + ms(timing.guard_us) + ' · 帧前等待 ' + ms(timing.idle_wait_us) +
      ' · 已复用 ' + ms(timing.idle_saved_us) + ' · 前置采样 ' +
      (timing.prechecks ? ms(timing.precheck_us) + '（' + timing.prechecks + ' 次）' : '跳过') +
      ' · 帧后反馈 ' + ms(timing.feedback_us);
    const list = panel.querySelector('ol');
    list.replaceChildren();
    for (const s of parts) {
      if (s.index > list.childElementCount + 1) {
        const gap = element('li');
        gap.textContent = '… 已省略 ' + (timing.count - parts.length) + ' 段';
        list.append(gap);
      }
      const li = element('li', s.out_of_range ? 'pulse-overrun' : '');
      const limits = s.min_ms || s.max_ms ? ' · 允许 ' + s.min_ms + '～' + (s.max_ms || '∞') : '';
      li.textContent = s.index + '. ' + s.symbol + (s.level === 'high' ? ' 高' : ' 低') +
        ' · 目标 ' + s.target_ms + ' · 实测 ' + ms(s.actual_us) + limits + (s.out_of_range ? ' · 越界' : '');
      list.append(li);
    }
  }

  function paint(row, value, disabled) {
    const a = value?.attributes || {};
    const busy = a.busy || row.dataset.pending;
    const pending = row.dataset.savedMode !== 'pulse' || row.dataset.pulseDirty || !value;
    diagnostics(row, a, !!(pending || busy));
    row.querySelector('[data-pulse-send]').disabled = !!(disabled || busy || pending || value?.state === 'unavailable');
    row.querySelector('[data-pulse-result]').textContent = pending ?
      (row.pulseConfig ? '保存并应用后可执行' : '请先编辑脉冲序列') :
      busy ? '执行中' : a.last_error || (a.last_command ?
        a.last_command + ' · ' + a.attempts + ' 次 · ' + a.last_duration_ms + ' ms' : '');
  }
  return {init, paint};
})();
