"use strict";

// Clip the usual track/fill paints instead of baking the selected color into
// a bitmap. CSS variables, transitions and the shared animation clock still
// operate on their ordinary backgrounds.
function sliderRing(d, s, fill, interactive) {
  const track = document.createElement("span"), sweep = s.ArcSweep;
  track.dataset.part = "track";
  track.style.cssText = "position:absolute;inset:0;pointer-events:none;background-color:inherit";
  fill.before(track);
  d.dataset.slider = "circular";
  if (live) d.dataset.liveArc = "";
  const hit = interactive ? el("span",d) : null;
  if (hit) {
    hit.dataset.part = "arc-hit";
    hit.style.cssText = "position:absolute;inset:-"+s.TouchExtend+"px;touch-action:inherit";
  }
  let cx, cy, radius, thickness, previous, hitMask;
  const radians = Math.PI / 180;
  function point(x,y,r,a) {
    return [x+r*Math.cos(a*radians),y+r*Math.sin(a*radians)];
  }
  function sector(start, angle, extra = 0) {
    if (!angle || !radius) return 'path("M 0 0 Z")';
    const x = cx + extra, y = cy + extra;
    const outer = radius + extra, inner = Math.max(extra ? 1 : 0, radius-thickness-extra);
    const end = start + angle;
    const at = (r,a) => point(x,y,r,a).join(" ");
    // Two arcs are required for a full turn. Opposite winding leaves the
    // center open for both drawing and browser pointer hit-testing.
    function edge(r,a,b,clockwise) {
      const arc = "A"+r+" "+r+" 0 0 "+clockwise+" ";
      return arc+at(r,(a+b)/2)+arc+at(r,b);
    }
    let p = "M"+at(outer,start)+edge(outer,start,end,1)+"L"+at(inner,end);
    if (inner) p += edge(inner,end,start,0);
    p += "Z";
    const cap = extra + (s.ArcRounded ? thickness/2 : 0);
    if (cap && angle < 360) for (const a of [start,end]) {
      const [u,v] = point(x,y,radius-thickness/2,a);
      const arc = "A"+cap+" "+cap+" 0 0 1 ";
      p += "M"+(u+cap)+" "+v+arc+(u-cap)+" "+v+arc+(u+cap)+" "+v+"Z";
    }
    return 'path("'+p+'")';
  }
  function resize() {
    // The root owns track color and animation, while the clipped child
    // inherits only its paint. Keep the surrounding rectangle transparent.
    d.style.setProperty("background-clip","text","important");
    if (hit) hit.style.pointerEvents = d.disabled ? "none" : "auto";
    const x = Math.floor(d.clientWidth/2), y = Math.floor(d.clientHeight/2);
    if (x!==cx || y!==cy) {
      cx=x; cy=y;
      radius=Math.min(x,y);
      thickness=Math.min(radius,s.ArcThickness);
      track.style.clipPath=sector(s.ArcStart,sweep);
      if (hit) {
        hit.style.clipPath=sector(s.ArcStart,sweep,s.TouchExtend);
        // A thick rounded cap or a large touch allowance can extend past
        // the center. Keep the same 1px dead zone as the native hit test.
        if (radius<=thickness+s.TouchExtend) {
          if (!hitMask) {
            hitMask=el("span",d);
            hitMask.style.cssText="position:absolute;inset:0;pointer-events:none";
            hitMask.append(hit);
          }
          const e=s.TouchExtend, w=d.clientWidth+e, h=d.clientHeight+e;
          hitMask.style.clipPath='path(evenodd,"M'+(-e)+' '+(-e)+'H'+w+'V'+h+'H'+(-e)+'ZM'+(x+1)+' '+y+'a1 1 0 1 0 -2 0a1 1 0 1 0 2 0Z")';
        } else if (hitMask) hitMask.style.clipPath="none";
      }
    }
    previous=undefined; // paint() has just reset the fill's styles
    return thickness;
  }
  function draw(fraction,knob) {
    const angle=Math.floor(sweep*fraction+1e-9);
    if (angle===previous) return;
    previous=angle;
    const start=s.ArcStart+(s.Reverse?sweep-angle:0);
    fill.style.clipPath=sector(start,angle);
    const end=s.Reverse?start:start+angle;
    const [x,y]=point(0,0,radius-Math.floor(thickness/2),end);
    this.x=cx+Math.floor(x+1e-8);
    this.y=cy+Math.floor(y+1e-8);
    this.half=Math.floor(thickness/2);
    if (knob) {
      knob.style.left=this.x+"px";
      knob.style.top=this.y+"px";
    }
  }
  function position(e) {
    const r=d.getBoundingClientRect();
    if (!r.width || !r.height) return;
    const x=(e.clientX-r.left)*d.clientWidth/r.width-cx;
    const y=(e.clientY-r.top)*d.clientHeight/r.height-cy;
    if (x*x+y*y<1) return;
    return (Math.atan2(y,x)/radians-s.ArcStart+720)%360;
  }
  function begin(p,e,fraction) {
    p.angle=p.travel=position(e)??0;
    if (sweep===360 && (p.angle<=1 || p.angle>=359))
      p.travel=(fraction>.5)!==s.Reverse ? 360 : 0;
  }
  function drag(p,e) {
    const a=position(e);
    if (a!=null) {
      if (sweep===360) {
        let delta=a-p.angle;
        if (delta>180) delta-=360;
        if (delta< -180) delta+=360;
        p.travel=Math.max(0,Math.min(360,p.travel+delta));
      } else p.travel=a;
      p.angle=a;
    }
    if (p.travel>sweep) return p.travel-sweep<360-p.travel ? 1 : 0;
    return p.travel/sweep;
  }
  return {resize,draw,begin,drag};
}

widgetAdapters.set("slider", {
  noFont: true,
  partEditor: true,
  handlesGestures: true,
  slideAction: true,
  css: "div[data-widget=slider],div[data-widget=bar]{overflow:visible;background:#64748b;border-radius:999px}" +
    "div[data-slider=circular]{border-radius:0}" +
    "div[data-slider=circular][data-live-arc]{pointer-events:none}",
  changeField(n, key, val, c) {
    if (key === "orientation" && (c.orientation === "circular" || val === "circular")) {
      const next = {orientation: val}, removed = [];
      if (val !== "circular") {
        if (c.arc) removed.push("arc");
      } else {
        // Keep custom dimensions. A new 300×20 (or nested 240×20) bar
        // should become a usable circle as soon as the user selects it.
        if ([240,300].includes(+c.width) && +c.height === 20) next.height = c.width;
        if (c.knob?.inside) removed.push("knob.inside");
        if (c.knob?.inset) removed.push("knob.inset");
        const clean = (path, rules) => {
          const styles = Array.isArray(rules) ? Object.assign({},...rules) : rules;
          for (const [name,value] of Object.entries(styles || {})) {
            if (/^(border|outline|padding|box-shadow|background-image)/.test(name) ||
                (name === "background" && /^(linear-gradient|resource)\(/.test(value)))
              removed.push(path+"."+name);
          }
        };
        clean("style", c.style);
        for (const part of ["track","fill"])
          for (const [state,rules] of Object.entries(c.styles?.[part] || {}))
            clean("styles."+part+"."+state,rules);
      }
      if (removed.length && !confirm("切换方向会移除不适用的配置 " + removed.join("、") + "，继续？")) {
        inspect();
        return true;
      }
      for (const k of removed) next[k] = "";
      patch(n,next);
      return true;
    }
    if (key !== "mode") return false;
    const next = { mode: val };
    const drop =
      val === "readonly"
        ? [
            "write_mode",
            "write_interval",
            "sync_timeout",
            "slide_action",
            "bubble",
            "knob",
            "styles.knob",
            "styles.bubble",
          ]
        : ["grow"];
    const keys = drop.filter(
      (k) => k.split(".").reduce((a, b) => a?.[b], c) != null,
    );
    if (
      keys.length &&
      !confirm("切换模式会移除不适用的配置 " + keys.join("、") + "，继续？")
    ) {
      inspect();
      return true;
    }
    for (const k of keys) next[k] = "";
    patch(n, next);
    return true;
  },
  inspect({ kind, c, field, section, container }) {
    const rw = c.mode === "readwrite",
      circular = c.orientation === "circular",
      ease = ["linear", "ease-in", "ease-out", "ease-in-out"];
    section("进度条");
    field("mode", "模式 · 只读 / 读写", "readonly", ["readonly", "readwrite"]);
    for (const [k, t, v] of [
      ["min", "最小值", 0],
      ["max", "最大值", 100],
      ["step", "步长", 1],
    ])
      field(k, t, v, "number").step = "0.001";
    field(
      "value",
      "数值 · 默认跟随实体",
      c.entity ? { entity: c.entity } : (c.min ?? 0),
      "yaml",
      true,
    );
    const orientation = field("orientation", "方向", "auto", ["auto", "horizontal", "vertical", "circular"]);
    orientation.options[3].textContent = "圆环 · circular";
    field("reverse", "反向", false, "checkbox");
    if (circular) {
      for (const [k, title, def, min, max] of [
        ["start_angle", "起始角度 °", 135, 0, 359],
        ["sweep_angle", "弧长角度 °", 270, 1, 360],
        ["thickness", "圆环厚度 px", 16, 1, 4096],
      ]) Object.assign(field("arc."+k,title,def,"number"), {min,max});
      field("arc.rounded", "圆形端点", true, "checkbox");
      el("small",container(),"0° 在右侧，顺时针增加。圆环按短边居中，中心留空可放置其他控件。轨道和填充使用纯色，可设置透明度、过渡及循环动画。").className="wide";
    }
    field("disabled", "禁用 · 布尔、实体或模板", false, "yaml", true);
    field("touch_extend", "触摸扩展 px", 12, "number");
    field("anim_duration", "过渡时长 ms", 200, "number");
    field("anim_easing", "缓动", "ease-out", ease);
    if (rw) {
      section("滑动写入");
      field("write_mode", "松手 / 实时", "release", ["release", "realtime"]);
      field("write_interval", "实时写入间隔 ms", 100, "number");
      field("sync_timeout", "回读超时 ms", 3000, "number");
      field("knob.enabled", "显示手柄", true, "checkbox");
      if (!circular) {
        field("knob.inside", "手柄行程限制在轨道内", false, "checkbox");
        field("knob.inset", "手柄两端留白 px（内嵌时）", 0, "number");
      }
      field("bubble.enabled", "拖动气泡", true, "checkbox");
      field("bubble.text", "气泡文字 · 静态或 JS 模板，留空显示数值", "", "multiline", true)
        .placeholder = '[[[ return trigger.value + "%"; ]]]';
      field("bubble.gap", "手柄间距 px", 8, "number");
    } else {
      section("入场生长");
      field("grow.enabled", "启用", true, "checkbox");
      field("grow.duration", "时长 ms", 400, "number");
      field("grow.interval", "最短间隔 ms", 3000, "number");
      field("grow.easing", "缓动", "ease-out", ease);
    }
    for (const p of kind.parts) {
      if (!rw && ["knob", "bubble"].includes(p.name)) continue;
      section(p.label + "样式");
      field("styles." + p.name, "状态样式", {}, "yaml", true);
    }
  },
  mount(d, n, source, data) {
    const s = n.slider,
      owner = live ? preview : null,
      spec = data.interactions?.[n.id] || {};
    const span = s.Max - s.Min,
      scale = s.Scale;
    const interactive = owner && (s.Writable || spec.Mask & 3);
    const fill = el("span", d),
      ring = s.Orientation===3 ? sliderRing(d,s,fill,interactive) : null,
      knob = s.Writable && !s.NoKnob ? el("span", d) : null;
    fill.dataset.part = "fill";
    if (knob) knob.dataset.part = "knob";
    d.setAttribute("role", s.Writable ? "slider" : "progressbar");
    d.setAttribute("aria-valuemin", s.Min / scale);
    d.setAttribute("aria-valuemax", s.Max / scale);
    const styles = new Map(
      (n.partStyles || []).map((x) => [x.part + "/" + x.state, x.style]),
    );
    const normal = document.createElement("span").style,
      main = document.createElement("span").style;
    normal.cssText = d.style.cssText;
    const keys = new Set();
    for (const x of n.partStyles || [])
      if (x.part === "main") {
        main.cssText = x.style;
        for (const k of main) keys.add(k);
      }
    let horizontal,
      reverse,
      bubble,
      face,
      press,
      timeout,
      pending,
      ready = false,
      shown = !owner,
      lastGrow = -Infinity;
    let confirmed = s.Min,
      current = s.Min,
      visual = s.Min,
      frame;
    const snap = (v) => {
      v = Math.max(s.Min, Math.min(s.Max, Math.round(v)));
      const lo = s.Min + Math.floor((v - s.Min) / s.Step) * s.Step,
        hi = Math.min(lo + s.Step, s.Max);
      return v - lo < hi - v ? lo : hi;
    };
    let path, queued, evaluating = false;
    function showCaption(job, text) {
      if (preview !== owner || bubble !== job.node || press?.caption !== job || job.done) return;
      job.done = true;
      clearTimeout(press.captionTimer);
      press.captionTimer = null;
      TextCarousel.set(bubble,text || (job.value / scale).toFixed(Math.log10(scale)),()=>{if(press&&bubble)placeBubble()});
      bubble.style.visibility = "visible";
      placeBubble();
    }
    async function formatBubble() {
      if (evaluating) return;
      evaluating = true;
      try {
        while (queued) {
          const job = queued;
          queued = null;
          try {
            const result = await api("actions/preview", "POST", {
              draft: data.draft, widget: d.id, event: "slider_bubble",
              slider: { phase: 2, from: job.from, value: job.value },
            });
            showCaption(job, result.text);
          } catch { showCaption(job); }
        }
      } finally { evaluating = false; }
    }
    function draw(v) {
      visual = v;
      const p = (100 * (v - s.Min)) / span;
      if (ring) ring.draw((v-s.Min)/span,knob);
      else fill.style[horizontal ? "width" : "height"] = p + "%";
      if (!s.Writable) return;
      if (path) {
        const fraction = (horizontal === reverse ? 100 - p : p) / 100;
        const pos = path.pad + Math.round(path.travel * fraction) + "px";
        knob.style.left = horizontal ? pos : path.cross;
        knob.style.top = horizontal ? path.cross : pos;
      } else if (knob && !ring) {
        knob.style.left = horizontal ? (reverse ? 100 - p : p) + "%" : "50%";
        knob.style.top = horizontal ? "50%" : (reverse ? p : 100 - p) + "%";
      }
      if (bubble) {
        if (press.caption?.value !== v) {
          const job = press.caption = {node: bubble, value: v, from: press.origin};
          if (s.BubbleTemplate) {
            press.captionTimer ??= setTimeout(() => {
              if (bubble === job.node && press) showCaption(press.caption);
            }, 150);
            queued = job;
            formatBubble();
          } else bubble.textContent = s.BubbleText || (v / scale).toFixed(Math.log10(scale));
        }
        placeBubble();
      }
    }
    function placeBubble() {
      if (s.BubbleTemplate) {
        if (!bubble.textContent) return;
        const w = bubble.offsetWidth, h = bubble.offsetHeight;
        if (w > (press.width || 0)) bubble.style.minWidth = (press.width = w) + "px";
        if (h > (press.height || 0)) bubble.style.minHeight = (press.height = h) + "px";
      }
      const r = (knob || fill).getBoundingClientRect(),
        stage = $("stage"),
        a = stage.getBoundingClientRect(),
        z = a.width / stage.offsetWidth || 1;
      const edge = reverse ? r.bottom : r.top;
      const withoutKnob = ring && !knob;
      const top = withoutKnob ? r.top+(ring.y-ring.half)*z : knob || horizontal ? r.top : edge;
      const bottom = withoutKnob ? r.top+(ring.y+ring.half)*z : knob || horizontal ? r.bottom : edge;
      const center = withoutKnob ? r.left+ring.x*z : knob || !horizontal ? (r.left + r.right) / 2 : reverse ? r.left : r.right;
      let y = (top - a.top) / z - s.Gap - bubble.offsetHeight;
      if (y < 0) y = (bottom - a.top) / z + s.Gap;
      const x = (center - a.left) / z - bubble.offsetWidth / 2;
      bubble.style.left =
        Math.max(0, Math.min(x, stage.offsetWidth - bubble.offsetWidth)) +
        "px";
      bubble.style.top =
        Math.max(0, Math.min(y, stage.offsetHeight - bubble.offsetHeight)) +
        "px";
    }
    let inner,content;
    if (!ring) {
      inner=el("span",d);
      const clip=el("span",d);
      clip.dataset.part = "fill-clip";
      clip.style.cssText = "position:absolute;inset:0;overflow:hidden;border-radius:inherit;pointer-events:none";
      content=el("span",clip);
      content.append(fill);
      d.append(inner);
      if (knob) (s.Inside ? d : inner).append(knob);
    }
    function paint(redraw = true) {
      const states = [
        "default",
        d.matches(":focus") && "focused",
        owner && d.matches(":hover") && "hovered",
        press && "pressed",
        d.disabled && "disabled",
      ].filter(Boolean);
      const css = (p) =>
        states.map((x) => styles.get(p + "/" + x) || "").join(";");
      main.cssText = normal.cssText + ";" + css("main");
      for (const k of keys) d.style.setProperty(k, main.getPropertyValue(k));
      const cs = getComputedStyle(d);
      horizontal =
        s.Orientation === 1 ||
        (!s.Orientation && d.offsetWidth >= d.offsetHeight);
      reverse = s.Reverse !== (horizontal && cs.direction === "rtl");
      if (owner)
        d.style.touchAction = s.Writable ? (ring ? "none" : horizontal ? "pan-y" : "pan-x") : "auto";
      const base =
        "position:absolute;box-sizing:border-box;pointer-events:none;";
      fill.style.cssText =
        base + (ring ? "inset:0;" : "border-radius:999px;") + "background:#247ade;" + css("indicator");
      let side;
      if (ring) {
        side=ring.resize()+"px";
      } else {
        content.style.cssText = inner.style.cssText =
          base + "inset:" +
          [cs.paddingTop, cs.paddingRight, cs.paddingBottom, cs.paddingLeft].join(" ") + ";";
        fill.style[horizontal ? "height" : "width"] = "100%";
        fill.style[
          horizontal ? (reverse ? "right" : "left") : reverse ? "top" : "bottom"
        ] = "0";
        side = (horizontal ? d.offsetHeight : d.offsetWidth) + "px";
      }
      if (knob) {
        const raw = css("knob")
          .replace(/(^|;)padding(-left|-right|-top|-bottom)?:/g, "$1margin$2:")
          .replace(
            /var\((--[\w-]+)\)/g,
            (a, k) => cs.getPropertyValue(k).trim() || a,
          );
        knob.style.cssText =
          base + "background:white;border-radius:999px;margin:4px;" + raw;
        const k = knob.style;
        const [t, r, b, l] = ["Top", "Right", "Bottom", "Left"].map(
          (x) => k["margin" + x] || "0px",
        );
        k.margin = "";
        k.width = "calc(" + side + " + " + l + " + " + r + ")";
        k.height = "calc(" + side + " + " + t + " + " + b + ")";
        k.transform =
          "translate(calc(-" +
          side +
          " / 2 - " +
          l +
          "),calc(-" +
          side +
          " / 2 - " +
          t +
          "))";
        if (s.Inside) {
          k.transform = "none";
          const axis = horizontal ? "width" : "height";
          k[axis] = "clamp(1px," + k[axis] + ",100%)";
          const length = horizontal ? d.clientWidth : d.clientHeight,
            size = horizontal ? knob.offsetWidth : knob.offsetHeight,
            room = Math.max(0, length - size),
            pad = Math.min(s.Inset, Math.max(0, Math.floor((room - 1) / 2)));
          path = {length, size, pad, travel: room - 2 * pad,
            cross: "calc(0px - " + (horizontal ? t : l) + ")"};
        }
      }
      if (bubble) {
        const vars = Array.from(d.style)
          .filter((k) => k.startsWith("--"))
          .map((k) => k + ":" + d.style.getPropertyValue(k))
          .join(";");
        bubble.style.cssText =
          base +
          "white-space:nowrap;text-align:center;z-index:2147483647;background:#1e293b;color:white;padding:5px 10px;border-radius:8px;" +
          vars +
          ";" +
          css("bubble");
        if (face) bubble.style.fontFamily = face;
        if (s.BubbleTemplate) {
          if (!bubble.textContent) bubble.style.visibility = "hidden";
          if (press.width) bubble.style.minWidth = press.width + "px";
          if (press.height) bubble.style.minHeight = press.height + "px";
        }
      }
      StyleMotion.parts(d,fill,knob,bubble);
      if (redraw !== false) draw(visual);
    }
    const shouldGrow = now => owner && s.Grow && s.GrowDuration && now - lastGrow >= s.Interval;
    function target(v, enter = false, instant = false) {
      const now = performance.now(), grow = enter && v > s.Min && shouldGrow(now);
      current = v;
      d.setAttribute("aria-valuenow", v / scale);
      cancelAnimationFrame(frame);
      if (!shown) return;
      if (grow) {
        lastGrow = now;
        draw(s.Min);
      }
      const from = visual,
        ms = grow
          ? s.GrowDuration
          : enter || instant || !owner
            ? 0
            : s.Duration;
      if (!ms || v === from) {
        draw(v);
        return;
      }
      const ease = grow ? s.GrowEase : s.Ease;
      function tick(t) {
        const p = Math.max(0, Math.min(1, (t - now) / ms)),
          q = [p, p * p, 1 - (1 - p) ** 2, p * p * (3 - 2 * p)][ease];
        draw(from + (v - from) * q);
        if (p < 1) frame = requestAnimationFrame(tick);
      }
      frame = requestAnimationFrame(tick);
    }
    function active() {
      const node = owner?.nodes.get(d.id);
      return (
        owner &&
        live &&
        preview === owner &&
        !d.disabled &&
        d.isConnected &&
        node?.target &&
        !node.blocked &&
        !owner.active.has(node) &&
        (!owner.modal || owner.modal.contains(d))
      );
    }
    function send(phase, value) {
      if (
        !active() ||
        owner.deviceKey !== press.key ||
        $("previewDevices").disabled
      )
        return;
      const event = ["tap", "hold", "slide", "slide"][phase];
      api("actions/preview", "POST", {
        draft: data.draft,
        deviceKey: press.key,
        widget: d.id,
        event,
        slider: { phase, from: press.origin, value },
      }).catch((err) => {
        if (preview === owner) status(err.message, true);
      });
    }
    function commit(v, release) {
      const now = performance.now();
      if (!release && (!s.Realtime || now - press.last < s.WriteInterval))
        return;
      if (press.sent !== v) {
        if (s.Slide) send(release ? 3 : 2, v);
        press.sent = v;
        press.last = now;
      }
      if (!s.Bound) {
        confirmed = v;
        return;
      }
      pending = v;
      clearTimeout(timeout);
      timeout = setTimeout(() => {
        pending = undefined;
        if (!press?.drag) target(confirmed);
      }, s.Timeout);
    }
    function cancel() { PreviewTouch.cancel(d); }
    function finish() {
      if (!press) return;
      const p = press;
      press = null;
      clearTimeout(p.captionTimer);
      queued = null;
      bubble?.remove();
      bubble = null;
      if (p.drag && current !== (pending ?? confirmed))
        target(pending ?? confirmed);
      paint();
    }
    function drag(p, e, release) {
      const r = (path || ring ? d : inner).getBoundingClientRect();
      if (!p.drag) {
        p.drag = true;
        if (s.Bubble && !release) {
          bubble = el("span", root);
          bubble.dataset.part = "bubble";
          visual = current;
          paint(false);
        }
      }
      if (!r.width || !r.height) return cancel();
      let fraction = ring ? ring.drag(p,e) : horizontal
        ? (e.clientX - r.left) / r.width
        : (r.bottom - e.clientY) / r.height;
      if (path?.travel) fraction = (fraction * path.length - path.pad - path.size / 2) / path.travel;
      const v = snap(s.Min + span * (reverse ? 1 - fraction : fraction));
      target(v, false, true);
      commit(v, release);
    }
    if (owner) {
      d.onModalEnter = () => {
        if (ready) draw(shouldGrow(performance.now()) ? s.Min : pending ?? confirmed);
      };
      d.onSceneHide = () => {
        shown = false;
        cancel();
        cancelAnimationFrame(frame);
      };
      d.onSceneShow = () => {
        if (!shown) {
          shown = true;
          paint();
          if (ready) target(pending ?? confirmed, true);
        }
      };
      d.cancelGesture = cancel;
      if (interactive) {
        if (!ring && s.TouchExtend) {
          const hit = el("span", d);
          hit.style.cssText =
            "position:absolute;inset:-" +
            s.TouchExtend +
            "px;touch-action:inherit";
        }
        d.oncontextmenu = (e) => e.preventDefault();
        PreviewTouch.bind(d, {
          active,
          axis: () => s.Writable ? (ring ? "xy" : horizontal ? "x" : "y") : null,
          begin(p,e) {
            press = p;
            p.origin = current;
            p.last = -Infinity;
            ring?.begin(p,e,(current-s.Min)/span);
            paint();
          },
          holdMS: spec.HoldMS,
          hold: spec.Mask & 2 ? p => send(1,p.origin) : null,
          tap: spec.Mask & 1 ? p => send(0,p.origin) : null,
          drag, finish,
        });
        d.onpointerenter = d.onpointerleave = d.onfocus = d.onblur = paint;
      } else d.style.pointerEvents = "none";
    }
    const resize = new ResizeObserver(paint);
    resize.observe(d);
    variableSurfaces.set(d, paint);
    d.widgetDispose = () => {
      cancel();
      clearTimeout(timeout);
      cancelAnimationFrame(frame);
      resize.disconnect();
    };
    paint();
    return (_, prop, v) => {
      if (prop === "disabled") {
        paint();
        return true;
      }
      if (prop.startsWith("font_resource:bubble:")) {
        const font = resourceManifest[v];
        if (font?.kind === "font") {
          face = [
            font,
            ...(font.fallback || []).map((id) => resourceManifest[id]),
          ]
            .map(fontName)
            .join(",");
          paint();
        }
        return true;
      }
      if (prop !== "value") return false;
      confirmed = snap(Number(v));
      if (pending === confirmed) {
        pending = undefined;
        clearTimeout(timeout);
      }
      if (
        !press?.drag &&
        pending === undefined &&
        (!ready || current !== confirmed)
      )
        target(confirmed, !ready);
      ready = true;
      return true;
    };
  },
});
