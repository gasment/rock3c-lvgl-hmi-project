"use strict";

// Only the inspector remembers the expanded example. A live dropdown belongs
// to its preview session, never to the draft or the editor's selection.
let dropdownExample;
// One row editor even for 256 choices. Re-read the YAML before editing so
// unrelated templates, numeric IDs and rows retain their original values.
function editDropdownOptions(n, box, raw) {
  const title=el("label",box,"编辑选项");
  title.className="wide";
  const picker=el("select",title);
  picker.name="_option";
  const id=el("input",el("label",box,"选项 ID"));
  const text=el("input",el("label",box,"显示文字"));
  id.name="_optionId";
  text.name="_optionText";
  const tools=el("div",box);
  tools.className="matrix-tools";
  const buttons=["应用","新增","上移","下移","删除"].map(label=>el("button",tools,label));
  const [apply,add,up,down,remove]=buttons;
  const object=row=>row && typeof row==="object";
  const key=row=>object(row)?row.id:row;
  const label=row=>object(row)?row.text??row.id:row;
  const rows=()=>{
    const options=cfg(n).options;
    return Array.isArray(options)?options:[];
  };
  function refresh(i=0){
    const options=rows();
    picker.replaceChildren();
    options.forEach((r,j)=>el("option",picker,(j+1)+" · "+key(r)).value=j);
    i=picker.selectedIndex=Math.min(i,options.length-1);
    const r=options[i], value=label(r);
    id.value=key(r)??"";
    text.value=typeof value==="object"?"":value??"";
    text.placeholder="留空跟随 ID";
    text.disabled=typeof value==="object" || String(value).includes("\n");
    if(text.disabled){
      text.value="";
      text.placeholder="复合值请用上方 YAML";
    }
    apply.disabled=i<0;
    add.disabled=options.length>=256;
    up.disabled=i<1;
    down.disabled=i>=options.length-1;
    remove.disabled=options.length<2;
  }
  function edit(action){
    if(!raw.checkValidity()) return raw.reportValidity();
    const data=cfg(n), options=rows(), i=picker.selectedIndex;
    const old=options[i], values={options};
    let next=i;
    if(action===add){
      let k=options.length+1;
      while(options.some(r=>String(key(r))==="option_"+k)) k++;
      next=options.push({id:"option_"+k,text:"选项 "+k})-1;
    }else if(i<0 || i>=options.length) return;
    else if(action===apply || action===remove){
      const selected=data.selected!=null && String(data.selected)===String(key(old));
      if(action===remove) {
        options.splice(i,1);
        if(selected) values.selected="";
      }else{
        const k=id.value.trim();
        if(!k || options.some((r,j)=>j!==i&&String(key(r))===k))
          return status("选项 ID 不能为空或重复",true);
        const row=object(old)?{...old}:{id:old};
        if(String(row.id)!==k) {
          row.id=k;
          if(selected) values.selected=k;
        }
        if(!text.disabled && text.value!==String(label(old))) {
          if(text.value) row.text=text.value;
          else delete row.text;
        }
        options[i]=row;
      }
    }else {
      next=i+(action===up?-1:1);
      [options[next],options[i]]=[options[i],options[next]];
    }
    change(()=>patch(n,values));
    const target=$("fields").querySelector('[name="_option"]');
    if(target){
      target.selectedIndex=Math.min(next,options.length-1);
      target.onchange();
    }
  }
  picker.onchange=()=>refresh(picker.selectedIndex);
  buttons.forEach(b=>{b.type="button";b.onclick=()=>edit(b);});
  raw.addEventListener("change",()=>{if(raw.checkValidity())refresh();});
  refresh();
}
widgetAdapters.set("dropdown", {
  noFont:true, partEditor:true, handlesGestures:true, changeAction:true, noCarousel:true,
  events:[["on_open","展开列表"],["on_close","收起列表"]],
  css:"div[data-widget=dropdown]{display:flex;align-items:center;gap:8px;touch-action:none;user-select:none}" +
    "div[data-widget=dropdown]>[data-part]{white-space:nowrap;overflow:hidden;text-overflow:ellipsis;pointer-events:none}" +
    "div[data-widget=dropdown]>[data-part=text]{flex:1;min-width:0}" +
    "div[data-widget=dropdown]>[data-part=indicator]{flex:none}",
  inspect({n,c,field,section,container}) {
    section("下拉选项");
    ChoiceOptions.inspect({n,c,field,fixedEditor:raw=>editDropdownOptions(n,container(),raw)});
    field("placeholder","未选中提示","请选择","multiline",true);
    if (!c.items_path) field("empty_text","空列表文字","暂无选项","multiline",true);
    field("disabled","禁用 · 支持绑定",false,"yaml",true);
    inspectOptimistic(n,c,field);
    section("展开列表");
    const example = field("_expanded","画布展开示例",dropdownExample===n.uid,"checkbox");
    example.onchange = () => {
      dropdownExample = example.checked ? n.uid : null;
      root.getElementById(n.id)?.editFocus?.(true);
    };
    const dir=field("direction","展开方向","auto",["auto","top","bottom","left","right"]);
    ["自动","向上","向下","向左","向右"].forEach((s,i)=>dir.options[i].textContent=s);
    field("visible_rows","最多可见行数",5,"number");
    field("row_height","行高 px",44,"number");
    field("list_width","列表宽度 px · 自动跟随","auto");
    field("list_gap","列表间距 px",4,"number");
    field("close_on_select","选中后收起",true,"checkbox");
    field("close_on_outside","点外部收起",true,"checkbox");
    field("symbol.enabled","显示展开符号",true,"checkbox",true);
    field("symbol.closed","收起符号","").placeholder="默认向下";
    field("symbol.opened","展开符号","").placeholder="默认向上";
    for (const [phase,name,ms] of [["enter","展开",150],["exit","收起",100]]) {
      field("list_animation."+phase+"Effect",name+"效果","fade",["none","fade","zoom","top","bottom"]);
      field("list_animation."+phase+"Duration",name+"时长 ms",ms,"number");
    }
    section("下拉样式");
    el("small",container(),"主体、文字与符号支持 default、opened、focused、pressed、disabled。字体与字号放在 default，普通行背景放在列表。").style.gridColumn="1 / -1";
    for (const [k,title] of [["container","主体"],["text","文字"],["symbol","符号"],["list","列表 · default"],["items","选项 · default / selected / pressed / selected_pressed"]])
      field("styles."+k,title,{},"yaml",true);
  },
  mount(d,n,source,data) {
    const s=n.roller, cfg=s.Dropdown, owner=live ? preview : null;
    const spec=data.interactions?.[n.id] || {};
    const slots=ChoiceOptions.slots(s.Count);
    const strings={placeholder:"请选择",empty:"暂无选项",closed:"",opened:""};
    const caption=el("span",d), arrow=cfg.Symbol && el("span",d);
    caption.dataset.part="text";
    if(arrow) arrow.dataset.part="indicator";
    d.setAttribute("role","combobox");
    d.setAttribute("aria-haspopup","listbox");
    const styles=new Map(), faces=new Map(), scrollbar={};
    const normal=document.createElement("span").style, main=document.createElement("span").style;
    normal.cssText=d.style.cssText;
    const keys=new Set();
    for(const {part,state,style} of n.partStyles || []){
      const key=part+"/"+state;
      styles.set(key,(styles.get(key)||"")+";"+style);
      if(part==="main") {
        main.cssText=style;
        for(const name of main) keys.add(name);
      }
    }
    function css(part,states) {
      return states.map(state=>{
        const key=part+"/"+state;
        return (styles.get(key)||"")+(faces.has(key)?";font-family:"+faces.get(key):"");
      }).join(";");
    }
    let rows=[], index=-1, confirmed="", pending="", timer;
    let layer, list, options, animation, opened=false, pressed=false, hot=-1;
    let dirty=true, queued=false, disposed=false, motionFrame=0;
    function paint() {
      const active=["default",opened&&"checked",d.matches(":focus")&&"focused",pressed&&"pressed",d.disabled&&"disabled"].filter(Boolean);
      main.cssText=normal.cssText+";"+css("main",active);
      for(const key of keys) d.style.setProperty(key,main.getPropertyValue(key),main.getPropertyPriority(key));
      d.setAttribute("aria-expanded",String(opened));
      d.dataset.selected=rows[index]?.id || "";
      if(arrow){
        arrow.style.cssText=css("indicator",active);
        arrow.textContent=opened ? (strings.opened || "▲") : (strings.closed || "▼");
        StyleMotion.parts(d,arrow);
      }else StyleMotion.parts(d);
      if(opened) layout();
    }
    function sync() {
      if(disposed) return;
      const rebuilt=dirty;
      if(dirty){
        if(list) PreviewTouch.cancel(list);
        rows=ChoiceOptions.rows(slots);
        dirty=false;
        if(!rows.length) close("auto");
        else if(opened) populate();
      }
      const find=id=>ChoiceOptions.index(rows,id,s.Numeric);
      const ack=find(confirmed);
      if(find(pending)<0 || ack===find(pending)) clearPending();
      const old=index;
      index=pending ? find(pending) : ack;
      const value=rows[index]?.text ?? (rows.length ? strings.placeholder : strings.empty);
      if(caption.textContent!==value) caption.textContent=value;
      paint();
      if(opened){
        if(rebuilt || old!==index) reveal();
      }else if(!owner && source?.uid===selected) d.editFocus?.(true);
    }
    function clearPending(){
      clearTimeout(timer);
      pending="";
    }
    function active(){
      const node=owner?.nodes.get(d.id);
      return owner && owner===preview && live && !d.disabled && rows.length &&
        node?.target && !node.blocked && !owner.active.has(node) &&
        (!owner.modal || owner.modal.contains(d));
    }
    function send(key,event,origin,to=index) {
      if(!owner || owner!==preview || !live || owner.deviceKey!==key || $("previewDevices").disabled) return;
      const from=rows[index] || {index:-1,id:"",text:""};
      api("actions/preview","POST",{
        draft:data.draft,deviceKey:key,widget:n.id,event,
        dropdown:{event,source:origin,from,to:rows[to]||from,revision:owner.listRevision||0}
      }).catch(e=>{if(owner===preview)status(e.message,true);});
    }
    function select(p,i) {
      if(i!==index){
        if(s.Change) send(p.key,"change","tap",i);
        if(!s.Bound) confirmed=rows[i].id;
        else if(s.Optimistic){
          clearPending();
          pending=rows[i].id;
          timer=setTimeout(()=>{ clearPending(); sync(); },s.Timeout);
        }
        sync();
      }
      if(cfg.CloseOnSelect) close("select");
    }

    // The list is a sibling of scene roots. It escapes clipping and scrolling
    // ancestors while retaining the same scale and live CSS variables.
    function populate() {
      for(const option of options) {
        StyleMotion.dispose(option);
        option.remove();
      }
      options=rows.map(({text,id})=>{
        const option=el("div",list,text);
        option.dataset.option=id;
        option.setAttribute("role","option");
        return option;
      });
    }
    function paintOption(i) {
      if(!options?.[i]) return;
      const opt=options[i], checked=i===index;
      const state=[checked&&"checked",hot===i&&"pressed",checked&&hot===i&&"checked_pressed"].filter(Boolean);
      opt.setAttribute("aria-selected",String(checked));
      opt.style.cssText=css("selected",state)+";position:relative;white-space:nowrap;text-overflow:ellipsis;"+
        "height:var(--hmi-dd-row);line-height:var(--hmi-dd-row)";
      StyleMotion.parts(opt);
    }
    function highlight(i) {
      const prev=hot;
      hot=i;
      paintOption(prev);
      paintOption(hot);
    }
    function layout(repaint=true) {
      const stage=$("stage"), view=stage.getBoundingClientRect(), anchor=d.getBoundingClientRect();
      const left=Math.round((anchor.left-view.left)/scale), top=Math.round((anchor.top-view.top)/scale);
      const width=Math.round(anchor.width/scale), height=Math.round(anchor.height/scale);
      const w=stage.clientWidth, h=stage.clientHeight, gap=cfg.Gap;
      // Clearing cssText here also clears explicit height. Any subsequent
      // layout read can then clamp scrollTop to zero on a CSS refresh.
      for(const name of d.style) if(name.startsWith("--hmi-js-"))
        list.style.setProperty(name,d.style.getPropertyValue(name));
      if(faces.has("list/default")) list.style.fontFamily=faces.get("list/default");
      const style=getComputedStyle(list);
      const row=Math.max(s.Height,Math.ceil(parseFloat(style.lineHeight)||parseFloat(style.fontSize)));
      list.style.setProperty("--hmi-dd-row",row+"px");
      const extra=["paddingTop","paddingBottom","borderTopWidth","borderBottomWidth"].reduce((sum,k)=>sum+parseFloat(style[k]),0);
      const dw=Math.min(w,cfg.Width||width);
      let dh=Math.min(h,row*Math.min(s.Rows,rows.length)+extra);
      const below=h-top-height-gap;
      const direction=cfg.Direction || (below<dh && top-gap>below ? 1 : 2);
      if(direction<=2){
        const room=direction===1?top-gap:below;
        if(room>=row) dh=Math.min(dh,room);
      }
      const x=direction===3 ? left-gap-dw : direction===4 ? left+width+gap : left;
      const y=direction===1 ? top-gap-dh : direction===2 ? top+height+gap : top;
      list.dataset.direction=["","top","bottom","left","right"][direction];
      Object.assign(list.style,{
        left:Math.max(0,Math.min(w-dw,x))+"px",top:Math.max(0,Math.min(h-dh,y))+"px",
        width:dw+"px",height:dh+"px"
      });
      if(repaint) options.forEach((_,i)=>paintOption(i));
      StyleMotion.parts(list);
    }
    function reveal() {
      const option=options[index];
      if(option) list.scrollTop=index*option.offsetHeight;
      else list.scrollTop=0;
    }
    function move(enter) {
      animation?.cancel();
      const effect=enter?cfg.EnterEffect:cfg.ExitEffect;
      const duration=enter?cfg.EnterDuration:cfg.ExitDuration;
      if(!owner || !effect || !duration) {
        if(!enter) disposeList();
        return;
      }
      const transform=({3:"scale(.92)",6:"translateY(-12px)",7:"translateY(12px)"})[effect]||"none";
      animation=list.animate([{opacity:0,transform},{opacity:getComputedStyle(list).opacity,transform:"none"}],
        {duration,easing:"ease-in-out",direction:enter?"normal":"reverse"});
      if(!enter) animation.onfinish=disposeList;
    }
    function disposeList() {
      if(!layer) return;
      animation?.cancel();
      cancelAnimationFrame(motionFrame);
      resize.unobserve(d);
      root.removeEventListener("scroll",reposition,true);
      root.removeEventListener("transitionrun",followMotion,true);
      PreviewTouch.cancel(layer);
      list.widgetDispose?.();
      StyleMotion.dispose(list);
      for(const option of options) StyleMotion.dispose(option);
      layer.remove();
      layer=list=options=animation=null;
      if(owner?.closeDropdown===close) delete owner.closeDropdown;
    }
    function reposition(e) {
      if(opened && (!e || e.target.contains(d))) layout(false);
    }
    // A translated ancestor does not produce a ResizeObserver notification.
    // Tick only while an existing position/size transition is still running.
    function followMotion(e) {
      if(!opened || motionFrame || !e.target.contains(d)) return;
      const changesBox=a=>a instanceof CSSTransition &&
        /^(transform|translate|left|top|width|height)$/.test(a.transitionProperty);
      function follow(){
        motionFrame=0;
        if(!opened) return;
        reposition();
        for(let p=d;p;p=p.parentElement){
          if(!p.getAnimations().some(changesBox)) continue;
          motionFrame=requestAnimationFrame(follow);
          break;
        }
      }
      motionFrame=requestAnimationFrame(follow);
    }
    const resize=new ResizeObserver(()=>reposition());
    function close(origin="auto") {
      if(!opened) {
        if(origin==="auto") disposeList();
        return;
      }
      opened=false;
      PreviewTouch.cancel(layer);
      paint();
      if(owner && cfg.Close) send(owner.deviceKey,"close",origin);
      if(origin==="auto") disposeList();
      else move(false);
    }
    function open() {
      if(opened || !rows.length) return;
      owner?.closeDropdown?.();
      if(owner?.inputs?.active) owner.inputs.focus(null);
      disposeList();
      opened=true;
      layer=el("div",root);
      layer.dataset.dropdown=n.id;
      layer.style.cssText="position:absolute;inset:0;z-index:6;pointer-events:"+(owner?"auto":"none")+";touch-action:none";
      list=el("div",layer);
      list.setAttribute("role","listbox");
      // The detached list must not inherit the editor shell's 1.5 line height.
      list.style.cssText=css("list",["default"])+";line-height:normal;position:absolute;overflow-x:hidden;overflow-y:auto;overscroll-behavior:contain";
      options=[];
      populate();
      paint();
      mountScrollbars(list);
      for(const [k,v] of Object.entries(scrollbar)) list.updateScrollbar(k,v);
      reveal();
      resize.observe(d);
      root.addEventListener("scroll",reposition,true);
      root.addEventListener("transitionrun",followMotion,true);
      if(!owner) return;
      owner.closeDropdown=close;
      move(true);
      if(cfg.Open) send(owner.deviceKey,"open","tap");
      PreviewTouch.bind(list,{
        active:()=>opened&&active(),
        preventDefault:true,
        begin(p,e){
          PreviewSwipes.cancel();
          p.top=list.scrollTop;
          p.index=options.indexOf(e.target);
          highlight(p.index);
        },
        scroll(p,e,dy){list.scrollTop=p.top-dy;},
        disarm(){highlight(-1);},
        tap(p,e){
          if(p.index>=0 && options[p.index]===root.elementFromPoint(e.clientX,e.clientY)) select(p,p.index);
        },
        finish(){highlight(-1);}
      });
      PreviewTouch.bind(layer,{
        active:()=>opened&&active(),preventDefault:true,tapSlop:true,
        begin(){PreviewSwipes.cancel();},
        tap(p){
          const r=d.getBoundingClientRect();
          if(p.x>=r.left && p.x<r.right && p.y>=r.top && p.y<r.bottom) {
            if(spec.Mask&1) send(p.key,"tap","tap");
            close("tap");
          } else if(cfg.CloseOnOutside) close("outside");
        }
      });
    }
    if(owner) {
      d.tabIndex=0;
      d.addEventListener("focus",paint);
      d.addEventListener("blur",paint);
      d.oncontextmenu=e=>e.preventDefault();
      PreviewTouch.bind(d,{
        active,preventDefault:true,tapSlop:true,
        begin(){pressed=true;paint();},
        holdMS:spec.HoldMS,
        hold:spec.Mask&2 ? p=>send(p.key,"hold","tap") : null,
        tap(p){
          if(spec.Mask&1) send(p.key,"tap","tap");
          open();
        },
        finish(){pressed=false;paint();}
      });
      d.cancelGesture=()=>{
        PreviewTouch.cancel(d);
        if(layer) PreviewTouch.cancel(layer);
      };
      d.onSceneHide=()=>{
        d.cancelGesture();
        close();
        clearPending();
        sync();
      };
    } else if(source) d.editFocus=focus=>{
      if(!focus && dropdownExample===source.uid) dropdownExample=null;
      if(focus && dropdownExample===source.uid && getComputedStyle(d).visibility!=="hidden") {
        if(opened) layout(false); else open();
      }
      else close();
    };
    d.updateScrollbar=(key,value)=>{
      scrollbar[key]=value;
      list?.updateScrollbar(key,value);
    };
    variableSurfaces.set(d,paint);
    d.widgetDispose=()=>{
      disposed=true;
      d.cancelGesture?.();
      clearPending();
      disposeList();
      resize.disconnect();
    };
    d.widgetFallback=(item,prop,value)=>{
      if(prop.startsWith("roller_") && value!=null) d.widgetUpdate(item,prop,value);
    };
    paint();
    return (_,prop,value)=>{
      if(prop==="disabled"){
        if(owner) d.tabIndex=value?-1:0;
        if(value){
          close();
          clearPending();
        }
        sync();
        return true;
      }
      if(prop.startsWith("font_resource:")){
        const [,part,state]=prop.split(":");
        const font=resourceManifest[value];
        if(font?.kind==="font")
          faces.set(part+"/"+state,[font,...(font.fallback||[]).map(id=>resourceManifest[id])].map(fontName).join(","));
        paint();
        return true;
      }
      if(!prop.startsWith("roller_")) return false;
      const v=ChoiceOptions.value(prop,value);
      const [,key,i]=prop.split("_");
      if(key==="selected") confirmed=v;
      else if(Object.hasOwn(strings,key)) strings[key]=v;
      else if(slots[i] && slots[i][key]!==v){
        slots[i][key]=v;
        dirty=true;
      }
      if(!queued) {
        queued=true;
        queueMicrotask(()=>{queued=false;sync();});
      }
      return true;
    };
  },
});
