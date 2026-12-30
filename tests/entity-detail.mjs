// Run via TestEditorBrowser against an isolated gateway, like device-info.mjs.
import chromium from '@sparticuz/chromium';
import { chromium as pw } from 'playwright';
import assert from 'node:assert/strict';

const browser = await pw.launch({args:chromium.args, executablePath:await chromium.executablePath()});
const base = process.argv[2];
try {
  const page = await browser.newPage({viewport:{width:1320,height:820}});
  page.setDefaultTimeout(7000);
  const errors = [], reads = [], changes = [], streams = [];
  page.on('pageerror', e => errors.push(e.message));
  page.on('request', req => {
    const {pathname:path, searchParams} = new URL(req.url());
    if (path === '/api/live') streams.push(searchParams.get('mode'));
    if (path.startsWith('/api/local-entities/')) reads.push([req.method(),path.split('/').pop()]);
    if (path === '/api/local-entities' && req.method() === 'PUT') changes.push(req.url());
  });
  const dialog = page.locator('dialog#entity-detail');
  const state = dialog.locator('#entity-detail-state');
  const attrs = dialog.locator('#entity-detail-attributes');
  const refresh = dialog.locator('#entity-detail-refresh');
  const close = dialog.locator('#entity-detail-close');
  const row = id => page.locator('.entity-list li').filter({has:page.getByText(id,{exact:true})});
  const open = async id => {
    const button = row(id).locator('button.entity-detail-open');
    assert.equal((await button.textContent()).trim(),'详情');
    await button.click();
    await dialog.waitFor({state:'visible'});
  };
  const expectText = (target,value) => target.filter({hasText:value}).waitFor({state:'attached'});
  const device = 'panel.device_name', wifi = 'panel.wifi_scan';
  const endpoint = id => base + '/api/local-entities/' + id;
  assert.equal((await page.request.get(endpoint(device))).status(),401);
  assert.equal((await page.request.post(base+'/api/login',{
    data:{username:'admin',password:'integration-password'}
  })).status(),200);
  const catalog = page.waitForResponse(r => r.url() === base+'/api/local-entities');
  await page.goto(base+'/#api');
  const entries = await (await catalog).json();
  assert.ok(entries.length && entries.every(e=>!('state' in e) && !('attributes' in e)));
  await page.click('#entity-tab-binary_sensor');
  await page.click('#entity-tab-text_sensor');
  assert.equal(await page.locator('.entity-list button.entity-detail-open').count(),entries.length);
  assert.deepEqual(reads,[]);
  const check = row(device).locator('input[type=checkbox]');
  const pending = !await check.isChecked();
  await check.setChecked(pending);
  const copyBox = await row(device).locator('.entity-copy').boundingBox();
  const detailBox = await row(device).locator('.entity-detail-open').boundingBox();
  assert.ok(detailBox.x >= copyBox.x + copyBox.width - 1 && Math.abs(detailBox.y-copyBox.y)<10);
  const info = await (await page.request.get(base+'/api/device-info')).json();
  await open(device);
  await expectText(state,info.display_name);
  await expectText(attrs,'hostname');
  assert.ok((await attrs.textContent()).includes(info.hostname));
  assert.deepEqual(reads,[['GET',device]]);
  // A real update should only appear on manual refresh, never via /api/live.
  const label = '<img src=x onerror=alert(1)>';
  assert.equal((await page.request.put(base+'/api/device-info',{
    data:{device_name:label,device_id:'test-room'}
  })).status(),200);
  await page.waitForTimeout(1100);
  assert.equal(reads.length,1);
  assert.ok(!(await state.textContent()).includes(label));
  await refresh.click();
  await expectText(state,label);
  await expectText(attrs,'test-room');
  assert.equal(await state.locator('img').count(),0);
  assert.deepEqual(reads,[['GET',device],['GET',device]]);
  await page.keyboard.press('Escape');
  await dialog.waitFor({state:'hidden'});
  assert.equal(await check.isChecked(),pending);

  // A failed request must leave a retry path, with no stale state from another row.
  await page.route(endpoint(wifi),route=>route.fulfill({status:503,json:{error:'模拟临时失败'}}),{times:1});
  await open(wifi);
  await expectText(dialog,'模拟临时失败');
  assert.ok(!(await dialog.textContent()).includes(label));
  await refresh.click();
  await expectText(attrs,'networks');
  await expectText(attrs,'Lobby');
  assert.ok((await attrs.textContent()).includes('Guest'));
  assert.deepEqual(reads.slice(2),[['GET',wifi],['GET',wifi]]);
  await close.click();
  await dialog.waitFor({state:'hidden'});

  // Delay one response across a close and reopen. Both cancellation and
  // ignoring late replies are valid ways to protect the next dialog.
  let release, started, done;
  const pendingReply = new Promise(resolve=>{release=resolve;});
  const intercepted = new Promise(resolve=>{started=resolve;});
  const replied = new Promise(resolve=>{done=resolve;});
  await page.route(endpoint(wifi),async route=>{
    started();
    await pendingReply;
    try {
      await route.fulfill({json:{id:wifi,type:'text_sensor',name:'Wi-Fi 扫描',
        state:'stale-response',attributes:{networks:['stale-network']},available:true}});
    } catch (e) {
      if (!route.request().failure()) errors.push(e.message);
    } finally { done(); }
  },{times:1});
  await open(wifi);
  await intercepted;
  await close.click();
  await dialog.waitFor({state:'hidden'});
  await page.setViewportSize({width:375,height:820});
  await open(device);
  await expectText(state,label);
  release();
  await replied;
  await page.waitForTimeout(150);
  assert.ok((await state.textContent()).includes(label));
  assert.ok(!(await dialog.textContent()).includes('stale-'));
  assert.ok(await dialog.evaluate(el=>el.scrollWidth<=el.clientWidth+1 && el.getBoundingClientRect().right<=innerWidth+1));
  await close.click();
  await dialog.waitFor({state:'hidden'});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth+1));
  await page.waitForTimeout(1100);
  assert.deepEqual(reads.slice(4),[['GET',wifi],['GET',device]]);
  assert.equal(await check.isChecked(),pending);
  assert.deepEqual(changes,[]);
  assert.deepEqual(streams,['connection']);
  const nextStream = async (tab, mode) => {
    const live = page.waitForRequest(base+'/api/live?mode='+mode);
    await page.goto(base+'/#'+tab);
    await live;
  };
  await nextStream('gpio','panel');
  await nextStream('api','connection');
  assert.deepEqual(streams,['connection','panel','connection']);
  assert.equal(reads.length,6);
  assert.deepEqual(errors,[]);
  console.log('Entity detail on-demand reads, refresh, nested values, errors, stale replies, mobile and exposure passed');
} finally {
  await browser.close();
}
