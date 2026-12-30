// Run under TestEditorBrowser with the production editor and a temporary resource root.
import chromium from "@sparticuz/chromium";
import { chromium as pw } from "playwright";
import assert from "node:assert/strict";
chromium.setGraphicsMode = true;
const browser = await pw.launch({args: chromium.args, executablePath: await chromium.executablePath()});
const page = await browser.newPage({viewport:{width:1680,height:970}});
const url = process.argv[2], errors = [], actions=[];
page.setDefaultTimeout(8500);
page.on("pageerror", e=>{errors.push(e.message);console.error(e.stack)});
page.on("console", e=>{if(e.type()==="error")console.error(e.text().slice(0,300))});
page.on("request", r=>{if(r.url().endsWith("/actions/preview"))actions.push(r.postDataJSON())});
page.on("response", async r=>{
  if (r.status()>=400 && r.status()!==409) console.warn(r.url(),r.status(),(await r.text()).slice(0,300));
});

const canvas = page.locator("#stage #model_3d_1 canvas");
function loaded() {
  return page.waitForFunction(()=>{
    const c=document.querySelector("#stage").shadowRoot.querySelector("#model_3d_1 canvas");
    if(!c || c.width!==700 || c.height!==700)return false;
    const data=c.getContext("2d").getImageData(0,0,c.width,c.height).data;
    let n=0;
    for(let i=3;i<data.length;i+=64)if(data[i])++n;
    return n>8000;
  });
}
try {
  assert.equal((await page.request.post(url+"/api/login", {
    data:{username:"admin",password:"integration-password"}
  })).status(),200);
  await page.goto(url+"/editor");
  await page.click("#assets");
  await page.fill("#assetYaml","resources:\n  bedroom: {path: bedroom.hmi3d}");
  await page.click("#assetCheck");
  await page.locator('#assetList small').filter({hasText:"三维模型"}).waitFor();
  await page.click("#assetApply");
  await page.selectOption("#widgetType","model_3d");
  await page.click("#add");
  await page.selectOption('[name="src"]',"bedroom");
  assert.equal(await page.locator('#fields [name="fitWidth"], #fields [name="fitHeight"]').count(),0);
  const width=page.locator('#fields [name="width"]');
  await width.fill("auto");
  await width.blur();
  assert.equal(await width.inputValue(),"600");
  await page.getByRole("button",{name:"bedside · 灯光"}).click();
  assert.deepEqual(await page.evaluate(()=>cfg(current().n).devices.bedside),{});
  const deviceYaml=page.locator('#fields [name="devices"]');
  await deviceYaml.fill("bedside: {entity: timer.test}");
  await deviceYaml.blur();
  await page.getByRole("button",{name:"ceiling · 灯光"}).click();
  assert.deepEqual(await page.evaluate(()=>cfg(current().n).devices),{bedside:{entity:"timer.test"},ceiling:{}});
  const luxField=page.locator('#fields [name="ambient_lux"]');
  await luxField.fill("entity: panel.illuminance");
  await luxField.blur();
  assert.deepEqual(await page.evaluate(()=>cfg(current().n).ambient_lux),{entity:"panel.illuminance"});
  await page.waitForFunction(()=>root.getElementById("model_3d_1")?.modelCamera?.());
  const camera=()=>root.getElementById("model_3d_1").modelCamera();
  const home=await page.evaluate(camera);
  await page.getByRole("button",{name:"调整视角",exact:true}).click();
  const dragModel=async()=>{
    const b=await canvas.boundingBox();
    await page.mouse.move(b.x+.4*b.width,b.y+.4*b.height);
    await page.mouse.down();
    await page.mouse.move(b.x+.6*b.width,b.y+.5*b.height,{steps:3});
    await page.mouse.up();
  };
  await dragModel();
  assert.notDeepEqual(await page.evaluate(camera),home);
  await page.getByRole("button",{name:"预览回正"}).click();
  await page.waitForFunction(home=>root.getElementById("model_3d_1").modelCamera().yaw===home.yaw,home);
  await dragModel();
  const angle=await page.evaluate(camera);
  await page.getByRole("button",{name:"设为初始视角"}).click();
  const saved={yaw:+angle.yaw.toFixed(2),pitch:+angle.pitch.toFixed(2)};
  assert.deepEqual(await page.evaluate(()=>cfg(current().n).view),saved);
  await page.waitForFunction(s=>root.getElementById("model_3d_1")?.modelCamera?.()?.yaw===s.yaw,saved);
  assert.equal(await canvas.evaluate(e=>e.style.pointerEvents),"none");
  await page.check('[name="auto_reset.enabled"]');
  await page.check('[name="reset_on_hide"]');
  const delay=page.locator('[name="auto_reset.delay"]');
  assert.equal(await delay.inputValue(),"5000");
  await delay.fill("0");
  await delay.blur();
  assert.equal(await page.evaluate(()=>cfg(current().n).auto_reset.delay),0);
  await page.selectOption('[name="view"]',"iso");
  await page.uncheck('[name="hotspots"]');
  await page.click("#yaml");
  const input=page.locator("#fields textarea");
  assert.match(await input.inputValue(),/view: iso/);
  assert.match(await input.inputValue(),/ambient_lux:\s+entity: panel\.illuminance/);
  assert.match(await input.inputValue(),/hotspots: false/);
  await input.fill(`name: 卧室
src: bedroom
x: 30
y: 30
width: 700
height: 700
view: reverse
hotspots: true
night: '[[[ return cssVar("--room-night","no") === "yes"; ]]]'
devices:
  bedside:
    state: '[[[ return cssVar("--room-light", "off"); ]]]'
    tap_action:
      - action: set-css-variable
        variable: --room-light
        value: "on"
      - action: model-set-view
        target: model_3d_1
        view: {yaw: -143.25, pitch: 21.5}
        duration: 0
      - action: model-reset-view
        target: model_3d_1
        duration: 0
  ceiling:
    state: '[[[ return states["timer.test"]?.state === "active" ? "on" : "off"; ]]]'
    tap_action:
      action: set-css-variable
      variable: --room-night
      value: "yes"
  ac:
    state: '[[[ return cssVar("--room-ac","cool"); ]]]'
    tap_action:
      action: set-css-variable
      variable: --room-ac
      value: "off"`);
  const duplicate=await page.evaluate(()=>remapWidgetReferences(current().n.yaml,new Map([["model_3d_1","copy_3d"]])));
  assert.equal(duplicate.match(/target: copy_3d/g)?.length,2);
  await input.blur();
  await loaded();
  assert.equal(await canvas.evaluate(e=>e.style.pointerEvents),"none");
  console.log("model3d editor rendered");
  await page.click("#preview");
  await page.waitForFunction(()=>live && preview?.draft && !$("previewDevices").disabled);
  await loaded();
  const coords = async (x,y) => {
    const b=await canvas.boundingBox();
    return [b.x+x*b.width/700,b.y+y*b.height/700];
  };
  const marker = async (x,y) => canvas.evaluate((c,[x,y])=>[...c.getContext("2d").getImageData(x+11,y,1,1).data],[x,y]);
  const before=await marker(423,474);
  const light=await marker(281,176);
  assert.ok(before[0]<100 && light[0]>200,JSON.stringify({before,light}));
  const bedside=await canvas.evaluate(c=>c.getContext("2d").getImageData(219,387,1,1).data[0]);
  await page.evaluate(()=>{
    const el=root.getElementById("model_3d_1");
    const run=el.modelCommand;
    window.poses=[];
    el.modelCommand=cmd=>{run(cmd);window.poses.push(el.modelCamera());};
  });
  await page.mouse.click(...await coords(423,474));
  await page.waitForFunction(()=>window.poses.length===2);
  assert.deepEqual(await page.evaluate(()=>window.poses),[{yaw:-143.25,pitch:21.5},home]);
  await page.waitForFunction(()=>previewSession.values?.["--room-light"]==="on");
  await page.waitForFunction(prev=>document.querySelector("#stage").shadowRoot.querySelector("#model_3d_1 canvas")
    .getContext("2d").getImageData(219,387,1,1).data[0]>prev+5,bedside);
  assert.ok((await marker(423,474))[0]>200);
  // Average the room to avoid relying on a saturated texel next to a lamp.
  const roomLevel=(before=null)=>{
    const c=document.querySelector("#stage").shadowRoot.querySelector("#model_3d_1 canvas");
    const {data}=c.getContext("2d").getImageData(0,0,c.width,c.height);
    let sum=0,n=0;
    for(let i=0;i<data.length;i+=64)if(data[i+3]===255){sum+=data[i+1];n++;}
    return before===null ? sum/n : sum/n < before-15;
  };
  const dayLevel=await page.evaluate(roomLevel);
  await page.mouse.click(...await coords(281,176));
  await page.waitForFunction(()=>previewSession.values?.["--room-night"]==="yes");
  await page.waitForFunction(roomLevel,dayLevel);
  assert.ok((await marker(281,176))[1]>light[1]+25,"ceiling marker follows the night palette");
  const airflow=(previous=null)=>{
    const c=document.querySelector("#stage").shadowRoot.querySelector("#model_3d_1 canvas");
    const {data}=c.getContext("2d").getImageData(478,256,80,64);
    let sum=0; for(let i=0;i<data.length;i+=4)sum+=data[i];
    return previous===null ? sum : sum!==previous;
  };
  await page.waitForFunction(airflow,await page.evaluate(airflow));
  await page.mouse.click(...await coords(565,183));
  await page.waitForFunction(()=>previewSession.values?.["--room-ac"]==="off");
  await page.waitForFunction(()=>document.querySelector("#stage").shadowRoot.querySelector("#model_3d_1 canvas")
    .getContext("2d").getImageData(576,183,1,1).data[2]<150);
  const stopped=await page.evaluate(airflow);
  await page.waitForTimeout(300);
  assert.equal(await page.evaluate(airflow),stopped,"airflow still moving after switching off");
  assert.deepEqual(actions.map(a=>a.text),["left","main","main"]);
  const old=await marker(423,474);
  await page.evaluate(()=>root.getElementById("model_3d_1").modelCommand({kind:2,view:"top",ms:3000}));
  await page.waitForFunction(h=>root.getElementById("model_3d_1").modelCamera().pitch>h.pitch,home);
  await page.mouse.move(...await coords(423,474));
  await page.mouse.down();
  await page.mouse.move(...await coords(550,538),{steps:6});
  await page.mouse.up();
  await page.waitForFunction(old=>{
    const c=document.querySelector("#stage").shadowRoot.querySelector("#model_3d_1 canvas");
    return c.getContext("2d").getImageData(434,474,1,1).data.some((value,i)=>value!==old[i]);
  },old);
  const interrupted=await page.evaluate(camera);
  await page.waitForTimeout(150);
  assert.deepEqual(await page.evaluate(camera),interrupted);
  assert.equal(actions.length,3,"a drag must not tap");
  await page.click("#preview");
  const save = page.waitForResponse(r=>r.url().endsWith("/api/layout") && r.request().method()!=="GET");
  await page.click("#save");
  assert.equal((await save).status(),200);
  // Hold the first render until a user has opened the property panel and
  // started typing. Metadata must hydrate in place without discarding input.
  let unblock;
  const gate=new Promise(resolve=>{unblock=resolve;});
  await page.route("**/api/styles/preview",async r=>{await gate;await r.continue();},{times:1});
  await page.reload();
  await page.waitForFunction(()=>doc?.children?.[0]?.id==="model_3d_1");
  await page.evaluate(()=>{raw=false;choose(doc.children[0]);});
  const field=page.locator('#fields [name="name"]');
  await field.fill("临时名称");
  assert.equal(await page.locator('#fields [name="view"]').isDisabled(),true);
  unblock();
  await loaded();
  assert.equal(await page.locator('#fields [name="view"]').isDisabled(),false);
  assert.equal(await page.locator('#fields [name="view"]').inputValue(),"reverse");
  assert.equal(await page.locator('#fields [name="view"] option[value="iso"]').count(),1);
  assert.ok(await page.getByRole("button",{name:"bedside · 灯光"}).isDisabled());
  assert.equal(await field.inputValue(),"临时名称");
  assert.ok(await field.evaluate(e=>e===document.activeElement));
  assert.equal(await canvas.evaluate(e=>e.style.pointerEvents),"none");
  // Two extra instances share the same asset and WebGL context. A disposed
  // widget must release its event handlers without invalidating its neighbour.
  const info=await page.evaluate(async()=>{
    const raw=await (await fetch(assetUrl(resourceManifest.bedroom))).arrayBuffer();
    const info=HMIModel3D.inspect(raw);
    for(const end of [16,100,raw.byteLength-1]){
      try{HMIModel3D.inspect(raw.slice(0,end));}catch{continue;}
      throw Error("truncated asset accepted");
    }
    const pair=[false,true].map(night=>{
      const host=document.createElement("div");
      host.style.cssText="position:fixed;left:0;top:0;width:320px;height:200px;z-index:10000";
      document.body.append(host);
      return {host,view:HMIModel3D.mount(host,raw,{night,view:"top",hotspots:false})};
    });
    const pixels=i=>pair[i].host.querySelector("canvas").getContext("2d").getImageData(0,0,320,200).data;
    const frames=async()=>{for(let i=0;i<3;i++)await new Promise(requestAnimationFrame);};
    await frames();
    const day=pixels(0),night=pixels(1);
    if (!day.some((v,i)=>v!==night[i])) throw Error("shared independent color state");
    // The two top views differ only by time of day. Use the same fully opaque
    // surface pixels before and after toggling the ceiling light. Exclude
    // transparent margins, AA edges, hotspot icons, bedside light and airflow.
    for(const {view} of pair)view.update({states:{ceiling:"on"}});
    await frames();
    function compare(off,on){
      const rows=[];
      const luma=(a,i)=>.2126*a[i]+.7152*a[i+1]+.0722*a[i+2];
      let clipped=0, channelClip=0, highlights=0;
      for(let i=0;i<off.length;i+=4){
        if(off[i+3]!==on[i+3])throw Error("lighting changed geometry coverage");
        if(off[i+3]!==255)continue;
        const base=luma(off,i), lit=luma(on,i);
        rows.push({base,lit});
        if(lit>=248)clipped++;
        if(Math.max(on[i],on[i+1],on[i+2])>=254)channelClip++;
        if(lit>=220)highlights++;
      }
      rows.sort((a,b)=>a.base-b.base);
      // Compare exactly the same dark surfaces, not independently sorted
      // percentiles that could include other objects once the light is on.
      const shadow=rows.slice(0,Math.floor(rows.length/5));
      const mean=(samples,key)=>samples.reduce((sum,p)=>sum+p[key],0)/samples.length;
      return {count:rows.length,off:mean(rows,"base"),on:mean(rows,"lit"),
        shadowOff:mean(shadow,"base"),shadowOn:mean(shadow,"lit"),
        brighter:rows.filter(p=>p.lit-p.base>=10).length/rows.length,
        highlights:highlights/rows.length,clipped:clipped/rows.length,channelClip:channelClip/rows.length};
    }
    const lighting={day:compare(day,pixels(0)),night:compare(night,pixels(1))};
    // Verify oblique lighting, including walls that are cut away in the top view.
    for(const {view} of pair)view.update({view:"reverse",states:{ceiling:"off"}});
    await frames();
    const dayReverse=pixels(0),nightReverse=pixels(1);
    for(const {view} of pair)view.update({states:{ceiling:"on"}});
    await frames();
    info.lighting={top:lighting,reverse:{day:compare(dayReverse,pixels(0)),night:compare(nightReverse,pixels(1))}};
    pair[0].view.destroy();
    pair[0].host.remove();
    pair[1].view.update({view:"top",night:false,states:{ceiling:"off"}});
    await frames();
    if (!pixels(1).every((v,i)=>v===day[i])) throw Error("stale shared color state");
    const setLevel=async (ambient_level,night=false)=>{
      pair[1].view.update({ambient_level,night});
      await frames();
      return pixels(1);
    };
    const same=(a,b)=>a.every((x,i)=>x===b[i]);
    if (!same(await setLevel("0"),night)) throw Error("zero level must override day");
    const indoor=await setLevel("50");
    if (!same(indoor,await setLevel("50.6",true))) throw Error("level jitter or theme shift");
    if (compare(night,indoor).brighter<.6 || compare(indoor,day).brighter<.4) throw Error("intermediate light");
    if (!same(await setLevel("9999",true),day)) throw Error("level upper clamp");
    if (!same(await setLevel("-1",true),night)) throw Error("invalid level must follow night");
    if (!same(await setLevel(undefined),day)) throw Error("unbound level must follow day");
    const {view,host}=pair[1];
    const path=[];
    view.update({camera:{yaw:179,pitch:45},auto_reset:{enabled:true,delay:90,duration:110,easing:"linear"},
      reset_on_hide:true,onCamera:v=>path.push(v)});
    view.command({kind:1,yaw:-179,pitch:17,ms:130,easing:2});
    view.update({states:{ceiling:"on"}});
    const until=async ok=>{
      const deadline=performance.now()+3000;
      while(!ok()){
        await frames();
        if(performance.now()>deadline)throw Error("missing camera frame "+JSON.stringify(path.slice(-4)));
      }
    };
    await until(()=>path.some(v=>v.yaw===-179 && v.pitch===17) && view.camera().yaw===179);
    if(path.some(v=>Math.abs(v.yaw)<179))throw Error("long rotation path");
    view.update({auto_reset:null});
    view.command({kind:2,view:"top",ms:0});
    if(view.camera().pitch!==90)throw Error("preset command");
    host.style.display="none";
    await until(()=>view.camera().yaw===179);
    pair[1].view.destroy();
    pair[1].host.remove();
    return info;
  });
  console.log("Bedroom lighting",info.lighting);
  for(const [view,pair] of Object.entries(info.lighting)){
    for(const [time,stats] of Object.entries(pair)){
      const day=time==="day", tag=view+" "+time;
      assert.ok(stats.count>8000,tag+" visible model");
      // Bounds on the fixture's 8-bit luma guard both the brighter base
      // palette and the contrast of each independent lighting state.
      assert.ok(stats.off > (day ? 155 : 70),tag+" ambient");
      assert.ok(stats.on-stats.off > (day ? 12 : 35),tag+" lamp contrast");
      assert.ok(stats.brighter > (day ? .5 : .75),tag+" lit surface coverage");
      assert.ok(stats.shadowOff > (day ? 95 : 39),tag+" visible shadows");
      assert.ok(stats.off-stats.shadowOff > (day ? 30 : 18),tag+" ambient contrast");
      assert.ok(stats.shadowOn-stats.shadowOff > (day ? 6 : 15),tag+" shadow response");
      assert.ok(stats.clipped<.005 && stats.channelClip<.02,tag+" clipping");
      assert.ok(stats.highlights < (day ? .42 : .10),tag+" highlight coverage");
    }
    assert.ok(pair.day.off>pair.night.off+40 && pair.day.on>pair.night.on+25);
  }
  assert.equal(info.initial,"reverse");
  assert.deepEqual(info.devices.map(d=>d.anchors.length),[2,1,1]);
  assert.deepEqual(errors,[]);
  console.log("model3d browser WebGL, bindings, actions, drag, save and reload OK");
} catch(error) {
  console.error((await page.locator("body").innerText().catch(()=>"")).slice(-650), actions);
  throw error;
} finally {
  await browser.close();
}
