import {chromium as pw} from 'playwright'

import fs from 'node:fs'
import assert from 'node:assert/strict'
import http from 'node:http'
import path from 'node:path'
const dir=path.resolve('tools/offline_editor/dist'), checks=path.resolve(process.argv[2] || '.cache/offline-check')+'/'
const server=http.createServer((req,res)=>{
 const file=path.join(dir,req.url==='/'?'index.html':req.url.split('?')[0]);
 if(!file.startsWith(dir+'/') || !fs.existsSync(file)){res.writeHead(404);res.end();return}
 const csp=fs.readFileSync(dir+'/_headers','utf8').split('Content-Security-Policy: ')[1].split('\n')[0].trim()
 res.setHeader('Content-Security-Policy',csp)
 res.setHeader('Content-Type',({'html':'text/html; charset=utf-8','js':'text/javascript','wasm':'application/wasm','css':'text/css','svg':'image/svg+xml','webmanifest':'application/manifest+json'})[file.split('.').at(-1)]||'application/octet-stream')
 fs.createReadStream(file).pipe(res)
})
await new Promise(r=>server.listen(0,'127.0.0.1',r))
const url='http://127.0.0.1:'+server.address().port+'/'
const b=await pw.launch(process.env.CHROMIUM_BIN ? {executablePath:process.env.CHROMIUM_BIN} : {})
const c=await b.newContext({viewport:{width:1680,height:1000}})
const p=await c.newPage()
let errors=[]
p.setDefaultTimeout(18000)
p.on('pageerror',e=>{errors.push(e.message);if(errors.length<4)console.log("ERR",e.stack?.slice(0,320))})
p.on('console',e=>{if(e.type()==='error'&&errors.length<3){console.log('console',e.text().slice(0,130));errors.push(e.text().slice(0,80))}})
const info=async()=>p.evaluate(()=>({status:document.querySelector('#status')?.textContent.slice(0,130),dom:document.querySelector('#stage').shadowRoot?.querySelectorAll('[data-uid]').length,warn:Offline.warning(),m:Offline.metrics().slice(-3)}))
const settle=()=>p.evaluate(()=>new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r))))
try{
const t=Date.now()
await p.goto(url)
await p.waitForFunction(()=>typeof mountedEdit!=="undefined"&&mountedEdit)
console.log('init',Date.now()-t)
assert.deepEqual(await p.evaluate(()=>[stage.clientWidth,stage.clientHeight]),[1280,800])
await p.screenshot({path:checks+'guide.png'})
await p.check('#offNoMore');await p.click('#offGo')
await p.evaluate(e=>OfflineSources.importSnapshot(e),JSON.parse(fs.readFileSync(checks+'mock.json')))
await p.waitForTimeout(200)
const zip=fs.readFileSync(checks+'fixture.zip')
await p.evaluate(n=>window.zipData=new Uint8Array(n),zip.length)
for(let i=0;i<zip.length;i+=1<<20)await p.evaluate(({i,b})=>window.zipData.set(Uint8Array.from(atob(b),c=>c.charCodeAt(0)),i),{i,b:zip.subarray(i,i+(1<<20)).toString('base64')})
let start=Date.now()
await p.evaluate(()=>OfflineProjects.importProject(new File([window.zipData],'full.zip')))
await p.waitForFunction(()=>mountedEdit?.doc===doc&&doc.children.length>0)
await settle()
console.log('mounted',Date.now()-start)
const count=await p.evaluate(()=>entries().length)
await p.screenshot({path:checks+'main.png'})
console.log('layout',await p.evaluate(()=>[entries().length, Object.keys(resourceManifest).length, Object.keys(mountedEdit.frame.resolved).length, mountedEdit.bindingErrors.size]))
await p.evaluate(()=>OfflineSources.stop())
await p.waitForTimeout(400)
await p.waitForFunction(()=>!editFlight)
const fixture=await p.evaluate(async()=>{
 await render(seq)
 const computed=OfflineActions.validate((await OfflineProjects.load()).automation,(await OfflineProjects.load()).gestures,Offline.canvas()).computed
 return JSON.stringify({doc,frame:mountedEdit.frame,states:OfflineSources.snapshot(),computed})
})
fs.writeFileSync(checks+'actual.json',fixture)
console.log('edit metrics',await p.evaluate(async()=>{
 const n=entries().find(({n})=>n.type==='label'&&root.getElementById(n.id)&&typeof cfg(n).x==='number').n;
 const orig=n.yaml, config=cfg(n), samples=[];
 for (let i=0;i<13;i++) {
 const t=performance.now()
 n.yaml=i===12?orig:Y.dump({...config,x:config.x+i+1})
 await render(++seq)
 await new Promise(r=>requestAnimationFrame(()=>requestAnimationFrame(r)))
 samples.push(Math.round(performance.now()-t))
 if (mountedEdit.token!==seq)throw Error("edit failed");
 }
 return samples
}))
start=Date.now()
await p.evaluate(()=>$('preview').click())
await p.waitForFunction(()=>preview?.draft&&root.querySelector('[data-uid]'))
await settle()
console.log("live",Date.now()-start,(await info()).dom)
assert.equal((await info()).dom,count)
await p.waitForTimeout(900)
await p.screenshot({path:checks+'live.png'})
await p.click('#previewTheme');await p.waitForFunction(()=>preview.theme==='dark')
await p.click('#previewDevices')
assert.match(await p.textContent('#offlineNote'),/实时连接/)
console.log("theme changed and unconnected device guard OK")
await p.click('#preview')
await p.waitForFunction(()=>!live && mountedEdit && !editFlight)
await p.click('#canvasSize');await p.click('#offSwap');await p.click('#offApply')
await p.waitForFunction(()=>!document.querySelector('#offCanvas').open && !editFlight)
assert.deepEqual(await p.evaluate(async()=>[stage.clientWidth,stage.clientHeight,(await OfflineProjects.load()).canvas,JSON.parse(await (await OfflineProjects.exportProject(false)).text()).canvas]),[800,1280,{width:800,height:1280},undefined])
await p.click('#preview')
await p.waitForFunction(()=>preview?.draft&&root.querySelector('[data-uid]'))
assert.deepEqual(await p.evaluate(()=>[stage.clientWidth,stage.clientHeight]),[800,1280])
await p.click('#preview')
await p.waitForFunction(()=>!live && mountedEdit && !editFlight)
console.log('portrait canvas OK')
await p.evaluate(async()=>{const z=await OfflineProjects.exportProject(true);await OfflineProjects.importProject(new File([z],"roundtrip.zip"))})
await p.waitForFunction(()=>!editFlight&&mountedEdit?.doc===doc)
assert.deepEqual(await p.evaluate(()=>[stage.clientWidth,stage.clientHeight,entries().length]),[800,1280,count])
console.log('ZIP round trip OK')
await p.evaluate(()=>navigator.serviceWorker.ready.then(()=>true))
await c.setOffline(true)
await p.reload()
await p.waitForFunction(()=>typeof mountedEdit!=="undefined" && mountedEdit)
assert.deepEqual(await p.evaluate(()=>[stage.clientWidth,stage.clientHeight,entries().length,$('offlineGuide').open]),[800,1280,count,false])
await p.click('#offlineHelp')
await p.uncheck('#offNoMore')
await p.click('#offGo')
await p.click('#canvasSize')
await p.click('#offDefault')
await p.click('#offApply')
await p.waitForFunction(()=>!$('offCanvas').open && stage.clientWidth===1280 && !editFlight)
assert.equal(errors.length,0)
console.log('offline reload, guide, reset OK')
}catch(e){console.log('FAILED',e.stack?.slice(0,440),await info().catch(()=>null));process.exitCode=1}
finally{await b.close();server.close()}
