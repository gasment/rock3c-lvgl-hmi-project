"use strict";

// The overlay is a sibling of the stage. It cannot participate in CSS selectors,
// auto sizing, hit testing or the exported/native object tree.
const LayoutEditor = (() => {
  let canvas,
    hint,
    toggle,
    frame,
    observer,
    hover,
    queued = 0,
    enabled = true;
  const merge = (v) => Object.assign({}, ...(Array.isArray(v) ? v : [v]));
  const num = (v) => parseFloat(v) || 0;
  const rect = (x, y, w, h) => ({ x, y, w, h, right: x + w, bottom: y + h });
  const box = (d) => {
    const r = d.getBoundingClientRect();
    return rect(r.left, r.top, r.width, r.height);
  };
  function groups(n, c) {
    const kind = kinds.get(n.type);
    groupStyles(kind, c);
    const main = kind?.parts?.find((p) => p.native === "main")?.name;
    return main
      ? [
          ["style", c.style],
          ["styles." + main + ".default", c.styles?.[main]?.default],
        ]
      : [
          ["style", c.style],
          ["styles.container", c.styles?.container],
        ];
  }
  function style(n, c = cfg(n)) {
    return Object.assign({}, ...groups(n, c).map(([, v]) => merge(v)));
  }
  function absolute(n) {
    const c = readConfig(n),
      s = style(n, c);
    return c.x != null || c.y != null || s.left != null || s.top != null || s.position === "absolute";
  }
  // Clear competing inline paths when the user explicitly moves to another
  // grid cell. Retain the native placement during Alt drags for later reset.
  function cellPatch(n, cell) {
    const c = cfg(n),
      updates = {};
    for (const [path, group] of groups(n, c)) {
      const props = merge(group);
      for (const key of ["grid-area", "grid-column", "grid-row"])
        if (props[key] != null) updates[path + "." + key] = "";
    }
    for (const axis of ["column", "row", "area"])
      if (c.layout_item?.["grid_" + axis] != null) updates["layout_item.grid_" + axis] = "";
    if (cell?.area) {
      updates[stylePath(kinds.get(n.type), "style.grid-area")] = cell.area;
    } else if (cell) {
      const line = (start, length) => (length > 1 ? start + " / span " + length : start);
      if (cell.col != null) updates["layout_item.grid_column"] = line(cell.col, cell.cols);
      if (cell.row != null) updates["layout_item.grid_row"] = line(cell.row, cell.rows);
    }
    if (Object.keys(updates).length) patch(n, updates);
  }
  const order = (n) => {
    const c = cfg(n);
    return Number(c.layout_item?.order ?? merge(c.styles?.flex_item).order) || 0;
  };
  const editable = (n) => !["group", "component"].includes(n.type);
  // A fixed Flex host may still have implicit placements from a fresh draft.
  // Capture them before an edit so siblings don't flow into a vacated cell.
  // Always run this inside change() so undo includes the entire operation.
  function pinSlots(parent) {
    while (parent?.type === "group") parent = treeView.nodes.get(parent.uid)?.parent?.n;
    const host = parent && !isRoot(parent) && root.getElementById(parent.id);
    if (!host?.fixedFlex) return;
    for (const d of host.children) {
      const n = treeView.nodes.get(d.dataset.uid)?.n;
      if (!n || !editable(n) || d.style.position === "absolute" || d.dataset.emptyLabel) continue;
      const c = cfg(n),
        s = style(n, c);
      if (
        (c.layout_item?.grid_row ?? s["grid-row"]) != null &&
        (c.layout_item?.grid_column ?? s["grid-column"]) != null
      )
        continue;
      const cell = readCell(d);
      if (cell.row && cell.col) cellPatch(n, cell);
    }
  }
  // Reuse the sorted priority values, including ties. A move should not
  // discard a user's custom order on unaffected siblings.
  function syncOrder(parent, sortTree = false) {
    const list = parent.children || [];
    const auto = list.filter((n) => editable(n) && !absolute(n));
    const priorities = new Map(auto.map((n) => [n, order(n)]));
    const sorted = [...auto].sort((a, b) => priorities.get(a) - priorities.get(b));
    if (sortTree) {
      let i = 0;
      parent.children = list.map((n) => (priorities.has(n) ? sorted[i++] : n));
    } else {
      auto.forEach((n, i) => {
        const v = priorities.get(sorted[i]);
        if (priorities.get(n) !== v) patch(n, { "layout_item.order": v });
      });
    }
  }
  // Keep implicit placement implicit. Move the explicit reservations with
  // the target tree slots when reordering siblings in a grid.
  function gridOrder(parent, moved, index) {
    const host = root.getElementById(layoutHost(parent)?.id);
    if (!host || getComputedStyle(host).display !== "grid" || !editable(moved) || absolute(moved)) return;
    const list = parent.children;
    const before = list.filter((n) => editable(n) && !absolute(n));
    const next = list.filter((n) => n !== moved);
    next.splice(index, 0, moved);
    const after = next.filter((n) => before.includes(n));
    if (host.fixedFlex) {
      // Reorder origins, not spans. Validate the complete permutation before
      // writing even implicit positions, so a rejected move is a true no-op.
      const g = measure(host);
      const items = new Map(g.items.filter((it) => !it.fixed && it.node).map((it) => [it.node.n, it]));
      const changed = new Map();
      const origins = new Map(before.map((n) => [n, items.get(n)?.cell]));
      for (const [i, n] of after.entries()) {
        if (n === before[i]) continue;
        const own = origins.get(n), pos = origins.get(before[i]);
        if (!own || !pos) {
          status("无法确定槽位，请等待布局刷新后重试", true);
          return false;
        }
        changed.set(n, { ...own, row: pos.row, col: pos.col });
      }
      const reserved = new Set();
      for (const [n, c] of changed) {
        if (!inSlots(g, c) || !everySlot(c, (key) => {
          const occupant = g.used.get(key);
          if (reserved.has(key) || (occupant && !changed.has(occupant.node?.n))) return false;
          reserved.add(key);
          return true;
        })) {
          status("排序后跨格范围越界或重叠，请先调整槽位", true);
          return false;
        }
      }
      pinSlots(parent);
      for (const [n, cell] of changed) cellPatch(n, cell);
      return;
    }
    const placements = before.map((n) => {
      const c = cfg(n),
        s = style(n, c);
      const area = s["grid-area"] ?? c.layout_item?.grid_area;
      if (area) return { area };
      const col = s["grid-column"] ?? c.layout_item?.grid_column;
      const row = s["grid-row"] ?? c.layout_item?.grid_row;
      return col != null || row != null ? { col, row } : null;
    });
    after.forEach((n, i) => {
      if (n === before[i] || (!placements[i] && !placements[before.indexOf(n)])) return;
      cellPatch(n, placements[i]);
    });
  }
  function slotNumber(g, row, col) {
    return g.host.fixedFlex?.direction.startsWith("column")
      ? (col - 1) * g.y.length + row
      : (row - 1) * g.x.length + col;
  }
  function sortSlots(parent) {
    const host = root.getElementById(parent.id);
    if (!host?.fixedFlex) return;
    const positions = new Map();
    const { direction } = host.fixedFlex;
    const sign = direction.endsWith("reverse") ? -1 : 1;
    for (const n of parent.children || []) {
      if (!editable(n) || absolute(n)) continue;
      const c = cfg(n),
        s = style(n, c);
      const row = num(s["grid-row"] ?? c.layout_item?.grid_row);
      const col = num(s["grid-column"] ?? c.layout_item?.grid_column);
      if (row && col)
        positions.set(n, sign * (direction.startsWith("column") ? col * 100 + row : row * 100 + col));
    }
    sortByPosition(parent, positions);
  }
  function sortByPosition(parent, positions) {
    const list = parent.children;
    const sorted = list.filter((v) => positions.has(v)).sort((a, b) => positions.get(a) - positions.get(b));
    let i = 0;
    parent.children = list.map((v) => (positions.has(v) ? sorted[i++] : v));
    syncOrder(parent);
  }
  function sortCells(parent, g, n, cell, swap, original) {
    const positions = new Map();
    const sign = g.host.fixedFlex?.direction.endsWith("reverse") ? -1 : 1;
    const position = (c) => sign * slotNumber(g, c.row, c.col);
    for (const it of g.items) {
      if (it.node?.parent !== parent || it.fixed) continue;
      const c = it === swap ? original : it.cell;
      positions.set(it.node.n, position(c));
    }
    positions.set(n, position(cell));
    sortByPosition(parent.n, positions);
  }
  function full(p) {
    p = layoutHost(p);
    const host = p && !isRoot(p) && root.getElementById(p.id);
    if (host?.flexSlots && getComputedStyle(host).display === "flex") {
      const { rows, columns } = host.flexSlots;
      if (
        !rows ||
        !columns ||
        Array.from(host.children).filter(
          (d) => d.dataset.widget && !d.dataset.emptyLabel && d.style.position !== "absolute",
        ).length <
          rows * columns
      )
        return false;
      status(p.id + " · Flex 槽位已满，请增加行列或释放槽位", true);
      return true;
    }
    if (!host || getComputedStyle(host).display !== "grid") return false;
    // Inferred axes are allowed to expand, even when the current tracks are full.
    if (!host.fixedGrid && !host.fixedFlex) return false;
    const g = measure(host);
    if (canExtend(g)) return false;
    if (g.used.size < g.x.length * g.y.length) return false;
    status(
      p.id +
        (host.fixedFlex ? " · Flex 槽位已满，请增加行列或释放槽位" : " · 网格已满，请增加行列或释放单元格"),
      true,
    );
    return true;
  }
  function container(d) {
    if (!d?.dataset?.uid || !treeView.nodes.get(d.dataset.uid)?.kind?.children) return false;
    return ["flex", "grid"].includes(getComputedStyle(d).display);
  }
  function active() {
    const n = treeView.nodes.get(selected);
    if (!n || n.hidden) return;
    const d = root.getElementById(n.n.id);
    if (container(d)) return d;
    if (container(d?.parentElement)) return d.parentElement;
  }
  function content(host, s) {
    const r = box(host);
    const x = num(s.paddingLeft),
      y = num(s.paddingTop);
    return rect(
      r.x + (host.clientLeft + x - host.scrollLeft) * scale,
      r.y + (host.clientTop + y - host.scrollTop) * scale,
      (host.clientWidth - x - num(s.paddingRight)) * scale,
      (host.clientHeight - y - num(s.paddingBottom)) * scale,
    );
  }
  // The computed template contains actual px track sizes, including auto
  // and repeat(). Include distributed free space between fixed tracks.
  function tracks(raw, start, length, gap, align) {
    const sizes = Array.from(raw.matchAll(/([\d.]+)px/g), (m) => Number(m[1]) * scale);
    const count = sizes.length;
    gap = num(gap) * scale;
    const spare = length - sizes.reduce((a, b) => a + b, 0) - gap * (count - 1);
    if (align === "center") start += spare / 2;
    if (align === "end" || align === "flex-end") start += spare;
    if (spare > 0 && count > 0) {
      if (align === "space-between" && count > 1) gap += spare / (count - 1);
      if (align === "space-around") {
        gap += spare / count;
        start += spare / (2 * count);
      }
      if (align === "space-evenly") {
        gap += spare / (count + 1);
        start += spare / (count + 1);
      }
    }
    return sizes.map((size) => {
      const at = start;
      start += size + gap;
      return { at, size, end: at + size };
    });
  }
  function readCell(d) {
    const s = getComputedStyle(d);
    const span = (start, end) =>
      end.startsWith("span ") ? num(end.slice(5)) || 1 : Math.max(1, num(end) - num(start));
    return {
      col: num(s.gridColumnStart),
      row: num(s.gridRowStart),
      cols: span(s.gridColumnStart, s.gridColumnEnd),
      rows: span(s.gridRowStart, s.gridRowEnd),
    };
  }
  function gridBox(g, c) {
    const left = g.x[c.col - 1],
      top = g.y[c.row - 1],
      right = g.x[c.col + c.cols - 2],
      bottom = g.y[c.row + c.rows - 2];
    if (left && top && right && bottom)
      return rect(left.at, top.at, right.end - left.at, bottom.end - top.at);
  }
  // Use viewport coordinates throughout, just like getBoundingClientRect and
  // pointer events. Only unoccupied slots need a size estimate.
  function presetCells(g, items, width, height) {
    const row = g.dir.startsWith("row");
    const per = row ? width : height;
    const lines = row ? height : width;
    const cells = items.map((it) => it.r);
    if (cells.length === width * height) return cells;
    const [mainGap, crossGap] = (row ? g.gap : [...g.gap].reverse()).map((v) => v * scale);
    const [x, y, w, h, right, bottom] = row
      ? ["x", "y", "w", "h", "right", "bottom"]
      : ["y", "x", "h", "w", "bottom", "right"];
    const make = (a, b, u, v) => (row ? rect(a, b, u, v) : rect(b, a, v, u));
    const bounds = g.area;
    // An empty host has no reference dimensions. Keep a visible initial grid.
    if (!cells.length) {
      const dx = Math.min(mainGap, bounds[w] / (2 * per));
      const dy = Math.min(crossGap, bounds[h] / (2 * lines));
      const u = (bounds[w] + dx) / per,
        v = (bounds[h] + dy) / lines;
      for (let i = 0; i < lines; i++)
        for (let j = 0; j < per; j++) cells.push(make(bounds[x] + j * u, bounds[y] + i * v, u - dx, v - dy));
      return cells;
    }
    // End-aligned tracks may have room only on the leading side. A grow
    // item can consume the entire line: reserve a narrow insertion strip
    // over its trailing edge without changing the item's outline or layout.
    function remaining(lo, hi, first, last, gap, count, size) {
      const before = first - lo,
        after = hi - last;
      const leading = after < count * (size + gap) && before > after;
      const space = Math.max(0, leading ? before : after);
      if (space < count * 3) {
        const edge = Math.min(hi, last);
        const strip = Math.min(count * 16, size / 4, Math.max(0, edge - lo));
        return { at: edge - strip, step: strip / count, size: strip / count };
      }
      gap = Math.min(gap, space / (2 * count));
      const step = Math.min(size + gap, space / count);
      return { at: leading ? first - count * step : last + gap, step, size: step - gap };
    }
    const last = items.at(-1);
    const line = (it) => (it.d.assignedSlot ? box(it.d.assignedSlot) : it.r);
    const tail = line(last);
    const partial = items.length % per;
    if (partial) {
      const start = cells.length - partial;
      const margin = getComputedStyle(last.d);
      const gap =
        mainGap +
        scale *
          (row
            ? num(margin.marginLeft) + num(margin.marginRight)
            : num(margin.marginTop) + num(margin.marginBottom));
      const free = remaining(
        bounds[x],
        bounds[right],
        cells[start][x],
        last.r[right],
        Math.max(0, gap),
        per - partial,
        last.r[w],
      );
      for (let j = partial; j < per; j++)
        cells.push(make(free.at + (j - partial) * free.step, last.r[y], free.size, last.r[h]));
    }
    const filled = cells.length / per;
    if (filled < lines) {
      // Repeat the last complete line, including nonuniform main-axis sizes
      // and alignment offsets. A lone partial line was completed above.
      const base = Math.max(0, Math.floor(items.length / per) - 1) * per;
      const template = line(items[base]);
      const free = remaining(
        bounds[y],
        bounds[bottom],
        line(items[0])[y],
        tail[bottom],
        crossGap,
        lines - filled,
        template[h],
      );
      const ratio = template[h] ? free.size / template[h] : 1;
      for (let i = filled; i < lines; i++) {
        const origin = free.at + (i - filled) * free.step;
        for (let j = 0; j < per; j++) {
          const ref = cells[base + j];
          cells.push(make(ref[x], origin + (ref[y] - template[y]) * ratio, ref[w], ref[h] * ratio));
        }
      }
    }
    return cells;
  }
  function preset(g, source) {
    const { rows, columns } = g.host.flexSlots;
    const items = g.items.filter((it) => !it.fixed);
    if (g.dir.endsWith("reverse")) items.reverse();
    const used = items.length;
    const current = items.findIndex((it) => it.d === source);
    const count = Math.max(1, used + (source && current < 0 ? 1 : 0));
    const width = columns || Math.ceil(count / rows);
    const height = rows || Math.ceil(count / columns);
    const capacity = width * height;
    const cells = presetCells(g, items, width, height);
    const cell = (i) => cells[i];
    // Prefer the actual rectangle under the pointer. In a gap or trailing
    // whitespace use the closest target, including partial and reversed lines.
    const index = (px, py) => {
      let best = Infinity,
        at = 0;
      // Empty insertion strips are drawn last, so hit-test them first.
      for (let i = cells.length - 1; i >= 0; i--) {
        const r = cells[i];
        const dx = Math.max(0, r.x - px, px - r.right);
        const dy = Math.max(0, r.y - py, py - r.bottom);
        const dist = dx * dx + dy * dy;
        if (!dist) return i;
        if (dist <= best) {
          best = dist;
          at = i;
        }
      }
      return at;
    };
    return { items, used, current, width, height, capacity, cell, index, fixed: !!(rows && columns) };
  }
  function canExtend(g) {
    const preset = g.host.fixedFlex;
    return preset && ((!preset.rows && g.y.length < 64) || (!preset.columns && g.x.length < 64));
  }
  function inSlots(g, cell) {
    const { rows, columns } = g.host.fixedFlex;
    const fits = (start, span, limit) =>
      Number.isInteger(start) && start >= 1 && Number.isInteger(span) && span >= 1 && start + span - 1 <= (limit || 64);
    return fits(cell.row, cell.rows, rows) && fits(cell.col, cell.cols, columns);
  }
  function everySlot(cell, check) {
    for (let y = cell.row; y < cell.row + cell.rows; y++)
      for (let x = cell.col; x < cell.col + cell.cols; x++)
        if (!check(y * 100 + x)) return false;
    return true;
  }
  // Used by copy and tree moves. The automatic axis can grow up to the
  // native track limit. Reverse flow reverses the item list, not the axes.
  function firstFixedSlot(parent, cols = 1, rows = 1) {
    const host = parent && root.getElementById(parent.id);
    if (!host?.fixedFlex) return null;
    const { direction, rows: height, columns: width } = host.fixedFlex;
    const g = measure(host);
    if (!inSlots(g, { col: 1, row: 1, cols, rows })) return null;
    const vertical = direction.startsWith("column");
    const nx = (width || 64) - cols + 1, ny = (height || 64) - rows + 1;
    for (let i = 1; i <= (vertical ? nx : ny); i++)
      for (let j = 1; j <= (vertical ? ny : nx); j++) {
        const cell = { col: vertical ? i : j, row: vertical ? j : i, cols, rows };
        if (everySlot(cell, (key) => !g.used.has(key))) return cell;
      }
    return null;
  }
  // A swap moves both origins while preserving each item's own rectangle.
  // Only an occupied starting point requests a swap. A trailing edge that
  // would cover another item must never silently displace it.
  function planSlots(g, source, cell, allowSwap) {
    const old = g.items.find((it) => it.d === source && !it.fixed)?.cell;
    const occupant = g.used.get(cell.row * 100 + cell.col);
    const swap = allowSwap && old && occupant && occupant.d !== source ? occupant : null;
    let original;
    if (swap) {
      if (!swap.node || swap.node.hidden || !editable(swap.node.n))
        return { cell, error: "目标已占用，请选择空格" };
      cell = { ...cell, col: swap.cell.col, row: swap.cell.row };
      original = { ...swap.cell, col: old.col, row: old.row };
    }
    if (!inSlots(g, cell) || (swap && !inSlots(g, original)))
      return { cell, error: "跨度超出槽位范围" };
    const free = (key) => {
      const it = g.used.get(key);
      return !it || it.d === source || it === swap;
    };
    if (!everySlot(cell, free)) return { cell, error: "目标已占用或与其他格重叠，请选择空格" };
    if (swap) {
      const overlap =
        cell.col < original.col + original.cols && original.col < cell.col + cell.cols &&
        cell.row < original.row + original.rows && original.row < cell.row + cell.rows;
      if (overlap || !everySlot(original, free)) return { cell, error: "交换后槽位重叠，请选择其他位置" };
    }
    return { cell, swap, original };
  }
  function fixedSlotPlan(parent, item, cell, allowSwap) {
    const host = root.getElementById(parent.id);
    if (!host?.fixedFlex) return { error: "请等待布局刷新后重试" };
    const plan = planSlots(measure(host), root.getElementById(item.id), cell, allowSwap);
    return { cell: plan.cell, swap: plan.swap?.node.n, swapCell: plan.original, error: plan.error };
  }
  // A content-sized Grid can report 0px for an entire run of empty tracks.
  // Give them drop targets in the gap, borrowing an edge of the adjacent
  // tracks if necessary. These rectangles exist only in the editor overlay.
  function revealCollapsed(axis, lo, hi) {
    for (let i = 0; i < axis.length;) {
      if (axis[i].size > 0) {
        i++;
        continue;
      }
      const start = i,
        left = axis[i - 1];
      while (i < axis.length && !axis[i].size) i++;
      const right = axis[i],
        count = i - start;
      let at = left?.end ?? lo,
        end = right?.at ?? hi;
      const needed = Math.max(0, count * 12 - (end - at));
      if (left) {
        const trim = Math.min(left.size / 4, right ? needed / 2 : needed);
        left.size -= trim;
        at = left.end -= trim;
      }
      if (right) {
        const trim = Math.min(right.size / 4, left ? needed / 2 : needed);
        right.size -= trim;
        end = right.at += trim;
      }
      const size = Math.max(0, end - at) / count;
      for (let j = start; j < i; j++) {
        axis[j] = { at, size, end: at + size };
        at += size;
      }
    }
  }
  // During a drag, expose a small strip for the next automatic track. Keep
  // the actual grid unchanged so hovering cannot trigger a layout feedback loop.
  function extension(g, source) {
    if (!source || !canExtend(g)) return;
    const vertical = !g.host.fixedFlex.rows;
    const axis = vertical ? g.y : g.x;
    const last = axis.at(-1);
    if (!last) return;
    const end = vertical
      ? g.area.bottom + g.host.scrollTop * scale
      : g.area.right + g.host.scrollLeft * scale;
    if (last.end > end + 1) return;
    const free = end - last.end;
    const append =
      (source.parentElement !== g.host || source.style.position === "absolute") &&
      g.x.length * g.y.length === g.used.size;
    const size = free >= 10 ? Math.min(free, 20) : append ? last.size : Math.min(last.size / 4, 16);
    if (size <= 0) return;
    const at = free >= 10 ? last.end : last.end - size;
    return { vertical, track: { at, size, end: at + size } };
  }
  function measure(host, source) {
    const s = getComputedStyle(host),
      area = content(host, s);
    const items = Array.from(host.children)
      .filter((d) => d.dataset.widget && !d.dataset.emptyLabel)
      .map((d) => ({
        d,
        node: treeView.nodes.get(d.dataset.uid),
        r: box(d),
        fixed: d.style.position === "absolute",
      }));
    const g = {
      host,
      area,
      items,
      mode: s.display,
      dir: host.layoutDirection || s.flexDirection,
      gap: [num(s.columnGap), num(s.rowGap)],
    };
    if (g.mode === "flex" && host.flexSlots) {
      // A scrolling list should expose its last targets at the scroll end.
      // Keep clipped axes confined to the reachable content area.
      const extra = (overflow, size) => (["auto", "scroll"].includes(overflow) ? size * scale : 0);
      g.area = rect(
        area.x,
        area.y,
        area.w + extra(s.overflowX, host.scrollWidth - host.clientWidth),
        area.h + extra(s.overflowY, host.scrollHeight - host.clientHeight),
      );
      g.slots = preset(g, source);
    }
    if (g.mode === "grid") {
      g.x = tracks(s.gridTemplateColumns, area.x, area.w, s.columnGap, s.justifyContent);
      g.y = tracks(s.gridTemplateRows, area.y, area.h, s.rowGap, s.alignContent);
      if (host.fixedFlex) {
        revealCollapsed(g.x, area.x, area.right);
        revealCollapsed(g.y, area.y, area.bottom);
      }
      g.names = new Map();
      const rows = Array.from((host.gridNames || "").matchAll(/["']([^"']+)["']/g), (m) =>
        m[1].trim().split(/\s+/),
      );
      rows.forEach((row, y) =>
        row.forEach((name, x) => {
          if (/^\.+$/.test(name)) return;
          const c = g.names.get(name) || { area: name, col: x + 1, row: y + 1 };
          c.cols = x + 2 - c.col;
          c.rows = y + 2 - c.row;
          g.names.set(name, c);
        }),
      );
      g.used = new Map();
      for (const it of items)
        if (!it.fixed) {
          const c = (it.cell = readCell(it.d));
          for (let y = c.row; y < c.row + c.rows; y++)
            for (let x = c.col; x < c.col + c.cols; x++) g.used.set(y * 100 + x, it);
        }
      g.extra = extension(g, source);
    }
    return g;
  }
  function flexSlot(g, source, x, y) {
    const row = g.dir.startsWith("row"),
      reverse = g.dir.endsWith("reverse");
    if (g.slots) {
      const s = g.slots;
      const slot = s.index(x, y);
      const marker = s.cell(slot);
      if (s.current < 0 && s.fixed && s.used >= s.capacity) return { marker, error: "Flex 槽位已满" };
      const rest = s.items.filter((it) => it.d !== source);
      const landed = Math.min(slot, rest.length);
      return {
        marker,
        slot,
        landed,
        noop: landed === s.current,
        anchor: rest[landed] || rest.at(-1),
        after: landed === rest.length ? !reverse : reverse,
      };
    }
    const candidates = g.items.filter((it) => !it.fixed && it.d !== source && !it.node?.hidden);
    let best = Infinity,
      bestLine = Infinity,
      slot;
    for (const it of candidates) {
      const r = it.r;
      for (const after of [false, true]) {
        const end = after !== reverse;
        const p = row ? (end ? r.right : r.x) : end ? r.bottom : r.y;
        const main = (row ? x : y) - p;
        const cross = row ? Math.max(r.y - y, 0, y - r.bottom) : Math.max(r.x - x, 0, x - r.right);
        const dist = Math.abs(main);
        if (cross > bestLine || (cross === bestLine && dist >= best)) continue;
        bestLine = cross;
        best = dist;
        slot = { anchor: it, after, marker: row ? rect(p - 1.5, r.y, 3, r.h) : rect(r.x, p - 1.5, r.w, 3) };
      }
    }
    if (slot) return slot;
    const a = g.area;
    return { marker: row ? rect(a.x, a.y, 3, a.h) : rect(a.x, a.y, a.w, 3) };
  }
  // All future tracks share a narrow append strip while dragging. Show the
  // complete target on the fixed axis without resizing the actual layout.
  function slotMarker(g, cell) {
    if (!cell) return;
    const edge = (tracks, i, vertical) =>
      tracks[i - 1] || (g.extra?.vertical === vertical && g.extra.track) || tracks.at(-1);
    const left = edge(g.x, cell.col, false), top = edge(g.y, cell.row, true);
    const right = edge(g.x, cell.col + cell.cols - 1, false);
    const bottom = edge(g.y, cell.row + cell.rows - 1, true);
    if (left && top && right && bottom)
      return rect(left.at, top.at, right.end - left.at, bottom.end - top.at);
  }
  function gridSlot(g, source, x, y) {
    let col = g.x.findIndex((t) => x >= t.at && x <= t.end) + 1;
    let row = g.y.findIndex((t) => y >= t.at && y <= t.end) + 1;
    if (g.extra) {
      const { vertical, track } = g.extra;
      const p = vertical ? y : x;
      if (p >= track.at && p <= track.end && (vertical ? col : row)) {
        if (vertical) row = g.y.length + 1;
        else col = g.x.length + 1;
      }
    }
    if (!col || !row) return { error: "请落在网格内，避开间距" };
    const contains = (c) => col >= c.col && col < c.col + c.cols && row >= c.row && row < c.row + c.rows;
    const old =
      source.parentElement === g.host && source.style.position !== "absolute" ? readCell(source) : null;
    const span =
      source.parentElement &&
      getComputedStyle(source.parentElement).display === "grid" &&
      source.style.position !== "absolute"
        ? readCell(source)
        : null;
    if (g.host.fixedFlex) {
      const cell = { col, row, cols: span?.cols || 1, rows: span?.rows || 1 };
      const plan = planSlots(g, source, cell, true);
      plan.noop = old?.col === col && old?.row === row;
      plan.marker = slotMarker(g, plan.cell);
      plan.swapMarker = slotMarker(g, plan.original);
      return plan;
    }
    const occupant = g.used.get(row * 100 + col);
    const named = [...g.names.values()].find(contains);
    let cell = named || { col, row, cols: span?.cols || 1, rows: span?.rows || 1 };
    if (occupant?.d === source && old) return { noop: true, marker: gridBox(g, old) };
    if (occupant && occupant.d !== source && !named && old) cell = occupant.cell;
    const marker = gridBox(g, cell);
    if (!marker) return { error: "跨度超出网格范围", marker: gridBox(g, { col, row, cols: 1, rows: 1 }) };
    const hits = new Set();
    for (let j = 0; j < cell.rows; j++)
      for (let i = 0; i < cell.cols; i++) {
        const other = g.used.get((cell.row + j) * 100 + cell.col + i);
        if (other && other.d !== source) hits.add(other);
      }
    const [swap] = hits;
    if (swap) {
      if (
        !old ||
        hits.size > 1 ||
        !swap.node ||
        swap.node.hidden ||
        swap.cell.col !== cell.col ||
        swap.cell.row !== cell.row ||
        swap.cell.cols !== cell.cols ||
        swap.cell.rows !== cell.rows
      )
        return { marker, error: "目标已占用或与其他格重叠，请选择空格" };
      const original = [...g.names.values()].find(
        (c) => c.col === old.col && c.row === old.row && c.rows === old.rows && c.cols === old.cols,
      );
      return { marker, cell, swap, original: original || old };
    }
    return { marker, cell };
  }
  function target(source, e) {
    const src = treeView.nodes.get(source.dataset.uid);
    if (!src) return;
    // Pointer capture fixes event.target. Hit test the shadow tree underneath
    // the dragged item and reject descendants, locked roots and other forests.
    const hits = root.elementsFromPoint(e.clientX, e.clientY);
    // A sibling may itself contain a Grid or Flex layout. Inside a fixed
    // slot panel the sibling's entire cell is the swap target.
    const own = source.parentElement;
    if (own?.fixedFlex && source.style.position !== "absolute" && hits.includes(own)) {
      const first = hits.findIndex((d) => own.contains(d));
      hits.splice(hits.indexOf(own), 1);
      hits.splice(first, 0, own);
    }
    for (const host of hits) {
      if (source.contains(host) || !container(host)) continue;
      const parent = treeView.nodes.get(host.dataset.uid);
      if (!treeView.acceptsParent(src, parent) || parent.hidden) continue;
      if (
        !host.flexSlots &&
        !host.fixedFlex &&
        source.parentElement === host &&
        source.style.position === "absolute"
      )
        return;
      const g = measure(host, source);
      const slot =
        g.mode === "grid"
          ? gridSlot(g, source, e.clientX, e.clientY)
          : flexSlot(g, source, e.clientX, e.clientY);
      if (slot.anchor && !slot.anchor.node) slot.error = "组件内部不可插入，请在容器树调整";
      return { parent, src, g, source, clientX: e.clientX, clientY: e.clientY, ...slot };
    }
  }
  function hoverAt(source, e) {
    hover = target(source, e);
    schedule();
    return hover;
  }
  function drop(plan) {
    if (!plan || plan.noop || plan.error) {
      update();
      if (plan?.error) status(plan.error, true);
      return;
    }
    let { src, parent, g, anchor, after, swap, original, cell } = plan;
    if (anchor) parent = anchor.node.parent;
    else if (src.parent.n.type === "group" && root.getElementById(src.n.id)?.parentElement === g.host)
      parent = src.parent;
    if (!treeView.acceptsParent(src, parent)) {
      update();
      return;
    }
    change(() => {
      const n = src.n;
      selected = n.uid;
      pinSlots(src.parent.n);
      if (src.parent !== parent) pinSlots(parent.n);
      if (src.parent !== parent || ((g.slots || g.host.fixedFlex) && absolute(n))) {
        setPlacement(n, { x: "", y: "" });
        cellPatch(n);
      }
      if (cell) {
        cellPatch(n, cell);
        if (swap) cellPatch(swap.node.n, original);
      }
      if (!cell || src.parent !== parent) {
        const from = src.parent.n.children;
        from.splice(from.indexOf(n), 1);
        if (!cell) syncOrder(parent.n, true);
        const list = (parent.n.children ??= []);
        const index = anchor ? list.indexOf(anchor.node.n) + Number(after) : list.length;
        list.splice(index, 0, n);
        if (!cell) syncOrder(parent.n);
      }
      if (cell) sortCells(parent, g, n, cell, swap, original);
      treeView.expand(parent);
    });
    $("tree").querySelector(".tree-item.active")?.scrollIntoView({ block: "nearest" });
  }
  function schedule() {
    if (!queued)
      queued = requestAnimationFrame(() => {
        queued = 0;
        paint();
      });
  }
  function reset() {
    observer.disconnect();
    hover = null;
    toggle.hidden = live;
    if (queued) cancelAnimationFrame(queued);
    queued = 0;
    const host = !live && active();
    // Keep the guides on the current scene during the debounced render.
    // A new measurement replaces them when the next scene is mounted.
    if (!host) canvas.hidden = hint.hidden = true;
    else schedule();
    return host;
  }
  function refresh() {
    const host = reset();
    if (!host) return;
    observer.observe(host);
    for (const d of host.children) if (d.dataset.uid) observer.observe(d);
    for (let p = host.parentElement; p; p = p.parentElement) observer.observe(p);
  }
  function message(text, warning = false) {
    hint.textContent = text;
    hint.hidden = !text;
    hint.toggleAttribute("data-warning", !!warning);
  }
  function overlaps(items) {
    const sorted = items
      .map((it) => it.r)
      .filter((r) => r.w > 1 && r.h > 1)
      .sort((a, b) => a.y - b.y);
    for (let i = 0; i < sorted.length; i++) {
      const a = sorted[i];
      for (let j = i + 1; j < sorted.length && sorted[j].y < a.bottom - 1; j++) {
        const b = sorted[j];
        if (a.right > b.x + 1 && b.right > a.x + 1) return true;
      }
    }
    return false;
  }
  function paint() {
    if (live) return;
    const host = hover?.g.host || active();
    if (live || !host?.isConnected) {
      canvas.hidden = hint.hidden = true;
      return;
    }
    const g = hover?.g || measure(host);
    const b = box(frame);
    const grid = g.mode === "grid";
    const automatic = g.items.filter((it) => !it.fixed);
    let detail = grid
      ? "Grid · " +
        g.x.length +
        " 列 × " +
        g.y.length +
        " 行 · " +
        (g.x.length * g.y.length - g.used.size) +
        " 空格"
      : "Flex · " + g.dir + " · " + automatic.length + " 项";
    if (grid && host.fixedFlex) {
      detail =
        "Flex · 保留空槽 · " +
        g.y.length +
        " 行 × " +
        g.x.length +
        " 列 · " +
        (g.x.length * g.y.length - g.used.size) +
        " 空槽";
      if (canExtend(g)) detail += host.fixedFlex.rows ? " · 自动扩列" : " · 自动扩行";
      else if (g.x.length * g.y.length === g.used.size) detail += " · Flex 槽位已满";
      if (hover?.cell) detail += " · 第 " + slotNumber(g, hover.cell.row, hover.cell.col) + " 槽";
    } else if (g.slots) {
      const { width, height, used, capacity, fixed } = g.slots;
      detail = "Flex · " + height + " 行 × " + width + " 列 · 已用 " + used + "/" + capacity;
      if (!fixed) detail += g.host.flexSlots.rows ? " · 自动扩列" : " · 自动扩行";
      else if (used >= capacity) detail += " · Flex 槽位已满";
      if (hover?.slot != null) {
        detail += " · 第 " + (hover.slot + 1) + " 槽";
        if (hover.landed !== hover.slot) detail += " → 第 " + (hover.landed + 1) + " 位";
      } else detail += " · 按序补位";
    }
    detail += " · 列距 " + g.gap[0] + " / 行距 " + g.gap[1] + " px";
    const r = box(host),
      warn = [];
    if (host.scrollWidth > host.clientWidth + 1) warn.push("水平溢出");
    if (host.scrollHeight > host.clientHeight + 1) warn.push("垂直溢出");
    if (grid && !host.fixedFlex && g.x.length * g.y.length === g.used.size)
      detail += host.fixedGrid ? " · 网格已满" : " · 自动扩展";
    if (overlaps(automatic)) warn.push("自动排布子项重叠");
    if (
      grid &&
      automatic.some((it) => {
        const c = gridBox(g, it.cell);
        return (
          c &&
          (it.r.x < c.x - 1 || it.r.y < c.y - 1 || it.r.right > c.right + 1 || it.r.bottom > c.bottom + 1)
        );
      })
    )
      warn.push("子项超出单元格");
    if (hover?.error) warn.unshift(hover.error);
    if (hover?.swap) detail += " · 交换 " + hover.swap.d.id;
    if (hover?.anchor && !g.slots)
      detail += " · 插入 " + hover.anchor.d.id + (hover.after ? " 之后" : " 之前");
    if (hover?.cell) detail += " · " + (hover.cell.area || hover.cell.row + " 行 " + hover.cell.col + " 列");
    if (hover?.cell && (hover.cell.cols > 1 || hover.cell.rows > 1))
      detail += " · 跨 " + hover.cell.rows + " 行 × " + hover.cell.cols + " 列";
    message([detail, ...warn].join(" · "), warn.length);
    canvas.hidden = !enabled && !hover;
    if (canvas.hidden) return;
    const ratio = Math.min(2, devicePixelRatio);
    const w = Math.round(b.w * ratio),
      h = Math.round(b.h * ratio);
    if (!w || !h) return;
    if (canvas.width !== w || canvas.height !== h) {
      canvas.width = w;
      canvas.height = h;
    }
    const ctx = canvas.getContext("2d");
    ctx.setTransform(ratio, 0, 0, ratio, -b.x * ratio, -b.y * ratio);
    ctx.clearRect(b.x, b.y, b.w + 1, b.h + 1);
    ctx.save();
    const clip = (d) => {
      const a = box(d);
      ctx.beginPath();
      ctx.rect(a.x, a.y, a.w, a.h);
      ctx.clip();
    };
    for (let p = host; p; p = p.parentElement)
      if (p === host || getComputedStyle(p).overflow !== "visible") clip(p);
    const outline = (a, color, fill) => {
      if (!a || a.w <= 0 || a.h <= 0) return;
      if (fill) {
        ctx.fillStyle = fill;
        ctx.fillRect(a.x, a.y, a.w, a.h);
      }
      ctx.strokeStyle = color;
      ctx.strokeRect(a.x + 0.5, a.y + 0.5, a.w - 1, a.h - 1);
    };
    const tag = (a, name, color = "#145171") => {
      if (!a || a.w < 12 || a.h < 10) return;
      ctx.font = "600 11px system-ui";
      const size = Math.min(ctx.measureText(name).width + 8, a.w);
      ctx.fillStyle = color;
      ctx.fillRect(a.x, a.y, size, Math.min(16, a.h));
      ctx.fillStyle = "white";
      ctx.fillText(name, a.x + 4, a.y + Math.min(12, a.h - 1), size - 7);
    };
    outline(r, "#38dccd");
    ctx.setLineDash([4, 3]);
    outline(g.area, "#56d9fb");
    if (g.slots) {
      const { capacity, used, cell } = g.slots;
      for (let i = 0; i < capacity; i++) {
        const a = cell(i);
        if (a.right < b.x || a.x > b.right || a.bottom < b.y || a.y > b.bottom) continue;
        outline(a, "#38afed", i < used ? "#1299e509" : "#139bdf24");
        const narrow = i >= used && (a.w < 20 || a.h < 10);
        if (narrow) {
          ctx.fillStyle = "#139bdf85";
          ctx.fillRect(a.x, a.y, a.w, a.h);
        }
        tag(a, narrow ? "+" : String(i + 1) + (i < used ? "" : " ＋"), i < used ? "#125471dc" : "#28675fdc");
      }
      if (hover?.landed != null && hover.landed !== hover.slot) {
        outline(cell(hover.landed), "#00ffd0", "#00efbe45");
      }
    } else if (grid) {
      const names = new Map([...g.names.values()].map((c) => [c.row * 100 + c.col, c.area]));
      g.y.forEach((y, j) =>
        g.x.forEach((x, i) => {
          const a = rect(x.at, y.at, x.size, y.size);
          const key = (j + 1) * 100 + i + 1,
            label = names.get(key);
          outline(a, "#38afed", g.used.has(key) ? "#1299e509" : "#139bdf24");
          if (host.fixedFlex) {
            const empty = !g.used.has(key);
            tag(
              a,
              String(slotNumber(g, j + 1, i + 1)) + (empty ? " ＋" : ""),
              empty ? "#28675fdc" : "#125471dc",
            );
          } else tag(a, j + 1 + "," + (i + 1) + (label ? " " + label : ""), label ? "#6b43ac" : "#125471dc");
        }),
      );
      if (g.extra) {
        const { vertical, track } = g.extra;
        (vertical ? g.x : g.y).forEach((t, i) => {
          const x = vertical ? t : track,
            y = vertical ? track : t;
          const a = rect(x.at, y.at, x.size, y.size);
          outline(a, "#38afed", "#139bdf65");
          tag(a, "＋" + (g.x.length * g.y.length + i + 1), "#28675fdc");
        });
      }
    } else {
      const row = g.dir.startsWith("row");
      const list = (g.dir.endsWith("reverse") ? [...automatic].reverse() : automatic).filter(
        (it) => !it.node?.hidden,
      );
      let prev;
      for (const it of list) {
        const a = it.r;
        if (prev) {
          const gap = row
            ? rect(
                prev.right,
                Math.max(a.y, prev.y),
                a.x - prev.right,
                Math.min(a.bottom, prev.bottom) - Math.max(a.y, prev.y),
              )
            : rect(
                Math.max(a.x, prev.x),
                prev.bottom,
                Math.min(a.right, prev.right) - Math.max(a.x, prev.x),
                a.y - prev.bottom,
              );
          if (gap.w > 0 && gap.h > 0) outline(gap, "#ad8afd66", "#9d73fb42");
        }
        prev = a;
      }
      if (!list.length) tag(g.area, "＋ 拖入控件");
      else {
        const a = g.area,
          end = list.at(-1).r;
        // Flex has no fixed cells. Mark the remaining space at the end of
        // the last line without inserting a placeholder into the layout.
        const free = row
          ? rect(end.right, end.y, a.right - end.right, end.h)
          : rect(end.x, end.bottom, end.w, a.bottom - end.bottom);
        if (free.w > 20 && free.h > 12) {
          outline(free, "#52d7f8", "#268bd21f");
          tag(free, "＋");
        }
      }
    }
    ctx.setLineDash([]);
    let number = 0;
    for (const it of g.items) {
      if (!it.fixed) number++;
      if (it.node?.hidden) continue;
      if (host.fixedFlex && (it.cell?.cols > 1 || it.cell?.rows > 1)) {
        const selectedCell = it.node?.n.uid === selected;
        outline(gridBox(g, it.cell), selectedCell ? "#20edca" : "#38afed", selectedCell ? "#20edca16" : null);
      }
      if ((!grid && !g.slots) || it.fixed) {
        outline(it.r, it.fixed ? "#f7aa37" : "#35c4f5");
        tag(it.r, it.fixed ? "绝对" : String(number), it.fixed ? "#a64c0d" : "#125471");
      }
      if (it.node?.n.uid === selected) outline(it.r, "#20edca");
    }
    if (hover?.marker) {
      ctx.lineWidth = 2;
      if (hover.swapMarker) outline(hover.swapMarker, "#ad8afd", "#ad8afd33");
      outline(
        hover.marker,
        hover.error ? "#ff5353" : "#00ffd0",
        hover.error ? "#ff323259" : grid || g.slots ? "#00efbe45" : "#00ffd0",
      );
    }
    ctx.restore();
  }
  function init() {
    canvas = $("layoutOverlay");
    hint = $("layoutHint");
    toggle = $("layoutGuides");
    frame = $("frame");
    const remeasure = () => {
      if (live) return;
      if (hover?.g.slots || hover?.g.host.fixedFlex) hover = target(hover.source, hover);
      schedule();
    };
    observer = new ResizeObserver(remeasure);
    const view = $("view");
    view.addEventListener("dragover", (e) => {
      if (live || !treeView.source || !editable(treeView.source.n)) return;
      const d = root.getElementById(treeView.source.n.id);
      if (!d || !hoverAt(d, e)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = hover.error ? "none" : "move";
    });
    view.addEventListener("drop", (e) => {
      if (!treeView.source || !hover) return;
      e.preventDefault();
      const plan = hover.g.slots || hover.g.host.fixedFlex ? target(hover.source, e) : hover;
      treeView.finish();
      drop(plan);
    });
    document.addEventListener("dragend", () => {
      if (hover) refresh();
    });
    view.addEventListener("dragleave", (e) => {
      if (hover && !view.contains(e.relatedTarget)) refresh();
    });
    root.addEventListener("scroll", remeasure, true);
    view.addEventListener("scroll", remeasure);
    enabled = localStorage.getItem("editor.layoutGuides") !== "off";
    toggle.setAttribute("aria-pressed", String(enabled));
    toggle.onclick = () => {
      enabled = !enabled;
      toggle.setAttribute("aria-pressed", String(enabled));
      localStorage.setItem("editor.layoutGuides", enabled ? "on" : "off");
      schedule();
    };
  }
  return {
    init,
    reset,
    refresh,
    schedule,
    hoverAt,
    drop,
    cellPatch,
    readCell,
    firstFixedSlot,
    fixedSlotPlan,
    pinSlots,
    sortSlots,
    syncOrder,
    gridOrder,
    style,
    absolute,
    groups,
    full,
  };
})();
