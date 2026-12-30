"use strict";
// Preview only. The editor drag handles and canvas selection never register.
// Coordinates are CSS pixels at pointerdown, distances are panel pixels.
const PreviewTouch = (() => {
  let current;
  function cancel(root) {
    if (current && (!root || root.contains(current.node))) current.finish();
  }
  function bind(node, hooks) {
    const owner = preview;
    const valid = p => current === p && live && preview === owner &&
      owner.deviceKey === p.key && node.isConnected && !node.disabled &&
      !node.hidden && (hooks.active?.() ?? true);
    function finish(p) {
      if (current !== p) return;
      current = null;
      clearTimeout(p.timer);
      if (node.hasPointerCapture(p.id)) node.releasePointerCapture(p.id);
      hooks.finish?.(p);
    }
    function hold(p) {
      if (!valid(p)) return finish(p);
      if (p.phase !== "pending") return;
      PreviewSwipes.cancel();
      p.phase = "held";
      hooks.hold(p);
    }
    function repeat(p) {
      if (!valid(p)) return finish(p);
      PreviewSwipes.cancel();
      p.phase = "repeat";
      hooks.repeat(p);
      if (current === p) p.timer = setTimeout(() => repeat(p), hooks.interval);
    }
    node.onpointerdown = e => {
      if (!e.isPrimary || e.button !== 0 || !live || preview !== owner ||
          node.disabled || (hooks.active && !hooks.active())) return;
      e.stopPropagation();
      if (hooks.preventDefault) e.preventDefault();
      cancel();
      node.setPointerCapture(e.pointerId);
      const p = current = {
        node, id:e.pointerId, key:owner.deviceKey, start:performance.now(),
        x:e.clientX, y:e.clientY, scale, phase:"pending",
        finish:() => finish(p),
      };
      hooks.begin?.(p, e);
      if (current !== p) return;
      if (hooks.repeat) p.timer = setTimeout(() => repeat(p), hooks.delay);
      else if (hooks.hold) p.timer = setTimeout(() => hold(p), hooks.holdMS);
    };
    node.onpointermove = node.onpointerup = e => {
      const p = current;
      if (p?.node !== node || p.id !== e.pointerId) return;
      if (!valid(p)) return finish(p);
      const up = e.type === "pointerup";
      const dx = (e.clientX - p.x) / p.scale, dy = (e.clientY - p.y) / p.scale;
      const distance = Math.max(Math.abs(dx), Math.abs(dy));
      if (hooks.axis) {
        if (p.phase === "pending" && distance >= 8) {
          const axis = hooks.axis();
          // A circular control owns both axes after a hit on its ring.
          if (!axis || (axis !== "xy" && (axis === "x" ? Math.abs(dy) >= Math.abs(dx) :
              Math.abs(dx) >= Math.abs(dy)))) return finish(p);
          p.phase = "drag";
          clearTimeout(p.timer);
        }
      } else if (hooks.scroll && distance > 12 && p.phase !== "scroll") {
        p.phase = "scroll";
        clearTimeout(p.timer);
        hooks.disarm?.(p);
      } else if (hooks.tapSlop && distance > 12 && p.phase === "pending") {
        if (!hooks.matrix) return finish(p);
        clearTimeout(p.timer);
        p.phase = "disarmed";
      }
      if (p.phase === "scroll") {
        hooks.scroll(p, e, dy);
      } else {
        if (hooks.matrix) {
          const r = node.getBoundingClientRect();
          if (e.clientX < r.left || e.clientX >= r.right ||
              e.clientY < r.top || e.clientY >= r.bottom) return finish(p);
        }
        if (p.phase === "drag") hooks.drag(p, e, up);
        else if (!up) hooks.move?.(p, e);
        else {
          if (p.phase === "pending" && hooks.hold &&
              performance.now() - p.start >= hooks.holdMS) hold(p);
          if (current === p && p.phase === "pending") hooks.tap?.(p, e);
          if (current === p) hooks.release?.(p, e);
        }
      }
      if (up) finish(p);
    };
    node.onpointercancel = node.onlostpointercapture = e => {
      if (current?.node === node && current.id === e.pointerId) finish(current);
    };
    return () => cancel(node);
  }
  window.addEventListener("blur", () => cancel());
  document.addEventListener("visibilitychange", () => { if (document.hidden) cancel(); });
  return { bind, cancel };
})();
