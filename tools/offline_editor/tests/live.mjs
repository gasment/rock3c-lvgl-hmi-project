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
const b=await pw.launch(process.env.CHROMIUM_BIN ? {executablePath:process.env.CHROMIUM_BIN} : {})
const c=await b.newContext({viewport:{width:1680,height:1000}})
const p=await c.newPage()
let errors=[]
p.setDefaultTimeout(18000)
p.on('pageerror',e=>{errors.push(e.message);if(errors.length<4)console.log("ERR",e.stack?.slice(0,320))})
p.on('console',e=>{if(e.type()==='error'&&errors.length<3){console.log('console',e.text().slice(0,130));errors.push(e.text().slice(0,80))}})
const info=async()=>p.evaluate(()=>({status:document.querySelector('#status')?.textContent.slice(0,130),dom:document.querySelector('#stage').shadowRoot?.querySelectorAll('[data-uid]').length,warn:Offline.warning(),m:Offline.metrics().slice(-3)}))
try{
const t=Date.now()
await p.goto(url)
await p.waitForFunction(()=>typeof mountedEdit!=="undefined"&&mountedEdit)
console.log('init',Date.now()-t)
assert.deepEqual(await p.evaluate(()=>[stage.clientWidth,stage.clientHeight]),[1280,800])
await p.click('#offGo')
await p.evaluate(()=>{
 window.calls=[]
 window.WebSocket=class{
   constructor(){window.socket=this;queueMicrotask(()=>{this.onopen();this.recv({type:'auth_required'})})}
   recv(msg){this.onmessage({data:JSON.stringify(msg)})}
   close(){}
   send(data){
     const {type,id,entity_ids,subscription,access_token}=JSON.parse(data)
     calls.push({type,id,entity_ids,subscription})
     if(type==='auth')return this.recv({type:access_token==='valid'?'auth_ok':'auth_invalid'})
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
await p.click('#sources')
await p.click('#os-live')
await p.fill('#os-url','https://ha.invalid')
await p.fill('#os-token','invalid')
await p.click('#os-connect')
await p.waitForSelector('#offlineDiagnostics[open]')
assert.match(await p.textContent('#od-title'),/认证/)
await p.click('#offlineDiagnostics .primary')
await p.fill('#os-token','valid')
await p.click('#os-connect')
await p.waitForFunction(()=>OfflineSources.connected())
assert.equal(await p.evaluate(()=>calls.filter(x=>x.type==='subscribe_entities').length),0)
await p.click('#os-close')
await p.evaluate(async()=>{
 const config={version:1,layout:{version:4,css:'',children:[{id:'label_demo',uid:'abc1',type:'label',yaml:'name: Demo\nx: 10\ny: 10\nwidth: 110\nheight: 40\ntext: |\n  [[[ const key=states["sensor.selector"]?.state; return key ? (states["sensor." + key]?.attributes?.val ?? "-") : "-"; ]]]\n'}]}}
 await OfflineProjects.importProject(new File([JSON.stringify(config)],'live.json'))
})
await p.waitForFunction(()=>root.getElementById('label_demo')?.textContent.includes('10'),null,{timeout:5000})
console.log("first",await p.evaluate(()=>calls.map(c=>c.entity_ids??c.type)))
await p.evaluate(()=>socket.patch('sensor.a',{a:{val:23},lu:1700000001}))
await p.waitForFunction(()=>root.getElementById('label_demo').textContent.includes('23'))
await p.click('#preview')
await p.waitForFunction(()=>preview?.draft)
await p.evaluate(()=>socket.patch('sensor.selector',{s:'b',lc:1700000010}))
await p.waitForFunction(()=>calls.filter(x=>x.type==='subscribe_entities').at(-1).entity_ids.includes('sensor.b'))
await p.waitForFunction(()=>!!OfflineSources.snapshot()['sensor.b'])
await p.evaluate(()=>socket.patch('sensor.b',{a:{val:45},lu:1700000012}))
await p.waitForFunction(()=>root.getElementById('label_demo').textContent.includes('45'),null,{timeout:3000})
assert.equal(await p.evaluate(()=>calls.some(c=>c.type==='get_states'||c.type==='subscribe_events')),false)
assert.equal(await p.evaluate(()=>!!OfflineSources.snapshot()['sensor.a']),false)
assert.deepEqual(await p.evaluate(()=>calls.filter(c=>c.type==='subscribe_entities').at(-1).entity_ids),['sensor.b','sensor.selector'])
await p.evaluate(()=>{window.oldSocket=socket;socket.onclose()})
await p.waitForSelector('#offlineDiagnostics[open]')
assert.equal(await p.evaluate(()=>OfflineSources.snapshot()['sensor.b'].attributes.val),45)
await p.waitForFunction(()=>socket!==oldSocket && OfflineSources.connected())
await p.waitForFunction(()=>OfflineSources.snapshot()['sensor.selector']?.state==='a' && !!OfflineSources.snapshot()['sensor.a'])
assert.equal(await p.evaluate(()=>OfflineDiagnostics.showing()),false)
await p.evaluate(()=>{oldSocket.patch('sensor.b',{a:{val:55},lu:1700000015});socket.patch('sensor.a',{a:{val:65},lu:1700000016})})
await p.waitForFunction(()=>root.getElementById('label_demo').textContent.includes('65'))
assert.equal(await p.evaluate(()=>!!OfflineSources.snapshot()['sensor.b']),false)
assert.equal(errors.length,0)
console.log('OK',await p.evaluate(()=>calls.map(c=>c.entity_ids??c.type)))
}catch(e){console.log('FAILED',e.message.slice(0,220),await info(),await p.evaluate(()=>calls.map(c=>c.entity_ids??c.type)));process.exitCode=1}
finally{await b.close();server.close()}
