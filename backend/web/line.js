"use strict";

function mountLineSegments(d,count) {
  const ns = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(ns,"svg");
  svg.style.cssText = "position:absolute;inset:0;width:100%;height:100%;pointer-events:none;overflow:visible;fill:none";
  const segments = Array.from({length:count-1},()=>document.createElementNS(ns,"polyline"));
  for (const segment of segments) svg.append(segment);
  d.prepend(svg);
  const points = Array.from({length:count},()=>[0,0]);
  let odd;
  function draw(j) {
    const segment=segments[j];
    if (!segment) return;
    const a=points[j], b=points[j+1];
    const vertical=a[0]===b[0], horizontal=a[1]===b[1];
    segment.style.display=vertical && horizontal ? "none" : "";
    segment.setAttribute("points",a+" "+b);
    segment.style.translate=odd && horizontal ? "0px 0.5px" : odd && vertical ? "0.5px 0px" : "none";
  }
  const syncStroke = width => {
    const parity = width%2;
    if (odd===parity) return;
    odd=parity;
    for(let i=0;i<segments.length;i++) draw(i);
  };
  function setPoint(prop,value) {
    const match = /^point(\d+)_([xy])$/.exec(prop);
    if (!match) return false;
    const i = Number(match[1]);
    if(i>=count)return false;
    points[i][match[2]==="x"?0:1] = Math.max(-32768,Math.min(32767,Number(value)));
    draw(i-1);
    draw(i);
    return true;
  }
  return {points,svg,draw,syncStroke,setPoint};
}

// A matrix line occupies one layout slot. Its SVG never participates in hit testing.
function mountKeyLine(body,spec,onSize){
  const node=el("span",body);
  node.dataset.run="line";
  const {points,svg,draw,syncStroke,setPoint}=mountLineSegments(node,spec.count || 2);
  let pending=false;
  function sync(){
    const width=Math.min(32767,Math.max(0,Math.round(parseFloat(getComputedStyle(svg).strokeWidth)||0)));
    let w=spec.width,h=spec.height;
    if(!spec.count){
      const half=Math.floor(width/2);
      points[0]=w?[0,half]:[half,0];
      points[1]=w?[w,half]:[half,h];
      draw(0);
      w||=Math.max(1,width);
      h||=Math.max(1,width);
    }else{
      if(!w)w=Math.max(1,...points.map(p=>p[0]));
      if(!h)h=Math.max(1,...points.map(p=>p[1]));
    }
    syncStroke(width);
    if(node.style.width!==w+"px" || node.style.height!==h+"px"){
      node.style.width=w+"px";
      node.style.height=h+"px";
      onSize();
    }
  }
  function schedule(){
    if(pending)return;
    pending=true;
    queueMicrotask(()=>{pending=false;sync();});
  }
  return {node,schedule,update(prop,v){
    if(!spec.count || !setPoint(prop,v))return false;
    if(!spec.width || !spec.height)schedule();
    return true;
  }};
}

widgetAdapters.set("line", {
  css: "div:where([data-widget=line]){stroke:white;stroke-width:3px;stroke-linecap:butt;overflow:visible}",
  noFont: true,
  inspect({n,c,field,section,container}) {
    section("折线坐标 · 相对左上角（px）");
    const count = Array.isArray(c.points) ? c.points.length : 0;
    function control(title,disabled,edit) {
      const button = el("button",container(),title);
      button.type = "button";
      button.disabled = disabled;
      button.onclick = () => {
        // Read again after the focused field's change event.
        const points = cfg(n).points;
        const list = Array.isArray(points) ? points : [];
        edit(list);
        change(()=>patch(n,{points:list}));
      };
    }
    function insert(list,at) {
      const prev = list[at-1], next = list[at];
      const point = {};
      for (const axis of ["x","y"]) {
        const a = Number(prev?.[axis]), b = Number(next?.[axis]);
        point[axis] = !Number.isFinite(a) ? 0 : Number.isFinite(b)
          ? Math.round((a+b)/2) : Math.min(32767,a+(axis==="x"?10:0));
      }
      list.splice(at,0,point);
    }
    control("添加坐标点",count>=18432,list=>insert(list,list.length));
    el("small",container(),count+" 个点 · "+Math.max(0,count-1)+" 段");
    for (let i=0; i<count; i++) {
      for (const axis of ["x","y"]) {
        const value = c.points?.[i]?.[axis];
        const dynamic = value != null && !Number.isInteger(Number(value));
        const input = field("points."+i+"."+axis, "点 "+(i+1)+" · "+axis.toUpperCase(), "", dynamic ? "yaml" : "number", dynamic);
        if (!dynamic) {
          input.required = true;
          input.min = "-32768";
          input.max = "32767";
          input.addEventListener("change", e=>{
            if (!input.reportValidity()) e.stopImmediatePropagation();
          }, true);
        }
      }
      control("在点 "+(i+1)+" 后插入",count>=18432,list=>insert(list,i+1));
      control("删除点 "+(i+1),count<=2,list=>list.splice(i,1));
    }
    section("线条样式");
    field("style.stroke","线条颜色","#ffffff");
    field("style.stroke-width","线宽","3px");
    field("style.stroke-linecap","端点","butt",["butt","round"]);
  },
  mount(d,n) {
    const line=mountLineSegments(d,(n.options[0]>>>16)||4);
    const points=line.points;
    const syncStroke=()=>line.syncStroke(Math.round(parseFloat(getComputedStyle(line.svg).strokeWidth)));
    variableSurfaces.set(d,syncStroke);
    syncStroke();
    const fit = n.options[0]&6;
    let pending=false;
    return (item,prop,value) => {
      if(item || !line.setPoint(prop,value))return false;
      if (fit && !pending) {
        pending=true;
        queueMicrotask(()=>{
          pending=false;
          if(d.isConnected)fitOuter(d,fit,...[0,1].map(axis=>Math.max(0,...points.map(p=>p[axis]))));
        });
      }
      return true;
    };
  },
});
