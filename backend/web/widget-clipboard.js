"use strict";

// Kept in this editor tab only. Never put the layout (which can include
// service arguments) on the system clipboard or in browser storage.
const WidgetClipboard = (() => {
  let clip, lastPaste;
  const button = id => document.getElementById(id);
  const copyButton = button("copyTree"), pasteButton = button("pasteTree"),
    hint = button("clipboardHint");

  function capture(n) {
    const item = treeView.nodes.get(n.uid);
    const node = structuredClone(n);
    const size = root.getElementById(n.id);
    const cell = size?.parentElement && size.style.position !== "absolute" && getComputedStyle(size.parentElement).display === "grid"
      ? LayoutEditor.readCell(size) : {};
    return {
      node, count: 1 + entries(node).length, depth: item.height,
      popup: !!item.kind?.global_popup, parent: item.parent.n.uid,
      width: size?.offsetWidth, height: size?.offsetHeight,
      cols: cell.cols || 1, rows: cell.rows || 1,
    };
  }

  function target(cur) {
    if (clip.popup) return popupMode ? popupRoot : null;
    // Consecutive pastes are siblings. Explicitly selecting the new node
    // again allows nesting a copy inside it.
    if (cur && (cur.n.uid === lastPaste || cur.n.uid === clip.node.uid)) return cur.p;
    return insertionParent(cur);
  }

  function refresh(cur) {
    copyButton.disabled = live || !cur;
    $("copy").disabled = live || !cur;
    const dest = clip && target(cur);
    const reason = live ? "退出预览后可粘贴" : !clip ? "先复制控件"
      : !dest ? "请切换到弹窗层粘贴整个弹窗"
      : dest === popupRoot && !clip.popup ? "请先创建或选中一个弹窗" : "";
    pasteButton.disabled = !!reason;
    pasteButton.title = reason || "粘贴到 " + (dest.id || (popupMode ? "弹窗层" : "根层")) + "（Ctrl+V）";
    hint.textContent = clip ? clip.count + " 项 · " + clip.node.id : "可跨层粘贴";
    hint.title = clip ? hint.textContent + " · " + pasteButton.title : "复制后可切换容器树和弹窗层";
  }

  function copy() {
    const cur = current();
    if (!cur || live) return;
    clip = capture(cur.n);
    lastPaste = undefined;
    refresh(cur);
    status("已复制 " + clip.node.id + "，共 " + clip.count + " 项。选择目标后按 Ctrl+V 粘贴");
  }

  // Reserve every ID first so forward references and self-references resolve
  // identically, including after the original was removed from the draft.
  function instantiate(source, depth) {
    const node = structuredClone(source.node);
    const nodes = [node, ...entries(node).map(x => x.n)];
    const existing = entries();
    if (existing.length + nodes.length > 2048) throw Error("粘贴后会超过 2048 个元素");
    const used = new Set(existing.map(x => x.n.id)), next = new Map(), ids = new Map();
    for (const n of nodes) used.add(n.id);
    const groups = new Map(), pages = new Set();
    let budget = 2048 - existing.length - nodes.length;
    // Legacy component instances share definitions. Only their expanded
    // addresses change, never the component definition or its local IDs.
    function expanded(list, oldScope, newScope, level) {
      if (!list) throw Error("找不到组件定义");
      for (const child of list) {
        if (level > 16 || --budget < 0) throw Error("展开组件后超出层级或控件数量限制");
        const old = oldScope + child.id, id = newScope + child.id;
        if (used.has(id)) throw Error("展开组件后 ID 冲突 · " + id);
        ids.set(old,id);
        used.add(id);
        if (child.type === "component")
          expanded(doc.components?.[child.ref], old+"__", id+"__", level+1);
        else if (child.children) expanded(child.children,oldScope,newScope,level+1);
      }
    }
    const levels = new Map([[node,depth+1]]);
    for (const n of nodes) {
      if (!n.id || ids.has(n.id)) throw Error("复制范围内的控件 ID 为空或重复");
      const c = readConfig(n);
      if (c.visibilityMode === "exclusive") pages.add(c.visibilityGroup);
      const identity = fresh(n.type, used, next);
      if (c.page_group) groups.set(c.page_group, identity.id);
      ids.set(n.id, identity.id);
      for (const child of n.children || []) levels.set(child,levels.get(n)+1);
      if (n.type === "component")
        expanded(doc.components?.[n.ref],n.id+"__",identity.id+"__",levels.get(n)+1);
      Object.assign(n, identity);
    }
    // A navigation group can have only one matrix owner. A matrix copied
    // without any of its pages stays usable as a regular checked matrix.
    if (groups.size) {
      const reserved = new Set(existing.map(x => readConfig(x.n).visibilityGroup));
      for (const [name,id] of groups) {
        if (!pages.has(name)) { groups.set(name,null); continue; }
        let group = id, i = 1;
        while (reserved.has(group)) group = id + "_" + i++;
        groups.set(name, group);
        reserved.add(group);
      }
    }
    for (const n of nodes) {
      if (!n.yaml) continue;
      try {
        n.yaml = remapWidgetReferences(n.yaml, ids, groups);
      } catch (e) {
        throw Error(n.id + " · 请检查源控件 YAML · " + e.message);
      }
    }
    return node;
  }

  function place(node, source, p, parent, mode, same) {
    if (source.popup || ["component","group"].includes(node.type)) return;
    const c = cfg(node);
    if (!isRoot(p) && layerOf(c) !== "main") patch(node, {layer:"", top:""});
    if (mode !== "absolute") {
      if (same && LayoutEditor.absolute(node)) return;
      if (LayoutEditor.full(p)) return false;
      if (LayoutEditor.absolute(node)) setPlacement(node, {x:"",y:""});
      const host = layoutHost(p);
      let slot;
      if (root.getElementById(host.id)?.fixedFlex) {
        slot = LayoutEditor.firstFixedSlot(host, source.cols, source.rows);
        if (!slot) throw Error(host.id + " · 没有足够的连续空槽");
      }
      LayoutEditor.cellPatch(node,slot);
    } else if (!same) {
      // Keep percentages, expressions and intentional partial overflow. Only
      // bring fully off-screen numeric positions back inside a smaller parent.
      const style = LayoutEditor.style(node);
      const size = {width:source.width, height:source.height};
      const changes = {};
      const host = isRoot(p) ? $("stage") : root.getElementById(p.id);
      if (!host?.clientWidth || !host.clientHeight) return;
      for (const [key,prop,limit,length] of [["x","left",host.clientWidth,size.width],
                                            ["y","top",host.clientHeight,size.height]]) {
        const value = style[prop] ?? c[key];
        if (!/^-?\d+(?:px)?$/.test(value)) continue;
        const v = parseInt(value,10);
        if (v >= limit || v < 0 && v + (length || 0) <= 0)
          changes[key] = treePlacement(parent,{...size,[key]:v})[key];
      }
      if (Object.keys(changes).length) setPlacement(node,changes);
    }
  }

  function insert(source, p, index) {
    if (live || !source) return;
    try {
      if (!p) throw Error("整个弹窗只能粘贴到弹窗层");
      if (p === popupRoot && !source.popup) throw Error("请先创建或选中一个弹窗");
      const parent = isRoot(p) ? treeView.root : treeView.nodes.get(p.uid);
      if (!parent || !acceptsChildren(p)) throw Error("请选择能接收子控件的容器");
      if (parent.depth + source.depth > 16) throw Error("粘贴后会超过 16 层嵌套");
      if (!isRoot(p) && readConfig(source.node).action_role)
        throw Error("带导航用途的控件只能粘贴到根层");
      const node = instantiate(source, parent.depth);
      const mode = parentMode(p);
      // The layout overlay reads occupied cells from the mounted draft. A
      // rapid second paste must not reuse the previous frame's free cell.
      if (mode !== "absolute" && (!canSelectMounted() || mountedEdit.token !== seq))
        throw Error("目标布局正在更新，请稍后粘贴");
      if (place(node, source, p, parent, mode, source.parent === p.uid) === false) return;
      change(() => {
        if (mode !== "absolute") LayoutEditor.pinSlots(layoutHost(p));
        const children = p.children ??= [];
        children.splice(index ?? children.length, 0, node);
        if (mode !== "absolute") LayoutEditor.syncOrder(p);
        selected = node.uid;
        lastPaste = source === clip ? selected : undefined;
        treeView.expand(parent);
      });
      treeView.nodes.get(selected)?.select?.scrollIntoView({block:"nearest"});
    } catch (e) {
      status(e.message, true);
    }
  }
  function paste() {
    if (clip) insert(clip, target(current()));
  }
  copyButton.onclick = copy;
  pasteButton.onclick = paste;
  function shortcut(e) {
    if (!doc || live || canvasDrag || treeView.source || e.defaultPrevented || e.isComposing ||
        !(e.ctrlKey || e.metaKey) || e.shiftKey || e.altKey || document.querySelector("dialog[open]")) return;
    const key = e.key.toLowerCase();
    if (key !== "c" && key !== "v") return;
    if (e.composedPath().some(t => t.isContentEditable || t.matches?.("input,textarea,select"))) return;
    if (key === "v" ? !clip : !selected || !window.getSelection()?.isCollapsed) return;
    e.preventDefault();
    if (!e.repeat) (key === "c" ? copy : paste)();
    return true;
  }
  return {
    refresh, shortcut,
    retarget() { lastPaste = undefined; },
    duplicate(n,p,index) { insert(capture(n),p,index); },
  };
})();
