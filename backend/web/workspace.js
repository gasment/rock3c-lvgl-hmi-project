"use strict";
const $ = (id) => document.getElementById(id),
  root = $("stage").attachShadow({ mode: "open" }),
  Y = CodeEditor.yaml;

// Editor chrome has its own preference. Never send it to the preview or panel.
function editorTheme() {
  const key = "hmi.editor.theme";
  const button = $("editorTheme"), media = matchMedia("(prefers-color-scheme: dark)");
  const names = {auto:"自动", light:"浅色", dark:"深色"};
  let mode = "auto";
  try {
    const saved = localStorage.getItem(key);
    if (Object.hasOwn(names,saved)) mode = saved;
  } catch {}
  const next = () => mode === "auto" ? (media.matches ? "light" : "dark")
    : mode === (media.matches ? "light" : "dark") ? (media.matches ? "dark" : "light") : "auto";
  function render() {
    document.documentElement.dataset.editorTheme = mode === "auto"
      ? (media.matches ? "dark" : "light") : mode;
    button.dataset.mode = mode;
    button.querySelector("span").textContent = names[mode];
    button.title = "编辑器主题 · " + (mode === "auto" ? "跟随浏览器" : names[mode]) +
      "，点击切换到" + (next() === "auto" ? "跟随浏览器" : names[next()]);
    button.setAttribute("aria-label",button.title);
  }
  button.onclick = () => {
    mode = next();
    try { localStorage.setItem(key,mode); } catch {}
    render();
  };
  media.addEventListener("change",render);
  render();
}
editorTheme();

function splitPanes() {
  const main = document.querySelector("main"),
    bars = [...main.querySelectorAll(".split")];
  const defaults = [332, 406],
    min = [244, 270],
    keys = ["--tree-width", "--props-width"];
  const wanted = keys.map(
    (k, i) => Number(localStorage.getItem(k)) || defaults[i],
  );
  const widths = [...wanted];
  function layout(prefer = 1) {
    const space = main.clientWidth - 318;
    for (const i of [prefer, 1 - prefer]) {
      const limit = space - (i === prefer ? min[1 - i] : widths[prefer]);
      widths[i] = Math.max(min[i], Math.min(limit, wanted[i]));
      main.style.setProperty(keys[i], widths[i] + "px");
    }
    bars.forEach((bar, i) => {
      bar.setAttribute("aria-valuenow", widths[i]);
      bar.setAttribute("aria-valuemin", min[i]);
      bar.setAttribute("aria-valuemax", space - widths[1 - i]);
    });
  }
  bars.forEach((bar, i) => {
    const sign = i ? -1 : 1;
    const set = (v) => {
      wanted[i] = v;
      layout(1 - i);
      wanted[i] = widths[i];
    };
    const save = () => localStorage.setItem(keys[i], wanted[i]);
    bar.onpointerdown = (e) => {
      if (e.button !== 0) return;
      const start = e.clientX,
        w = widths[i];
      bar.setPointerCapture(e.pointerId);
      bar.onpointermove = (ev) =>
        set(w + Math.round(sign * (ev.clientX - start)));
      bar.onlostpointercapture = () => {
        bar.onpointermove = null;
        save();
      };
    };
    bar.ondblclick = () => {
      wanted[i] = defaults[i];
      layout(i);
      save();
    };
    bar.onkeydown = (e) => {
      if (!["ArrowLeft", "ArrowRight", "Home"].includes(e.key)) return;
      e.preventDefault();
      set(
        e.key === "Home"
          ? defaults[i]
          : widths[i] + sign * (e.key === "ArrowLeft" ? -12 : 12),
      );
      save();
    };
  });
  new ResizeObserver(() => layout()).observe(main);
  layout();
}
splitPanes();
let doc,
  revision,
  saved,
  selected,
  raw = false,
  live = false,
  zoom = 0,
  scale,
  seq = 0,
  timer,
  busy = false,
  kinds;
const back = [],
  forward = [];
const el = (tag, parent, text) => {
  let e = document.createElement(tag);
  if (text != null) e.textContent = text;
  parent.append(e);
  return e;
};
function status(msg, error = false) {
  $("status").textContent = msg;
  $("status").classList.toggle("error", error);
}
async function api(path, method = "GET", body) {
  const r = await fetch("/api/" + path, {
    method,
    cache: "no-store",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (r.status === 401) location.href = "/login";
  const v = await r.json();
  if (!r.ok) throw Error(v.error || r.statusText);
  return v;
}
// Device settings belong to the gateway. Never copy them into layout drafts.
const deviceHeader = document.querySelector("header");
if (typeof BroadcastChannel === "function") {
  const changes = new BroadcastChannel("hmi.device-info");
  let generation = 0;
  changes.onmessage = async ({data}) => {
    if (data !== "changed") return;
    const ticket = ++generation;
    try {
      const info = await api("device-info");
      if (generation !== ticket) return;
      const name = info.device_name || "ROCK 3C";
      deviceHeader.dataset.deviceId = info.device_id;
      document.title = "布局编辑器 · " + name;
      $("editorDevice").title = $("editorDevice").textContent = info.device_name;
      $("screenDevice").title = $("screenDevice").textContent = name;
    } catch (error) { status(error.message, true); }
  };
}
const parsedConfigs=new WeakMap();
// View helpers read this cache. Writers and inspectors receive private copies.
const readConfig = n => {
  const old=parsedConfigs.get(n);
  if(old && old.yaml===n.yaml)return old.value;
  let value;
  try {value=Y.load(n.yaml)||{}} catch {value={}}
  parsedConfigs.set(n,{yaml:n.yaml,value});
  return value;
};
const cfg=n=>structuredClone(readConfig(n));
let popupMode = false, popupKind;
const popupRoot = {
  get children() { return doc.popups; },
  set children(v) { doc.popups = v; },
  get components() { return doc.components; },
};
const treeRoot = () => popupMode ? popupRoot : doc;
const isRoot = n => n === doc || n === popupRoot;
function entries(p = doc) {
  const items = [];
  function visit(p) {
    for(const n of p.children || []) {
      items.push({n,p});
      if(n.children?.length)visit(n);
    }
  }
  visit(p);
  if (p === doc) visit(popupRoot);
  return items;
}
const tabSelection = new Map();
function switchTree(next, target) {
  if (popupMode !== next) {
    tabSelection.set(popupMode, selected);
    popupMode = next;
  } else if (!target) return;
  if (target) {
    choose(target, true);
    const row = $("tree").querySelector(".tree-item.active");
    row?.focus({preventScroll: true});
    row?.scrollIntoView({block: "center", inline: "nearest"});
    return;
  }
  const uid = tabSelection.get(next);
  choose(entries({children:treeRoot().children}).find(x => x.n.uid === uid)?.n ?? (next ? doc.popups?.[0] : undefined));
}
$("treeTab").onclick = () => switchTree(false);
$("popupTab").onclick = () => switchTree(true);
const current = () => entries().find((x) => x.n.uid === selected);
const snapshot = () => JSON.stringify([doc, selected, popupMode]);
function controls(typing=false) {
  $("rev").textContent =
    "r" + revision + (typing || JSON.stringify(doc) !== saved ? " · 未保存" : "");
  $("undo").disabled = !back.length;
  $("redo").disabled = !forward.length;
  $("save").disabled = busy;
  $("import").disabled = busy || live || $("automation").disabled || $("gestures").disabled;
  $("import").title = live ? "退出预览后可导入配置" : "从本地 JSON 恢复布局草稿或检查自动化、手势";
  const cur = current();
  for (const b of $("tools").children) b.disabled = !cur;
  const p = insertionParent(cur);
  $("add").textContent = !cur ? "＋ 新增" : p === cur.n ? "＋ 子级" : "＋ 同级";
  $("add").title = isRoot(p) ? "在根层新增" : "新增到 " + p.id;
  $("addRoot").textContent = popupMode ? "＋ 弹窗" : "＋ 根层";
  $("addRoot").title = popupMode ? "新增全局弹窗" : "始终在画布根层新增";
  if (p === popupRoot) $("add").textContent = "＋ 弹窗";
  $("widgetType").disabled = p === popupRoot;
  $("add").disabled = !kinds.size || !canInsert(p);
  $("addRoot").disabled = !kinds.size;
  $("cloneYaml").disabled = !cur;
  WidgetClipboard.refresh(cur);
}
function change(fn, refresh = true) {
  const before = snapshot();
  if (fn() === false) return; // A rejected grid reorder has made no edits.
  back.push(before);
  if (back.length > 80) back.shift();
  forward.length = 0;
  update(refresh);
}
function historyStep(from, to) {
  if (from.length) {
    const step=from.pop();
    if(typeof step==="string"){
      to.push(snapshot());
      [doc, selected, popupMode] = JSON.parse(step);
    }else{
      const item=entries().find(x=>x.n.uid===step.uid);
      if(!item){from.push(step);return}
      to.push({...step,yaml:item.n.yaml,selected,popupMode});
      item.n.yaml=step.yaml;
      ({selected,popupMode}=step);
    }
    update();
  }
}
$("undo").onclick = () => historyStep(back, forward);
$("redo").onclick = () => historyStep(forward, back);
function update(refresh = true, reveal = false, typing = false) {
  clearTimeout(editClock);
  LayoutEditor.reset();
  $("previewTheme").disabled = true;
  resetPreviewDevices();
  tree(reveal);
  controls(typing);
  clearTimeout(timer);
  connection?.abort();
  preview?.stop();
  preview = null;
  const token = ++seq;
  // Start I/O before building the inspector. Consecutive keystrokes still
  // share one pending revision, including while an earlier request is in flight.
  if(live || typing)timer = setTimeout(() => render(token), live?120:16);
  else void render(token);
  if (refresh) inspect();
}
function choose(n, reveal = false) {
  WidgetClipboard.retarget();
  selected = n?.uid;
  if (live || (canSelectMounted() && (!n || treeView.nodes.get(n.uid)?.n===n && root.getElementById(n.id)?.dataset.guide))) {
    tree(reveal);
    controls();
    inspect();
    if(!live){syncGuide();LayoutEditor.refresh()}
  } else update(true, reveal);
}
function layoutMode(c, n) {
  const overrides = overridesFor(c), display = overrides.layoutMode;
  if (display === "flex") return "flex";
  if (display === "grid") return "grid";
  const configured = c.layoutMode || c.layout?.mode;
  if (configured) return configured === "flow" ? "flex" : configured;
  if (overrides.areas && overrides.areas !== "none") return "grid";
  const host = n && /grid-|display\s*:/.test(doc.css) && root.getElementById(n.id);
  if (host?.fixedFlex) return "flex";
  const compiled = host?.style?.display;
  return ["flex","grid"].includes(compiled) ? compiled : "absolute";
}
function layoutHost(p) {
  while (p && p.type === "group") p = entries().find(x=>x.n===p)?.p;
  return p;
}
function fixedSlots(c) {
  const slots = c.layout?.slots;
  return slots?.compact === false && (Number(slots.rows)>0 || Number(slots.columns)>0) ? slots : null;
}
// The parent editor keeps the authored Flex mode. Fixed slots expose the
// same physical placement controls and tree ordering as a native Grid.
function parentMode(p) {
  p = layoutHost(p);
  if (!p || isRoot(p)) return "absolute";
  const c = cfg(p), mode = layoutMode(c, p);
  return mode === "flex" && fixedSlots(c) ? "grid" : mode;
}
// Keep coordinates and spans separate in the inspector. The persisted
// representation matches Grid, including the alternative "start / end".
function fixedCell(item) {
  const d = root.getElementById(item.id);
  const cell = d ? LayoutEditor.readCell(d) : {rows: 1, cols: 1};
  const c = cfg(item), style = LayoutEditor.style(item, c);
  for (const [axis, key] of [["row", "row"], ["column", "col"]]) {
    const line = style["grid-"+axis] ?? c.layout_item?.["grid_"+axis];
    const parts = String(line ?? "").trim().match(/^(\d+)(?:\s*\/\s*(span\s+)?(\d+))?$/);
    if (!parts) continue;
    cell[key] = Number(parts[1]);
    cell[key+"s"] = !parts[3] ? 1 : Number(parts[3]) - (parts[2] ? 0 : cell[key]);
  }
  return cell;
}
function editSlot(parent, item, axis, value, resize = false) {
  const cell = fixedCell(item);
  if (resize) cell[axis+"s"] = value;
  else cell[axis] = value || undefined;
  const plan = cell.row && cell.col
    ? LayoutEditor.fixedSlotPlan(parent, item, cell, !resize)
    : {cell};
  if (plan.error) throw Error(plan.error);
  change(() => {
    LayoutEditor.pinSlots(parent);
    if (plan.swap) LayoutEditor.cellPatch(plan.swap, plan.swapCell);
    LayoutEditor.cellPatch(item, plan.cell);
    if (cell.row && cell.col) LayoutEditor.sortSlots(parent);
  });
}
// A copy or tree drop has no pointer target. Preserve the footprint
// when moving into a fixed host, even when free cells are fragmented.
function freeSlotFor(parent, item) {
  const host = layoutHost(parent);
  const d = root.getElementById(item.id);
  if (!host || isRoot(host) || !root.getElementById(host.id)?.fixedFlex ||
      !d || LayoutEditor.absolute(item) || getComputedStyle(d.parentElement).display !== "grid") return;
  const {cols, rows} = LayoutEditor.readCell(d);
  if (cols === 1 && rows === 1) return;
  const slot = LayoutEditor.firstFixedSlot(host, cols, rows);
  if (!slot) status(host.id+" · 没有可容纳 "+rows+" 行 × "+cols+" 列的连续空槽", true);
  return slot;
}
function paddingOrigin(host) {
  const css = getComputedStyle(host);
  return [parseFloat(css.paddingLeft)||0,parseFloat(css.paddingTop)||0];
}
// Native percentages use the parent's content box. CSS can resolve against
// a grid cell, a Flex track or the padding box for absolute children.
const previewBoxes = new Map();
// Keep the final geometry until the compiler replaces this DOM node. A
// parent ResizeObserver still holds the previous frame's CSS in previewBoxes.
const manualGeometry = new WeakMap();
let canvasDrag = null;
// Reflow only intrinsic surfaces. Observe their inputs, never feed the
// measured size back into percentage children on the same axis.
const fitSurfaces = new Map(), fitPending = new Set();
function queueFit(host) {
  if (!fitSurfaces.has(host)) return;
  if (!fitPending.size) requestAnimationFrame(()=>{
    const batch=[...fitPending];
    fitPending.clear();
    for(const d of batch) if(d.isConnected) fitSurfaces.get(d)?.();
  });
  fitPending.add(host);
}
const fitOwners = new WeakMap();
const fitResize = new ResizeObserver(entries=>{
  for (const {target} of entries) queueFit(fitOwners.get(target));
});
function fitWatch(host,child){
  fitOwners.set(child,host);
  fitResize.observe(child,{box:"border-box"});
}
function fitOuter(host,axes,w,h){
  if (manualGeometry.get(host)?.size) return;
  const s=getComputedStyle(host);
  for(const [bit,prop,value,sides] of [[2,"width",w,["Left","Right"]],[4,"height",h,["Top","Bottom"]]]){
    if(!(axes&bit))continue;
    const extra=sides.reduce((sum,side)=>sum+parseFloat(s["padding"+side])+parseFloat(s["border"+side+"Width"]),0);
    const target=Math.ceil(value+extra)+"px";
    if(host.style[prop]!==target)host.style[prop]=target;
  }
}
function fitAbsolute(host,axes){
  const children=previewBoxes.get(host)?.filter(b=>b.absolute);
  if(!children?.length)return;
  for(const {el} of children)fitWatch(host,el);
  if(live)host.addEventListener("transitionend",e=>{
    if(e.target.parentElement===host && (e.propertyName==="left"||e.propertyName==="top"))queueFit(host);
  });
  function measure(){
    const pads=paddingOrigin(host);
    let width=0,height=0;
    for(const {el,props} of children){
      const css=getComputedStyle(el);
      if(css.display==="none")continue;
      if(!props[0].includes("%") && !props[2].includes("%"))
        width=Math.max(width,el.offsetLeft-pads[0]+el.offsetWidth+parseFloat(css.marginRight));
      if(!props[1].includes("%") && !props[3].includes("%"))
        height=Math.max(height,el.offsetTop-pads[1]+el.offsetHeight+parseFloat(css.marginBottom));
    }
    fitOuter(host,axes,width,height);
  }
  fitSurfaces.set(host,measure);
  measure();
}
const layoutResize = new ResizeObserver(entries => {
  for (const {target} of entries) syncBoxSizes(target);
});
function syncBoxSizes(parent) {
  const boxes = previewBoxes.get(parent);
  if (!boxes) return;
  const style = getComputedStyle(parent);
  const pads = paddingOrigin(parent);
  const sizes = [parent.clientWidth-pads[0]-parseFloat(style.paddingRight),
                 parent.clientHeight-pads[1]-parseFloat(style.paddingBottom)];
  for (const {el,props,absolute} of boxes) {
    const manual = manualGeometry.get(el);
    for (const [i,name] of ["left","top","width","height"].entries()) {
      if (i < 2 ? manual?.position : manual?.size) continue;
      const raw = props[i];
      if (!raw || raw === "auto" || raw==="max-content") continue;
      const axis = i % 2;
      const offset = i<2 && absolute ? pads[axis] : 0;
      // A bound coordinate can change between px and %. Resolve simple
      // variable lengths against the content box, just like literal values.
      let coordinate=raw;
      if (absolute && i<2 && raw.startsWith("var(")) {
        const key=raw.match(/^var\((--[\w-]+)\)$/)?.[1];
        const resolved=key && getComputedStyle(el).getPropertyValue(key).trim();
        if (resolved && /^-?(?:\d*\.)?\d+%$/.test(resolved)) coordinate=resolved;
      }
      const value = coordinate.replace(/(-?\d+(?:\.\d+)?)%/g,(_,pct)=>
        Math.trunc(Number(pct)*Math.max(0,sizes[axis])/100)+"px");
      el.style[name] = offset ? "calc("+value+" + "+offset+"px)" : value;
    }
  }
}
const layerOf = (c) => c.layer ?? (c.top === true ? "top" : "main");
LayoutEditor.init();
const treeView = new ContainerTree($("tree"), {
  read: readConfig,
  layerOf,
  layoutMode,
  choose,
  accepts: acceptsChildren,
  absolute: LayoutEditor.absolute,
  popupMode: () => popupMode,
  allUIDs: () => new Set(entries().map(x => x.n.uid)),
  move: moveTreeNode,
  sync() {
    treeView.sync(root, doc);
    LayoutEditor.refresh();
    Movies.wake();
  },
});
treeView.bindSearch($("treeSearch"), $("treeSearchPanel"), $("treeSearchList"), $("treeSearchStatus"),
  () => doc, type => kinds.get(type), switchTree);
function tree(reveal = false) {
  for (const [id, active] of [["treeTab", !popupMode], ["popupTab", popupMode]]) {
    $(id).classList.toggle("active", active);
    $(id).setAttribute("aria-selected", String(active));
  }
  $("tree").setAttribute("aria-label", popupMode ? "弹窗层" : "容器树");
  treeView.render(treeRoot(), selected, kinds, live, reveal);
}
// The tree has no drop point on the canvas. Keep the old position where
// possible, otherwise bring each overflowing axis into the visible content box.
function treePlacement(parent, size, node) {
  while (parent.n.type === "group") parent = parent.parent;
  const host = parent === treeView.root ? $("stage") : root.getElementById(parent.n.id);
  if (!host || !host.getClientRects().length) return {x:0, y:0};
  const css = getComputedStyle(host), box = host.getBoundingClientRect();
  const rect = node?.getClientRects().length ? node.getBoundingClientRect() : null;
  function axis(start, border, scroll, extent, before, after, length, initial) {
    const pad = parseFloat(before) || 0;
    const available = extent - pad - (parseFloat(after) || 0);
    const wanted = rect ? Math.round((rect[start] - box[start]) / scale - border - pad) : Number(initial) || 0;
    const limit = Math.max(0, Math.floor(available - (Number(length) || 0)));
    return Math.max(0, Math.round(scroll + Math.min(limit, Math.max(0, wanted))));
  }
  return {
    x: axis("left", host.clientLeft, host.scrollLeft, host.clientWidth, css.paddingLeft, css.paddingRight, size.width, size.x),
    y: axis("top", host.clientTop, host.scrollTop, host.clientHeight, css.paddingTop, css.paddingBottom, size.height, size.y),
  };
}
function moveTreeNode(source, { parent, index }) {
  const { n } = source;
  const target = parent.n;
  if(source.parent!==parent && parent.flow && LayoutEditor.full(target))return;
  let yaml = n.yaml;
  if (source.parent !== parent && n.type !== "group" && n.type !== "component") {
    const node = root.getElementById(n.id);
    const draft = { ...n };
    try {
      const pos = parent.flow ? {x:"", y:""} : treePlacement(parent, {
        width: node?.offsetWidth, height: node?.offsetHeight,
      }, node);
      setPlacement(draft, pos);
      if (parent.flow) {
        const slot = freeSlotFor(target, n);
        if (slot === null) return;
        LayoutEditor.cellPatch(draft, slot);
      }
    } catch (err) {
      status(err.message, true);
      return;
    }
    yaml = draft.yaml;
  }
  change(() => {
    if (parent !== source.parent) {
      LayoutEditor.pinSlots(layoutHost(source.parent.n));
      LayoutEditor.pinSlots(layoutHost(target));
    } else if (parent.flow && LayoutEditor.gridOrder(target,n,index) === false) return false;
    source.parent.n.children.splice(source.index, 1);
    (target.children ??= []).splice(index, 0, n);
    if(parent!==source.parent)n.yaml = yaml;
    if(parent.flow) LayoutEditor.syncOrder(target);
    selected = n.uid;
    treeView.expand(parent);
  });
  $("tree")
    .querySelector(".tree-item.active")
    ?.scrollIntoView({ block: "nearest" });
}
function acceptsChildren(n) {
  return isRoot(n) || n?.type === "group" || !!kinds.get(n?.type)?.children;
}
function fresh(type, used = new Set(entries().map(x => x.n.id)), next = new Map()) {
  const prefix = (kinds.get(type)?.prefix || type) + "_";
  let id = next.get(prefix) || 1;
  while (used.has(prefix + id)) id++;
  used.add(prefix + id);
  next.set(prefix, id + 1);
  return {
    id: prefix + id,
    uid:
      "u" +
      Array.from(crypto.getRandomValues(new Uint32Array(3)), (v) =>
        v.toString(16),
      ).join(""),
  };
}
function insertionParent(cur) {
  return !cur ? treeRoot() : acceptsChildren(cur.n) ? cur.n : cur.p;
}
function canInsert(p) {
  return isRoot(p) || (acceptsChildren(p) && treeView.nodes.get(p.uid)?.depth < 16);
}
function add(p) {
  const kind = p === popupRoot ? popupKind : kinds.get($("widgetType").value);
  if (!kind || !canInsert(p) || LayoutEditor.full(p)) return;
  change(() => {
    LayoutEditor.pinSlots(layoutHost(p));
    const identity = fresh(kind.type);
    const defaults = {...(isRoot(p) ? kind.root : kind.nested)};
    if (kind.style_group || kind.text_styles) {
      defaults.styles = {[kind.style_group || "text"]: defaults.style || {}, container: {}};
      delete defaults.style;
    }
    if (parentMode(p) !== "absolute") {
      delete defaults.x;
      delete defaults.y;
    } else if (!isRoot(p)) {
      Object.assign(defaults, treePlacement(treeView.nodes.get(p.uid), defaults));
    }
    const n = {
      ...identity,
      type: kind.type,
      yaml: Y.dump({
        name: kind.label + " " + identity.id.slice(kind.prefix.length + 1),
        ...defaults,
        ...structuredClone(kind.initial || {}),
        ...Object.fromEntries((kind.structures || []).map(s => [s.property, structuredClone(s.default)])),
        ...Object.fromEntries(
          (kind.fields || [])
            .filter((f) => f.initial != null)
            .map((f) => [f.property, f.initial]),
        ),
      }),
    };
    (p.children ??= []).push(n);
    if(parentMode(p)!=="absolute")LayoutEditor.syncOrder(p);
    selected = n.uid;
    treeView.expand(treeView.nodes.get(p.uid));
  });
  const added=selected;
  requestAnimationFrame(()=>{
    if(added===selected)treeView.nodes.get(added)?.select?.scrollIntoView({block:"nearest"});
  });
}
$("add").onclick = () => add(insertionParent(current()));
$("addRoot").onclick = () => add(treeRoot());
for (const action of ["up", "down", "del", "copy"])
  $(action).onclick = () => {
    const { n, p } = current(),
      a = p.children,
      i = a.indexOf(n);
    if (
      action === "del" &&
      n.children?.length &&
      !confirm("同时删除所有子容器？")
    )
      return;
    if (action === "copy") return WidgetClipboard.duplicate(n, p, i + 1);
    change(() => {
      if (action === "del") {
        LayoutEditor.pinSlots(layoutHost(p));
        a.splice(i, 1);
        selected = p.uid;
      } else {
        const j = i + (action === "up" ? -1 : 1);
        if (a[j]) {
          if(parentMode(p)==="grid" && LayoutEditor.gridOrder(p,n,j) === false) return false;
          [a[i], a[j]] = [a[j], a[i]];
          if (parentMode(p)!=="absolute") LayoutEditor.syncOrder(p);
        }
      }
    });
  };
// Replace simple scalars in place. Keep the original source only if reparsing
// confirms that nothing except the intended changes was modified.
function writeConfig(source, values, c) {
  try {
    let result = source;
    for (const [key, value] of Object.entries(values)) {
      if (value === "" || typeof value === "object") return Y.dump(c);
      const parts = key.split("."),
        name = parts.pop();
      const prefix = parts.length
        ? "^" + parts[0] + ":[^\\n]*\\n(?:[ \\t][^\\n]*\\n)*?[ \\t]+"
        : "^";
      const re = new RegExp("(" + prefix + name + ":[ \\t]*)([^\\n]+)$", "m");
      const scalar = Y.dump(value).trim();
      if (!parts.length && !re.test(result))
        result = result.trimEnd() + "\n" + name + ": " + scalar + "\n";
      else
        result = result.replace(
          re,
          (_, start, old) => start + scalar + (old.match(/\s+#.*$/)?.[0] || ""),
        );
    }
    if (JSON.stringify(Y.load(result)) === JSON.stringify(c)) return result;
  } catch {}
  return Y.dump(c);
}
$("cloneYaml").onclick = async () => {
  const text = current().n.yaml;
  try {
    if (navigator.clipboard) await navigator.clipboard.writeText(text);
    else {
      const area = el("textarea", document.body);
      area.style.cssText = "position:fixed;left:-9999px";
      area.value = text;
      area.select();
      const copied = document.execCommand("copy");
      area.remove();
      if (!copied) throw Error();
    }
    status("已复制容器参数，选择另一容器后在 YAML 中粘贴");
  } catch {
    $("yaml").click();
    $("fields").querySelector("textarea").select();
    status("浏览器限制自动复制，按 Ctrl+C 复制选中内容");
  }
};
const styleAliases = {
  font: "font-family", font_size: "font-size", src: "background-image",
  fit: "background-size", position_image: "background-position",
};
function stylePath(kind, key) {
  if (kind?.parts?.some(p=>p.native==="main") && key.startsWith("style."))
    return "styles."+kind.parts.find(p=>p.native==="main").name+".default."+key.slice(6);
  if (!kind?.text_styles && !kind?.style_group) return key;
  const [name, ...rest] = key.split(".");
  if (name === "style" && ["container", "text"].includes(rest[0])) return key;
  const prop = name === "style" ? rest.shift() : Object.hasOwn(styleAliases,name) && styleAliases[name];
  if (!prop) return key;
  return ["styles", (kind.group_styles || kind.text_styles).includes(prop) ? (kind.style_group || "text") : "container", prop, ...rest].join(".");
}
// Materialize effective styles for controls. Persist migration only on style edits.
function groupStyles(kind, c) {
  if (!kind?.text_styles && !kind?.style_group) return c;
  const content = kind.style_group || "text";
  const merge = v => Object.assign({}, ...(Array.isArray(v) ? v : [v]));
  const flat = merge(c.style);
  const {[content]:inner,container,...props} = flat;
  const groups = {[content]:{},container:{}};
  for (const [key,prop] of Object.entries(styleAliases)) {
    if (c[key] != null && props[prop] == null) props[prop] = c[key];
    delete c[key];
  }
  for (const [key,value] of Object.entries({...props,...merge(c.styles?.container)}))
    groups[(kind.group_styles || kind.text_styles).includes(key) ? content : "container"][key] = value;
  Object.assign(groups[content], merge(inner), merge(c.styles?.[content]));
  Object.assign(groups.container, merge(container));
  delete c.style;
  c.styles = {...c.styles, ...groups};
  return c;
}
function patch(n, values) {
  const c = Y.load(n.yaml) || {};
  if (typeof c !== "object" || Array.isArray(c))
    throw Error("请先修正容器 YAML");
  const kind = kinds.get(n.type);
  if (kind?.text_styles || kind?.style_group) {
    values = Object.fromEntries(Object.entries(values).map(([k,v])=>[stylePath(kind,k),v]));
    if (Object.keys(values).some(k=>k.startsWith("styles."))) groupStyles(kind,c);
  }
  for (const [key, val] of Object.entries(values)) {
    const path = key.split("."),
      k = path.pop();
    let target = c;
    for (const [i,part] of path.entries()) {
      const indexed = /^\d+$/.test(path[i+1] ?? k);
      target[part] ??= indexed ? [] : {};
      if (Array.isArray(target[part]) && !indexed)
        target[part] = Object.assign({}, ...target[part]);
      target = target[part];
    }
    if (val === "" && key !== "empty_text") delete target[k];
    else target[k] = val;
  }
  n.yaml = writeConfig(n.yaml, values, c);
}
// Basic fields and the raw editor share one YAML document. Keep advanced
// declarations intact and show which basic values they override.
function overridesFor(c) {
  const merged = (v) => Object.assign({}, ...(Array.isArray(v) ? v : [v]));
  const advanced = merged(c.styles?.container);
  const css = { ...merged(c.style), ...advanced };
  const result = {};
  for (const [key, prop] of Object.entries({
    x: "left",
    y: "top",
    width: "width",
    height: "height",
    overflow_x: "overflow-x",
    overflow_y: "overflow-y",
    layoutMode: "display",
    areas: "grid-template-areas",
    "layout.columns":"grid-template-columns",
    "layout.rows":"grid-template-rows",
    "layout_item.flex_grow":"flex-grow",
    "layout_item.margin_top":"margin-top",
    "layout_item.margin_right":"margin-right",
    "layout_item.margin_bottom":"margin-bottom",
    "layout_item.margin_left":"margin-left",
    "layout_item.grid_column":"grid-column",
    "layout_item.grid_row":"grid-row",
    "layout_item.justify_self":"justify-self",
    "layout_item.align_self":"align-self",
    "layout.align_content":"align-content",
    "layout.direction": "flex-direction",
    "layout.wrap": "flex-wrap",
    "layout.gap": "gap",
    "layout.row_gap": "row-gap",
    "layout.column_gap": "column-gap",
    "layout.align_items": "align-items",
    src: "background-image",
    font: "font-family",
    fit: "background-size",
    position_image: "background-position",
    font_size: "font-size",
    "layout.justify_content": "justify-content",
  }))
    if (css[prop] != null) result[key] = css[prop];
  if(css.margin!=null) for(const side of ["top","right","bottom","left"])
    result["layout_item.margin_"+side] ??= css.margin;
  if (css.overflow != null) {
    for (const axis of ["x", "y"])
      result["overflow_" + axis] = advanced.overflow != null
        ? advanced["overflow-" + axis] ?? advanced.overflow
        : css["overflow-" + axis] ?? css.overflow;
  }
  for (const [prop, v] of Object.entries(advanced)) result["style." + prop] = v;
  return result;
}
$("props").onclick = () => {
  raw = false;
  inspect();
};
$("yaml").onclick = () => {
  raw = true;
  inspect();
};
// Rebuilding an empty scroll container clamps its offset immediately. Keep
// separate positions for the two tabs of the currently selected element.
let inspectorUID, inspectorRaw = false, propertiesTop = 0, yamlTop = 0;
let inspectorResources;
function inspectorAssets(source){
  if(inspectorResources?.source===source)return inspectorResources;
  const imageIDs=[],fontIDs=[],modelIDs=[];
  let registry={};
  try { registry=Y.load(source)?.resources || {} }catch{}
  for (const [id,asset] of Object.entries(registry)) {
    if(asset?.path)(/\.(ttf|otf|ttc|otc|woff2?)$/i.test(asset.path)?fontIDs:/\.hmi3d$/i.test(asset.path)?modelIDs:imageIDs).push(id);
  }
  return inspectorResources={source,imageIDs,fontIDs,modelIDs};
}
// Keep the implicit choice out of YAML. A user-set checkbox takes precedence.
function inspectOptimistic(n, c, field) {
  const enabled = field("optimistic", "乐观更新", Object.hasOwn(c, "sync_timeout"), "checkbox");
  const timeout = field("sync_timeout", "同步超时 ms", "", "number");
  timeout.min = 1;
  timeout.max = 600000;
  timeout.placeholder = "默认 3000";
  enabled.title = timeout.title = "填写超时会自动启用乐观更新，显式设置的 optimistic 优先。";
  timeout.addEventListener("change", () => {
    const current = readConfig(n);
    enabled.checked = current.optimistic ?? Object.hasOwn(current, "sync_timeout");
  });
}
function inspect() {
  const f = $("fields");
  const same = selected != null && selected === inspectorUID;
  const active = document.activeElement;
  const focusName = same && !raw && !inspectorRaw && f.contains(active) && active.name;
  if (!same) {
    propertiesTop = yamlTop = 0;
    f.scrollTop = 0;
  } else if (inspectorRaw) {
    yamlTop = f.querySelector("textarea")?.scrollTop || 0;
  } else {
    propertiesTop = f.scrollTop;
  }
  inspectorUID = selected;
  inspectorRaw = raw;
  renderInspector(f);
  if(same)f.scrollTop = raw ? 0 : propertiesTop;
  if (raw) {
    const textarea = f.querySelector("textarea");
    if (textarea && yamlTop) textarea.scrollTop = yamlTop;
  } else if (focusName) {
    const next = f.querySelector('[name="' + CSS.escape(focusName) + '"]');
    next?.focus({preventScroll:true});
  }
}
function renderInspector(f) {
  f.cameraInspector?.close();
  f.cameraInspector=null;
  f.refreshResources = null;
  // Code fields measure scroll positions during initialization. Assemble the
  // controls off-tree so these reads cannot force repeated document layouts.
  const fragment=document.createDocumentFragment();
  buildInspector(fragment,f);
  f.replaceChildren(fragment);
}
function buildInspector(fragment,f) {
  $("props").classList.toggle("active", !raw);
  $("yaml").classList.toggle("active", raw);
  const cur = current();
  if (!cur) {
    el("p", fragment, popupMode ? "选择弹窗或点击「＋ 弹窗」创建。" : "在容器树或画布中选择一个容器。");
    return;
  }
  const { n, p } = cur,
    c = cfg(n);
  if (raw) {
    const t = el("textarea", fragment);
    t.value = n.yaml;
    CodeEditor.attach(t, { owner: n, nested: true });
    t.onfoldchange = () => t.rememberFolds(n);
    t.spellcheck = false;
    t.oninput = () => {
      const yaml=CodeEditor.textOf(t);
      if(n.yaml===yaml)return;
      back.push({uid:n.uid,yaml:n.yaml,selected,popupMode});
      if(back.length>80)back.shift();
      forward.length=0;
      n.yaml=yaml;
      update(false,false,true);
    };
    return;
  }
  const kind = kinds.get(n.type), adapter = widgetAdapters.get(kind?.preview);
  groupStyles(kind,c);
  const overrides = overridesFor(kind?.parts?.some(p=>p.native==="main")
    ? {...c,styles:{container:c.styles?.[kind.parts.find(p=>p.native==="main").name]?.default}}
    : kind?.text_styles || kind?.style_group ? {...c, styles:undefined, style:c.styles.container} : c);
  let box;
  function section(title) {
    box = el("fieldset", fragment);
    el("legend", box, title);
  }
  function backgroundField() {
    const read = path => path.split(".").reduce((o,k)=>(Array.isArray(o) ? Object.assign({},...o) : o)?.[k],c);
    const grouped = stylePath(kind,"style.background") === "style.background" &&
      (read("styles.container.background") != null || read("styles.container.background-color") != null);
    const prefix = grouped ? "styles.container." : "style.";
    const prop = read(stylePath(kind,prefix+"background")) != null ? "background" : "background-color";
    const input = field(prefix+prop, "背景色 / 双色渐变", "", "text", true);
    input.placeholder = "linear-gradient(136deg, #155CC3, #549AF1)";
    input.title = "支持纯色、双色渐变、var(--变量) 和返回完整背景的 JS 模板";
    input.dataset.background = "true";
    const propPath=read("styles.container.transition")!=null?"styles.container.transition":prefix+"transition";
    motionField(propPath);
    const loop=field(read("styles.container.animation")!=null?"styles.container.animation":prefix+"animation","背景循环 · animation","","text",true);
    loop.placeholder="breathe 2s ease-in-out infinite";
    loop.title="breathe 半透明呼吸、pulse 完全淡出、blink 闪烁。周期 100ms～60s。支持 var() 和 JS 模板，使用 none 取消。";
  }
  function motionField(path) {
    const motion=field(path,"本体样式过渡 · transition","","text",true);
    motion.placeholder="width 250ms ease-in-out, height 200ms";
    motion.title="控件本体宽高用 width / height"+(adapter?.fixedViewport?"":"，支持 auto 内容尺寸")+"。位移用 transform（translate、translateX、translateY），绝对坐标用 left / top。支持颜色、双色渐变、透明度、静态图片与动图切换（background-image）和静态 SVG 着色（image-color）。可选延迟，如 color 200ms ease-out 50ms。";
  }
  function field(key, title, def = "", type = "text", wide = false) {
    key = stylePath(kind,key);
    const current=key.split(".").reduce((o,k)=>o?.[k],c);
    const messageField=["empty_text","placeholder","bubble.text"].includes(key) &&
      !widgetAdapters.get(kind?.preview)?.noCarousel;
    if(current?.carousel && messageField){
      type="yaml";wide=true;
    }
    const entitySource=key==="entity" || (key.endsWith(".entity") && !key.includes("_action."));
    if(typeof current==="string" && (entitySource || /^(?:styles?\.|width$|height$|x$|y$)/.test(key))){
      if(type==="text" && current.trimStart().startsWith("[[[")){
        type="multiline";
        wide=true;
      }else if(Array.isArray(type) && /^(?:\[\[\[|var\()/.test(current.trim()) && !type.includes(current)){
        type=[...type,current];
      }
    }
    const label = el("label", box, title);
    if (wide) label.className = "wide";
    const list = Array.isArray(type),
      e = el(
        list
          ? "select"
          : ["yaml", "multiline"].includes(type)
            ? "textarea"
            : "input",
        label,
      );
    if (list) for (const s of type) el("option", e, s).value = s;
    else if (e.tagName === "INPUT") e.type = type;
    let v =
      key === "id"
        ? n.id
        : (key
            .split(".")
            .reduce(
              (o, k) => (Array.isArray(o) && !/^\d+$/.test(k) ? Object.assign({}, ...o) : o)?.[k],
              c,
            ) ?? def);
    if (key === "layoutMode" && v === "flow") v = "flex";
    if (Array.isArray(v) && (key === "layout.slots.column_width" || key === "layout.slots.row_height")) v = v.join(" ");
    const gridAxis = key === "layout_item.grid_column" || key === "layout_item.grid_row";
    if (gridAxis && type === "number" && v !== "") v = parseInt(v, 10);
    if (type === "checkbox") e.checked = v === true;
    else e.value = type === "yaml" ? Y.dump(v).trim() : v;
    e.name = key;
    if(entitySource) {
      e.title="可填写实体 ID、var(--变量名, none) 或 [[[ JS 模板 ]]]。none 表示未绑定，模板内 entity 为 undefined。";
      if(e.tagName==="TEXTAREA")e.rows=4;
    }
    if (type === "yaml") CodeEditor.attachValue(e);
    if (Object.hasOwn(overrides, key)) {
      const note = el("small", label, "YAML 优先 · " + overrides[key]);
      note.title = "修改或移除 YAML 中对应样式可恢复基础值";
    }
    e.onchange = () => {
      try {
        let val =
          type === "checkbox"
            ? e.checked
            : type === "multiline"
              ? e.value
              : e.value.trim();
        if (type === "yaml") val = CodeEditor.readValue(CodeEditor.textOf(e).trim());
        e.setCustomValidity("");
        if (type === "number" && val !== "") val = Number(val);
        if (adapter?.fixedViewport && (key==="width" || key==="height") && /^(auto|max-content)$/i.test(val)) {
          e.value = cfg(n)[key] ?? v;
          status(kind.label+"需要明确宽高，不支持适应内容尺寸",true);
          return;
        }
        const slotField=key.startsWith("layout.slots.");
        if ((key.startsWith("layout_item.") || slotField) && type==="number" && !e.checkValidity()) {
          e.reportValidity();
          if (gridAxis && fixed) e.value = v;
          return;
        }
        const gridArea=key===stylePath(kind,"style.grid-area");
        if (fixed && gridAxis) return editSlot(slotParent, n, key.endsWith("column") ? "col" : "row", val);
        const switchGrid=parentLayout==="grid" && val!=="" && (gridArea || gridAxis);
        change(() => {
          if (key === "id") n.id = val;
          else if (key==="x" || key==="y") {
            setItemPlacement(p,n,{[key]:val});
            const mode=f.querySelector("[name=placement]");
            if(mode)mode.value=LayoutEditor.absolute(n)?"absolute":"auto";
          }
          else if(switchGrid){
            const old=LayoutEditor.style(n);
            if(gridArea)LayoutEditor.cellPatch(n,{area:val});
            else {
              const other=key.endsWith("column")?"row":"column";
              const keep=old["grid-"+other] ?? c.layout_item?.["grid_"+other];
              LayoutEditor.cellPatch(n);
              patch(n,{[key]:val,...(keep!=null?{["layout_item.grid_"+other]:keep}:{})});
            }
          }
          else if(key==="layout_item.order"){
            patch(n,{[key]:val});
            LayoutEditor.syncOrder(p,true);
          }
          else if (e.dataset.background && key.endsWith(".background-color") &&
                   /^(?:linear-gradient\(|var\(|\[\[\[)/i.test(val.trim())) {
            const shorthand = key.replace(/background-color$/, "background");
            patch(n,{[key]:"",[shorthand]:val});
          }
          else if (key === "layer") patch(n, Object.hasOwn(c, "top") ? { top: "", layer: val } : { layer: val });
          else if(!adapter?.changeField?.(n,key,val,c))patch(n, { [key]: val });
        }, messageField&&type==="yaml" || !!e.dataset.background || key.endsWith("_action.service") || slotField || switchGrid || (fixed && (key==="x" || key==="y")) || ["mode", "orientation", "layoutMode", "styles.items.layout", "src", "animation.enabled", "layer", "action_role", "one_line", "styles.text.default.align-self"].includes(key));
        if (/^((tap|hold|slide)_action|on_(change|open|close))\./.test(key)) {
          const root = key.split(".")[0];
          f.querySelector('[name="' + root + '"]').value = Y.dump(
            cfg(n)[root],
          ).trim();
          f.querySelector('[name="' + root + '"]').refreshCode();
        }
      } catch (err) {
        if (gridAxis && fixed) e.value = v;
        else {
          e.setCustomValidity(err.message);
          e.reportValidity();
        }
        status(err.message, true);
      }
    };
    if(messageField){
      const toggle=el("button",box,current?.carousel?"使用首条作为普通文本":"改为消息轮播");
      toggle.type="button";
      toggle.onclick=()=>{
        const value=TextCarousel.initial();
        const row=current?.carousel?.messages?.[0];
        if(typeof current==="string"&&current)value.carousel.messages[0].text=current;
        const first=typeof row==="string"?row:row?.text;
        change(()=>patch(n,{[key]:current?.carousel?(typeof first==="string"?first:""):value}));
      };
      if(current?.carousel)TextCarousel.inspect(n,key,current.carousel,box);
    }
    return e;
  }
  section("基本信息");
  field("name", "名称");
  field("id", "ID");
  const label = el("label", box, "父容器");
  label.className = "wide";
  const parent = el("select", label);
  if (!popupMode || kind.global_popup)
    el("option", parent, popupMode ? "弹窗层" : "根层").value = "";
  const source = treeView.nodes.get(n.uid);
  for (const other of treeView.nodes.values()) {
    if (treeView.acceptsParent(source, other))
      el("option", parent, other.label + " · " + other.n.id).value =
        other.n.uid;
  }
  parent.value = p.uid || "";
  parent.disabled = !!kind.global_popup || layerOf(c) !== "main" || !!c.action_role;
  parent.onchange = () => {
    const target = treeView.nodes.get(parent.value) || treeView.root;
    if (treeView.acceptsParent(source, target))
      moveTreeNode(source, {parent:target, index:target.n.children?.length || 0});
  };
  field("class", "CSS 类");
  field("z", "层级", 0, "number");
  let ancestor = treeView.nodes.get(n.uid);
  while (ancestor?.parent?.n && !isRoot(ancestor.parent.n)) ancestor = ancestor.parent;
  const layer = field("layer", isRoot(p) ? "图层" : "图层 · 随根元素",
    layerOf(c), ["bottom", "main", "top"], true);
  ["底层 · bottom", "主层 · main", "顶层 · top"].forEach(
    (title, i) => (layer.options[i].textContent = title),
  );
  if (p !== doc) {
    layer.disabled = true;
    layer.value = ancestor?.layer ?? "main";
  }
  if (kind.global_popup) {
    section("遮罩 · 全屏时自动停用");
    field("mask.color", "颜色", "#000000", "color");
    const opacity = field("mask.opacity", "不透明度", 0.45, "number");
    Object.assign(opacity, {min:0, max:1, step:0.01});
    field("mask.blur", "背景模糊 (px)", 0);
    field("close_on_mask", "点击遮罩关闭", false, "checkbox");
    const full = el("button", box, "铺满屏幕");
    full.type = "button";
    full.onclick = () => change(() => patch(n, {x:0, y:0, width:"100%", height:"100%", fitWidth:false, fitHeight:false}));
    const center = el("button", box, "恢复默认尺寸和位置");
    center.type = "button";
    center.onclick = () => change(() => {
      const {x,y,width,height} = kind.root;
      patch(n, {x,y,width,height,fitWidth:false,fitHeight:false});
    });
  }
  section("位置和尺寸");
  if (kind.global_popup) {
    const note = el("small", box, "百分比按弹窗中心定位，像素按左上角定位。X 和 Y 都填 50% 可在屏幕居中。");
    note.className = "wide";
  }
  const parentLayout = parentMode(p), automatic = parentLayout !== "absolute";
  const slotParent = parentLayout === "grid" ? layoutHost(p) : null;
  const parentConfig = slotParent && cfg(slotParent);
  const fixed = slotParent && layoutMode(parentConfig, slotParent) === "flex" && fixedSlots(parentConfig);
  for (const [key, label, d] of [
    ["x", "X", automatic ? "" : 0],
    ["y", "Y", automatic ? "" : 0],
    ["width", "宽度", 240],
    ["height", "高度", 140],
  ])
    field(key, label, kind.global_popup ? kind.root[key] : d).placeholder = automatic && ["x","y"].includes(key) ? "留空自动" : "";
  if (automatic) {
    section("布局定位 · "+(fixed ? "Flex 固定槽位" : parentLayout==="flex"?"Flex":"Grid"));
    const selector=el("select",el("label",box,"定位方式"));
    selector.name="placement";
    el("option",selector,"自动排布").value="auto";
    el("option",selector,"绝对定位").value="absolute";
    selector.value=LayoutEditor.absolute(n)?"absolute":"auto";
    const resetPlacement=()=>{
      if (LayoutEditor.absolute(n) && LayoutEditor.full(p)) {
        selector.value = "absolute";
        return;
      }
      change(()=>setItemPlacement(p,n, {x:"",y:""}));
    };
    selector.onchange=()=>{
      if (selector.value==="auto") return resetPlacement();
      const d=root.getElementById(n.id);
      const [left,top]=d?paddingOrigin(d.parentElement):[0,0];
      change(()=>setItemPlacement(p,n, {
        x:Math.round((d?.offsetLeft??0)-left), y:Math.round((d?.offsetTop??0)-top),
      }));
    };
    const reset = el("button", box, "恢复自动排布");
    reset.type = "button";
    reset.onclick = resetPlacement;
    if (!fixed) {
      const order=field("layout_item.order","排布顺序",0,"number");
      Object.assign(order,{min:-100000,max:100000});
    }
    if(parentLayout==="flex"){
      const weight=field("layout_item.flex_grow","剩余空间权重",0,"number");
      Object.assign(weight,{min:0,max:255});
    }
    for(const [key,name] of [["top","上"],["right","右"],["bottom","下"],["left","左"]]){
      field("layout_item.margin_"+key,name+"外距 (px)").placeholder="0";
    }
    if (fixed) {
      const cell = fixedCell(n), disabled = LayoutEditor.absolute(n);
      for (const [axis, key, title] of [["row","row","行"],["column","col","列"]]) {
        const max = Number(fixed[axis+"s"]) || 64;
        const input = field("layout_item.grid_"+axis,"槽位"+title+" · 从 1 开始","","number");
        Object.assign(input, {min:1, max, step:1, placeholder:"自动", disabled});
        const span = el("input", el("label", box, "跨"+title));
        Object.assign(span, {name:"span_"+axis, type:"number", min:1, max, step:1,
          required:true, disabled, value:cell[key+"s"]});
        span.onchange = () => {
          if (!span.reportValidity()) {
            span.value = cell[key+"s"];
            return;
          }
          try {
            editSlot(slotParent, n, key, span.valueAsNumber, true);
          } catch (err) {
            span.value = cell[key+"s"];
            status(err.message, true);
          }
        };
      }
      const clear=el("button",box,"清除指定格");
      clear.type="button";
      clear.onclick=()=>change(()=>{
        LayoutEditor.pinSlots(slotParent);
        LayoutEditor.cellPatch(n);
      });
    } else if (parentLayout === "grid") {
      const area=field("style.grid-area", "网格区域名", "", "text", true);
      area.placeholder="如 icon，留空按行列排布";
      const names=el("datalist",box);
      names.id="gridNames";
      area.setAttribute("list",names.id);
      const rawNames=root.getElementById(n.id)?.parentElement?.gridNames || overridesFor(cfg(p)).areas || "";
      for(const name of new Set(rawNames.split(/["'\s]+/).filter(v=>v && !/^\.+$/.test(v))))el("option",names).value=name;
      const clear=el("button",box,"清除指定格");
      clear.type="button";
      clear.onclick=()=>change(()=>LayoutEditor.cellPatch(n));
      field("layout_item.grid_column","列 · 从 1 开始").placeholder = "自动或 1 / span 2";
      field("layout_item.grid_row","行 · 从 1 开始").placeholder = "自动或 1 / 3";
      const itemStyle=LayoutEditor.style(n);
      for(const [axis,title] of [["column","跨列"],["row","跨行"]]){
        const key="layout_item.grid_"+axis;
        const rawValue=itemStyle["grid-"+axis]??c.layout_item?.["grid_"+axis];
        const parts=String(rawValue??"").split("/").map(s=>s.trim());
        const start=Number(parts[0]);
        const span=el("input",el("label",box,title));
        const cssLine=axis==="column"?"gridColumn":"gridRow";
        const pos=root.getElementById(n.id)?.style;
        const extent=Number(pos?.[cssLine+"End"]?.replace("span ",""))||1;
        const count=parts[1]?.startsWith("span ")?Number(parts[1].slice(5)):Number(parts[1])-start;
        Object.assign(span,{name:"span_"+axis,type:"number",min:1,max:64,
          value:count>0?count:extent,disabled:!!(itemStyle["grid-area"] || c.layout_item?.grid_area)});
        span.onchange=()=>{
          if(!span.reportValidity())return;
          const value=start||Number(pos?.[cssLine+"Start"])||1;
          const line=f.querySelector('[name="'+key+'"]');
          line.value=value+(span.valueAsNumber>1?" / span "+span.valueAsNumber:"");
          line.onchange();
        };
      }
    }
    if (parentLayout === "grid") {
      const align = ["start","center","end","stretch"];
      if (fixed) align.unshift("");
      for (const [axis,label] of [["justify","水平"],["align","垂直"]]) {
        const picker=field("layout_item."+axis+"_self","单元格"+label+"对齐",align[0],align);
        if (fixed) picker.options[0].textContent="跟随父容器";
      }
    }
    const tip = el("small",box,(fixed ? "跨行、跨列从指定格起算。拖动保留跨度，空间足够时可交换。清除指定格会重置跨度。" : parentLayout==="grid"
      ?"拖到空格定位，拖到已占格交换。行列支持 1 / span 2。"
      :"拖到插入线排序。权重大于 0 时按比例分配主轴剩余空间。")+"填写坐标或按 Alt 拖动可改为绝对定位。");
    tip.style.gridColumn="1 / -1";
  }
  if(!adapter?.fixedViewport){
    field("fitWidth", "适应内容宽度", false, "checkbox");
    field("fitHeight", "适应内容高度", false, "checkbox");
  }
  // Deliver late metadata to the current property panel without remounting
  // its editors or losing focus. Only reuse it for the same resource YAML.
  const assets=inspectorAssets(doc.resources||"");
  const {imageIDs,fontIDs,modelIDs}=assets;
  function onResources(refresh){
    f.refreshResources=refresh;
    refresh(assets.manifest||{});
  }
  if(adapter?.partEditor)motionField("style.transition");
  if(adapter) adapter.inspect({n,c,kind,field,section,onResources,modelIDs:modelIDs.slice(),imageIDs:imageIDs.slice(),container:()=>box});
  if (!adapter && kind?.fields?.length) {
    section(kind.label);
    for (const f of kind.fields) {
      if (f.property === "text") {
        const selector = el("select", el("label", box, "数据源"));
        selector.name = "text_source";
        const initial = {
          static: f.initial || "",
          entity: { entity: c.entity || "panel.theme_current" },
          template: '[[[\n  return entity ? entity.state : "文本";\n]]]',
          css: "var(--text, 文本)",
          carousel: TextCarousel.initial(),
        };
        for (const [key, title] of Object.entries({
          static: "静态文本",
          entity: "实体",
          template: "JS 模板",
          css: "CSS 变量",
          carousel: "消息轮播",
        }))
          el("option", selector, title).value = key;
        const raw = String(c.text ?? "").trim();
        const mode =
          c.text?.carousel ? "carousel" : c.text && typeof c.text === "object"
            ? "entity"
            : raw.startsWith("[[[")
              ? "template"
              : raw.startsWith("var(")
                ? "css"
                : "static";
        selector.value = mode;
        selector.onchange = () =>
          change(() => patch(n, { text: initial[selector.value] }));
        if (mode === "carousel") {
          field("entity","模板实体 · ID / 变量 / JS");
          TextCarousel.inspect(n,"text",c.text.carousel,box);
        } else if (mode === "entity") {
          field("text.entity", "实体 · ID / 变量 / JS");
          field("text.path", "读取路径", "entity.state", "text", true);
        } else {
          if (mode === "template") field("entity", "模板实体 · ID / 变量 / JS");
          field("text", f.label, "", "multiline", true);
        }
      } else if (f.choices) {
        const picker = field(f.property, f.label, f.initial, f.choices, true);
        if (f.property === "long_mode") {
          const labels = {
            wrap: "自动换行",
            dots: "省略号",
            scroll: "往返滚动",
            scroll_circular: "循环滚动",
            clip: "裁剪",
          };
          for (const option of picker.options)
            option.textContent = labels[option.value] || option.value;
          el(
            "small",
            picker.parentElement,
            "换行时可启用适应内容高度。滚动或省略时请限制宽度和高度。",
          );
        }
      } else field(f.property, f.label, "", "yaml", true);
    }
  }
  if (acceptsChildren(n)) {
    section("子元素布局");
    if (kinds.get(n.type)?.children) {
      const modes = ["hidden", "clip", "auto", "scroll", "visible"];
      for (const axis of ["x", "y"]) {
        const input = field("overflow_" + axis, axis === "x" ? "水平溢出" : "垂直溢出", "hidden", modes);
        const labels = ["裁剪", "严格裁剪", "自动滚动", "允许滚动", "越界可见"];
        for (const option of input.options)
          option.textContent = labels[option.index] + " · " + option.value;
      }
      el("small", box, "默认裁剪。visible 与 hidden、auto 或 scroll 搭配时按 auto 处理，不能与 clip 搭配。");
    }
    field(
      "layoutMode",
      "布局模式",
      layoutMode(c, n),
      ["absolute", "flex", "grid"],
      true,
    );
    const mode = layoutMode(c, n);
    if (mode === "grid") {
      field("layout.columns", "列数或轨道").placeholder = "如 3 或 64px 1fr 2fr";
      field("layout.rows", "行数或轨道").placeholder = "留空推算或 auto 1fr";
      field("style.grid-template-areas", "命名区域 · 每行加引号", "", "multiline", true).placeholder = '"icon title"\n"icon value"';
    }
    const fixed = mode === "flex" && fixedSlots(c);
    if (mode !== "absolute") {
      field("layout.gap", "间距", 0);
      field("layout.row_gap", "行间距");
      field("layout.column_gap", "列间距");
      const distribution = ["start","center","end","space-between","space-around","space-evenly"];
      field("layout.justify_content", fixed ? "槽内主轴" : mode==="grid"?"列轨道分布":"主轴", "start",
        fixed ? ["start","center","end"] : distribution);
      if (!fixed) field("layout.align_content", mode==="grid"?"行轨道分布":"多行分布", "start", distribution);
    }
    if (mode === "flex") {
      const slots = c.layout?.slots;
      const rows = Number(slots?.rows) || 0, columns = Number(slots?.columns) || 0;
      for (const [key, label] of [["rows", "预设行数"], ["columns", "预设列数"]]) {
        Object.assign(field("layout.slots."+key, label, "", "number"), {
          min: 0, max: 64, step: 1, placeholder: "留空自动",
        });
      }
      field("layout.slots.compact", "紧凑补位", true, "checkbox", true).disabled = !rows && !columns;
      if (fixed) {
        field("layout.slots.column_width", "列宽").placeholder = "例如 84 1fr 99";
        field("layout.slots.row_height", "行高").placeholder = "例如 auto 1fr 40";
      }
      const note = rows && columns ? "共 "+rows*columns+" 个槽位。" :
        rows ? "每列 "+rows+" 个，向右扩列。" :
        columns ? "每行 "+columns+" 个，向下扩行。" : "可预设 1～64 行或列，留空或 0 为自动。";
      el("small", box, note + (fixed ? "保留空位。可混用像素、auto（按内容）和 1fr～99fr（按比例分配余量），用空格分隔。单值重复，自动扩展方向只填一项。留空时按子控件的最大外宽或外高确定下限，其余列或行均分剩余空间。" :
        rows || columns ? "按顺序紧凑补位，关闭后可保留空槽。" : "两项均留空时使用普通 Flex。")).className = "wide";
      const axis = rows && !columns ? "column" : columns && !rows ? "row" : "";
      const direction = field("layout.direction", "方向", "row",
        axis ? [axis, axis+"-reverse"] : ["row", "column", "row-reverse", "column-reverse"]);
      if (axis) direction.value = axis + (String(c.layout?.direction).endsWith("-reverse") ? "-reverse" : "");
      if (!rows && !columns) field("layout.wrap", "换行", "wrap", ["wrap", "nowrap"]);
      field("layout.align_items", fixed ? "槽内交叉轴" : "交叉轴", "start", [
        "start",
        "center",
        "end",
      ]);
    }
  }
  if (kind?.scrollbar) {
    section("滚动条");
    if (c.show_scrollbar != null && typeof c.show_scrollbar !== "boolean")
      field("show_scrollbar", "显示条件 · YAML", true, "yaml", true);
    else field("show_scrollbar", "显示滚动条", true, "checkbox");
    field("styles.scrollbar", "滚动条样式 · YAML", {}, "yaml", true);
    el("small", box, "关闭仍可滚动。默认宽 4px、圆角 2px、颜色 #94a3b8、不透明度 60%。padding 设置距边缘的距离。").className = "wide";
  }
  if (!kind?.text_styles && !adapter?.partEditor) {
    section("样式");
    backgroundField();
  }
  const primaryImage = kind?.widget === "image";
  if (primaryImage) {
    section("图像资源");
    const key = c.styles?.container?.["image-color"] != null ? "styles.container.image-color" : "style.image-color";
    field(key, "静态 SVG 着色 · image-color", "", "text", true).placeholder = "原色 none / #247ADE / var(--accent)";
    el("small",box,"只替换静态 SVG 的非透明像素。支持带透明度的颜色和 JS 模板。").className = "wide";
    const loop = c.styles?.container?.["image-animation"] != null ? "styles.container.image-animation" : "style.image-animation";
    field(loop,"图像循环 · image-animation","","text",true).placeholder="pulse 2s ease-in-out infinite";
    el("small",box,"仅改变图像透明度，保留背景和边框。支持 breathe、pulse、blink、none、var() 和 JS 模板。").className="wide";
  }
  const resources = adapter?.ownImage ? [] : [["src", primaryImage ? "图像 ID" : "背景图片"]];
  if (!adapter?.noFont) resources.push(["font", "字体"]);
  if (kind?.text_styles) {
    section("文本样式");
    field("styles.text.white-space","换行方式","",["","normal","nowrap"]);
    field("styles.text.text-overflow","文本溢出","",["","clip","ellipsis","scroll","scroll-circular"]);
    field("styles.text.overflow-wrap","长单词断行","",["","normal","anywhere"]);
    const alignment = c.styles.text["text-align"];
    const align = field("style.text-align", "水平对齐", "", [
      "", "auto", "left", "center", "right",
      ...(alignment?.startsWith?.("var(") ? [alignment] : []),
    ]);
    ["继承", "自动", "左对齐", "居中", "右对齐"].forEach(
      (name, i) => (align.options[i].textContent = name),
    );
    field("style.color", "文字颜色");
    resources.reverse();
  }
  for (const [key, title] of resources) {
    if (kind?.text_styles && key === "src") {
      section("容器样式");
      backgroundField();
    }
    const ids = key === "font" ? fontIDs : imageIDs;
    const ref = stylePath(kind,key).split(".").reduce((v,k)=>v?.[k],c);
    const dynamic =
      typeof ref === "object" && ref !== null
        ? "entity"
        : String(ref ?? "")
              .trim()
              .startsWith("[[[")
          ? "template"
          : String(ref ?? "")
                .trim()
                .startsWith("var(")
            ? "css"
            : "id";
    if (kind?.text_styles || (primaryImage && key === "src") || dynamic !== "id") {
      const choice = el("select", el("label", box, title + " 来源"));
      choice.name = key + "_source";
      for (const [mode, label] of Object.entries({
        id: "资源列表",
        entity: "实体",
        template: "JS 模板",
        css: "CSS 变量",
      }))
        el("option", choice, label).value = mode;
      choice.value = dynamic;
      choice.onchange = () => {
        const base = ids[0] || (key === "src" ? "none" : "");
        const options = {
          id: ids[0] || "",
          entity: { entity: c.entity || "panel.theme_current" },
          template: "[[[ return " + JSON.stringify(base) + "; ]]]",
          css: "var(--" + key + ", " + base + ")",
        };
        change(() => patch(n, { [key]: options[choice.value] }));
      };
    }
    if (dynamic === "entity") {
      field(key + ".entity", "实体 ID");
      field(key + ".path", "读取路径", "entity.state");
    } else if (dynamic === "id") {
      field(key, title, "", ["", ...new Set([...ids, ...(ref ? [ref] : [])])]);
    } else field(key, title, "", "multiline", true);
    if (kind?.text_styles && key === "font") {
      field("font_size", "字号");
      field("style.font-weight", "字重").placeholder = "normal / bold / 1–1000";
      field("style.letter-spacing", "字间距").placeholder = "0px";
      field("style.text-decoration", "文字装饰").placeholder = "underline";
    }
  }
  if (!adapter?.ownImage) {
  field("fit", primaryImage ? "图像缩放" : "背景缩放", "", [
    "",
    "contain",
    "cover",
    "fill",
    "none",
    "scale-down",
  ]);
  field("position_image", primaryImage ? "图像位置" : "背景位置").placeholder =
    "center";
  if (!kind?.text_styles && !adapter?.noFont) field("font_size", "字号");
  const addResource = el("button", box, "＋ 新增资源并引用");
  addResource.onclick = () => openAssets(n);
  }
  if (
    primaryImage ||
    (c.src && !adapter?.noMovie) ||
    c.animation ||
    c.style?.container?.["background-image"] ||
    c.style?.["background-image"] ||
    c.styles?.container?.["background-image"]
  ) {
    section("动图播放");
    const a = c.animation || {};
    if (a.playing !== undefined) {
      field(
        "animation.playing",
        "播放状态 · 布尔、实体或模板",
        true,
        "yaml",
        true,
      );
    } else {
      field("animation.autoplay", "自动启动", true, "checkbox");
    }
    if (primaryImage) {
      const dynamic = typeof a.enabled !== "boolean" && a.enabled !== undefined;
      const gate = el("select", el("label", box, "使能来源"));
      gate.name = "enabled_source";
      el("option", gate, "开关").value = "switch";
      el("option", gate, "动态表达式").value = "binding";
      gate.value = dynamic ? "binding" : "switch";
      gate.onchange = () =>
        change(() =>
          patch(n, {
            "animation.enabled":
              gate.value === "binding"
                ? "var(--animation-enabled, true)"
                : true,
          }),
        );
    }
    if (a.enabled === undefined || typeof a.enabled === "boolean") {
      field("animation.enabled", "播放使能", true, "checkbox");
    } else
      field(
        "animation.enabled",
        "播放使能 · 实体、变量或模板",
        true,
        "yaml",
        true,
      );
    el(
      "small",
      box,
      "关闭自动启动后可通过动作播放。关闭使能将暂停计时，保留当前帧。静态图忽略播放设置。",
    ).className = "wide";
    field("animation.loop", "循环 · auto / 布尔 / 次数", "auto", "yaml");
    field("animation.speed", "播放倍率 · 0～16", 1, "yaml");
    field("animation.start_frame", "起始帧", 0, "number");
    field("animation.hidden_behavior", "隐藏策略", "pause", [
      "pause",
      "restart",
      "continue",
    ]);
    section("容器外观");
  }
  if(!adapter?.partEditor){
  field(
    "style.border-radius",
    "圆角（左上起顺时针）",
    "",
    "text",
    true,
  ).placeholder = "24px 0 16px 4px";
  field("style.box-shadow", "外阴影").placeholder = "10px 10px 5px #888888";
  field("style.outline", "轮廓").placeholder = "1px solid #888888";
  field("style.outline-offset", "轮廓偏移").placeholder = "2px";
  field("style.padding", "内边距");
  field("style.opacity", "透明度");
  }
  if(adapter?.partEditor || kind?.text_styles)
    el("small",box,"背景循环可在各状态写 animation，例如 breathe 2s ease-in-out infinite。普通样式或部件 default 下写 transition，如 color 200ms ease-out。本体尺寸用 width 250ms 或 height 200ms（含 auto）。控件位移用 transform 300ms，绝对坐标用 left 或 top。图片和动图切换用 background-image，静态 SVG 着色用 image-color。").className="wide";
  section("交互动作");
  const swipePolicy=field("touch.gesture","全局手势","auto",["auto","allow","block"]);
  ["继承上级","允许手势","阻止手势"].forEach((v,i)=>swipePolicy.options[i].textContent=v);
  field("entity", "绑定实体 · ID / 变量 / JS").placeholder = "light.living_room 或 var(--light, none)";
  if (!adapter?.digitPad && !adapter?.deviceActions) {
    const threshold = field("hold_trigger_time", "长按阈值 ms", 500, "number");
    threshold.min = 1;
    threshold.max = 2147483647;
  }
  const modes = field("action_mode", "触发模式", "", [
    "",
    "queued",
    "single",
    "latest",
    "restart",
  ]);
  [
    "默认 · 点击排队，长按单次",
    "排队",
    "单次",
    "仅保留最新",
    "重新开始",
  ].forEach((v, i) => (modes.options[i].textContent = v));
  if (!popupMode) {
    const role = field("action_role", "导航用途", "", c.action_role === "popup" ? ["", "page", "popup"] : ["", "page"]);
    ["普通元素", "页面 · 根层", "旧版置顶弹窗"].slice(0,role.options.length).forEach(
      (v, i) => (role.options[i].textContent = v),
    );
  }
  const test = { entity: "panel.backlight", state: "on" };
  const noop = [{ action: "none" }];
  const chains = {
    if: { condition: test, then: noop, else: [{ action: "none" }] },
    choose: { cases: [{ condition: test, then: noop }], default: [{ action: "none" }] },
    condition: test,
    repeat: { count: 2, then: [{ delay: "200ms" }] },
    while: { condition: { variable: "--busy", value: "yes" }, then: [{ delay: "500ms" }] },
    wait_until: { condition: test, timeout: "5s", on_timeout: [{ stop: "等待超时" }] },
    stop: "结束执行链",
  };
  const events = adapter?.digitPad || adapter?.deviceActions ? [] : [
    ["tap_action", "点击"],
    ["hold_action", "长按"],
  ];
  if (adapter?.slideAction && c.mode==="readwrite") events.push(["slide_action","滑动 · trigger.value"]);
  if (adapter?.changeAction) events.push(["on_change","选项变化 · trigger."+kind.preview]);
  if (adapter?.events) events.push(...adapter.events);
  if (adapter?.valueChangedAction)
    events.push(["value_changed_action", "值变化（与点击、长按互斥）"]);
  for (const [key, title] of events) {
    const v = c[key],
      kind = v?.action?.replaceAll?.("_", "-");
    const types = {
      "": "未配置",
      toggle: "切换实体",
      "perform-action": "调用服务",
      "call-service": "调用服务 · call-service",
      "gpio-command": "GPIO · 命名脉冲",
      "set-css-variable": "设置 CSS 变量",
      delay: "延时",
      navigate: "切换页面",
      animation: "控制动画",
      toast:"显示提示 · Toast", "toast-close":"关闭提示 · Toast",
      "widget-disabled":"禁用 / 启用控件",
      "model-set-view":"三维模型 · 切换视角",
      "model-reset-view":"三维模型 · 回正",
      "show-keyboard":"拉起键盘", "hide-keyboard":"收回键盘",
      "open-popup": "打开弹窗",
      "close-popup": "关闭弹窗",
      "wifi-scan": "扫描 Wi-Fi",
      none: "空操作",
      if: "条件分支 · if",
      choose: "多路选择 · choose",
      condition: "条件门控 · condition",
      repeat: "定次循环 · repeat",
      while: "条件循环 · while",
      wait_until: "等待条件 · wait_until",
      stop: "结束执行链 · stop",
      custom: "动作列表 / 自定义 YAML",
    };
    const choice = el("label", box, title + "动作");
    choice.className = "wide";
    const picker = el("select", choice);
    picker.name = key + "_type";
    for (const [name, text] of Object.entries(types))
      el("option", picker, text).value = name;
    const single = Array.isArray(v) && v.length === 1 ? v[0] : v;
    const chain = Object.keys(chains).find(k =>
      single?.action ? single.action.replaceAll?.("-", "_") === k : Object.hasOwn(single ?? {}, k),
    );
    picker.value = v == null ? "" : Object.hasOwn(types, kind) ? kind : chain || "custom";
    if (kind === "call-service" && v.service === "gpio_output") picker.value="gpio-command";
    if (kind === "perform-action" || kind === "call-service") {
      field(
        key + "." + (kind === "perform-action" ? "perform_action" : "service"),
        "服务名",
      ).placeholder = "light.turn_on";
      if (kind === "call-service" && v.service === "gpio_output")
        field(key+".data","脉冲命令名 · 支持 JS 模板","","multiline",true);
      if (picker.value === "gpio-command" && typeof v.target?.entity_id === "string")
        field(key + ".target.entity_id", "目标 GPIO 输出").placeholder = "panel.output_gpio97";
      else if (!v.target && !v.binding && !v.data?.entity_id)
        field(key + ".entity", "目标实体").placeholder = "默认使用绑定实体";
    } else if (kind === "toggle" && !v.target && !v.binding) {
      field(key + ".entity", "目标实体", "", "text", true).placeholder =
        "默认使用绑定实体";
    } else if (kind === "set-css-variable") {
      field(key + ".variable", "变量名").placeholder = "--active";
      field(key + ".scope", "作用域", "device", ["device", "session"]);
      field(key + ".value", "变量值 · YAML", null, "yaml", true);
      if (typeof v.persist !== "string")
        field(key + ".persist", "持久化", false, "checkbox");
    } else if (kind === "delay" && typeof v.duration === "number") {
      const duration = field(key + ".duration", "延时 ms", 300, "number", true);
      duration.min = 0;
      duration.max = 30000;
    } else if (kind === "toast") {
      field(key+".message","提示内容 · 支持 JS 模板","","multiline",true);
      for(const [k,title,opts] of [
        ["type","类型",["info","success","warning","error"]],
        ["position","位置",["top","center","bottom"]],
        ["mode","策略",["replace","queue"]]
      ]) {
        const inherited = field(key+"."+k,title,"",["",...opts,...(v[k]&&!opts.includes(v[k])?[v[k]]:[])]);
        inherited.options[0].textContent=k==="type"?"默认 · info":"跟随全局";
      }
      field(key+".icon","图标资源 ID").placeholder="跟随全局，none 隐藏";
      field(key+".duration","停留 ms · 0 常驻","",typeof v.duration==="string"?"text":"number").placeholder="跟随全局";
      for (const [axis,title,limit] of [["offset_x","水平偏移 px · 右为正",1280],["offset_y","垂直偏移 px · 下为正",800]]) {
        const input = field(key+"."+axis,title,"",typeof v[axis]==="string"?"text":"number");
        input.placeholder="跟随全局";
        input.min=-limit;
        input.max=limit;
      }
    } else if (kind === "toast-close") {
      field(key+".clear","同时清空等待队列",false,typeof v.clear==="string"?"text":"checkbox");
    } else if (kind === "model-set-view" || kind === "model-reset-view") {
      const targets=entries().filter(x=>x.n.type==="model_3d").map(x=>x.n.id);
      field(key+".target","三维模型 ID",targets[0]||"",[...new Set([...targets,v.target].filter(Boolean))],true);
      if(kind==="model-set-view")field(key+".view","目标视角 · 预设名或 {yaw, pitch}","top","yaml",true);
      const duration=field(key+".duration","过渡时长 ms",500,"number");
      duration.min=0;duration.max=10000;
      field(key+".easing","缓动","ease-in-out",["linear","ease-in","ease-out","ease-in-out"]);
    } else if (kind === "widget-disabled") {
      field(key+".target","控件 ID",n.id);
      field(key+".value","禁用 · true 禁用，false 解除，可填 JS 模板",true,"yaml",true);
    } else if (kind === "show-keyboard") {
      field(key+".target","输入框 ID",n.id);
    } else if (kind === "animation") {
      field(key + ".target", "控件 ID", n.id);
      field(key + ".operation", "播放控制", "play", [
        "play",
        "pause",
        "stop",
        "restart",
        "toggle",
        "seek",
      ]);
      field(key + ".time_ms", "跳转位置 ms", 0, "number");
    } else if (kind === "navigate") {
      field(key + ".navigation_path", "页面 ID", "", "text", true);
    } else if (kind === "open-popup" || kind === "close-popup") {
      const target = field(
        key + (v.popup_id ? ".popup_id" : ".popup"),
        "弹窗 ID",
        "",
        "text",
        true,
      );
      const list = el("datalist", box);
      list.id = key + "-popups";
      target.setAttribute("list", list.id);
      for (const p of doc.popups || []) el("option", list, cfg(p).name || p.id).value = p.id;
    }
    const details = el("label", box, title + "参数 · YAML");
    details.className = "wide";
    const text = el("textarea", details);
    CodeEditor.attachValue(text);
    text.name = key;
    text.spellcheck = false;
    text.value = v == null ? "" : Y.dump(v).trim();
    text.refreshCode();
    details.hidden = v == null;
    picker.onchange = () => {
      const type = picker.value;
      if (type === "gpio-command") {
        change(() => patch(n, { [key]: {action:"call-service",service:"gpio_output",target:{entity_id:""},data:"turn_on"} }));
        return;
      }
      if (type === "custom" && v != null) {
        details.hidden = false;
        text.focus();
        return;
      }
      const extras = {
        "perform-action": { perform_action: "light.turn_on" },
        "call-service": { service: "light.turn_on" },
        "set-css-variable": { variable: "--selected", value: true },
        delay: { duration: 300 },
        navigate: { navigation_path: "home" },
        toast:{message:"操作成功"}, "toast-close":{},
        "widget-disabled":{target:n.id,value:true},
        "model-set-view":{target:entries().find(x=>x.n.type==="model_3d")?.n.id||"model_3d_1",view:"top"},
        "model-reset-view":{target:entries().find(x=>x.n.type==="model_3d")?.n.id||"model_3d_1"},
        "show-keyboard":{target:entries().find(x=>x.n.type==="textarea")?.n.id||"textarea_1"},
        animation: { target: n.id, operation: "toggle" },
        "open-popup": { popup: doc.popups?.[0]?.id || "settings" },
      };
      const value = Object.hasOwn(chains, type)
        ? [{ [type]: chains[type] }]
        : !type
          ? ""
          : type === "custom"
            ? [{ action: "none" }]
            : { action: ["widget-disabled","toast-close"].includes(type) ? type.replace("-", "_") : type, ...extras[type] };
      change(() => patch(n, { [key]: value }));
    };
    text.onchange = () => {
      try {
        const str = CodeEditor.textOf(text).trim();
        const value = CodeEditor.readValue(str);
        change(() => patch(n, { [key]: value }));
      } catch (err) {
        status(err.message, true);
      }
    };
  }
  section("显隐条件");
  if (kind.global_popup) {
    const hint = el("small", box, "默认关闭。条件变化时开关，或通过 open-popup / close-popup 控制。");
    hint.className = "wide";
  }
  field(
    c.container_show != null ? "container_show" : "show_container",
    "布尔值、实体条件或模板（YAML）",
    !kind.global_popup,
    "yaml",
    true,
  );
  if(["label","button","buttonmatrix","dynamic_buttonmatrix","textarea","roller"].includes(n.type)){
    const item=n.type==="buttonmatrix"?", item: key_id":n.type==="dynamic_buttonmatrix"?", item: '0'":"";
    const slot=n.type==="label"?"text":n.type==="textarea"?"placeholder":n.type==="roller"?"empty_text":"text2";
    el("small",box,"轮播显隐示例 {carousel: "+slot+item+", min_messages: 1}。仅计可播放的消息，设为 2 可在不能轮播时隐藏。").className="wide";
  }
  section("显隐调度");
  const mode = field("visibilityMode", "模式", "independent", [
    "independent",
    "exclusive",
    "stagger",
  ]);
  ["独立", "互斥组", "错峰组"].forEach(
    (name, i) => (mode.options[i].textContent = name),
  );
  field("visibilityGroup", "组名");
  field("enterDelay", "入场延迟 ms", 0, "number");
  field("exitDelay", "离场延迟 ms", 0, "number");
  field("staggerMs", "错峰间隔 ms", 0, "number");
  const effects = [
    "none",
    "fade",
    "rise",
    "zoom",
    "left",
    "right",
    "top",
    "bottom",
  ];
  for (const phase of ["enter", "exit"]) {
    const enter = phase === "enter";
    section(enter ? "入场动画" : "离场动画");
    field(phase + "Effect", "效果", "none", [
      ...effects,
      enter ? "cover-right" : "sink-right",
    ]);
    field(phase + "Duration", "时长 ms", enter ? 400 : 360, "number");
    field(phase + "Distance", "距离 px", "", "number");
    field(phase + "Scale", "缩放", "", "number").step = "0.01";
  }
  field("exitDrop", "下落 px", "", "number");
  field("mixDuration", "过渡 ms", 0, "number");
  field("fitGrowLead", "扩展提前 ms", 200, "number");
  field("fitShrinkDelay", "收缩延迟 ms", 200, "number");
}

function resize() {
  const v = $("view");
  scale =
    zoom || Math.min((v.clientWidth - 44) / 1280, (v.clientHeight - 44) / 800);
  scale = Math.max(0.1, scale);
  $("frame").style.width = 1280 * scale + "px";
  $("frame").style.height = 800 * scale + "px";
  $("stage").style.transform = "scale(" + scale + ")";
  $("zoom").textContent = Math.round(scale * 100) + "%";
  if(!live)LayoutEditor.schedule();
}
new ResizeObserver(resize).observe($("view"));
$("zoom").onclick = () => {
  zoom = 0;
  resize();
};
$("minus").onclick = () => {
  zoom = Math.max(0.1, scale - 0.1);
  resize();
};
$("plus").onclick = () => {
  zoom = Math.min(3, scale + 0.1);
  resize();
};
// A deliberate drag updates existing position overrides as well as the
// basic fields. Reset removes all positional overrides, preserving other CSS.
function setPlacement(node, values) {
  const changes = {...values};
  const groups = LayoutEditor.groups(node,cfg(node));
  for (const [path,group] of groups) {
    const merged = Object.assign({},...(Array.isArray(group)?group:[group]));
    for (const [prop,key] of [["left","x"],["top","y"]])
      if (merged[prop] != null && key in values)
        changes[path+"."+prop] = values[key]!=="" && Number.isFinite(Number(values[key]))
          ? values[key]+"px" : values[key];
    if (merged.position==="absolute" && values.x==="" && values.y==="")
      changes[path+".position"]="";
  }
  patch(node,changes);
}
// Keep other slots occupied while switching a child to or from absolute
// coordinates. The old cell may be reused while the child is detached.
function setItemPlacement(parent, node, values) {
  const host = layoutHost(parent);
  const fixed = host && !isRoot(host) && root.getElementById(host.id)?.fixedFlex;
  if (fixed) LayoutEditor.pinSlots(host);
  setPlacement(node,values);
  if (fixed && LayoutEditor.absolute(node)) LayoutEditor.cellPatch(node);
}
function drag(ev, node, div, flow, sizing) {
  if (live || ev.button !== 0) return;
  ev.stopPropagation();
  ev.preventDefault();
  if (canvasDrag || !ev.isPrimary) return;
  // A queued or in-flight edit preview must not replace the capture target.
  clearTimeout(timer);
  ++seq;
  const pointer = ev.pointerId, dragScale = scale;
  div.setPointerCapture(pointer);
  const listeners = new AbortController();
  canvasDrag = listeners;
  WidgetClipboard.retarget();
  const options = {signal: listeners.signal};
  selected = node.uid;
  tree(true);
  inspect();
  controls();
  const [padX,padY] = paddingOrigin(div.parentElement || $("stage"));
  const x = div.offsetLeft-padX,
    y = div.offsetTop-padY,
    w = div.offsetWidth,
    h = div.offsetHeight;
  let values,plan,started=false;
  const detach=ev.altKey;
  const manual = manualGeometry.get(div) || {};
  function move(e) {
    if (e.pointerId !== pointer) return;
    if (!started && Math.hypot(e.clientX-ev.clientX,e.clientY-ev.clientY)<3) return;
    started=true;
    if (!sizing && !detach) {
      plan=LayoutEditor.hoverAt(div,e);
      if(flow || plan)return;
    }
    const dx = Math.round((e.clientX - ev.clientX) / dragScale),
      dy = Math.round((e.clientY - ev.clientY) / dragScale);
    manual[sizing ? "size" : "position"] = true;
    manualGeometry.set(div, manual);
    if (sizing) {
      values = { width: Math.max(1, w + dx), height: Math.max(1, h + dy) };
      div.style.width = values.width + "px";
      div.style.height = values.height + "px";
    } else {
      if (flow) {
        div.style.position="absolute";
        if (div.slot) {
          div.removeAttribute("slot");
          div.parentElement?.queueSlots?.();
        }
        div.style.setProperty("grid-area","auto","important");
        div.style.margin="0";
      }
      values = { x: Math.round(x + dx), y: Math.round(y + dy) };
      div.popupMask?.detachAnchor();
      div.style.left = values.x + padX + "px";
      div.style.top = values.y + padY + "px";
    }
    div.popupMask?.sync();
    div.editFocus?.(true);
  }
  function finish(e) {
    if (e.type !== "blur" && e.pointerId !== pointer) return;
    if (e.type === "pointerup") move(e);
    listeners.abort();
    canvasDrag = null;
    if (div.hasPointerCapture(pointer)) div.releasePointerCapture(pointer);
    // Even an invalid drop must discard transient geometry and slot state.
    if(started)manualGeometry.set(div,manual);
    if (e.type!=="pointerup" || current()?.n!==node) update();
    else if(plan)LayoutEditor.drop(plan);
    else if(values)change(() => sizing ? patch(node,values) : setItemPlacement(current().p,node,values));
    else if(canSelectMounted() && mountedEdit.token===seq-1){
      mountedEdit.token=seq;
      armEditClock();
      syncGuide();
      LayoutEditor.refresh();
    }else update();
  }
  div.addEventListener("pointermove", move, options);
  for (const type of ["pointerup", "pointercancel", "lostpointercapture"])
    div.addEventListener(type, finish, options);
  window.addEventListener("blur", finish, options);
  window.addEventListener("keydown",e=>{if(e.key==="Escape")finish({type:"blur"});},options);
}
let connection, preview, previewOverride = "";
// Keep only draft state in this tab's memory. A new connection always starts
// without device access and receives the current layout's CSS defaults.
let previewSession = {}, editLocation, previousLocation;
let editOffsets = new Map(), liveOffsets = new Map();
function canvasOffsets() {
  const offsets = new Map();
  for (const d of root.querySelectorAll("div[data-uid]")) {
    if (d.scrollLeft || d.scrollTop) offsets.set(d.dataset.uid,[d.scrollLeft,d.scrollTop]);
  }
  return offsets;
}
function restoreOffsets(offsets) {
  if (!offsets.size) return;
  for (const d of root.querySelectorAll("div[data-uid]")) {
    const offset = offsets.get(d.dataset.uid);
    if (!offset || !d.getClientRects().length) continue;
    const style = getComputedStyle(d);
    if (["scroll","auto"].includes(style.overflowX)) d.scrollLeft = offset[0];
    if (["scroll","auto"].includes(style.overflowY)) d.scrollTop = offset[1];
    offsets.delete(d.dataset.uid);
  }
}
// Only unambiguous equality guards can be inverted. Never execute user JS
// here or override arbitrary entity/permission conditions.
function locationVariables(condition, values) {
  if (Array.isArray(condition?.all)) {
    for (const term of condition.all) locationVariables(term,values);
    return;
  }
  if (typeof condition?.variable === "string" && condition.equals != null) {
    const name = condition.variable.trim().replace(/^var\(\s*(--[\w-]+)\s*\)$/,"$1");
    if (/^--[\w-]+$/.test(name)) values[name] = String(condition.equals);
    return;
  }
  if (typeof condition !== "string") return;
  const template=condition.trim().match(/^\[\[\[([\s\S]*)\]\]\]$/)?.[1].trim();
  if (!template) return;
  const body = template.match(/^return\s+([\s\S]*?)\s*;?$/)?.[1] ??
    template.match(/^if\s*\(([\s\S]*?)\)\s*\{\s*return\s+true\s*;?\s*\}\s*else\s*\{\s*return\s+false\s*;?\s*\}$/)?.[1];
  if (!body) return;
  const pairs = body.split(/\s*&&\s*/).map(term=>term.match(
    /^(?:helpers\.)?cssVar\(\s*(['"])(--[\w-]+)\1\s*(?:,\s*(['"])[\w.-]*\3\s*)?\)\s*===?\s*(['"])([\w.-]+)\4$/));
  if (pairs.every(Boolean)) for (const match of pairs) values[match[2]]=match[5];
}
function previewLocation() {
  const chain = [];
  let item = treeView.nodes.get(selected);
  if (!item && popupMode) item = treeView.nodes.get(doc.popups?.[0]?.uid);
  for (;item && item!==treeView.root;item=item.parent) chain.unshift(item.n);
  const location = {values:{}};
  for (const n of chain) {
    const c=cfg(n);
    if (c.action_role==="page") location.page=n.id;
    if (c.action_role==="popup" || kinds.get(n.type)?.global_popup) location.popup=n.id;
    else locationVariables(c.show_container ?? c.container_show,location.values);
  }
  const signature=JSON.stringify([selected,popupMode,location]);
  if (signature!==previousLocation) {
    const intoPage=location.page || Object.keys(location.values).length;
    if ((intoPage || (previousLocation && !popupMode && selected)) && !location.popup) location.popup="";
    previewSession={...previewSession,...location,values:{...previewSession.values,...location.values}};
  }
  previousLocation=signature;
}
function startPreview() {
  const view=$("view");
  editLocation={selected,popupMode,zoom,x:view.scrollLeft,y:view.scrollTop};
  editOffsets=canvasOffsets();
  liveOffsets=new Map(editOffsets);
  previewLocation();
}
function exitPreview() {
  liveOffsets.clear();
  ({selected,popupMode,zoom}=editLocation);
  if (!current()) selected=undefined;
  resize();
  $("view").scrollTo(editLocation.x,editLocation.y);
  editLocation=null;
}
$("previewReset").onclick=()=>{
  if (!live) return;
  previewSession={};
  liveOffsets.clear();
  previewOverride="";
  $("visMode").value="auto";
  $("view").scrollTo(0,0);
  update();
};
async function switchPreviewTheme(owner, theme) {
  if (!owner || owner !== preview || !live) return;
  const button = $("previewTheme");
  button.disabled = true;
  try {
    await api("styles/preview/theme", "POST", { draft: owner.draft, theme });
    if (preview === owner) {
      previewOverride = theme;
      owner.theme = theme;
      button.textContent = theme === "dark" ? "切换至浅色" : "切换至深色";
    }
  } catch (err) {
    if (preview === owner) status(err.message, true);
  } finally {
    if (preview === owner) button.disabled = false;
  }
}
$("previewTheme").onclick = () =>
  switchPreviewTheme(preview, preview?.theme === "dark" ? "light" : "dark");
function resetPreviewDevices() {
  PreviewTouch.cancel();
  const button=$("previewDevices");
  button.hidden=!live;
  button.disabled=true;
  button.setAttribute("aria-checked","false");
  if(preview)preview.deviceKey="";
}
function previewStatus(){
  return preview?.deviceKey
    ? "实时预览已连接 · 控件可操作本机和 Home Assistant 设备，自动化仅模拟"
    : "实时预览已连接 · 自动化和交互仅模拟，不操作设备";
}
$("previewDevices").onclick=async()=>{
  const owner=preview, button=$("previewDevices");
  if(!live || !owner?.draft || button.disabled)return;
  PreviewSwipes.cancel();
  PreviewTouch.cancel();
  const allow=!owner.deviceKey;
  button.disabled=true;
  owner.deviceKey="";
  button.setAttribute("aria-checked","false");
  try {
    const result=await api("actions/preview/devices","POST",{draft:owner.draft,allow});
    if(preview!==owner || !live)return;
    owner.deviceKey=result.deviceKey;
    button.setAttribute("aria-checked",String(!!owner.deviceKey));
    button.disabled=false;
    status(previewStatus());
  } catch(err) {
    if(preview!==owner)return;
    update();
    status(err.message,true);
  }
};
$("visMode").onchange = () => {preview?.commit({}, $("visMode").value);preview?.inputs?.sync({})};
// A tab has at most one edit request in flight. Capture immutable scalar fields
// for the acknowledged base, not references to the mutable inspector objects.
let editBase, editFlight, pendingEdit, mountedEdit, savedToken, editClock;
// One shared wake-up for active countdowns and other minute-bound helpers.
// Use the gateway's delay so the browser and panel clocks need not agree.
function armEditClock(){
  clearTimeout(editClock);
  if(live || !editBase?.refreshAt || !mountedEdit)return;
  editClock=setTimeout(()=>{
    if(!live && !canvasDrag && mountedEdit?.token===seq)void render(seq);
  },Math.max(1,editBase.refreshAt-performance.now()));
}
function describeEdit(){
  const {children,popups,...global}=doc, rows=new Map();
  let safe=true;
  function scan(list,parent){
    for(const [i,n] of (list||[]).entries()){
      const {uid,id,type,ref,yaml,children,...rest}=n;
      if(!uid||rows.has(uid)||Object.keys(rest).length)safe=false;
      rows.set(uid,{uid,id,type,ref,yaml,parent,i,count:children?.length||0});
      scan(children,uid);
    }
  }
  scan(children,"");scan(popups,"@popups");
  return {rows,global:JSON.stringify(global),safe};
}
function editChanges(old,next){
  if(!old?.safe||!next.safe||old.global!==next.global)return;
  const edits=[];
  let add;
  for(const [uid,n] of next.rows){
    const prev=old.rows.get(uid);
    if(!prev){
      if(add||n.count)return;
      const {id,type,yaml,ref,parent}=n;
      add={parent,add:{uid,id,type,yaml,ref}};
    }else{
      for(const k of ["id","type","ref","parent","i"])if(prev[k]!==n[k])return;
      if(prev.yaml!==n.yaml)edits.push({uid,yaml:n.yaml});
    }
  }
  if(next.rows.size!==old.rows.size+Number(!!add))return;
  if(add)edits.push(add);
  return edits;
}
const capacityUI = (() => {
  const labels={dynamic:"动态路由",static:"静态路由",nodes:"场景节点",bytes:"场景描述",css:"CSS 样式槽",keys:"矩阵按键",matrixText:"矩阵文本"};
  const button=$("sceneCapacity"), dialog=$("capacityDialog"), rank=$("capacityRank");
  let report;
  function renderRank(){
    const popups=new Map(entries(popupRoot).map(({n})=>[n.id,n]));
    const nodes=new Map(entries(doc).map(({n})=>[n.id,n]));
    const query=$("capacitySearch").value.trim().toLowerCase(), sort=$("capacitySort").value;
    const rows=Object.entries(report.widgets||{}).sort(([a,x],[b,y])=>
      y[sort]-x[sort] || y.dynamic-x.dynamic || y.static-x.static || a.localeCompare(b));
    const list=document.createDocumentFragment();
    for(const [id,c] of rows){
      const n=nodes.get(id), name=n&&readConfig(n).name;
      const title=name?name+" · "+id:id;
      if(!title.toLowerCase().includes(query))continue;
      const item=document.createElement("button"), counts=document.createElement("small");
      item.textContent=title;
      counts.textContent="动态 "+c.dynamic+"　静态 "+c.static;
      item.append(counts);
      item.disabled=!n;
      item.onclick=()=>{dialog.close();switchTree(popups.has(id),n)};
      list.append(item);
    }
    rank.replaceChildren(list.childNodes.length?list:"没有匹配的控件");
    rank.scrollTop=0;
  }
  function render(){
    const meters=$("capacityMeters");
    meters.replaceChildren();
    for(const [key,label] of Object.entries(labels)){
      if(!report.usage[key])continue;
      const [used,max]=report.usage[key], row=document.createElement("div");
      const text=document.createElement("span"), bar=document.createElement("progress");
      text.textContent=used.toLocaleString()+" / "+max.toLocaleString()+(["bytes","matrixText"].includes(key)?" B":"");
      bar.max=max;bar.value=used;bar.setAttribute("aria-label",label);
      row.toggleAttribute("data-warning",used>=max*.8);
      row.append(text,label,bar);
      meters.append(row);
    }
    renderRank();
  }
  $("capacitySearch").oninput=renderRank;
  $("capacitySort").onchange=renderRank;
  button.onclick=()=>{$("capacitySearch").value="";render();dialog.showModal()};
  return function(next){
    report=next;
    button.disabled=!next;
    if(!next){
      button.textContent="场景容量";
      button.removeAttribute("data-warning");
      button.title="当前草稿尚未通过编译";
      dialog.close();
      return;
    }
    const [key,[used,max]]=Object.entries(next.usage).sort(([,a],[,b])=>b[0]/b[1]-a[0]/a[1])[0];
    button.toggleAttribute("data-warning",used>=max*.8);
    button.textContent="容量 "+(used>max?"超限":Math.floor(100*used/max)+"%");
    button.title="占比最高 · "+labels[key]+" "+used+" / "+max+" · 查看控件占用";
    if(dialog.open)render();
  };
})();
function mergeFrame(prev,delta){
  const {replace,order}=delta;
  const old=new Map(), changed=new Set(Object.keys(replace));
  function collect(nodes){for(const n of nodes||[]){old.set(n.id,n);collect(n.children)}}
  collect(prev.nodes);
  function rebuild(id){
    const n=old.get(id), node=Object.hasOwn(replace,id)?replace[id]:n;
    if(!node)throw Error("预览节点缺失");
    const children=Object.hasOwn(order,id)?order[id].map(rebuild):n?.children?.map(c=>rebuild(c.id));
    if(node===n&&!Object.hasOwn(order,id)&&!children?.some((c,i)=>c!==n.children[i]))return n;
    return {...node,children:children?.length?children:undefined};
  }
  const frame={...prev,nodes:(order[""]??prev.nodes.map(n=>n.id)).map(rebuild)};
  if(delta.capacity?.patch){
    const widgets={...prev.capacity?.widgets};
    for(const [id,counts] of Object.entries(delta.capacity.patch)){
      if(counts===null)delete widgets[id];
      else Object.defineProperty(widgets,id,{value:counts,writable:true,enumerable:true,configurable:true});
    }
    frame.capacity={usage:delta.capacity.usage,widgets};
  }else if(delta.capacity)frame.capacity=delta.capacity;
  for(const k of ["visible","resolved"]){
    const values=frame[k]={...prev[k]};
    for(const [addr,v] of Object.entries(delta[k])){
      if(v===null){delete values[addr];changed.add(addr.split("/")[0])}
      else {
        if(values[addr]?.error || v.error)changed.add(addr.split("/")[0]);
        values[addr]=v;
      }
    }
  }
  return {frame,changed};
}
async function renderEdit(token){
  if(editFlight){
    pendingEdit=token;
    return;
  }
  const desc=describeEdit();
  const run=async()=>{
    for(let i=0;i<2;i++){
      const prev=editBase, edits=editChanges(prev?.desc,desc);
      const body=edits?{edits,base:prev.version,session:prev.session}:{layout:doc};
      const r=await fetch("/api/styles/preview",{method:"POST",headers:{"Content-Type":"application/json","X-Editor-Draft":"1"},body:JSON.stringify(body)});
      if(r.status===401)location.href="/login";
      if(r.status===409 && prev){editBase=undefined;if(seq!==token)return;continue}
      const data=await r.json();
      if(!r.ok){
        if(token===seq&&!live)capacityUI(data.capacity);
        throw Error(data.error||r.statusText);
      }
      const {frame,changed}=data.delta?mergeFrame(prev.frame,data):{frame:data};
      const session=r.headers.get("X-Edit-Session");
      const ms=Number(r.headers.get("X-Edit-Refresh-Ms"));
      editBase=session?{desc,frame,session,version:Number(r.headers.get("X-Edit-Base")),
        refreshAt:ms>0?performance.now()+ms:0}:undefined;
      if(token!==seq||live||canvasDrag)return;
      capacityUI(frame.capacity);
      const incremental=data.delta && mountedEdit?.frame===prev.frame && mountedEdit.popupMode===popupMode && mountedEdit.doc===doc;
      mount(frame,incremental?{changed,resolved:data.resolved}:null);
      armEditClock();
      return;
    }
  };
  editFlight=run();
  try{await editFlight}finally{
    editFlight=null;
    const next=pendingEdit;
    pendingEdit=null;
    if(next===seq&&!live&&!canvasDrag)void render(next);
  }
}
function editingPopup(){
  let item=treeView.nodes.get(selected);
  while(item?.parent && item.parent!==treeView.root)item=item.parent;
  return popupMode && (item?.n.id??doc.popups?.[0]?.id);
}
function canSelectMounted(){
  return mountedEdit?.doc===doc && mountedEdit.popupMode===popupMode &&
    (!popupMode || mountedEdit.modalID===editingPopup());
}
function syncGuide(){
  const prev=root.querySelector('[data-guide="focus"]');
  const n=treeView.nodes.get(selected)?.n;
  const d=n && root.getElementById(n.id);
  if(prev!==d) prev?.editFocus?.(false);
  d?.editFocus?.(true);
  if(prev && prev!==d){
    prev.dataset.guide="idle";
    prev.resizeHandle?.remove();
    prev.resizeHandle=null;
  }
  if(!d?.dataset.guide || d.resizeHandle)return;
  d.dataset.guide="focus";
  const handle=d.resizeHandle=el("span",d);
  handle.style.cssText="position:absolute;right:2px;bottom:2px;width:18px;height:18px;background:#59f4df;cursor:nwse-resize;z-index:10";
  handle.onpointerdown=e=>drag(e,n,d,d.editFlow,true);
}
function disposeEdit(d){
  d.popupMask?.shield.remove();
  for(const x of [d,...d.querySelectorAll("*")]){
    x.widgetDispose?.();
    textSurfaces.get(x)?.motion?.cancel();
    for(const observer of [textResize,movingText,layoutResize,slotResize,fitResize])observer.unobserve(x);
    Movies.dispose(x);
    variableSurfaces.delete(x);
    fitSurfaces.delete(x);
    fitPending.delete(x);
    previewBoxes.delete(x);
  }
  d.remove();
}
async function render(token) {
  const stream = live;
  let reader;
  try {
    if (!stream) {
      await renderEdit(token);
      if(token===seq)controls();
      return;
    }
    const ctrl = (connection = new AbortController());
    const params = new URLSearchParams({live: "1"});
    if (previewOverride) params.set("theme", previewOverride);
    const response = await fetch("/api/styles/preview?" + params, {
      method: "POST",
      signal: ctrl.signal,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ revision, layout: doc, resume: previewSession }),
    });
    if (response.status === 401) location.href = "/login";
    if (!response.ok)
      throw Error((await response.json()).error || response.statusText);
    reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
    let buffer = "",
      built = false;
    const bindingErrors = new Map();
    while (token === seq) {
      const { value, done } = await reader.read();
      if (done) throw Error("预览连接中断");
      if (token !== seq) return;
      buffer += value;
      let end;
      while ((end = buffer.indexOf("\n")) >= 0) {
        const data = JSON.parse(buffer.slice(0, end));
        buffer = buffer.slice(end + 1);
        if (data.error) throw Error(data.error);
        if (data.session) Object.assign(previewSession,data.session);
        if ("page" in data) {
          if(previewSession.page!==data.page || previewSession.popup!==data.popup) preview?.closeDropdown?.();
          previewSession.page=data.page;
          previewSession.popup=data.popup;
        }
        if (!built) {
          preview?.stop();
          preview = new VisibilityPreview();
          preview.draft = data.draft;
          resetPreviewDevices();
          $("previewDevices").disabled=!preview.draft;
          mount(data);
          built = true;
        } else if (data.variables) {
          variables(data.variables);
          for (const s of preview.nodes.values()) {
            if (s.anim) {
              s.anim.cancel();
              s.anim = null;
              s.base = Number(getComputedStyle(s.el).opacity);
              preview.paint(s, s.pose);
            }
          }
        }
        if (data.gestures) PreviewSwipes.configure(data.gestures);
        if (data.listRevision) preview.listRevision=data.listRevision;
        if (data.theme) {
          const button = $("previewTheme");
          const initial = !preview.theme;
          preview.theme = data.theme;
          button.textContent = data.theme === "dark" ? "切换至浅色" : "切换至深色";
          if (initial) button.disabled = false;
        }
        if (data.resolved) applyBindings(data.resolved, bindingErrors);
        for (const c of data.animation || []) {
          if(c.op<16)Movies.command(root.getElementById(c.id), c.op, c.ms);
          else if(c.op===34)root.getElementById(c.id)?.modelCommand?.(c);
        }
        if (data.visible || data.variables) {
          preview.commit(data.visible || {}, $("visMode").value);
        }
        if (liveOffsets.size && data.visible) restoreOffsets(liveOffsets);
        preview.inputs?.sync(data);
        if(data.toast) preview.toast?.(data.toast,bindingErrors);
        if (data.visible || data.variables || data.resolved) {
          const errors = [...bindingErrors.values()];
          for (const [id, s] of preview.nodes)
            if (s.error) errors.push(id + " · " + s.error);
          status(
            errors.join(" · ") ||
              previewStatus(),
            !!errors.length,
          );
        }
        if (data.actionError) status("预览自动化 · " + data.actionError, true);
      }
    }
  } catch (e) {
    if (token === seq) {
      status(e.message, true);
      if (stream && reader) timer = setTimeout(() => render(token), 2000);
    }
  } finally {
    if(stream && token===seq)resetPreviewDevices();
    if (reader) reader.cancel().catch(() => {});
  }
}
let variableNames = [];
function variables(values) {
  StyleMotion.refresh();
  for (const key of variableNames) $("stage").style.removeProperty(key);
  variableNames = Object.keys(values || {});
  for (const key of variableNames)
    $("stage").style.setProperty(key, values[key]);
  for (const parent of previewBoxes.keys()) syncBoxSizes(parent);
  for (const sync of variableSurfaces.values()) sync();
  preview?.modal?.popupMask.sync();
  for (const host of fitSurfaces.keys()) queueFit(host);
}
function bindDraftGesture(d, draft, spec, host=d, item=0, matrix=null) {
  if (!matrix && !d.widgetTap && (!spec || !(spec.Mask & (item?7:3)))) return;
  spec ??= {Mask:0};
  const owner = preview;
  d.style.cursor = "pointer";
  // Leave touch panning to scrollable ancestors. Pointer cancellation
  // disarms a pending tap/hold when the browser takes over the gesture.
  d.style.touchAction = "manipulation";
  d.style.userSelect = "none";
  d.oncontextmenu = (e) => e.preventDefault();
  const active = () => {
    const s = owner.nodes.get(host.id);
    return (
      live &&
      preview === owner &&
      (!owner.modal || owner.modal.contains(host)) &&
      d.isConnected && !d.disabled && !d.hidden &&
      s?.target &&
      !s.blocked &&
      !owner.active.has(s)
    );
  };
  async function fire(event, deviceKey, released=false) {
    if (!active()) return;
    if(deviceKey!==owner.deviceKey || $("previewDevices").disabled)return;
    const title = host.id + (item ? " / "+spec.ID : "") + (event === "tap" ? " · 点击" : event==="hold"?" · 长按":" · 原生事件");
    status(title + (deviceKey?" · 执行中":" · 模拟执行中"));
    try {
      const result = await api("actions/preview", "POST", {
        draft,
        deviceKey,
        widget: host.id,
        item,
        gesture: spec.snapshot?.(released,owner.listRevision),
        event,
      });
      if (preview === owner && owner.deviceKey===deviceKey)
        status(
          title +
            (deviceKey?" · 执行完成":" · 模拟完成") +
            (result.log?.length ? " · " + result.log.at(-1) : ""),
        );
    } catch (err) {
      if (preview === owner && owner.deviceKey===deviceKey) status(title + " · " + err.message, true);
    }
  }
  const valueChanged = item && (spec.Mask & 4);
  if (item) d.swipeKey={item,immediate:!!(valueChanged && !spec.release)};
  return PreviewTouch.bind(d,{
    active: () => active() && !$("previewDevices").disabled,
    matrix: !!matrix,
    tapSlop: !valueChanged,
    begin(p) {
      d.widgetPress?.(true);
      if (valueChanged && !spec.release) void fire("value_changed",p.key);
      matrix?.begin(p);
    },
    holdMS: spec.HoldMS,
    hold: spec.Mask & 2 ? p => fire("hold",p.key) : null,
    delay: 500, interval: 100,
    repeat: valueChanged && !spec.noRepeat ? p => fire("value_changed",p.key) : null,
    tap(p) {
      if (valueChanged) return;
      d.widgetTap?.();
      if (spec.Mask & 1) void fire(spec.maskClose ? "mask_close" : "tap",p.key,true);
    },
    disarm: matrix?.cancel,
    scroll: matrix?.scroll,
    release(p) {
      if (valueChanged && spec.release) void fire("value_changed",p.key,true);
      matrix?.commit(p.phase==="pending" || !!valueChanged);
    },
    finish() {
      d.widgetPress?.(false);
      matrix?.cancel();
    },
  });
}
// Keep preview text separate from resize handles and visibility transforms.
const variableSurfaces = new Map();
const textSurfaces = new WeakMap();
const flowProperty = /^(white_space|text_overflow|overflow_wrap)(:|$)/;
function flowMode(values, fallback) {
  const {white_space:space,text_overflow:overflow,overflow_wrap:wrap}=values;
  if(overflow>=2)return ["","","dots","scroll","scroll_circular"][overflow];
  if(space===2)return "clip";
  if(space===1 || wrap)return "wrap";
  return overflow===1 ? "clip" : fallback;
}
const movingText = new IntersectionObserver(entries=>{
  for(const entry of entries){
    const item=textSurfaces.get(entry.target);
    if(!item)continue;
    item.offscreen=!entry.isIntersecting;
    if(item.offscreen)item.motion?.pause();
    else item.motion?.play();
  }
});
function applyTextFlow(d, item, values) {
  const span=item.span;
  const mode=flowMode(values,item.legacy);
  if(mode!==item.mode){
    item.motion?.cancel();
    item.motion=null;
    item.key=null;
    delete span.dataset.repeat;
    span.style.webkitLineClamp="";
  }
  item.mode=span.dataset.mode=mode;
  item.single=values.text_overflow===2;
  span.style.overflowWrap=values.overflow_wrap===1?"normal":"anywhere";
  if(mode==="dots" || mode.startsWith("scroll")){
    textResize.observe(d);
    textResize.observe(span);
    movingText.observe(d);
    if(!item.matrix)layoutText(d);
  }
}
function updateIconStyles(d) {
  function resolve(rules) {
    let value = rules.default;
    if (d.matches(":focus")) value = rules.focused ?? value;
    if (d.matches(":focus-visible")) value = rules.focus_key ?? value;
    if (d.matches(":hover")) value = rules.hovered ?? value;
    if (d.matches(":active")) value = rules.pressed ?? value;
    if (d.dataset.disabled==="true") value = rules.disabled ?? value;
    return value;
  }
  if (d.tintRules) Movies.tint(d,resolve(d.tintRules));
  if (d.imageLoops) StyleMotion.image(d,resolve(d.imageLoops));
}
function labelFlow(d,item) {
  const states=["default"];
  if(d.matches(":focus"))states.push("focused");
  if(d.matches(":hover"))states.push("hovered");
  if(d.matches(":active"))states.push("pressed");
  if(d.dataset.disabled==="true")states.push("disabled");
  applyTextFlow(d,item,Object.assign({},...states.map(s=>item.rules?.[s])));
}
function matrixTextFlow(node,values) {
  const old=textSurfaces.get(node);
  if(old){
    old.motion?.cancel();
    textResize.unobserve(old.span);
    textResize.unobserve(node);
    movingText.unobserve(node);
    textSurfaces.delete(node);
  }
  if(!values)return;
  node.style.minWidth||="0";
  if(!node.style.width)node.style.maxWidth||="100%";
  node.style.overflow="hidden";
  node.style.flexShrink=node.style.width?"0":"1";
  const span=document.createElement("span");
  span.append(...node.childNodes);
  node.append(span);
  const item={span,legacy:"clip",matrix:true};
  textSurfaces.set(node,item);
  applyTextFlow(node,item,values);
}
const textResize = new ResizeObserver((entries) => {
  const dirty = new Set(
    entries.map(({ target }) =>
      textSurfaces.has(target) ? target : target.parentElement,
    ),
  );
  for (const d of dirty) if (d?.isConnected) layoutText(d);
});
function layoutText(d) {
  const item = textSurfaces.get(d);
  if (!item) return;
  const { span, mode } = item;
  const css = getComputedStyle(d);
  const width =
    d.clientWidth - parseFloat(css.paddingLeft) - parseFloat(css.paddingRight);
  const height =
    d.clientHeight - parseFloat(css.paddingTop) - parseFloat(css.paddingBottom);
  // Block alignment in Chromium falls back to start on overflow. Correct
  // only a single line; wrapped text must keep its first line visible.
  let shortLine=false;
  if (item.label) {
    const deficit=span.offsetHeight-height;
    if (deficit>0 && height>0 && css.alignContent==="center" && !span.textContent.includes("\n")) {
      const range=document.createRange();
      range.selectNodeContents(span);
      const rects=range.getClientRects();
      // Mixed fonts or bidirectional text can produce several fragments
      // on the same line. Count lines by vertical overlap.
      shortLine=rects.length>0 && rects[rects.length-1].top<rects[0].bottom;
    }
    // Chromium rounds half-pixel baselines down the screen. Round the
    // overflow toward the top before painting the compact line.
    const top=shortLine ? Math.floor(-deficit/2)+"px" : "";
    if(span.style.top!==top)span.style.top=top;
  }
  if (mode === "dots") {
    const lines = Math.max(
      1,
      Math.floor(height / parseFloat(getComputedStyle(span).lineHeight)),
    );
    span.style.webkitLineClamp = item.single?"1":String(lines);
    return;
  }
  if (mode !== "scroll" && mode !== "scroll_circular") return;
  const x = span.offsetWidth - width,
    y = shortLine ? 0 : span.offsetHeight - height;
  const circular = mode === "scroll_circular";
  const axis = x > 0 ? "X" : y > 0 ? "Y" : "";
  const distance =
    axis === "X"
      ? circular
        ? span.offsetWidth + 24
        : x
      : circular
        ? span.offsetHeight + 24
        : y;
  const key = [mode, axis, distance].join("/");
  if (item.key === key) return;
  item.key = key;
  item.motion?.cancel();
  delete span.dataset.repeat;
  if (!axis || width <= 0 || height <= 0) {
    item.key = null;
    return;
  }
  if (circular) {
    span.dataset.repeat = TextCarousel.current(span,span.textContent);
    span.dataset.axis = axis;
  }
  item.motion = span.animate(
    [
      { transform: "translate" + axis + "(0)" },
      { transform: "translate" + axis + "(-" + distance + "px)" },
    ],
    {
      duration: Math.max(900, distance * 25),
      direction: circular ? "normal" : "alternate",
      iterations: Infinity,
    },
  );
  if(item.offscreen)item.motion.pause();
}
// The modal shield is a sibling of its owner so clipping, scrolling and
// transforms only affect the dialog. A later open takes over during exit.
function attachPopupMask(d, mask, draft) {
  const shield = el("aside", root);
  shield.dataset.maskFor = d.id;
  shield.style.cssText = "position:absolute;inset:0;z-index:3;pointer-events:auto";
  const owner = live ? preview : null;
  const state = owner?.nodes.get(d.id);
  const target = [mask.color >> 16, mask.color >> 8 & 255, mask.color & 255, mask.opacity, mask.blur];
  let full = false, dragging = false;
  const margins = [d.style.marginLeft, d.style.marginTop];

  function measure() {
    if (!d.getClientRects().length) return;
    // Keep the authored coordinate and motion translate intact. Resolve the
    // unit after var() substitution, then shift only the percentage axes.
    const style = d.computedStyleMap?.();
    for (const [i, prop] of ["left", "top"].entries()) {
      const axis = i ? "marginTop" : "marginLeft";
      const raw = String(style?.get(prop) ?? d.style[prop]).replace(
        /var\((--[\w-]+)(?:,\s*([^)]*))?\)/g,
        (_, key, fallback) => getComputedStyle(d).getPropertyValue(key) || fallback || "");
      const pct = raw.match(/(-?\d+(?:\.\d+)?)%/);
      const anchor = pct ? Number(pct[1]) * (i ? $("stage").clientHeight : $("stage").clientWidth) / 100 : 0;
      const shift = Math.floor((i ? d.offsetHeight : d.offsetWidth) / 2) + anchor - Math.trunc(anchor);
      const value = !dragging && pct
        ? "calc(" + (margins[i] || "0px") + " - " + shift + "px)" : margins[i];
      if (d.style[axis] !== value) d.style[axis] = value;
    }
    full = d.offsetLeft <= 0 && d.offsetTop <= 0 &&
      d.offsetWidth + d.offsetLeft >= $("stage").clientWidth &&
      d.offsetHeight + d.offsetTop >= $("stage").clientHeight;
  }

  function paint([r,g,b,a,blur]) {
    shield.style.backgroundColor = "rgba(" + [r,g,b,a/255].join(",") + ")";
    shield.style.backdropFilter = blur ? "blur(" + blur + "px)" : "none";
  }
  function fade(now, leaving) {
    const to = target.slice();
    if (full || leaving) to[3] = to[4] = 0;
    const from = owner.maskValue?.slice() ?? [0,0,0,0,0];
    if (!from[3]) from.splice(0,3,...to.slice(0,3));
    if (!to[3]) to.splice(0,3,...from.slice(0,3));
    const duration = full || to.every((v,i)=>v===from[i]) ? 0 : 120;
    owner.maskMotion = time => {
      const t = duration ? Math.min(1, Math.max(0,(time-now)/duration)) : 1;
      const p = t*t*(3-2*t);
      owner.maskValue = from.map((v,i)=>Math.round(v+(to[i]-v)*p));
      paint(owner.maskValue);
      if (t === 1) {
        owner.maskMotion = null;
        if (leaving) {
          shield.hidden = true;
          owner.modal = null;
        }
      }
    };
    owner.maskMotion(now);
    owner.schedule();
    return duration;
  }
  function enter(now) {
    PreviewSwipes.cancel();
    PreviewTouch.cancel();
    owner.closeDropdown?.();
    if (owner.modal && owner.modal !== d) {
      owner.modal.style.setProperty("z-index","2","important");
      owner.modal.popupMask.shield.hidden = true;
    }
    owner.modal = d;
    d.style.setProperty("z-index","4","important");
    shield.hidden = false;
    // Measure the final box synchronously, before the browser paints.
    d.style.display = state.inline;
    measure();
    if (state.occupies === false) d.style.setProperty("display","none","important");
    return fade(now,false);
  }
  function leave(now) {
    if (owner.modal === d) fade(now,true);
  }
  function sync() {
    if (!d.isConnected) return;
    const previous = full;
    measure();
    if (!owner) {
      d.style.setProperty("z-index","4","important");
      shield.hidden = full || d.hasAttribute("data-tree-hidden");
      paint(target);
    } else if (owner.modal === d) {
      if (previous !== full && state.target) fade(performance.now(),false);
      shield.hidden = full && state.target && !owner.active.has(state);
    } else shield.hidden = true;
  }
  const resize = new ResizeObserver(sync);
  resize.observe(d);
  d.widgetDispose = () => resize.disconnect();
  d.popupMask = {sync, shield, enter, leave, detachAnchor(){ dragging = true; }};
  if (owner && mask.close) bindDraftGesture(shield, draft, {Mask:1, maskClose:true}, d);
  else shield.onpointerdown = e => e.stopPropagation();
  sync();
}
// Match native Grid's content tracks and the default fixed_slots_layout
// minima. CSS distributes remaining space without a resize pass on the host.
const slotResize = new ResizeObserver(entries => {
  const hosts = new Set(entries.map(entry => entry.target.parentElement));
  for (const host of hosts) host?.syncSlotTracks?.();
});
function mountSlotTracks(host, attrs, adaptiveSlots) {
  const axes = [];
  for (const axis of ["columns","rows"]) {
    const horizontal = axis === "columns";
    const adaptive = horizontal ? adaptiveSlots >>> 8 : adaptiveSlots & 255;
    if (!adaptive && !attrs["data-flex-explicit-"+axis]) continue;
    const prop = "grid-template-"+axis;
    const spec = host.style.getPropertyValue(prop);
    const repeat = /^repeat\((\d+),\s*(\S+)\)$/.exec(spec);
    const tracks = repeat ? Array(Number(repeat[1])).fill(repeat[2]) : spec.split(/\s+/);
    // A naked CSS fr track has an intrinsic minimum. LVGL permits zero.
    const css = tracks.map(t => t.endsWith("fr") ? "minmax(0,"+t+")" : t);
    if (!adaptive && !tracks.includes("auto")) {
      if (css.some((t,i) => t !== tracks[i])) host.style.setProperty(prop,css.join(" "),"important");
      continue;
    }
    axes.push({horizontal,adaptive,prop,tracks,css,items:[]});
  }
  if (!axes.length) return;
  for (const d of host.children) {
    if (!d.dataset.widget || d.style.position === "absolute" || d.dataset.emptyLabel) continue;
    const cell = LayoutEditor.readCell(d);
    for (const axis of axes) {
      const index = (axis.horizontal ? cell.col : cell.row) - 1;
      if ((axis.horizontal ? cell.cols : cell.rows) !== 1 || !axis.tracks[index]) continue;
      if (!axis.adaptive && axis.tracks[index] !== "auto") continue;
      axis.items.push({d,index});
      slotResize.observe(d, {box:"border-box"});
    }
  }
  host.syncSlotTracks = () => {
    if (!host.isConnected || !host.getClientRects().length) return;
    for (const axis of axes) {
      const {horizontal,adaptive,prop,tracks,css,items} = axis;
      const sizes = Array(tracks.length).fill(0);
      for (const {d,index} of items) {
        const s = getComputedStyle(d);
        if (s.display === "none" || s.position === "absolute") continue;
        if (adaptive && (horizontal ? s.justifySelf : s.alignSelf) === "stretch") continue;
        // Explicit auto uses LV_GRID_CONTENT, which excludes margins.
        const margin = !adaptive ? 0 : horizontal
          ? parseFloat(s.marginLeft) + parseFloat(s.marginRight)
          : parseFloat(s.marginTop) + parseFloat(s.marginBottom);
        sizes[index] = Math.max(sizes[index], (horizontal ? d.offsetWidth : d.offsetHeight) + margin);
      }
      const next = css.map((t,i) => adaptive ? "minmax("+sizes[i]+"px,1fr)" :
        t === "auto" ? sizes[i]+"px" : t).join(" ");
      if (next !== axis.last) {
        host.style.setProperty(prop,next,"important");
        axis.last = next;
      }
    }
  };
  variableSurfaces.set(host, host.syncSlotTracks);
  host.syncSlotTracks();
}
// LVGL starts a new Flex track at a specified child. CSS Flex has no equivalent
// break flag, so distribute children into one native flex line per named slot.
// Widgets stay direct children of the host for CSS, guides and drag capture.
function mountFlexSlots(host, direction) {
  const { rows, columns } = host.flexSlots;
  const horizontal = direction.startsWith("row");
  const perLine = horizontal ? columns : rows;
  if (!perLine) return;
  const shadow = host.attachShadow({ mode: "open" });
  // Absolute children and the editor's resize handle stay outside the tracks.
  el("slot", shadow);
  const tracks = el("section", shadow);
  tracks.style.cssText =
    "display:flex;flex:1 1 auto;align-self:stretch;min-width:0;min-height:0;gap:inherit";
  tracks.style.flexDirection = horizontal ? "column" : "row";
  const children = Array.from(host.children).filter(child => child.dataset.widget);
  if (direction.endsWith("-reverse")) children.reverse();
  function syncTrackStyles() {
    const style = getComputedStyle(host);
    tracks.style.justifyContent = style.alignContent;
    for (const line of tracks.children) {
      line.style.justifyContent = style.justifyContent;
      line.style.alignItems = style.alignItems;
    }
  }
  variableSurfaces.set(host, syncTrackStyles);
  let queued = false;
  function distribute() {
    queued = false;
    if (!host.isConnected) return;
    let used = 0;
    for (const child of children) {
      if (child.style.position !== "relative" || child.style.display === "none") continue;
      const index = Math.floor(used++ / perLine);
      if (index === tracks.childElementCount) {
        const line = el("slot", tracks);
        line.name = "track-" + index;
        line.style.cssText = "display:flex;flex:none;gap:inherit";
        line.style.flexDirection = horizontal ? "row" : "column";
      }
      const name = tracks.children[index].name;
      if (child.slot !== name) child.slot = name;
    }
    while (tracks.childElementCount > Math.ceil(used / perLine)) tracks.lastElementChild.remove();
    syncTrackStyles();
  }
  host.queueSlots = () => {
    if (queued) return;
    queued = true;
    queueMicrotask(distribute);
  };
  distribute();
}
function mount(data,delta=null) {
  const modalID=editingPopup();
  if(live||mountedEdit?.modalID!==modalID)delta=null;
  // Structural CSS selectors may affect adapters outside the changed subtree.
  if(delta?.changed.size && /:(?:has|empty|only-|first-|last-|nth-)|[+~]/i.test((data.sheet??doc.css).replace(/\{[^{}]*\}/g,"")))delta=null;
  if(!delta){
  mountedEdit=null;
  if (!live && root.querySelector("[data-guide]")) editOffsets=canvasOffsets();
  textResize.disconnect();
  movingText.disconnect();
  layoutResize.disconnect();
  slotResize.disconnect();
  fitResize.disconnect();
  for(const d of root.querySelectorAll("[data-widget]"))d.widgetDispose?.();
  fitSurfaces.clear();
  variableSurfaces.clear();
  fitPending.clear();
  previewBoxes.clear();
  for (const span of root.querySelectorAll('span[data-mode^="scroll"]'))
    textSurfaces.get(span.parentElement)?.motion?.cancel();
  Movies.reset();
  resourceManifest = data.resources || {};
  inspectorAssets(doc.resources||"").manifest=resourceManifest;
  if (!live) $("fields").refreshResources?.(resourceManifest);
  root.replaceChildren();
  const init=el("style",root,"*{transition-duration:0s!important;transition-delay:0s!important}");
  queueMicrotask(()=>{
    // Commit the first measured size before enabling live transitions.
    if(live)for(const d of fitPending)if(d.isConnected && /\b(width|height)\b/.test(getComputedStyle(d).transitionProperty)){
      fitPending.delete(d);
      fitSurfaces.get(d)?.();
    }
    void $("stage").offsetWidth;
    init.remove();
  });
  el(
    "style",
    root,
    "div{box-sizing:border-box;overflow:hidden;position:absolute;overflow-anchor:none}" +
      Array.from(widgetAdapters.values(), a=>a.css || "").join("") +
      '[data-svg-tint]::before{content:"";position:absolute;inset:0;pointer-events:none;border-radius:inherit;background-color:var(--hmi-icon-color);mask:var(--hmi-icon-mask) center / 100% 100% no-repeat}' +
      '[data-still-layer]::before{content:"";position:absolute;inset:0;pointer-events:none;border-radius:inherit;background:var(--hmi-still-url) var(--hmi-still-pos) / var(--hmi-still-fit) no-repeat}' +
      '[data-svg-tint]::before,[data-still-layer]::before,[data-asset]>canvas{opacity:var(--hmi-image-alpha,1)}' +
      "div[data-scroll-axes]>div{flex-shrink:0}" +
      "div[data-scroll-axes]{scrollbar-width:none!important}div[data-scroll-axes]::-webkit-scrollbar{display:none!important}" +
      'div[data-guide]::after{content:"";position:absolute;inset:0;pointer-events:none;border-radius:inherit;outline:1px dashed #b4d9ff88;outline-offset:-2px;z-index:1}' +
      'div[data-guide="focus"]::after{outline:3px solid #59f4df;outline-offset:-2px}' +
      "span[data-mode]{position:relative;display:block;white-space:pre;line-height:normal;pointer-events:none}" +
      'span[data-mode="wrap"],span[data-mode="dots"]{white-space:pre-wrap;overflow-wrap:anywhere}' +
      'span[data-mode="dots"]{line-height:1.2;overflow:hidden;display:-webkit-box;-webkit-box-orient:vertical}' +
      'span[data-mode^="scroll"]{width:max-content;min-width:100%}' +
      "span[data-repeat]::after{position:absolute;content:attr(data-repeat);left:calc(100% + 24px);top:0;width:100%}" +
      'span[data-repeat][data-axis="Y"]::after{left:0;top:calc(100% + 24px)}' +
      (data.sheet??doc.css).replaceAll(":root", ":host") +
      (live ? ":host,:host *{-webkit-user-select:none!important;user-select:none!important}" +
        ":host :is(input,textarea,[contenteditable=true]){-webkit-user-select:text!important;user-select:text!important}" +
        ":host img{-webkit-user-drag:none}" : "") +
      // Native CSS moves the preview. Direct manipulation on the editing
      // canvas must never chase the pointer or animate a template refresh.
      (live ? "" : "div[data-guide]{transition-duration:0s!important;transition-delay:0s!important}") +
      "div[data-tree-hidden],div[data-tree-hidden] *{visibility:hidden!important;pointer-events:none!important}",
  );
  $("stage").style.cssText = "";
  resize();
  variables(data.variables);
  }
  const index = new Map(entries().map((x) => [x.n.id, x.n]));
  const errors = [];
  const freshIDs=new Set();
  function draw(n, parent, flow) {
    if (!live && n.popup && n.id !== modalID) return;
    if(n.type==="toast") {
      if(live) preview.toast=mountToast(preview,n);
      return;
    }
    if(n.type==="softkeyboard") {
      if(live) preview.inputs.mount(n);
      return;
    }
    const source = index.get(n.id),
      r = data.visible[n.id],
      o = n.options;
    if (r?.error) errors.push(n.id + " " + r.error);
    const d = el("div", parent);
    freshIDs.add(n.id);
    d.id = n.id;
    d.className = n.class || "";
    if (n.attrs?.["data-gesture"]) d.dataset.gesture=n.attrs["data-gesture"];
    if (n.attrs?.["data-widget"]) d.dataset.widget = n.attrs["data-widget"];
    if (!live) {
      d.gridNames=n.attrs?.["data-grid-areas"];
      d.fixedGrid=n.attrs?.["data-grid-fixed"]==="1";
      if (n.attrs?.["data-flex-fixed"]) d.fixedFlex = {
        direction: n.attrs["data-flex-fixed"],
        rows: Number(n.attrs["data-flex-rows"]) || 0,
        columns: Number(n.attrs["data-flex-columns"]) || 0,
      };
    }
    if (n.attrs?.["data-entity"]) d.dataset.entity = n.attrs["data-entity"];
    const fields = kinds.get(n.type)?.fields;
    if (n.type!=="textarea" && fields?.some((f) => f.property === "text")) {
      const span = el("span", d);
      const modes = fields.find((f) => f.property === "long_mode")?.choices;
      const mode = (span.dataset.mode = modes?.[0] || "wrap");
      const label=n.type==="label" && !(o[0]&4);
      textSurfaces.set(d, { span, modes, mode, legacy:mode, label });
      if(label){
        textResize.observe(d);
        textResize.observe(span);
      }
    }
    d.style.cssText = n.style || "";
    const emptyLabel = n.attrs?.["data-internal-label"] === "empty";
    if (emptyLabel) {
      parent.emptyLabel = d;
      d.dataset.emptyLabel = "";
      d.style.pointerEvents = "none";
      d.style.fontSize ||= "16px";
      flow = false;
      if(fitSurfaces.has(parent)) fitWatch(parent,d);
    }
    // Runtime visibility belongs to live preview. Tree hiding remains independent.
    if (!live && !emptyLabel && getComputedStyle(d).display === "none")
      d.style.setProperty("display", "block", "important");
    if (kinds.get(n.type)?.children) {
      const style = getComputedStyle(d);
      if ([style.overflowX, style.overflowY].some((v) => v === "auto" || v === "scroll"))
        d.dataset.scrollAxes = "";
    }
    if (flow && d.style.position === "absolute") d.style.setProperty("grid-area","auto","important");
    else if (flow && d.style.gridColumn && d.style.gridRow) {
      // Keep the compiler's physical spans, including partial placements
      // resolved from global !important rules, in both the editor and preview.
      for (const key of ["grid-column","grid-row"]) d.style.setProperty(key,d.style.getPropertyValue(key),"important");
    }
    flow = flow && d.style.position !== "absolute";
    d.style.position = flow ? "relative" : "absolute";
    if (flow) {
      d.style.left = "";
      d.style.top = "";
      d.style.flexShrink = "0";
    }
    // Each root forms a stacking context. Compiled sibling order already includes z.
    if (parent === root) {
      const layer = o[0] & 1 ? "top" : o[0] & (1 << 13) ? "bottom" : "main";
      d.dataset.layer = layer;
      d.style.setProperty("z-index", { bottom: "0", main: "1", top: "2" }[layer], "important");
    }
    for (const [i, key] of ["left", "top", "width", "height"].entries()) {
      if (o[0] & (8 << i)) {
        let px = o[15 + 2 * i];
        d.style[key] =
          "calc(" +
          o[14 + 2 * i] +
          "% " +
          (px < 0 ? "-" : "+") +
          " " +
          Math.abs(px) +
          "px)";
      }
      if (i >= 2 && o[0] & (1 << (i - 1))) d.style[key] = "max-content";
    }
    const grid = flow && getComputedStyle(parent).display==="grid";
    if(flow && !grid) {
      // Native flex-grow splits free space by weight, ignoring authored size.
      const syncBasis=()=>{d.style.flexBasis=Number(getComputedStyle(d).flexGrow)>0?"0px":"auto";};
      d.syncBasis=syncBasis;
      syncBasis();
    }
    let fit = o[0] & 6;
    if (grid) {
      // Stretch owns the entire span. Do not let a later image load or
      // intrinsic-size measurement replace it with a single content size.
      for (const [axis,align,bit] of [["width","justifySelf",2],["height","alignSelf",4]]) {
        if (d.style[align] !== "stretch") continue;
        d.style.setProperty(axis,"auto","important");
        fit &= ~bit;
      }
      if (fit !== (o[0] & 6)) {
        const options = o.slice();
        options[0] = (o[0] & ~6) | fit;
        n = {...n, options};
      }
    }
    if (d.dataset.widget === "image") d.dataset.autoSize = String(fit);
    if (parent !== root && (grid || !flow || parent.flexSlots)) {
      const props = ["left","top","width","height"].map(k=>d.style[k]);
      if (!flow || props.some(v=>v.includes("%"))) {
        if (!previewBoxes.has(parent)) {
          previewBoxes.set(parent,[]);
          layoutResize.observe(parent);
        }
        previewBoxes.get(parent).push({el:d,props,absolute:!flow});
        if (!flow) for (const value of props.slice(0,2)) {
          const key=value.match(/^var\((--hmi-js-(?:sheet-)?\d+)\)$/)?.[1];
          if (key) (d.coordinateKeys??=new Set()).add(key);
        }
      }
    }
    if (source) d.dataset.uid = source.uid;
    if (!live && source && treeView.nodes.has(source.uid)) {
      d.editFlow=flow;
      d.dataset.guide = "idle";
      d.style.cursor = "move";
      d.style.touchAction = "none";
      d.onpointerdown = (e) => drag(e, source, d, flow, false);
    }
    const adapter=widgetAdapters.get(kinds.get(n.type)?.preview);
    if(adapter)d.widgetUpdate=adapter.mount(d,n,source,data);
    if(live){
      StyleMotion.watch(d);
      if(n.partStyles?.some(s=>/transition|animation/.test(s.style)))for(const child of d.querySelectorAll('[style*="transition"],[style*="animation"]'))StyleMotion.watch(child);
    }
    if (live && !emptyLabel) {
      preview.add(n, d, parent);
      if(!adapter?.handlesGestures)d.cancelGesture=bindDraftGesture(d, data.draft, data.interactions?.[n.id]);
    }
    const childMode=getComputedStyle(d).display;
    const slots=childMode==="flex" && kinds.get(n.type)?.children ? o[0]>>>16 : 0;
    if (slots) d.flexSlots = {rows:slots & 255,columns:slots >>> 8};
    const children=n.children || [];
    for (const child of children)draw(child,d,childMode==="flex" || childMode==="grid");
    if(childMode==="flex" && kinds.get(n.type)?.children){
      // LVGL reverse traverses the child list backwards from the same origin.
      // CSS reverse changes the main-axis origin as well.
      const dir=getComputedStyle(d).flexDirection;
      if(dir.endsWith("-reverse")){
        d.layoutDirection=dir;
        d.style.setProperty("flex-direction",dir.split("-")[0],"important");
        for (const [i,child] of Array.from(d.children).entries())
          if(child.dataset.widget && child.style.position==="relative")child.style.order=String(-i);
      }
      if (slots) mountFlexSlots(d,dir);
    }
    syncBoxSizes(d);
    if (n.attrs?.["data-flex-fixed"]) mountSlotTracks(d, n.attrs, o[0] >>> 16);
    if(kinds.get(n.type)?.children && fit && !["grid","flex"].includes(getComputedStyle(d).display))
      fitAbsolute(d,fit);
    if (live && fit) StyleMotion.intrinsic(d);
    if (n.popup) attachPopupMask(d, n.popup, data.draft);
    if (d.hasAttribute("data-scroll-axes") || n.buttonmatrix?.scroll_y)
      mountScrollbars(d);
  }
  if(live) {
    preview.inputs=new InputPreview(preview);
    if (liveOffsets.size) preview.onShown=()=>{
      if (liveOffsets.size) restoreOffsets(liveOffsets);
    };
  }
  if(!delta)for (const n of data.nodes || []) draw(n, root, false);
  if (live) {
    // A global rule can have a dynamic value of none at mount. Keep the
    // matching nodes subscribed even before their first active preset.
    for(const sheet of root.styleSheets)for(const rule of sheet.cssRules){
      if(!rule.style?.animation?.includes("var("))continue;
      const selector=rule.selectorText.replace(/:(?:active|hover|focus-visible|focus|disabled)\b/g,"");
      for(const node of root.querySelectorAll(selector || "[data-widget]"))
        if(node.dataset.widget)StyleMotion.watch(node,true);
    }
    return;
  }
  if(delta) {
    const changed=delta.changed;
    for(const el of root.querySelectorAll("[data-uid]"))if(manualGeometry.has(el))changed.add(el.id);
    const visible=n=>n.type!=="softkeyboard"&&n.type!=="toast"&&(!n.popup||n.id===modalID);
    const offsets=new Map();
    // A slot or intrinsic-size observer holds references to its immediate
    // children. Propagate replacements through nested observers bottom-up.
    function invalidateTracks(nodes){
      for(const n of nodes||[]){
        invalidateTracks(n.children);
        if(!n.children?.some(c=>changed.has(c.id)))continue;
        const d=root.getElementById(n.id);
        if(d && (d.flexSlots||d.fixedFlex||d.layoutDirection||fitSurfaces.has(d)||(n.options[0]&6)))changed.add(n.id);
      }
    }
    invalidateTracks(data.nodes);
    function reconcile(parent,old,nodes,flow){
      const prev=new Map((old||[]).filter(visible).map(n=>[n.id,n]));
      const list=(nodes||[]).filter(visible);
      const pending=new Map(list.map(n=>[n.id,n]));
      for(const [id,o] of prev){
        const n=pending.get(id),d=root.getElementById(id);
        if(!d)continue;
        // Slot observers and intrinsic measurements capture their child list.
        const tracks=d.flexSlots||d.fixedFlex||d.layoutDirection||fitSurfaces.has(d)||(o.options[0]&6);
        const directChange=tracks && (o.children?.length!==n?.children?.length ||
          n?.children?.some((c,i)=>c.id!==o.children?.[i]?.id));
        if(!n||changed.has(id)||directChange){
          for(const el of [d,...d.querySelectorAll("[data-uid]")])
            if(el.scrollLeft||el.scrollTop)offsets.set(el.dataset.uid,[el.scrollLeft,el.scrollTop]);
          if(previewBoxes.has(parent))previewBoxes.set(parent,previewBoxes.get(parent).filter(x=>x.el!==d));
          disposeEdit(d);
          prev.delete(id);
        }
      }
      let anchor=parent===root?root.querySelector("style"):null;
      for(const n of list){
        const o=prev.get(n.id);
        if(!o)draw(n,parent,flow);
        const d=root.getElementById(n.id);
        if(o && (o.children?.length || n.children?.length)){
          const mode=getComputedStyle(d).display;
          reconcile(d,o.children,n.children,mode==="flex"||mode==="grid");
        }
        let before=anchor?anchor.nextElementSibling:parent.firstElementChild;
        if(before && before===parent.resizeHandle)before=before.nextElementSibling;
        if(before!==d)parent.insertBefore(d,before);
        anchor=d;
      }
      if(parent!==root&&list.some(n=>freshIDs.has(n.id)))syncBoxSizes(parent);
    }
    reconcile(root,mountedEdit.frame.nodes,data.nodes,false);
    editOffsets=offsets;
    errors.length=0;
    for(const [id,r] of Object.entries(data.visible))if(r.error&&root.getElementById(id))errors.push(id+" "+r.error);
  }
  syncGuide();
  treeView.sync(root, doc);
  const bindingErrors = delta?mountedEdit.bindingErrors:new Map();
  if(delta){
    const patch=Object.create(null);
    for(const key of bindingErrors.keys())if(!Object.hasOwn(data.resolved,key)||freshIDs.has(key.split("/")[0]))bindingErrors.delete(key);
    for(const [key,v] of Object.entries(data.resolved))
      if(freshIDs.has(key.split("/")[0])||Object.hasOwn(delta.resolved,key))patch[key]=v;
    applyBindings(patch,bindingErrors);
  }else applyBindings(data.resolved, bindingErrors);
  restoreOffsets(editOffsets);
  LayoutEditor.refresh();
  mountedEdit={frame:data,doc,modalID,popupMode,bindingErrors,token:seq};
  errors.push(...bindingErrors.values());
  if(!errors.length && savedToken===seq)return;
  status(
    errors.join(" · ") ||
      "转译通过 · " + index.size + " 个元素 · 拖动定位，右下角调整大小",
    !!errors.length,
  );
}
$("stage").onpointerdown = () => {
  if (!live) choose();
};
$("preview").onclick = () => {
  if (live) exitPreview(); else startPreview();
  live = !live;
  $("previewReset").hidden = !live;
  $("previewTheme").hidden = !live;
  $("screenInfo").hidden = live;
  $("sceneCapacity").hidden = live;
  $("visMode").hidden = !live;
  $("visMode").value = "auto";
  $("preview").textContent = live ? "退出预览" : "▷ 预览";
  update();
};
const modal = document.querySelector("dialog");
let resourceManifest = {},
  assetOwner,
  newId;
const assetUrl = (a) => "/api/editor/resources/" + a.hash;
const fontFaces = new Map();
function fontName(a) {
  const family = "hmi_" + a.hash;
  if (!fontFaces.has(family)) {
    const face = new FontFace(family, "url(" + assetUrl(a) + ")", {weight:"1 1000"});
    document.fonts.add(face);
    fontFaces.set(family, face);
    face.load().catch(() => status("浏览器无法加载所选字体", true));
  }
  return family;
}
function applyBindings(updates, errors) {
  StyleMotion.refresh();
  const stylesChanged=new Set(), coordinateHosts=new Set();
  for (const [target, result] of Object.entries(updates || {})) {
    const [id, prop, item] = target.split("/"),
      d = root.getElementById(id);
    if (!d) continue;
    const template=/^--hmi-js-(?:sheet-)?\d+$/.test(prop);
    if (result.error) {
      if (prop === "animation_enabled" || prop === "animation_playing")
          item ? d.widgetUpdate?.(item,prop,false,errors,target) : Movies.configure(d, prop.slice(10), false);
      d.widgetFallback?.(item,prop,result.value,errors,target);
      errors.set(target, id + " · " + prop + " · " + result.error);
      // Animation bindings explicitly fall back to none. Keep the error
      // visible but stop the old animation while waiting for recovery.
      if (!prop.startsWith("anim_image") && !(template && result.value==="none")) continue;
    } else errors.delete(target);
    const v = result.value,
      a = resourceManifest[v];
    if (template) {
      if(item && d.widgetUpdate?.(item,prop,v,errors,target))continue;
      if(d.style.getPropertyValue(prop)!==v){
        d.style.setProperty(prop,v);
        stylesChanged.add(d);
        if (d.coordinateKeys?.has(prop)) coordinateHosts.add(d.parentElement);
      }
      continue;
    }
    if (!item && (prop === "show_scrollbar" || prop.endsWith(":scrollbar:default"))) {
      d.updateScrollbar?.(prop.split(":")[0], v);
      continue;
    }
    if (!item && (prop === "disabled" || prop === "action_disabled")) {
      if (prop === "disabled") d.boundDisabled = !!v;
      else d.actionDisabled = !!v;
      const off = !!(d.boundDisabled || d.actionDisabled);
      if (off !== !!d.disabled) PreviewSwipes.cancel(d);
      if (off) d.cancelGesture?.();
      d.disabled = off;
      d.dataset.disabled = String(off);
      if (d.tintRules || d.imageLoops) updateIconStyles(d);
      d.setAttribute("aria-disabled", String(off));
      d.widgetUpdate?.(item,"disabled",off,errors,target);
      if (textSurfaces.has(d)) labelFlow(d,textSurfaces.get(d));
      continue;
    }
    if (d.widgetUpdate?.(item,prop,v,errors,target)) continue;
    if (/^(image_tint|anim_image)(:main:|$)/.test(prop)) {
      const state = prop.split(":")[2] || "default";
      const rules = prop.startsWith("anim_image") ? (d.imageLoops ??= {}) : (d.tintRules ??= {});
      rules[state] = v;
      if (live && state !== "default" && !d.iconEvents) {
        d.iconEvents = true;
        for (const type of ["pointerenter","pointerleave","pointerdown","pointerup","pointercancel","focus","blur"])
          d.addEventListener(type,()=>requestAnimationFrame(()=>updateIconStyles(d)));
      }
      updateIconStyles(d);
      continue;
    }
    if(flowProperty.test(prop)){
      const item=textSurfaces.get(d);
      if(!item)continue;
      const [name,,state="default"]=prop.split(":");
      if(!item.rules){
        item.rules={};
        if(live)for(const type of ["pointerenter","pointerleave","pointerdown","pointerup","pointercancel","focus","blur"])
          d.addEventListener(type,()=>requestAnimationFrame(()=>labelFlow(d,item)));
      }
      (item.rules[state]??={})[name]=v;
      labelFlow(d,item);
    } else if (prop === "text" || prop === "long_mode") {
      const item = textSurfaces.get(d);
      if (!item) continue;
      if (prop === "text") {
        TextCarousel.set(item.span,String(v));
        if (item.span.hasAttribute("data-repeat"))
          item.span.dataset.repeat = TextCarousel.current(item.span,String(v));
      } else {
        item.legacy=item.modes[v];
        labelFlow(d,item);
      }
    } else if (prop === "value" || prop === "checked" || prop === "disabled") {
      d.dataset[prop] = String(v);
      if(prop==="disabled" && textSurfaces.has(d))labelFlow(d,textSurfaces.get(d));
    } else if (prop.startsWith("animation_")) {
      Movies.configure(d, prop.slice(10), v);
    } else if (prop === "image_fit") {
      d.dataset.fit = ["contain", "cover", "100% 100%", "auto", "scale-down"][
        v
      ];
      Movies.refreshVector(d);
    } else if (prop === "image_position") {
      d.dataset.pos = Math.floor(v / 101) + "% " + (v % 101) + "%";
      Movies.refreshVector(d);
    } else if (prop === "font_resource" && a?.kind === "font") {
      d.style.fontFamily = [
        a,
        ...(a.fallback || []).map((k) => resourceManifest[k]),
      ]
        .map(fontName)
        .join(",");
    } else if (prop === "bg_resource" && v === "none") {
      delete d.dataset.asset;
      Movies.vector(d,null);
    } else if (prop === "bg_resource" && a?.kind === "image") {
      const url = assetUrl(a);
      if (d.dataset.autoSize & 2) d.style.width = a.width + "px";
      if (d.dataset.autoSize & 4) d.style.height = a.height + "px";
      d.dataset.asset = url;
      if (Movies.vector(d,a)) continue;
      if (a.movie) {
        Movies.attach(d, url);
        continue;
      }
      const img = new Image();
      img.onload = () => {
        if (d.dataset.asset !== url) return;
        Movies.still(d,img,url,()=>{
          const fit =
            d.dataset.fit === "scale-down"
              ? img.width > d.offsetWidth || img.height > d.offsetHeight
                ? "contain"
                : "auto"
              : d.dataset.fit || "contain";
          StyleMotion.still(d,"url("+url+")",fit,d.dataset.pos);
        });
      };
      img.onerror = () => status("图片加载失败 " + v, true);
      img.src = url;
    } else errors.set(target, id + " 的资源 ID 无效或类型不匹配");
  }
  for(const host of coordinateHosts) syncBoxSizes(host);
  for(const d of stylesChanged){
    // A bound alignment can change without resizing either box.
    if(textSurfaces.get(d)?.label)layoutText(d);
    d.syncBasis?.();
    syncBoxSizes(d);
    d.popupMask?.sync();
    variableSurfaces.get(d)?.();
    d.parentElement?.syncSlotTracks?.();
    if(fitSurfaces.has(d))queueFit(d);
    if(d.coordinateKeys && fitSurfaces.has(d.parentElement))queueFit(d.parentElement);
  }
}
setupKeyboardEditor();
setupToastEditor();
const resourceTabs = CodeEditor.tabs($("assetYaml"), false),
  cssTabs = CodeEditor.tabs($("sheet"), true);
$("assetYaml").addEventListener("tabchange", () =>
  showAssets(resourceManifest),
);
function openAssets(owner) {
  assetOwner = owner;
  newId = "";
  $("assetForm").reset();
  resourceTabs.open(doc.resourceTabs, doc.resources || "resources: {}\n");
  $("assetDialog").showModal();
  showAssets(resourceManifest);
}
function showAssets(manifest) {
  $("assetError").textContent = "";
  $("assetList").replaceChildren();
  try {
    const items = Y.load(CodeEditor.textOf($("assetYaml")))?.resources || {};
    for (const [id, item] of Object.entries(items)) {
      const row = el("div", $("assetList"));
      el("b", row, id);
      el("span", row, item.path);
      const a = manifest?.[id];
      if (a?.movie) Movies.preview(el("img", row), assetUrl(a));
      else if (a?.kind === "image") el("img", row).src = assetUrl(a);
      else if (a?.kind === "model_3d")
        el("small", row, "三维模型 · " + a.model.views.length + " 视角 · " + (a.model.devices?.length || 0) + " 设备");
      else if (a?.kind === "font")
        el("span", row, "Aa 中文 26°").style.fontFamily = fontName(a);
      else el("small", row, "待校验");
    }
  } catch (e) {
    $("assetError").textContent = e.message;
  }
}
$("assets").onclick = () => openAssets(null);
$("assetYaml").oninput = () => showAssets(null);
$("assetCancel").onclick = () => $("assetDialog").close();
$("assetForm").onsubmit = (e) => {
  e.preventDefault();
  try {
    const spec = Y.load(CodeEditor.textOf($("assetYaml"))) || { resources: {} };
    const id = $("assetId").value.trim();
    if (Object.hasOwn(spec.resources, id)) throw Error("资源 ID 重复");
    spec.resources = {
      ...spec.resources,
      [id]: { path: $("assetPath").value.trim() },
    };
    $("assetYaml").value = Y.dump(spec);
    $("assetYaml").refreshCode();
    newId = id;
    $("assetForm").reset();
    showAssets(null);
  } catch (e) {
    $("assetError").textContent = e.message;
  }
};
async function checkAssets(apply) {
  const resources = CodeEditor.textOf($("assetYaml")),
    draft = structuredClone(doc);
  $("assetError").textContent = "正在校验…";
  try {
    const compiled = resourceTabs.read();
    const result = await api("styles/preview", "POST", {
      revision,
      layout: { ...draft, ...compiled },
    });
    if (
      !$("assetDialog").open ||
      CodeEditor.textOf($("assetYaml")) !== resources ||
      JSON.stringify(compiled) !== JSON.stringify(resourceTabs.read())
    )
      return;
    showAssets(result.resources);
    const counts = new Map();
    for (const [key, r] of Object.entries(result.resolved || {})) {
      if (key.endsWith("_resource"))
        counts.set(r.value, (counts.get(r.value) || 0) + 1);
    }
    for (const {n} of entries()) {
      const src=cfg(n).src;
      if(result.resources?.[src]?.kind==="model_3d") counts.set(src,(counts.get(src)||0)+1);
    }
    for (const row of $("assetList").children) {
      const name = row.firstChild.textContent;
      row.children[1].textContent += " · 当前引用 " + (counts.get(name) || 0);
    }
    if (!apply) {
      $("assetError").textContent = "校验通过";
      return;
    }
    const a = result.resources?.[newId];
    change(() => {
      if (assetOwner && a) {
        const adapter=widgetAdapters.get(kinds.get(assetOwner.type)?.preview);
        if(adapter?.acceptAsset){
          if(adapter.acceptAsset(assetOwner,newId,a)===false)throw Error("已取消切换资源");
        }
        else if(a.kind!=="model_3d")patch(assetOwner, { [a.kind === "font" ? "font" : "src"]: newId });
      }
      Object.assign(doc, compiled);
      inspectorAssets(doc.resources||"").manifest=result.resources||{};
    });
    $("assetDialog").close();
  } catch (e) {
    $("assetError").textContent = e.message;
  }
}
$("assetCheck").onclick = () => checkAssets(false);
$("assetApply").onclick = () => checkAssets(true);
const autoDialog = $("automationDialog");
const autoTabs = CodeEditor.tabs($("automationYaml"), false, true);
$("automationExample").onclick = () => autoTabs.example("条件执行链", `automations:
  - id: backlight_menu_example
    entity: panel.backlight
    trigger_on_initial_state: true
    action_mode: restart
    on_value:
      - if:
          condition:
            and:
              - entity: panel.backlight
                state: "on"
              - not: {variable: --navi-current, value: home}
          then:
            - action: set-css-variable
              variable: --setting-menu-current
              value: about
            - delay: 300ms
            - condition: {template: '[[[ return entity?.state === "on"; ]]]'}
            - action: set-css-variable
              variable: --navi-current
              value: home
          else:
            - stop: 跳过菜单初始化
`);
function automationYaml(data) {
  const rules = {};
  for (const key of ["automations", "interval", "computed"])
    if (data[key]?.length) rules[key] = data[key];
  if (Object.keys(rules).length) return Y.dump(rules);
  return data.source || "automations: []\ninterval: []\ncomputed: []\n";
}
$("automation").onclick = async () => {
  $("automation").disabled = true;
  controls();
  try {
    const data = await api("automation");
    $("automationImportNotice").hidden = true;
    $("automationError").textContent = "";
    autoTabs.open(data.tabs, automationYaml(data));
    autoDialog.showModal();
  } catch (e) {
    status(e.message, true);
  } finally {
    $("automation").disabled = false;
    controls();
  }
};
$("automationCancel").onclick = () => autoDialog.close();
autoDialog.oncancel = (e) => {
  if ($("automationSave").disabled) e.preventDefault();
};
$("automationSave").onclick = async () => {
  try {
    const config = autoTabs.read();
    autoDialog.inert = true;
    $("automationSave").disabled = true;
    await api("automation", "PUT", config);
    autoDialog.close();
    status("自动化已保存并启用");
    update();
  } catch (e) {
    $("automationError").textContent = e.message;
  } finally {
    autoDialog.inert = false;
    $("automationSave").disabled = false;
  }
};
const importDialog = $("importDialog"), importFile = $("importFile"),
  importLayout = $("importLayout"), importAutomation = $("importAutomation"), importGestures = $("importGestures"),
  importApply = $("importApply");
let backup, checkingImport = false;
function importOptions() {
  importApply.disabled = !backup || !(importLayout.checked || importAutomation.checked || importGestures.checked);
}
importLayout.onchange = importAutomation.onchange = importGestures.onchange = importOptions;
$("import").onclick = () => {
  if (busy || live || $("automation").disabled || $("gestures").disabled) return;
  backup = null;
  importFile.value = "";
  importLayout.checked = true;
  importAutomation.checked = importGestures.checked = false;
  importGestures.disabled=true;
  $("importSummary").textContent = $("importError").textContent = "";
  importOptions();
  importDialog.showModal();
};
$("importCancel").onclick = () => importDialog.close();
importDialog.oncancel = e => { if (checkingImport) e.preventDefault(); };
importDialog.onclose = () => { backup = null; };
importFile.onchange = async () => {
  const file = importFile.files[0];
  backup = null;
  importGestures.checked=false;
  importGestures.disabled=true;
  importOptions();
  $("importSummary").textContent = $("importError").textContent = "";
  if (!file) return;
  try {
    if (file.size > 32 * 1024 * 1024) throw Error("配置文件超过 32 MiB");
    const data = JSON.parse(await file.text());
    if (!importDialog.open || file !== importFile.files[0]) return;
    if (data?.version !== 1 || data.layout?.version !== 4 ||
        !Array.isArray(data.layout.children) || typeof data.layout.css !== "string" ||
        !Array.isArray(data.layout.popups ?? []))
      throw Error("需要编辑器导出的 v1 JSON 备份，包含 v4 布局");
    $("importSummary").textContent = [
      Number.isSafeInteger(data.baseRevision) ? "备份 r" + data.baseRevision : "备份",
      data.layout.children.length + " 个根控件",
      (data.layout.popups?.length || 0) + " 个弹窗",
      (data.automation?.tabs?.length || 0) + " 个自动化标签",
      (data.gestures?.tabs?.length || 0) + " 个手势标签",
      JSON.stringify(doc) !== saved ? "当前有未保存的修改" : "当前 r" + revision,
    ].join(" · ");
    importGestures.disabled = !data.gestures;
    importGestures.checked = false;
    backup = data;
    importOptions();
  } catch (e) {
    if (file === importFile.files[0])
      $("importError").textContent = e instanceof SyntaxError ? "JSON 格式错误，请检查备份文件" : e.message;
  }
};
function importedScripts(data) {
  if (!data || typeof data !== "object" || Array.isArray(data) ||
      !["source","tabs","automations","interval","computed"].some(k => Object.hasOwn(data, k)) ||
      (data.source != null && typeof data.source !== "string") ||
      ["automations","interval","computed"].some(k => data[k] != null && !Array.isArray(data[k])))
    throw Error("备份中的自动化配置缺失或格式错误");
  const tabs = data.tabs ?? [{name:"基础自动化", text:automationYaml(data)}];
  if (!Array.isArray(tabs) || !tabs.length ||
      tabs.some(t => typeof t?.name !== "string" || typeof t.text !== "string"))
    throw Error("自动化标签格式错误");
  return {tabs};
}
function readableLayout(layout) {
  for (const {n} of [...entries(layout), ...entries({children: layout.popups})]) {
    if (n.yaml) n.yaml = Y.readable(n.yaml);
  }
  return layout;
}
importApply.onclick = async () => {
  if (!backup || checkingImport) return;
  checkingImport = importDialog.inert = true;
  $("importError").textContent = "正在校验配置…";
  try {
    const scripts = importAutomation.checked ? importedScripts(backup.automation) : null;
    const gestures = importGestures.checked ? backup.gestures : null;
    if (gestures) await api("gestures/validate", "POST", gestures);
    const layout = importLayout.checked ? backup.layout : null;
    if (scripts) await api("automation/validate", "POST", scripts);
    // Validate against this device's catalog. A backup's revision is informational only.
    if (layout) {
      readableLayout(layout);
      if (new Blob([JSON.stringify(layout)]).size > 4 * 1024 * 1024)
        throw Error("布局源文件超过 4 MiB");
      await api("styles/preview", "POST", {revision, layout});
    }
    if (scripts) autoTabs.open(scripts.tabs, "");
    if (layout) {
      change(() => {
        doc = layout;
        selected = previousLocation = undefined;
        popupMode = false;
        tabSelection.clear();
        previewSession = {};
        previewOverride = "";
        liveOffsets.clear();
      });
    }
    importDialog.close();
    if (gestures) {
      const open = () => PreviewSwipes.edit(gestures,true);
      if (scripts) autoDialog.addEventListener("close",open,{once:true});
      else open();
    }
    if (scripts) {
      $("automationError").textContent = "";
      $("automationImportNotice").hidden = false;
      autoDialog.showModal();
    }
  } catch (e) {
    $("importError").textContent = e.message;
  } finally {
    checkingImport = importDialog.inert = false;
  }
};
$("export").onclick = async () => {
  $("export").disabled = true;
  try {
    const layout = structuredClone(doc),
      baseRevision = revision;
    const [automation,gestures] = await Promise.all([api("automation"),api("gestures")]);
    const blob = new Blob(
      [
        JSON.stringify(
          { version: 1, baseRevision, layout, automation, gestures },
          null,
          2,
        ) + "\n",
      ],
      { type: "application/json" },
    );
    const a = el("a", document.body);
    const url = URL.createObjectURL(blob);
    a.href = url;
    a.download = (deviceHeader.dataset.deviceId || "rock3c-hmi") + "-r" + baseRevision + ".json";
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(url), 30000);
    status("已导出当前布局草稿和已保存的自动化，资源仅含配置");
  } catch (e) {
    status(e.message, true);
  } finally {
    $("export").disabled = false;
  }
};
$("css").onclick = () => {
  cssTabs.open(doc.cssTabs, doc.css);
  modal.showModal();
};
$("cancel").onclick = () => modal.close();
$("apply").onclick = () => {
  try {
    const compiled = cssTabs.read();
    change(() => Object.assign(doc, compiled));
  } catch (e) {
    $("sheet").focus();
    return;
  }
  modal.close();
};
$("save").onclick = async () => {
  const invalid = $("fields").querySelector(":invalid");
  if (invalid) {
    invalid.reportValidity();
    return;
  }
  if (!doc || busy) return;
  busy = true;
  controls();
  const sent = JSON.stringify(doc), saveSequence=seq;
  try {
    const res = await api("layout", "PUT", { revision, layout: doc });
    saved = sent;
    savedToken=saveSequence;
    revision = res.revision;
    status("已保存 r" + revision + "，可在概览查看面板状态");
  } catch (e) {
    status(e.message, true);
  } finally {
    busy = false;
    controls();
  }
};
window.onbeforeunload = (e) => {
  if (doc && JSON.stringify(doc) !== saved) {
    e.preventDefault();
    e.returnValue = true;
  }
};
document.onkeydown = (e) => {
  if (WidgetClipboard.shortcut(e)) return;
  if ((e.ctrlKey || e.metaKey) && e.key === "s") {
    e.preventDefault();
    if (importDialog.open) return;
    if ($("toastDialog").open) { $("toastApply").click(); }
    else if ($("keyDialog").open) { $("keyApply").click(); }
    else if ($("gesturesDialog").open) { $("gesturesSave").click(); }
    else if (autoDialog.open) {
      $("automationSave").click();
    } else if (!modal.open && !$("assetDialog").open) {
      document.activeElement.blur();
      $("save").click();
    }
  }
};
async function start() {
  document.querySelector("main").inert = document.querySelector(
    "header",
  ).inert = true;
  const [project, catalog] = await Promise.all([
    api("layout"),
    api("editor/widgets"),
  ]);
  kinds = new Map(catalog.map((k) => [k.type, k]));
  const picker = $("widgetType");
  picker.replaceChildren();
  popupKind = catalog.find(k => k.global_popup);
  for (const k of catalog) if (!k.global_popup) el("option", picker, k.label).value = k.type;
  picker.hidden = catalog.length < 2;
  revision = project.revision;
  if (project.layout.version === 4) readableLayout(project.layout);
  saved = JSON.stringify(project.layout);
  if (
    project.layout.version !== 4 &&
    !confirm("当前为旧版布局。新建空白草稿？保存将替换原布局。")
  ) {
    location.href = "/";
    return;
  }
  doc =
    project.layout.version === 4
      ? project.layout
      : { version: 4, css: "", children: [] };
  treeView.restore();
  document.querySelector("main").inert = document.querySelector(
    "header",
  ).inert = false;
  update();
}
start().catch((e) => status(e.message, true));
