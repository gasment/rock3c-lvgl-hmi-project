"use strict";
function setupKeyboardEditor() {
  const dialog = $("keyDialog"),
    y = $("keyYaml"),
    note = $("keyError"),
    form = $("pinForm");
  CodeEditor.attach(y);
  $("keySettings").onclick = () => {
    y.value =
      doc.keyboard ||
      `keyboard:
  height: 340
  layout: qwerty
  enterEffect: bottom
  enterDuration: 220
  exitEffect: bottom
  exitDuration: 180
  popover: true
  repeat_delay: 400
  repeat_interval: 60
  styles:
    container:
      background: '#dce2ec'
      padding: 8px
      gap: 6px
    items:
      container:
        default: {background: '#ffffff', border-radius: 10px}
        pressed: {background: '#bedaff'}
      text:
        default: {color: '#172033', font-size: 24px}
`;
    note.textContent = "";
    dialog.showModal();
    y.refreshCode();
  };
  dialog.onclose = () => form.reset();
  $("keyCancel").onclick = () => dialog.close();
  $("keyApply").onclick = async () => {
    const keyboard = CodeEditor.textOf(y);
    try {
      await api("styles/preview", "POST", {
        revision,
        layout: { ...doc, keyboard },
      });
      if (dialog.open && keyboard === CodeEditor.textOf(y)) {
        change(() => (doc.keyboard = keyboard));
        dialog.close();
      }
    } catch (e) {
      note.textContent = e.message;
    }
  };
  form.onsubmit = async (e) => {
    e.preventDefault();
    const remove = e.submitter?.value === "remove";
    if (!remove && !$("pinNew").value) {
      note.textContent = "请填写数字 PIN";
      return;
    }
    const id = $("pinID").value;
    if (
      !confirm(
        (remove ? "删除" : "设置或覆盖") + " PIN " + id + "？此操作立即生效。",
      )
    )
      return;
    try {
      const task = api("editor/pin", "POST", {
        id,
        pin: $("pinNew").value,
        current: $("pinAdmin").value,
        remove,
      });
      $("pinAdmin").value = $("pinNew").value = "";
      await task;
      note.textContent = remove ? "PIN 已删除" : "PIN 已保存";
    } catch (err) {
      note.textContent = err.message;
    }
  };
}
function inputStyles(n, part, state) {
  return (n.partStyles || [])
    .filter((s) => s.part === part && s.state === state)
    .map((s) => s.style)
    .join(";");
}
function inputSheet(d, n) {
  const sel = "#" + CSS.escape(n.id);
  const css = (part, state) => {
    const style = inputStyles(n, part, state);
    return part === "main" ? style.replaceAll(";", "!important;") : style;
  };
  el(
    "style",
    d,
    `
 ${sel}:focus-within{${css("main", "focused")}}
 ${sel}[aria-disabled=true]{${css("main", "disabled")}}
 ${sel} .entry::placeholder{opacity:1;${css("placeholder", "default")}}
 ${sel}:focus-within .entry::placeholder{${css("placeholder", "focused")}}
 ${sel} .key{font:inherit;min-width:0;flex:1;border:0;border-radius:8px;background:#fff;color:#172033;position:relative;touch-action:none;user-select:none;${css("items", "default")}}
 ${sel} .key:active{background:#bedaff;${css("items", "pressed")}}
 ${sel} .key:disabled{${css("items", "disabled")}}
 ${sel} .key[data-pop]:active:after{content:attr(data-pop);position:absolute;left:0;bottom:95%;width:100%;padding:14px 0;border-radius:10px;background:inherit;box-shadow:0 2px 8px #0002;z-index:2;font-size:1.3em}
 ${sel} .dot{display:block;width:12px;height:12px;border-radius:50%;background:#94a3b8;${css("indicator", "default")}}
 ${sel} .dot.filled{background:#247ade;${css("indicator", "checked")}}
 ${sel} .dot.error{background:#dc2626;${css("indicator", "disabled")}}`,
  );
}
function keyRows(host, rows, activate, pop, manager) {
  host.replaceChildren();
  for (const keys of rows) {
    const row = el("span", host);
    row.style.cssText = "display:flex;gap:inherit;flex:1;min-height:0";
    for (const k of keys) {
      const b = el("button", row, k);
      b.className = "key";
      b.type = "button";
      b.tabIndex = -1;
      if (k.length === 1 && pop) b.dataset.pop = k;
      if (k === "Space") b.style.flexGrow = 6;
      else if (k.length > 1 && manager && !manager.numeric)
        b.style.flexGrow = 2;
      if (!live) {
        b.disabled = true;
        continue;
      }
      PreviewTouch.bind(b, {
        preventDefault: true,
        active: () => !manager || manager.owner === preview,
        delay: manager?.spec.delay,
        interval: manager?.spec.interval,
        repeat: k === "Del" && manager ? () => activate(k) : null,
        move(p, e) {
          if (!manager || k !== "Space") return;
          const step = Math.trunc((e.clientX - p.x) / (16 * p.scale));
          if (!step) return;
          p.moved = true;
          p.x += step * 16 * p.scale;
          manager.move(step);
        },
        tap(p, e) {
          const r = b.getBoundingClientRect();
          if (!p.moved && e.clientX >= r.left && e.clientX <= r.right &&
              e.clientY >= r.top && e.clientY <= r.bottom) activate(k);
        },
      });
    }
  }
}
class InputPreview {
  constructor(owner) {
    this.owner = owner;
    this.fields = [];
    this.pads = [];
    this.outside = (e) => {
      if (
        !this.active ||
        !(this.active.flags & 16) ||
        e
          .composedPath()
          .some((x) => x === this.kb || this.fields.some((f) => x === f.d))
      )
        return;
      this.focus(null);
    };
    root.addEventListener("pointerdown", this.outside, true);
  }
  dispose() {
    if (this.kb) PreviewTouch.cancel(this.kb);
    cancelAnimationFrame(this.frame);
    root.removeEventListener("pointerdown", this.outside, true);
    this.fields.forEach((f) => (f.entry.value = ""));
    this.pads.forEach((p) => p.reset());
    this.active = null;
  }
  mount(n) {
    this.spec = n.input;
    const d = (this.kb = el("div", root));
    d.id = n.id;
    d.dataset.widget = "softkeyboard";
    d.style.cssText =
      "display:flex;flex-direction:column;gap:6px;padding:8px;background:#dce2ec;font-size:20px;" +
      n.style +
      ";position:absolute;left:0;top:auto;bottom:0;width:100%;height:" +
      this.spec.limit +
      "px;overflow:visible";
    d.style.setProperty("z-index", "10", "important");
    inputSheet(d, n);
    this.rows = el("span", d);
    this.rows.style.cssText =
      "display:flex;flex-direction:column;gap:inherit;flex:1;min-height:0";
    this.owner.add(n, d, root);
    this.owner.nodes.get(n.id).condition = false;
  }
  available(d) {
    const s = this.owner.nodes.get(d.id);
    return (
      !d.disabled &&
      s?.target &&
      !s.blocked &&
      (!this.owner.modal || this.owner.modal.contains(d))
    );
  }
  sync(data) {
    if (
      this.active &&
      (!this.available(this.active.d) ||
        (data.page !== undefined &&
          this.page !== undefined &&
          data.page !== this.page))
    )
      this.focus(null);
    if (data.page !== undefined) this.page = data.page;
    for (const p of this.pads) if (!this.available(p.d)) p.reset();
    for (const cmd of data.animation || []) {
      if (cmd.op === 16)
        this.pending = this.fields.find((f) => f.d.id === cmd.id);
      if (cmd.op === 17) {
        this.pending = null;
        this.focus(null);
      }
    }
    if (this.pending) {
      const run = () => {
        this.frame = 0;
        if (!this.pending || this.owner !== preview) return;
        if (
          this.available(this.pending.d) &&
          !this.owner.active.has(this.owner.nodes.get(this.pending.d.id))
        )
          this.focus(this.pending, true);
        else if (this.owner.active.size)
          this.frame = requestAnimationFrame(run);
        else this.pending = null;
      };
      if (!this.frame) run();
    }
    if (this.open) this.avoid();
  }
  async emit(f, event, text) {
    if (this.owner !== preview || $("previewDevices").disabled) return;
    const owner = this.owner,
      deviceKey = owner.deviceKey;
    try {
      const result = await api("actions/preview", "POST", {
        draft: owner.draft,
        widget: f.d.id,
        event,
        text,
        deviceKey,
      });
      if (owner === preview && owner.deviceKey === deviceKey) return result;
    } catch (e) {
      if (owner === preview) status(e.message, true);
    }
  }
  event(f, name) {
    const bit = 12 + ["focus", "blur", "change", "submit"].indexOf(name);
    if (!(f.flags & (1 << bit))) return;
    const expose = (f.flags & (1 << 16)) && (name === "change" || name === "submit");
    this.emit(f, name, (f.flags & 1) && !expose ? undefined : f.entry.value);
  }
  focus(f, force = false) {
    if (
      this.owner !== preview ||
      this.settingFocus ||
      (f && !this.available(f.d))
    )
      return;
    this.pending = null;
    const old = this.active;
    if (old !== f) {
      if (f) this.owner.closeDropdown?.();
      this.active = f;
      if (this.kb) PreviewTouch.cancel(this.kb);
      if (old) {
        old.entry.blur();
        this.event(old, "blur");
      }
      this.restore();
      if (f) {
        f.restore?.();
        this.upper = this.caps = this.symbols = false;
        this.shift = -Infinity;
        for (const p of this.pads) p.reset();
        this.settingFocus = true;
        try {
          f.entry.focus({ preventScroll: true });
        } finally {
          this.settingFocus = false;
        }
        this.event(f, "focus");
      }
    }
    const open = !!(f && f.flags & 4 && (force || this.open || f.flags & 8));
    if (open && (old !== f || !this.open)) this.map();
    if (this.open !== open && this.kb) {
      this.open = open;
      this.owner.commit({ [this.kb.id]: { value: open } });
    }
    if (open) this.avoid();
    else this.restore();
  }
  restore() {
    if (this.pan) this.pan.style.translate = this.base;
    this.pan = null;
    this.offset = 0;
  }
  avoid() {
    const f = this.active;
    if (!f || !(f.flags & 32)) return;
    let d = f.d;
    while (d.parentNode !== root) d = d.parentNode;
    if (!this.pan) {
      this.pan = d;
      this.base = d.style.translate;
      this.offset = 0;
    }
    const r = f.d.getBoundingClientRect(),
      y = $("stage").getBoundingClientRect().top;
    const dy = Math.min(
      0,
      Math.max(
        4 - (r.top - y) / scale + this.offset,
        788 - this.spec.limit - (r.bottom - y) / scale + this.offset,
      ),
    );
    d.style.translate = "0 " + dy + "px";
    this.offset = dy;
  }
  move(step) {
    if (!this.active) return;
    const e = this.active.entry;
    const pos = e.selectionStart,
      chars = Array.from(e.value),
      i = Array.from(e.value.slice(0, pos)).length;
    const j = chars.slice(0, Math.max(0, i + step)).join("").length;
    e.setSelectionRange(j, j);
  }
  map() {
    const f = this.active,
      mode = (f.flags >> 6) & 7;
    this.numeric = [1, 2, 5].includes(mode);
    const enter = ["Done", "Next", "Search", "Send", "Go", "Enter"][
      (f.flags >> 9) & 7
    ];
    let rows;
    if (this.numeric)
      rows = [
        ..."123 456 789".split(" ").map((x) => [...x]),
        [
          ...(mode === 2 ? ["-"] : []),
          ...(mode === 1 ? [] : ["."]),
          "0",
          "Del",
          enter,
          "Hide",
        ],
      ];
    else {
      const letters = this.symbols
        ? this.upper
          ? ["~\x60|^<>{}[]", '\\_="*+/-', "!?.,:;@#"]
          : ["1234567890", "@#$%&-+()", "!?.,:;'/"]
        : ["qwertyuiop", "asdfghjkl", "zxcvbnm"];
      rows = letters.map((x) => [...(this.upper ? x.toUpperCase() : x)]);
      rows[2].unshift(
        this.symbols
          ? this.upper
            ? "123"
            : "#+="
          : this.caps
            ? "Caps"
            : "Shift",
      );
      rows[2].push("Del");
      rows.push([
        this.symbols ? "ABC" : "123",
        ...(mode === 3 ? ["@"] : mode === 4 ? ["/"] : []),
        "Space",
        ".",
        enter,
        "Hide",
      ]);
    }
    keyRows(this.rows, rows, (k) => this.press(k), this.spec.flags, this);
  }
  press(k) {
    const f = this.active;
    if (!f || !this.available(f.d)) return;
    const e = f.entry;
    if (k === "Hide") {
      this.focus(null);
      return;
    }
    if (k === "Shift" || k === "Caps") {
      const now = performance.now();
      this.caps = !this.caps && this.upper && now - this.shift < 350;
      this.upper = this.caps || !this.upper;
      this.shift = now;
      this.map();
      return;
    }
    if (["ABC", "123", "#+="].includes(k)) {
      this.symbols = k !== "ABC";
      this.upper = k === "#+=";
      this.caps = false;
      this.map();
      return;
    }
    if (["Done", "Next", "Search", "Send", "Go"].includes(k)) {
      this.event(f, "submit");
      const next =
        k === "Next" &&
        this.fields
          .slice(this.fields.indexOf(f) + 1)
          .find((t) => t.flags & 4 && this.available(t.d));
      if (next) this.focus(next, true);
      else if (f.flags & 16) this.focus(null);
      return;
    }
    const from = e.selectionStart,
      to = e.selectionEnd;
    if (k === "Del" && from === to) this.move(-1);
    const value =
      k === "Del" ? "" : k === "Enter" ? "\n" : k === "Space" ? " " : k;
    const old = e.value;
    if (
      Array.from(old.slice(0, e.selectionStart) + value + old.slice(to))
        .length > f.limit
    )
      return;
    e.setRangeText(value, e.selectionStart, to, "end");
    if (e.value !== old) e.dispatchEvent(new Event("input"));
    if (k.length === 1 && this.upper && !this.caps && !this.symbols) {
      this.upper = false;
      this.map();
    }
  }
}
widgetAdapters.set("textarea", {
  noFont: true,
  partEditor: true,
  inspect({ field, section, c }) {
    section("输入框");
    field("text", "初始文本或绑定", "", "yaml", true);
    field("placeholder", "占位文字");
    field("max_length", "最大字数", 128, "number");
    field("one_line", "单行", true, "checkbox");
    if (c.one_line !== false)
      field("styles.text.default.align-self", "文字垂直对齐", "center", ["start", "center", "end"]);
    field("password", "密码遮挡", false, "checkbox");
    field("expose_password", "允许修改和提交事件读取密码明文", false, "checkbox", true);
    field("disabled", "禁用或绑定", false, "yaml", true);
    section("软键盘");
    field("keyboard.enabled", "启用", true, "checkbox");
    field("keyboard.mode", "模式", "text", [
      "text",
      "number",
      "decimal",
      "email",
      "url",
      "ip",
      "password",
    ]);
    field("keyboard.auto_show", "自动拉起", true, "checkbox");
    field("keyboard.auto_hide", "自动收回", true, "checkbox");
    field("keyboard.avoid_overlap", "遮挡避让", "auto", ["auto", "none"]);
    field("keyboard.enter_key", "回车功能", "done", [
      "done",
      "next",
      "search",
      "send",
      "go",
      "newline",
    ]);
    section("输入事件");
    for (const [k, title] of Object.entries({
      focus: "获得焦点",
      blur: "失焦",
      change: "内容变化",
      submit: "提交",
    }))
      field("on_" + k, title, null, "yaml", true);
    section("状态样式");
    for (const [k, title] of Object.entries({
      container: "容器",
      text: "文字",
      placeholder: "占位文字",
      cursor: "光标",
    }))
      field("styles." + k, title, {}, "yaml", true);
  },
  mount(d, n) {
    const { flags, limit, hint } = n.input;
    const e = el(flags & 2 ? "input" : "textarea", d);
    e.className = "entry";
    e.placeholder = hint || "";
    e.autocomplete = "off";
    e.inputMode = "none";
    e.spellcheck = false;
    if (flags & 1) {
      e.type = "password";
      d.onSceneHide = () => { e.value = ""; if(e.hintNode)e.hintNode.hidden=false; };
    }
    if (!d.style.background) d.style.backgroundColor ||= "#fff";
    if (d.style.display !== "none") d.style.display = "flex";
    d.style.alignItems ||= flags & 2 ? "center" : "start";
    e.style.cssText =
      "box-sizing:border-box;min-width:0;width:100%;height:100%;border:none;outline:none;font:inherit;color:inherit;text-align:inherit;background:transparent;padding:0;resize:none;letter-spacing:inherit";
    if (flags & 2) {
      e.style.height = "auto";
      e.style.maxHeight = "100%";
      e.style.lineHeight = "inherit";
    }
    const cursor = document.createElement("span").style;
    cursor.cssText =
      inputStyles(n, "cursor", "default") +
      ";" +
      inputStyles(n, "cursor", "focused");
    e.style.caretColor =
      cursor.borderColor || cursor.backgroundColor || cursor.color || "#247ade";
    inputSheet(d, n);
    const owner = preview?.inputs,
      f = { d, entry: e, flags, limit };
    let boundText;
    if (!(flags & 1) && n.attrs?.["data-bound-text"] === "true") {
      f.restore = () => {
        if (boundText !== undefined && e.value !== boundText) e.value = boundText;
      };
      let shown = false;
      d.onSceneHide = () => { shown = false; };
      d.onSceneShow = () => {
        if (!shown) f.restore();
        shown = true;
      };
    }
    if (live) {
      owner.fields.push(f);
      e.onfocus = () => owner.focus(f);
      e.oninput = () => {
        e.value = Array.from(e.value).slice(0, limit).join("");
        owner.event(f, "change");
      };
      e.onkeydown = (ev) => {
        if (ev.key === "Escape") owner.focus(null);
        if (ev.key === "Enter") {
          ev.preventDefault();
          owner.press(
            ["Done", "Next", "Search", "Send", "Go", "Enter"][(flags >> 9) & 7],
          );
        }
      };
      d.addEventListener("click", () => owner.focus(f));
    } else {
      e.style.pointerEvents = "none";
      e.tabIndex = -1;
      e.readOnly = true;
    }
    return (_, prop, v) => {
      if (prop === "input_hint") {
        if(!e.hintNode){
          const hint=e.hintNode=el("span",d);
          hint.style.cssText="position:absolute;inset:0;pointer-events:none;align-content:inherit;text-align:inherit;padding:inherit;overflow:hidden;"+inputStyles(n,"placeholder","default");
          const sync=()=>{hint.hidden=!!e.value;};
          e.addEventListener("input",sync);
          sync();
        }
        TextCarousel.set(e.hintNode,v);
        return true;
      }
      if (prop === "text") {
        e.value = Array.from(String(v)).slice(0, limit).join("");
        if(e.hintNode)e.hintNode.hidden=!!e.value;
        if (f.restore) boundText = e.value;
        return true;
      }
      if (prop === "disabled") {
        d.disabled = e.disabled = !!v;
        d.setAttribute("aria-disabled", String(!!v));
        return true;
      }
    };
  },
});
widgetAdapters.set("pinpad", {
  digitPad: true,
  noFont: true,
  partEditor: true,
  handlesGestures: true,
  inspect({ field, section }) {
    section("加密数字密码键盘");
    field("password_id", "密码 ID", "admin");
    const length = field("length", "位数", 6, "number");
    length.min = 4;
    length.max = 12;
    field("auto_submit", "输入完成自动验证", true, "checkbox");
    field("clear_on_error", "错误清空", true, "checkbox");
    field("disabled", "禁用或绑定", false, "yaml", true);
    field("on_success", "验证成功", null, "yaml", true);
    field("on_error", "验证失败", null, "yaml", true);
    section("数字键盘样式");
    for (const [k, title] of Object.entries({
      container: "容器",
      indicator: "指示点",
      items: "键帽",
    }))
      field("styles." + k, title, {}, "yaml", true);
  },
  mount(d, n) {
    const { flags, limit } = n.input,
      owner = preview?.inputs;
    inputSheet(d, n);
    if (d.style.display !== "none") d.style.display = "flex";
    d.style.flexDirection = "column";
    const dots = el("span", d);
    dots.style.cssText =
      "display:flex;justify-content:center;align-items:center;gap:8px;flex:none;height:40px;pointer-events:none";
    const indicators = el("span", dots);
    indicators.style.cssText = "display:flex;gap:8px";
    for (let i = 0; i < limit; i++) el("span", indicators).className = "dot";
    const track = el("span", dots);
    track.className = "pin-wait";
    track.style.cssText = `width:${20 * limit - 8}px;max-width:100%;height:10px;position:relative`;
    track.hidden = true;
    const rail = el("span", track), bar = el("span", track);
    rail.style.cssText = "position:absolute;inset:0;border-radius:5px;opacity:.24";
    bar.style.cssText = "display:block;width:33.333333%;height:100%;border-radius:5px";
    const rows = el("span", d);
    rows.style.cssText =
      "display:flex;flex-direction:column;gap:inherit;flex:1;min-height:0";
    if (!live) rows.style.pointerEvents = "none";
    let digits = "",
      pending = false,
      generation = 0,
      motion;
    function setPending(value) {
      if (pending === value) return;
      pending = value;
      d.setAttribute("aria-busy", String(value));
      motion?.cancel();
      motion = undefined;
      if (value) {
        const color = getComputedStyle(indicators.firstElementChild).backgroundColor;
        rail.style.backgroundColor = bar.style.backgroundColor =
          color === "rgba(0, 0, 0, 0)" ? "#247ade" : color;
      }
      indicators.style.display = value ? "none" : "flex";
      track.hidden = !value;
      if (value) motion = bar.animate(
        [{ transform: "translateX(0)" }, { transform: "translateX(200%)" }],
        { duration: 320, direction: "alternate", iterations: Infinity, easing: "ease-in-out" },
      );
    }
    function paint(error = false) {
      Array.from(indicators.children).forEach((dot, i) => {
        dot.className = "dot" + (i < digits.length ? " filled" : "") + (error ? " error" : "");
      });
    }
    function reset() {
      digits = "";
      setPending(false);
      generation++;
      paint();
    }
    const pad = { d, reset };
    if (live) owner.pads.push(pad);
    keyRows(
      rows,
      [
        ["1", "2", "3"],
        ["4", "5", "6"],
        ["7", "8", "9"],
        ["C", "0", "Del", "OK"],
      ],
      async (k) => {
        if (!owner.available(d) || pending) return;
        for (const other of owner.pads) if (other !== pad) other.reset();
        if (k === "C") {
          reset();
          return;
        }
        if (k === "Del") digits = digits.slice(0, -1);
        else if (k !== "OK" && digits.length < limit) digits += k;
        paint();
        if (digits.length !== limit || (k !== "OK" && !(flags & 1))) return;
        setPending(true);
        const attempt = ++generation;
        const result = await owner.emit(pad, "verify", digits);
        if (generation !== attempt || preview !== owner.owner) return;
        setPending(false);
        if (result?.verified || flags & 2) digits = "";
        paint(!result?.verified);
        if (result)
          status(
            result.verified ? "验证成功" : "验证失败，请检查 PIN 或稍后重试",
            !result.verified,
          );
      },
      false,
    );
    return (_, prop, v) => {
      if (prop === "disabled") {
        d.disabled = !!v;
        if (v) reset();
        for (const b of rows.querySelectorAll("button"))
          b.disabled = !live || !!v;
        return true;
      }
    };
  },
});
