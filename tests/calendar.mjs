// Run from the repository root with the same Chromium dependencies as gpio.mjs.
import chromium from '@sparticuz/chromium';
import { chromium as pw } from 'playwright';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const browser = await pw.launch({args: chromium.args, executablePath: await chromium.executablePath()});
try {
  const page = await browser.newPage({viewport:{width:1280,height:800}});
  const errors = [], tests = [], saves = [];
  let reads = 0;
  page.on('pageerror', error => errors.push(error.message));
  page.setDefaultTimeout(5000);
  const form = page.locator('#calendar-sensor-form');
  const field = name => form.locator('[name="' + name + '"]');
  const check = async (id, text) => page.waitForFunction(([id,text]) =>
    document.getElementById('calendar-' + id).textContent.includes(text), [id,text]);
  // TestEditorBrowser supplies an isolated gateway. Test neither depends on nor
  // contacts an external provider. Invalid mappings fail before network I/O.
  if (process.argv[2]) {
    const base = process.argv[2];
    assert.equal((await page.request.post(base+'/api/login',{data:{username:'admin',password:'integration-password'}})).status(),200);
    await page.goto(base + '/#sensors');
    await check('state','可用');
    await check('lunar','年 · ');
    await check('holiday','未知');
    await field('source').selectOption('api');
    await field('url').fill('https://example.invalid/{date}');
    await field('map_lunar_month').fill('data.[0].bad');
    await page.click('#calendar-test');
    await check('notice','映射');
    await field('source').selectOption('local');
    await field('enabled').uncheck();
    await page.click('#calendar-save');
    await check('state','已禁用');
    await page.reload();
    await check('state','已禁用');
    await field('enabled').check();
    await page.click('#calendar-save');
    await check('state','可用');
    await check('lunar','年 · ');
    assert.deepEqual(errors,[]);
    console.log('Calendar Web OK · gateway, local data, mapping validation, disable, reload, enable');
  } else {
    const config = {enabled:true,source:'local',fallback:true,api:{method:'GET',url:'',headers:{},mapping:{}}};
    const attributes = {source:'local',lunar_text:'丙午马年 · 十月十四 · 小雪',is_holiday:null,is_workday:null};
    const status = {available:true,date:'2026-11-22',attributes,cached:true,updated_at:'2026-11-22T00:00:01+08:00'};
    const mock = {config,status};
    await page.addInitScript(() => { window.EventSource = class {}; });
    await page.route('**/*', async route => {
      const req = route.request();
      const path = new URL(req.url()).pathname;
      if (path === '/' || /\.(css|js)$/.test(path)) {
        const name = path === '/' ? 'admin.html' : path.split('/').pop();
        const type = name.endsWith('.js') ? 'text/javascript' : name.endsWith('.css') ? 'text/css' : 'text/html';
        return route.fulfill({contentType:type + ';charset=utf-8',body:await readFile('backend/web/' + name)});
      }
      if (path === '/api/sensors/calendar/test') {
        const draft = req.postDataJSON();
        tests.push(draft);
        return route.fulfill({json:{preview:{message:'<b>test</b>'},attributes:{...attributes,is_holiday:false},
          error: draft.api.mapping.festival === 'wrong' ? '找不到字段' : ''}});
      }
      if (path === '/api/sensors/calendar') {
        if (req.method() === 'PUT') {
          const draft = req.postDataJSON();
          saves.push(draft);
          Object.assign(config, draft);
          if (draft.api) {
            Object.assign(config.api, {url:'********',headers:{Authorization:'********'},body:'********'});
            Object.assign(attributes, {source:'api',is_holiday:false,is_workday:true});
            status.cached = false;
          }
        } else reads++;
        return route.fulfill({json:mock});
      }
      const diagnostic = Object.fromEntries(['temperature','humidity','light','radar'].map(name=>[name,{samples:0}]));
      return route.fulfill({json:path.endsWith('/diagnostics') ? diagnostic : {config:{source:'disabled'}}});
    });
    await page.goto('http://hmi.test/#sensors');
    await check('lunar', attributes.lunar_text);
    await check('holiday','未知');
    await check('origin','当天缓存');
    assert.ok(await page.isHidden('#calendar-api-options'));
    await field('source').selectOption('api');
    assert.ok(await page.isHidden('#calendar-body-field'));
    await field('url').fill('https://example.com/{year}/{month}/{day}');
    await field('method').selectOption('POST');
    await field('body').fill('{"date":"{date}"}');
    await field('headers').fill('not JSON');
    await page.click('#calendar-test');
    await check('notice','JSON 对象');
    assert.equal(tests.length,0);
    await field('headers').fill('{"Authorization":"Bearer test"}');
    await field('map_festival').fill('wrong');
    await page.click('#calendar-test');
    await check('notice','找不到字段');
    await check('raw','<b>test</b>');
    assert.equal(await page.locator('#calendar-raw b').count(),0);
    await field('map_festival').fill('data.days[0].name');
    await field('retries').fill('0');
    await page.click('#calendar-test');
    await check('notice','测试成功');
    await check('mapped','"is_holiday": false');
    assert.equal(saves.length,0);
    assert.deepEqual(tests.at(-1).api.mapping,{festival:'data.days[0].name'});
    assert.equal(tests.at(-1).api.retries,0);
    attributes.lunar_text = '已重新获取';
    await page.click('#calendar-refresh');
    await check('lunar','已重新获取');
    assert.ok(reads>=2);
    assert.equal(await field('body').inputValue(),'{"date":"{date}"}');
    await page.click('#calendar-save');
    await check('notice','已保存并应用');
    await check('workday','是');
    await check('holiday','否');
    assert.equal(await field('url').inputValue(),'********');
    assert.equal(await field('body').inputValue(),'********');
    assert.equal(JSON.parse(await field('headers').inputValue()).Authorization,'********');
    await field('timeout_ms').fill('6000');
    await page.click('#calendar-save');
    await check('notice','已保存并应用');
    assert.equal(saves.at(-1).api.url,'********');
    assert.equal(saves.at(-1).api.timeout_ms,6000);
    status.error = '缓存写入失败';
    await page.click('#calendar-refresh');
    await check('failure',status.error);
    await check('state','可用');
    attributes.source = 'local';
    status.error = '请求超时';
    await page.click('#calendar-refresh');
    await check('state','已回退');
    await page.setViewportSize({width:375,height:800});
    await page.click('#calendar-details summary');
    assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
    await field('enabled').uncheck();
    await page.click('#calendar-save');
    await check('state','已禁用');
    assert.ok(!Object.hasOwn(saves.at(-1),'api'));
    await field('enabled').check();
    await field('source').selectOption('local');
    await page.click('#calendar-save');
    await check('notice','已保存并应用');
    assert.equal(saves.at(-1).source,'local');
    assert.ok(!Object.hasOwn(saves.at(-1),'api'));
    assert.deepEqual(errors,[]);
    console.log('Calendar Web OK · local, API draft, mapping, test, redaction, refresh, mobile, disable');
  }
} finally {await browser.close();}
