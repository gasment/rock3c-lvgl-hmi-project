"use strict";
// Exercise the stream adapter with isolated fake services. No DOM or network.
const assert=require("node:assert/strict");
global.window=global;
global.jsyaml=require("../../../backend/web/js-yaml-5.5.0.min.js");
require("../src/actions.js");
const sleep=n=>new Promise(ok=>setTimeout(ok,n));
const until=async test=>{
  for(let i=0;i<50 && !test();i++) await sleep(5);
  assert(test(),"missing asynchronous preview result");
};
const call={action:"call-service",service:"light.turn_on",target:{entity_id:"light.demo"}};
const set=(variable,value)=>({action:"set-css-variable",variable,value});
const script=name=>"[[[ return "+name+"; ]]]";
const tab=text=>({tabs:[{name:"test",text}]});
const project={
  automation:tab(`automations:
  - entity: light.demo
    trigger_on_initial_state: true
    on_value:
      - set_css_variable:
          variable: --initial
          value: '[[[ return trigger.to; ]]]'
      - action: call-service
        service: switch.turn_off
        target:
          entity_id: switch.test
  - variable: --mode
    on_value:
      then:
        - if:
            condition:
              and:
                - variable: --mode
                  value: wind
                - not:
                    entity: light.demo
                    state: off
            then:
              - set_css_variable:
                  variable: --auto
                  value: true
interval:
  - interval: 100ms
    then:
      - set_css_variable:
          variable: --tick
          value: yes
`),
  gestures:tab(`gestures:
  - id: inner
    gesture: swipe_left
    priority: 1
    within: inner
    require_end_inside: true
    action:
      set_css_variable:
        variable: --swipe
        value: inner
  - id: main
    gesture: swipe_left
    within: main
    action:
      set_css_variable:
        variable: --swipe
        value: main
  - id: back
    gesture: swipe_left
    edge: right
    priority: 10
    action:
      set_css_variable:
        variable: --swipe
        value: back
`)
};
const states={"light.demo":{state:"on",attributes:{rows:{"设备10":10,"设备2":2,"设备1":1}}}};
const matrix={entity:"light.demo",tap_action:[set("--mode",script("trigger.button.id")),set("--prev",script("trigger.button.from.id"))]};
const bindings={actions:{
 main:{action_role:"page"},
 next:{action_role:"page"},
 pop:{action_role:"popup"},
 btn:{tap_action:[{action:"open-popup",popup:"pop"}],hold_action:{action:"widget_disabled",target:"btn",value:true}},
 matrix,
 dynamic:{entity:"light.demo",items_path:"entity.attributes.rows"},
 drop:{_roller:{Numeric:true},on_change:set("--drop",script("trigger.dropdown.value"))},
 slider:{_slider:{Min:0,Max:1000,Scale:10,Step:1},_bubbleTemplate:script("trigger.slider.value"),slide_action:set("--slide",script("trigger.value"))},
 toast:{tap_action:[{action:"toast",message:"hello",duration:2000},set("--ready",true)]},
 service:{tap_action:[{delay:25},call]},
 cam:{tap_action:{action:"model-set-view",target:"cam",view:"left"}},
 guard:{tap_action:[{condition:false},call]},
 flow:{tap_action:[{repeat:{count:2,then:[call]}},{choose:[{condition:true,then:[set("--chosen",true)]}]}]},
 wait:{tap_action:[{wait_until:{condition:{variable:"--unlock",value:"yes"},timeout:200}},set("--wait",true)]},
 timeout:{tap_action:[{wait_until:{condition:false,timeout:5,on_timeout:set("--timeout",true)}}]},
 broken:{tap_action:[{action:"open-popup",popup:"nonexistent"},call]},
 dynamicEntity:{entity:"var(--entity)",tap_action:{action:"toggle"}},
 },
 buttonActions:{
   matrix:["view","wind"].map((Item,Index)=>({Item,Index,Row:0,Column:Index,Config:matrix})),
   dynamic:[0,1,2].map(Index=>({Item:String(Index),Index,Row:Index,Column:0,ItemsPath:"entity.attributes.rows",
     Config:{entity:"light.demo",tap_action:set("--key",script("trigger.button.key"))}}))
 },
 toast:{Enter:0,Exit:0}};
const frame={
  nodes:[{id:"main",children:[{id:"inner",children:[{id:"btn"},{id:"dynamic"}]}]},{id:"pop",popup:{close:true}},{id:"next"},{id:"cam",model_3d:{}}],
  variables:{"--entity":"light.demo"},visible:{}
};
const patches=[],calls=[];
window.OfflineSources={dispatch:async(...args)=>{calls.push(args);}};
let key="grant";
const engine=OfflineActions.create({
  project:()=>project,bindings:()=>bindings,frame:()=>frame,snapshot:()=>states,allow:()=>!!key,deviceKey:()=>key,
  canvas:()=>({width:480,height:800}),
  variables:async c=>Object.assign(frame.variables,c),emit:f=>patches.push(f),
  evaluate:async(s,entity,vars,t)=>s.slice(11,-5).split(".").slice(1).reduce((x,k)=>x[k],t),
  status:s=>assert.fail(s)
});
async function main(){
  assert.throws(()=>OfflineActions.validate(null,tab("gestures: [{}]")),/ID/);
  const first=engine.prepare();
  assert.equal(first.interactions.btn.Mask,3);
  assert.equal(first.interactions.matrix.Buttons[1].ID,"wind");
  assert.equal(first.visible.next.value,false);
  assert.equal(first.visible.pop.value,false);
  await engine.start();
  await until(()=>calls.length===1);
  assert.equal(calls[0][3],false);
  assert.equal(frame.variables["--initial"],"on");
  const run=(widget,fields={})=>engine.run({widget,event:"tap",deviceKey:key,...fields});
  await run("btn");
  assert.equal(patches.at(-1).visible.pop.value,true);
  await run("pop",{event:"mask_close"});
  assert.equal(patches.at(-1).visible.pop.value,false);
  await run("btn",{event:"hold"});
  assert.equal(patches.at(-1).resolved["btn/action_disabled"].value,true);
  await run("matrix",{item:2,gesture:{previous:1,current:{checked:true}}});
  assert.equal(frame.variables["--prev"],"view");
  await until(()=>frame.variables["--auto"]==="true");
  await run("dynamic",{item:2,gesture:{revision:first.listRevision}});
  assert.equal(frame.variables["--key"],"设备2");
  const delta=engine.filter({resolved:{"dynamic/options":{value:[]}}});
  assert.equal(delta.listRevision,first.listRevision+1);
  await assert.rejects(run("dynamic",{item:2,gesture:{revision:first.listRevision}}),/列表/);
  assert.throws(()=>OfflineActions.validate(null,tab("defaults:\n  min_distance: 0\n")),/阈值/);
  assert.throws(()=>OfflineActions.validate(null,tab(project.gestures.tabs[0].text.replace("true","'false'"))),/布尔值/);
  await run("slider",{event:"slide",slider:{phase:3,value:553,from:100}});
  assert.equal(frame.variables["--slide"],"55.3");
  assert.equal((await run("slider",{event:"slider_bubble",slider:{phase:2,value:813}})).text,"81.3");
  await run("drop",{event:"change",dropdown:{from:{index:0,id:"50"},to:{index:1,id:"100"}}});
  assert.equal(frame.variables["--drop"],"100");
  const swipe={widget:"btn",page:"main",popup:"",x:240,y:100,endX:60,endY:103,duration:160,epoch:first.gestures.epoch};
  await run(null,{event:"swipe",swipe});
  assert.equal(frame.variables["--swipe"],"main");
  await run(null,{event:"swipe",swipe:{...swipe,endInside:[2,0]}});
  assert.equal(frame.variables["--swipe"],"inner");
  await run(null,{event:"swipe",swipe:{...swipe,x:479}});
  assert.equal(frame.variables["--swipe"],"back");
  await assert.rejects(run(null,{event:"swipe",swipe:{...swipe,x:480}}),/坐标/);
  await assert.rejects(run(null,{event:"swipe",swipe:{...swipe,item:1,revision:0}}),/列表/);
  const wide=tab(project.gestures.tabs[0].text.replace("priority: 10","min_distance: 1440"));
  assert.throws(()=>OfflineActions.validate(null,wide),/阈值/);
  assert.equal(OfflineActions.validate(null,wide,{width:1920,height:1080}).count,3);
  await run("toast");
  assert.equal(frame.variables["--ready"],"true");
  assert.equal(patches.at(-1).toast.message,"hello");
  await run("cam");
  assert.equal(patches.at(-1).animation[0].view,"left");
  await run("guard");
  await assert.rejects(run("broken"),/弹窗/);
  assert.equal(calls.length,1);
  await run("flow");
  assert.equal(calls.length,3);
  assert.equal(calls[2][3],true);
  assert.equal(frame.variables["--chosen"],"true");
  await run("dynamicEntity",{deviceKey:""});
  assert.equal(calls.at(-1)[1].entity_id,"light.demo");
  assert.equal(calls.at(-1)[3],false);
  const waiting=run("wait");
  await sleep(4);
  frame.variables["--unlock"]="yes";engine.change({});
  await waiting;
  assert.equal(frame.variables["--wait"],"true");
  await run("timeout");
  assert.equal(frame.variables["--timeout"],"true");
  const old=run("service");
  await sleep(3);
  key="replacement";
  await assert.rejects(old,/设备操作已关闭/);
  assert.equal(calls.length,4);
  await until(()=>frame.variables["--tick"]==="yes");
  const pending=run("service");
  await sleep(4);
  engine.stop();
  await pending;
  await sleep(32);
  assert.equal(calls.length,4);
  console.log("offline action adapter OK");
}
main().catch(e=>{console.error(e);process.exitCode=1;}).finally(()=>engine.stop());
