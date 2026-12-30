"use strict";

(() => {
  // Share in-flight requests and parsed geometry, but never camera or input state.
  const pool = new Map();
  function acquire(asset) {
    let entry = pool.get(asset.hash);
    if (!entry) {
      const controller = new AbortController();
      const bytes = fetch(assetUrl(asset), {signal:controller.signal}).then(response => {
        if (!response.ok) throw Error("模型资源读取失败 ("+response.status+")");
        return response.arrayBuffer();
      });
      entry = {bytes, controller, refs:0};
      pool.set(asset.hash, entry);
    }
    entry.refs++;
    return {bytes:entry.bytes, release() {
      if (--entry.refs) return;
      queueMicrotask(() => {
        if (entry.refs) return;
        pool.delete(asset.hash);
        entry.controller.abort();
      });
    }};
  }
  function selectModel(n, src, asset) {
    const c=cfg(n), edits={src};
    if(c.view && (src==="none" || typeof c.view==="string" && asset?.model && !asset.model.views?.includes(c.view)))edits.view="";
    // Keep user actions unless the destination really has no matching ID.
    if(c.devices && asset?.model){
      const ids=new Set((asset.model.devices||[]).map(d=>d.id));
      const lost=Object.keys(c.devices).filter(id=>!ids.has(id));
      if(lost.length){
        if(!confirm("新模型缺少 "+lost.join("、")+"。切换时移除这些设备的绑定和动作？")) return false;
        edits.devices=Object.fromEntries(Object.entries(c.devices).filter(([id])=>ids.has(id)));
      }
    }else if(src==="none" && c.devices)edits.devices="";
    patch(n,edits);
  }
  widgetAdapters.set("model_3d",{
    ownImage:true, noMovie:true, noFont:true, deviceActions:true, handlesGestures:true, fixedViewport:true,
    acceptAsset(n,id,a){
      if(a.kind!=="model_3d")throw Error("请选择 .hmi3d 模型");
      return selectModel(n,id,a);
    },
    inspect({n,c,field,section,modelIDs,container,onResources}){
      section("三维模型");
      const src=c.src || "none";
      let manifest;
      const select=field("src","模型资源","none",Array.from(new Set(["none",...modelIDs,src])),true);
      select.options[0].textContent="选择模型资源";
      select.onchange=()=>{
        const id=select.value;
        if(editor && !editor.reportValidity()){select.value=src;return;}
        if(id==="none" && Object.keys(cfg(n).devices||{}).length &&
            !confirm("清空模型时一并移除设备绑定和动作？")){select.value=src;return;}
        change(()=>{
          if(selectModel(n,id,manifest[id])===false){select.value=src;return false;}
        });
      };
      const add=el("button",container(),"＋ 新增模型资源");
      add.type="button";add.onclick=()=>openAssets(n);
      section("相机视角");
      const view=field("view","初始视角","",[],true);
      const fields=$("fields");
      const angleText=el("small",container());
      angleText.style.gridColumn="1/-1";
      const adjust=el("button",container(),"调整视角");
      const apply=el("button",container(),"设为初始视角");
      const reset=el("button",container(),"预览回正");
      const restore=el("button",container(),"使用模型默认");
      let target,editing=false;
      // Legacy model presets can lie outside the editable angle limits.
      function snap(angle){
        const a=angle.yaw%360;
        const yaw=a>180?a-360:a< -180?a+360:a;
        const pitch=Math.max(17,Math.min(90,angle.pitch));
        return {yaw:+yaw.toFixed(2),pitch:+pitch.toFixed(2)};
      }
      function report(angle){
        angleText.textContent=angle?"水平 "+angle.yaw.toFixed(2)+"° · 俯仰 "+angle.pitch.toFixed(2)+"°"+
            (editing?" · 在画布上拖动模型后设为初始视角":""):"等待模型画布";
      }
      function toggle(active){
        editing=active;
        adjust.textContent=active?"取消调整":"调整视角";
        apply.disabled=!active;
        target?.modelEdit(active);
        if(!active)target?.modelCommand({kind:0,ms:0});
        report(target?.modelCamera());
      }
      fields.cameraInspector={
        id:n.id, report,
        attach(node){
          target=node;
          adjust.disabled=reset.disabled=!node;
          toggle(false);
        },
        detach(node){if(node===target)this.attach(null);},
        close(){if(editing)toggle(false);}
      };
      const mounted=root.getElementById(n.id);
      fields.cameraInspector.attach(mounted?.modelEdit?mounted:null);
      for(const button of [adjust,apply,reset,restore])button.type="button";
      adjust.onclick=()=>toggle(!editing);
      apply.onclick=()=>{
        const angle=target?.modelCamera();
        if(angle)change(()=>patch(n,{view:snap(angle)}));
      };
      restore.disabled=!c.view;
      restore.onclick=()=>change(()=>patch(n,{view:""}));
      reset.onclick=()=>{
        const a=cfg(n).auto_reset;
        target?.modelCommand({kind:0,ms:a?.duration??600,easing:a?.easing??"ease-in-out"});
      };
      view.onchange=()=>{
        const value=view.value==="@custom"?snap(target?.modelCamera()||{yaw:-145,pitch:34}):view.value;
        change(()=>patch(n,{view:value}));
      };
      if(c.view && typeof c.view==="object"){
        for(const [k,label,min,max] of [["yaw","水平角 °",-180,180],["pitch","俯仰角 °",17,90]]){
          const input=field("view."+k,label,"","number");
          input.min=min;input.max=max;input.step="0.01";
        }
      }
      const auto=field("auto_reset.enabled","自动回正",c.auto_reset!=null,"checkbox");
      auto.onchange=()=>change(()=>patch(n,{"auto_reset.enabled":auto.checked}));
      field("reset_on_hide","隐藏后回正",false,"checkbox");
      if(auto.checked){
        const delay=field("auto_reset.delay","等待 ms",5000,"number");
        const duration=field("auto_reset.duration","回正时长 ms",600,"number");
        delay.min=duration.min=0;
        delay.max=3600000;duration.max=10000;
        field("auto_reset.easing","缓动","ease-in-out",["linear","ease-in","ease-out","ease-in-out"],true);
      }
      section("交互与光照");
      field("hotspots","显示设备热点",true,"checkbox");
      const gate=field("disabled","禁用交互",false,typeof c.disabled==="object"||typeof c.disabled==="string"?"yaml":"checkbox");
      gate.title="禁用后不可拖动或点击热点";
      for(const [key,title,hint] of [
        ["ambient_level","环境光强度 · 0～100，直接映射","50"],
        ["ambient_lux","传感器照度 · lx，自动映射","entity: panel.illuminance"]
      ]){
        const input=field(key,title,null,"yaml",true);
        input.rows=2;
        if(c[key]==null){input.value="";input.refreshCode?.();}
        input.placeholder=hint;
        input.title="二选一，可填数值、实体映射、CSS 变量或模板。留空或读数不可用时跟随夜间光照。";
      }
      const tip=el("small",container(),"强度与照度任选其一。用模板校准传感器时，填环境光强度。");
      tip.style.gridColumn="1 / -1";
      const night=field("night","夜间光照 · 无有效照度时生效，始终控制热点配色",false,"yaml",true);
      night.rows=2;
      const bound=src!=="none";
      if(bound)section("模型设备");
      const list=el("div",container());
      list.style.cssText="grid-column:1/-1;display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px";
      const help=el("small",container());
      help.style.gridColumn="1 / -1";
      const editor=bound && field("devices","设备绑定与动作 · YAML",{},"yaml",true);
      function syncButtons(){
        const devices=cfg(n).devices||{};
        for(const row of list.children)row.disabled=Object.hasOwn(devices,row.value);
      }
      if(editor)editor.addEventListener("change",syncButtons);
      let fingerprint;
      onResources(resources=>{
        manifest=resources;
        const info=bound && resources[src]?.model;
        const key=JSON.stringify(info||null);
        if(key===fingerprint)return;
        fingerprint=key;
        const initial=cfg(n).view;
        const chosen=typeof initial==="string"?initial:"";
        view.replaceChildren();
        el("option",view,info?.initial?"默认 · "+info.initial:"模型默认").value="";
        for(const name of new Set([...(info?.views||[]),chosen]))if(name)el("option",view,name).value=name;
        el("option",view,"自定义角度").value="@custom";
        view.value=initial && typeof initial==="object"?"@custom":chosen;
        view.disabled=!info;
        list.replaceChildren();
        list.hidden=!info?.devices?.length;
        help.textContent=!bound?"在资源管理中登记转换后的 .hmi3d 文件。"
          :!info?"等待模型资源信息…":!info.devices?.length?"此模型没有可配置设备。"
          :"点击设备名添加配置。填写 entity 即可跟随实体，state 可覆盖状态，tap_action 设置热点动作。";
        for(const dev of info?.devices||[]){
          const row=el("button",list,dev.id+" · "+(dev.flows?"空调":dev.lights?"灯光":"设备"));
          row.type="button";
          row.value=dev.id;
          row.title=(dev.anchors||[]).join(" / ");
          row.style.overflowWrap="anywhere";
          row.onclick=()=>{
            if(!editor.reportValidity())return;
            const devices=cfg(n).devices||{};
            if(Object.hasOwn(devices,dev.id))return;
            change(()=>patch(n,{devices:{...devices,[dev.id]:{}}}));
          };
        }
        syncButtons();
      });
    },
    mount(d,n,source,data){
      const model=n.model_3d, asset=resourceManifest[model?.src], owner=live?preview:null;
      const host=el("div",d);
      host.style.cssText="position:relative;width:100%;height:100%;pointer-events:none";
      const note=el("small",host,"正在加载三维模型…");
      note.style.cssText="display:grid;place-items:center;text-align:center;position:absolute;inset:0;background:#8eacc026;color:#6383a1;font-size:16px";
      if(!asset?.model){
        if(!owner)note.textContent=model?.src==="none"?"选择三维模型资源":"模型资源不可用";
        else note.remove();
        return ()=>false;
      }
      const resource=acquire(asset), states=Object.create(null);
      const ids=model.devices||[], buttons=data.interactions?.[n.id]?.Buttons||[];
      let night=false, ambient_level, viewer, disposed=false, key, adjusting=false, pending;
      const inspector=()=>!owner && $("fields").cameraInspector?.id===n.id ? $("fields").cameraInspector : null;
      d.modelCommand=cmd=>{if(viewer)viewer.command(cmd);else pending=cmd;};
      function options(){
        return {view:model.view,night,ambient_level,states,hotspots:model.hotspots,interactive:owner?!d.disabled:adjusting};
      }
      function failure(message){
        if(disposed)return;
        note.textContent=String(message);
        host.replaceChildren(note);
        status(n.id+" · "+message,true);
      }
      function remember(){key=owner?.deviceKey;}
      if(owner){
        d.dataset.orbit="";
        d.addEventListener("pointerdown",remember,true);
      }
      async function onTap(id,anchor){
        const node=owner?.nodes.get(n.id), item=ids.indexOf(id)+1;
        if(!item || !live || disposed || !owner || owner!==preview || d.disabled || !d.isConnected ||
           !node?.target || node.blocked || owner.active.has(node) || (owner.modal&&!owner.modal.contains(d)) ||
           key!==owner.deviceKey || $("previewDevices").disabled || !buttons.some(b=>b.ID===id && (b.Mask&1)))return;
        const deviceKey=key, title=n.id+" · "+id+"."+anchor;
        try {
          const result=await api("actions/preview","POST",{draft:data.draft,deviceKey,widget:n.id,event:"tap",item,text:anchor});
          if(preview===owner && deviceKey===owner.deviceKey)
            status(title+(deviceKey?" · 执行完成":" · 模拟完成")+(result.log?.length?" · "+result.log.at(-1):""));
        }catch(e){if(preview===owner)status(title+" · "+e.message,true);}
      }
      resource.bytes.then(bytes=>{
        if(disposed)return;
        note.remove();
        viewer=HMIModel3D.mount(host,bytes,{...options(),onTap,onError:failure,camera:model.camera,
          auto_reset:owner?model.auto_reset:null,reset_on_hide:model.reset_on_hide,
          touch:owner?undefined:false,onCamera:owner?undefined:angle=>inspector()?.report(angle)});
        d.modelCamera=viewer.camera;
        if(owner){
          if(pending)viewer.command(pending);
        }else{
          d.modelEdit=active=>{adjusting=active;viewer.update(options());};
          inspector()?.attach(d);
        }
      }).catch(e=>failure(e.message));
      d.widgetDispose=()=>{
        if(disposed)return;
        disposed=true;
        if(d.modelEdit)inspector()?.detach(d);
        d.removeEventListener("pointerdown",remember,true);
        viewer?.destroy();
        resource.release();
      };
      d.widgetFallback=(_,prop,v)=>d.widgetUpdate("",prop,v);
      return (_,prop,v)=>{
        if(prop==="night")night=v===true||v===1||v==="true";
        else if(prop==="ambient_level")ambient_level=v;
        else if(prop.startsWith("model_state_")){
          const id=ids[Number(prop.slice(12))];
          if(id)states[id]=v;
        }else if(prop!=="disabled")return false;
        viewer?.update(options());
        return true;
      };
    }
  });
})();
