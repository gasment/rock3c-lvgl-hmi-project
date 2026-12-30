"use strict";
// Transport boundary. Only the explicit HA service adapter can talk to a device.
// Reuse the workspace's HTTP-shaped draft and NDJSON live protocols in memory.
const Offline=(()=>{
 const P=OfflineProjects,S=OfflineSources,A=OfflineActions;
 const plan=OfflineSubscriptions.planner();
 let observed=[],cssValues={};
 function observe(result){
   if(result?.needs)observed=result.needs;
   if(result?.frame?.variables)cssValues=result.frame.variables;
   S.setNeeds(plan(project,seq,observed,cssValues,()=>entries().map(e=>e.n),readConfig));
   void S.resume();
 }
 let worker,seqNo=0,project,active,ready=false,saveTimer,noticeTimer,problem="",generation=0;
 const pending=new Map(), metrics=[];
 function note(message){
   const n=$("offlineNote")||el("div",document.body);
   n.id="offlineNote";n.setAttribute("role","status");n.hidden=false;n.textContent=message;
   clearTimeout(noticeTimer);noticeTimer=setTimeout(()=>n.hidden=true,4500);
 }
 function fail(error){
   worker?.terminate();worker=null;
   for(const p of pending.values()){clearTimeout(p.timeout);p.reject(error)}
   pending.clear();active?.stop();
   note(error.message);
 }
 function createWorker(){
   const w=worker=new Worker("/worker.js");
   w.onerror=e=>fail(Error(e.message||"编辑核心加载失败"));
   w.onmessage=({data:{id,result,ms,fatal}})=>{
     if(w!==worker)return;
     if(fatal)return fail(Error(fatal));
     const job=pending.get(id);if(!job)return;
     pending.delete(id);clearTimeout(job.timeout);
     metrics.push({op:job.op,ms,total:performance.now()-job.start});
     if(metrics.length>100)metrics.shift();
     if(result.error)job.reject(Error(result.error));else job.resolve(result);
   };
 }
 function call(op,data={}){
   if(!worker){
     createWorker();
     if(ready && op!=="init") call("init",{states:S.snapshot()}).catch(err=>note(err.message));
   }
   return new Promise((resolve,reject)=>{
     const id=++seqNo;
     const timeout=setTimeout(()=>fail(Error("编辑核心响应超时，已停止当前计算。请检查模板后重试。")),op==="eval"?4500:45000);
     pending.set(id,{op,resolve,reject,timeout,start:performance.now()});
     worker.postMessage({id,request:{...data,op}});
   });
 }
 function get(){return {...project,layout:doc||project.layout,baseRevision:revision??project.baseRevision}}
 function defaults(p={}){
   return {version:1,canvas:p.canvas||{width:1280,height:800},baseRevision:p.baseRevision||0,layout:p.layout||{version:4,css:"",children:[]},
     automation:p.automation||{tabs:[{name:"自动化",text:"automations: []\n"}]},
     gestures:p.gestures||{tabs:[{name:"手势",text:"gestures: []\n"}]}};
 }
 async function set(p){
   const next=defaults(p);
   readableLayout(next.layout);
   clearTimeout(saveTimer);generation++;
   if(live)$("preview").click();
   S.reset();
   project=next;doc=next.layout;revision=next.baseRevision;saved=JSON.stringify(doc);
   observed=[];cssValues={};S.setNeeds({ids:[],enumerate:false});
   selected=previousLocation=undefined;popupMode=false;tabSelection.clear();back.length=forward.length=0;
   previewSession={};previewOverride="";liveOffsets.clear();editOffsets.clear();
   editBase=mountedEdit=null;
   applyCanvas();treeView.restore();update();
 }
 async function persist(auto=false){
   clearTimeout(saveTimer);
   const value=get(),g=generation,src=JSON.stringify(value.layout);
   if(auto&&saved===src)return;
   if(!auto)value.baseRevision++;
   await P.save(value);
   if(g!==generation)return;
   project=value;
   if(auto&&JSON.stringify(doc)===src){
     saved=src;$("rev").textContent="r"+revision+" · 已暂存";
   }
   return value.baseRevision;
 }
 function dirty(){
   if(!ready||!doc||live)return;
   clearTimeout(saveTimer);
   saveTimer=setTimeout(()=>persist(true).catch(e=>note("无法暂存项目 · "+e.message)),900);
 }
 let stateTimer,queue=Object.create(null);
 function onState(delta){
   if(!ready||!Object.keys(delta).length)return;
   Object.assign(queue,delta);
   if(stateTimer)return;
   stateTimer=setTimeout(async()=>{
     stateTimer=0;const d=queue;queue=Object.create(null);
     try{
       const view=active;
       if(view?.running){await view.refresh(d);if(view===active)view.actions.change(d)}
       else{
         await call("states",{states:d});
         if(!live&&doc&&!canvasDrag&&!busy&&mountedEdit?.token===seq)void render(seq);
         if(active?.running)await active.refresh(d);
       }
     }catch(e){if(active)status(e.message,true)}
   },50);
 }
 function sourceStatus({detail}){
   const b=$("sources");
   b.title=detail.summary;b.dataset.mode=detail.mode;b.toggleAttribute("data-live",detail.connected);
   b.textContent=detail.connected?"HA 实时":"数据源";
   if(!detail.connected && active?.key){active.revoke();note("HA 连接已断开，设备操作已关闭")}
 }
 const canvas=()=>project?.canvas||{width:1280,height:800};
 function applyCanvas(){
   const {width,height}=canvas();
   $("canvasSize").textContent=width+" × "+height;
   zoom=0;resize();
 }
 function setupTips(){
   const key="offline.editor.hideGuide";
   const info=el("dialog",document.body);info.id="offlineGuide";
   info.setAttribute("aria-labelledby","offGuideTitle");
   info.innerHTML=`<div class="welcome-title"><img src="/icon.svg" width="42" height="42" alt=""><div><h2 id="offGuideTitle">离线布局编辑器</h2><small>从空白画布开始，或接着编辑已有项目</small></div></div>
   <ol>
    <li><b>创建或打开项目</b><p>在「项目」中新建，或打开面板导出的 JSON、完整项目 ZIP。点击画布上方的尺寸可修改宽高，默认 1280 × 800。</p></li>
    <li><b>匹配本地资源</b><p>JSON 只保存资源配置。在「项目」中导入资源根目录，保留相对路径。例如配置为 <code>icon/lamp.svg</code>，就选择包含 <code>icon</code> 的上级文件夹。控件仍用全局资源 ID。</p></li>
    <li><b>预览实体和交互</b><p>在「数据源」中模拟实体、导入快照或直连 Home Assistant。缺少实体可能让模板报错。预览默认模拟操作，开启「允许设备操作」后，控件可操作真实 HA 设备。只对可信项目开启。</p></li>
    <li><b>备份后再换电脑</b><p>编辑自动暂存在此浏览器，清除站点数据会丢失。用「导出项目 ZIP」备份布局、尺寸和素材，用「导出 JSON」交给板端。数据源和连接凭据不随项目导出。</p></li>
   </ol>
   <div class="off-tail"><label><input type="checkbox" id="offNoMore">不再提示</label><button class="primary" id="offGo" autofocus>开始编辑</button></div>`;
   const help=()=>{
    try{$("offNoMore").checked=localStorage.getItem(key)==="1"}catch{}
    info.showModal();
   };
   info.onclose=()=>{try{localStorage.setItem(key,$("offNoMore").checked?"1":"0")}catch{}};
   $("offGo").onclick=()=>info.close();
   $("offlineHelp").onclick=help;
   let hide=false;
   try{hide=localStorage.getItem(key)==="1"}catch{}
   if(!hide)help();
   const dialog=el("dialog",document.body);dialog.id="offCanvas";
   dialog.innerHTML=`<form><h3>画布尺寸</h3><div class="off-dims">
   <label>宽度 (px)<input type="number" id="offW" min="64" max="8192" step="1" required></label>
   <button type="button" id="offSwap" title="交换宽高">⇄</button>
   <label>高度 (px)<input type="number" id="offH" min="64" max="8192" step="1" required></label></div>
   <p>修改设计和预览区域，已有控件的固定坐标保持不变。尺寸随项目 ZIP 保存，导出 JSON 不会改变板端分辨率。</p>
   <div class="off-tail"><button type="button" id="offDefault">恢复默认</button><i></i><button type="button" id="offCancel">取消</button><button class="primary" id="offApply">应用尺寸</button></div></form>`;
   const fill=(w,h)=>{$("offW").value=w;$("offH").value=h};
   $("canvasSize").onclick=()=>{fill(canvas().width,canvas().height);dialog.showModal()};
   $("offDefault").onclick=()=>fill(1280,800);
   $("offSwap").onclick=()=>fill($("offH").value,$("offW").value);
   $("offCancel").onclick=()=>dialog.close();
   dialog.querySelector("form").onsubmit=async e=>{
     e.preventDefault();
     const v={...get(),canvas:{width:$("offW").valueAsNumber,height:$("offH").valueAsNumber}};
     try{
       await P.save(v);project=v;applyCanvas();editBase=null;update();dialog.close();
     }catch(err){note(err.message)}
   };
 }
 async function boot(){
   setupTips();
   status("加载本地编辑核心…");
   if(!isSecureContext)throw Error("请使用 HTTPS 或 localhost 打开编辑器");
   window.addEventListener("offline-source-status",sourceStatus);
   const initSource=S.init(onState);
   await Promise.all([initSource,P.init({get,set,status,refresh:()=>{editBase=null;update()}})]);
   project=defaults(await P.load()||{});
   applyCanvas();
   $("projects").onclick=()=>P.open().catch(e=>note(e.message));
   $("sources").onclick=()=>S.open();
   $("previewReset").addEventListener("click",()=>S.reset(),true);
   $("previewDevices").addEventListener("click",e=>{
     if(!active?.key&&!S.connected()){
       e.stopImmediatePropagation();note("设备操作需要实时连接 HA，请先在「数据源」中连接。");
     }
   },true);
   document.addEventListener("visibilitychange",()=>{if(document.hidden){
     if(doc&&!live)persist(true).catch(e=>note(e.message));
     if(active?.key)active.revoke();
   }});
   if("serviceWorker" in navigator)navigator.serviceWorker.register("/sw.js").catch(()=>note("离线缓存未就绪，请联网重试"));
   await call("init",{states:S.snapshot()});
   ready=true;
 }
 function computed(){
   return A.validate(project.automation,project.gestures,canvas()).computed;
 }
 function assets(layout){
   return P.manifest(layout.resources||"");
 }
 function channels(body,signal,theme){
   active?.stop();
   let controller,tick,stopped=false,frame,bindings;
   const draft=crypto.randomUUID(),resume=body.resume||{};
   const overrides=Object.assign(Object.create(null),resume.values);
   const stream=new ReadableStream({start(c){controller=c},cancel(){stop()}});
   const enc=new TextEncoder();
   const view=active={draft,key:"",running:false,stop,refresh,revoke,
     async setTheme(t){theme=t;await refresh();view.actions.change({"panel.theme_current":snapshot()["panel.theme_current"]})},actions:null};
   function snapshot(){
     const all=S.snapshot();
     if(theme)all["panel.theme_current"]={...all["panel.theme_current"],entity_id:"panel.theme_current",available:true,state:theme};
     return all;
   }
   function revoke(){
     view.key="";
     if(preview?.draft===draft){resetPreviewDevices();$("previewDevices").disabled=false;status(previewStatus())}
   }
   function stop(){
     if(stopped)return;
     stopped=true;view.key="";clearTimeout(tick);
     view.actions?.stop();
     if(active===view){active=null;if(worker)call("stop").catch(()=>{})}
     try{controller.close()}catch{}
   }
   signal.addEventListener("abort",stop,{once:true});
   function emit(patch){
     if(stopped||!patch||!Object.keys(patch).length)return;
     if(patch.variables)frame.variables=patch.variables;
     for(const k of ["resolved","visible"])if(patch[k])Object.assign(frame[k],patch[k]);
     controller.enqueue(enc.encode(JSON.stringify(patch)+"\n"));
   }
   function clock(due){
     clearTimeout(tick);
     if(due>0&&!stopped)tick=setTimeout(()=>refresh().catch(e=>note(e.message)),due);
   }
   async function refresh(states){
     if(stopped)return;
     const values={...overrides};
     const result=await call("refresh",{states,theme,overrides:values});
     if(stopped)return;
     const patch=result.frame;
     observe(result);
     if(patch.variables)patch.session={values};
     emit(view.actions.filter(patch));clock(result.due);
   }
   async function start(){
     const r=await call("preview",{layout:body.layout,computed:computed(),assets:assets(body.layout),theme,overrides});
     if(stopped)throw Error("已退出预览");
     observe(r);
     frame=r.frame;bindings=r.bindings;
     const ctx={project:get,frame:()=>frame,bindings:()=>bindings,resume,status,emit,
       snapshot,canvas,deviceKey:()=>view.key,allow:()=>!stopped&&!!view.key&&S.connected(),
       variables(changes){
         for(const [k,v] of Object.entries(changes)){
           if(v==null)delete overrides[k];else overrides[k]=String(v);
         }
         return refresh();
       },
       async evaluate(source,entity,variables,trigger,effects=false){
         const out=await call("eval",{source,entity:entity||"",variables:variables||{},trigger:trigger||{},effects});
         return effects?out:out.value;
       }};
     view.actions=A.create(ctx);
     Object.assign(frame,view.actions.prepare(),{draft,theme:r.theme});
     view.running=true;emit(frame);clock(r.due);
     view.actions.start().catch(e=>status(e.message,true));
     return new Response(stream,{headers:{"Content-Type":"application/x-ndjson"}});
   }
   return start().catch(e=>{stop();throw e});
 }
 async function route(path,init){
   const url=new URL(path,location.href),key=url.pathname.slice(5);
   const method=init.method||"GET",body=init.body?JSON.parse(init.body):{};
   if(key==="layout"){
     if(method==="GET")return {revision:project.baseRevision,layout:project.layout};
     const r=await call("check",{layout:body.layout,assets:assets(body.layout),computed:computed()});
     const revision=await persist();
     if(r.warning)note("本地已保存，板端校验提示 · "+r.warning);
     return {revision};
   }
   if(key==="editor/widgets")return (await call("catalog")).catalog;
   if(key==="audio")return {config:{touch_enabled:true,touch_volume:20,sd_enabled:true}};
   if(key==="device-info")return {device_name:"离线版",device_id:"offline"};
   if(key==="editor/pin")throw Error("请在面板后台管理 PIN");
   if(key==="styles/preview"){
     if(url.searchParams.get("live")==="1")return channels(body,init.signal,url.searchParams.get("theme")||"");
     const edit=init.headers["X-Editor-Draft"]==="1";
     const files=assets(body.layout||doc);
     const missing=Object.values(files).filter(v=>v.hash.startsWith("missing-")).length;
     const result=await call(edit?"edit":"check",{...body,computed:computed(),assets:files});
     if(result.conflict)return Response.json({},{status:409});
     if(edit){
       if(!live)observe(result);
       problem=missing?"缺少 "+missing+" 项资源，请在「项目」中导入资源文件夹":result.warning||"";
       return Response.json(result.frame,{headers:{"X-Edit-Session":"local","X-Edit-Base":result.version,"X-Edit-Refresh-Ms":result.due}});
     }
     return result.frame;
   }
   if(key.startsWith("actions/")||key==="styles/preview/theme"){
     if(!active?.running||active.draft!==body.draft)throw Error("预览会话已结束");
     const view=active;
     if(key==="actions/preview/devices"){
       if(body.allow){
         if(!S.connected())throw Error("请先连接 Home Assistant");
         S.reset();
         view.key=crypto.randomUUID();
       }else view.revoke();
       return {deviceKey:view.key};
     }
     if(key==="actions/preview")return await view.actions.run(body)||{};
     if(key==="styles/preview/theme"){await view.setTheme(body.theme);return {}}
   }
   if(/^(automation|gestures)(\/validate)?$/.test(key)){
     const which=key.split("/")[0];
     if(method==="GET")return project[which];
     const candidate={...get(),[which]:body};
     const check=A.validate(candidate.automation,candidate.gestures,canvas());
     if(method==="PUT"){
       await P.save(candidate);project=candidate;previewSession={};
       observe();
       if(!live && which==="automation")void render(seq);
     }
     return {count:check.count};
   }
   throw Error("离线版不支持此操作 · "+key);
 }
 async function request(path,init){
   try{
     const r=await route(path,init);
     return r instanceof Response?r:Response.json(r);
   }catch(e){return Response.json({error:e.message||String(e)},{status:400})}
 }
 return {boot,dirty,request,canvas,warning:()=>problem,metrics:()=>metrics.slice()};
})();
