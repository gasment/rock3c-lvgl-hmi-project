"use strict";
// Keep the real textarea for IME, browser undo, accessibility and clipboard.
const CodeEditor = (() => {
  // Private-use glyphs (including MDI) are unreadable without the matching
  // font. YAML only interprets Unicode escapes inside double-quoted scalars.
  const privateUse = /\p{Co}/u;
  const iconStyles = [
    ...Object.values(jsyaml.DEFAULT_SCALAR_STYLE_RULES),
    ctx => {
      if (privateUse.test(ctx.node.value)) ctx.style = jsyaml.SCALAR_STYLE_DOUBLE_QUOTED;
    },
  ];
  function escapeIcons(text) {
    return text.replace(/\p{Co}/gu, char => {
      const cp = char.codePointAt(0);
      const hex = cp.toString(16).toUpperCase();
      return cp <= 0xffff ? "\\u" + hex.padStart(4, "0") : "\\U" + hex.padStart(8, "0");
    });
  }
  function dumpYaml(value) {
    return escapeIcons(jsyaml.dump(value, { scalarStyleRules: iconStyles }));
  }
  // Recover already saved glyphs without reformatting the rest of the source.
  // Leave literal/folded blocks (including JS), comments and existing escapes intact.
  function readableYaml(source) {
    if (!source || !privateUse.test(source)) return source;
    const parts = [];
    let pos = 0;
    try {
      for (const event of jsyaml.parseEvents(source)) {
        if (event.type !== jsyaml.EVENT_SCALAR || event.valueStart < 0) continue;
        const { style, valueStart: start, valueEnd: end } = event;
        const raw = source.slice(start, end);
        if (!privateUse.test(raw)) continue;
        if (style === jsyaml.SCALAR_STYLE_DOUBLE_QUOTED) {
          parts.push(source.slice(pos, start), escapeIcons(raw));
          pos = end;
        } else if (style === jsyaml.SCALAR_STYLE_PLAIN || style === jsyaml.SCALAR_STYLE_SINGLE_QUOTED) {
          const quoted = Number(style === jsyaml.SCALAR_STYLE_SINGLE_QUOTED);
          parts.push(source.slice(pos, start - quoted), dumpYaml(jsyaml.getScalarValue(source, event)).trimEnd());
          pos = end + quoted;
        }
      }
    } catch {
      return source;
    }
    return parts.length ? parts.join("") + source.slice(pos) : source;
  }
  const yaml = {load: jsyaml.load, dump: dumpYaml, readable: readableYaml};
  function node(tag, cls, text) {
    const e = document.createElement(tag);
    e.className = cls;
    if (text) e.textContent = text;
    return e;
  }
  // Attribute inputs accept a raw template. Full documents still require YAML scalars.
  function readValue(text) {
    const value = text.trim();
    if (!value) return "";
    if (!value.startsWith("[[[")) return jsyaml.load(text);
    if (!value.endsWith("]]]")) throw Error("JS 模板缺少结束标记 ]]]");
    return value;
  }
  function check(text, css, attribute = false) {
    if (!css) {
      try {
        if (attribute) readValue(text);
        else if (text.trim()) jsyaml.load(text);
      } catch (e) {
        if (!e.mark) return e.message;
        return (
          "第 " + ((e.mark?.line || 0) + 1) + " 行 · " + (e.reason || e.message)
        );
      }
      return "";
    }
    // JS is parsed by the backend, including nested blocks and semicolons.
    text=text.replace(/(:\s*)\[\[\[[\s\S]*?\]\]\](?=\s*(?:[;}]|!important|$))/gi,
      match=>": initial"+"\n".repeat(match.split("\n").length-1));
    let stack = [],
      line = 1,
      quote = "",
      comment = false;
    for (let i = 0; i < text.length; i++) {
      let c = text[i],
        next = text[i + 1];
      if (c === "\n") line++;
      if (comment) {
        if (c === "*" && next === "/") {
          i++;
          comment = false;
        }
        continue;
      }
      if (c === "\\") {
        i++;
        continue;
      }
      if (quote) {
        if (c === quote) quote = "";
        continue;
      }
      if (c === "/" && next === "*") {
        i++;
        comment = true;
        continue;
      }
      if (c === "'" || c === '"') {
        quote = c;
        continue;
      }
      if ("{([".includes(c)) stack.push([c, line]);
      if ("})]".includes(c) && stack.pop()?.[0] !== "{(["["})]".indexOf(c)])
        return "第 " + line + " 行 · 括号不匹配";
    }
    if (quote || comment || stack.length)
      return (
        "第 " + (stack.at(-1)?.[1] || line) + " 行 · 引号、注释或括号未闭合"
      );
    const plain = text.replace(/\/\*[\s\S]*?\*\//g, "");
    for (const m of plain.matchAll(/\{([^{}]*)\}/g)) {
      for (const decl of m[1].split(";"))
        if (decl.trim() && !/^[\w-]+\s*:\s*[\s\S]+$/.test(decl.trim()))
          return "请检查 CSS 声明 " + decl.trim().slice(0, 36);
    }
    return "";
  }
  // Work on source offsets so comments, block scalars and formatting survive folding.
  function blocks(text, nested) {
    const lines = text.split("\n"), result = [];
    const first = lines.find(l => !/^\s*(?:#.*|---|\.\.\.)?$/.test(l));
    if (!first || first.trimStart().startsWith("[[[")) return result;
    const indent = first.match(/^ */)[0].length;
    const list = /^-(?:\s|$)/.test(first.trimStart());
    let current, end = 0, offset = 0, sequence = 0;
    function finish() {
      if (current && end > current.start)
        result.push({...current, end});
      current = null;
    }
    for (const [line, raw] of lines.entries()) {
      const s = raw.trimStart(), depth = raw.length - s.length;
      if (s && depth <= indent && !(depth === indent && !list && /^-(?:\s|$)/.test(s))) {
        finish();
        const key = list ? /^-(?:\s|$)/.exec(s)
          : /^(?:"(?:\\.|[^"\\])*"|'(?:''|[^'])*'|[^#][^\n]*?):(?=\s|$)/.exec(s);
        if (depth === indent && key && !s.startsWith("#")) {
          const id = list ? "项 " + (++sequence) : key[0].slice(0,-1);
          current = {id, line, start:offset + raw.length};
        }
      }
      if (s) end = offset + raw.length;
      offset += raw.length + 1;
    }
    finish();
    if (!nested) return result;
    const ranges = [];
    for (const parent of result) {
      ranges.push(parent);
      const heading = lines[parent.line].trim();
      // Only block collections have children. Never interpret JS or scalar text as YAML.
      if (!/(?:^-\s*|:\s*)(?:&\S+\s*)?(?:#.*)?$/.test(heading) &&
          !(list && /^-\s+[^#].*?:/.test(heading))) continue;
      if (/:\s*[|>][\d+-]*\s*(?:#.*)?$/.test(heading)) continue;
      let at = parent.start+1, child, level, sequence = 0, sequenceList;
      const finishChild = () => {
        if (child && child.end > child.start) ranges.push(child);
        child = null;
      };
      for (let line=parent.line+1; at<=parent.end; line++) {
        const raw=lines[line], s=raw.trimStart(), depth=raw.length-s.length;
        const last=at+raw.length;
        at=last+1;
        if (!s) continue;
        if (s.startsWith("#")) {
          if (child && depth>level) child.end=last;
          continue;
        }
        const dash=/^-(?:\s|$)/.test(s);
        // Compact matrix rows use "- - id: a" followed by "  - id: b".
        const compact=dash && /^-\s+(?=-(?:\s|$))/.exec(s);
        if (level===undefined) {
          level=depth+(compact ? compact[0].length : 0);
          sequenceList=dash;
        }
        if (depth<=level && dash===sequenceList) {
          finishChild();
          const key=dash ? null : /^(?:"(?:\\.|[^"\\])*"|'(?:''|[^'])*'|[^#].*?):(?=\s|$)/.exec(s);
          if (dash || key) {
            const name=dash ? "项 "+(++sequence) : key[0].slice(0,-1);
            child={id:parent.id+"."+name,parent:parent.id,line,start:last,end:last};
          }
        } else if (child) child.end=last;
      }
      finishChild();
    }
    return ranges;
  }
  const foldMemory = new WeakMap();
  function folding(t, box, paint, nested) {
    const gutter = node("div","fold-gutter"), all = node("button","fold-all");
    all.type = "button";
    box.append(gutter, all);
    let full = t.value, view = full, hidden = [], ranges = [], closed = new Set();
    const expandOffset = (pos, includeEnd = false) => {
      let n = pos;
      for (const h of hidden)
        if (h.at < pos || (includeEnd && h.at === pos)) n += h.end - h.start;
      return n;
    };
    function compactOffset(pos) {
      let n = pos;
      for (const h of hidden) n -= Math.max(0, Math.min(pos,h.end)-h.start);
      return n;
    }
    function show(start, end) {
      const top = t.scrollTop, left = t.scrollLeft;
      let cursor = 0;
      view = "";
      hidden = [];
      for (const r of ranges) {
        if (r.start < cursor || !closed.has(r.id)) continue;
        view += full.slice(cursor,r.start);
        hidden.push({...r, at:view.length});
        cursor = r.end;
      }
      view += full.slice(cursor);
      if (t.value !== view) {
        t.value = view;
        t.setSelectionRange(compactOffset(start),compactOffset(end));
        t.scrollTop = top;
        t.scrollLeft = left;
      }
      paint();
    }
    function toggle(id) {
      const a = expandOffset(t.selectionStart), b = expandOffset(t.selectionEnd);
      if (id == null) closed = hidden.length ? new Set() : new Set(ranges.filter(r=>!r.parent).map(r=>r.id));
      else if (closed.has(id)) closed.delete(id);
      else closed.add(id);
      show(a,b);
      t.onfoldchange?.();
    }
    all.onclick = () => toggle(null);
    for (const el of [gutter,all]) {
      el.onmousedown = e => e.preventDefault();
      el.onclick ??= e => e.preventDefault();
      el.addEventListener("wheel", e => {
        const before = t.scrollTop;
        t.scrollTop += e.deltaY;
        if (before !== t.scrollTop) e.preventDefault();
      }, {passive:false});
    }
    function buttons() {
      gutter.replaceChildren();
      box.classList.toggle("foldable", !!ranges.length);
      all.hidden = !ranges.length;
      all.title = hidden.length ? "全部展开" : "全部折叠";
      all.setAttribute("aria-label",all.title);
      all.textContent = hidden.length ? "⊞" : "⊟";
      let skipped = 0;
      for (const r of ranges) {
        if (r.parent && closed.has(r.parent)) continue;
        const folded = closed.has(r.id);
        const b = node("button","fold-toggle",folded ? "▸" : "▾");
        b.type = "button";
        if (r.parent) b.classList.add("fold-child");
        b.title = (folded ? "展开 " : "折叠 ") + r.id;
        b.setAttribute("aria-label",b.title);
        b.setAttribute("aria-expanded",String(!folded));
        b.style.top = (13 + (r.line-skipped)*22) + "px";
        b.onclick = () => toggle(r.id);
        gutter.append(b);
        if (folded) skipped += full.slice(r.start,r.end).split("\n").length-1;
      }
    }
    function reset(owner) {
      full = view = t.value;
      ranges = blocks(full,nested);
      closed = new Set(foldMemory.get(owner));
      show(0,0);
    }
    // Edits wholly outside a fold can stay collapsed. Expand when the header
    // changes, so a rename or line join never leaves a hidden orphan block.
    function input() {
      const next = t.value;
      if (next === view) return;
      if (!hidden.length) {
        full = view = next;
        ranges = blocks(full,nested);
        paint();
        return;
      }
      let left = 0, tail = 0;
      while (left < view.length && view[left] === next[left]) left++;
      while (tail < view.length-left && tail < next.length-left &&
             view.at(-tail-1) === next.at(-tail-1)) tail++;
      const a = expandOffset(left), b = expandOffset(view.length-tail, !tail && left===0);
      const inserted = next.slice(left,next.length-tail);
      const delta = inserted.length - (b-a);
      full = full.slice(0,a)+inserted+full.slice(b);
      const keep = new Set();
      for (const h of ranges) {
        if (!closed.has(h.id)) continue;
        if (h.end <= a) keep.add(h.start);
        else if (h.start >= b) keep.add(h.start+delta);
      }
      ranges = blocks(full,nested);
      closed = new Set(ranges.filter(r=>keep.has(r.start)).map(r=>r.id));
      const caret = t.selectionEnd;
      view = next;
      show(caret + (a-left),caret + (a-left));
      t.onfoldchange?.();
    }
    t.addEventListener("input",input);
    // Expose the actual selection before an edit touches a collapsed heading.
    // This also protects block indentation and clipboard cuts across folds.
    function reveal(backward = false) {
      if (!hidden.length) return;
      const start = t.selectionStart, end = t.selectionEnd;
      const touched = hidden.filter(h => start - Number(backward) <= h.at &&
        end >= view.lastIndexOf("\n",h.at-1)+1);
      if (!touched.length) return;
      const a = expandOffset(start), b = expandOffset(end,end>start);
      for (const h of touched) {
        closed.delete(h.id);
        if (b>h.start) for (const r of ranges) if (r.parent===h.id) closed.delete(r.id);
      }
      show(a,b);
      t.onfoldchange?.();
    }
    t.addEventListener("beforeinput", e=>reveal(e.inputType==="deleteContentBackward"));
    t.addEventListener("cut",()=>reveal());
    t.addEventListener("paste",()=>reveal());
    t.addEventListener("copy",e=>{
      if (!hidden.length || !e.clipboardData || t.selectionStart===t.selectionEnd) return;
      e.clipboardData.setData("text/plain",full.slice(expandOffset(t.selectionStart),
        expandOffset(t.selectionEnd,true)));
      e.preventDefault();
    });
    t.addEventListener("keydown",e=>{
      if (hidden.length && (e.ctrlKey || e.metaKey) && e.key.toLowerCase()==="a")
        toggle(null);
      else if (["Tab","Enter","Backspace","Delete"].includes(e.key))
        reveal(e.key==="Backspace");
    });
    t.codeText = () => full;
    t.rememberFolds = owner => foldMemory.set(owner,[...closed]);
    return {reset,buttons,sync:()=>gutter.style.transform="translateY("+ -t.scrollTop+"px)"};
  }
  const textOf = t => t.codeText ? t.codeText() : t.value;
  function attach(t, { css = false, attribute = false, owner, nested = false } = {}) {
    if (t.dataset.editor) return;
    t.dataset.editor = css ? "css" : "yaml";
    t.wrap = "off";
    t.spellcheck = false;
    const box = node("div", "codebox"),
      guides = node("pre", "guides"),
      note = node("small", "lint");
    guides.setAttribute("aria-hidden", "true");
    note.setAttribute("role", "status");
    t.before(box);
    box.append(guides, t, note);
    const folds = css ? null : folding(t,box,paint,nested);
    const sync = () => {
      guides.style.transform = "translate(" + -t.scrollLeft + "px," + -t.scrollTop + "px)";
      folds?.sync();
    };
    function paint() {
      guides.replaceChildren();
      for (const line of t.value.split("\n")) {
        const row = node("div", "guide-row");
        row.style.width =
          2 * Math.floor(line.match(/^ */)[0].length / 2) + "ch";
        guides.append(row);
      }
      folds?.buttons();
      const error = check(textOf(t), css, attribute);
      note.textContent = error;
      note.hidden = !error;
      t.setAttribute("aria-invalid", String(!!error));
      sync();
    }
    t.refreshCode = folds ? folds.reset : paint;
    t.addEventListener("scroll", sync);
    if (!folds) t.addEventListener("input", paint);
    t.addEventListener("keydown", (e) => {
      if (
        e.isComposing ||
        e.ctrlKey ||
        e.metaKey ||
        e.altKey ||
        !["Tab", "Enter"].includes(e.key)
      )
        return;
      e.preventDefault();
      const a = t.selectionStart,
        b = t.selectionEnd,
        s = t.value,
        start = s.lastIndexOf("\n", a - 1) + 1,
        pre = s.slice(start, a);
      const indent = pre.match(/^ */)[0];
      if (e.key === "Enter") {
        const extra = css
          ? /\{\s*$/.test(pre)
          : /(:|[|>][-+]?|\[\[\[|\{)\s*$/.test(pre);
        const close = extra && /^[}\]]/.test(s.slice(b));
        t.setRangeText(
          "\n" + indent + (extra ? "  " : "") + (close ? "\n" + indent : ""),
          a,
          b,
          "end",
        );
        if (close) t.selectionStart = t.selectionEnd = a + 3 + indent.length;
      } else if (a === b && !e.shiftKey)
        t.setRangeText(" ".repeat(2 - ((a - start) % 2)), a, b, "end");
      else {
        const end = b > a && s[b - 1] === "\n" ? b - 1 : b;
        const block = s.slice(start, end);
        const next = block
          .split("\n")
          .map((l) => (e.shiftKey ? l.replace(/^ {1,2}/, "") : "  " + l))
          .join("\n");
        t.setRangeText(next, start, end, a === b ? "end" : "select");
      }
      t.dispatchEvent(new Event("input", { bubbles: true }));
    });
    t.refreshCode(owner);
  }
  function tabs(t, css, automation = false) {
    attach(t, { css, nested: automation });
    const wrap = node("section", "tabtools"),
      list = node("div", "tablist"),
      add = node("button", "", "＋"),
      rename = node("button", "", "重命名"),
      del = node("button", "", "删除");
    add.title = "新增标签";
    add.setAttribute("aria-label", add.title);
    wrap.append(list, add, rename, del);
    t.closest("dialog").querySelector("h3").after(wrap);
    let items = [],
      index = 0;
    function save() {
      if (items[index]) {
        items[index].text = textOf(t);
        t.rememberFolds?.(items[index]);
      }
    }
    function select(i) {
      index = i;
      t.value = items[i].text;
      t.refreshCode(items[i]);
      t.scrollTop = 0;
      list.replaceChildren();
      del.disabled = items.length === 1;
      items.forEach((x, j) => {
        const b = node("button", j === i ? "current" : "", x.name);
        b.onclick = () => {
          save();
          select(j);
        };
        b.ondblclick = () => rename.click();
        list.append(b);
      });
      list.children[i].scrollIntoView({ block: "nearest", inline: "nearest" });
      t.dispatchEvent(new Event("tabchange"));
    }
    function ask(initial) {
      const v = prompt("标签名称", initial)?.trim();
      if (!v) return;
      if (v.length > 48 || items.some((x) => x.name === v)) {
        alert("标签名称重复或超过 48 字");
        return;
      }
      return v;
    }
    add.onclick = () => {
      const name = ask("标签 " + (items.length + 1));
      if (name) {
        save();
        items.push({
          name,
          text: css ? "" : automation === "gestures" ? "gestures: []\n" : automation ? "automations: []\n" : "resources: {}\n",
        });
        select(items.length - 1);
      }
    };
    rename.onclick = () => {
      const name = ask(items[index].name);
      if (name) {
        save();
        items[index].name = name;
        select(index);
      }
    };
    del.onclick = () => {
      if (
        items.length > 1 &&
        confirm("删除标签「" + items[index].name + "」及其中的全部内容？")
      ) {
        items.splice(index, 1);
        select(Math.min(index, items.length - 1));
      }
    };
    return {
      example(title, text) {
        const name = ask(title);
        if (!name) return;
        save();
        items.push({name, text});
        select(items.length - 1);
      },
      open(tabs, text) {
        items = tabs?.length
          ? structuredClone(tabs)
          : [
              {
                name: css ? "基础样式" : automation === "gestures" ? "基础手势" : automation ? "基础自动化" : "基础资源",
                text,
              },
            ];
        select(0);
      },
      read() {
        save();
        let all = Object.create(null);
        for (const [i, x] of items.entries()) {
          const error = check(x.text, css);
          if (error) {
            select(i);
            throw Error(x.name + " · " + error);
          }
          if (css || automation || !x.text.trim()) continue;
          const doc = jsyaml.load(x.text);
          if (
            !doc?.resources ||
            typeof doc.resources !== "object" ||
            Array.isArray(doc.resources) ||
            Object.keys(doc).length !== 1
          )
            throw Error(x.name + " 需要 resources 映射");
          for (const [id, s] of Object.entries(doc.resources)) {
            if (Object.hasOwn(all, id)) throw Error("跨标签重复资源 ID " + id);
            all[id] = s;
          }
        }
        if (automation) return { tabs: structuredClone(items) };
        return css
          ? {
              cssTabs: structuredClone(items),
              css: items.map((x) => x.text).join("\n"),
            }
          : {
              resourceTabs: structuredClone(items),
              resources: dumpYaml({ resources: { ...all } }),
            };
      },
    };
  }
  return { yaml, attach, tabs, readValue, textOf, attachValue: (t) => attach(t, { attribute: true }) };
})();
