"use strict";

// Editor-only state is keyed by UID, independent of editable IDs and YAML.
class ContainerTree {
  hidden = new Set();
  folded = new Set();
  nodes = new Map();
  icons = {
    popup: "M2 5h20v14H2z M6 9h12v8H6z M6 12h12",
    box: "M3 4h18v16H3z M3 9h18 M9 9v11",
    line: "M2 17L8 6L15 15L22 4",
    roller: "M5 3h14 M3 9h18v6H3z M5 21h14 M9 12h6",
    dropdown: "M3 3h18v7H3z M6 6.5h5 M15 5l2 2 2-2 M5 14h14 M5 18h14 M5 22h14",
    model_3d: "M12 2 2.7 7v10L12 22l9.3-5V7L12 2Zm0 10L3 7m9 5 9-5m-9 5v10M7 4.7l9.3 4.9v4.6",
    line_chart: "M3 3v18h18 M6 15l5-6 4 4 6-9",
    switch: "M8 5h8a7 7 0 0 1 0 14H8A7 7 0 0 1 8 5z M16 9a3 3 0 1 0 0 6a3 3 0 0 0 0-6z",
    label: "M4 7V4h16v3 M12 4v16 M8 20h8",
    textarea:"M2 6h20v12H2z M6 9v6 M10 12h8",
    pinpad:"M5 3h14v18H5z M8 7h8 M8 11h1m2 0h1m2 0h1 M8 15h1m2 0h1m2 0h1",
    buttonmatrix: "M3 3h8v8H3z M13 3h8v8h-8z M3 13h8v8H3z M13 13h8v8h-8z",
    dynamic_buttonmatrix: "M3 4h18v4H3z M3 10h18v4H3z M3 16h18v4H3z",
    button: "M5 6h14a3 3 0 0 1 3 3v6a3 3 0 0 1-3 3H5a3 3 0 0 1-3-3V9a3 3 0 0 1 3-3z M8 12h8",
    image: "M3 4h18v16H3z M3 16l5-5 5 5 3-3 5 5 M16 8a1.5 1.5 0 1 0 0.01 0",
    group: "M3 6h7l2 3h9v11H3z",
    component: "M12 2l9 5v10l-9 5-9-5V7z M3 7l9 5 9-5 M12 12v10",
    eye: "M2 12Q12 -2 22 12Q12 26 2 12z M15 12a3 3 0 1 1-6 0 3 3 0 1 1 6 0",
    off: "M3 3l18 18 M9 6Q16 3 22 12l-3 4 M15 18Q8 21 2 12l3-4 M9 10a3 3 0 0 0 5 4",
    chevron: "M9 5l7 7-7 7",
  };
  constructor(nav, config) {
    this.nav = nav;
    this.config = config;
    this.bindDrag();
  }
  restore() {
    const valid = this.config.allUIDs();
    for (const key of ["folded", "hidden"]) {
      try {
        const values = JSON.parse(localStorage.getItem("hmi.tree." + key) || "[]");
        if (!Array.isArray(values)) continue;
        this[key] = new Set(values.filter(uid => valid.has(uid)));
        if (this[key].size !== values.length) this.remember(key);
      } catch {}
    }
  }
  // Build once per search session, including descendants omitted by paint().
  searchIndex(doc) {
    const index = [];
    const visit = (children, popup, path) => {
      for (const n of children || []) {
        const label = this.nodes.get(n.uid)?.label ?? String(this.config.read(n).name || n.id);
        index.push({n, popup, path, label, id: n.id.toLowerCase(), name: label.toLowerCase()});
        visit(n.children, popup, path + " › " + label);
      }
    };
    visit(doc.children, false, "容器树");
    visit(doc.popups, true, "弹窗层");
    return index;
  }
  bindSearch(input, panel, list, status, getDoc, getKind, locate) {
    let index, results = [], active = -1;
    const close = () => {
      panel.hidden = true;
      input.setAttribute("aria-expanded", "false");
      input.removeAttribute("aria-activedescendant");
      list.replaceChildren();
      results = [];
      active = -1;
      index = null;
    };
    const activate = (i, scroll = true) => {
      const row = list.children[i];
      if (!row || i === active) return;
      list.children[active]?.setAttribute("aria-selected", "false");
      active = i;
      row.setAttribute("aria-selected", "true");
      input.setAttribute("aria-activedescendant", row.id);
      if (scroll) row.scrollIntoView({block: "nearest"});
    };
    const select = (item) => {
      close();
      locate(item.popup, item.n);
    };
    const appendBatch = () => {
      const start = list.children.length;
      const end = Math.min(start + 40, results.length);
      for (let i = start; i < end; i++) {
        const item = results[i], {n, label, path} = item;
        const row = document.createElement("div");
        row.id = list.id + "-" + i;
        row.setAttribute("role", "option");
        row.setAttribute("aria-selected", "false");
        row.setAttribute("aria-posinset", i + 1);
        row.setAttribute("aria-setsize", results.length);
        row.title = path + " › " + label + " · " + n.id;
        const title = document.createElement("span");
        title.textContent = label;
        row.append(this.widgetIcon(n, getKind(n.type)), title);
        if (label !== n.id) {
          const id = document.createElement("small");
          id.textContent = n.id;
          row.append(id);
        }
        const parent = document.createElement("small");
        parent.textContent = path;
        row.append(parent);
        row.onmousemove = () => activate(i, false);
        row.onclick = () => select(item);
        list.append(row);
      }
    };
    const search = () => {
      const query = input.value.trim().toLowerCase();
      if (!query) return close();
      index ??= this.searchIndex(getDoc());
      const exact = [], prefix = [], partial = [];
      for (const item of index) {
        const {id, name} = item;
        if (id === query) exact.unshift(item);
        else if (name === query) exact.push(item);
        else if (id.startsWith(query) || name.startsWith(query)) prefix.push(item);
        else if (id.includes(query) || name.includes(query)) partial.push(item);
      }
      results = exact.concat(prefix, partial);
      active = -1;
      list.replaceChildren();
      list.scrollTop = 0;
      input.removeAttribute("aria-activedescendant");
      status.textContent = results.length ? results.length + " 个匹配 · ↑↓ 选择，回车定位" : "未找到匹配的控件";
      panel.hidden = false;
      input.setAttribute("aria-expanded", "true");
      appendBatch();
      activate(0, false);
    };
    list.onscroll = () => {
      if (list.scrollTop + list.clientHeight >= list.scrollHeight - 100) appendBatch();
    };
    // Keep the combobox focused until the option's click (including touch taps).
    panel.onmousedown = e => e.preventDefault();
    input.oninput = input.onfocus = search;
    input.onblur = close;
    input.onkeydown = e => {
      if (e.isComposing || e.keyCode === 229) return;
      if (e.key === "Escape") {
        e.preventDefault();
        input.value = "";
        close();
      } else if (active >= 0 && e.key === "Enter") {
        e.preventDefault();
        select(results[active]);
      } else if (active >= 0 && ["ArrowUp", "ArrowDown"].includes(e.key)) {
        e.preventDefault();
        const next = active + (e.key === "ArrowDown" ? 1 : -1);
        if (next === list.children.length) appendBatch();
        activate(next);
      }
    };
  }
  bindDrag() {
    const nav = this.nav;
    nav.ondragstart = (e) => {
      const row = e.target.closest(".tree-item");
      if (!row || this.live) return e.preventDefault();
      this.source = this.nodes.get(row.dataset.uid);
      e.dataTransfer.effectAllowed = "move";
      e.dataTransfer.setData("text/plain", this.source.n.id);
      nav.classList.add("tree-dragging");
    };
    nav.ondragover = (e) => {
      if (!this.source) return;
      const plan = this.plan(e);
      this.highlight(plan);
      if (!plan) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
    };
    nav.ondragleave = (e) => {
      if (!nav.contains(e.relatedTarget)) this.highlight();
    };
    nav.ondragend = () => this.finish();
    nav.ondrop = (e) => {
      if (!this.source) return;
      e.preventDefault();
      const plan = this.plan(e),
        source = this.source;
      this.finish();
      if (plan) this.config.move(source, plan);
    };
  }
  finish() {
    this.highlight();
    this.source = null;
    this.nav.classList.remove("tree-dragging");
  }
  highlight(plan) {
    if (this.mark && this.mark !== plan?.element) delete this.mark.dataset.drop;
    this.mark = plan?.element;
    if (plan) this.mark.dataset.drop = plan.place;
  }
  acceptsParent(src, parent) {
    if (!src || !parent || (parent !== this.root && src.locked)) return false;
    if (!!src.kind?.global_popup !== (parent === this.root && !!this.config.popupMode())) return false;
    if (parent.depth + src.height > 16 || !this.config.accepts(parent.n))
      return false;
    for (let p = parent; p; p = p.parent) if (p === src) return false;
    return true;
  }
  expand(parent) {
    let changed = false;
    for (let p = parent; p && p !== this.root; p = p.parent)
      if (this.folded.delete(p.n.uid)) changed = true;
    if (changed) this.remember("folded");
  }
  plan(e) {
    const row = e.target.closest(".tree-row");
    const other = row ? this.nodes.get(row.dataset.uid) : null;
    const src = this.source;
    if (src === other) return;
    let place = "inside",
      parent = this.root;
    if (other) {
      const rect = row.getBoundingClientRect();
      const fraction = (e.clientY - rect.top) / rect.height;
      const slot = other.parent.flow && !e.altKey;
      if (!this.config.accepts(other.n) || slot)
        place = fraction < 0.5 ? "before" : "after";
      else if (fraction < 0.25) place = "before";
      else if (fraction > 0.75) place = "after";
      parent = place === "inside" ? other : other.parent;
    }
    if (!this.acceptsParent(src, parent)) return;
    let index =
      place === "inside"
        ? parent.n.children?.length || 0
        : other.index + Number(place === "after");
    if (parent === src.parent) {
      if (src.index < index) index--;
      if (index === src.index) return;
    }
    return {
      parent,
      index,
      place,
      element: row || this.nav.querySelector(".tree-root-drop"),
    };
  }
  remember(key) {
    try {
      localStorage.setItem("hmi.tree." + key, JSON.stringify([...this[key]]));
    } catch {}
  }
  widgetIcon(n, kind) {
    return this.svg(kind?.global_popup ? "popup" : kind?.preview || kind?.widget || n.type);
  }
  svg(name) {
    const ns = "http://www.w3.org/2000/svg",
      svg = document.createElementNS(ns, "svg"),
      path = document.createElementNS(ns, "path");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("aria-hidden", "true");
    path.setAttribute("d", this.icons[name] || this.icons.component);
    svg.append(path);
    return svg;
  }
  render(doc, selected, kinds, live, reveal = false) {
    this.finish();
    const previous=this.nodes;
    this.nodes=new Map();
    const switched = this.popupMode !== this.config.popupMode();
    this.popupMode = this.config.popupMode();
    this.root = { n: doc, depth: 0, height: 0 };
    this.live = live;
    const collect = (parent) => {
      for (const [index, n] of (parent.n.children || []).entries()) {
        const c = this.config.read(n);
        const layer = kinds.get(n.type)?.global_popup ? "top" : this.config.layerOf(c);
        const old=previous.get(n.uid);
        const item = Object.assign(old?.n===n?old:{}, {
          n,
          index,
          parent,
          depth: parent.depth + 1,
          height: 1,
          label: String(c.name || n.id),
          kind: kinds.get(n.type),
          layer,
          locked: layer !== "main" || !!c.action_role,
          flow: n.type === "group" ? parent.flow : !!kinds.get(n.type)?.children && this.config.layoutMode(c, n) !== "absolute",
        });
        this.nodes.set(n.uid, item);
        collect(item);
        parent.height = Math.max(parent.height, item.height + 1);
      }
    };
    collect(this.root);
    if (reveal || (!switched && selected !== this.selected))
      this.expand(this.nodes.get(selected)?.parent);
    this.selected = selected;
    this.paint();
  }
  paint() {
    let cursor=this.nav.firstChild;
    const place=row=>{
      if(row===cursor)cursor=cursor.nextSibling;
      else this.nav.insertBefore(row,cursor);
    };
    const button = (row, cls, title) => {
      const b = document.createElement("button");
      b.className = cls;
      b.title = title;
      b.setAttribute("aria-label", title);
      row.append(b);
      return b;
    };
    for (const item of this.nodes.values()) {
      const { n, parent, label, kind, layer, depth } = item;
      const ancestorHidden = !!parent.hidden;
      item.hidden = !this.live && (ancestorHidden || this.hidden.has(n.uid));
      item.collapsed = parent.collapsed || this.folded.has(parent.n.uid);
      if (item.collapsed) continue;
      const folded=this.folded.has(n.uid);
      const abs=!this.live && parent.flow && kind && this.config.absolute?.(n);
      const key=JSON.stringify([n.id,n.type,label,layer,depth,!!n.children?.length,folded,item.hidden,!!ancestorHidden,!!abs,this.live]);
      if(item.rowKey===key){
        const active=n.uid===this.selected;
        if(item.active!==active){
          item.select.classList.toggle("active",active);
          item.select.setAttribute("aria-pressed",String(active));
          item.active=active;
        }
        place(item.row);
        continue;
      }
      const row = document.createElement("div");
      if(item.row && item.row===cursor){
        cursor.replaceWith(row);
        cursor=row;
      }
      item.row=row;
      item.rowKey=key;
      row.className = "tree-row";
      row.dataset.uid = n.uid;
      row.dataset.id = n.id;
      row.style.setProperty("--indent", (depth - 1) * 15 + "px");
      row.classList.toggle("tree-muted", item.hidden);
      if (n.children?.length) {
        const fold = button(
          row,
          "tree-fold",
          (folded ? "展开 " : "折叠 ") + label,
        );
        fold.setAttribute("aria-expanded", String(!folded));
        fold.append(this.svg("chevron"));
        fold.onclick = () => {
          if (!this.folded.delete(n.uid)) this.folded.add(n.uid);
          this.remember("folded");
          this.paint();
          item.fold.focus({ preventScroll: true });
        };
        item.fold = fold;
      } else row.append(document.createElement("span"));
      const type =
        kind?.label || { group: "分组", component: "组件" }[n.type] || n.type;
      const select = button(
        row,
        "tree-item",
        label + " · " + type + " · " + n.id,
      );
      select.dataset.uid = n.uid;
      item.select=select;
      item.active=n.uid===this.selected;
      select.draggable = !this.live;
      select.classList.toggle("active", n.uid === this.selected);
      select.setAttribute("aria-pressed", String(n.uid === this.selected));
      const name = document.createElement("span");
      name.textContent = (layer === "top" ? "↑ " : layer === "bottom" ? "↓ " : "") + label;
      select.append(this.widgetIcon(n, kind), name);
      if (abs) {
        const badge=document.createElement("small");
        badge.className="absolute-badge";
        badge.textContent="绝对";
        badge.title="已脱离自动排布";
        select.append(badge);
      }
      select.onclick = () => this.config.choose(n);
      if (!this.live) {
        const eye = button(
          row,
          "tree-eye",
          ancestorHidden
            ? "上级容器已隐藏"
            : (item.hidden ? "在画布显示 " : "在画布隐藏 ") + label,
        );
        eye.disabled = ancestorHidden;
        eye.setAttribute("aria-pressed", String(item.hidden));
        eye.append(this.svg(item.hidden ? "off" : "eye"));
        eye.onclick = () => {
          if (!this.hidden.delete(n.uid)) this.hidden.add(n.uid);
          this.remember("hidden");
          this.paint();
          this.config.sync();
          item.eye.focus({ preventScroll: true });
        };
        item.eye = eye;
      }
      place(row);
    }
    if (!this.nodes.size) {
      const empty = document.createElement("p");
      empty.textContent = this.config.popupMode() ? "还没有弹窗。点击「＋ 弹窗」创建。" : "还没有容器。点击上方按钮开始。";
      place(empty);
    }
    const end = this.end ??= document.createElement("p");
    end.className = "tree-root-drop";
    end.textContent = this.config.popupMode() ? "移到弹窗层末尾" : "移到根层末尾";
    place(end);
    while(cursor){const next=cursor.nextSibling;cursor.remove();cursor=next}
  }
  sync(canvas, layout) {
    if (this.live) return;
    // The sidebar indexes only its active tab. The popup canvas also mounts
    // the main tree, including folded branches and transparent groups.
    const ids = new Set();
    const visit = (children, inherited = false, prefix = "", depth = 1) => {
      if (depth > 16) return;
      for (const n of children || []) {
        const hidden = inherited || this.hidden.has(n.uid);
        if (n.type === "component") {
          if (hidden) visit(layout.components?.[n.ref], true, prefix + n.id + "__", depth + 1);
          continue;
        }
        if (hidden && n.type !== "group") ids.add(prefix + n.id);
        if (n.children?.length) visit(n.children, hidden, prefix, depth + 1);
      }
    };
    if (this.hidden.size) {
      visit(layout.children);
      if (this.popupMode) visit(layout.popups);
    }
    for (const d of canvas.querySelectorAll("div[id]")) {
      d.toggleAttribute("data-tree-hidden", ids.has(d.id));
      d.popupMask?.sync();
      if(d.dataset.guide==="focus") d.editFocus?.(true);
    }
  }
}
