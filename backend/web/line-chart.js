"use strict";

// Geometry and canvas painting are shared with the archived Qt preview.
// The server has already evaluated all JS and translated the drawing styles.
widgetAdapters.set("line_chart", {
  noFont: true,
  partEditor: true,
  inspect({c,field,section,container}) {
    section("折线图 · 横轴槽位");
    field("point_count","槽位数", "", "number").placeholder="自动 · 1–128";
    field("layout.gap","点间距","auto",String(c.layout?.gap??"").trimStart().startsWith("[[[")?"multiline":"text");
    field("variables","模板变量 · YAML",{},"yaml",true);
    section("纵轴量程");
    for (const [key,label] of [["min","纵轴下限"],["max","纵轴上限"]]) {
      field(key,label,"",String(c[key]??"").trimStart().startsWith("[[[")?"multiline":"text").placeholder="自动";
    }
    for(const [key,label] of [["padding_top","上方留白"],["padding_bottom","下方留白"],["step","取整步长"]]){
      const dynamic=String(c.range?.[key]??"").trimStart().startsWith("[[[");
      field("range."+key,label,"",dynamic?"multiline":"text",dynamic).placeholder=
        key==="step"?"不取整 · 例如 5":"默认 0 · 例如 15% 或 2";
    }
    const rangeHint=el("small",container(),"仅调整自动边界。先按跨度百分比或数值留白，再向外取整到步长的倍数。");
    rangeHint.style.gridColumn="1 / -1";
    section("槽位数据与读数");
    for(const [key,label] of [["show_name","显示名称"],["show_state","显示读数"]]) {
      const dynamic=typeof c[key]==="string";
      field(key,label,key==="show_name",dynamic?"multiline":"checkbox",dynamic);
    }
    if(c.binding!=null) field("binding","旧版绑定 · 优先于 entity","", "text",true);
    const hint=el("small",container(),"单线使用 value，多线使用 value_line_1、value_line_2 等。null 保留槽位并断线。");
    hint.style.gridColumn="1 / -1";
    field("points","槽位数据 · YAML",[],"yaml",true);
    section("折线、圆点与横轴");
    for (const [part,title,key,def] of [["line","折线","width","3px"],["point","圆点","size","9px"],["x_axis","横轴","width","1px"]]){
      field("styles."+part+".color",title+"颜色");
      field("styles."+part+"."+key,title+(part==="point"?"直径":"线宽"),def);
    }
    field("styles.point.border-width","圆点边框宽度","0px");
    field("styles.point.border-color","圆点边框颜色");
    for(const [part,title,size] of [["name","横轴名称",16],["state","端点读数",15]]){
      section(title);
      const s=Object.assign({},...[c.styles?.[part]].flat());
      field("styles."+part+"."+(s.font!=null&&s["font-family"]==null?"font":"font-family"),"字体资源 ID");
      field("styles."+part+".font-size","字号",size+"px");
      field("styles."+part+".color","文字颜色");
    }
    section("图表容器");
    const containerStyle=Object.assign({},...[c.styles?.container].flat());
    const background=containerStyle.background!=null&&containerStyle["background-color"]==null?"background":"background-color";
    for(const [key,label] of [[background,"背景色"],["border","边框"],["border-radius","圆角"],["padding","内边距"],["opacity","透明度"],["box-shadow","外阴影"],["outline","轮廓"],["outline-offset","轮廓偏移"]])
      field("styles.container."+key,label);
  },
  mount(host,node,source) {
    const geo=HMILineChartGeometry;
    const shape=node.options[0]>>>16, count=shape&255, lines=shape>>>8;
    const canvas=el("canvas",host);
    canvas.style.cssText="position:absolute;left:0;top:0;pointer-events:none";
    const model={styles:{x_axis:{color:"#a0aec0"}},points:Array.from({length:count},()=>({
      name:"",showName:true,styles:{name:{color:"#53657a","font-size":16}},
      series:Array.from({length:lines},(_,col)=>({value:null,state:"",showState:false,
        styles:{line:{color:geo.seriesColor(col)},point:{},state:{color:"#233a52","font-size":15}}}))
    }))};
    const labels=new Map();
    // extra_styles was a browser-only feature. Scope it to this widget.
    const extra=cfg(source||node).extra_styles;
    if (extra) {
      const sheet=el("style",host);
      // A single CSSOM rule cannot close the scope and add sibling rules.
      try {
        sheet.sheet.insertRule("@scope (#"+CSS.escape(host.id)+") {"+extra+"}");
      } catch { sheet.remove(); }
    }
    function label(id,part,text,style,x,y) {
      const span=labels.get(id)||el("span",host);
      labels.set(id,span);
      span.className="chart-text chart-"+part;
      span.textContent=text;
      const face=resourceManifest[style["font-family"]];
      const [dx,dy]=(style.transform||"0,0").split(",").map(Number);
      const px=x+(style["margin-left"]||0)-(style["margin-right"]||0)+dx;
      const py=y+(style["margin-top"]||0)+dy;
      Object.assign(span.style,{
        position:"absolute",whiteSpace:"pre",lineHeight:"1.2",pointerEvents:"none",
        left:px+"px",top:py+"px",translate:part==="name"?"-50% 0":"-50% -100%",
        color:style.color,opacity:style.opacity??1,fontSize:style["font-size"]+"px",
        fontFamily:face?.kind==="font"?[face,...(face.fallback||[]).map(k=>resourceManifest[k])].filter(Boolean).map(fontName).join(","):"",
        fontWeight:style["font-weight"]||400,fontStyle:style["font-style"]?"italic":"normal",
        letterSpacing:(style["letter-spacing"]||0)+"px"
      });
      span.hidden=false;
    }
    let frame=0;
    function draw() {
      frame=0;
      if(!host.isConnected)return;
      if(node.options[0]&6)fitOuter(host,node.options[0]&6,model.gap&&count>1?model.gap*(count-1):650,250);
      const w=host.clientWidth,h=host.clientHeight;
      if(!w||!h)return;
      const css=getComputedStyle(host);
      const padding=["Top","Right","Bottom","Left"].map(s=>parseFloat(css["padding"+s])||0);
      const scale=Math.min(window.devicePixelRatio||1,4096/w,4096/h);
      canvas.style.width=w+"px";canvas.style.height=h+"px";
      const width=Math.ceil(w*scale),height=Math.ceil(h*scale);
      if(canvas.width!==width||canvas.height!==height){canvas.width=width;canvas.height=height;}
      const ctx=canvas.getContext("2d");
      ctx.setTransform(scale,0,0,scale,0,0);
      ctx.clearRect(0,0,w,h);
      for(const point of model.points)for(const entry of point.series){
        entry.styles.point.color=entry.pointColor??entry.styles.line.color;
        entry.state=entry.display??entry.raw??"";
      }
      const geometry=geo.calculate(w,h,padding,model);
      geo.paint(ctx,geometry,model.styles);
      for(const span of labels.values())span.hidden=true;
      geometry.points.forEach((p,i)=>{
        if(p.showName&&p.name)label("n"+i,"name",p.name,p.styles.name,p.x,p.nameY);
        p.series.forEach((s,col)=>{
          if(s.y!==null&&s.showState&&s.state)label("s"+(col*count+i),"state",s.state,s.styles.state,s.x,s.stateY);
        });
      });
    }
    function schedule(){if(!frame)frame=requestAnimationFrame(draw);}
    const observer=new ResizeObserver(schedule);
    observer.observe(host);
    variableSurfaces.set(host,schedule);
    host.widgetDispose=()=>{observer.disconnect();cancelAnimationFrame(frame);variableSurfaces.delete(host);};
    schedule();
    host.widgetFallback=(item,prop,value,errors,target)=>{
      if(/^chart_\d+_(value|name|state|gap|min|max|range_padding_top|range_padding_bottom|range_step)$/.test(prop))
        host.widgetUpdate(item,prop,value??"",errors,target);
    };
    return (item,prop,v,errors,target)=>{
      const match=/^chart_(\d+)_(.+)$/.exec(prop);
      if(!match||item)return false;
      const i=Number(match[1]),field=match[2],point=model.points[i%count],entry=point.series[Math.floor(i/count)];
      switch(field){
        case "range_padding_top":case "range_padding_bottom":model[field]=v;break;
        case "min":case "max":case "gap":case "range_step": model[field]=geo.number(v);break;
        case "name":point.name=v;break;
        case "value":entry.value=geo.number(v);entry.raw=v;break;
        case "state":entry.display=v;break;
        case "show_name":point.showName=v==="1";break;
        case "show_state":entry.showState=v==="1";break;
        default:{
          const [part,key]=field.split("_");
          const style=part==="axis"?model.styles.x_axis:part==="name"?point.styles.name:entry.styles[part];
          if(key==="font-family"&&resourceManifest[v]?.kind!=="font"){
            errors.set(target,host.id+" · 未注册字体 ID "+v);
            return true;
          }
          if(field==="point_color")entry.pointColor=v;
          else style[key]=key==="opacity"?Number(v)/255:key.includes("color")||key==="font-family"||key==="transform"?v:Number(v);
        }
      }
      schedule();
      return true;
    };
  }
});

