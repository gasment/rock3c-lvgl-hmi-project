import chromium from '@sparticuz/chromium';
import { chromium as pw } from 'playwright';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const browser = await pw.launch({args: chromium.args, executablePath: await chromium.executablePath()});
try {
  const page = await browser.newPage({viewport: {width: 1100, height: 820}});
  page.setDefaultTimeout(4000);
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  let data = {inputs: [{gpio: 107, name: '门磁', id: 'panel.input_gpio107', level: false}],
    outputs: [{gpio: 97, name: '继电器', id: 'panel.output_gpio97', level: true, state: 'on', restore: true}]};
  const assets = {'/': 'admin.html', '/login-assets/admin.js': 'admin.js',
    '/editor/js-yaml-5.5.0.min.js':'js-yaml-5.5.0.min.js','/editor/code-editor.js':'code-editor.js',
    '/editor/code-editor.css':'code-editor.css','/admin/gpio-pulse.js':'gpio-pulse.js',
    '/login-assets/admin.css': 'admin.css', '/admin/performance.js': 'performance.js'};
  await page.addInitScript(() => {
    window.EventSource = class { constructor() { window.gpioStream = this; } };
  });
  await page.route('**/*', async route => {
    const path = new URL(route.request().url()).pathname;
    if (assets[path]) {
      const file = assets[path];
      const contentType = file.endsWith('.js') ? 'text/javascript' : file.endsWith('.css') ? 'text/css' : 'text/html';
      return route.fulfill({contentType: contentType + ';charset=utf-8', body: await readFile('backend/web/' + file)});
    }
    if (path === '/api/command') {
      const {action, binding} = route.request().postDataJSON();
      const pin = data.outputs[0];
      assert.equal(binding, pin.id);
      if (action === 'gpio_output') {
        assert.equal(route.request().postDataJSON().data.command, 'extra');
        pin.last_command = 'extra';
        pin.attempts = 2;
        const failure = !!pin.last_timing;
        pin.last_duration_ms = 921;
        pin.last_timing = {guard_us:0,idle_wait_us:30000,idle_saved_us:80000,prechecks:1,precheck_us:10000,
          feedback_us:300000,sequence:'extra',count:1,
          segments:[{index:1,symbol:'短',level:'high',target_ms:18,actual_us:failure ? 26001 : 18032,min_ms:9,max_ms:24,out_of_range:failure}]};
        if (failure) {
          pin.last_error = '第 1 段时长超出容差';
          return route.fulfill({status:409,json:{error:pin.last_error}});
        }
        return route.fulfill({json: {ok: true}});
      }
      assert.equal(action, pin.level ? 'gpio.set_low' : 'gpio.set_high');
      pin.level = action === 'gpio.set_high';
      pin.state = pin.level !== pin.inverted ? 'on' : 'off';
      return route.fulfill({json: {ok: true}});
    }
    if (path !== '/api/gpio') return route.fulfill({status: 204});
    if (route.request().method() === 'PUT') {
      const next = route.request().postDataJSON();
      for (const k of ['inputs', 'outputs']) {
        const {level, id} = data[k][0];
        data[k][0] = {...next[k][0],level,id};
      }
      data.inputs[0].state = data.inputs[0].level !== data.inputs[0].inverted;
      data.outputs[0].state = data.outputs[0].level !== data.outputs[0].inverted ? 'on' : 'off';
    }
    return route.fulfill({json: data});
  });
  await page.goto('http://localhost/#gpio');
  const bias = page.locator('[data-gpio-list=inputs] select[name=bias]');
  await bias.waitFor();
  assert.equal(await bias.inputValue(), 'default');
  assert.equal(await page.locator('[data-gpio-list=outputs] select[name=bias]').isVisible(), false);
  const invert = page.locator('[data-gpio-list=inputs] [name=inverted]');
  const state = page.locator('[data-gpio-list=inputs] [data-gpio-state]');
  const inputEntity = page.locator('[data-gpio-list=inputs] [data-gpio-entity-state]');
  assert.equal(await invert.isChecked(), false);
  assert.equal(await state.textContent(), '低电平');
  assert.equal(await inputEntity.textContent(), '实体 false');
  const output = page.locator('[data-gpio-list=outputs]');
  const outputInvert = output.locator('[name=inverted]');
  const outputState = output.locator('[data-gpio-state]');
  const outputEntity = output.locator('[data-gpio-entity-state]');
  const warning = output.locator('[data-gpio-start-warning]');
  assert.equal(await outputInvert.isChecked(), false);
  assert.equal(await warning.isVisible(), false);
  await outputInvert.check();
  assert.equal(await warning.isVisible(), true);
  assert.equal(await outputState.textContent(), '高电平');
  assert.equal(await outputEntity.textContent(), '实体 on');
  await invert.check();
  assert.equal(await state.textContent(), '低电平');
  assert.equal(await inputEntity.textContent(), '实体 false');
  for (const mode of ['pull_up', 'pull_down', 'disabled', 'default']) {
    await bias.selectOption(mode);
    await page.click('#gpio-form button[type=submit]');
    await page.waitForFunction(() => !document.querySelector('#gpio-form button[type=submit]').disabled);
    assert.equal(data.inputs[0].bias, mode);
    assert.equal(data.outputs[0].bias, undefined);
    assert.equal(data.outputs[0].restore, true);
    await page.reload();
    assert.equal(await bias.inputValue(), mode);
    assert.equal(data.inputs[0].inverted, true);
    assert.equal(await invert.isChecked(), true);
    assert.equal(await outputInvert.isChecked(), true);
    assert.equal(await warning.isVisible(), true);
    assert.equal(await outputState.textContent(), '高电平');
    assert.equal(await outputEntity.textContent(), '实体 off');
    assert.equal(await output.locator('[data-gpio-toggle]').textContent(), '设置为低电平');
    assert.equal(await state.textContent(), '低电平');
    assert.equal(await inputEntity.textContent(), '实体 true');
  }
  for (const [level, entity] of [[state, inputEntity], [outputState, outputEntity]]) {
    const l = await level.boundingBox(), e = await entity.boundingBox();
    assert.ok(e.x > l.x + l.width && Math.abs(e.y - l.y) <= 1);
  }
  const toggle = output.locator('[data-gpio-toggle]');
  await toggle.click();
  await outputEntity.filter({hasText: '实体 on'}).waitFor();
  assert.equal(await outputState.textContent(), '低电平');
  await toggle.click();
  await outputEntity.filter({hasText: '实体 off'}).waitFor();
  assert.equal(await outputState.textContent(), '高电平');
  await page.evaluate(() => {
    window.gpioStream.onmessage({data: JSON.stringify({entities: {
      'panel.output_gpio97': {state: 'on', attributes: {level: false, inverted: true}},
    }})});
  });
  assert.equal(await outputState.textContent(), '低电平');
  assert.equal(await outputEntity.textContent(), '实体 on');
  assert.equal(await output.locator('[data-gpio-toggle]').textContent(), '设置为高电平');
  const push = input => page.evaluate(input => {
    window.gpioStream.onmessage({data: JSON.stringify({entities: {'panel.input_gpio107': input}})});
  }, input);
  await push({state: false, attributes: {level: true, inverted: true}});
  assert.equal(await state.textContent(), '高电平');
  assert.equal(await inputEntity.textContent(), '实体 false');
  await push({state: 'unavailable', attributes: {error: '未稳定'}});
  assert.equal(await state.textContent(), '未稳定');
  assert.equal(await inputEntity.textContent(), '实体 不可用');
  await output.locator('[name=mode]').selectOption('pulse');
  for (const ctrl of [toggle, outputInvert, warning, output.locator('[name=restore]')])
    assert.equal(await ctrl.isVisible(), false);
  const send = output.locator('[data-pulse-send]');
  assert.equal(await send.isDisabled(), true);
  const modeBounds = await output.locator('[name=mode]').boundingBox();
  const editBounds = await output.locator('[data-edit-pulse]').boundingBox();
  assert.ok(Math.abs(modeBounds.y - editBounds.y) <= 1 && Math.abs(modeBounds.height - editBounds.height) <= 1);
  await output.locator('[data-edit-pulse]').click();
  const yaml = page.locator('#pulse-yaml');
  const form = page.locator('#pulse-ui');
  const uiMode = page.locator('#pulse-ui-mode');
  const yamlMode = page.locator('#pulse-yaml-mode');
  const symbols = form.locator('.pulse-symbol');
  const commands = form.locator('.pulse-command');
  const config = () => page.evaluate(() => CodeEditor.yaml.load(CodeEditor.textOf(document.querySelector('#pulse-yaml'))));
  assert.equal(await form.isVisible(),true);
  assert.equal(await symbols.count(),3);
  assert.equal(await commands.count(),3);
  assert.match(await page.locator('#pulse-duration').textContent(), /250 ms/);
  await page.selectOption('#pulse-preview','toggle');
  assert.match(await page.locator('#pulse-duration').textContent(), /285 ms/);
  await yamlMode.click();
  const initial = await yaml.inputValue();
  for (const [key, bad] of [['idle_before_mode','idle_before_mode: partial'],['precheck','feedback: {entity: panel.input_gpio107, precheck: false}']]) {
    await yaml.fill(initial + bad + '\n');
    await uiMode.click();
    assert.ok((await page.locator('#pulse-error').textContent()).includes(key));
  }
  await yaml.fill('symbols: [');
  await uiMode.click();
  assert.equal(await yaml.inputValue(),'symbols: [');
  assert.equal(await yaml.isVisible(),true);
  await yaml.fill(initial + '  extra: [missing]\n');
  assert.equal(await page.locator('#pulse-ok').isDisabled(),true);
  await uiMode.click();
  assert.equal(await yaml.isVisible(), true);
  assert.match(await yaml.inputValue(),/missing/);
  await yaml.fill(initial + 'unsupported: true\n');
  await uiMode.click();
  assert.match(await page.locator('#pulse-error').textContent(),/unsupported/);
  await yaml.fill(initial + '  extra: [S]\nfeedback:\n  entity: panel.input_gpio107\n  retries: 2\n  expect: {extra: true}\n');
  await uiMode.click();
  assert.equal(await commands.count(),4);
  const beforeMode = form.locator('[name=idle_before_mode]');
  const precheck = form.locator('[name=precheck]');
  assert.equal(await beforeMode.inputValue(),'fixed');
  assert.equal(await precheck.inputValue(),'always');
  await beforeMode.selectOption('remaining');
  await precheck.selectOption('auto');
  assert.equal(await form.locator('[name=retries]').inputValue(),'2');
  assert.equal(await commands.last().locator('[name=expect]').inputValue(),'true');
  assert.equal(await commands.first().locator('[name=expect]').isDisabled(),true);
  await symbols.first().locator('.pulse-delete').click();
  assert.match(await page.locator('#pulse-error').textContent(),/仍引用/);
  assert.equal(await symbols.count(),3);
  await symbols.first().locator('[name=name]').fill('L');
  await yamlMode.click();
  assert.equal(await form.isVisible(),true);
  assert.match(await page.locator('#pulse-error').textContent(),/重复/);
  await symbols.first().locator('[name=name]').fill('短');
  await symbols.first().locator('[name=duration_ms]').fill('18');
  await form.locator('[name=idle_before_ms]').fill('130');
  await page.click('#pulse-add-symbol');
  await symbols.last().locator('[name=name]').fill('test');
  await symbols.last().locator('[name=level]').selectOption('low');
  await symbols.last().locator('[name=duration_ms]').fill('25');
  await commands.last().locator('.pulse-add-step').click();
  const steps = commands.last().locator('[name=step]');
  await steps.last().selectOption({label:'test'});
  await commands.last().locator('[name=name]').fill('renamed');
  await commands.last().locator('[name=expect]').selectOption('false');
  await form.locator('[name=samples]').fill('3');
  await page.selectOption('#pulse-preview','renamed');
  assert.match(await page.locator('#pulse-duration').textContent(),/103～233 ms/);
  await yamlMode.click();
  const model = await config();
  assert.deepEqual(model.commands.turn_on,['短','G','L']);
  assert.deepEqual(model.commands.turn_off,['L','G','短']);
  assert.deepEqual(model.commands.renamed,['短','test']);
  assert.deepEqual(model.symbols.test,{level:'low',duration_ms:25});
  assert.deepEqual(model.feedback.expect,{renamed:false});
  assert.equal(model.feedback.samples,3);
  assert.equal(model.idle_before_mode,'remaining');
  assert.equal(model.feedback.precheck,'auto');
  assert.equal(model.symbols['短'].max_ms,24);
  assert.equal(model.symbols.S,undefined);
  const source = '# keep this comment\n' + (await yaml.inputValue()).replace('idle_before_ms: 130','idle_before_ms: 110');
  await yaml.fill(source);
  await page.locator('#pulse-source .fold-all').click();
  await uiMode.click();
  assert.equal(await form.locator('[name=idle_before_ms]').inputValue(),'110');
  await yamlMode.click();
  assert.equal(await page.evaluate(() => CodeEditor.textOf(document.querySelector('#pulse-yaml'))),source);
  await uiMode.click();
  await commands.last().locator('[name=name]').fill('extra');
  await commands.last().locator('.pulse-step button').last().click();
  await symbols.last().locator('.pulse-delete').click();
  await page.click('#pulse-add-command');
  assert.equal(await page.locator('#pulse-ok').isDisabled(),true);
  await commands.last().locator('.pulse-add-step').click();
  assert.equal(await page.locator('#pulse-ok').isEnabled(),true);
  await commands.last().locator('.pulse-delete').click();
  await form.locator('#pulse-feedback').uncheck();
  assert.equal(await form.locator('[name=retries]').isVisible(),false);
  await form.locator('#pulse-feedback').check();
  assert.equal(await form.locator('[name=retries]').inputValue(),'2');
  await page.setViewportSize({width:390,height:844});
  assert.equal(await page.locator('#pulse-body').evaluate(e=>e.scrollWidth<=e.clientWidth+1),true);
  await page.setViewportSize({width:1100,height:820});
  await page.click('#pulse-ok');
  assert.equal(await send.isDisabled(),true);
  await page.click('#gpio-form button[type=submit]');
  await page.waitForFunction(() => !document.querySelector('[data-gpio-list=outputs] [data-pulse-send]').disabled);
  assert.equal(data.outputs[0].pulse.feedback.retries,2);
  assert.deepEqual(data.outputs[0].pulse.feedback.expect,{extra:false});
  assert.deepEqual(data.outputs[0].pulse.commands.extra,['短']);
  assert.equal(data.outputs[0].pulse.idle_before_ms,110);
  assert.equal(data.outputs[0].pulse.symbols.test,undefined);
  assert.equal(data.outputs[0].inverted,undefined);
  assert.equal(data.outputs[0].restore,undefined);
  await page.reload();
  await output.locator('[data-pulse-command]').selectOption('extra');
  await send.click();
  await output.locator('[data-pulse-result]').filter({hasText:'extra · 2 次'}).waitFor();
  const diag = output.locator('[data-pulse-diagnostics]');
  await diag.locator('summary').click();
  assert.match(await diag.textContent(),/已复用 80/);
  assert.match(await diag.textContent(),/实测 18.032/);
  await send.click();
  await diag.locator('.pulse-overrun').waitFor();
  assert.match(await diag.textContent(),/26.001.*越界/);
  await page.setViewportSize({width:390,height:844});
  assert.equal(await diag.evaluate(e=>e.scrollWidth<=e.clientWidth+1),true);
  await page.setViewportSize({width:1100,height:820});
  await output.locator('[data-edit-pulse]').click();
  await yamlMode.click();
  assert.match(await yaml.inputValue(), /retries: 2/);
  assert.equal((await config()).feedback.precheck,'auto');
  assert.equal((await config()).idle_before_mode,'remaining');
  await uiMode.click();
  await form.locator('[name=retries]').fill('1');
  await page.click('#pulse-cancel');
  await output.locator('[data-edit-pulse]').click();
  assert.equal(await form.locator('[name=retries]').inputValue(),'2');
  await page.click('#pulse-cancel');
  await page.click('[data-gpio-add=outputs]');
  const nextOutput = output.locator('.gpio-entry').last();
  await nextOutput.locator('[name=mode]').selectOption('pulse');
  await nextOutput.locator('[data-edit-pulse]').click();
  assert.equal(await form.locator('#pulse-feedback').isChecked(),false);
  assert.equal(await symbols.first().locator('[name=name]').inputValue(),'S');
  await form.locator('#pulse-feedback').check();
  await form.locator('[name=entity]').selectOption('panel.input_gpio107');
  await form.locator('[name=retries]').fill('11');
  assert.equal(await page.locator('#pulse-ok').isDisabled(),true);
  await form.locator('[name=retries]').fill('1');
  await yamlMode.click();
  assert.deepEqual((await config()).feedback,{entity:'panel.input_gpio107',retries:1,precheck:'always'});
  await uiMode.click();
  await form.locator('#pulse-feedback').uncheck();
  await yamlMode.click();
  assert.equal((await config()).feedback,undefined);
  await page.click('#pulse-cancel');
  await nextOutput.locator('[data-gpio-remove]').click();
  await output.locator('[name=mode]').selectOption('continuous');
  assert.equal(await outputInvert.isVisible(), true);
  assert.equal(await diag.isVisible(), false);
  assert.equal(await toggle.isDisabled(), true);
  await page.click('[data-gpio-add=inputs]');
  assert.equal(await inputEntity.last().isVisible(), false);
  assert.equal(await invert.last().isChecked(), false);
  assert.equal(await bias.last().inputValue(), 'default');
  assert.deepEqual(errors, []);
  console.log('GPIO Web levels, alignment, form/YAML sync, step references, feedback, cancel, mobile layout and reload passed');
} finally {
  await browser.close();
}
