// All files live in the current browser profile. A project includes its resources,
// never connection settings, access tokens, snapshots or permission to call HA.
(() => {
  "use strict";
  const MiB = 1024 * 1024;
  const maxFile = 64 * MiB, maxFiles = 256 * MiB, maxConfig = 32 * MiB;
  const types = {
    ttf:"font/ttf", otf:"font/otf", ttc:"font/collection", otc:"font/collection",
    woff:"font/woff", woff2:"font/woff2", svg:"image/svg+xml", webp:"image/webp",
    jpg:"image/jpeg", jpeg:"image/jpeg", gif:"image/gif", png:"image/png",
    hmi3d:"application/octet-stream"
  };
  const utf8 = new TextEncoder(), decoder = new TextDecoder("utf-8", {fatal:true});
  const extension = path => path.split(".").pop().toLowerCase();
  const fileType = path => Object.hasOwn(types,extension(path)) && types[extension(path)];
  const kindOf = path => extension(path)==="hmi3d" ? "model_3d" : fileType(path).split("/")[0];
  const bytesText = n => n<MiB ? Math.ceil(n/1024)+" KiB" : (n/MiB).toFixed(1)+" MiB";
  function check(ok, message) { if (!ok) throw Error(message); }
  function pathOf(name) {
    check(typeof name==="string" && name.length<=2048 && !/[:\\\x00-\x1f]/.test(name)
      && name.split("/").every(p=>p && p!=="." && p!==".."),"无效的相对路径 "+name);
    return name;
  }
  function project(data) {
    check(data?.version===1 && data.layout?.version===4 && typeof data.layout.css==="string"
      && Array.isArray(data.layout.children) && Array.isArray(data.layout.popups??[]),
      "需要 v1 项目文件，其中包含 v4 布局");
    const {layout,automation,gestures,baseRevision}=data;
    const {width,height}=data.canvas??{width:1280,height:800};
    check([width,height].every(n=>Number.isInteger(n) && n>=64 && n<=8192),"画布宽高须为 64 至 8192 的整数");
    return {version:1,layout,automation,gestures,baseRevision,canvas:{width,height}};
  }

  // ZIP32 with UTF-8 paths. Store files as-is (images/fonts are usually compressed).
  // Read both stored and DEFLATE entries, bounding inflation by the declared size.
  const crcTable = Uint32Array.from({length:256},(_,n)=>{
    for (let i=0;i<8;i++) n=n&1 ? 0xedb88320^(n>>>1) : n>>>1;
    return n;
  });
  function crc(bytes) {
    let n=-1;
    for(const b of bytes)n=(n>>>8)^crcTable[(n^b)&255];
    return (~n)>>>0;
  }
  async function zip(files) {
    let size=0, indexSize=0;
    const data=[], index=[];
    for(const [path,file] of files){
      const name=utf8.encode(pathOf(path)), hash=crc(new Uint8Array(await file.arrayBuffer()));
      const entry=new DataView(new ArrayBuffer(30));
      entry.setUint32(0,0x04034b50,true);
      entry.setUint16(4,20,true);
      entry.setUint16(6,0x800,true);
      entry.setUint16(12,33,true);
      entry.setUint32(14,hash,true);
      entry.setUint32(18,file.size,true);
      entry.setUint32(22,file.size,true);
      entry.setUint16(26,name.length,true);
      const info=new DataView(new ArrayBuffer(46));
      info.setUint32(0,0x02014b50,true);
      info.setUint16(4,20,true);
      new Uint8Array(info.buffer,6,26).set(new Uint8Array(entry.buffer,4));
      info.setUint32(42,size,true);
      index.push(info,name);
      data.push(entry,name,file);
      size+=30+name.length+file.size;
      indexSize+=46+name.length;
    }
    const end=new DataView(new ArrayBuffer(22));
    end.setUint32(0,0x06054b50,true);
    end.setUint16(8,files.size,true);
    end.setUint16(10,files.size,true);
    end.setUint32(12,indexSize,true);
    end.setUint32(16,size,true);
    return new Blob([...data,...index,end],{type:"application/zip"});
  }
  async function inflate(blob,len) {
    const reader=blob.stream().pipeThrough(new DecompressionStream("deflate-raw")).getReader();
    const raw=new Uint8Array(len);
    let offset=0;
    try{
      for(;;){
        const {done,value}=await reader.read();
        if(done)break;
        check(offset+value.length<=len,"ZIP 解压大小异常");
        raw.set(value,offset);
        offset+=value.length;
      }
      check(offset===len,"ZIP 文件已截断");
      return raw;
    }finally{await reader.cancel().catch(()=>{});}
  }
  async function unzip(file) {
    check(file.size<=maxFiles+maxConfig+4*MiB,"项目压缩包大小超限");
    const buf=await file.arrayBuffer(), v=new DataView(buf);
    const u16=i=>v.getUint16(i,true),u32=i=>v.getUint32(i,true),read=(i,n)=>decoder.decode(new Uint8Array(buf,i,n));
    let end=buf.byteLength-22;
    const min=Math.max(end-65535,0);
    while(end>=min && !(u32(end)===0x06054b50 && end+22+u16(end+20)===buf.byteLength))end--;
    check(end>=min && !u32(end+4) && u16(end+8)===u16(end+10) && u16(end+8)<=4096,"需要未分卷的 ZIP32 项目");
    const files=new Map();
    let pos=u32(end+16), total=0;
    check(pos+u32(end+12)===end,"ZIP 目录损坏");
    for(let i=0;i<u16(end+10);i++){
      check(u32(pos)===0x02014b50 && !(u16(pos+8)&1),"不支持加密或损坏的 ZIP 文件");
      const method=u16(pos+10), hash=u32(pos+16), packed=u32(pos+20), len=u32(pos+24);
      const path=read(pos+46,u16(pos+28)), local=u32(pos+42);
      pos+=46+u16(pos+28)+u16(pos+30)+u16(pos+32);
      if(path.endsWith("/") || path.startsWith("__MACOSX/"))continue;
      pathOf(path);
      if(path!=="project.json" && !(path.startsWith("assets/") && fileType(path)))continue;
      total+=len;
      check(!files.has(path) && len<=(path==="project.json"?maxConfig:maxFile) && total<=maxFiles+maxConfig,
        "ZIP 路径重复或文件大小超限 "+path);
      check(u32(local)===0x04034b50 && read(local+30,u16(local+26))===path && (method===0 || method===8),"ZIP 条目无效 "+path);
      const start=local+30+u16(local+26)+u16(local+28);
      check(start+packed<=u32(end+16) && (method===8 || len===packed),"ZIP 文件已截断");
      const src=new Uint8Array(buf,start,packed);
      const raw=method===0 ? src : await inflate(new Blob([src]),len);
      check(crc(raw)===hash,"ZIP 校验失败 "+path);
      files.set(path,new Blob([raw]));
    }
    check(files.has("project.json"),"ZIP 根目录缺少 project.json");
    const data=JSON.parse(await files.get("project.json").text());
    files.delete("project.json");
    return {data,files:new Map(Array.from(files,([p,b])=>[p.slice(7),b]))};
  }

  // Materialize assets only on demand. Object URLs never enter IndexedDB or the ZIP.
  const urls=new Map(), lookup=new Map(), vectors=new Map();
  let records=new Map(), loaded=null;
  const missing="data:image/svg+xml,"+encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" width="48" height="48"><path fill="none" stroke="#8292aa" stroke-width="2" d="M5 5H43V43H5Z M5 37L17 23 25 31 32 24 43 35"/><circle fill="#8292aa" cx="30" cy="15" r="4"/></svg>');
  function resetResources(next) {
    for(const link of urls.values()) URL.revokeObjectURL(link);
    for(const link of vectors.values()) URL.revokeObjectURL(link);
    vectors.clear(); urls.clear(); lookup.clear();
    records=next;
    loaded=null;
  }
  function asImage(source) {
    const img=new Image();
    img.src=source;
    return img.decode().then(()=>img);
  }
  function svgInfo(source){
    check(!/<!DOCTYPE|<!ENTITY/i.test(source),"SVG 不支持外部声明");
    const svg=new DOMParser().parseFromString(source,"image/svg+xml").documentElement;
    check(svg.localName==="svg" && !svg.querySelector("parsererror"),"SVG 结构无效");
    for(const el of [svg,...svg.querySelectorAll("*")]){
      check(!/^(script|foreignobject|animatemotion|set)$/i.test(el.localName),"SVG 含不支持的元素");
      for(const a of el.attributes)check(!/^on/i.test(a.localName) && (a.localName!=="href" || a.value.trim().startsWith("#")),"SVG 不支持事件或外部引用");
    }
    const box=svg.viewBox.baseVal;
    const width=Math.round(svg.width.baseVal.unitType!==2 && svg.hasAttribute("width") && svg.width.baseVal.value || box.width);
    const height=Math.round(svg.height.baseVal.unitType!==2 && svg.hasAttribute("height") && svg.height.baseVal.value || box.height);
    const tracks=Array.from(svg.querySelectorAll("animate, animateTransform"));
    let period=0, duration=0;
    function ms(s){
      const match=/^([\d.]+)(ms|s)?$/.exec(s||"0");
      return match?Math.round(Number(match[1])*(match[2]==="ms"?1:1000)):NaN;
    }
    const gcd=(x,y)=>y ? gcd(y,x%y) : x;
    for(const a of tracks){
      const dur=ms(a.getAttribute("dur")),start=ms(a.getAttribute("begin")),repeat=a.getAttribute("repeatCount")||"1";
      const name=a.localName==="animate" ? "opacity":"transform";
      check(a.getAttribute("attributeName")===name && !a.hasAttribute("href") && dur>0 && start>=0,"SVG 仅支持透明度和变换动画");
      if(repeat==="indefinite"){
        period=period?period/gcd(period,dur)*dur:dur;
        duration=Math.max(start,duration);
      }else{
        check(Number.isInteger(+repeat) && +repeat>0,"SVG 动画重复次数无效");
        duration=Math.max(duration,start+dur*repeat);
      }
      check(duration<=60000 && period<=60000,"SVG 组合周期超过 60 秒");
    }
    if(period)duration=(Math.floor(duration/period)+1)*period;
    check(duration<=60000,"SVG 时间轴超过 60 秒");
    return {svg,width,height,duration,loops:period?0:1};
  }
  async function inspect(path,blob){
    pathOf(path);
    check(fileType(path) && blob.size>0 && blob.size<=maxFile,"不支持的文件、空文件或超过 64 MiB");
    const bytes=await blob.arrayBuffer(),type=fileType(path),kind=kindOf(path);
    const hash=Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256",bytes)),x=>x.toString(16).padStart(2,"0")).join("");
    const meta={kind,hash};
    const file=new Blob([bytes],{type}), row={path,file,meta};
    if(kind==="model_3d"){
      meta.model={...HMIModel3D.inspect(bytes),bytes:file.size,vertices:new DataView(bytes).getUint32(8,true)};
    }else if(type==="image/svg+xml"){
      const {svg,width,height,duration,loops}=svgInfo(decoder.decode(bytes));
      svg.setAttribute('width',width); svg.setAttribute('height',height);
      row.svg=new XMLSerializer().serializeToString(svg);
      Object.assign(meta,{width,height,vector:true});
      if(duration){
        check(file.size<=2*MiB,"动态 SVG 超过 2 MiB");
        Object.assign(meta,{movie:file.size,frames:Math.ceil(duration*60/1000),layers:1});
        Object.assign(row,{duration,loops});
      }
    }else if(kind==="image"){
      const src=URL.createObjectURL(file);
      try{
        const img=await asImage(src);
        Object.assign(meta,{width:img.naturalWidth,height:img.naturalHeight});
      }finally{URL.revokeObjectURL(src);}
      if((type==="image/gif"||type==="image/webp") && window.ImageDecoder && await ImageDecoder.isTypeSupported(type)){
        const dec=new ImageDecoder({data:bytes,type});
        try{
          await dec.tracks.ready;
          const count=dec.tracks.selectedTrack.frameCount;
          if(count>1){
            check(count<=3600 && count*meta.width*meta.height*4<=maxFile,"动画超过 3600 帧或 64 MiB 解码上限");
            Object.assign(meta,{movie:file.size,frames:count});
          }
        }finally{dec.close();}
      }
    }else{
      const header=new DataView(bytes);
      const magic=header.getUint32(0);
      check([0x00010000,0x74727565,0x74746366,0x4f54544f,0x774f4646,0x774f4632].includes(magic),"字体文件头无效");
      if(magic===0x74746366){
        row.faces=header.getUint32(8);
        check(row.faces>0 && row.faces<=65535 && row.faces*4+12<=bytes.byteLength,"字体集合损坏");
        row.collection=bytes;
        delete row.file;
      }
    }
    if(kind==="image")check(meta.width>0 && meta.height>0 && meta.width<=8192 && meta.height<=8192 && (meta.vector || meta.width*meta.height<=8388608),"图片尺寸无效或过大");
    return row;
  }
  // TTC/OTC share sfnt tables. Rebase one face into a standalone sfnt for FontFace.
  function fontFace(row,face){
    const input=row.collection,dv=new DataView(input),base=dv.getUint32(12+4*face);
    const count=dv.getUint16(base+4),len=12+count*16;
    check(count>0 && base+len<=input.byteLength,"字体集合目录损坏");
    const header=new Uint8Array(input.slice(base,base+len)),v=new DataView(header.buffer);
    const chunks=[header];
    let offset=len;
    for(let i=12;i<len;i+=16){
      const start=v.getUint32(i+8),size=v.getUint32(i+12),padding=(4-size%4)%4;
      check(start+size<=input.byteLength && offset+size<=maxFile,"字体表无效");
      chunks.push(new Uint8Array(input,start,size),new Uint8Array(padding));
      v.setUint32(i+8,offset);
      offset+=size+padding;
    }
    return new Blob(chunks,{type:v.getUint32(0)===0x4f54544f?"font/otf":"font/ttf"});
  }
  function sprite(spec,row) {
    const auto=!spec.type && /_sprite_fw(\d+)_fh(\d+)_fc(\d+)_fps(\d+)\.webp$/i.exec(spec.path);
    const values=["frame_width","frame_height","frame_count","fps"].map((key,i)=>spec[key]??Number(auto?.[i+1]||0));
    if(!spec.type && !auto && values.every(i=>i===0))return null;
    const [w,h,n,fps]=values;
    check((auto || spec.type==="sprite") && extension(spec.path)==="webp" && !row?.meta.movie
      && values.every(i=>Number.isInteger(i)&&i>0) && w<=8192 && h<=8192 && n<=3600 && fps<=120
      && (!row || Math.floor(row.meta.width/w)*Math.floor(row.meta.height/h)>=n),"WebP 精灵图配置或帧数无效");
    return {w,h,n,fps};
  }
  function manifest(yaml,strict=false){
    const source=yaml||"";
    if(loaded?.source!==source){
      const doc=source.trim()?CodeEditor.yaml.load(source):{resources:{}};
      const items=doc?.resources, out=Object.create(null), missingPaths=[];
      check(items && typeof items==="object" && !Array.isArray(items) && Object.keys(items).length<=256
        && Object.keys(doc).length===1,"需要单份 resources 映射，最多 256 项");
      for(const [id,s] of Object.entries(items)){
        try{
          check(/^[\w-]{1,96}$/.test(id) && id!=="none" && s && typeof s==="object","资源 ID 或配置无效");
          for(const k of Object.keys(s))check(["path","face_index","fallback","type","frame_width","frame_height","frame_count","fps"].includes(k),"未知参数 "+k);
          const path=pathOf(s.path);
          check(fileType(path),"不支持的文件格式 "+path);
          const row=records.get(path),kind=kindOf(path),face=s.face_index??0,atlas=sprite(s,row);
          check(Number.isInteger(face) && face>=0 && face<=65535 && (!row || face<(row.faces||1)),"字体索引无效");
          check(Array.isArray(s.fallback??[]) && (kind==="font" || (!face && !s.fallback?.length)),"仅字体支持 face_index 和 fallback");
          const a=out[id]=row?{...row.meta}:{kind,hash:"missing-"+id};
          if(s.fallback?.length)a.fallback=s.fallback;
          if(!row){
            missingPaths.push(path);
            if(kind==="image")Object.assign(a,{width:48,height:48});
            if(kind==="model_3d")a.model={views:[],devices:[]};
            continue;
          }
          if(atlas)Object.assign(a,{width:atlas.w,height:atlas.h,movie:row.file.size,frames:atlas.n});
          const variant=atlas?Object.values(atlas).join("-"):row.faces?"f"+face:"";
          if(variant)a.hash+="-"+variant;
          lookup.set(a.hash,{row,face,atlas});
        }catch(e){throw Error("资源 "+id+" · "+e.message);}
      }
      for(const [id,a] of Object.entries(out)){
        const f=a.fallback||[];
        check(f.length<=4 && new Set(f).size===f.length && f.every(k=>typeof k==="string" && k!==id && out[k]?.kind==="font" && !out[k].fallback),
          id+" 最多引用四个独立回退字体，禁止重复、嵌套及循环");
      }
      loaded={source,out,missingPaths,items};
    }
    if(strict && loaded.missingPaths.length)throw Error("缺少 "+loaded.missingPaths.length+" 个资源，请导入文件夹 · "+loaded.missingPaths.slice(0,3).join("、"));
    return loaded.out;
  }
  function url(hash) {
    const item=lookup.get(hash);
    if(!item)return missing;
    if(!urls.has(hash)){
      const link=URL.createObjectURL(item.row.file||fontFace(item.row,item.face));
      urls.set(hash,link);
      lookup.set(link,item);
    }
    return urls.get(hash);
  }

  const svgBlob = content=>new Blob([content],{type:"image/svg+xml"});
  function vectorUrl(source,w,h,fit,x,y){
    const row=lookup.get(source)?.row;
    if(!row?.svg || row.meta.movie)return source;
    const key=[source,w,h,fit,x,y].join("/");
    if(!vectors.has(key)){
      const {width,height}=row.meta;
      const ratio=fit===1?Math.max(w/width,h/height):Math.min(w/width,h/height);
      const s=fit===3 ? 1 : fit===4 ? Math.min(1,ratio) : ratio;
      const sx=fit===2?w/width:s, sy=fit===2?h/height:s;
      const tx=(w-width*sx)*x/100,ty=(h-height*sy)*y/100;
      const wrapper='<svg xmlns="http://www.w3.org/2000/svg" width="'+w+'" height="'+h+'"><g transform="translate('+tx+' '+ty+') scale('+sx+' '+sy+')">'+row.svg+'</g></svg>';
      vectors.set(key,URL.createObjectURL(svgBlob(wrapper)));
      // Bound temporary texture keys during continuous drags. A mounted mask
      // remains valid through the regular viewport relayouts.
      if(vectors.size>2048){
        const first=vectors.keys().next().value;
        URL.revokeObjectURL(vectors.get(first));vectors.delete(first);
      }
    }
    return vectors.get(key);
  }

  // Feed raw browser-decoded assets to the existing Movies clock and transitions.
  function movie(source){
    const item=lookup.get(source);
    if(!item)return null;
    const {row,atlas}=item, {width:w,height:h,frames:n}=row.meta;
    if(atlas)return asImage(source).then(img=>({
      ...atlas,aw:w,ah:h,loops:0,image:()=>img,
      ends:Array.from({length:atlas.n},(_,i)=>Math.floor((i+1)*1000/atlas.fps))
    }));
    if(row.svg)return vectorMovie(row);
    return row.file.arrayBuffer().then(async data=>{
      const dec=new ImageDecoder({type:row.file.type,data});
      try{
        await dec.tracks.ready;
        const frames=[], ends=[];
        let duration=0;
        for(let i=0;i<n;i++){
          const {image}=await dec.decode({frameIndex:i});
          try{
            frames.push(await createImageBitmap(image));
            duration+=Math.max(1,Math.round((image.duration||100000)/1000));
            ends.push(duration);
          }finally{image.close();}
        }
        const repeat=dec.tracks.selectedTrack.repetitionCount;
        return {w,h,n,ends,image:i=>frames[i],loops:Number.isFinite(repeat)?repeat+1:0};
      }finally{dec.close();}
    });
  }
  // An animated SVG stays inside the image decoder. Never append SVG supplied
  // by a project to the editor DOM, even for measuring transform origins.
  const numbers=s=>s.trim().split(/[\s,]+/).map(v=>v.endsWith("%")?parseFloat(v)/100:Number(v));
  function animatedTrack(el,base){
    const prop=k=>el.getAttribute(k)||"";
    const ms=s=>Math.round((parseFloat(s)||0)*(s.endsWith("ms")?1:1000));
    const start=ms(prop("begin")),length=ms(prop("dur")),mode=prop("calcMode");
    const repeat=prop("repeatCount")==="indefinite"?Infinity:Number(prop("repeatCount")||1);
    const kind=prop("type")||"opacity", additive=prop("additive")==="sum";
    let values;
    if(prop("values"))values=prop("values").replace(/;\s*$/,"").split(";").map(numbers);
    else{
      const to=numbers(prop("to")||prop("by"));
      const from=prop("from")?numbers(prop("from")):to.map(()=>kind==="opacity"?base:kind==="scale"?1:0);
      values=[from,prop("to")?to:to.map((n,i)=>n+from[i])];
    }
    const n=values.length;
    const times=prop("keyTimes")?prop("keyTimes").split(";").map(Number):values.map((_,i)=>i/(mode==="discrete"?n:n-1));
    const curves=prop("keySplines").split(";").map(numbers);
    const cubic=(t,x,y)=>t*(3*(1-t)*(1-t)*x+3*(1-t)*t*y+t*t);
    check(n>=2 && n<=256 && times.length===n && values.every(v=>v.length===values[0].length && v.length<=6 && v.every(Number.isFinite)),"SVG 关键帧无效");
    function sample(t){
      t-=start;
      if(t<0)return null;
      if(t>=length*repeat)return prop("fill")==="freeze"?values[n-1]:null;
      const f=t%length/length;
      let i=0;
      while(i<n-1 && times[i+1]<=f)i++;
      if(i===n-1 || mode==="discrete")return values[i];
      let u=(f-times[i])/(times[i+1]-times[i]);
      if(mode==="spline"){
        const [x,y,a,b]=curves[i];
        let lo=0, hi=1;
        for(let k=0;k<12;k++){
          const mid=(lo+hi)/2;
          if(cubic(mid,x,a)<u)lo=mid;
          else hi=mid;
        }
        u=cubic((lo+hi)/2,y,b);
      }
      return values[i].map((v,j)=>v+(values[i+1][j]-v)*u);
    }
    return {kind,additive,sample};
  }
  function transform(kind,v){
    const m=new DOMMatrix(), [a,b=0,c=0]=v;
    if(kind==="rotate")return m.translate(b,c).rotate(a).translate(-b,-c);
    if(kind==="scale")return m.scale(a,v[1]??a);
    if(kind==="translate")return m.translate(a,b);
    if(kind==="skewX")return m.skewX(a);
    if(kind==="skewY")return m.skewY(a);
    if(kind==="matrix")return new DOMMatrix(v);
    throw Error("SVG 动画类型不支持 "+kind);
  }
  async function vectorMovie(row){
    const {width:w,height:h,frames:n}=row.meta;
    const {svg,duration,loops}=svgInfo(row.svg);
    const vb=svg.viewBox.baseVal, vw=vb.width||w,vh=vb.height||h;
    const scale=Math.min(w/vw,h/vh),stretch=svg.getAttribute("preserveAspectRatio")==="none";
    const local=new DOMMatrix().translate(stretch?0:(w-vw*scale)/2,stretch?0:(h-vh*scale)/2)
      .scale(stretch?w/vw:scale,stretch?h/vh:scale).translate(-vb.x,-vb.y);
    const inv=local.inverse(),layers=[];
    const defs=Array.from(svg.children).filter(c=>/^(defs|style)$/.test(c.localName));
    function split(el,chain){
      const children=Array.from(el.children).filter(c=>!defs.includes(c));
      const tracks=children.filter(c=>/^animate(Transform)?$/.test(c.localName));
      const base=Number(el.style.opacity || el.getAttribute("opacity") || 1);
      const node=el.cloneNode(false);
      const origin=(el.style.transformOrigin || el.getAttribute("transform-origin") || "0 0").split(/\s+/);
      const fill=(el.style.transformBox || el.getAttribute("transform-box"))==="fill-box";
      const ops=tracks.map(a=>animatedTrack(a,base));
      if(ops.some(a=>a.kind==="opacity")){node.removeAttribute("opacity");node.style.opacity="1";}
      let matrix=new DOMMatrix();
      for(const m of (el.getAttribute("transform")||"").matchAll(/([a-zA-Z]+)\s*\(([^)]*)\)/g))
        matrix=matrix.multiply(transform(m[1],numbers(m[2])));
      node.removeAttribute("transform");node.removeAttribute("transform-origin");
      if(el===svg)node.append(...defs.map(c=>c.cloneNode(true)));
      const next=chain.concat({node,origin,fill,ops,matrix,base});
      let content=[];
      function flush(){
        if(!content.length && /^(svg|g)$/.test(el.localName))return;
        check(layers.length<32 && (layers.length+1)*w*h*4<=maxFile,"SVG 动画图层超限");
        for(let i=next.length-1;i>=0;i--){
          const g=next[i].node.cloneNode(true);
          g.append(...content); content=[g];
        }
        layers.push({chain:next,src:new XMLSerializer().serializeToString(content[0])});
        content=[];
      }
      for(const child of children){
        if(tracks.includes(child))continue;
        if(child.querySelector("animate,animateTransform")){flush();split(child,next);}
        else content.push(child.cloneNode(true));
      }
      flush();
    }
    split(svg,[]);
    const count=layers.length;
    check(count>0,"SVG 动画没有内容");
    const alpha=new Uint8Array(n*count),matrices=new Float32Array(n*count*6);
    function coord(value,base,size){
      if(value==="center")return base+size/2;
      if(value==="right" || value==="bottom")return base+size;
      if(value==="left" || value==="top")return base;
      return value.endsWith("%")?base+parseFloat(value)*size/100:parseFloat(value);
    }
    for(const [j,layer] of layers.entries()){
      const link=URL.createObjectURL(svgBlob(layer.src));
      try{layer.img=await asImage(link);}finally{URL.revokeObjectURL(link);}
      let bounds;
      if(layer.chain.some(a=>a.fill)){
        const c=document.createElement("canvas");c.width=w;c.height=h;
        const cx=c.getContext("2d");cx.drawImage(layer.img,0,0);
        const px=cx.getImageData(0,0,w,h).data;
        let x1=w,y1=h,x2=0,y2=0;
        for(let y=0;y<h;y++)for(let x=0;x<w;x++)if(px[(y*w+x)*4+3]){
          x1=Math.min(x1,x);y1=Math.min(y1,y);x2=Math.max(x2,x+1);y2=Math.max(y2,y+1);
        }
        if(x2>x1)bounds=[inv.a*x1+inv.e,inv.d*y1+inv.f,inv.a*(x2-x1),inv.d*(y2-y1)];
      }
      for(let i=0;i<n;i++){
        const t=loops && i===n-1 ? duration : Math.floor(i*duration/n);
        let m=local,opacity=1;
        for(const {origin,fill,ops,matrix,base} of layer.chain){
          const box=fill && bounds || [vb.x,vb.y,vw,vh];
          const x=coord(origin[0],box[0],box[2]),y=coord(origin[1]||"center",box[1],box[3]);
          let mat=matrix;
          for(const op of ops){
            const v=op.sample(t);
            if(op.kind==="opacity"){opacity*=v?.[0]??base;continue;}
            if(!v)continue;
            const value=transform(op.kind,v);
            mat=op.additive?mat.multiply(value):value;
          }
          m=m.translate(x,y).multiply(mat).translate(-x,-y);
        }
        m=m.multiply(inv);
        alpha[i*count+j]=Math.round(255*opacity);
        matrices.set([m.a,m.b,m.c,m.d,m.e,m.f],(i*count+j)*6);
      }
    }
    return {w,h,n,layers:count,loops,image:i=>layers[i].img,alpha,matrices,
      ends:Array.from({length:n},(_,i)=>Math.floor((i+1)*duration/n))};
  }

  // Project metadata and binaries are separate. Autosave only writes JSON.
  let db,app,current,busy=false,dialog;
  const newProject = ()=>({version:1,layout:{version:4,css:"",children:[]},automation:{tabs:[{name:"自动化",text:"automations: []\n"}]},gestures:{tabs:[{name:"手势",text:"gestures: []\n"}]}});
  function transact(mode,operation){
    return new Promise((resolve,reject)=>{
      const tx=db.transaction("records",mode),table=tx.objectStore("records");
      tx.onabort=()=>reject(tx.error||Error("本地存储不可用"));
      try{
        const req=operation(table);
        tx.oncomplete=()=>resolve(req?.result);
      }catch(e){tx.abort();reject(e);}
    });
  }
  const read=key=>transact("readonly",s=>s.get(key));
  function save(data){
    if(!current)return;
    const p=project(data),id=current.id;
    return transact("readwrite",s=>{
      s.put(p,"doc/"+id);
      s.put({...current,updated:Date.now()},"name/"+id);
    });
  }
  async function load(){
    const data=await read("doc/"+current.id);
    return data?project(data):null;
  }
  async function names(){
    return (await transact("readonly",s=>s.getAll(IDBKeyRange.bound("name/","name/\uffff")))).sort((a,b)=>b.updated-a.updated);
  }
  async function select(info,data,files,create){
    const prev=current,old=records;
    await save(app.get());
    current=info;resetResources(files);
    try{
      await app.set(project(data));
      await transact("readwrite",s=>{
        if(create){
          s.put(project(data),"doc/"+info.id);
          s.put(info,"name/"+info.id);
          s.put(files,"files/"+info.id);
        }
        s.put(info.id,"active");
      });
    }catch(err){
      current=prev;resetResources(old);
      await app.set(await load());
      throw err;
    }
    changed();
  }
  function create(name,data,files=new Map()){
    check(name.trim(),"请输入项目名称");
    return select({id:crypto.randomUUID(),name:name.trim().slice(0,100),updated:Date.now()},project(data),files,true);
  }
  async function prepare(inputs,base=new Map()){
    const rows=new Map(base);
    let total=0;
    for(const {file,collection} of rows.values())total+=file?.size||collection.byteLength;
    for(const [path,file] of inputs){
      const old=rows.get(path);
      total+=file.size-(old?.file?.size||old?.collection?.byteLength||0);
      check(total<=maxFiles && (old || rows.size<1024),"项目最多 1024 个文件，原始文件合计上限 256 MiB");
      try{rows.set(path,await inspect(path,file));}
      catch(e){throw Error(path+" · "+e.message);}
    }
    return rows;
  }
  async function replaceFiles(rows){
    await transact("readwrite",s=>s.put(rows,"files/"+current.id));
    resetResources(rows);
    changed();
    if(app.refresh)await app.refresh();
    else await app.set(app.get());
  }
  async function addFiles(files){
    check(files.size>0,"未找到支持的素材");
    await replaceFiles(await prepare(files,records));
  }
  async function importProject(file){
    let data,rows=new Map();
    if(file.name.toLowerCase().endsWith(".zip")){
      const unpacked=await unzip(file);
      data=project(unpacked.data);
      rows=await prepare(unpacked.files);
    }else{
      check(file.size<=maxConfig,"配置文件超过 32 MiB");
      data=project(JSON.parse(await file.text()));
    }
    await create(file.name.replace(/\.(zip|json)$/i,""),data,rows);
  }
  async function exportProject(full=true){
    const data=project(app.get());
    // Only ZIP projects and local drafts carry browser-specific canvas metadata.
    if(!full)delete data.canvas;
    const src=new Blob([JSON.stringify(data,null,2)+"\n"],{type:"application/json"});
    check(src.size<=maxConfig,"配置文件超过 32 MiB");
    if(!full)return src;
    const files=new Map([["project.json",src]]);
    manifest(data.layout.resources,true);
    for(const spec of Object.values(loaded.items)){
      const row=records.get(spec.path);
      files.set("assets/"+spec.path,row.file||new Blob([row.collection]));
    }
    return zip(files);
  }
  async function download(full){
    const a=document.createElement("a");
    a.href=URL.createObjectURL(await exportProject(full));
    a.download=current.name.replace(/[<>:"/\\|?*\x00-\x1f]/g,"_")+(full?".zip":".json");
    a.click();setTimeout(()=>URL.revokeObjectURL(a.href),60000);
  }
  const get=id=>document.getElementById("op-"+id);
  function changed(){
    const title=document.getElementById("editorDevice");
    if(title){title.textContent=current.name;title.title=current.name;}
    get("name").textContent=current.name;
    get("paths").replaceChildren();
    for(const path of records.keys()){
      const option=document.createElement("option");
      option.value=path;get("paths").append(option);
    }
  }
  function notice(message,err=false){
    const out=get("notice");out.textContent=message;out.classList.toggle("error",err);
    if(!dialog.open)app.status?.(message,err);
  }
  function action(label,fn){
    const b=document.createElement("button");b.type="button";b.textContent=label;
    b.onclick=()=>run(fn);return b;
  }
  async function run(fn){
    if(busy)return;
    busy=true;dialog.inert=true;
    try{
      notice("处理中…");
      const msg=await fn();
      await render();
      notice(typeof msg==="string"?msg:"");
    }catch(e){notice(e.message,true);}
    finally{busy=false;dialog.inert=false;}
  }
  function row(target,label,detail,...buttons){
    const div=document.createElement("div"),box=document.createElement("div"),small=document.createElement("small");
    box.textContent=label;small.textContent=detail;box.append(small);div.append(box,...buttons);target.append(div);
  }
  async function render(){
    changed();
    const list=get("list");list.replaceChildren();
    for(const entry of await names()){
      const active=entry.id===current.id;
      const open=action(active?"当前":"打开",async()=>{
        const data=await read("doc/"+entry.id);
        check(data,"项目已被其他窗口移除");
        await select(entry,data,await read("files/"+entry.id)||new Map(),false);
        dialog.close();
      });
      const rename=action("重命名",async()=>{
        const title=prompt("项目名称",entry.name)?.trim();
        if(!title)return;
        entry.name=title.slice(0,100);
        await transact("readwrite",s=>s.put(entry,"name/"+entry.id));
        if(active)current=entry;
      });
      const remove=action("删除",async()=>{
        if(!confirm("永久删除「"+entry.name+"」及其本地资源？"))return;
        await transact("readwrite",s=>{for(const key of ["name/","doc/","files/"])s.delete(key+entry.id);});
      });
      open.disabled=remove.disabled=active;
      row(list,entry.name,new Date(entry.updated).toLocaleString(),open,rename,remove);
    }
    const resources=get("files");resources.replaceChildren();
    let missingPaths=[],total=0;
    try{manifest(app.get().layout.resources);missingPaths=loaded.missingPaths;}
    catch(e){get("detail").textContent=e.message;return;}
    for(const path of new Set(missingPaths))row(resources,path,"缺少文件");
    for(const [path,r] of records){
      const size=r.file?.size||r.collection.byteLength;
      total+=size;
      row(resources,path,bytesText(size),action("删除",async()=>{
        if(!confirm("从当前项目删除 "+path+"？配置中仍会保留这个路径。"))return;
        const rows=new Map(records);rows.delete(path);await replaceFiles(rows);
      }));
    }
    get("detail").textContent=records.size+" 个文件 · "+bytesText(total)+(missingPaths.length?" · "+missingPaths.length+" 处缺失":"");
    get("detail").classList.toggle("error",!!missingPaths.length);
  }
  function choose(id,fn){
    const input=get(id);
    input.value="";
    input.onchange=()=>{if(input.files.length)run(()=>fn(Array.from(input.files)));};
    input.click();
  }
  function inputs(directory){
    choose(directory?"directory":"file",async selected=>{
      const prefix=get("prefix").value.trim().replace(/\/+$/,"");
      const entries=new Map();
      let skipped=0;
      for(const file of selected){
        const name=file.webkitRelativePath?.split("/").slice(1).join("/")||file.name;
        if(!fileType(name)){skipped++;continue;}
        const path=prefix?pathOf(prefix+"/"+name):pathOf(name);
        check(!entries.has(path),"文件名重复 "+path);
        entries.set(path,file);
      }
      const duplicates=Array.from(entries.keys()).filter(key=>records.has(key));
      if(duplicates.length && !confirm("本次将替换 "+duplicates.length+" 个同名资源，继续？"))return;
      await addFiles(entries);
      return "导入 "+entries.size+" 个文件"+(skipped?"，已跳过 "+skipped+" 个不支持的文件":"")+"。在资源管理中登记路径后即可使用。";
    });
  }
  async function open(filesOnly=false){
    // The asset editor may hold unsaved YAML for this project. Keep those
    // tabs attached to their owner while a user adds files in a nested dialog.
    dialog.classList.toggle("op-files-only",filesOnly===true);
    if(!dialog.open)dialog.showModal();
    notice("");await render();
  }
  function build(){
    dialog=document.createElement("dialog");
    dialog.id="offlineProjects";
    dialog.setAttribute("aria-labelledby","op-title");
    dialog.innerHTML='<div class="op-head"><b id="op-title">本地项目</b><span id="op-name"></span><i></i><button id="op-close" type="button">完成</button></div>'+
      '<div class="op-management"><div class="op-actions"><button id="op-new">新建</button><button id="op-open">打开 JSON / ZIP</button><i></i><button id="op-json">导出 JSON</button><button class="primary" id="op-zip">导出项目 ZIP</button></div>'+
      '<p>项目保存在当前浏览器。JSON 仅含板端配置，ZIP 另含画布尺寸和资源清单中登记的素材。打开文件会新建项目，切换前会保存当前草稿。</p>'+
      '<div id="op-list" class="op-rows"></div></div>'+
      '<div class="op-head"><b>项目文件</b><span id="op-detail"></span></div>'+
      '<p>选择资源根目录，保留其内部的相对路径。单独导入某个子目录时，填写路径前缀，例如 icon。项目文件仅保存在本机，板端需另行复制。</p>'+
      '<div class="op-actions"><input id="op-prefix" placeholder="路径前缀（可选）" aria-label="路径前缀"><button id="op-import-folder">导入文件夹</button><button id="op-import-file">添加文件</button></div>'+
      '<div id="op-files" class="op-rows"></div><output id="op-notice" role="status"></output>'+
      '<input hidden id="op-project" type="file" accept=".json,.zip"><input hidden id="op-directory" type="file" multiple webkitdirectory>'+
      '<input hidden id="op-file" type="file" multiple accept="'+Object.keys(types).map(k=>"."+k).join(",")+'"><datalist id="op-paths"></datalist>';
    document.body.append(dialog);
    const paths=document.getElementById("assetPath");
    if(paths){
      paths.setAttribute("list","op-paths");
      const browse=document.createElement("button");
      browse.type="button";
      browse.textContent="管理本地文件";
      browse.onclick=async()=>{get("prefix").value="";await open(true);};
      browse.id="offlineBrowse";
      document.getElementById("assetDialog").querySelector("h3").append(browse);
    }
    get("close").onclick=()=>dialog.close();
    dialog.oncancel=e=>{if(busy)e.preventDefault();};
    get("new").onclick=()=>run(async()=>{
      const name=prompt("新项目名称","未命名项目")?.trim();
      if(name){await create(name,newProject());dialog.close();}
    });
    get("open").onclick=()=>choose("project",async ([file])=>{await importProject(file);dialog.close();});
    get("zip").onclick=()=>run(()=>download(true));
    get("json").onclick=()=>run(()=>download(false));
    get("import-folder").onclick=()=>inputs(true);
    get("import-file").onclick=()=>inputs(false);
  }
  async function init(callbacks){
    app=callbacks;
    db=await new Promise((resolve,reject)=>{
      const req=indexedDB.open("rock3c-offline-projects",1);
      req.onupgradeneeded=()=>req.result.createObjectStore("records");
      req.onsuccess=()=>resolve(req.result);
      req.onerror=()=>reject(req.error);
    });
    const id=await read("active");
    current=id && await read("name/"+id);
    if(!current){
      current={id:crypto.randomUUID(),name:"未命名项目",updated:Date.now()};
      await transact("readwrite",s=>{s.put(current,"name/"+current.id);s.put(current.id,"active");});
    }
    resetResources(await read("files/"+current.id)||new Map());
    build();changed();
  }
  window.OfflineProjects=Object.freeze({init,save,load,open,assets:()=>manifest(app.get().layout.resources),
    url,manifest,movie,vectorUrl,addFiles,importProject,exportProject});
})();
