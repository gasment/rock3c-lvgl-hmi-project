import {chromium as pw} from 'playwright'

import fs from 'node:fs'
import assert from 'node:assert/strict'
import http from 'node:http'
import path from 'node:path'
const dir=path.resolve('tools/offline_editor/dist')
const server=http.createServer((req,res)=>{
 const file=path.join(dir,req.url==='/'?'index.html':req.url.split('?')[0]);
 if(!file.startsWith(dir+path.sep) || !fs.existsSync(file)){res.writeHead(404);res.end();return}
 const csp=fs.readFileSync(dir+'/_headers','utf8').split('Content-Security-Policy: ')[1].split('\n')[0].trim()
 res.setHeader('Content-Security-Policy',csp)
 res.setHeader('Content-Type',({'html':'text/html; charset=utf-8','js':'text/javascript','wasm':'application/wasm','css':'text/css','svg':'image/svg+xml','webmanifest':'application/manifest+json'})[file.split('.').at(-1)]||'application/octet-stream')
 fs.createReadStream(file).pipe(res)
})
await new Promise(r=>server.listen(0,'127.0.0.1',r))
const url='http://127.0.0.1:'+server.address().port+'/'
import os from 'node:os'
const profile=fs.mkdtempSync(path.join(os.tmpdir(),'offline-auto-test-'))
const options=process.env.CHROMIUM_BIN ? {executablePath:process.env.CHROMIUM_BIN} : {}
let c,p
const errors=[], prompts=[]
async function start(){
 c=await pw.launchPersistentContext(profile,{...options,viewport:{width:1366,height:900}})
 p=c.pages()[0]||await c.newPage()
 p.setDefaultTimeout(9000)
 p.on('pageerror',e=>errors.push(String(e)))
 p.on('dialog',async d=>{prompts.push(d.message());await d.accept()})
 await p.addInitScript(()=>{
   window.calls=[]
 window.WebSocket=class{
   constructor(){window.socket=this;queueMicrotask(()=>{this.onopen();this.recv({type:'auth_required'})})}
   recv(msg){this.onmessage({data:JSON.stringify(msg)})}
   close(){}
   send(data){
     const {type,id,entity_ids,subscription,access_token}=JSON.parse(data)
     calls.push({type,id,entity_ids,subscription})
     if(type==='auth')return this.recv({type:access_token==='valid'&&!sessionStorage.revoked?'auth_ok':'auth_invalid'})
     this.recv({id,type:'result',success:true})
     if(type==='subscribe_entities'){
       this.sub=id
       const keys=entity_ids??['sensor.a','sensor.b','sensor.selector','sensor.extra']
       const a=Object.fromEntries(keys.map(k=>[k,{s:k==='sensor.selector'?(this.pick||'a'):'7',lc:1700000000,a:{val:10}}]))
       this.recv({type:'event',id,event:{a}})
     }
   }
   patch(id,add){if(id==='sensor.selector')this.pick=add.s;this.recv({type:'event',id:this.sub,event:{c:{[id]:{'+':add}}}})}
 }
 })
 await p.goto(url)
 await p.waitForFunction(()=>typeof mountedEdit!=="undefined"&&mountedEdit)
}
const connected=()=>p.waitForFunction(()=>OfflineSources.connected())
const controls=async()=>{
 await p.click('#sources')
 await p.click('#os-live')
}
const saved=()=>p.evaluate(async()=>{
 const db=await new Promise(resolve=>{const req=indexedDB.open('rock3c-offline-sources-v1');req.onsuccess=()=>resolve(req.result)})
 const tx=db.transaction('info'),read=k=>new Promise(resolve=>{const r=tx.objectStore('info').get(k);r.onsuccess=()=>resolve(r.result)})
 const [vault,startup,config]=await Promise.all(['vault','startup','config'].map(read))
 db.close()
 return [vault?.key?.extractable,!!vault?.salt,!!startup,JSON.stringify({vault,config}).includes('"valid"')]
})
const connect=async()=>{
 const previous=await p.evaluate(()=>calls.filter(x=>x.type==='auth').length)
 await p.click('#os-connect')
 await p.waitForFunction(n=>calls.filter(x=>x.type==='auth').length>n,previous)
 await connected()
 await p.waitForSelector('#os-forget:not([hidden])',{state:'attached'})
}
const restart=async()=>{await c.close();await start()}
try{
 await start()
 await p.check('#offNoMore')
 await p.click('#offGo')
 await p.evaluate(async()=>{
 const config={version:1,layout:{version:4,css:'',children:[{id:'label_demo',uid:'abc1',type:'label',yaml:'name: Demo\nx: 10\ny: 10\nwidth: 110\nheight: 40\ntext: |\n  [[[ const key=states["sensor.selector"]?.state; return key ? (states["sensor." + key]?.attributes?.val ?? "-") : "-"; ]]]\n'}]}}
 await OfflineProjects.importProject(new File([JSON.stringify(config)],'live.json'))
})

 await p.waitForFunction(()=>root.getElementById('label_demo'))
 await controls()
 await p.fill('#os-url','ws://ha.invalid:8123')
 await p.check('#os-saveToken')
 await p.fill('#os-token','valid')
 await p.fill('#os-key','passphrase')
 await connect()
 assert.deepEqual(await saved(),[undefined,true,false,false])
 await restart()
 assert.deepEqual(await p.evaluate(()=>calls),[])
 await controls()
 assert.equal(await p.inputValue('#os-unlockMode'),'manual')
 await p.selectOption('#os-unlockMode','auto')
 await p.fill('#os-key','passphrase')
 await connect()
 assert.match(prompts.at(-1),/每次启动/)
 assert.deepEqual(await saved(),[false,false,true,false])
 await p.click('#os-close')
 assert.ok(await p.evaluate(()=>OfflineSources.connected()))
 console.log("Manual credentials, migration, endpoint confirmation and non-extractable key OK")
 const n=prompts.length
 await restart()
 await connected()
 await p.waitForFunction(()=>root.getElementById('label_demo')?.textContent.includes('10'))
 assert.equal(prompts.length,n)
 assert.equal(await p.evaluate(()=>calls.filter(x=>x.type==='auth').length),1)
 assert.equal(await p.evaluate(()=>calls.some(x=>x.type==='call_service')),false)
 await p.reload()
 await connected()
 await p.waitForFunction(()=>root.getElementById('label_demo')?.textContent.includes('10'))
 await p.click('#preview')
 await p.waitForFunction(()=>preview?.draft)
 assert.equal(await p.isChecked('#previewDevices'),false)
 await p.click('#preview')
 console.log("Browser restart, page reload, project subscription and device guard OK")
 await controls()
 await p.click('#os-disconnect')
 await p.waitForSelector('#os-notice:has-text("已断开")')
 assert.deepEqual(await saved(),[false,false,false,false])
 await restart()
 assert.deepEqual(await p.evaluate(()=>calls),[])
 await controls()
 assert.match(await p.textContent('#os-restoreHint'),/已暂停/)
 await p.fill('#os-url','ws://other.invalid')
 await p.click('#os-connect')
 await p.waitForSelector('#offlineDiagnostics[open]')
 assert.deepEqual(await p.evaluate(()=>calls),[])
 await p.click('#offlineDiagnostics .primary')
 await p.fill('#os-url','ws://ha.invalid:8123')
 await connect()
 assert.deepEqual(await saved(),[false,false,true,false])
 await p.click('#os-live')
 await p.selectOption('#os-unlockMode','manual')
 await p.fill('#os-key','passphrase2')
 await connect()
 assert.deepEqual(await saved(),[undefined,true,false,false])
 await restart()
 assert.deepEqual(await p.evaluate(()=>calls),[])
 await controls()
 await p.fill('#os-key','passphrase2')
 await connect()
 await p.click('#os-live')
 await p.click('#os-forget')
 assert.deepEqual(await saved(),[undefined,false,false,false])
 console.log("Disconnect persisted, endpoint mismatch blocked, manual recovery and deletion OK")
 await p.check('#os-saveToken')
 await p.selectOption('#os-unlockMode','auto')
 await p.fill('#os-token','valid')
 await connect()
 await p.evaluate(()=>{sessionStorage.revoked='1'})
 await p.reload()
 await p.waitForSelector('#offlineDiagnostics[open]')
 assert.match(await p.textContent('#od-title'),/认证/)
 assert.deepEqual(await saved(),[false,false,false,false])
 assert.equal(await p.evaluate(()=>OfflineSources.status().mode),'snapshot')
 await p.evaluate(()=>{delete sessionStorage.revoked})
 await p.click('#offlineDiagnostics .primary')
 await connect()
 await p.evaluate(async()=>{
   const db=await new Promise(resolve=>{const req=indexedDB.open('rock3c-offline-sources-v1');req.onsuccess=()=>resolve(req.result)})
   const tx=db.transaction('info','readwrite'),store=tx.objectStore('info')
   const r=store.get('vault')
   r.onsuccess=()=>store.put({...r.result,bytes:new ArrayBuffer(0)},'vault')
   await new Promise(resolve=>{tx.oncomplete=resolve})
   db.close()
 })
 await p.reload()
 await p.waitForSelector('#offlineDiagnostics[open]')
 assert.match(await p.textContent('#od-title'),/无法自动恢复连接/)
 assert.deepEqual(await p.evaluate(()=>calls),[])
 assert.deepEqual(await saved(),[false,false,false,false])
 assert.deepEqual(errors,[])
 console.log("Auth rejection and invalid local credential pause startup, no plaintext fallback OK")
} finally {
 await c?.close()
 server.close()
 fs.rmSync(profile,{force:true,recursive:true})
}
