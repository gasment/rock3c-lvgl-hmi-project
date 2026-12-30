"use strict";
// Both captions share a grid cell until the exit finishes. Intrinsic
// dimensions grow immediately and shrink only after the outgoing span leaves.
const TextCarousel = (() => {
  const prefix="\x1eTC1:", active=new Map();
  const encoded=s=>{
    if(typeof s!=="string"||!s.startsWith(prefix)||s.length>4096)return false;
    const [head,...rows]=s.slice(prefix.length).split("\x1e");
    return /^[0-5]:[0-4]:\d{1,4}:[0-3]:\d{1,8}\x1f/.test(head)&&rows.length>0&&rows.length<=32&&
      rows.every((line,i)=>{
        const [id,ms,show,text]=line.split("\x1f");
        return +id===i+1&&+ms>=100&&+ms<=86400000&&(show==="0"||show==="1")&&text!==undefined;
      });
  };
  const effects=["none","slide-up","slide-down","slide-left","slide-right","fade"];
  const easing=["linear","ease-in","ease-out","ease-in-out","ease"];
  const observer=new IntersectionObserver(entries=>{
    for(const e of entries){
      const c=active.get(e.target);
      if(!c || c.spec.flags&2)continue;
      c.offscreen=!e.isIntersecting;
      if(c.offscreen)pause(c);else schedule(c);
    }
  });
  function decode(s){
    const [header,...body]=s.slice(prefix.length).split("\x1e");
    const [params,fallback]=header.split("\x1f");
    const [fx,curve,duration,flags,delay]=params.split(":").map(Number);
    const rows=body.map(line=>{
      const [id,dwell,enabled,text]=line.split("\x1f");
      return {id:+id,dwell:+dwell,enabled:enabled==="1",text};
    });
    return {fx,curve,duration,flags,delay,rows,fallback};
  }
  function next(c){
    const rows=c.spec.rows;
    for(let j=0;j<rows.length;j++){
      const row=rows[(c.id+j)%rows.length];
      if(row.enabled)return row.id;
    }
    return 0;
  }
  function pause(c){
    if(c.timer!=null){
      clearTimeout(c.timer);
      c.timer=null;
      c.left=Math.max(0,c.due-performance.now());
    }
  }
  function dispose(node){
    const c=active.get(node);
    if(!c)return;
    pause(c);
    observer.unobserve(node);
    active.delete(node);
    if(!active.size)removed.disconnect();
    c.slot.remove();
  }
  function schedule(c){
    if(c.timer!=null||!live||!c.id||next(c)===c.id||c.offscreen&&!(c.spec.flags&2))return;
    const delay=c.left??c.spec.rows[c.id-1].dwell;
    c.left=null;
    c.due=performance.now()+delay;
    c.timer=setTimeout(()=>{
      c.timer=null;
      if(!c.node.isConnected||!live){dispose(c.node);return;}
      if(!(c.spec.flags&2)&&!c.node.getClientRects().length){c.offscreen=true;return;}
      c.id=next(c);
      render(c,true);
    },delay);
  }
  function render(c,move){
    const {slot,spec,node}=c;
    const value=c.id?spec.rows[c.id-1].text:spec.fallback;
    const last=c.value;
    c.value=value;
    slot.replaceChildren();
    const fresh=el("span",slot,value);
    fresh.style.cssText="display:block;min-width:0;grid-area:1/1";
    if(!(spec.flags&1)){
      for(const row of [...spec.rows,{text:spec.fallback}]){
        if(!row.text || row.text===value)continue;
        const spacer=el("span",slot,row.text);
        spacer.setAttribute("aria-hidden","true");
        spacer.style.cssText="grid-area:1/1;visibility:hidden;min-width:0";
      }
    }
    const animate=live&&move&&last&&value&&spec.duration&&spec.fx&&!c.offscreen;
    if(animate){
      const old=el("span",slot,last);
      old.setAttribute("aria-hidden","true");
      old.style.cssText="grid-area:1/1;min-width:0;overflow:hidden";
      const opts={duration:spec.duration,easing:easing[spec.curve]};
      const pose=sign=>spec.fx===5?{opacity:0}:{transform:"translate"+(spec.fx<=2?"Y":"X")+"("+(spec.fx%2?-sign:sign)*100+"%)"};
      const base=spec.fx===5?{opacity:1}:{transform:"none"};
      const exit=old.animate([base,pose(1)],opts);
      exit.onfinish=()=>{
        if(old.parentNode!==slot || active.get(node)!==c)return;
        old.remove();
        if(spec.flags&1)c.onChange?.(c.value);
      };
      fresh.animate([pose(-1),base],opts);
    }
    if(move)c.left=(c.id?spec.rows[c.id-1].dwell:0)+(animate?spec.duration:0);
    if(node.hasAttribute("data-repeat"))node.dataset.repeat=value;
    c.onChange?.(value);
    schedule(c);
  }
  function set(node,raw,onChange){
    let c=active.get(node);
    if(!encoded(raw)){
      dispose(node);
      node.textContent=String(raw??"");
      return;
    }
    const spec=decode(raw);
    if(!c){
      const slot=document.createElement("span");
      slot.style.cssText="display:grid;position:relative;overflow:hidden;max-width:100%;min-width:0;pointer-events:none";
      slot.dataset.carousel="";
      c={node,slot,spec,onChange,id:0,raw};
      if(!active.size)removed.observe(root,{childList:true,subtree:true});
      active.set(node,c);
      node.replaceChildren(slot);
      if(live){
        observer.observe(node);
        c.id=next(c);
        c.left=spec.delay+(c.id?spec.rows[c.id-1].dwell:0);
      }else c.id=next(c);
      render(c,false);
      return;
    }
    if(c.slot.parentNode!==node)node.replaceChildren(c.slot);
    if(c.raw===raw && live)return;
    const previous=c.spec;
    c.raw=raw;
    c.spec=spec;
    c.onChange=onChange;
    const old=c.id;
    if(!spec.rows[old-1]?.enabled)c.id=next(c);
    if(old!==c.id||next(c)===c.id){pause(c);c.left=null;}
    if(old===c.id && live && (spec.flags&1) && c.value===(c.id?spec.rows[c.id-1].text:spec.fallback)
       && previous.flags===spec.flags){
      schedule(c);
      return;
    }
    render(c,old!==c.id);
  }
  let pending=false;
  const removed=new MutationObserver(()=>{
    if(!pending&&active.size){pending=true;queueMicrotask(()=>{pending=false;cleanup();});}
  });
  function cleanup(){
    for(const n of active.keys())if(!n.isConnected)dispose(n);
  }
  function initial(){
    return {carousel:{interval:5000,duration:300,effect:"slide-up",easing:"ease-in-out",messages:[{text:"消息 1"},{text:"消息 2"}]}};
  }
  function inspect(n,key,spec,box,write){
    const save=value=>write?write(value):change(()=>patch(n,{[key]:value}));
    const field=(name,title,def,options)=>{
      const label=el("label",box,title);
      const node=el(options?"select":"input",label);
      if(options)for(const v of options)el("option",node,v).value=v;
      else node.type="number";
      node.value=spec[name]??def;
      node.onchange=()=>save({carousel:{...spec,[name]:options?node.value:Number(node.value)}});
    };
    field("effect","轮播动效","slide-up",effects);
    field("easing","缓动","ease-in-out",easing);
    field("interval","停留 ms",5000);
    field("duration","切换 ms",300);
    field("size_mode","尺寸 · 当前 / 最大","current",["current","max"]);
    field("delay","首次额外停留 ms",0);
    for(const [name,title] of [["pause_on_hide","隐藏时暂停"],["skip_empty","跳过空消息"]]){
      const label=el("label",box,title);
      const check=el("input",label);
      check.type="checkbox";
      check.checked=spec[name]!==false;
      check.onchange=()=>save({carousel:{...spec,[name]:check.checked}});
    }
    const list=Array.isArray(spec.messages)?spec.messages:[];
    const update=fn=>{
      const messages=structuredClone(list);
      fn(messages);
      save({carousel:{...spec,messages}});
    };
    for(const [i,row] of list.entries()){
      const field=el("label",box,"消息 "+(i+1)+" · text / show / interval");
      field.className="wide";
      const area=el("textarea",field);
      area.name=key+".carousel.messages."+i;
      area.value=Y.dump(row).trimEnd();
      CodeEditor.attachValue(area);
      area.onchange=()=>{
        try{const value=CodeEditor.readValue(CodeEditor.textOf(area));update(a=>a[i]=value);}
        catch(e){status(e.message,true);}
      };
      const show=el("button",box,"查看第 "+(i+1)+" 条");
      show.type="button";
      show.onclick=()=>{
        const target=root.getElementById(n.id);
        for(const c of active.values()){
          if(!target?.contains(c.node)||!c.spec.rows[i])continue;
          const run=c.node.closest("[data-run]");
          if(run&&run.dataset.run!==key.split(".").at(-1))continue;
          pause(c);c.id=i+1;render(c,false);
        }
      };
      const drop=el("button",box,"删除消息");
      drop.type="button";drop.disabled=list.length<2;
      drop.onclick=()=>update(a=>a.splice(i,1));
    }
    const add=el("button",box,"新增消息");add.type="button";add.disabled=list.length>=32;
    add.onclick=()=>update(a=>a.push({text:"新消息"}));
  }
  return {set,encoded,dispose,cleanup,initial,inspect,current:(node,v)=>active.get(node)?.value??v};
})();
