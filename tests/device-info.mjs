// Run via TestEditorBrowser with a private gateway and Chromium.
import chromium from '@sparticuz/chromium';
import { chromium as pw } from 'playwright';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';

const browser = await pw.launch({args: chromium.args, executablePath: await chromium.executablePath()});
const base=process.argv[2];
try {
  const context = await browser.newContext({viewport:{width:1440,height:900}});
  context.setDefaultTimeout(7000);
  const errors=[];
  context.on('page', page=>page.on('pageerror',err=>errors.push(err.message)));
  const admin = await context.newPage();
  assert.equal((await context.request.post(base+'/api/login',{data:{username:'admin',password:'integration-password'}})).status(),200);
  await admin.goto(base+'/#system');
  const form=admin.locator('#device-info');
  const input=form.locator('input[name=device_name]');
  const id=form.locator('input[name=device_id]');
  const save=form.locator('button[type=submit]');
  const editor=await context.newPage();
  await editor.goto(base+'/editor');
  await editor.waitForSelector('#rev:not(:empty)');
  assert.equal(await editor.title(),'布局编辑器 · ROCK 3C');
  const label='2F 主卧 <灯> & "窗"';
  await input.fill(label);
  await id.fill('bad_id');
  await save.click();
  assert.equal(await id.evaluate(e=>e.validity.valid),false);
  await id.fill('bedroom-2f');
  admin.once('dialog',d=>d.dismiss());
  await save.click();
  assert.equal(await admin.title(),'设备管理 · ROCK 3C LVGL HMI');
  async function apply(name) {
    admin.once('dialog',d=>d.accept());
    const response=admin.waitForResponse(r=>r.url().endsWith('/api/device-info') && r.request().method()==='PUT');
    await save.click();
    assert.equal((await response).status(),200);
    await editor.waitForFunction(n=>document.querySelector('#editorDevice').textContent===n,name);
    assert.equal(await editor.title(),'布局编辑器 · '+(name || 'ROCK 3C'));
    assert.equal(await editor.locator('#screenDevice').textContent(),name || 'ROCK 3C');
    assert.equal(await admin.title(),'设备管理 · '+(name || 'ROCK 3C LVGL HMI'));
  }
  await apply(label);
  const login=await browser.newPage();
  await login.goto(base+'/login');
  assert.equal(await login.title(),'登录 · '+label);
  assert.equal(await login.locator('.brand span:last-child').textContent(),label);
  await login.close();
  await admin.goto(base+'/#overview');
  await admin.locator('#summary').getByText(label,{exact:true}).waitFor();
  await admin.goto(base+'/#api');
  await admin.waitForFunction(()=>document.querySelector('#native-name').textContent==='bedroom-2f');
  assert.equal(await admin.locator('#native-friendly-name').textContent(),label);
  await editor.reload();
  await editor.waitForSelector('#rev:not(:empty)');
  assert.equal(await editor.title(),'布局编辑器 · '+label);
  const download=editor.waitForEvent('download');
  await editor.click('#export');
  const file=await download;
  assert.match(file.suggestedFilename(),/^bedroom-2f-r\d+\.json$/);
  const payload=await readFile(await file.path(),'utf8');
  assert.ok(!payload.includes('bedroom-2f')&&!payload.includes('2F 主卧'));
  await admin.goto(base+'/#system');
  await admin.setViewportSize({width:375,height:820});
  await editor.setViewportSize({width:1280,height:800});
  await input.fill('房'.repeat(30));
  await id.fill('a'.repeat(31));
  await apply('房'.repeat(30));
  for(const page of [admin,editor])assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),'page overflow '+page.url());
  await input.fill('');
  await id.fill('');
  await apply('');
  assert.deepEqual(errors,[]);
  console.log('Device info, live editor labels, export, login, API, mobile and reset passed');
} finally {
  await browser.close();
}
