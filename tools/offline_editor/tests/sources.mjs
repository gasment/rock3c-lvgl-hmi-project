// Run with Playwright and Chromium installed. No live WebSocket or HA access.
import {chromium as pw} from 'playwright'
import assert from 'node:assert/strict'
import {fileURLToPath} from 'node:url'
const project = fileURLToPath(new URL('../../../', import.meta.url))
const b = await pw.launch(process.env.CHROMIUM_BIN ? {executablePath:process.env.CHROMIUM_BIN} : {})
try{
 const p=await b.newPage({viewport:{width:1366,height:900}})
 p.setDefaultTimeout(3500)
 let errors=[]
 p.on('console',consoleMessage=>{if(consoleMessage.type()==='error')errors.push(consoleMessage.text())})
 p.on('pageerror',e=>errors.push(String(e)))
 p.on('dialog',async d=>await d.accept())
 await p.route("**/*",route=>route.fulfill({contentType:'text/html',body:'<!doctype html><meta charset="utf-8"><body></body>'}))
 const setups=async()=>{
   await p.goto('https://local.invalid')
   await p.addStyleTag({path:project+'backend/web/workspace.css'})
   await p.addStyleTag({path:project+'tools/offline_editor/src/sources.css'})
   for(const name of ['diagnostics','ha-delta','subscriptions','sources'])
     await p.addScriptTag({path:project+'tools/offline_editor/src/'+name+'.js'})
   await p.evaluate(async()=>{
     window.traces=[]
     window.events=[]
     window.tokenSample = 'secret-test-012345'
     window.WebSocket=class FakeSocket{
      constructor(url){
       window.ws=this
       traces.push(url)
       this.recv({type:'auth_required'})
      }
      recv(data){setTimeout(()=>this.onmessage({data: JSON.stringify(data)}),1)}
      reply(id,result){this.recv({id,type:'result',success:true,result})}
      close(){setTimeout(()=>this.onclose(),0)}
      send(line){
       const request=JSON.parse(line)
       traces.push(request)
       if(request.type==='auth') return this.recv({type: request.access_token===tokenSample?'auth_ok':'auth_invalid'})
       if(request.type==='get_states'){
        this.event("switch.demo","on")
        this.reply(request.id,[{entity_id:"switch.demo",state:"off",attributes:{friendly_name:"电器名称"}},{entity_id:"camera.demo",state:"ok",attributes:{access_token:tokenSample,entity_picture:"/camera?token=abc"}}])
       } else this.reply(request.id,undefined)
      }
      event(id,state){this.recv({type:"event",id:1,event:{event_type:"state_changed",data:{entity_id:id,new_state:state==null?null:{entity_id:id,state,attributes:{friendly_name:'新状态'}}}}})}
     }
     await OfflineSources.init(d=>events.push(d))
     OfflineSources.open()
   })
 }
 const tap=key=>p.click('#os-'+key)
 const set=(key,t)=>p.fill('#os-'+key,t)
 const results=()=>p.evaluate(()=>OfflineSources.snapshot())
 const connect=async(token)=>{
   await p.locator('#os-ha summary').click()
   await set('url','https://test.invalid/')
   await p.selectOption('#os-scope','all')
   if(token) {
    await set('token',token)
    await p.locator('#os-saveToken').check()
   }
   await set('key','12345678')
   await tap('connect')
   await p.waitForFunction(()=>OfflineSources.connected())
 }
 await setups()
 await set('entity','panel.input_gpio123')
 await set('json',JSON.stringify({state:true,attributes:{hello:"hello"}}))
 await tap('apply')
 await p.waitForSelector('#os-notice:has-text("已更新模拟实体")')
 const mock=await results()
 assert.equal(mock['panel.input_gpio123'].state,true)
 await setups()
 assert.equal((await results())['panel.input_gpio123'].state,true)
 console.log("mock persistence OK")
 await connect('secret-test-012345')
 assert.equal((await p.evaluate(()=>traces))[0],'wss://test.invalid/api/websocket')
 let live=await results()
 assert.equal(live['switch.demo'].state,'on')
 assert.equal(live['panel.input_gpio123'].state,true)
 assert.deepEqual(live['camera.demo'].attributes,{})
 console.log("encrypted HA login, subscribe before get_states, redaction OK")
 await p.evaluate(async()=>{
  ws.event("sensor.temp","22");ws.event("camera.demo",null)
 })
 await p.waitForFunction(()=>OfflineSources.snapshot()['sensor.temp']?.state==='22')
 assert.equal((await results())['camera.demo'],undefined)
 await p.evaluate(()=>OfflineSources.dispatch('toggle',{entity_id:'switch.demo'},{},false))
 assert.equal((await results())['switch.demo'].state,'off')
 assert.equal(await p.evaluate(()=>traces.filter(x=>x.type==='call_service').length),0)
 await p.evaluate(()=>OfflineSources.reset())
 assert.equal((await results())['switch.demo'].state,'on')
 await p.evaluate(()=>OfflineSources.dispatch('toggle',{entity_id:'switch.demo'},{},true))
 assert.equal(await p.evaluate(()=>traces.filter(x=>x.type==='call_service').length),1)
 await assert.rejects(async()=>await p.evaluate(()=>OfflineSources.dispatch('toggle',{entity_id:'panel.output_gpio1'},{},true)))
 await p.evaluate(()=>ws.close())
 await p.waitForFunction(()=>!OfflineSources.connected())
 await assert.rejects(async()=>await p.evaluate(()=>OfflineSources.dispatch('toggle',{entity_id:'switch.demo'},{},true)))
 await p.waitForFunction(()=>OfflineSources.connected())
 assert.equal(await p.evaluate(()=>traces.filter(x=>x.type==='call_service').length),1)
 console.log('WS updates, deletion, reconnect, explicit authorization, no replay OK')
 await p.evaluate(()=>ws.event("sensor.temp","23"))
 await p.waitForFunction(()=>OfflineSources.snapshot()["sensor.temp"]?.state==="23")
 await tap('disconnect')
 await p.waitForSelector('#os-notice:has-text("已断开")')
 await setups()
 const cached=await results()
 assert.equal(cached['sensor.temp'].state,'23')
 assert.equal(await p.evaluate(()=>traces.length),0)
 await connect()
 assert.equal((await results())['switch.demo'].state,'on')
 console.log("offline fallback, no startup requests, credential unlock OK")
 await tap('disconnect')
 await p.evaluate(async()=>{
   await OfflineSources.importSnapshot({entities:{"timer.test":{state:"idle"},"light.test":{state:"off"},"climate.ac":{state:"cool"}}})
   await OfflineSources.dispatch("timer.start",{entity_id:"timer.test"},{duration:"00:00:01"})
   await OfflineSources.dispatch("light.turn_on",{entity_id:"light.test"},{brightness_pct:50})
   await OfflineSources.dispatch("climate.set_temperature",{entity_id:"climate.ac"},{temperature:26})
 })
 const sim=await results()
 assert.equal(sim['timer.test'].state,'active')
 assert.equal(sim['light.test'].attributes.brightness,128)
 assert.equal(sim['climate.ac'].attributes.temperature,26)
 await p.waitForFunction(()=>OfflineSources.snapshot()['timer.test'].state==='idle')
 await tap('clear')
 await p.waitForSelector('#os-notice:has-text("已清除")')
 await setups()
 assert.equal(await p.locator('#os-saveToken').isChecked(),false)
 await tap('snapshot')
 assert.deepEqual(Object.keys(await results()).sort(),["panel.datetime","panel.input_gpio123"])
 console.log('snapshot import, service simulation, cache clear OK')
 assert.deepEqual(errors,[])
}finally{await b.close()}

