"use strict";

// Match LVGL 9.6 lv_obj_get_scrollbar_area. The browser retains ownership
// of scrolling. Neither indicator participates in layout, hit testing or drag.
function mountScrollbars(host) {
  host.dataset.scrollAxes = "";
  const style = getComputedStyle(host);
  const values = {
    show_scrollbar: true, width: 4, radius: 2,
    bg_color: 0x94a3b8, bg_opa: 153, opa: 255,
    border_width: 0, border_color: 0, border_opa: 255,
    pad_top: 0, pad_right: 0, pad_bottom: 0, pad_left: 0,
  };
  function thumb(axis) {
    const bar = document.createElement("i");
    bar.dataset.scrollbar = axis;
    bar.setAttribute("aria-hidden", "true");
    bar.style.cssText = "all:initial;position:absolute;display:none;box-sizing:border-box;pointer-events:none;z-index:9";
    host.append(bar);
    return bar;
  }
  const x = thumb("x"), y = thumb("y");
  const isBar = node => node === x || node === y;
  const visible = (mode, range) => mode === "scroll" || (mode === "auto" && range > 0);
  // ROCK 3C uses LV_DPX(10) at LVGL's default 130 DPI.
  function geometry(track, size, range, pos) {
    if (!range) return [0, Math.max(0, track - 1)];
    const length = Math.min(track, Math.max(8, Math.floor(track * size / (size + range))));
    const rest = track - length;
    return [rest - Math.floor(rest * (range - Math.min(range, Math.max(0, Math.round(pos)))) / range), length];
  }
  const color = (rgb, alpha) => "#" + rgb.toString(16).padStart(6, "0") + alpha.toString(16).padStart(2, "0");
  function draw(bar, left, top, width, height) {
    const s = bar.style;
    s.display = width > 0 && height > 0 ? "block" : "none";
    s.left = left + "px";
    s.top = top + "px";
    s.width = width + "px";
    s.height = height + "px";
    s.borderRadius = values.radius + "px";
    s.backgroundColor = color(values.bg_color, values.bg_opa);
    s.opacity = values.opa / 255;
    // LVGL 9.6 uses the mixed fill alpha for the border when part opacity is set.
    const alpha = values.opa < 253 ? values.bg_opa : values.border_opa;
    const border = Math.min(values.border_width, Math.floor(Math.min(width, height) / 2));
    s.border = border + "px solid " + color(values.border_color, alpha);
  }
  let frame = 0, measure = true;
  function paint() {
    frame = 0;
    // Old absolute coordinates must not keep a shortened list scrollable.
    // During ordinary scrolling read geometry before touching the DOM.
    if (measure) x.style.display = y.style.display = "none";
    measure = false;
    const {width, pad_left, pad_right, pad_top, pad_bottom} = values;
    if (!values.show_scrollbar || !width || !host.isConnected || !host.clientWidth || !host.clientHeight) return;
    const w = host.clientWidth, h = host.clientHeight;
    const dx = host.scrollWidth - w, dy = host.scrollHeight - h;
    const hor = visible(style.overflowX, dx), ver = visible(style.overflowY, dy);
    const left = host.scrollLeft, top = host.scrollTop;
    if (!ver) y.style.display = "none";
    if (!hor) x.style.display = "none";
    if (ver) {
      const [offset, length] = geometry(h - pad_top - pad_bottom - (hor ? width : 0), h, dy, top);
      draw(y, left + w - pad_right - width, top + pad_top + offset, width, length);
    }
    if (hor) {
      const [offset, length] = geometry(w - pad_left - pad_right - (ver ? width : 0), w, dx, left);
      draw(x, left + pad_left + offset, top + h - pad_bottom - width, length, width);
    }
  }
  function scroll() {
    if (!frame && values.show_scrollbar) frame = requestAnimationFrame(paint);
  }
  function schedule() {
    measure = true;
    scroll();
  }
  host.updateScrollbar = (prop, value) => {
    values[prop] = value;
    if (!values.show_scrollbar) x.style.display = y.style.display = "none";
    schedule();
  };
  host.addEventListener("scroll", scroll, {passive:true});
  const resize = new ResizeObserver(schedule);
  // Observe direct rows and children only. Avoid listening to text and
  // animation updates inside each control, or our own scrollbar writes.
  const attrs = new MutationObserver(schedule);
  function watch() {
    resize.disconnect();
    attrs.disconnect();
    for (const child of [host, ...host.children]) {
      if (isBar(child)) continue;
      resize.observe(child, {box:"border-box"});
      attrs.observe(child, {attributes:true, attributeFilter:["style","class","hidden","slot"]});
    }
    schedule();
  }
  const content = new MutationObserver(watch);
  content.observe(host, {childList:true});
  watch();
  const dispose = host.widgetDispose;
  host.widgetDispose = () => {
    cancelAnimationFrame(frame);
    host.removeEventListener("scroll", scroll);
    content.disconnect();
    attrs.disconnect();
    resize.disconnect();
    dispose?.();
  };
}
