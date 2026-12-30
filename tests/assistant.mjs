// Chromium regression. Mock all endpoints, including every device command.
import chromium from '@sparticuz/chromium';
import {chromium as pw} from 'playwright';
import assert from 'node:assert/strict';
import {readFile} from 'node:fs/promises';

const browser = await pw.launch({args:chromium.args, executablePath:await chromium.executablePath()});
try {
  const page = await browser.newPage({viewport:{width:1280,height:800}});
  const errors = [], calls = [], commands = [], confirmations = [], saves = [];
  page.setDefaultTimeout(5000);
  page.on('pageerror', error => errors.push(error.message));
  await page.addInitScript(() => { window.EventSource = class { close() {} }; });
  let config = {enabled:false, npu_enabled:true, devices:[]};
  const devices = Array.from({length:32}, (_,i) => ({
    id:'light.lamp_' + i, domain:'light', name:'灯具 ' + i, area:i < 15 ? '主卧' : '客厅',
    device:'灯组', controllable:true, available:i > 0, category:'照明'
  }));
  devices[1].feedback_entity = 'panel.input_gpio104';
  devices.push({id:'sensor.temps', name:'<b>测试温度</b>', domain:'sensor', controllable:false, available:true});
  const diag = {engine:'off', indexed:0, busy:false, npu_available:false, npu_detail:'硬件不可用',
    last:{at:'0001-01-01T00:00:00Z', status:'', request_id:0}};
  const timer = {id:'timer.fan', domain:'timer', name:'主卧落地扇定时器', available:true, controllable:true, category:'定时器'};
  const deviceExamples = new Map([
    ['空调调到送风模式', ['set_hvac_mode','切换空调模式','climate.set_hvac_mode',{hvac_mode:'fan_only'},'climate.room']],
    ['空调自动风', ['set_fan_mode','设置空调风速档位','climate.set_fan_mode',{fan_mode:'auto'},'climate.room']],
    ['空调风速百分之五十', ['set_fan_percentage','设置空调风速百分比','number.set_value',{value:50},'number.speed']],
    ['空调上下风向调到中间', ['select_option','设置选项','select.select_option',{option:'middle'},'select.vertical']],
    ['空调左右风向调到左中', ['select_option','设置选项','select.select_option',{option:'left_mid'},'select.horizontal']],
    ['洗衣程序切换到轻柔', ['select_option','设置选项','input_select.select_option',{option:'轻柔'},'input_select.wash']]
  ]);
  const timerExamples = new Map([
    ['主卧落地扇定时30分钟', ['timer_start','启动定时器','timer.start',{duration:'00:30:00'}]],
    ['启动主卧落地扇定时器', ['timer_start','启动定时器','timer.start']],
    ['暂停主卧落地扇定时器', ['timer_pause','暂停定时器','timer.pause']],
    ['继续主卧落地扇定时器', ['timer_resume','继续定时器','timer.start']],
    ['取消主卧落地扇定时器', ['timer_cancel','取消定时器','timer.cancel']],
    ['主卧落地扇定时还剩多久', ['query','查询']]
  ]);
  const example = {request_id:23, text:'打开主卧灯',source:'web',at:'2026-12-29T00:00:00Z', id:'light.lamp_1',
    intent:'on', service:'light.turn_on', data:{brightness_pct:100},
    candidates:[{id:'light.lamp_1', name:'<img src=x>', score:0.975, detail:'同区域 · <b>默认</b>'}],
    steps:[{name:'语义匹配',ms:23.12,detail:'<b>候选</b>'}]};
  await page.route('**/*', async route => {
    const req = route.request(), url = new URL(req.url()), path = url.pathname;
    if (path === '/' || /\.(css|js)$/.test(path)) {
      const name = path === '/' ? 'admin.html' : path.split('/').pop();
      const type = name.endsWith('js') ? 'text/javascript' : name.endsWith('css') ? 'text/css' : 'text/html';
      return route.fulfill({contentType:type + ';charset=utf-8',body:await readFile('backend/web/' + name)});
    }
    const reply = (json,status=200) => route.fulfill({json,status});
    calls.push(path + url.search);
    switch (path) {
    case '/api/assistant/devices': return reply({devices,warning:''});
    case '/api/assistant/status': return reply(diag);
    case '/api/assistant/settings':
      if (req.method() === 'PUT') {
        config = req.postDataJSON();
        saves.push(config);
        diag.engine = config.npu_enabled && diag.npu_available ? 'npu' : 'exact';
        diag.indexed = config.devices.length;
      }
      return reply(config);
    case '/api/assistant/run': {
      const body = req.postDataJSON();
      commands.push(body);
      if (deviceExamples.has(body.text)) {
        const [intent,message,service,data,id] = deviceExamples.get(body.text);
        return reply({intent,message,service,data,text:body.text,id,status:'simulated'});
      }
      if (timerExamples.has(body.text)) {
        const [intent,message,service,data] = timerExamples.get(body.text);
        return reply({intent,message,service,data,text:body.text,id:timer.id,status:'simulated'});
      }
      if (body.text === '主卧灯现在是否开着') return reply({
        intent:'query', status:'simulated', message:'主卧灯状态',
        targets:[{id:'light.lamp_1',name:'吸顶灯',state:'开启'},{id:'light.lamp_2',name:'<i>夜灯</i>',state:'关闭'}]
      });
      if (body.debug) return reply({...example, message:'模拟命中',status:'simulated'});
      if (body.text === '失败') return reply({error:'未授权'},400);
      const response = {...example, message:'是否打开主卧灯？',status:'confirm'};
      diag.last = {...response,token:'demo-token'};
      return reply(diag.last);
    }
    case '/api/assistant/confirm': {
      const body = req.postDataJSON();
      confirmations.push(body);
      diag.last = {...example, message:body.cancel?'已取消':'已接通', status:body.cancel?'cancelled':'ok'};
      return reply(diag.last);
    }
    case '/api/local-entities': return reply([]);
    default: return reply({});
    }
  });

  const get = id => page.locator('#assistant-' + id);
  const click = id => get(id).click();
  const has = (id, text) => get(id).filter({hasText:text}).waitFor();
  const rows = get('devices').locator('li');
  await page.goto('http://local.invalid/#api');
  assert(!calls.some(path => path.startsWith('/api/assistant/')));
  assert.equal(await page.locator('#ai-panel,script[src="/admin/ai.js"]').count(),0);
  assert.deepEqual((await page.locator('#tabs a').allTextContents()).slice(4,7),['音频设置','控制助手','传感器']);
  await page.click('a[href="#assistant"]');
  await has('warning','硬件不可用');
  await has('matched','33');
  assert.equal(await get('stamp').textContent(),'');
  assert.equal(await rows.count(),10);
  assert(await get('npu').isDisabled());
  assert(await get('npu').isChecked());
  assert(await get('send').isDisabled());
  assert(await get('debug').isChecked());
  await has('direct-note','直接控制设备');
  assert(!(await page.locator('#assistant').textContent()).includes('四位数字'));
  const constraints = async () => assert(await page.evaluate(() =>
    document.documentElement.scrollWidth <= innerWidth && ![...document.querySelectorAll('#assistant .card')].some(
      el => el.scrollWidth > el.clientWidth + 1)));
  await constraints();
  assert.equal(await get('floor').inputValue(),'');
  assert.equal(await get('room').inputValue(),'');
  await get('enabled').check();
  await get('floor').fill(' 2F ');
  await get('room').fill(' 主卧 ');
  const accept = () => page.once('dialog', d => d.accept());
  await get('search').fill('照明');
  await has('matched','32');
  await get('search').fill('panel.input_gpio104');
  await has('matched','1 项');
  await has('devices','状态反馈 · panel.input_gpio104');
  const preferred = page.getByLabel('灯具 1 · 同类默认', {exact:true});
  assert(await preferred.isDisabled());
  await get('search').fill('主卧');
  await has('matched','15');
  accept();
  await click('grant');
  await has('count','查询 15 / 512 · 控制 0');
  await click('next');
  assert.equal(await rows.count(),5);
  assert.equal(await get('devices').locator('input:checked').count(),5);
  await click('prev');
  assert(await preferred.isDisabled());
  await page.getByLabel('灯具 1 · 控制', {exact:true}).check();
  await preferred.check();
  await has('count','同类默认 1');
  const alias = page.getByLabel('灯具 1 · 别名', {exact:true});
  await alias.fill('甲，乙，丙，丁，戊，己，庚，辛，壬');
  await click('save');
  await has('notice','最多 8 个别名');
  assert.equal(saves.length,0);
  await alias.fill('床灯，床头灯, 床灯');
  await click('reload');
  await page.waitForFunction(() => !document.getElementById('assistant-scope').disabled);
  assert(calls.includes('/api/assistant/devices?refresh=1'));
  assert(await preferred.isChecked());
  assert.equal(await alias.inputValue(),'床灯，床头灯, 床灯');
  await get('search').fill('温度');
  assert.equal(await rows.count(),1);
  assert.equal(await rows.locator('b').count(),0);
  assert(await rows.locator('input[type=checkbox]').nth(1).isDisabled());
  await get('search').fill('床头灯');
  assert.equal(await rows.count(),1);
  diag.npu_available = true;
  await click('refresh');
  await page.waitForFunction(() => !document.getElementById('assistant-npu').disabled);
  await get('npu').check();
  accept();
  await click('save');
  await has('notice','已保存并应用');
  await has('engine','NPU');
  assert.equal(saves.length,1);
  assert.equal(config.devices.length,15);
  assert.deepEqual(config.location,{floor:'2F',room:'主卧'});
  assert.deepEqual(config.devices.filter(d => d.control), [{id:'light.lamp_1',control:true,default:true,aliases:['床灯','床头灯']}]);
  assert(config.devices.every(d => d.control || d.default === false));
  await get('search').fill('');
  await get('access').selectOption('default');
  assert.equal(await rows.count(),1);
  await get('search').fill('床头灯');
  await get('access').selectOption('control');
  accept();
  await click('revoke');
  await has('count','查询 14 / 512 · 控制 0');
  await has('count','同类默认 0');
  await get('room').fill('客厅');
  await click('reset');
  assert.equal(await get('room').inputValue(),'主卧');
  assert(await preferred.isChecked());
  await has('count','查询 15 / 512 · 控制 1');
  assert.equal(commands.length,0);
  diag.npu_available = false;
  await click('refresh');
  await has('warning','硬件不可用');
  await get('npu').uncheck();
  assert(await get('npu').isDisabled());
  await click('reset');
  diag.npu_available = true;
  await click('refresh');

  await get('access').selectOption('');
  const blocked = get('blocked');
  const exclude = page.getByLabel('灯具 1 · 排除',{exact:true});
  const control = page.getByLabel('灯具 1 · 控制',{exact:true});
  await exclude.check();
  assert.equal(await blocked.inputValue(),'light.lamp_1');
  assert(await control.isDisabled() && await control.isChecked());
  assert(await preferred.isDisabled() && await preferred.isChecked());
  assert(await alias.isDisabled());
  await has('count','查询 14 / 512 · 控制 0');
  await exclude.uncheck();
  assert.equal(await blocked.inputValue(),'');
  assert(await control.isEnabled() && await control.isChecked());
  await control.uncheck();
  assert(await preferred.isDisabled() && !await preferred.isChecked());
  await control.check();
  assert(!await preferred.isChecked());
  await click('reset');
  assert(await preferred.isChecked());
  await blocked.fill('lock.*\n不合法');
  await has('block-error','第 2 行');
  assert(await get('save').isDisabled());
  await blocked.fill(Array.from({length:513},(_,i)=>'lock.'+i).join('\n'));
  await has('block-error','最多 512');
  await blocked.fill('*');
  await has('block-count','命中 33 项 · 覆盖白名单 15 项');
  assert(await get('grant').isDisabled());
  assert(await get('revoke').isDisabled());
  await blocked.fill(' LOCK.* \nlock.*\nLIGHT.LAMP_1*\nlight.lamp_1\n*.temps');
  await has('block-count','4 条规则 · 命中 12 项 · 覆盖白名单 6 项');
  await has('devices','命中 light.lamp_1*');
  assert(await exclude.isChecked() && await exclude.isDisabled());
  await get('search').fill('');
  await get('access').selectOption('overridden');
  assert.equal(await rows.count(),6);
  await get('access').selectOption('blocked');
  await has('matched','12');
  await get('access').selectOption('');
  accept();
  await click('grant');
  await has('count','查询 21 / 512 · 控制 0');
  await click('save');
  await has('notice','已保存并应用');
  assert.deepEqual(config.blocked,['lock.*','light.lamp_1*','light.lamp_1','*.temps']);
  assert.equal(config.devices.length,27);
  assert(config.devices.some(d => d.id === 'light.lamp_1' && d.control));
  assert(!config.devices.some(d => d.id === 'light.lamp_15' || d.id === 'sensor.temps'));
  await blocked.fill('lock.*');
  let prompt;
  page.once('dialog', d => { prompt = d.message(); return d.dismiss(); });
  await click('save');
  assert(prompt.includes('恢复控制权限'));
  assert(prompt.includes('直接执行') && prompt.includes('只有网页调试需要二次确认'));
  assert.equal(saves.length,2);
  accept();
  await click('save');
  await has('notice','已保存并应用');
  await has('count','查询 27 / 512 · 控制 1');
  assert.equal(commands.length,0);

  await get('debug').uncheck();
  await page.locator('.assistant-examples button').first().click();
  assert.equal(await get('input').inputValue(),'客厅温度是多少？');
  assert(await get('debug').isChecked());
  assert.equal(commands.length,0);
  await page.locator('.assistant-examples button').filter({hasText:'主卧灯现在是否开着'}).click();
  await click('send');
  await has('output','主卧灯状态');
  await has('result','吸顶灯 · 开启');
  await has('result','<i>夜灯</i> · 关闭');
  await has('result','light.lamp_2');
  assert.equal(await get('result').locator('i').count(),0);
  await get('input').fill(example.text);
  await click('send');
  await has('output','模拟命中');
  assert.deepEqual(commands,[{text:'主卧灯现在是否开着',debug:true},{text:example.text, debug:true}]);
  await has('steps','23.12');
  await has('result','brightness_pct');
  await has('result','综合分 0.975');
  await has('result','同区域 · <b>默认</b>');
  assert(!(await get('result').innerText()).includes('夜灯'));
  assert.equal(await get('reply').locator('img, b').count(),0);
  assert(await get('confirmation').isHidden());
  diag.last = {...example, request_id:24, source:'native', message:'实体新反馈', status:'ok'};
  await click('refresh');
  await page.waitForFunction(() => !document.getElementById('assistant-refresh').disabled);
  await has('output','模拟命中');
  await click('latest');
  await has('output','实体新反馈');
  await has('stamp','#24');
  await has('stamp','ESPHome');
  assert(await get('confirmation').isHidden());
  await get('debug').uncheck();
  await has('hint','本会话内再次确认');
  await click('send');
  await get('confirmation').waitFor();
  assert(await get('send').isDisabled());
  assert(!JSON.stringify(await page.locator('#assistant').innerText()).includes('demo-token'));
  assert.equal(confirmations.length,0);
  await click('cancel');
  await has('output','已取消');
  await click('send');
  await get('confirmation').waitFor();
  await click('confirm');
  await has('output','已接通');
  assert.deepEqual(confirmations,[{token:'demo-token',cancel:true},{token:'demo-token',cancel:false}]);
  await get('input').fill('失败');
  await click('send');
  await has('run-error','未授权');
  assert(await get('confirmation').isHidden());
  assert.equal(commands.length,5);
  await get('search').fill('');
  await get('access').selectOption('');
  for (const width of [1024, 768, 360]) {
    await page.setViewportSize({width,height:800});
    await constraints();
  }
  await page.click('a[href="#api"]');
  await page.click('a[href="#assistant"]');
  assert(await get('debug').isChecked());
  diag.last = {...example, status:'confirm', token:'reload-token', message:'是否打开主卧灯？'};
  await page.reload();
  await get('confirmation').waitFor();
  await has('hint','真实设备');
  assert(await get('send').isDisabled());
  delete diag.last.token;
  await click('refresh');
  await has('run-error','已过期');
  assert(await get('confirmation').isHidden());
  assert.equal(confirmations.length,2);
  assert.equal(commands.length,5);
  devices.push(timer);
  await click('reload');
  await has('matched','34');
  await get('domain').selectOption('timer');
  await has('devices',timer.id);
  await page.getByLabel(timer.name + ' · 控制',{exact:true}).check();
  accept();
  await click('save');
  await has('notice','已保存并应用');
  assert(config.devices.some(d => d.id === timer.id && d.control));
  await page.getByText('如何控制 HA 定时器？',{exact:true}).click();
  await constraints();
  for (const [text,[,label,service,data]] of timerExamples) {
    await get('debug').uncheck();
    await page.getByRole('button',{name:text,exact:true}).click();
    assert(await get('debug').isChecked());
    await click('send');
    await has('output',label);
    await has('result',timer.id);
    await has('result',label);
    if (service) await has('result',service);
    if (data) await has('result',data.duration);
    assert.deepEqual(commands.at(-1),{text,debug:true});
    assert(await get('confirmation').isHidden());
  }
  assert.equal(confirmations.length,2);
  assert.equal(commands.length,5 + timerExamples.size);
  await get('domain').selectOption('');
  devices.push(
    {id:'climate.room',name:'卧室空调',domain:'climate',available:true,controllable:true},
    {id:'number.speed',name:'风速',domain:'number',available:true,controllable:true},
    {id:'select.vertical',name:'上下风向',domain:'select',available:true,controllable:true,options:['up','middle','down','<b>外部数据</b>']},
    {id:'select.horizontal',name:'左右风向',domain:'select',available:true,controllable:true,options:['left_mid','x'.repeat(90)]},
    {id:'input_select.wash',domain:'input_select',name:'洗衣程序',available:true,controllable:true,options:['轻柔','强力']}
  );
  await click('reload');
  await has('matched','39');
  await get('domain').selectOption('input_select');
  await has('devices','可选值 · 轻柔、强力');
  await get('domain').selectOption('select');
  await has('devices','可选值 · up、middle、down、<b>外部数据</b>');
  assert.equal(await rows.locator('b').count(),0);
  await get('devices').locator('summary').click();
  await has('devices','left_mid');
  await page.getByText('如何调节空调模式、风速和风向？',{exact:true}).click();
  await page.getByText('如何切换其他选择实体的选项？',{exact:true}).click();
  await constraints();
  for (const [text,[,label,service,data,id]] of deviceExamples) {
    await get('debug').uncheck();
    await page.getByRole('button',{name:text,exact:true}).click();
    assert(await get('debug').isChecked());
    await click('send');
    await has('output',label);
    await has('result',id);
    await has('result',label);
    await has('result',service);
    await has('result',JSON.stringify(data));
    assert.deepEqual(commands.at(-1),{text,debug:true});
    assert(await get('confirmation').isHidden());
  }
  assert.equal(confirmations.length,2);
  assert.equal(commands.length,5 + timerExamples.size + deviceExamples.size);
  assert(!calls.some(path => path.startsWith('/api/ai/')));
  assert.deepEqual(errors,[]);
  console.log('Local assistant UI passed (mock endpoints, desktop and mobile)');
} finally {
  await browser.close();
}
