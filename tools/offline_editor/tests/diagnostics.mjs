// Uses an isolated browser profile. No HA request or real credential.
import {chromium} from "playwright";
import assert from "node:assert/strict";
import {fileURLToPath} from "node:url";
const root = fileURLToPath(new URL("../../../", import.meta.url));
const browser = await chromium.launch(process.env.CHROMIUM_BIN ? {executablePath:process.env.CHROMIUM_BIN} : {});
try {
  const page = await browser.newPage();
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  await page.route("**/*", r => r.fulfill({contentType:"text/html",body:'<!doctype html><meta charset="utf-8"><body></body>'}));
  await page.goto("https://example.invalid/");
  await page.addStyleTag({path:root+"backend/web/workspace.css"});
  for (const file of ["diagnostics", "sources"]) {
    await page.addStyleTag({path:root+"tools/offline_editor/src/"+file+".css"});
    await page.addScriptTag({path:root+"tools/offline_editor/src/"+file+".js"});
  }
  await page.evaluate(async () => {
    await OfflineSources.init(()=>{});
    Object.defineProperty(navigator, "permissions", {value: {query:async () => ({state: window.permission ?? "granted"})}});
    Object.defineProperty(navigator, "onLine", {get:() => !window.airplaneMode});
    window.failed = (stage="connect", url="wss://192.168.1.2:8123/api/websocket", retry=true) =>
      OfflineDiagnostics.fail({stage,url,retry,message:"supersecret"});
    failed();
  });
  const modal = page.locator("#offlineDiagnostics");
  assert.match(await modal.innerText(), /WSS 握手会失败/);
  assert.match(await modal.innerText(), /无痕窗口.*广告拦截插件.*仅为本站/);
  assert.doesNotMatch(await modal.innerText(), /supersecret/);
  await modal.locator(".primary").click();
  assert.equal(await page.evaluate(()=>document.activeElement.id),"os-url");
  await page.evaluate(()=>failed());
  assert.equal(await modal.isVisible(),false);
  await page.evaluate(()=>OfflineDiagnostics.open());
  await page.keyboard.press("Escape");
  assert.equal(await page.locator("#offlineSources").isVisible(),true);
  await page.evaluate(()=>{ OfflineDiagnostics.reset(); failed("auth"); });
  assert.match(await modal.innerText(), /拒绝了认证/);
  assert.doesNotMatch(await modal.innerText(), /广告拦截/);
  await modal.locator(".primary").click();
  assert.equal(await page.evaluate(()=>document.activeElement.id),"os-token");
  await page.evaluate(()=>{ OfflineDiagnostics.reset(); window.permission="denied"; failed("connect","ws://homeassistant.local:8123"); });
  assert.match(await modal.innerText(), /请允许访问本地网络/);
  assert.doesNotMatch(await modal.innerText(), /广告拦截/);
  await page.evaluate(()=>{ OfflineDiagnostics.reset(); window.airplaneMode=true; failed("timeout"); });
  assert.match(await modal.innerText(), /浏览器当前处于离线/);
  await page.evaluate(()=>{ OfflineDiagnostics.reset(); failed("autoCredential", undefined, false); });
  assert.match(await modal.innerText(), /无法自动恢复连接/);
  assert.doesNotMatch(await modal.innerText(), /正在自动重连|广告拦截/);
  await modal.locator(".primary").click();
  assert.equal(await page.evaluate(()=>document.activeElement.id),"os-token");
  await page.evaluate(()=>{ window.permission="granted"; window.airplaneMode=false; OfflineDiagnostics.reset(); failed("address","ws://user:secret@ha:8123/?token=secret"); });
  assert.doesNotMatch(await modal.innerText(), /secret/);
  await page.evaluate(()=>{
    for(const stage of ["permission","handshake","timeout","credential","subscribe","sync","protocol","heartbeat","lost"]) {
      OfflineDiagnostics.reset(); failed(stage);
      if(!OfflineDiagnostics.showing()) throw Error("Missing diagnostics "+stage);
      const hints=document.querySelector("#od-steps").textContent;
      if (["handshake","timeout","heartbeat","lost"].includes(stage) && !hints.includes("广告拦截")) throw Error("Missing extension advice "+stage);
      if (stage==="credential" && !/手动恢复连接.*自动恢复连接/.test(hints)) throw Error("Missing recovery advice");
    }
    OfflineDiagnostics.reset(); OfflineSources.stop();
  });
  assert.equal(await page.evaluate(()=>OfflineDiagnostics.available()),false);
  assert.deepEqual(errors,[]);
  console.log("Connection diagnostics, redaction, permission, navigation and reconnect suppression OK");
} finally {
  await browser.close();
}
