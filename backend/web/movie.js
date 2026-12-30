"use strict";
// CSS handles ordinary colors and opacity. Chromium treats gradients and
// resource IDs as discrete values, so use the same timeline for these paints.
const StyleMotion = (() => {
  const backgrounds=new Map(), images=new Map(), pictures=new WeakMap(), active=new Map();
  const layered=new WeakSet();
  let frame=0, queued=false;
  const list=s=>s.split(/,\s*(?![^()]*\))/);
  function timing(d,name){
    if(!live||!d.isConnected||!d.getClientRects().length)return null;
    const s=getComputedStyle(d), props=list(s.transitionProperty);
    if(s.visibility==="hidden")return null;
    const i=props.lastIndexOf(name);
    if(i<0)return null;
    const get=k=>{const a=list(s[k]);return a[i%a.length];};
    const ms=v=>parseFloat(v)*(v.endsWith("ms")?1:1000);
    const duration=ms(get("transitionDuration"));
    if(!duration)return null;
    return {duration,delay:ms(get("transitionDelay")),easing:get("transitionTimingFunction"),fill:"both"};
  }
  function tick(now){
    frame=0;
    for(const [key,m] of active){
      const progress=m.d.isConnected&&m.d.getClientRects().length&&getComputedStyle(m.d).visibility!=="hidden"?m.clock.getComputedTiming().progress:1;
      if(progress==null)continue;
      if(progress>=1)stop(key);
      m.draw(progress);
    }
    if(active.size&&!frame)frame=requestAnimationFrame(tick);
  }
  function run(key,d,spec,draw){
    const clock=new KeyframeEffect(null,[],spec);
    const start=document.timeline.currentTime??performance.now();
    const animation=new Animation(clock,document.timeline);
    animation.startTime=start;
    active.set(key,{clock,d,draw,animation});
    draw(0);
    if(!frame)frame=requestAnimationFrame(tick);
  }
  function stop(key){
    active.get(key)?.animation.cancel();
    active.delete(key);
  }
  const lerp=(a,b,t)=>a+(b-a)*t;
  function parsePaint(css,d){
    const image=css.backgroundImage;
    const solid=image==="none";
    if(!solid&&!image.startsWith("linear-gradient("))return;
    const items=solid?[css.backgroundColor,css.backgroundColor]:list(image.slice(16,-1));
    const dir=items.length===3?items.shift():"180deg";
    let deg=parseFloat(dir);
    if(dir.startsWith("to ")){
      const x=dir.includes("left")?-d.clientHeight:dir.includes("right")?d.clientHeight:0;
      const y=dir.includes("top")?d.clientWidth:dir.includes("bottom")?-d.clientWidth:0;
      deg=Math.atan2(x,y)*180/Math.PI;
    }
    const stops=items.map((s,i)=>{
      const m=s.match(/^rgba?\(([^)]+)\)(?:\s+([\d.]+)%)?$/);
      if(!m)return;
      const [r,g,b,a=1]=m[1].split(",").map(Number);
      return [r*a,g*a,b*a,a,+(m[2]??(100*i))];
    });
    if(stops.length!==2||!stops.every(Boolean))return;
    // Match LVGL horizontal/vertical reverse-stop normalization.
    if(!solid&&(deg===0||deg===270)){
      deg=deg===0?180:90;
      stops.reverse().forEach(s=>s[4]=100-s[4]);
    }
    return {deg,stops,solid};
  }
  function blendPaint(a,b,t){
    const start=a.solid?b.deg:a.deg,delta=b.solid?0:((b.deg-start+900)%360)-180;
    const stops=a.stops.map((v,i)=>v.map((n,j)=>lerp(n,b.stops[i][j],t)));
    return {deg:start+delta*t,stops,solid:false};
  }
  function gradient(p){
    const stops=p.stops.map(([r,g,b,a,x])=>"rgba("+[r/(a||1),g/(a||1),b/(a||1),a].join(",")+") "+x+"%");
    return "linear-gradient("+p.deg+"deg,"+stops.join(",")+")";
  }
  // CSS parses the shorthand. A separate clock modulates the resolved
  // background only, including both alpha stops of a gradient.
  function envelope(css){
    const name=css.animationName;
    if(!["breathe","pulse","blink"].includes(name)||css.animationIterationCount!=="infinite")return null;
    const duration=parseFloat(css.animationDuration)*1000, easing=css.animationTimingFunction;
    return duration>=100 && duration<=60000 && ["linear","ease-in","ease-out","ease-in-out","ease"].includes(easing)
      ? {name,duration:Math.round(duration),easing}:null;
  }
  function drawPaint(d,s){
    const p=s.current;
    if(!p||(!s.loop&&!active.has(s))){
      s.paint?.cancel();s.paint=null;return;
    }
    const alpha=s.alpha??1;
    let key;
    if(p.solid){
      const [r,g,b,a]=p.stops[0];
      key={backgroundColor:"rgba("+[r/(a||1),g/(a||1),b/(a||1),a*alpha].join(",")+")"};
    }else{
      const stops=p.stops.map(v=>v.map((n,i)=>i===4?n:n*alpha));
      key={backgroundImage:gradient({...p,stops}),backgroundColor:"transparent"};
    }
    if(!s.paint){
      s.paint=new Animation(new KeyframeEffect(d,[],{fill:"both",duration:1}),document.timeline);
      s.paint.currentTime=0;
    }
    s.paint.effect.setKeyframes([key,key]);
  }
  function setLoop(d,s,spec,draw=drawPaint){
    const id=JSON.stringify(spec);
    if(s.loopID===id)return;
    s.loopID=id;
    if(s.loop)stop(s.loop);
    s.loop=null;s.alpha=1;
    if(!spec)return;
    const loop=s.loop={}, curve=makeCurve();
    run(loop,d,{duration:spec.duration,iterations:Infinity},t=>{
      if(t===1){s.loopID=null;s.loop=null;s.alpha=1;}
      else if(spec.name==="blink")s.alpha=t<.5?1:0;
      else{
        const lo=spec.name==="pulse"?0:128/255;
        const x=t<.5?t*2:t*2-1;
        curve.currentTime=x*1000;
        const eased=curve.effect.getComputedTiming().progress;
        s.alpha=t<.5?lerp(1,lo,eased):lerp(lo,1,eased);
      }
      draw(d,s);
    });
    function makeCurve(){
      return new Animation(new KeyframeEffect(null,[],{duration:1000,easing:spec.easing,fill:"both"}),document.timeline);
    }
  }
  function sync(d,s){
    if(!d.isConnected){dispose(d);return;}
    const visible=d.getClientRects().length && getComputedStyle(d).visibility!=="hidden";
    // Temporarily remove only our paint effect, leaving the source declaration intact.
    if(s.paint)s.paint.effect.target=null;
    const css=getComputedStyle(d);
    // CSS background also starts a native background-color transition.
    // Its endpoint, rather than the value at t=0, is the requested solid.
    const color=d.getAnimations().find(a=>a.transitionProperty==="background-color");
    const target=color?.effect.getKeyframes().at(-1)?.backgroundColor;
    const spec=visible?envelope(css):null;
    const img=css.backgroundImage;
    const next=parsePaint({backgroundImage:img.startsWith("url(")?"none":img,backgroundColor:target||css.backgroundColor},d);
    if(s.paint)s.paint.effect.target=d;
    const id=JSON.stringify(next);
    if(visible&&s.current&&s.id===id&&s.loopID===JSON.stringify(spec))return;
    const old=s.current,hadLoop=!!s.loop;
    const changed=s.id!==id;
    stop(s);
    s.paint?.cancel();s.paint=null;
    s.id=id;s.current=visible?next:null;
    setLoop(d,s,next?spec:null);
    const animated=spec||hadLoop;
    const tr=changed&&old&&next&&visible&&(!old.solid||!next.solid||animated)
      ? timing(d,"background") || (old.solid&&next.solid&&timing(d,"background-color")) : null;
    if(tr){
      if(color)color.finish();
      run(s,d,tr,t=>{
        s.current=t>=1?next:blendPaint(old,next,t);
        if(t<1&&old.solid&&next.solid)s.current.solid=true;
        drawPaint(d,s);
      });
    }else drawPaint(d,s);
  }
  // The resource and its box have independent opacity envelopes. Use the
  // same clock for a still, a tint mask, a movie or a cross-fade canvas.
  function drawImageAlpha(d,s){
    if(s.loop)d.style.setProperty("--hmi-image-alpha",String(s.alpha));
    else d.style.removeProperty("--hmi-image-alpha");
  }
  function still(d,url="",fit="contain",position="center"){
    // Never replace a gradient with a URL or clear it when a tint, movie
    // or cross-fade takes over. Keep the planes separate even in "none".
    if(url && (layered.has(d)||backgrounds.has(d)||getComputedStyle(d).backgroundImage.startsWith("linear-gradient("))){
      d.dataset.stillLayer="";
      d.style.setProperty("--hmi-still-url",url);
      d.style.setProperty("--hmi-still-fit",fit);
      d.style.setProperty("--hmi-still-pos",position);
      if(d.style.backgroundImage.startsWith("url("))d.style.backgroundImage="";
      return;
    }
    if(d.hasAttribute("data-still-layer")){
      delete d.dataset.stillLayer;
      for(const name of ["url","fit","pos"])d.style.removeProperty("--hmi-still-"+name);
    }
    if(url){
      d.style.backgroundImage=url;
      d.style.backgroundSize=fit;
      d.style.backgroundPosition=position;
      d.style.backgroundRepeat="no-repeat";
    }else if(d.style.backgroundImage.startsWith("url("))d.style.backgroundImage="";
  }
  function image(d,code){
    if(!live)return;
    if(!layered.has(d)){
      layered.add(d);
      if(d.style.backgroundImage.startsWith("url("))
        still(d,d.style.backgroundImage,d.style.backgroundSize,d.style.backgroundPosition);
    }
    let s=images.get(d);
    if(!code){
      if(!s)return;
      setLoop(d,s,null,drawImageAlpha);
      drawImageAlpha(d,s);
      images.delete(d);
      return;
    }
    if(!s)images.set(d,s={});
    // CSS compiler's packed animation slot (duration, curve, preset).
    if(s.code!==code){
      s.code=code;
      s.spec={name:[null,"breathe","pulse","blink"][code>>>19],duration:code&65535,
        easing:["linear","ease-in","ease-out","ease-in-out","ease"][(code>>>16)&7]};
    }
    refresh();
  }
  function syncImage(d,s){
    if(!d.isConnected){dispose(d);return;}
    const visible=d.dataset.asset&&d.getClientRects().length&&getComputedStyle(d).visibility!=="hidden";
    setLoop(d,s,visible?s.spec:null,drawImageAlpha);
    if(!s.loop)drawImageAlpha(d,s);
  }
  function hasAnimation(d){
    // A shorthand containing var() has empty CSSOM longhands until the
    // first binding resolves. Also watch a binding initially set to none.
    return d.style.animationName || d.style.animation;
  }
  function watch(d,fromSheet=false){
    if(!live)return;
    if(backgrounds.has(d)){refresh();return;}
    const css=getComputedStyle(d);
    if(!fromSheet&&!hasAnimation(d)&&!list(css.transitionProperty).includes("background")&&!envelope(css))return;
    const state={};
    backgrounds.set(d,state);
    for(const event of ["pointerenter","pointerleave","pointerdown","pointerup","focus","blur"])
      d.addEventListener(event,refresh);
    refresh();
  }
  function refresh(){
    if((!backgrounds.size&&!images.size)||queued)return;
    queued=true;
    queueMicrotask(()=>{
      queued=false;
      for(const [d,s] of backgrounds)sync(d,s);
      for(const [d,s] of images)syncImage(d,s);
    });
  }

  // The two sources are immutable stills or independent playback clocks.
  // Only the compositing canvas is mounted during a transition.
  function defer(d,source,retry){
    const current=pictures.get(d);
    if(!current?.previous)return false;
    current.retry=null;
    if(source===current.source||source===current.previous.source)return false;
    current.retry=()=>{if(d.dataset.asset===source)retry();};
    return true;
  }
  function picture(d,img,source,tint,commit,movie=null){
    function finish(){
      commit();
      if(images.has(d))refresh();
    }
    const prev=pictures.get(d);
    const changed=prev&&prev.source!==source;
    const w=d.clientWidth,h=d.clientHeight;
    const owner=d.parentElement?.dataset.partBox==="image"?d.parentElement:d;
    const spec=prev&&prev.w===w&&prev.h===h&&(changed||prev.tint!==tint)
      &&timing(owner,changed?"background-image":"image-color");
    if(prev&&prev.img===img&&prev.tint===tint&&prev.movie===movie)return;
    const reverse=changed&&source===prev.previous?.source;
    const next={img,source,tint,movie,w,h};
    const existing=prev?.canvas;
    if(prev)stop(prev);
    pictures.set(d,next);
    if(!spec||!w||!h){
      existing?.remove();
      finish();
      return;
    }
    const canvas=next.canvas=existing||document.createElement("canvas");
    function raster(item){
      if(item.movie)return item.movie.canvas;
      const buf=document.createElement("canvas");
      buf.width=w;buf.height=h;
      const ctx=buf.getContext("2d");
      if(!changed&&item===prev&&item.canvas?.width){
        ctx.drawImage(item.canvas,0,0,w,h);
        return buf;
      }
      const im=item.img,fit=d.dataset.fit||"contain";
      const ratio=fit==="cover"?Math.max(w/im.width,h/im.height):Math.min(w/im.width,h/im.height);
      const k=fit==="auto"?1:fit==="scale-down"?Math.min(1,ratio):ratio;
      const stretch=fit==="100% 100%"||im.src.includes("?w=");
      const iw=stretch?w:k*im.width,ih=stretch?h:k*im.height;
      const [px,py]=(d.dataset.pos||"50% 50%").split(" ").map(parseFloat);
      ctx.drawImage(im,(w-iw)*px/100,(h-ih)*py/100,iw,ih);
      if(item.tint){
        ctx.globalCompositeOperation="source-in";
        ctx.fillStyle="#"+((item.tint<<8|item.tint>>>24)>>>0).toString(16).padStart(8,"0");
        ctx.fillRect(0,0,w,h);
      }
      return buf;
    }
    const a=raster(prev),b=raster(next);
    const initial=reverse?1-prev.progress:0;
    if(movie)movie.mixing=true;
    next.previous={source:prev.source,movie:prev.movie};
    canvas.width=w;canvas.height=h;
    canvas.style.cssText="position:absolute;inset:0;width:100%;height:100%;pointer-events:none;border-radius:inherit";
    canvas.dataset.crossfade="";
    still(d);
    delete d.dataset.svgTint;
    if(!existing)d.prepend(canvas);
    const ctx=canvas.getContext("2d");
    run(next,d,spec,progress=>{
      const t=next.progress=lerp(initial,1,progress);
      if(progress>=1){
        canvas.remove();next.canvas=null;
        next.previous=null;
        if(movie)movie.mixing=false;
        finish();
        const retry=next.retry;next.retry=null;
        retry?.();
        return;
      }
      const now=performance.now();
      next.previous.movie?.advance(now);
      movie?.advance(now);
      ctx.clearRect(0,0,w,h);
      ctx.globalCompositeOperation="source-over";
      ctx.globalAlpha=1-t;ctx.drawImage(a,0,0,w,h);
      ctx.globalCompositeOperation="lighter";
      ctx.globalAlpha=t;ctx.drawImage(b,0,0,w,h);
    });
  }
  // Pixel targets (including fitOuter) use native CSS transitions. A
  // max-content -> max-content change has no CSS value change, so observe
  // the resolved border box and animate only the axes still intrinsic.
  const sizes=new Map();
  function intrinsic(d){
    const props=list(getComputedStyle(d).transitionProperty);
    const axes=["width","height"].filter(k=>d.style[k]==="max-content"&&props.includes(k));
    if(!axes.length)return;
    const tracks=axes.map(name=>({name}));
    function read(a){return a.name==="width"?d.offsetWidth:d.offsetHeight;}
    function clear(){
      for(const a of tracks){
        a.anim?.cancel();
        a.anim=null;
        a.target=null;
      }
    }
    function resolve(){
      if(!live||!d.isConnected||!d.getClientRects().length){clear();return;}
      for(const a of tracks){
        if(a.anim || d.style[a.name]!=="max-content")continue;
        const next=read(a), old=a.target;
        a.target=next;
        if(old==null||old===next)continue;
        const spec=timing(d,a.name);
        if(!spec)continue;
        const anim=a.anim=d.animate([{[a.name]:old+"px"},{[a.name]:next+"px"}],spec);
        if(document.timeline.currentTime!=null)anim.startTime=document.timeline.currentTime;
        anim.onfinish=()=>{
          if(a.anim!==anim)return;
          a.anim=null;
          anim.cancel();
          resolve();
        };
      }
    }
    const observer=new ResizeObserver(resolve);
    observer.observe(d,{box:"border-box"});
    // A new caption may arrive while the animated width masks the
    // intrinsic width. Re-measure from the current frame before painting.
    const mutations=new MutationObserver(()=>{
      const running=tracks.filter(a=>a.anim).map(a=>({a,from:read(a),effect:a.anim.effect}));
      for(const {a} of running)a.anim.effect=null;
      for(const item of running)item.next=read(item.a);
      for(const {a,from,effect,next} of running){
        // An outgoing caption can disappear without changing the target.
        // Preserve the original timeline and delay in that case.
        a.anim.effect=effect;
        if(next===a.target)continue;
        a.target=from;
        a.anim.cancel();
        a.anim=null;
      }
      resolve();
    });
    mutations.observe(d,{childList:true,characterData:true,subtree:true});
    sizes.set(d,()=>{observer.disconnect();mutations.disconnect();clear();});
  }
  function forget(d){
    const pic=pictures.get(d);
    if(pic){stop(pic);pic.canvas?.remove();pictures.delete(d);}
    if(images.has(d))refresh();
  }
  function dispose(d){
    sizes.get(d)?.();
    sizes.delete(d);
    const s=backgrounds.get(d);
    if(s){stop(s);if(s.loop)stop(s.loop);s.paint?.cancel();backgrounds.delete(d);}
    const icon=images.get(d);
    if(icon){if(icon.loop)stop(icon.loop);images.delete(d);}
    forget(d);
  }
  function reset(){
    for(const d of sizes.keys())dispose(d);
    for(const d of backgrounds.keys())dispose(d);
    for(const d of images.keys())dispose(d);
    for(const key of active.keys())stop(key);
    cancelAnimationFrame(frame);frame=0;
  }
  function parts(...nodes){
    if(!live)return;
    for(const d of nodes)if(d && (backgrounds.has(d)||hasAnimation(d)||d.style.transitionProperty.includes("background")))watch(d);
  }
  return {watch,parts,refresh,intrinsic,image,still,picture,defer,forget,dispose,reset,
    previous:d=>pictures.get(d)?.previous?.movie};
})();

// Same MOT1 time table, affine matrices and optional MOT2 alpha as the board. A single clock drives
// all visible canvases. Shared pixel sources live only for the mounted draft.
const Movies = (() => {
  const cache = new Map(),
    players = new Map();
  let timer = 0,
    raf = 0;
  function reset() {
    clearTimeout(timer);
    cancelAnimationFrame(raf);
    timer = raf = 0;
    players.clear();
    cache.clear();
  }
  function load(url) {
    if (cache.has(url)) return cache.get(url);
    const request = fetch(url)
      .then((r) => {
        if (!r.ok) throw Error("动画加载失败");
        return r.arrayBuffer();
      })
      .then((buf) => {
        const [magic, w, h, n, layers, loops, aw, ah] = new Uint32Array(
          buf,
          0,
          8,
        );
        const hasAlpha = magic === 0x32544f4d;
        if (magic !== 0x31544f4d && !(hasAlpha && layers)) throw Error("动画格式错误");
        const ends = new Uint32Array(buf, 32, n),
          matrices = new Float32Array(buf, 32 + 4 * n, 6 * n * layers);
        const offset = 32 + 4 * n + 24 * n * layers;
        const alpha = hasAlpha ? new Uint8Array(buf, offset, n * layers) : null;
        const alphaBytes = hasAlpha ? (n * layers + 3) & ~3 : 0;
        const pixels = new Uint8ClampedArray(buf, offset + alphaBytes);
        for (let i = 0; i < pixels.length; i += 4) {
          const c = pixels[i];
          pixels[i] = pixels[i + 2];
          pixels[i + 2] = c;
        }
        const images = new Map();
        function image(i) {
          if (!images.has(i)) {
            const canvas = document.createElement("canvas");
            canvas.width = aw || w;
            canvas.height = ah || h;
            const size = canvas.width * canvas.height * 4;
            canvas
              .getContext("2d")
              .putImageData(
                new ImageData(
                  pixels.subarray(i * size, i * size + size),
                  canvas.width,
                  canvas.height,
                ),
                0,
                0,
              );
            if (!layers && images.size >= 8)
              images.delete(images.keys().next().value);
            images.set(i, canvas);
          }
          return images.get(i);
        }
        return { w, h, n, layers, loops, aw, ah, ends, matrices, alpha, image };
      });
    // Resizing a vector can generate many distinct textures. Share concurrent
    // requests, then let the player own them and rely on HTTP caching for reuse.
    cache.set(url, request);
    if (url.includes("?w=")) request.then(() => {
      if (cache.get(url) === request) cache.delete(url);
    }, () => {});
    request.catch(() => {
      if (cache.get(url) === request) cache.delete(url);
    });
    return request;
  }
  function draw(p, i) {
    const { w, h, aw, layers, matrices, alpha, image } = p.m,
      d = p.d,
      canvas = p.canvas;
    const width = (canvas.width = Math.max(1, d.clientWidth)),
      height = (canvas.height = Math.max(1, d.clientHeight));
    const ctx = canvas.getContext("2d");
    const fit = d.dataset.fit || "contain",
      pos = (d.dataset.pos || "50% 50%").split(" ").map(parseFloat);
    let sx = width / w,
      sy = height / h;
    if (fit !== "100% 100%")
      sx = sy =
        fit === "contain"
          ? Math.min(sx, sy)
          : fit === "cover"
            ? Math.max(sx, sy)
            : fit === "auto"
              ? 1
              : Math.min(1, sx, sy);
    ctx.translate(
      ((width - w * sx) * pos[0]) / 100,
      ((height - h * sy) * pos[1]) / 100,
    );
    ctx.scale(sx, sy);
    ctx.beginPath();
    ctx.rect(0, 0, w, h);
    ctx.clip();
    if (layers) {
      for (let j = 0; j < layers; j++) {
        const index = layers * i + j, k = index * 6;
        if (alpha && !alpha[index]) continue;
        ctx.save();
        if (alpha) ctx.globalAlpha = alpha[index] / 255;
        ctx.transform(...matrices.subarray(k, k + 6));
        ctx.drawImage(image(j), 0, 0, w, h);
        ctx.restore();
      }
    } else if (aw) {
      const cols = Math.floor(aw / w);
      ctx.drawImage(
        image(0),
        (i % cols) * w,
        Math.floor(i / cols) * h,
        w,
        h,
        0,
        0,
        w,
        h,
      );
    } else ctx.drawImage(image(i), 0, 0);
  }
  function advance(p,now) {
    const hidden =
      !p.d.getClientRects().length ||
      getComputedStyle(p.d).visibility === "hidden";
    if (hidden && !p.hidden && p.hidden_behavior === 1) p.time = initial(p);
    else if (p.enabled && p.playing && (!p.hidden || p.hidden_behavior === 2))
      p.time += (Math.max(0, now - p.last) * p.speed) / 1000;
    p.last = Math.max(p.last,now);
    p.hidden = hidden;
    if (hidden) return Infinity;
    const { ends, n, loops } = p.m,
      duration = ends[n - 1],
      limit = p.loop < 0 ? loops : p.loop;
    let pos = p.time % duration;
    if (limit && p.time >= duration * limit) {
      p.playing = false;
      p.finished = true;
      pos = duration - 1;
    }
    const i = ends.findIndex((end) => pos < end);
    if (p.frame !== i) {
      draw(p, i);
      p.frame = i;
    }
    if (p.enabled && p.playing && p.speed > 0 && n > 1)
      return ((ends[i] - pos) * 1000) / p.speed;
    return Infinity;
  }
  function tick(now) {
    raf = 0;
    let delay = Infinity;
    for (const p of players.values()) {
      if (p.m&&!p.mixing) delay = Math.min(delay, advance(p,now));
    }
    if (delay < 18) wake();
    else if (Number.isFinite(delay)) timer = setTimeout(wake, delay - 10);
  }
  function wake() {
    clearTimeout(timer);
    if (!raf) raf = requestAnimationFrame(tick);
  }
  function initial(p) {
    return p.m && p.start_frame
      ? p.m.ends[Math.min(p.start_frame, p.m.n - 1) - 1] || 0
      : 0;
  }
  function player(d) {
    if (!players.has(d))
      players.set(d, {
        d,
        playing: true,
        enabled: true,
        requested: true,
        loop: -1,
        speed: 1000,
        hidden_behavior: 0,
        start_frame: 0,
        time: 0,
        last: performance.now(),
      });
    return players.get(d);
  }
  function clear(d) {
    const p = players.get(d);
    if (!p) return;
    p.observer?.disconnect();
    p.pending=null;
    p.canvas?.remove();
    // Preserve the outgoing player's canvas and clock for the mix, not its
    // observer. Keep only the control settings on the new current slot.
    if(p.m)players.set(d,{...p,observer:null,canvas:null,m:null,url:null,source:null,advance:null,mixing:false});
    else p.url=null;
  }
  function attach(d, url, source = url) {
    const current = player(d);
    if (current.pending===url)return;
    current.pending=null;
    if (current.url === url) return;
    if (StyleMotion.defer(d,source,()=>attach(d,url,source)))return;
    current.pending = url;
    const old=StyleMotion.previous(d);
    const resume=old?.url===url?old:null;
    (resume?Promise.resolve(resume.m):load(url))
      .then((m) => {
        if (players.get(d) !== current || current.pending !== url || d.dataset.asset !== source)
          return;
        current.pending=null;
        if (current.m && current.source === source) {
          current.url=url;
          current.m = m;
          current.frame = -1;
          wake();
          return;
        }
        clear(d);
        const p=player(d);
        p.url = url;
        p.source = source;
        p.m = m;
        p.frame = -1;
        p.time = resume?.time ?? initial(p);
        p.playing = resume?.playing ?? p.requested;
        p.finished = resume?.finished ?? false;
        p.last = performance.now();
        clearTint(d);
        StyleMotion.still(d);
        p.canvas = resume?.canvas ?? document.createElement("canvas");
        p.canvas.style.cssText =
          "pointer-events:none;position:absolute;inset:0;width:100%;height:100%;border-radius:inherit";
        p.advance=now=>advance(p,now);
        p.advance(p.last);
        StyleMotion.picture(d,null,source,0,()=>{
          if(players.get(d)===p&&p.m){d.prepend(p.canvas);wake();}
        },p);
        p.observer = new ResizeObserver(() => {
          p.frame = -1;
          wake();
        });
        p.observer.observe(d);
        wake();
      })
      .catch((e) => {
        if (players.get(d) === current && current.pending === url) {
          current.pending = null;
          const v=vectors.get(d);
          if(v?.url===url)v.url=null;
          status(e.message, true);
        }
      });
  }
  function configure(d, key, v) {
    const p = player(d);
    for (const target of [p,StyleMotion.previous(d)]) {
      if(target)configurePlayer(target,key,v);
    }
    wake();
  }
  function configurePlayer(p,key,v) {
    if (key === "playing" && v && p.finished) {
      p.time = initial(p);
      p.finished = false;
    }
    p[key] = v;
    if (key === "playing") p.requested = v;
    if (key === "start_frame") {
      p.time = initial(p);
      p.finished = false;
    }
    p.last = performance.now();
    p.frame = -1;
  }
  function command(d, op, ms) {
    if (!d) return;
    const p = player(d);
    const old=StyleMotion.previous(d);
    if(old)commandPlayer(old,op,ms);
    commandPlayer(p,op,ms);
    wake();
  }
  function commandPlayer(p,op,ms) {
    if (op === 13) p.time = ms;
    else {
      if (op === 10 || op === 11 || p.finished) p.time = initial(p);
      p.playing = op === 12 ? !p.playing : op === 8 || op === 11;
      p.requested = p.playing;
    }
    p.last = performance.now();
    p.finished = false;
    p.frame = -1;
  }
  // Observe the final layout box, including grid, dynamic bindings and key icons.
  const vectors = new Map();
  // Reuse the raster supplied by the resource server. Mask the icon only,
  // so the widget's background, border and editor outline remain untouched.
  const tints = new WeakMap();
  function paintVector(d, v) {
    const tint = tints.get(d) || 0;
    clear(d);
    StyleMotion.picture(d,v.img,v.source,tint,()=>paintStill(d,v,tint));
  }
  function paintStill(d,v,tint) {
    if (tint) {
      StyleMotion.still(d);
      d.style.setProperty("--hmi-icon-mask", v.ready);
      d.style.setProperty("--hmi-icon-color", "#" + ((tint << 8 | tint >>> 24) >>> 0).toString(16).padStart(8,"0"));
      d.dataset.svgTint = "";
    } else {
      clearTint(d);
      StyleMotion.still(d,v.ready,"100% 100%");
    }
  }
  function clearTint(d) {
    if (!d.hasAttribute("data-svg-tint")&&!d.style.getPropertyValue("--hmi-icon-mask")) return;
    delete d.dataset.svgTint;
    d.style.removeProperty("--hmi-icon-mask");
    d.style.removeProperty("--hmi-icon-color");
  }
  function tint(d, value) {
    value = value | 0;
    if ((tints.get(d) || 0) === value) return;
    tints.set(d, value);
    const v = vectors.get(d);
    if (v?.ready) paintVector(d, v);
  }
  const vectorObserver = new ResizeObserver(entries => {
    for (const {target} of entries) refreshVector(target);
  });
  function vector(d, asset) {
    if (asset?.vector && vectors.get(d)?.asset.hash === asset.hash) {
      refreshVector(d);
      return true;
    }
    vectorObserver.unobserve(d);
    const owner=players.get(d);
    if(owner)owner.pending=null;
    if(!asset){StyleMotion.forget(d);clear(d);clearTint(d);StyleMotion.still(d);}
    vectors.delete(d);
    if (!asset?.vector) return false;
    vectors.set(d, {asset});
    vectorObserver.observe(d, {box:"border-box"});
    queueMicrotask(() => refreshVector(d));
    return true;
  }
  function refreshVector(d) {
    const v = vectors.get(d);
    if (!v || !d.clientWidth || !d.clientHeight) return;
    const fit = ["contain","cover","100% 100%","auto","scale-down"].indexOf(d.dataset.fit || "contain");
    const [x,y] = (d.dataset.pos || "50% 50%").split(" ").map(parseFloat);
    const source = d.dataset.asset;
    const url = source + "?w=" + d.clientWidth + "&h=" + d.clientHeight +
      "&fit=" + Math.max(0, fit) + "&pos=" + (101*x+y);
    if (v.url === url) return;
    v.url = url;
    if (v.asset.movie) {
      attach(d,url,source);
      return;
    }
    if(StyleMotion.defer(d,source,()=>{v.url=null;refreshVector(d);}))return;
    const img = new Image();
    img.onload = () => {
      if (vectors.get(d)!==v || v.url!==url) return;
      v.img=img;v.source=source;
      v.ready = "url(" + url + ")";
      paintVector(d, v);
    };
    img.onerror = () => {
      if (vectors.get(d)===v && v.url===url) {v.url=null;status("SVG 加载失败",true);}
    };
    img.src = url;
  }
  function preview(img, url) {
    load(url)
      .then((m) => {
        const canvas = document.createElement("canvas");
        // The poster for a fade-in would otherwise be transparent.
        let frame = 0, best = 0;
        if (m.alpha) {
          for (let i = 0; i < m.n; i++) {
            let sum = 0;
            for (let j = 0; j < m.layers; j++) sum += m.alpha[i * m.layers + j];
            if (sum > best) {
              best = sum;
              frame = i;
            }
            if (best === m.layers * 255) break;
          }
        }
        draw(
          {
            m,
            canvas,
            d: { clientWidth: m.w, clientHeight: m.h, dataset: {} },
          },
          frame,
        );
        img.src = canvas.toDataURL();
      })
      .catch(() => (img.alt = "解码失败"));
  }
  return {
    still(d,img,url,finish){
      if(StyleMotion.defer(d,url,()=>Movies.still(d,img,url,finish)))return;
      clear(d);
      StyleMotion.picture(d,img,url,0,()=>{clearTint(d);finish();});
    },
    dispose(d) {
      StyleMotion.dispose(d);
      vectorObserver.unobserve(d);
      vectors.delete(d);
      clear(d);
      players.delete(d);
    },
    reset() {
      StyleMotion.reset();
      vectorObserver.disconnect();
      vectors.clear();
      for (const p of players.values()) p.observer?.disconnect();
      reset();
    },
    attach,
    vector,
    tint,
    refreshVector,
    configure,
    command,
    preview,
    wake,
  };
})();
