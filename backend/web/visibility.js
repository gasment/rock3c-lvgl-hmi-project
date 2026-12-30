"use strict";
// One preview clock. Motion tuples follow SCN3 (offset x/y, scale, opacity).
class VisibilityPreview {
  nodes = new Map();
  active = new Set();
  shown = [0, 0, 1, 1];
  frame = 0;
  override = "auto";
  add(n, el, parent) {
    const s = {
      el,
      order: this.nodes.size,
      o: n.options,
      children: [],
      parent: this.nodes.get(parent.id),
      condition: true,
      display: getComputedStyle(el).display !== "none",
      inline: el.style.display,
      inlinePriority: el.style.getPropertyPriority("display"),
      pose: this.shown,
      target: undefined,
    };
    s.parent?.children.push(s);
    this.nodes.set(n.id, s);
    if(el.onSceneShow)for(let p=s;p;p=p.parent)p.observesShow=true;
  }
  stop() {
    PreviewSwipes.cancel();
    PreviewTouch.cancel();
    this.inputs?.dispose();
    cancelAnimationFrame(this.frame);
    for (const s of this.nodes.values()) s.anim?.cancel();
    this.frame = 0;
    this.active.clear();
    this.nodes.clear();
    this.modal = this.maskMotion = null;
  }
  wants(s) {
    if(s.el.dataset.widget==="softkeyboard" || s.el.dataset.widget==="toast")return s.condition;
    if (!s.display || this.override === "off") return false;
    // Force-show applies to contents, while the modal route stays exclusive.
    return (this.override === "on" && !s.el.popupMask) || s.condition;
  }
  show(s, on) {
    if (s.occupies === on) return;
    s.occupies = on;
    StyleMotion.refresh();
    if (on) s.el.style.setProperty("display", s.inline, s.inlinePriority);
    else s.el.style.setProperty("display", "none", "important");
    s.el.parentElement?.queueSlots?.();
    s.el.popupMask?.sync();
    if (on && this.initialized && this.onShown && !this.restoreQueued) {
      this.restoreQueued = true;
      queueMicrotask(()=>{
        this.restoreQueued = false;
        if (this.nodes.size) this.onShown();
      });
    }
  }
  settle(s, visible) {
    this.active.delete(s);
    this.show(s, visible);
    s.anim?.cancel();
    s.anim = null;
    s.pose = visible ? this.shown : [0, 0, 1, 0];
    s.el.style.pointerEvents = "";
    s.el.popupMask?.sync();
  }
  subtree(s, block, sync, hiding) {
    for (const child of s.children) {
      if (hiding) { PreviewSwipes.cancel(child.el); child.el.onSceneHide?.(); }
      child.blocked = block;
      child.target = this.wants(child);
      if (sync) this.settle(child, child.target);
      else this.active.delete(child);
      this.subtree(child, block || !child.target, sync, hiding);
    }
  }
  expose(s, enteringModal = false) {
    if (!s.observesShow || !s.target || !s.occupies) return;
    if (enteringModal && s.el.onModalEnter) s.el.onModalEnter();
    else s.el.onSceneShow?.();
    for(const child of s.children)this.expose(child, enteringModal);
  }
  finish(s, now, hiding = false) {
    this.settle(s, s.target);
    this.subtree(s, !s.target, true, hiding);
    this.expose(s);
    if (!s.target) s.el.popupMask?.leave(now);
  }
  paint(s, p) {
    s.pose = p;
    const key = {
      translate: p[0] + "px " + p[1] + "px",
      scale: String(p[2]),
      opacity: p[3] * s.base,
    };
    if (!s.anim) {
      s.anim = s.el.animate([key, key], { duration: 1, fill: "both" });
      s.anim.pause();
      s.anim.currentTime = 0;
    } else s.anim.effect.setKeyframes([key, key]);
  }
  step(s, now) {
    if (s.target && now >= s.space) this.show(s, true);
    if (now < s.start) return;
    if(s.target && !s.entered){ s.entered=true;this.expose(s, !!s.el.popupMask); }
    if (now >= s.end + s.hold) {
      this.finish(s, now);
      return;
    }
    let p =
      s.end === s.start ? 1 : Math.min(1, (now - s.start) / (s.end - s.start));
    p = p * p * (3 - 2 * p);
    this.paint(
      s,
      s.from.map((x, i) => x + (s.to[i] - x) * p),
    );
  }
  tick(now) {
    this.maskMotion?.(now);
    for (const s of this.active) this.step(s, now);
  }
  schedule() {
    if ((this.active.size || this.maskMotion) && !this.frame)
      this.frame = requestAnimationFrame((t) => {
        this.frame = 0;
        this.tick(t);
        this.schedule();
      });
  }
  commit(changes, override = this.override, now = performance.now()) {
    this.tick(now);
    const all = !this.initialized || override !== this.override;
    this.initialized = true;
    this.override = override;
    const dirty = [];
    for (const [id, r] of Object.entries(changes)) {
      const s = this.nodes.get(id);
      if (s) {
        s.condition = r.value !== false;
        s.error = r.error;
        if (!all && this.wants(s) !== s.target) dirty.push(s);
      }
    }
    if (!all && !dirty.length) return;
    if (!all) dirty.sort((a, b) => a.order - b.order);
    // SCN mode 3 uses the one-based matrix key rank in word 26.
    // Match only changes from the same commit, including interrupted targets.
    let pages;
    if (!all) for (const s of dirty) {
      if (s.o[23] !== 3 || s.blocked || s.target === undefined) continue;
      pages ??= new Map();
      const group = s.o[22], pair = pages.get(group) || {};
      pair[s.target ? "from" : "to"] = s.o[26];
      pages.set(group, pair);
    }
    const waits = new Map(),
      ranks = new Map();
    for (const enter of [false, true]) {
      if (enter)
        for (const s of this.active) {
          if ((s.o[23] === 1 || s.o[23] === 3) && !this.wants(s) && !s.blocked)
            waits.set(s.o[22], Math.max(waits.get(s.o[22]) || 0, s.end - now));
        }
      for (const s of all ? this.nodes.values() : dirty) {
        if (this.wants(s) !== enter || s.target === enter) continue;
        const first = s.target === undefined,
          running = this.active.has(s);
        s.target = enter;
        s.entered = false;
        if (!first && !enter) {
          PreviewTouch.cancel(s.el);
          PreviewSwipes.cancel(s.el);
          s.el.onSceneHide?.();
        }
        if (s.blocked) {
          if (s.parent.target) this.settle(s, enter);
          continue;
        }
        const lead = enter ? s.el.popupMask?.enter(now) || 0 : 0;
        if ((first && !enter) || (running && s.pose[3] === (enter ? 1 : 0))) {
          this.finish(s, now, !first && !enter);
          continue;
        }
        const o = s.o,
          group = o[22],
          mode = o[23];
        const [configured, ms, distance, drop, scale] = o.slice(enter ? 1 : 6);
        const pair = mode === 3 && pages?.get(group);
        let effect = configured;
        if (pair?.from && pair.to && pair.from !== pair.to && (effect === 4 || effect === 5))
          effect = enter === (pair.to > pair.from) ? 5 : 4;
        const hidden = [
          effect === 4 ? -distance : [5, 8, 9].includes(effect) ? distance : 0,
          effect === 6
            ? -distance
            : [2, 7].includes(effect)
              ? distance
              : effect === 9
                ? drop
                : 0,
          scale / 256,
          0,
        ];
        let delay = lead + (o[enter ? 24 : 25] || 0);
        if ((mode === 1 || mode === 3) && enter)
          delay += Math.max(0, (waits.get(group) || 0) - o[11]);
        if (mode === 2) {
          const key = group * 2 + Number(enter),
            rank = ranks.get(key) || 0;
          delay += rank * o[26];
          ranks.set(key, rank + 1);
        }
        const parent = s.parent?.o,
          fit = parent && parent[0] & 6;
        const grow = fit && enter && !first ? parent[12] : 0,
          shrink = fit && !enter ? parent[13] : 0;
        const fraction = running ? (enter ? 1 - s.pose[3] : s.pose[3]) : 1;
        const duration = Math.max(
          0,
          (effect ? Math.floor(ms * fraction) : 0) + Math.min(0, shrink),
        );
        s.start = now + delay + Math.max(0, grow);
        s.space = now + delay + Math.min(duration, Math.max(0, -grow));
        s.end = s.start + duration;
        s.hold = Math.max(0, shrink);
        s.from = running ? s.pose : enter ? hidden : this.shown;
        s.to = enter ? this.shown : hidden;
        if (s.end + s.hold <= now) {
          this.finish(s, now, !enter);
          continue;
        }
        if (enter && !s.from[3] && s.space > now) this.show(s, false);
        this.subtree(s, true, enter, !enter);
        s.el.style.pointerEvents = "none";
        if (!s.anim) s.base = Number(getComputedStyle(s.el).opacity);
        this.paint(s, s.from);
        this.active.add(s);
        s.el.popupMask?.sync();
        this.step(s, now);
      }
    }
    this.schedule();
  }
}
