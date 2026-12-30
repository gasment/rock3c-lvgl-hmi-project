"use strict";
// The same scene nodes and input packets as editor_live.go. No user script
// is executed in the DOM: all template calls cross the Goja worker boundary.
window.OfflineActions = (() => {
  const PAGE = "--hmi-current-page", STOP = Symbol("stop");
  const own = (o,k) => o != null && Object.hasOwn(o,k);
  const object = o => !!o && typeof o === "object" && !Array.isArray(o);
  const template = s => typeof s === "string" && s.trim().startsWith("[[[");
  const fail = message => { throw Error(message); };
  const assert = (ok,message) => { if (!ok) fail(message); };
  const cssKey = k => /^--[a-zA-Z0-9_-]+$/.test(k);
  const validID = k => typeof k === "string" && /^[a-zA-Z0-9_-]{1,64}$/.test(k);
  const modes = ["queued","latest","restart","single"];
  const steps = new Set(("none js delay set-css-variable toast toast-close widget-disabled show-keyboard hide-keyboard "+
    "open-popup close-popup navigate animation model-set-view model-reset-view toggle call-service perform-action "+
    "wifi-scan if condition choose stop while repeat wait-until multi-actions").split(" "));
  function actionName(key) {
    const a = String(key).replaceAll("_","-");
    return a==="javascript" ? "js" : a==="popup" ? "open-popup" : a;
  }
  function duration(raw, max=30000, min=0) {
    const s = String(raw).trim();
    const parts = s.match(/(?:\d+\.?\d*|\.\d+)(?:ms|s|m|h)?/g);
    assert(parts && parts.join("")===s,"时长格式无效");
    const ms = parts.reduce((n,p) => n + parseFloat(p)*({h:36e5,m:6e4,s:1000,ms:1}[p.match(/[a-z]+$/)?.[0]] || 1),0);
    assert(Number.isInteger(ms) && ms>=min && ms<=max,"时长超出范围");
    return ms;
  }
  function expand(row) {
    assert(object(row),"需要动作对象、列表或模板");
    if (own(row,"action")) return row;
    const keys = Object.keys(row);
    if (Array.isArray(row.choose)) return {action:"choose",cases:row.choose,default:row.default};
    assert(keys.length===1,"动作缺少 action 或使用了不明确的简写");
    const action=actionName(keys[0]), v=row[keys[0]];
    if (action==="condition" || (action==="wait-until" && !own(v,"condition"))) return {action,condition:v};
    if (action==="delay") return {action,duration:v};
    if (action==="stop") return {action,reason:v};
    assert(object(v) && !own(v,"action"),"无效动作简写 "+action);
    return {...v,action};
  }
  function unwrap(v) {
    return object(v) && Object.keys(v).length===1 && typeof v.action!=="string" ? v.action : v;
  }
  function checkCondition(c,depth=0) {
    assert(depth<=16,"条件嵌套超过 16 层");
    if (typeof c==="boolean" || template(c)) return;
    if (Array.isArray(c)) c={and:c};
    assert(object(c),"条件需要映射、布尔值或 JS 模板");
    if (c.entity) return assert(own(c,"state") && !template(c.state),"实体条件需要常量 state");
    if (c.variable) return assert(cssKey(c.variable) && own(c,"value") && !template(c.value),"变量条件缺少 variable 或 value");
    assert(Object.keys(c).length===1,"条件格式无效");
    if ("not" in c) return checkCondition(c.not,depth+1);
    if ("template" in c) return assert(template(c.template),"条件需要 [[[ return 布尔值; ]]]");
    const list = c.and ?? c.or;
    assert(Array.isArray(list) && list.length,"and / or 条件需要非空列表");
    for (const test of list) checkCondition(test,depth+1);
  }
  function checkSteps(raw, depth=0, budget={left:64}) {
    assert(depth<=16,"动作嵌套超过 16 层");
    const nested = v => checkSteps(v,depth+1,budget);
    if (Array.isArray(raw)) {
      assert(raw.length,"动作列表为空");
      for(const v of raw) nested(v);
      return;
    }
    assert(--budget.left>=0,"动作列表超过 64 步");
    if (template(raw)) return;
    const f = expand(raw), a = actionName(f.action);
    assert(steps.has(a) || template(f.action),"不支持的动作 "+a);
    if (["if","condition","while","wait-until"].includes(a)) checkCondition(f.condition);
    if (a==="repeat") assert(Number.isInteger(f.count) && f.count>=1 && f.count<=63,"repeat.count 需要 1～63");
    if (["if","while","repeat"].includes(a)) nested(f.then);
    if (a==="if" && own(f,"else")) nested(f.else);
    if (a==="multi-actions") nested(f.actions);
    if (a==="wait-until") {
      if (own(f,"timeout")) duration(f.timeout,180000,1);
      if (own(f,"on_timeout")) { assert(own(f,"timeout"),"on_timeout 缺少 timeout"); nested(f.on_timeout); }
    }
    if (a==="choose") {
      assert(Array.isArray(f.cases) && f.cases.length,"choose 需要非空分支列表");
      for(const b of f.cases) { checkCondition(b.condition); nested(b.then); }
      if (f.default!==undefined) nested(f.default);
    }
    if (a==="delay" && !template(f.duration)) duration(f.duration);
    if (a==="js") assert(template(f.code),"JS 动作需要 code 模板");
    if (a==="set-css-variable") assert((cssKey(f.variable) || template(f.variable)) && f.variable!==PAGE && own(f,"value"),"变量名无效、只读或缺少 value");
    if (a==="call-service" || a==="perform-action") assert(a==="call-service" ? f.service : f.perform_action,"缺少服务名");
    if (a==="toast") assert(f.message!=null,"toast 缺少 message");
  }
  function documents(data, fields, title) {
    if (!data) return [];
    if (data.tabs==null) {
      if (fields.some(k=>data[k]?.length) || !data.source) return [data];
      data={tabs:[{name:title,text:data.source}]};
    }
    const names=new Set();
    let bytes=0;
    assert(Array.isArray(data.tabs) && data.tabs.length,"至少保留一个"+title+"标签");
    return data.tabs.map(t=>{
      const name=t.name?.trim(), src=t.text || "";
      assert(name && new TextEncoder().encode(name).length<=192 && !names.has(name),title+"标签名称为空、过长或重复");
      names.add(name);
      bytes+=new TextEncoder().encode(src).length;
      assert(bytes<=131072,title+"脚本超过 128 KiB");
      const doc=jsyaml.load(src) ?? {};
      assert(object(doc),name+" 需要单个 YAML 映射");
      for(const k of Object.keys(doc)) assert(fields.includes(k),name+" 不支持 "+k);
      return doc;
    });
  }
  function validate(automation, gestures, canvas={}) {
    const computed=[], rules=[], swipes=[], ids=new Set();
    const groups=documents(automation,["computed","automations","interval"],"自动化");
    for (const field of ["computed","automations","interval"]) {
      let count=0;
      for(const doc of groups) {
        const list=doc[field] ?? [];
        assert(Array.isArray(list),field+" 需要数组");
        if (field==="computed") {computed.push(...list);continue;}
        for(const r of list) {
          count++;
          const period=field==="interval";
          const id=r.id || (period?"interval-":"on-value-")+count;
          assert(validID(id) && !ids.has(id) && ids.size<64,"自动化 ID 无效、重复或条目超过 64 个 · "+id);
          ids.add(id);
          try {
            assert(!r.action_mode || modes.includes(r.action_mode),"action_mode 无效");
            assert(!r.scope || ["device","session"].includes(r.scope),"scope 无效");
            if(own(r,"trigger_on_initial_state"))assert(typeof r.trigger_on_initial_state==="boolean","trigger_on_initial_state 需要布尔值");
            if(r.trigger_on_initial_state) assert(!period && r.entity,"trigger_on_initial_state 仅支持实体 on_value");
            if(r.entity)assert(/^[a-z0-9_]+\.[a-z0-9_]+$/.test(r.entity),"实体 ID 无效");
            if(r.attribute) assert(r.entity && !r.variable,"attribute 需要实体");
            if(r.variable) assert(cssKey(r.variable) && (r.variable!==PAGE || r.scope==="session"),"变量无效");
            if(period) assert(!r.on_value && !r.variable,"interval 不支持 on_value 和 variable");
            else assert(r.on_value && !r.action && !r.then && !r.interval && !!r.entity!==!!r.variable,"需要 on_value 和一个 entity 或 variable");
            const wrapper=period?r:r.on_value;
            assert(!(wrapper.then && wrapper.action),"不能同时配置 then 和 action");
            const body=Array.isArray(wrapper)?wrapper:wrapper.then ?? (typeof wrapper.action==="string"?wrapper:wrapper.action);
            checkSteps(body);
            rules.push({...r,id,body,every:period?duration(r.interval,86400000,100):0});
          }catch(e){fail(id+" · "+e.message);}
        }
      }
    }
    ids.clear();
    const limits={min_distance:60,max_duration:600,edge_width:32,direction_ratio:1.5,dead_zone:12};
    // Retain the panel limits for imported projects, including when previewing
    // them on a smaller canvas. Larger custom canvases can use longer swipes.
    const maxDistance=Math.max(1280,canvas.width || 0,canvas.height || 0);
    const maxEdge=Math.max(400,Math.floor(Math.min(canvas.width || 1280,canvas.height || 800)/2));
    const swipeFields=new Set([...Object.keys(limits),"id","gesture","edge","target","within","require_end_inside",
      "page","popup","exclude","priority","action_mode","condition","action","entity","variables","enabled"]);
    function checkLimits(r) {
      assert([r.min_distance,r.max_duration,r.dead_zone,r.edge_width].every(Number.isInteger) &&
        r.min_distance>=13 && r.min_distance<=maxDistance && r.max_duration>=1 && r.max_duration<=10000 &&
        Number.isFinite(r.direction_ratio) && r.direction_ratio>=1 && r.direction_ratio<=10 &&
        r.dead_zone>=0 && r.dead_zone<r.min_distance && r.edge_width>=1 && r.edge_width<=maxEdge,"手势阈值无效");
    }
    for(const doc of documents(gestures,["defaults","gestures"],"手势")){
      const list=doc.gestures ?? [];
      assert(Array.isArray(list),"gestures 需要数组");
      if(own(doc,"defaults")) {
        assert(object(doc.defaults) && Object.keys(doc.defaults).every(k=>own(limits,k)),"手势 defaults 无效");
        checkLimits({...limits,...doc.defaults});
      }
      for(const row of list){
        assert(object(row),"手势需要映射");
        for(const k of Object.keys(row))assert(swipeFields.has(k),"手势不支持 "+k);
        const r={...limits,edge:"any",priority:0,action_mode:"latest",...doc.defaults,...row};
        assert(validID(r.id) && !ids.has(r.id) && ids.size<64,"手势 ID 无效、重复或条目超过 64 个");
        ids.add(r.id);
        assert(/^swipe_(left|right|up|down)$/.test(r.gesture) && ["any","left","right","top","bottom"].includes(r.edge),"手势方向或边缘无效");
        checkLimits(r);
        assert(Number.isInteger(r.priority) && modes.includes(r.action_mode),"手势 priority 或 action_mode 无效");
        for(const k of ["require_end_inside","enabled"])if(own(r,k))assert(typeof r[k]==="boolean",k+" 需要布尔值");
        assert(!r.require_end_inside || r.within,"require_end_inside 需要 within");
        assert(!r.exclude || (Array.isArray(r.exclude) && r.exclude.length<=16),"exclude 最多 16 项");
        const widgetID=id=>typeof id==="string" && /^[a-zA-Z0-9_-]+$/.test(id);
        assert([r.page,r.within,r.target].every(id=>!id || widgetID(id)) && (r.exclude||[]).every(widgetID) &&
          (!r.popup || r.popup==="*" || widgetID(r.popup)) && (!r.entity || /^[a-z0-9_]+\.[a-z0-9_]+$/.test(r.entity)),"手势范围或实体无效");
        if(r.condition!=null) checkCondition(r.condition);
        checkSteps(r.action);
        if (r.enabled!==false) swipes.push(r);
      }
    }
    swipes.sort((a,b)=>b.priority-a.priority);
    return {count:swipes.length,computed,rules,swipes};
  }

  // Keep the exact numeric-run ordering used by binding.Collection.
  function compareKey(a,b) {
    let i=0;
    while (i<a.length && i<b.length) {
      if (/[0-9]/.test(a[i]) && /[0-9]/.test(b[i])) {
        const x=a.slice(i).match(/^\d+/)[0], y=b.slice(i).match(/^\d+/)[0];
        const u=x.replace(/^0+/,""), v=y.replace(/^0+/,"");
        if(u.length!==v.length) return u.length-v.length;
        if(u!==v) return u<v?-1:1;
        if(x.length!==y.length)return x.length-y.length;
        i+=x.length;
      } else {
        const d=a.codePointAt(i)-b.codePointAt(i);
        if(d) return d;
        i++;
      }
    }
    return a.length-b.length;
  }
  function at(obj,path) {
    for (const key of path.split(".")) obj=own(obj,key)?obj[key]:undefined;
    return obj;
  }
  function rowData(state,path,index) {
    if (!path || index<0) return {item:null};
    const raw=at(state,path.replace(/^entity\./,""));
    const key=Array.isArray(raw)?index:Object.keys(raw??{}).sort(compareKey)[index];
    assert(key!==undefined && raw?.[key]!=null,"列表已变化，请重新选择");
    return {key,item:raw[key]};
  }
  function interactions(actions, buttons) {
    const table=Object.create(null);
    function descriptor(c,key) {
      const mask=Number(!!c.tap_action) | (c.hold_action?2:0) | (key ? c.value_changed_action?4:0 :
        c.action_role==="page"?4:c.action_role==="popup"?8:0);
      return {Mask:mask,HoldMS:c.hold_trigger_time ?? 500};
    }
    for(const id of new Set([...Object.keys(actions),...Object.keys(buttons)])){
      const c=actions[id]||{}, btn=buttons[id]||[];
      const entry=descriptor(c);
      if(btn.length) {
        entry.Mask &= ~3;
        entry.Buttons=btn.map(b=>({ID:b.Item,...descriptor(b.Config,true)})).filter(b=>b.Mask);
      }
      if(entry.Mask || entry.Buttons?.length) table[id]=entry;
    }
    return table;
  }
  function toasts(config, emit, report) {
    let timer,current,queue=[];
    const cfg=config||{};
    const later=(ms,fn)=>{
      clearTimeout(timer);
      timer=setTimeout(()=>fn().catch(report),ms);
    };
    const arm=(lead=0)=>{
      clearTimeout(timer);
      if(current?.ms) later(current.ms+lead,()=>dismiss(false));
    };
    async function show(m) {
      current=m;
      arm(cfg.Enter || 0);
      await emit({toast:m.data});
    }
    async function dismiss(clear) {
      if(clear) queue=[];
      if (!current && !clear) return;
      const had=!!current;
      current=null;
      clearTimeout(timer);
      if(queue.length) later(cfg.Exit||0,()=>show(queue.shift()));
      if(had) await emit({toast:{message:""}});
    }
    async function push(f) {
      if(f.action==="toast-close") return dismiss(!!f.clear);
      const kind=["info","success","warning","error"].indexOf(f.type||"info");
      const position=["top","center","bottom"].indexOf(f.position||cfg.Position||"bottom");
      const icon=f.icon??cfg.Icons?.[kind]??"";
      assert(kind>=0 && position>=0 && typeof f.message==="string" && f.message.trim(),"Toast 类型、位置或消息无效");
      const data={message:f.message,icon:icon==="none"?"":icon,kind,position,offset:cfg.Offset??40,
        offset_x:f.offset_x??cfg.OffsetX??0,offset_y:f.offset_y??cfg.OffsetY??0};
      const msg={data,hash:JSON.stringify(data),ms:duration(f.duration??cfg.Duration??2500,600000)};
      const replace=(f.mode || cfg.Mode || "replace")==="replace";
      if(replace) queue=[];
      if(msg.hash===current?.hash){current=msg;arm();return;}
      if(replace || (!current && !queue.length)) return show(msg);
      const old=queue.findIndex(m=>m.hash===msg.hash);
      if(old>=0) queue[old]=msg;
      else {assert(queue.length<16,"Toast 队列已满");queue.push(msg);}
    }
    return {push,stop(){current=null;queue=[];clearTimeout(timer);}};
  }
  let nextEpoch=0;
  function create(ctx) {
    let running=false,closed=false,initialized=false,toast;
    const epoch=++nextEpoch;
    const seed=structuredClone((typeof ctx.resume==="function"?ctx.resume():ctx.resume) || {});
    const nodes=new Map(), views=new Map(), widgets=new Map(), seen=new Map(), active=new Map();
    const queue=[], waiters=new Set(), collections=new Set(), initial=new Set();
    let page="",popup="",listRevision=1,actions={},buttons={},rules=[],swipes=[];
    let turns=0, signal=0;
    let critical=Promise.resolve(),services=Promise.resolve();
    const send=patch=>closed?undefined:ctx.emit(patch);
    const report=e=>{ if(!closed && e!==STOP && e.name!=="AbortError") ctx.status?.("预览自动化 · "+e.message,true); };
    const getCSS=()=>ctx.frame()?.variables || {};
    const check=j=>{
      if(closed || j.cancel.signal.aborted) throw j.cancel.signal.reason || new DOMException("预览已关闭","AbortError");
      if(j.key) assert(ctx.allow() && ctx.deviceKey()===j.key,"设备操作已关闭，请重新操作");
    };
    // Publish exclusive popup/page visibility independently of the raw binding.
    // Opening by action persists until a *new* show_container edge arrives.
    function route() {
      const visible=Object.create(null);
      for(const [id,role] of views){
        const original=seen.get(id) || {value:true};
        const selected=id===(role==="popup"?popup:page);
        visible[id]={...original,value:selected && (!!nodes.get(id)?.popup || original.value!==false)};
      }
      return {page,popup,visible};
    }
    function filter(patch) {
      if(!patch || closed) return patch;
      if (patch.visible) {
        let open="", close=false;
        for(const [id,v] of Object.entries(patch.visible)){
          if(!views.has(id)) continue;
          const old=seen.get(id);
          seen.set(id,v);
          const c=actions[id];
          if(nodes.get(id)?.popup && (own(c,"show_container") || own(c,"container_show")) &&
            (initialized || seed.popup==null) && v.value!==old?.value) {
            if(v.value===true) open=id;
            else if(popup===id) close=true;
          }
        }
        if(open || close) popup=open;
        patch={...patch,page,popup,visible:{...patch.visible,...route().visible}};
      }
      if (patch.resolved && collections.size && Object.keys(patch.resolved).some(k=>collections.has(k.split("/")[0]))) {
        patch={...patch,listRevision:++listRevision};
      }
      if(initialized && patch.variables) queueMicrotask(()=>change({}));
      return patch;
    }
    function prepare() {
      const project=ctx.project(), cfg=ctx.bindings()||{};
      actions=cfg.actions || {};
      buttons=cfg.buttonActions || {};
      const info=validate(project.automation,project.gestures,ctx.canvas?.());
      rules=info.rules;swipes=info.swipes;
      toast=toasts(cfg.toast,send,report);
      function visit(list,ancestors=[]) {
        for(const n of list||[]) {
          nodes.set(n.id,n);
          const c=actions[n.id]||{}, role=n.popup?"popup":c.action_role;
          widgets.set(n.id,{id:n.id,type:n.type || n.attrs?.["data-widget"],ancestors});
          if(role)views.set(n.id,role);
          if(c.items_path || buttons[n.id]?.[0]?.ItemsPath) collections.add(n.id);
          if(role==="page" && !page)page=n.id;
          if(n.children)visit(n.children,[n.id,...ancestors]);
        }
      }
      visit(ctx.frame().nodes);
      if(views.get(seed.page)==="page") page=seed.page;
      if(views.get(seed.popup)==="popup") popup=seed.popup;
      const result=filter({visible:ctx.frame().visible || {}});
      initialized=true;
      const filters=swipes.map(({action,condition,variables,entity,...filter})=>filter);
      return {...result,interactions:interactions(actions,buttons),gestures:{epoch,rules:filters},listRevision};
    }
    async function write(j,values) {
      check(j);
      const changed=Object.create(null);
      for(const [k,v] of Object.entries(values||{})) {
        assert(cssKey(k) && k!==PAGE,"CSS 变量名无效或只读");
        if(j.initial && own(seed.values,k)) continue;
        assert(v===null || typeof v==="string" || typeof v==="boolean" || Number.isFinite(v),"CSS 变量需要标量");
        assert(String(v).length<=4096,"CSS 变量内容过长");
        changed[k]=v===null?null:String(v);
      }
      if(Object.keys(changed).length) {
        await ctx.variables(changed);
        change({});
      }
    }
    function guarded(j,fn) {
      const task=critical.then(()=>{check(j);return fn();});
      critical=task.catch(()=>{});
      return task;
    }
    async function js(j,src,effects=false) {
      check(j);
      const r=await ctx.evaluate(src,j.entity,j.vars,j.trigger,effects);
      check(j);
      return r;
    }
    async function resolve(j,x,level=0) {
      assert(level<32,"动作参数嵌套过深");
      if(template(x)) return js(j,x);
      if(!x || typeof x!=="object") return x;
      const y=Array.isArray(x)?[]:Object.create(null);
      for(const [k,v] of Object.entries(x)) y[k]=await resolve(j,v,level+1);
      return y;
    }
    function readSource(c,states,css) {
      if(c.variable) return css[c.variable] ?? null;
      const e=states[c.entity];
      return (c.attribute ? at(e?.attributes,c.attribute.replace(/^attributes\./,"")) : e?.state) ?? null;
    }
    async function matches(j,c) {
      if(typeof c==="boolean") return c;
      if(Array.isArray(c)) c={and:c};
      if(template(c)) c={template:c};
      if(c.template) {
        const value=await js(j,c.template);
        assert(typeof value==="boolean","条件模板须返回布尔值");
        return value;
      }
      if(c.entity || c.variable) return readSource(c,c.entity?ctx.snapshot():null,getCSS())===(c.variable?c.value==null?null:String(c.value):c.state);
      if (own(c,"not")) return !(await matches(j,c.not));
      const any=!!c.or;
      for(const child of c.or || c.and) if(await matches(j,child)===any) return any;
      return !any;
    }
    function wait(j,ms,onChange=false) {
      check(j);
      return new Promise((done,reject)=>{
        const s=j.cancel.signal;
        const timer=setTimeout(end,ms);
        function end(){
          clearTimeout(timer);
          s.removeEventListener("abort",end);
          waiters.delete(end);
          if(s.aborted) reject(s.reason);else done();
        }
        if(onChange) waiters.add(end);
        s.addEventListener("abort",end,{once:true});
      });
    }
    async function loop(j,f,depth) {
      if(j.superseded)throw STOP;
      j.inLoop++;
      try {
        if(f.action==="wait-until") {
          const timeout=duration(f.timeout??180000,180000,1);
          const until=performance.now()+timeout;
          while(true){
            const version=signal;
            if(await matches(j,f.condition))return;
            check(j);
            const left=until-performance.now();
            if(left<=0) {
              if(!f.on_timeout) fail("等待条件超时");
              return await runSteps(j,f.on_timeout,depth+1);
            }
            if(signal===version) await wait(j,left,true);
          }
        }
        for(let i=0;i<64;i++){
          if (f.action==="repeat"?i>=f.count:!await matches(j,f.condition))return;
          await runSteps(j,f.then,depth+1);
        }
        fail("执行链超出 64 步");
      } finally {j.inLoop--;}
    }

    async function ui(j,f) {
      const op=f.action, id=f.target;
      if(op==="toast" || op==="toast-close") return toast.push(f);
      if(op==="navigate") {
        if(j.initial && seed.page) return;
        const dest=String(f.navigation_path??"").split(/[?#]/)[0].split("/").filter(Boolean).at(-1);
        assert(views.get(dest)==="page","未找到页面 "+dest);
        page=dest;
        await send(route());
        return ctx.variables({[PAGE]:page});
      }
      if(op==="open-popup" || op==="close-popup") {
        if(j.initial && seed.popup!=null) return;
        const target=f.popup ?? f.popup_id ?? (op==="close-popup"?j.trigger.popup || "":"");
        if (op==="open-popup" || target) assert(views.get(target)==="popup","未找到弹窗 "+target);
        if(op==="close-popup" && target && popup!==target) return;
        popup=op==="open-popup"?target:"";
        return send(route());
      }
      if(op==="hide-keyboard")return send({animation:[{op:17}]});
      assert(typeof id==="string" && nodes.has(id),"未找到目标控件 "+id);
      if(op==="widget-disabled"){
        assert(typeof f.value==="boolean","widget_disabled 需要布尔值");
        return send({resolved:{[id+"/action_disabled"]:{value:f.value}}});
      }
      let cmd;
      if(op==="show-keyboard"){
        assert(nodes.get(id).input?.flags & 4,"输入框未启用键盘");
        cmd={op:16,id};
      } else if(op==="animation"){
        const code=8+["play","pause","stop","restart","toggle","seek"].indexOf(f.operation);
        assert(code>=8,"无效动画操作");
        cmd={op:code,id,ms:code===13?duration(f.time_ms,16777215):0};
      } else if(op==="model-set-view" || op==="model-reset-view") {
        assert(nodes.get(id).model_3d,"目标不是三维模型");
        const v=f.view;
        const ease=["linear","ease-in","ease-out","ease-in-out"].indexOf(f.easing??"ease-in-out");
        cmd={op:34,id,kind:op==="model-reset-view"?0:object(v)?1:2,easing:ease,ms:duration(f.duration??500,10000)};
        assert(ease>=0,"视角缓动无效");
        if(cmd.kind===2){assert(typeof v==="string" && v,"缺少视角");cmd.view=v;}
        if(cmd.kind===1){
          assert(v.yaw>=-180 && v.yaw<=180 && v.pitch>=17 && v.pitch<=90,"相机角度超出范围");
          cmd.yaw=+v.yaw;cmd.pitch=+v.pitch;
        }
      } else fail("不支持的动作 "+op);
      return send({animation:[cmd]});
    }
    function service(j,f) {
      const op=f.action, name=op==="call-service"?f.service:op==="perform-action"?f.perform_action:op;
      assert(name==="toggle" || name==="gpio_output" || name==="wifi-scan" || /^[\w]+\.[\w]+$/.test(name),"无效服务名");
      assert(f.target==null || object(f.target),"服务 target 需要映射");
      const target={...f.target}, data=name==="gpio_output"?{command:f.data}:f.data??f.service_data??{};
      assert(object(data),"服务 data 需要映射");
      const explicit=[f.entity,f.binding,target.entity_id,data.entity_id];
      const valid=id=>typeof id==="string" && id.split(",").every(i=>!!i.trim() && i.trim()!=="none");
      for(const id of explicit) if(id!==undefined)
        assert(Array.isArray(id)?id.length && id.every(valid):valid(id),"动作目标实体未绑定");
      let bound=f.entity ?? f.binding ?? target.entity_id ?? data.entity_id;
      if(!bound && !Object.keys(target).length) {
        if(j.unresolved) fail("控件动态实体未就绪");
        bound=j.entity;
      }
      if(bound && !target.entity_id && !data.entity_id) target.entity_id=bound;
      if(name==="toggle") assert(bound || Object.keys(target).length,"toggle 缺少目标");
      // Never upgrade a simulated gesture (or an automation) when the user
      // enables devices mid-sequence. Revoke a delayed gesture on key change.
      const task=services.then(async()=>{
        check(j);
        const real=!!j.key;
        if(real) assert(![...Object.values(target),data.entity_id].flat().some(id=>typeof id==="string" && id.split(",").some(part=>part.trim().startsWith("panel."))),"离线版不控制本机实体");
        const result=await window.OfflineSources.dispatch(name,target,data,real);
        if(!real)j.log.push("模拟 "+name+" · "+(bound || result?.note || "未发送到设备"));
      });
      services=task.catch(()=>{});
      return task;
    }
    // Only the branch actually taken can evaluate its templates. Dynamic
    // action results are data, never parsed as another layer of source code.
    async function runSteps(j,raw,depth=0,dynamic=false) {
      check(j);
      assert(depth<=16,"动作嵌套超过 16 层");
      if(Array.isArray(raw)){
        assert(raw.length,"动作列表为空");
        for(const child of raw) await runSteps(j,child,depth+1,dynamic);
        return;
      }
      assert(++j.count<=64,"执行链超出 64 步");
      if(template(raw) && !dynamic) {
        const result=await guarded(j,()=>js(j,raw));
        return runSteps(j,result,depth+1,true);
      }
      const f=dynamic?raw:expand(raw);
      assert(object(f),"需要动作对象");
      const name=actionName(f.action);
      if(name==="multi-actions")return runSteps(j,f.actions,depth+1,dynamic);
      if(!dynamic){
        if(name==="if"){
          const branch=await matches(j,f.condition)?f.then:f.else;
          if(branch!==undefined) await runSteps(j,branch,depth+1);
          return;
        }
        if(name==="condition"){if(!await matches(j,f.condition)) throw STOP;return;}
        if(name==="choose"){
          for(const b of f.cases) if(await matches(j,b.condition))return runSteps(j,b.then,depth+1);
          if(f.default!==undefined)return runSteps(j,f.default,depth+1);
          return;
        }
        if(name==="stop") throw STOP;
        if(name==="while" || name==="repeat" || name==="wait-until")return loop(j,{...f,action:name},depth);
        if(name==="js"){
          const result=await guarded(j,async()=>{
            const out=await js(j,f.code,true);
            if(out.variables)j.vars=out.variables;
            if(out.writes)await write(j,out.writes);
            return out.actions;
          });
          if(result?.length) await runSteps(j,result,depth+1,true);
          return;
        }
      }
      const resolved=await guarded(j,async()=>{
        const fields=dynamic?{...f}:await resolve(j,f);
        fields.action=actionName(fields.action);
        if(fields.action==="set-css-variable"){
          assert(own(fields,"value"),"缺少变量值，清除请使用 null");
          await write(j,{[fields.variable]:fields.value});
          return null;
        }
        return fields;
      });
      if(!resolved || resolved.action==="none")return;
      check(j);
      switch(resolved.action) {
        case "delay":return wait(j,duration(resolved.duration));
        case "call-service": case "perform-action": case "toggle": case "wifi-scan":return service(j,resolved);
        default:return ui(j,resolved);
      }
    }
    function pump() {
      while(!closed && active.size<4 && queue.length){
        const ready=j=>!active.has(j.source);
        let n=queue.findIndex(j=>ready(j) && j.interactive===(turns<3));
        if(n<0)n=queue.findIndex(ready);
        if(n<0)return;
        const [j]=queue.splice(n,1);
        active.set(j.source,j);
        turns=j.interactive?turns+1:0;
        const timeout=setTimeout(()=>j.cancel.abort(Error("动作超时")),180000);
        runSteps(j,j.raw).catch(e=>{
          if(e!==STOP && e.name!=="AbortError")throw e;
        }).finally(()=>{
          clearTimeout(timeout);
          active.delete(j.source);
          pump();
        }).then(()=>j.done({ok:true,log:j.log}),j.fail);
      }
    }
    function schedule(source,mode,raw,context,interactive=true){
      if(closed)return Promise.reject(Error("预览已关闭"));
      const prev=active.get(source);
      if(mode==="single" && (prev || queue.some(j=>j.source===source))) return Promise.reject(Error("同一动作正在执行"));
      if(mode==="restart" || mode==="latest") {
        if(prev){
          prev.superseded=true;
          if(mode==="restart" || prev.inLoop) prev.cancel.abort();
        }
        for(let i=queue.length-1;i>=0;i--)if(queue[i].source===source)queue.splice(i,1)[0].done({ok:false});
      }
      if(queue.length>=64 || queue.filter(j=>j.source===source).length>=8)return Promise.reject(Error("动作队列已满"));
      return new Promise((done,fail)=>{
        queue.push({...context,source,raw,interactive,done,fail,cancel:new AbortController(),count:0,inLoop:0,log:[]});
        pump();
      });
    }
    function watch(r,states,css) {
      if(r.every && !r.action_mode && r.pending)return;
      const entity=states[r.entity];
      const trigger={kind:r.every?"interval":"on_value",entity,from:null,to:null};
      let first=false;
      if(!r.every){
        if(!r.attribute && r.entity?.startsWith("panel.input_gpio") && typeof entity?.state!=="boolean")return;
        if(!r.attribute && r.entity?.startsWith("panel.output_gpio") && (!entity || (entity.attributes?.mode==="pulse" && !["on","off"].includes(entity.state))))return;
        const v=readSource(r,states,css);
        if(!r.ready) {
          first=r.trigger_on_initial_state && !initial.has(r.id);
          if(first && v===null)return;
          r.ready=true;
          if(r.entity && !initial.has(r.id)){
            initial.add(r.id);
            notifyInitial();
          }
          if(!first){r.value=v;return;}
        }else if(r.value===v || (v && typeof v==="object" && JSON.stringify(v)===JSON.stringify(r.value))) return;
        trigger.from=r.value??null;
        r.value=trigger.to=v;
        const now=performance.now();
        if(!r.burstStart || now-r.burstStart>1000){r.burstStart=now;r.burst=0;}
        if(++r.burst>16 && r.variable!==PAGE) return;
      }
      r.pending=(r.pending||0)+1;
      schedule("auto:"+r.id,r.action_mode || "queued",r.body,
        {entity:r.entity || "",trigger,vars:r.variables || {},initial:first,key:""},false)
        .catch(report).finally(()=>{r.pending--;});
    }
    let notifyQueued=false;
    function notifyInitial() {
      if(notifyQueued)return;
      notifyQueued=true;
      queueMicrotask(()=>{
        notifyQueued=false;
        send({session:{initial:[...initial]}});
      });
    }
    function change(delta) {
      if(!running || closed)return;
      signal++;
      for(const listener of waiters)listener();
      let states;
      const css=getCSS();
      const all=!delta || !Object.keys(delta).length;
      for(const r of rules) {
        if(r.every || (!all && !r.variable && !own(delta,r.entity)))continue;
        watch(r,r.variable?{}:states??=ctx.snapshot(),css);
      }
    }
    async function start() {
      if(running || closed)return;
      for(const id of seed.initial||[])initial.add(id);
      if(page && page!==getCSS()[PAGE]) await ctx.variables({[PAGE]:page});
      if(closed)return;
      running=true;
      change();
      for(const r of rules) if(r.every)r.timer=setInterval(()=>{
        if(!closed)watch(r,ctx.snapshot(),getCSS());
      },r.every);
    }
    function stop() {
      closed=true;running=false;
      toast?.stop();
      for(const r of rules)clearInterval(r.timer);
      for(const j of queue.splice(0))j.done({ok:false});
      for(const j of active.values()) j.cancel.abort();
      waiters.clear();
    }

    async function context(c,trigger,key) {
      const vars=c.variables || {};
      let entity=String(c.entity || "").trim();
      const dynamic=template(entity) || entity.startsWith("var(");
      if(template(entity))entity=String(await ctx.evaluate(entity,"",vars,trigger) || "");
      if(entity.startsWith("var(")){
        const [,name,fallback]=entity.match(/^var\(\s*(--[\w-]+)\s*(?:,\s*([^)]*))?\)$/) || [];
        entity=String(getCSS()[name] || fallback || "").trim();
      }
      if(!/^[\w]+\.[\w]+$/.test(entity))entity="";
      if(entity) trigger.entity=ctx.snapshot()[entity];
      return {entity,vars,key,trigger,unresolved:dynamic && !entity,cancel:new AbortController()};
    }
    function button(id,num,view={},state) {
      const b=buttons[id]?.[num-1];
      assert(b,"无效的矩阵按键");
      const clean=v=>!v || v===" "?"":v;
      return {id:b.Item,index:b.Index,row:b.Row,column:b.Column,from:null,
        text:clean(view.text),text2:clean(view.text2),text3:clean(view.text3),text4:clean(view.text4),
        checked:!!view.checked,image:view.image==="none"?"":view.image||"",...rowData(state,b.ItemsPath,b.Index)};
    }
    async function swipe(s,key) {
      assert(s && s.epoch===epoch && s.page===page && s.popup===popup,"手势已过期");
      const {width=1280,height=800}=ctx.canvas?.() || {};
      const inside=(x,y)=>Number.isInteger(x) && Number.isInteger(y) && x>=0 && x<width && y>=0 && y<height;
      assert(inside(s.x,s.y) && inside(s.endX,s.endY) && s.duration>=0 && s.duration<=10000,"手势坐标或时长无效");
      if(s.item) assert(s.revision===listRevision,"列表已变化，请重新滑动");
      const dx=s.endX-s.x,dy=s.endY-s.y,x=Math.abs(dx),y=Math.abs(dy),distance=Math.max(x,y);
      const direction=x>y?dx<0?"left":"right":dy<0?"up":"down";
      const touch={start_x:s.x,start_y:s.y,end_x:s.endX,end_y:s.endY,dx,dy,distance,duration:s.duration,
        velocity:distance*1000/Math.max(1,s.duration)};
      const widget=widgets.get(s.widget), hit=widgets.get(s.hit);
      assert(!s.widget || widget,"手势起点控件不存在");
      assert(!s.hit || hit && !s.item && (!s.widget || hit.ancestors.includes(s.widget)),"手势起点与接收控件不匹配");
      for(const id of [s.widget,...(widget?.ancestors || [])]){
        const policy=nodes.get(id)?.attrs?.["data-gesture"];
        if(policy==="allow")break;
        assert(policy!=="block","控件已阻止全局手势");
      }
      const contains=id=>id===s.widget || widget?.ancestors.includes(id);
      const edges={left:s.x,right:width-1-s.x,top:s.y,bottom:height-1-s.y};
      for(let i=0;i<swipes.length;i++){
        const r=swipes[i];
        if(r.require_end_inside && !(s.endInside?.[i>>>5] & (1<<(i&31))))continue;
        if(r.gesture!=="swipe_"+direction || x===y || distance<r.min_distance || s.duration>r.max_duration ||
           distance*1000<Math.min(x,y)*Math.round(r.direction_ratio*1000))continue;
        if(r.page && r.page!==page || (popup?r.popup!==popup && r.popup!=="*":r.popup) ||
           r.target && r.target!==s.widget || r.within && !contains(r.within) ||
           r.exclude?.some(id=>contains(id) || id===s.hit || hit?.ancestors.includes(id)))continue;
        const edge=Object.keys(edges).find(e=>(r.edge==="any" || r.edge===e) && edges[e]<r.edge_width);
        if(!edge && r.edge!=="any")continue;
        const trigger={kind:"swipe",widget,page,popup,touch,gesture:{id:r.id,type:r.gesture,direction,edge:edge||"none"}};
        if(s.item){
          const b=buttons[s.widget]?.[s.item-1];
          const state=b?.ItemsPath?(await context(b.Config,{},key)).trigger.entity:null;
          trigger.button=button(s.widget,s.item,{},state);
        }
        const j=await context(r,trigger,key);
        if(r.condition!=null && !await matches(j,r.condition))continue;
        return schedule("swipe:"+r.id,r.action_mode,r.action,j);
      }
      return {ok:true};
    }
    async function run(req) {
      assert(!closed,"预览已关闭");
      const id=req.widget,event=req.event,key=req.deviceKey || "";
      if(key)assert(ctx.allow() && key===ctx.deviceKey(),"设备操作已关闭");
      if(event==="swipe")return swipe(req.swipe,key);
      if(event==="verify") fail("离线预览无法验证板端 PIN，请在面板上验证");
      assert(!["success","error"].includes(event),"密码结果由实际面板生成");
      const item=req.item||0;
      const c=item ? buttons[id]?.[item-1]?.Config : actions[id];
      assert(c,"控件未配置动作");
      const trigger={kind:event,widget:{id},from:null,to:null};
      const j=await context(c,trigger,key);
      let field=event+"_action", mode=c.action_mode || (event==="hold" || event==="value_changed"?"single":"queued");
      let source="widget:"+id;
      if(item){
        const g=req.gesture||{}, state=j.trigger.entity;
        if(buttons[id][item-1].ItemsPath && g.revision!==undefined)
          assert(g.revision===listRevision,"列表已变化，请重新选择");
        const to=button(id,item,g.current || {text:req.text},state);
        const from=g.previous?button(id,g.previous,g.prior,state):null;
        trigger.button={...to,to,from};
        source+=":"+to.id+":"+event;
      } else if(req.roller || req.dropdown) {
        const kind=req.dropdown?"dropdown":"roller", v=req[kind];
        const spec=c._roller || nodes.get(id)?.roller;
        if(spec?.Dynamic) assert(v.revision===listRevision,"列表已变化，请重新选择");
        const option=row=>{
          const value=row.index<0?null:spec?.Numeric?Number(row.id):row.id;
          return {index:row.index,id:row.id,text:row.text,value,key:null,...rowData(j.trigger.entity,c.items_path,row.index)};
        };
        const from=option(v.from), to=option(v.to);
        Object.assign(trigger,{value:to.value,from:from.value,to:to.value,[kind]:{...to,from,to,source:v.source}});
        if(["change","open","close"].includes(event))field="on_"+event;
        source+=":"+event;
      } else if(req.slider) {
        const spec=c._slider || nodes.get(id)?.slider, v=req.slider;
        assert(spec,"滑条配置不存在");
        const scale=spec.Scale || 1, value=v.value/scale;
        const slider={value,min:spec.Min/scale,max:spec.Max/scale,step:spec.Step/scale,
          phase:["tap","hold","drag","release"][v.phase],percent:100*(v.value-spec.Min)/(spec.Max-spec.Min)};
        Object.assign(trigger,{kind:v.phase>=2?"slide":event,slider,value,from:v.from/scale,to:value});
        if(event==="slider_bubble"){
          const text=await js(j,c._bubbleTemplate || c.bubble?.text);
          return {text:["string","boolean","number"].includes(typeof text)?String(text):""};
        }
        if(event==="slide" && spec.Realtime)mode="latest";
        source+=":"+event;
      } else if(event==="mask_close"){
        assert(views.get(id)==="popup" && nodes.get(id)?.popup?.close,"弹窗不允许遮罩关闭");
        return schedule(source+":mask","single",{action:"close-popup",popup:id},j);
      } else if(["submit","change","focus","blur"].includes(event)) {
        const flags=c._input?.flags || 0;
        if(!(flags&1) || (flags&65536 && ["submit","change"].includes(event)))trigger.text=req.text??"";
        field="on_"+event;
      }
      const raw=unwrap(c[field]);
      if(!raw)return {ok:true};
      checkSteps(raw);
      return schedule(source,mode,raw,j);
    }
    return {prepare,filter,run,start,stop,change,validate};
  }
  return {create,validate};
})();
