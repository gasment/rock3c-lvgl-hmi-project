"use strict";
// Preview never posts a playback request. Share the decoder and buffer within a
// preview session, and refresh the touch settings on each new drag.
const rollerFeedback = (() => {
  let context,
    last = -Infinity,
    lastRatchet = -Infinity,
    playing;
  function begin(session, mode) {
    if (!mode || !window.AudioContext) return;
    try {
      context ??= new AudioContext();
      if (context.state === "suspended") context.resume().catch(() => {});
      const state = (session.rollerAudio ??= {});
      // Never play with a previous gesture's volume while settings refresh.
      state.volume = 0;
      const request = (state.request = api("audio"));
      request
        .then(async ({ config: c, active_device: device }) => {
          if (request !== state.request) return;
          state.volume =
            c.touch_enabled &&
            (device !== "CARD=MAX98357A,DEV=0" || c.sd_enabled)
              ? c.touch_volume / 100
              : 0;
          const source =
            mode === 2
              ? "/editor/roller-tick.wav"
              : c.touch_source
                ? "/" + c.touch_source
                : "";
          if (state.source !== source) {
            state.source = source;
            state.buffer = null;
          }
          if (!state.volume || !source || state.buffer) return;
          if (mode === 1 && !source.startsWith("/assets/")) return;
          const response = await fetch(source);
          if (!response.ok) return;
          const buffer = await context.decodeAudioData(
            await response.arrayBuffer(),
          );
          if (state.source === source) state.buffer = buffer;
        })
        .catch(() => {
          if (request === state.request) state.volume = 0;
        });
    } catch {}
  }
  function tick(session, mode) {
    const audio = session.rollerAudio;
    if (
      !mode ||
      !audio?.volume ||
      (playing && mode !== 2) ||
      context?.state !== "running"
    )
      return;
    const now = performance.now();
    if (mode === 2 ? now - lastRatchet < 12 : now - last < 120) return;
    const gain = context.createGain(),
      t = context.currentTime;
    let node;
    if (audio.source) {
      if (
        !audio.buffer ||
        (mode === 2) !== (audio.source === "/editor/roller-tick.wav")
      )
        return;
      node = context.createBufferSource();
      node.buffer = audio.buffer;
      gain.gain.value = audio.volume;
    } else {
      if (mode === 2) return;
      node = context.createOscillator();
      node.frequency.value = 960;
      const amp = (9500 / 32768) * audio.volume;
      gain.gain
        .setValueAtTime(0, t)
        .linearRampToValueAtTime(amp, t + 0.015)
        .setValueAtTime(amp, t + 0.045)
        .linearRampToValueAtTime(0, t + 0.06);
    }
    last = now;
    if (mode === 2) lastRatchet = now;
    else playing = node;
    node.connect(gain).connect(context.destination);
    node.onended = () => {
      gain.disconnect();
      if (playing === node) playing = null;
    };
    node.start();
    if (!audio.source) node.stop(t + 0.06);
  }
  return { begin, tick };
})();
// Both pickers bind slots by their original source index. Keep that index
// when invalid/duplicate entries disappear from the displayed options.
const ChoiceOptions = {
  slots(count) {
    return Array.from({length:count}, (_,index) => ({id:"", text:"", index}));
  },
  rows(slots) {
    const seen = new Set();
    return slots.filter(row => {
      if (!row.id || !row.text || seen.has(row.id)) return false;
      seen.add(row.id);
      return true;
    }).map(r => ({...r}));
  },
  index(rows, id, numeric) {
    return id === "" ? -1 : rows.findIndex(row =>
      row.id === id || (numeric && Number(row.id) === Number(id)));
  },
  value(prop, value) {
    const v = String(value ?? "");
    const max = /^roller_(id_|selected)/.test(prop) ? 128 : 512;
    return /[\r\n\0]/.test(v) || new TextEncoder().encode(v).length > max ? "" : v;
  },
  inspect({ n, c, field, fixedEditor }) {
    const mode = c.range ? "数值范围" : c.items_path ? "动态列表" : "固定列表";
    const picker = field("_source", "数据源", mode, [
      "固定列表",
      "数值范围",
      "动态列表",
    ]);
    picker.onchange = () => {
      if (!confirm("切换数据源将替换当前选项定义和选中值，继续？")) {
        picker.value = mode;
        return;
      }
      const next = {
        options: "",
        range: "",
        items_path: "",
        common_row: "",
        max_options: "",
        selected: "",
      };
      if (picker.value === "固定列表")
        next.options = ["自动", "低风", "中风", "高风"];
      else if (picker.value === "数值范围")
        next.range = { min: 0, max: 59, step: 1, digits: 2 };
      else {
        if (!c.entity) next.entity = "panel.wifi_scan";
        next.items_path = c.entity
          ? "entity.attributes.options"
          : "entity.attributes.networks";
        if (!c.entity)
          next.common_row = {
            id: "[[[ return item.ssid; ]]]",
            text: "[[[ return item.ssid; ]]]",
          };
      }
      change(() => patch(n, next));
    };
    if (mode === "固定列表") {
      const raw=field("options", "选项 · 字符串或 {id, text}", [], "yaml", true);
      fixedEditor?.(raw);
    } else if (mode === "数值范围") {
      for (const [key, title, def] of [
        ["min", "最小值", 0],
        ["max", "最大值", 59],
        ["step", "步长", 1],
        ["digits", "最少整数位", 1],
        ["decimals", "小数位 · 自动", ""],
      ])
        field("range." + key, title, def, "number").step =
          key === "digits" || key === "decimals" ? "1" : "0.001";
      field("range.prefix", "前缀");
      field("range.suffix", "后缀");
    } else {
      field("items_path", "数组或对象路径", "", "text", true);
      field("max_options", "最多选项", 64, "number");
      field("common_row", "选项模板 · item / key / index", {}, "yaml", true);
      field("empty_text", "空列表文字", "暂无选项", "multiline", true);
    }
    field("selected", "选中 ID · 支持实体、变量、模板", "", "yaml", true);
  },
};
widgetAdapters.set("roller", {
  noFont: true,
  partEditor: true,
  handlesGestures: true,
  changeAction: true,
  css: "div[data-widget=roller]{text-align:center;overflow:hidden;touch-action:none;user-select:none}",
  inspect({ n, c, field, section, container }) {
    section("滚动选项");
    ChoiceOptions.inspect({n,c,field});
    field("visible_rows", "可见行数", 5, "number");
    field("row_height", "固定行高 px · 可留空", "", "number");
    field("anim_duration", "吸附时长 ms", 200, "number");
    field("infinite", "循环滚动", false, "checkbox");
    const sound = field("tick_sound", "跨格音效", false, [
      "false",
      "true",
      "ratchet",
    ]);
    if (c.tick_sound === "touch") sound.value = "true";
    ["关闭", "触屏提示音", "内置棘轮音"].forEach(
      (title, i) => (sound.options[i].textContent = title),
    );
    sound.onchange = () =>
      change(() =>
        patch(n, {
          tick_sound:
            sound.value === "ratchet" ? "ratchet" : sound.value === "true",
        }),
      );
    el(
      "small",
      container(),
      "跟随系统触屏提示音的开关和音量，仅在拖动跨格时播放。",
    ).className = "wide";
    inspectOptimistic(n, c, field);
    field("disabled", "禁用 · 支持绑定", false, "yaml", true);
    section("滚轮样式");
    field("styles.container", "容器", {}, "yaml", true);
    field("styles.items", "文字 · default / selected", {}, "yaml", true);
    field(
      "styles.indicator",
      "选中区 · default / pressed / disabled",
      {},
      "yaml",
      true,
    );
    el(
      "small",
      container(),
      "滚动或点击相邻项触发 on_change，点击、长按中间项触发对应动作。",
    ).className = "wide";
  },
  mount(d, n, source, data) {
    const s = n.roller,
      owner = live ? preview : null,
      spec = data.interactions?.[n.id] || {};
    const slots = ChoiceOptions.slots(s.Count);
    const outside = el("div", d),
      track = el("div", outside),
      band = el("div", d),
      highlight = el("div", band);
    // The selected text is rendered separately, even with a translucent band.
    const sizing = d.style.width === "max-content" ? el("div", d) : null;
    if (sizing)
      sizing.style.cssText =
        "visibility:hidden;pointer-events:none;white-space:pre;height:0;overflow:hidden";
    band.dataset.part = "selected";
    d.setAttribute("role", "listbox");
    const styles = new Map(),
      base = document.createElement("div").style,
      keys = new Set();
    base.cssText = d.style.cssText;
    for (const x of n.partStyles || []) {
      styles.set(x.part + "/" + x.state, x.style);
      if (x.part === "main") {
        const tmp = document.createElement("div").style;
        tmp.cssText = x.style;
        for (const k of tmp) keys.add(k);
      }
    }
    const style = (part, state) => styles.get(part + "/" + state) || "";
    let rows = [],
      selected = 0,
      confirmed = "",
      pending = "",
      empty = "",
      step = 44,
      face,
      press,
      timer,
      dirty = false,
      queued = false,
      disposed = false,
      repeat = 0,
      current = "",
      ready = false,
      reset;
    function paint() {
      const state = d.disabled
        ? "disabled"
        : press
          ? "pressed"
          : d.matches(":focus")
            ? "focused"
            : "";
      const main = document.createElement("div").style;
      main.cssText =
        base.cssText +
        ";" +
        style("main", "default") +
        ";" +
        style("main", state);
      for (const k of keys) d.style.setProperty(k, main.getPropertyValue(k));
      if (d.style.height === "max-content")
        d.style.height = (s.Height || 44) * s.Rows + "px";
      const css = getComputedStyle(d);
      step = Math.max(
        parseFloat(css.fontSize) || 1,
        s.Height ||
          Math.floor(
            (d.clientHeight -
              parseFloat(css.paddingTop) -
              parseFloat(css.paddingBottom)) /
              s.Rows,
          ) ||
          44,
      );
      const common =
        "position:absolute;left:0;right:0;pointer-events:none;box-sizing:border-box;";
      band.style.cssText =
        style("selected", "default") +
        ";" +
        style("selected", state) +
        ";" +
        common +
        "overflow:hidden;top:50%;transform:translateY(-50%);height:" +
        step +
        "px;";
      if (face) band.style.fontFamily = face;
      StyleMotion.parts(d, band);
      const bandFont = getComputedStyle(band);
      const h = Math.max(
        1,
        step +
          Math.floor(
            (parseFloat(bandFont.fontSize) - parseFloat(css.fontSize)) / 2,
          ),
      );
      band.style.height = h + "px";
      if (sizing)
        sizing.style.fontSize =
          Math.max(parseFloat(bandFont.fontSize), parseFloat(css.fontSize)) +
          "px";
      const top = "calc(50% - " + h / 2 + "px)",
        bottom = "calc(50% + " + h / 2 + "px)";
      outside.style.cssText =
        common +
        "inset:0;clip-path:polygon(0 0,100% 0,100% " +
        top +
        ",0 " +
        top +
        ",0 " +
        bottom +
        ",100% " +
        bottom +
        ",100% 100%,0 100%)";
      for (const t of [track, highlight]) {
        t.style.cssText =
          common +
          "white-space:pre;top:50%;line-height:" +
          step +
          "px;padding-left:" +
          css.paddingLeft +
          ";padding-right:" +
          css.paddingRight;
      }
      draw(press?.dy || 0);
    }
    function rebuild() {
      rows = ChoiceOptions.rows(slots);
      repeat =
        s.Infinite && rows.length > 1
          ? Math.max(1, Math.ceil((s.Rows + 2) / rows.length))
          : 0;
      const lines = rows.length ? rows.map((row) => row.text) : [empty || " "];
      if(!rows.length && TextCarousel.encoded(empty)){
        for(const node of [track,highlight]) TextCarousel.set(node,empty,value=>{
          if(sizing)sizing.textContent=value;
          d.setAttribute("aria-valuetext",value);
        });
        dirty=false;
        return;
      }
      for(const node of [track,highlight])TextCarousel.dispose(node);
      if (sizing) sizing.textContent = lines.join("\n");
      track.textContent = highlight.textContent = Array(2 * repeat + 1)
        .fill(lines.join("\n"))
        .join("\n");
      dirty = false;
    }
    function draw(dy = 0, animate = false, position = selected) {
      clearTimeout(reset);
      for (const t of [track, highlight]) {
        t.style.transition = animate
          ? "transform " + s.Duration + "ms ease-out"
          : "none";
        t.style.transform =
          "translateY(" +
          (dy - step * (repeat * rows.length + position + 0.5)) +
          "px)";
      }
      if (position !== selected)
        reset = setTimeout(() => draw(), s.Duration + 16);
    }
    function clearPending() {
      clearTimeout(timer);
      pending = "";
    }
    function sync(animate = true, position) {
      if (disposed || press) return;
      if (dirty) {
        rebuild();
        animate = false;
      }
      const find = id => ChoiceOptions.index(rows,id,s.Numeric);
      const ack = find(confirmed);
      if (find(pending) < 0 || ack === find(pending)) clearPending();
      const old = selected;
      selected = pending
        ? find(pending)
        : ack >= 0
          ? ack
          : Math.max(0, find(current));
      current = rows[selected]?.id || "";
      d.dataset.selected = current;
      d.setAttribute("aria-valuetext", rows[selected]?.text ?? TextCarousel.current(track,empty));
      if (
        repeat &&
        position == null &&
        Math.abs(selected - old) > rows.length / 2
      )
        position = selected + (old > selected ? 1 : -1) * rows.length;
      draw(0, ready && animate, position ?? selected);
      ready = true;
    }
    function update() {
      if (queued) return;
      queued = true;
      queueMicrotask(() => {
        queued = false;
        if (disposed) return;
        if (dirty && press) PreviewTouch.cancel(d);
        sync();
      });
    }
    function active() {
      const node = owner?.nodes.get(d.id);
      return (
        owner &&
        live &&
        owner === preview &&
        !d.disabled &&
        rows.length &&
        node?.target &&
        !node.blocked &&
        !owner.active.has(node) &&
        (!owner.modal || owner.modal.contains(d))
      );
    }
    function send(p, event, to, source = "tap") {
      if (
        !active() ||
        p.key !== owner.deviceKey ||
        $("previewDevices").disabled
      )
        return;
      api("actions/preview", "POST", {
        draft: data.draft,
        deviceKey: p.key,
        widget: n.id,
        event,
        roller: {
          event,
          source,
          from: rows[selected],
          to: rows[to],
          revision: owner.listRevision || 0,
        },
      }).catch((err) => {
        if (preview === owner) status(err.message, true);
      });
    }
    function choose(p, pos, source) {
      const size = rows.length;
      const i = repeat
        ? ((pos % size) + size) % size
        : Math.max(0, Math.min(size - 1, pos));
      if (i === selected) return;
      if (s.Change) send(p, "change", i, source);
      if (!s.Bound) confirmed = rows[i].id;
      else if (s.Optimistic) {
        clearPending();
        pending = rows[i].id;
        timer = setTimeout(() => {
          clearPending();
          sync();
        }, s.Timeout);
      }
      if (repeat && (!s.Bound || s.Optimistic)) p.position = pos;
    }
    if (owner) {
      d.oncontextmenu = (e) => e.preventDefault();
      PreviewTouch.bind(d, {
        active,
        axis: () => "y",
        preventDefault: true,
        begin(p) {
          press = p;
          p.tick = selected;
          rollerFeedback.begin(owner, s.TickSound);
          const rect = d.getBoundingClientRect();
          p.delta = Math.round(
            (p.y - rect.top - rect.height / 2) / p.scale / step,
          );
          paint();
        },
        holdMS: spec.HoldMS,
        hold:
          spec.Mask & 2
            ? (p) => {
                if (!p.delta) send(p, "hold", selected);
              }
            : null,
        tap(p) {
          if (p.delta) choose(p, selected + p.delta, "tap");
          else if (spec.Mask & 1) send(p, "tap", selected);
        },
        drag(p, e, up) {
          PreviewSwipes.cancel();
          let dy = (e.clientY - p.y) / p.scale;
          if (repeat) dy %= step * rows.length;
          const pos = selected - Math.round(dy / step),
            size = rows.length;
          const index = repeat
            ? ((pos % size) + size) % size
            : Math.max(0, Math.min(size - 1, pos));
          if (index !== p.tick) {
            p.tick = index;
            rollerFeedback.tick(owner, s.TickSound);
          }
          if (up) choose(p, pos, "drag");
          else draw((p.dy = dy));
        },
        finish(p) {
          press = null;
          paint();
          if (p.dy) {
            draw(p.dy);
            void track.offsetHeight;
          }
          sync(true, p.position);
        },
      });
      d.cancelGesture = () => PreviewTouch.cancel(d);
      d.onSceneHide = () => {
        d.cancelGesture();
        clearPending();
        sync(false);
      };
    }
    const resize = new ResizeObserver(paint);
    resize.observe(d);
    variableSurfaces.set(d, paint);
    d.widgetDispose = () => {
      disposed = true;
      d.cancelGesture?.();
      clearPending();
      clearTimeout(reset);
      resize.disconnect();
    };
    paint();
    d.widgetFallback = (item, prop, value) => {
      if (prop.startsWith("roller_") && value != null)
        d.widgetUpdate(item, prop, value);
    };
    return (_, prop, value) => {
      if (prop === "disabled") {
        if (value) clearPending();
        paint();
        sync(false);
        return true;
      }
      if (prop.startsWith("font_resource:selected:")) {
        const f = resourceManifest[value];
        if (f?.kind === "font")
          face = [f, ...(f.fallback || []).map((id) => resourceManifest[id])]
            .map(fontName)
            .join(",");
        paint();
        return true;
      }
      if (!prop.startsWith("roller_")) return false;
      const v = ChoiceOptions.value(prop,value);
      if (prop === "roller_selected") confirmed = v;
      else if (prop === "roller_empty") {
        empty = v;
        dirty = true;
      } else {
        const [, field, index] = prop.split("_");
        if (slots[index] && slots[index][field] !== v) {
          slots[index][field] = v;
          dirty = true;
        }
      }
      update();
      return true;
    };
  },
});
