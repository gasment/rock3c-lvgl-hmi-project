"use strict";
const PreviewSwipes = (() => {
  const dialog=$("gesturesDialog"), tabs=CodeEditor.tabs($("gesturesYaml"),false,"gestures");
  const stage=$("stage");
  let contact;
  function edit(data, imported=false) {
    $("gesturesImportNotice").hidden=!imported;
    $("gesturesError").textContent="";
    tabs.open(data.tabs,"gestures: []\n");
    dialog.showModal();
  }
  $("gestures").onclick=async () => {
    $("gestures").disabled=true;
    controls();
    try { edit(await api("gestures")); }
    catch(e){ status(e.message,true); }
    finally { $("gestures").disabled=false; controls(); }
  };
  $("gesturesExample").onclick=()=>tabs.example("左缘右滑",`defaults:
  min_distance: 60
  max_duration: 600
  edge_width: 32
  direction_ratio: 1.5
  dead_zone: 12

gestures:
  - id: edge_back
    gesture: swipe_right
    edge: left
    priority: 10
    # within: main_container
    # require_end_inside: true  # 松手在 within 之外时继续匹配下一条规则
    # exclude: [volume_slider]
    # condition:
    #   template: '[[[ return cssVar("--navi-current") !== "home"; ]]]'
    action_mode: latest
    action:
      - action: set-css-variable
        variable: --navi-current
        value: home
`);
  $("gesturesCancel").onclick=()=>dialog.close();
  dialog.oncancel=e=>{if(dialog.inert)e.preventDefault()};
  $("gesturesSave").onclick=async()=>{
    if(dialog.inert)return;
    try {
      const config=tabs.read();
      dialog.inert=true;
      const result=await api("gestures","PUT",config);
      dialog.close();
      status("手势已保存并启用 · "+result.count+" 条规则");
    } catch(e){ $("gesturesError").textContent=e.message; }
    finally { dialog.inert=false; }
  };

  function cancel(node) {
    if (!node || (contact?.host && node.contains(contact.host))) contact=null;
  }
  function configure(config) {
    cancel();
    // The gateway uses this epoch's priority-sorted indices, before filtering
    // by the hit path, movement axis, or gesture direction.
    preview.swipes={...config,rules:config.rules.map((r,index)=>({...r,index}))};
    // A scrolling descendant still owns its native pan axis. Only suppress
    // browser page panning on the unscrollable part of the live canvas.
    stage.style.touchAction=config.rules.length?"none":"";
  }
  function eligible(p) {
    return live && preview===p.owner && p.key===preview.deviceKey &&
      !$("previewDevices").disabled && !preview.inputs?.open && !(preview.inputs?.active?.flags & 1) && !preview.maskMotion &&
      p.page===previewSession.page && p.popup===previewSession.popup &&
      p.path.every((s,i)=>s.el.isConnected && !!s.el.disabled===(i<p.skip) && s.target &&
        !s.blocked && !preview.active.has(s));
  }
  function point(e) {
    const box=stage.getBoundingClientRect();
    return [Math.floor((e.clientX-box.left)/scale),Math.floor((e.clientY-box.top)/scale)];
  }
  function inside(x,y){return x>=0&&x<1280&&y>=0&&y<800}
  function start(e) {
    cancel();
    if (!live || !preview?.swipes?.rules.length || preview.closeDropdown || !e.isPrimary || e.button!==0) return;
    const [x,y]=point(e);
    if(!inside(x,y))return;
    const nodes=e.composedPath();
    const path=nodes.map(el=>preview.nodes.get(el.id)).filter(s=>s && nodes.includes(s.el));
    // Match swipe.inc: retain the original hit for exclusions, but route
    // through the first enabled ancestor without a disabled key's payload.
    let skip=0;
    while(skip<path.length && path[skip].el.disabled){
      const el=path[skip++].el;
      if(el.dataset.gesture==="block" || el.id===previewSession.popup)return;
    }
    const route=path.slice(skip),host=path[0]?.el,key=!skip && nodes.find(el=>el.swipeKey)?.swipeKey;
    if(route.find(s=>s.el.dataset.gesture)?.el.dataset.gesture==="block")return;
    if(key?.immediate || route.some(({el})=>el.matches('[role=slider],[data-orbit]')) ||
       path.some(({el})=>el.matches('[data-widget=input],[data-widget=keyboard],[data-widget=softkeyboard],[data-widget=pinpad]')))return;
    const p={owner:preview,id:e.pointerId,key:preview.deviceKey,host,path,skip,
      widget:route[0]?.el.id||"",item:key?.item||0,revision:preview.listRevision||0,
      page:previewSession.page,popup:previewSession.popup,
      epoch:preview.swipes.epoch,x,y,time:performance.now()};
    if(!eligible(p) || (p.popup && preview.active.has(preview.nodes.get(p.popup))))return;
    const margins={any:0,left:x,right:1279-x,top:y,bottom:799-y};
    const has=id=>route.some(s=>s.el.id===id);
    p.rules=preview.swipes.rules.filter(r=>
      (!r.page || r.page===p.page) && (!p.popup ? !r.popup : r.popup==="*" || r.popup===p.popup) &&
      (!r.target || r.target===p.widget) && (!r.within || has(r.within)) &&
      !r.exclude?.some(id=>path.some(s=>s.el.id===id)) && margins[r.edge]<r.edge_width);
    if(!p.rules.length)return;
    for(const {el} of route) {
      const css=getComputedStyle(el);
      if(css.overflowX==="scroll" || (css.overflowX==="auto" && el.scrollWidth>el.clientWidth))p.scrollX=true;
      if(el.dataset.widget==="roller" || css.overflowY==="scroll" || (css.overflowY==="auto" && el.scrollHeight>el.clientHeight))p.scrollY=true;
    }
    contact=p;
  }
  function step(e) {
    const p=contact;
    if(!p || p.id!==e.pointerId)return;
    const [endX,endY]=point(e);
    if(!inside(endX,endY))return cancel();
    const dx=endX-p.x,dy=endY-p.y, ax=Math.abs(dx),ay=Math.abs(dy);
    const dist=Math.max(ax,ay),duration=Math.floor(performance.now()-p.time);
    const scroll=ax>ay?p.scrollX:p.scrollY;
    p.rules=p.rules.filter(r=>duration<=r.max_duration && (!scroll || dist<=r.dead_zone));
    if(!p.rules.length)return cancel();
    if(e.type!=="pointerup")return;
    cancel();
    if(!eligible(p)||ax===ay||(p.item && p.revision!==(preview.listRevision||0)))return;
    const direction=ax>ay?(dx<0?"left":"right"):(dy<0?"up":"down");
    let matched=false, accepted=false, endInside;
    for(const r of p.rules){
      if(r.gesture!=="swipe_"+direction || dist<r.min_distance ||
         dist*1000<Math.min(ax,ay)*Math.round(r.direction_ratio*1000))continue;
      matched=true;
      if(r.require_end_inside){
        endInside??=[0,0];
        // Pointer capture preserves the start target. Measure the actual
        // within element at release in the same viewport space as the event.
        const rect=preview.nodes.get(r.within)?.el.getBoundingClientRect();
        if(!rect || e.clientX<rect.left || e.clientX>=rect.right ||
           e.clientY<rect.top || e.clientY>=rect.bottom)continue;
        const word=r.index>>>5;
        endInside[word]=(endInside[word] | (1<<(r.index&31)))>>>0;
      }
      accepted=true;
    }
    if(!matched)return;
    PreviewTouch.cancel();
    e.stopImmediatePropagation();
    e.preventDefault();
    if(!accepted)return;
    const {epoch,x,y,page,popup,widget,item,revision}=p;
    const swipe={epoch,x,y,endX,endY,duration,page,popup,widget,item,revision};
    if(endInside)swipe.endInside=endInside;
    if(p.skip)swipe.hit=p.host.id;
    api("actions/preview","POST",{event:"swipe",draft:p.owner.draft,deviceKey:p.key,swipe})
      .then(result=>{
        if(preview===p.owner && preview.deviceKey===p.key)
          status("手势 · "+(p.key?"执行":"模拟")+(result.log?.length?" · "+result.log.at(-1):"完成"));
      }).catch(err=>{if(preview===p.owner)status(err.message,true)});
  }
  stage.addEventListener("pointerdown",start,true);
  window.addEventListener("pointerdown",e=>{if(!e.isPrimary)cancel()},true);
  window.addEventListener("pointermove",step,true);
  window.addEventListener("pointerup",step,true);
  window.addEventListener("pointercancel",()=>cancel(),true);
  window.addEventListener("blur",()=>cancel());
  document.addEventListener("visibilitychange",()=>cancel());
  root.addEventListener("scroll",e=>cancel(e.target),true);
  return {edit,cancel,configure};
})();
