"use strict";

widgetAdapters.set("switch", {
  noFont: true,
  partEditor: true,
  css: "div:where([data-widget=switch]){overflow:visible;box-sizing:border-box}",
  inspect({kind,field,section}) {
    section("开关");
    field("checked","开启 · 单实体 toggle 自动同步，可指定实体或模板覆盖",false,"yaml",true);
    field("disabled","禁用 · 布尔、实体或模板",false,"yaml",true);
    const duration=field("anim_duration","滑动时长 ms",180,"number");
    duration.min=0;
    duration.max=10000;
    const timeout=field("sync_timeout","同步超时 ms",3000,"number");
    timeout.min=1;
    timeout.max=600000;
    for(const part of kind.parts){
      section(part.label+"样式");
      field("styles."+part.name,"状态样式",{},"yaml",true);
    }
  },
  mount(d,n,source) {
    const config=cfg(source || n);
    const bound=n.attrs?.["data-bound-checked"]==="true";
    let duration=Number(config.anim_duration ?? 180), timeout=Number(config.sync_timeout ?? 3000);
    let checked=false, confirmed=false, pressed=false, pending, ready=false;
    let lastW, lastH;
    const track=document.createElement("span"), knob=document.createElement("span");
    track.dataset.part="track";
    knob.dataset.part="knob";
    d.prepend(track,knob);
    d.setAttribute("role","switch");
    const styles=new Map((n.partStyles || []).map(s=>[s.part+"/"+s.state,s.style]));
    const base=document.createElement("span").style;
    base.cssText=d.style.cssText;
    const main=document.createElement("span").style;
    const mainKeys=new Set();
    for(const s of n.partStyles || [])if(s.part==="main"){
      main.cssText=s.style;
      for(const key of main)mainKeys.add(key);
    }
    const states=()=>["default",checked&&"checked",d.matches(":focus")&&"focused",
      live&&d.matches(":hover")&&"hovered",pressed&&"pressed",pressed&&checked&&"checked_pressed",
      d.disabled&&"disabled",d.disabled&&checked&&"checked_disabled"].filter(Boolean);
    const get=(part,active)=>active.map(state=>styles.get(part+"/"+state)||"").join(";");
    const common="position:absolute;pointer-events:none;box-sizing:border-box;border-radius:999px;";
    function paint(){
      const active=states();
      d.setAttribute("aria-checked",String(checked));
      d.setAttribute("aria-disabled",String(!!d.disabled));
      main.cssText=base.cssText+";"+get("main",active);
      for(const key of mainKeys)d.style.setProperty(key,main.getPropertyValue(key),main.getPropertyPriority(key));
      const css=getComputedStyle(d);
      track.style.cssText=common+"background:#64748b;"+get("indicator",["default"])+";"+
        (checked?"background:#14b8a6;":"")+get("indicator",active.slice(1));
      track.style.inset=[css.paddingTop,css.paddingRight,css.paddingBottom,css.paddingLeft].join(" ");
      // LVGL treats knob padding as expansion of its bounding box. Margins
      // accept negative CSS lengths and allow browser variable resolution.
      const raw=get("knob",active).replace(/(^|;)padding(-left|-right|-top|-bottom)?:/g,"$1margin$2:")
        .replace(/var\((--[\w-]+)\)/g,(expr,key)=>css.getPropertyValue(key).trim()||expr);
      const style=document.createElement("span").style;
      style.cssText=common+"background:white;margin:-4px;"+raw;
      const inset=["Top","Right","Bottom","Left"].map(side=>style["margin"+side]||"0px");
      style.margin="";
      for(const key of Array.from(knob.style))if(!["transform","transition","transition-property","transition-duration","transition-timing-function"].includes(key))knob.style.removeProperty(key);
      for(const key of style)knob.style.setProperty(key,style.getPropertyValue(key));
      const w=d.offsetWidth,h=d.offsetHeight,side=Math.min(w,h);
      knob.style.width="calc("+side+"px + "+inset[1]+" + "+inset[3]+")";
      knob.style.height="calc("+side+"px + "+inset[0]+" + "+inset[2]+")";
      knob.style.left="calc(0px - "+css.borderLeftWidth+" - "+inset[3]+")";
      knob.style.top="calc(0px - "+css.borderTopWidth+" - "+inset[0]+")";
      const stable=ready && side>0 && lastW===w && lastH===h;
      lastW=w; lastH=h;
      knob.style.transition="transform "+(stable?duration:0)+"ms linear"+(style.transition && style.transition!=="none"?", "+style.transition:"");
      StyleMotion.parts(d,track,knob);
      StyleMotion.refresh();
      knob.style.transform="translate("+(w>=h&&checked?w-h:0)+"px,"+(h>w&&!checked?h-w:0)+"px)";
    }
    function cancel(){
      clearTimeout(pending);
      pending=undefined;
      delete d.dataset.pending;
    }
    d.widgetPress=value=>{pressed=value;paint()};
    d.widgetTap=()=>{
      checked=!checked;
      if(bound){
        cancel();
        d.dataset.pending="true";
        pending=setTimeout(()=>{cancel();checked=confirmed;paint()},timeout);
      }
      paint();
    };
    for(const event of ["pointerenter","pointerleave","focus","blur"])d.addEventListener(event,paint);
    if(live)d.tabIndex=0;
    const observer=new ResizeObserver(paint);
    observer.observe(d,{box:"border-box"});
    d.widgetDispose=()=>{cancel();cancelAnimationFrame(frame);observer.disconnect()};
    variableSurfaces.set(d,paint);
    let frame;
    d.onSceneHide=()=>{ready=false;cancelAnimationFrame(frame)};
    d.onSceneShow=()=>{
      d.onSceneHide();
      paint();
      frame=requestAnimationFrame(()=>{ready=true});
    };
    d.onSceneShow();
    return (item,prop,value)=>{
      if(item)return false;
      if(prop==="checked"){
        confirmed=!!value;
        if(pending && checked!==confirmed)return true;
        cancel();
        checked=confirmed;
      }else if(prop==="disabled"){
        d.disabled=!!value;
        if(d.disabled)pressed=false;
      }else if(prop==="sync_timeout")timeout=Number(value);
      else if(prop==="anim_duration")duration=Number(value);
      else return false;
      paint();
      return true;
    };
  },
});
