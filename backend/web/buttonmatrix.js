"use strict";
const widgetAdapters = new Map();
const matrixTexts = [["text","主文本"],["text2","第二文本"],["text3","第三文本"],["text4","第四文本"]];
const matrixTextList = matrixTexts.map(([name])=>name).join("、");
const matrixLoopHelp = "各状态的背景循环用 animation，图像循环写在 image 下用 image-animation。支持 breathe 2s ease-in-out infinite、pulse、blink、none、var() 和 JS 模板。";
(() => {
  const selection = new WeakMap();
  function triggerHelp(container, dynamic=false) {
    el("small",container(),"动作可读 trigger.widget.id、trigger.button.from?.id 和 trigger.button.to.id。首次无选中项时 from 为 null。");
    el("small",container(),"键字段有 id、index、row、column、"+matrixTextList+"、image、checked"+(dynamic?"、key、item。trigger.button.key 为对象原键名或数组下标，trigger.button.item 为原始值。":"。"));
  }
  function inspectViewport({field,container,n,c}, dynamic) {
    inspectOptimistic(n,c,field);
    el("small",container(),"动态选中时点击先高亮，超时回到最新回读。单选绑定 checked_button，多选绑定"+
      (dynamic?" common_row.checked。":"各键 checked。")+"需配置动作写回数据源。");
    if(dynamic){
      const height=field("row_height","固定行高 (px)","","number");
      height.min=1;
      height.max=4096;
      height.placeholder="按可视行数计算";
      const limit=field("max_rows","可视行数",32,"number");
      limit.min=1;
      limit.max=64;
      const capacity=field("capacity","数据容量 (行)",64,"number");
      capacity.min=1;
      capacity.max=64;
    }else{
      const track=(key,title,placeholder)=>{
        const e=field(key,title,"","text",true);
        e.placeholder=placeholder;
        const format=v=>Array.isArray(v)?"["+v.map(format).join(", ")+"]":String(v);
        if(Array.isArray(c[key]))e.value=format(c[key]);
        e.onchange=()=>{
          try{
            const value=CodeEditor.readValue(e.value);
            if(value!=="" && !Array.isArray(value) && !(key==="row_height" && Number.isInteger(value)))
              throw Error(key==="row_height"?"请填写整数或行高数组":"请填写一维或二维列宽数组");
            e.setCustomValidity("");
            change(()=>patch(n,{[key]:value}));
          }catch(err){
            e.setCustomValidity(err.message);
            e.reportValidity();
            status(err.message,true);
          }
        };
      };
      track("row_height","固定行高 (px)","留空等分，或 60、[48, 80, 60]");
      track("column_width","列宽 (px / fr)","[80, 1fr] 或 [[80, 1fr], [1fr, 2fr, 60]]");
      el("small",container(),"行高数组每行一项。列宽一维共用、二维逐行，优先于按键宽度权重。");
    }
    field("overflow_y","纵向溢出","auto",["auto","scroll","hidden"]);
    el("small",container(),dynamic
      ?"固定行高留空时按可视行数分配高度。数据容量决定预留行数，默认 64，超出容量的项不显示。列表较短时可调低容量以减少绑定。"
      :"填写行高后按行排布，超出时默认纵向滚动。固定视口请关闭适应内容高度。");
  }
  function inspectRows({ n, c, kind, field, section, container, imageIDs }) {
    const structure = kind.structures[0],
      rows = c.rows;
    const layout=c.styles?.items?.layout || (Array.isArray(rows) && rows.some(r=>Array.isArray(r) && r.some(k=>k?.line)));
    const one = field("one_checked", "单选", false, "checkbox");
    one.addEventListener("change", () => inspect());
    if (c.one_checked || c.page_group) {
      field("page_group", "自动翻页显隐组", "", "text", true).placeholder = "留空关闭，填写页面的 visibilityGroup";
      el("small", container(), "按键顺序决定左右方向。单选键绑定 var(--变量)，同组页面用该变量与键 ID 判断显隐。");
    }
    field("reset_on_hide", "隐藏时清除非受控选中", false, "checkbox");
    if (c.one_checked || c.transition)
      field("transition", "选中动画 · YAML", "", "yaml", true);
    for (const f of kind.fields) field(f.property, f.label, "", "yaml", true);
    triggerHelp(container);
    section("按键公共样式");
    el("small",container(),"在各部件 default 下写 transition，如 background-color 200ms ease-out。图片和动图切换用 background-image，静态 SVG 着色用 image-color。");
    el("small",container(),matrixLoopHelp);
    el("small",container(),matrixTextList+" 各状态可用 white-space、text-overflow、overflow-wrap。 图文与线条可直接设置 background-color、border、border-radius、padding、box-shadow 和宽高限制（px）。");
    field("styles.items.layout", "键内共享布局 · flex / grid", "", "yaml", true);
    for (const [part,label] of [["container","按键容器"],["image","图像"],["line","线条"],...matrixTexts]) {
      if (/^text\d+$/.test(part) && !layout && !c.styles?.items?.[part]) continue;
      field("styles.items."+part,label+" · "+part,"","yaml",true);
    }
    el("small",container(),"按 default、checked、pressed 等状态填写。同一状态下，单键仅覆盖已指定的属性。静态 SVG 在 image 各状态下用 image-color 着色，none 恢复原图。");
    if (!layout) {
      field("content.layout", "图文方向", "column", [
        "column",
        "column-reverse",
        "row",
        "row-reverse",
        "overlay",
      ]);
      field("content.gap", "图文间距 px", 4, "number");
      for (const p of ["align", "justify"])
        field("content." + p, p === "align" ? "交叉轴" : "主轴", "center", [
          "start",
          "center",
          "end",
        ]);
    }
    if (
      !Array.isArray(rows) ||
      !rows.length ||
      rows.some(
        (row) =>
          !Array.isArray(row) ||
          !row.length ||
          row.some((k) => !k || typeof k !== "object"),
      )
    ) {
      el("small", container(), "请在 YAML 修正 rows 行和按键");
      return;
    }
    const keys = rows.flat();
    const currentKey = keys.find((k) => k.id === selection.get(n)) || keys[0];
    const ri = rows.findIndex((row) => row.includes(currentKey)),
      row = rows[ri],
      ci = row.indexOf(currentKey);
    const select = (key) => {
      selection.set(n, key.id);
      inspect();
    };
    section("按键行 · " + keys.length + " 键");
    const box = container();
    const button = (host, label, fn, disabled = false) => {
      const b = el("button", host, label);
      b.type = "button";
      b.disabled = disabled;
      b.onclick = fn;
      return b;
    };
    for (const [r, line] of rows.entries()) {
      const strip = el("div", box);
      strip.className = "matrix-tools";
      el("small", strip, "行 " + (r + 1));
      for (const key of line) {
        const b = button(strip, key.id, () => select(key));
        b.setAttribute("aria-pressed", String(currentKey === key));
        b.style.flexGrow = Number(key.width) || 1;
      }
    }
    // Row identity survives reordering. Keep explicit dimensions with the
    // edited rows, promoting shared columns only when the row shapes diverge.
    const heights=Array.isArray(c.row_height) ? c.row_height : null;
    const widths=Array.isArray(c.column_width) ? c.column_width : null;
    const shared=widths && !Array.isArray(widths[0]);
    const lines=widths && rows.map((_,r)=>[...(shared?widths:Array.isArray(widths[r])?widths[r]:[])]);
    const save = (next = currentKey, extra = {}) => {
      selection.set(n, next.id);
      change(() => patch(n, { rows, ...extra }));
    };
    const ids = new Set(keys.map((k) => k.id));
    if (c.one_checked) {
      const label = el("label", box, "单选初始键");
      const picker = el("select", label);
      el("option", picker, "空选").value = "";
      for (const key of keys) el("option", picker, key.id).value = key.id;
      picker.value =
        c.checked_button || keys.find((k) => k.checked === true)?.id || "";
      picker.disabled =
        keys.some((k) => Object.hasOwn(k, "checked")) ||
        (c.checked_button != null &&
          c.checked_button !== "" &&
          !ids.has(c.checked_button));
      if (picker.disabled)
        el("small", label, "请先清除逐键 checked 或整组动态绑定");
      picker.onchange = () =>
        save(currentKey, { checked_button: picker.value });
    }
    function makeKey(copy = { text: "新键" }) {
      let i = 1;
      while (ids.has("key_" + i)) i++;
      const k = { ...structuredClone(copy), id: "key_" + i };
      ids.add(k.id);
      if (c.one_checked) delete k.checked;
      return k;
    }
    function remove(list, index, removed) {
      if (
        removed.some((k) =>
          [c.checked_button, c.selected_button].includes(k.id),
        )
      ) {
        status("请先修改选中键或当前选择键引用", true);
        return;
      }
      list.splice(index, 1);
      if(list===rows){
        heights?.splice(index,1);
        lines?.splice(index,1);
        save(rows[0][0],rowSizes());
      }else{
        lines?.[ri].splice(index,1);
        save(rows[0][0],keySizes());
      }
    }
    function rowSizes(){
      const extra={};
      if(heights)extra.row_height=heights;
      if(lines && !shared)extra.column_width=lines;
      return extra;
    }
    function keySizes(){
      if(!lines)return {};
      return {column_width:shared && lines.length===1 ? lines[0] : lines};
    }
    function insertRow(line,copy){
      rows.splice(ri+1,0,line);
      heights?.splice(ri+1,0,heights[ri]);
      if(lines)lines.splice(ri+1,0,copy || (shared && widths.length===1) ? [...lines[ri]] : ["1fr"]);
      const extra=rowSizes();
      if(shared && widths.length!==line.length)extra.column_width=lines;
      save(line[0],extra);
    }
    function moveRow(to){
      for(const list of [rows,heights,lines])if(list)list.splice(to,0,...list.splice(ri,1));
      save(currentKey,rowSizes());
    }
    const bar = el("div", box);
    bar.className = "matrix-tools";
    button(bar, "＋ 行", () => {
      insertRow([makeKey()],false);
    });
    button(bar, "复制行", () => {
      insertRow(row.map(makeKey),true);
    });
    button(
      bar,
      "上移行",
      () => moveRow(ri-1),
      ri === 0,
    );
    button(
      bar,
      "下移行",
      () => moveRow(ri+1),
      ri === rows.length - 1,
    );
    button(bar, "删除行", () => remove(rows, ri, row), rows.length === 1);
    const kb = el("div", box);
    kb.className = "matrix-tools";
    function insert(k,copy) {
      row.splice(ci + 1, 0, k);
      if(lines)lines[ri].splice(ci+1,0,copy ? lines[ri][ci] : "1fr");
      save(k,keySizes());
    }
    button(kb, "＋ 键", () => insert(makeKey(),false));
    button(kb, "复制键", () => insert(makeKey(currentKey),true));
    button(
      kb,
      "左移",
      () => {
        row.splice(ci - 1, 0, ...row.splice(ci, 1));
        save();
      },
      ci === 0,
    );
    button(
      kb,
      "右移",
      () => {
        row.splice(ci + 1, 0, ...row.splice(ci, 1));
        save();
      },
      ci === row.length - 1,
    );
    button(kb, "删除键", () => remove(row, ci, [currentKey]), row.length === 1);
    section("行 " + (ri + 1) + " · " + currentKey.id);
    const edit = container();
    const pick = el("select", el("label", edit, "图像资源"));
    pick.name = "key_image_src";
    el("option", pick, "无图像").value = "";
    for (const id of imageIDs) el("option", pick, id).value = id;
    if (
      currentKey.image &&
      !imageIDs.includes(currentKey.image.src)
    )
      el("option", pick, "动态或自定义").value = ":dynamic";
    pick.value = currentKey.image
      ? imageIDs.includes(currentKey.image.src)
        ? currentKey.image.src
        : ":dynamic"
      : "";
    pick.onchange = () => {
      if (pick.value === ":dynamic") return;
      if (pick.value)
        currentKey.image = { ...currentKey.image, src: pick.value };
      else {
        delete currentKey.image;
        if(currentKey.styles)delete currentKey.styles.image;
        if (currentKey.layout_item) delete currentKey.layout_item.image;
        delete currentKey.content;
      }
      save();
    };
    if (currentKey.image) {
      for (const p of ["width", "height", "fit"]) {
        const ctrl = el(
          p === "fit" ? "select" : "input",
          el(
            "label",
            edit,
            { width: "图宽 px", height: "图高 px", fit: "适配方式" }[p],
          ),
        );
        if (p === "fit") {
          for (const v of ["contain", "cover", "fill", "none", "scale-down"])
            el("option", ctrl, v).value = v;
        } else {
          ctrl.type = "number";
          ctrl.min = 1;
          ctrl.max = 4096;
        }
        ctrl.name = "key_image_" + p;
        ctrl.value = currentKey.image[p] ?? (p === "fit" ? "contain" : 32);
        ctrl.onchange = () => {
          if (!ctrl.reportValidity()) return;
          currentKey.image[p] = p === "fit" ? ctrl.value : Number(ctrl.value);
          save();
        };
      }
      for (const [p, caption] of [
        ["enabled", "动画使能"],
        ["playing", "播放"],
        ["loop", "循环"],
      ]) {
        const ctrl = el("select", el("label", edit, caption));
        ctrl.name = "key_animation_" + p;
        const a = currentKey.image.animation || {};
        const value = a[p] ?? (p === "playing" ? a.autoplay : undefined);
        for (const [v, label] of [
          ["", "缺省"],
          ["true", "开启"],
          ["false", "关闭"],
        ])
          el("option", ctrl, label).value = v;
        if (value != null && typeof value !== "boolean")
          el("option", ctrl, "自定义 · YAML").value = "custom";
        ctrl.value =
          value == null
            ? ""
            : typeof value === "boolean"
              ? String(value)
              : "custom";
        ctrl.onchange = () => {
          if (ctrl.value === "custom") return;
          if (p === "playing") delete a.autoplay;
          if (ctrl.value === "") delete a[p];
          else a[p] = ctrl.value === "true";
          if (Object.keys(a).length) currentKey.image.animation = a;
          else delete currentKey.image.animation;
          save();
        };
      }
    }
    for (const f of structure.schema.key_fields) {
      if (/^text\d+$/.test(f.property) && !layout) continue;
      if (f.property === "content" && layout) continue;
      if (f.property === "width" && widths) continue;
      const p = f.property,
        v = currentKey[p],
        label = el("label", edit, f.label);
      const dynamic =
        v != null &&
        (typeof v === "object" || /^\s*(\[\[\[|var\()/.test(String(v)));
      let mode = v?.carousel ? "轮播" : dynamic ? "绑定" : f.type === "yaml" ? "YAML" : "静态";
      const controls = el("span", label);
      if (f.bindable) {
        const picker = el("select", controls);
        picker.name = "key_source_" + p;
        for (const name of (/^text[234]?$/.test(p)?["静态","绑定","轮播"]:["静态","绑定"])) el("option", picker, name);
        picker.value = mode;
        picker.onchange = () => {
          mode = picker.value;
          if(mode==="轮播"){currentKey[p]=TextCarousel.initial();save();return;}
          if(v?.carousel){currentKey[p]=mode==="绑定"?{entity:"panel.theme_current"}:"文字";save();return;}
          render(
            mode === "绑定"
              ? dynamic
                ? v
                : f.multiline
                  ? { entity: "panel.theme_current" }
                  : p === "width"
                    ? "[[[ return 1; ]]]"
                    : "[[[ return false; ]]]"
              : (f.default ?? "文字"),
          );
        };
      }
      if(mode==="轮播"){
        TextCarousel.inspect(n,p,v.carousel,edit,value=>{currentKey[p]=value;save()});
        continue;
      }
      let slot = el("span", label);
      function render(value) {
        slot.replaceChildren();
        const yaml = mode !== "静态",
          list = !yaml && (f.type === "bool" || f.choices);
        const input = el(
          yaml || f.multiline ? "textarea" : list ? "select" : "input",
          slot,
        );
        input.name = "key_" + p;
        label.classList.toggle("wide", yaml || f.multiline);
        if (list) {
          const options = f.choices || ["", "true", "false"];
          for (const x of options) el("option", input, x || "缺省").value = x;
        }
        input.value =
          value == null ? "" : yaml ? Y.dump(value).trimEnd() : value;
        if (yaml) CodeEditor.attachValue(input);
        if (f.inherit) input.placeholder = "留空继承矩阵设置";
        input.onchange = () => {
          try {
            const raw = CodeEditor.textOf(input);
            const next =
              yaml
                ? CodeEditor.readValue(raw)
                : !yaml && f.type === "bool" && raw
                  ? raw === "true"
                  : !yaml && f.type === "int" && raw
                    ? Number(raw)
                    : raw;
            const extra = {};
            if (p === "id") {
              if (
                !/^[a-zA-Z0-9_-]{1,96}$/.test(next) ||
                (next !== currentKey.id && ids.has(next))
              )
                throw Error("按键 ID 重复或无效");
              for (const prop of ["checked_button", "selected_button"])
                if (c[prop] === currentKey.id) extra[prop] = next;
            }
            if(p==="line" && next===""){
              if(currentKey.styles)delete currentKey.styles.line;
              if(currentKey.layout_item)delete currentKey.layout_item.line;
            }
            if (next === "" && !f.required) delete currentKey[p];
            else currentKey[p] = next;
            save(currentKey, extra);
            if (p === "id")
              status("静态引用已同步，请检查模板和实体返回的按键 ID");
          } catch (err) {
            status(err.message, true);
          }
        };
      }
      render(v);
    }
    el("small",edit,"线条示例 {direction: vertical, length: 28}。使用 points 可绘制折线。未指定共享布局时，带线条的矩阵使用水平 Flex。");
    el("small",edit,"静态 SVG 使用 image-color 着色。按键样式按 container、image、line、"+matrixTextList+" 分组。可用状态为 "+structure.schema.states.join("、")+"。");
    el("small",edit,matrixLoopHelp);
  }

  // One frame callback per active matrix, never per key. Coordinates are local
  // to the matrix, so canvas zoom and scrolling don't change the flight path.
  function checkedIndicator(host, keys, cfg, stylesFor, paint) {
    host.style.isolation = "isolate";
    let selected, flight, frame;
    const box = (k) => {
      const b = k.button, row = b.parentElement;
      return [row.offsetLeft + b.offsetLeft, row.offsetTop + b.offsetTop,
              b.offsetWidth, b.offsetHeight, 1, 1];
    };
    const mix = (a, b, p) => a + (b - a) * p;
    const move = cfg.effects & 1, fade = cfg.effects & 2;
    const low = cfg.effects & 4 ? cfg.scale / 1000 : 1;
    function layer(key) {
      const styles=stylesFor(key);
      const node = el("span", host);
      node.dataset.indicator = "checked";
      // The transition surface lives outside its source row.
      key.indicator = node;
      node.style.cssText = "background:#2563eb;border-radius:6px;" +
        (styles.get("default") || "") + ";" + (styles.get("checked") || "") +
        ";position:absolute;box-sizing:border-box;pointer-events:none;z-index:1";
      if (key.rowVars) for (const [name,value] of key.rowVars) node.style.setProperty(name,value);
      return node;
    }
    function put(node, pose) {
      const [x,y,w,h,s,alpha] = pose;
      Object.assign(node.style, {left:x+"px",top:y+"px",width:w+"px",height:h+"px",
        transform:"scale("+s+")",opacity:String(alpha)});
    }
    function stop() {
      if (!flight) return;
      cancelAnimationFrame(frame);
      flight.front.remove();
      flight.back?.remove();
      flight = null;
    }
    function tick(now) {
      const f = flight;
      const t = Math.max(0,(now-f.start)/cfg.duration);
      if (t >= 1 || !host.isConnected || selected.button.hidden) {
        stop();
        if (host.isConnected) paint(selected);
        return;
      }
      const p = [t,t*t,t*(2-t),t*t*(3-2*t)][cfg.easing];
      const a = f.from, b = box(selected);
      if (f.entering) {
        b[4] = mix(low,1,p);
        b[5] = fade ? p : 1;
        put(f.front,f.pose=b);
      } else if (move) {
        const pulse = 4*p*(1-p);
        f.pose = a.map((v,i)=>mix(v,b[i],p));
        f.pose[4] = mix(f.pose[4],low,pulse);
        if (fade) f.pose[5] *= 1-pulse;
        put(f.front,f.pose);
      } else {
        const prev = a.slice();
        prev[4] = mix(a[4],low,fade ? p : Math.min(1,2*p));
        prev[5] = fade ? a[5]*(1-p) : Number(p<0.5);
        b[4] = mix(low,1,fade ? p : Math.max(0,2*p-1));
        b[5] = fade ? p : Number(p>=0.5);
        f.pose = b[5]>=prev[5] ? b : prev;
        put(f.back,prev);
        put(f.front,b);
      }
      frame = requestAnimationFrame(tick);
    }
    return (disabled) => {
      const next = keys.find(k=>(k.ctrl&9)===8);
      const entering = !selected || selected.button.hidden;
      if (disabled || !next || (entering && !(cfg.effects & 6))) {
        stop();
      } else if (next !== selected) {
        const from = entering ? box(next) : flight?.pose || box(selected);
        stop();
        flight = {from, entering, start:performance.now(), front:layer(next), back:move||entering?null:layer(selected)};
        selected = next;
        tick(flight.start);
      }
      selected = next;
      return flight && selected;
    };
  }

  function layoutContent(layout, key, body, text) {
    const names = ["start","center","end","space-between","space-around","space-evenly"];
    const [xGap,yGap] = layout.gap;
    const [main,lines,cross] = layout.align;
    text.hidden = key.text === " ";
    text.style.position = "relative";
    text.style.flex = "none";
    body.style.gap = yGap+"px "+xGap+"px";
    body.style.justifyContent = names[main];
    body.style.alignContent = names[lines];
    body.style.alignItems = names[cross];
    body.style.boxSizing = "border-box";
    ["Top","Right","Bottom","Left"].forEach((side,i)=>{
      if ((key.padMask & (1<<i)) && !key.statePadding?.["padding"+side]) body.style["padding"+side] = key.padding[i]+"px";
    });
    for (const [i,node] of [key.iconBox || key.icon,...key.labels,key.lineBox || key.lineView?.node].entries()) {
      if (!node) continue;
      const cell = key.slots[i];
      node.style.position = "relative";
      node.style.margin = cell.margin.map(n=>n+"px").join(" ");
      node.style.left = cell.offset[0]+"px";
      node.style.top = cell.offset[1]+"px";
      if (layout.direction !== 4) node.style.alignSelf = cell.cross ? ["flex-start","center","flex-end"][cell.cross-1] : "auto";
    }
    if (layout.direction !== 4) {
      body.style.display = "flex";
      if (main === 0 || main === 2) body.style.justifyContent = "flex-"+names[main];
      body.style.flexDirection = ["row","column","row-reverse","column-reverse"][layout.direction];
      body.style.flexWrap = layout.wrap ? "wrap" : "nowrap";
      const order = [];
      [key.iconBox || key.icon,...key.labels,key.lineBox || key.lineView?.node].forEach((node,i)=>order.splice(i-key.before[i],0,node));
      order.forEach((node,i)=>{
        if(node){ node.style.order=String(i); node.style.flex="none"; }
      });
      return;
    }
    const tracks = axis => layout.tracks[axis].map(v =>
      v === -100 ? "max-content" : v < 0 ? "minmax(0,"+(-v)+"fr)" : v+"px"
    ).join(" ");
    body.style.display = "grid";
    body.style.gridTemplateColumns = tracks(0);
    body.style.gridTemplateRows = tracks(1);
    for (const [i,node] of [key.iconBox || key.icon,...key.labels,key.lineBox || key.lineView?.node].entries()) {
      const cell = key.slots[i];
      if (!node || !cell.span[0]) continue;
      node.style.gridColumn = (cell.start[0]+1)+" / span "+cell.span[0];
      node.style.gridRow = (cell.start[1]+1)+" / span "+cell.span[1];
      node.style.justifySelf = names[cell.align[0]];
      node.style.alignSelf = names[cell.align[1]];
    }
  }

  function mount(d, n, source, data) {
    // Buttons own mutable selection, animation and DOM state. Keep those out
    // of the acknowledged scene reused by subsequent editor patches.
    const m = live ? n.buttonmatrix : structuredClone(n.buttonmatrix);
    if (!m) return;
    const keys = m.keys,
      byID = new Map(keys.map((k) => [k.id, k]));
    const textNames=matrixTexts.map(([name])=>name);
    const encoder = new TextEncoder(), size = s => encoder.encode(s || "").length;
    let textBytes = 0;
    for(const key of keys){
      key.labels=Array(textNames.length).fill(null);
      key.extraTexts.forEach((value,i)=>key[textNames[i+1]]=value);
      for (const name of textNames) textBytes += size(key[name]);
    }
    const sharedBox = new Map();
    const stylesFor = k => (k.boxStyles ??= new Map(sharedBox));
    const runs = new Map(), faces = new Map(), flows=new Map(), iconTints=new Map(), iconLoops=new Map();
    function paintIconStyles(k) {
      if (!k.icon) return;
      function resolve(rules) {
        let value = 0;
        for(const state of k.iconStates)
          value = rules.get(k.id+"/"+state) ?? rules.get("/"+state) ?? value;
        return value;
      }
      if(iconTints.size || k.hasTint) {
        const color=resolve(iconTints);
        k.hasTint=!!color;
        Movies.tint(k.icon,color);
      }
      if(live && (iconLoops.size || k.hasLoop)){
        const loop=resolve(iconLoops);
        k.hasLoop=!!loop;
        StyleMotion.image(k.icon,loop);
      }
    }
    for (const s of n.partStyles || []) {
      if (s.part === "container") {
        if (!s.item) sharedBox.set(s.state,s.style);
      } else runs.set([s.item || "",s.part,s.state].join("/"),s.style);
    }
    for (const s of n.partStyles || []) {
      if (s.part === "container" && s.item)
        stylesFor(byID.get(s.item)).set(s.state,(sharedBox.get(s.state)||"")+s.style);
    }
    function partCSS(k,part,states) {
      let css = "";
      function append(id,scope,state) {
        const key = [id,scope,state].join("/");
        css += runs.get(key) || "";
        if (faces.has(key)) css += "font-family:"+faces.get(key)+";";
      }
      for (const state of states) {
        append("",part,state);
        append(k.id,part,state);
      }
      return css;
    }
    const boxProperty=/(?:^|;)\s*(?:background(?:-color)?|border(?:-\w+)?|padding(?:-\w+)?|box-shadow|(?:min-|max-)?(?:width|height))\s*:/;
    // Keep media nodes stable across state changes. Movies own background-image
    // and the polyline updates its own intrinsic dimensions.
    function mediaSlot(k,part,node,slot,css){
      if(!node || (!k[slot] && !boxProperty.test(css)))return node;
      if(!k[slot]){
        const box=k[slot]=document.createElement("span");
        node.before(box);
        // This state can be the first one with a box. Drop grid and offset
        // properties assigned to the unwrapped icon on previous paints.
        for(const p of ["grid-area","order","align-self","justify-self","margin","left","right","top","bottom","opacity"])node.style.removeProperty(p);
        box.append(node);
        box.dataset.partBox=part;
      }
      const box=k[slot];
      box.style.cssText="position:relative;display:flex;flex:none;align-items:safe center;justify-content:safe center;box-sizing:border-box;border:0 solid;min-width:0;min-height:0";
      if(part==="image"){
        box.style.order="-1";
        if(node.style.display==="none")box.style.display="none";
      }else{
        box.style.cssText+=";stroke:white;stroke-width:1px;stroke-linecap:butt";
        node.style.stroke=node.style.strokeWidth=node.style.strokeLinecap="";
      }
      node.style.flex="none";
      return box;
    }
    function paintRun(el,part) {
      el.dataset.run=part;
      el.style.cssText="position:relative";
    }
    const specs = new Map(
      (data.interactions?.[n.id]?.Buttons || []).map((b) => [b.ID, b]),
    );
    let disabled = false,
      selected = m.selected;
    const fixedHeight=!!(m.row_height || m.row_heights);
    const viewport = fixedHeight || !!(m.dynamic && m.max_rows);
    const stack = viewport || m.dynamic;
    d.style.display = stack ? "flex" : "grid";
    if (stack) d.style.flexDirection = "column";
    // Track visibility across all loaded rows, including sparse arrays.
    let visibleKeys = 0;
    if (m.dynamic) d.dataset.listEmpty = "true";
    // LVGL rounds cumulative boundaries down after subtracting all gaps.
    function tracks(weights) {
      const total = weights.reduce((a, b) => a + b, 0);
      let n = 0;
      return weights.map((w) => {
        const left = n;
        n += w;
        return (
          "calc(round(down, 100% * " +
          n +
          " / " +
          total +
          ", 1px) - round(down, 100% * " +
          left +
          " / " +
          total +
          ", 1px))"
        );
      });
    }
    d.style.gridTemplateColumns = "minmax(0,1fr)";
    if (viewport) {
      d.style.overflowX = "hidden";
      d.style.overflowY = ({2:"auto",3:"scroll"})[m.scroll_y] || "hidden";
      d.style.touchAction = "pan-y";
      d.style.overflowAnchor = "none";
      d.style.justifyContent = "flex-start";
      d.style.alignItems = "stretch";
    } else d.style.overflow = "visible";
    d.style.userSelect = "none";
    const computed = getComputedStyle(d);
    if (!d.style.rowGap && computed.rowGap === "normal") d.style.rowGap = "4px";
    if (!d.style.columnGap && computed.columnGap === "normal") d.style.columnGap = "4px";
    function layout(weights, gap, columns) {
      if(columns){
        // Match LVGL cumulative pixel boundaries including a narrow resize.
        const fixed=columns.reduce((s,w)=>s+Math.max(0,w),0);
        const units=columns.reduce((s,w)=>s+Math.max(0,-w),0);
        const room="max(0px, 100% - "+(columns.length-1)+" * "+gap+")";
        if(!CSS.supports("width","round(down, 50%, 1px)"))
          return columns.map(w=>w>0?w+"px":"minmax(0,"+(-w)+"fr)").join(" ");
        let px=0,fr=0;
        return columns.map(w=>{
          const track=w>0?"min("+fixed+"px, "+room+")":"max(0px, "+room+" - "+fixed+"px)";
          const prev=w>0?px:fr, total=w>0?fixed:units;
          if(w>0)px+=w;else fr-=w;
          const at=n=>"round(down, "+track+" * "+n+" / "+total+", 1px)";
          return "calc("+at(prev+Math.abs(w))+" - "+at(prev)+")";
        }).join(" ");
      }
      if (!CSS.supports("width", "round(down, 50%, 1px)"))
        return weights.map((w) => "minmax(0," + w + "fr)").join(" ");
      const size =
        "max(0px, 100% - " + (weights.length - 1) + " * " + gap + ")";
      return tracks(weights)
        .map((t) => t.replaceAll("100%", size))
        .join(" ");
    }
    const updateRows=()=>{
      if(!stack)d.style.gridTemplateRows=layout(m.rows.map(()=>1),computed.rowGap);
      if(viewport && !fixedHeight) {
        const gap=parseFloat(computed.rowGap)||0;
        d.style.setProperty("--matrix-basis", "calc((100% - "+(m.max_rows-1)*gap+"px) / "+m.max_rows+")");
      }
    };
    updateRows();
    variableSurfaces.set(d,()=>{
      updateRows();
      for(const key of keys){
        if(key.column===0)key.resize();
        key.lineView?.schedule();
      }
    });
    const fit=(d.style.width==="max-content"?2:0)|(d.style.height==="max-content"?4:0);
    function measure(){
      if(!d.getClientRects().length)return;
      // Take intrinsic contributions before percentage row/column tracks are applied.
      // Batch writes and reads so every key shares one browser layout pass.
      for(const k of keys){
        const s=k.body.style;
        if(k.button.hidden){
          k.button.style.visibility="hidden";
          k.button.style.display="block";
        }
        if(fit&2)s.width="max-content";
        if(fit&4)s.height="max-content";
        if(k.image?.layout===4 && !m.layout){
          s.display="grid";
          (k.iconBox || k.icon).style.gridArea=k.label.style.gridArea="1 / 1";
          k.label.style.position="relative";
        }
      }
      const gap=parseFloat(computed.columnGap)||0;
      let start=0, width=0, height=0, visibleRows=0;
      for(const count of m.rows){
        if(m.dynamic && keys[start].button.hidden){start+=count;continue;}
        visibleRows++;
        let required=0, units=0, fixed=0;
        for(let i=start;i<start+count;i++){
          const k=keys[i], weight=m.column_widths ? -m.column_widths[i] : k.width;
          if(weight>0){
            units+=weight;
            required=Math.max(required,k.body.offsetWidth/weight);
          }else fixed-=weight;
          height=Math.max(height,k.body.offsetHeight);
        }
        width=Math.max(width,fixed+Math.ceil(required*units)+(count-1)*gap);
        start+=count;
      }
      for(const k of keys){
        if(k.button.hidden){
          k.button.style.visibility="";
          k.button.style.display="";
        }
        if(fit&2)k.body.style.width="";
        if(fit&4)k.body.style.height="";
        if(k.image?.layout===4 && !m.layout){
          k.body.style.display="flex";
          (k.iconBox || k.icon).style.gridArea=k.label.style.gridArea="";
          k.label.style.position="absolute";
        }
      }
      if (!visibleRows && d.emptyLabel) {
        fitOuter(d,fit,d.emptyLabel.offsetWidth,d.emptyLabel.offsetHeight);
        return;
      }
      const total=m.row_heights ? m.row_heights.reduce((a,b)=>a+b,0) : (m.row_height||height)*visibleRows;
      fitOuter(d,fit,width,total+Math.max(0,visibleRows-1)*(parseFloat(computed.rowGap)||0));
    }
    if(fit)fitSurfaces.set(d,measure);
    let animating;
    const updateIndicator = live && m.indicator
      ? checkedIndicator(d, keys, m.indicator, stylesFor, (key) => {
          animating = null;
          paint(key);
        }) : null;
    function paint(k) {
      const styles=stylesFor(k);
      const b = k.button,
        checked = !!(k.ctrl & 8),
        off = disabled || !!(k.ctrl & 2);
      b.disabled = off;
      if (k.ctrl & 4 || k.controlled & 32) b.setAttribute("aria-pressed",String(checked));
      else b.removeAttribute("aria-pressed");
      b.hidden = !!(k.ctrl & 1);
      if (m.dynamic) {
        b.parentElement.style.display = b.hidden ? "none" : "grid";
        const visible = !b.hidden;
        if (!!k.listVisible !== visible) {
          k.listVisible = visible;
          const wasEmpty = visibleKeys === 0;
          visibleKeys += visible ? 1 : -1;
          if (wasEmpty !== (visibleKeys === 0)) d.dataset.listEmpty = String(!visibleKeys);
        }
      }
      if (off || b.hidden) {
        k.down = false;
        k.cancel?.();
      }
      const active = k.down;
      const states = ["default", checked && "checked", k.index === selected && "focused",
        k.focusKey && "focus_key", k.editing && "edited", active && "pressed", off && "disabled", checked && active && "checked_pressed",
        checked && off && "checked_disabled"].filter(Boolean);
      const bg = off
        ? "#475569"
        : active
          ? "#64748b"
          : checked
            ? "#2563eb"
            : "#334155";
      // Keep var() declarations intact. Reading .background from a detached
      // style loses unresolved background-color and exposes the UA button face.
      const underlay = k === animating && !active && !off;
      b.style.cssText =
        "font:inherit;color:inherit;position:relative;white-space:pre;min-width:0;min-height:0;padding:0;border:0;border-radius:6px;box-sizing:border-box;cursor:pointer;overflow:visible;background:" +
        (underlay ? "#334155" : bg) +
        ";" +
        states.map((state) => {
          const declarations = styles.get(state) || "";
          if(!underlay || state!=="checked")return declarations;
          // Keep content padding in cascade order while the indicator paints the checked surface.
          return declarations.split(";").filter(s=>/^\s*padding(?:-(?:top|right|bottom|left))?\s*:/.test(s)).join(";");
        })
          .join(";");
      if (off) b.style.color = "#94a3b8";
      if(live)StyleMotion.parts(b);
      if (k.padMask) {
        k.statePadding ??= document.createElement("span").style;
        k.statePadding.cssText=states.map(state=>styles.get(state)||"").join(";");
      }
      b.style.gridColumn = String(k.column + 1);
      b.setAttribute("aria-pressed", String(checked));
      const body = (k.body ??= el("span", b));
      const text = k.labels[0] = (k.label ??= el("span", body));
      text.replaceChildren();
      paintRun(text,"text");
      body.style.cssText =
        "display:grid;place-items:center;position:absolute;inset:0;padding:inherit;overflow:hidden;pointer-events:none";
      if (updateIndicator) body.style.zIndex = "2";
      if (k.image) {
        const img = k.image;
        const icon = (k.icon ??= el("span", body));
        const modes = [
            "column",
            "column-reverse",
            "row",
            "row-reverse",
            "overlay",
          ],
          align = ["flex-start", "center", "flex-end"];
        body.style.display = "flex";
        body.style.flexDirection = modes[img.layout];
        body.style.gap = img.gap + "px";
        body.style.alignItems = align[img.align];
        body.style.justifyContent = align[img.justify];
        for (const p of ["margin","align-self","justify-self","opacity","left","right","top","bottom"]) icon.style.removeProperty(p);
        icon.style.order = "-1";
        icon.style.position = "relative";
        icon.style.flex = "none";
        icon.style.width = img.width + "px";
        icon.style.height = img.height + "px";
        text.style.position = img.layout === 4 ? "absolute" : "relative";
        text.hidden = k.text === " ";
        const sources = k.sources;
        const id =
          (off && sources.icon_disabled) ||
          (!off && active && sources.icon_pressed) ||
          (checked && sources.icon_checked) ||
          sources.bg_resource;
        const asset = resourceManifest[id],
          url = asset?.kind === "image" ? assetUrl(asset) : "";
        icon.style.display = url ? "block" : "none";
        if ((icon.dataset.asset || "") !== url) {
          icon.dataset.asset = url;
          icon.dataset.fit = [
            "contain",
            "cover",
            "100% 100%",
            "auto",
            "scale-down",
          ][img.fit];
          if(!url)icon.style.background = "none";
          if (!Movies.vector(icon, asset) && url) {
            if (asset?.movie) Movies.attach(icon, url);
            else {
              const still=new Image();
              still.onload=()=>{
                if(icon.dataset.asset!==url)return;
                Movies.still(icon,still,url,()=>{
                  const fit =
                    img.fit === 4
                      ? asset.width > img.width || asset.height > img.height
                        ? "contain"
                        : "auto"
                      : icon.dataset.fit;
                  StyleMotion.still(icon,"url("+url+")",fit);
                });
              };
              still.onerror=()=>{if(icon.dataset.asset===url)status("图片加载失败 "+id,true);};
              still.src=url;
            }
          }
        }
        if (k.wasHidden !== b.hidden) {
          k.wasHidden = b.hidden;
          Movies.wake();
        }
      }
      if (k.ctrl & 128 && !TextCarousel.encoded(k.text)) {
        TextCarousel.dispose(text);
        let last = 0;
        for (const match of k.text.matchAll(/#([0-9a-f]{6}) ([^#]*)#/gi)) {
          text.append(k.text.slice(last, match.index));
          el("span", text, match[2]).style.color = "#" + match[1];
          last = match.index + match[0].length;
        }
        text.append(k.text.slice(last));
      } else TextCarousel.set(text,k.text,()=>{if(fit)queueFit(d)});
      for(let i=1;i<textNames.length;i++){
        const name=textNames[i];
        if(!k[name])continue;
        const label=(k.labels[i]??=el("span",body));
        paintRun(label,name);
        label.hidden=k[name]===" ";
        TextCarousel.set(label,k[name],()=>{if(fit)queueFit(d)});
      }
      if(k.line){
        const view=k.lineView??=mountKeyLine(body,k.line,()=>{if(fit)queueFit(d)});
        const s=view.node.style;
        s.cssText="width:"+s.width+";height:"+s.height+";display:block;pointer-events:none;stroke:white;stroke-width:1px;stroke-linecap:butt";
      }
      if(k.icon) {
        k.iconStates = states;
        paintIconStyles(k);
      }
      const imageCSS=k.icon && partCSS(k,"image",states);
      const lineCSS=k.lineView && partCSS(k,"line",states);
      const imageNode=mediaSlot(k,"image",k.icon,"iconBox",imageCSS);
      const lineNode=mediaSlot(k,"line",k.lineView?.node,"lineBox",lineCSS);
      if (m.layout) layoutContent(m.layout, k, body, text);
      for(const [part,node,mediaCSS] of [["image",imageNode,imageCSS],["line",lineNode,lineCSS],...textNames.map((name,i)=>[name,k.labels[i]])]){
        if(!node)continue;
        const css=mediaCSS??partCSS(k,part,states);
        const decorated=css && boxProperty.test(css);
        if(mediaCSS==null && decorated)
          node.style.cssText+=";box-sizing:border-box;align-content:safe center;border:0 solid;min-width:0;min-height:0";
        if(/(?:^|;)right:/.test(css))node.style.left="";
        if(/(?:^|;)bottom:/.test(css))node.style.top="";
        if(css)node.style.cssText+=";"+css;
        if(live)StyleMotion.parts(node);
        if(decorated && (node.style.width || node.style.height || node.style.maxWidth || node.style.maxHeight))
          node.style.overflow="hidden";
        if(part==="line")k.lineView.schedule();
        else if(part!=="image" && flows.size){
          let values;
          for(const state of states)for(const id of ["",k.id]){
            const rule=flows.get([id,part,state].join("/"));
            if(rule)Object.assign(values??={},rule);
          }
          matrixTextFlow(node,b.hidden || node.hidden ? undefined : values);
        }
      }
      if(fit){
        queueFit(d);
        if(m.layout?.wrap && fit!==6 && !b.dataset.measured){
          b.dataset.measured="1";
          fitWatch(d,b);
        }
        for(const run of k.labels)if(run){
          run.style.width||="max-content";
          if(run.dataset.measured)continue;
          run.dataset.measured="1";
          fitWatch(d,run);
        }
      }
      if (active && k.ctrl & 64)
        body.style.cssText +=
          ";inset:-100% 0 100%;background:inherit;z-index:1;border-radius:inherit";
    }
    let lastChecked;
    const isChecked = k => (k?.ctrl & 9) === 8;
    const canPredict = k => live && m.sync_timeout && (k.controlled&32) && (k.ctrl&7)===4 && !disabled;
    const afterRelease = k => k.ctrl & 4 && (!(k.controlled & 32) || canPredict(k))
      ? m.one_checked || !(k.ctrl & 8) : !!(k.ctrl & 8);
    function buttonView(k, checked) {
      const s=k.sources;
      return {checked, ...Object.fromEntries(textNames.map((name,i)=>[name,TextCarousel.current(k.labels[i],k[name] || "")])),
        image:(checked && s.icon_checked) || s.bg_resource || ""};
    }
    // bindDraftGesture dispatches before pointerup commits the new control map.
    function snapshot(k,released,revision) {
      const prior=isChecked(lastChecked) ? lastChecked : keys.find(isChecked);
      return {revision, previous:prior ? prior.index+1 : 0,
        current:buttonView(k,released ? afterRelease(k) : !!(k.ctrl&8)),
        prior:prior && buttonView(prior,true)};
    }
    const refresh = () => {
      if (updateIndicator) animating = updateIndicator(disabled);
      keys.forEach(paint);
    };
    // A single group or independent keys, sharing one deadline timer per matrix.
    const pending = live && m.sync_timeout ? new Map() : null;
    let alarm;
    function setCheck(key, value) {
      if (key===m) {
        for (const k of keys) k.ctrl=k.id===value ? k.ctrl|8 : k.ctrl&~8;
        lastChecked=byID.get(value);
      } else {
        if (value && !(key.ctrl&8)) lastChecked=key;
        key.ctrl=value ? key.ctrl|8 : key.ctrl&~8;
      }
    }
    function schedule(){
      clearTimeout(alarm);
      if(!pending.size)return;
      let next=Infinity;
      for(const p of pending.values())next=Math.min(next,p.until);
      alarm=setTimeout(()=>{
        const now=performance.now();
        let changed=false;
        for(const [key,p] of pending)if(now>=p.until){
          pending.delete(key);
          setCheck(key,p.actual);
          changed=true;
        }
        schedule();
        if(changed)refresh();
      },Math.ceil(next-performance.now()));
    }
    function predict(k){
      const key=m.one_checked ? m : k;
      if(m.one_checked && !pending.has(key) && isChecked(k))return;
      const desired=m.one_checked ? k.id : !(k.ctrl&8);
      const actual=pending.get(key)?.actual ?? (m.one_checked ? keys.find(b=>b.ctrl&8)?.id ?? "" : !!(k.ctrl&8));
      pending.set(key,{desired,actual,until:performance.now()+m.sync_timeout});
      setCheck(key,desired);
      schedule();
    }
    function feedback(key,value){
      const p=pending?.get(key);
      if(!p){setCheck(key,value);return true;}
      p.actual=value;
      if(value===p.desired){pending.delete(key);schedule();}
      return false;
    }
    function rollback(k){
      if(!pending?.size)return false;
      let changed=false;
      for(const [key,p] of pending){
        if(k && (key===m ? k.id!==p.desired : key!==k))continue;
        pending.delete(key);
        setCheck(key,p.actual);
        changed=true;
      }
      if(changed)schedule();
      return changed;
    }
    if(pending){
      const dispose=d.widgetDispose;
      d.widgetDispose=()=>{clearTimeout(alarm);pending.clear();dispose?.();};
    }
    let start = 0;
    for (const [ri,length] of m.rows.entries()) {
      const row = el("section", d);
      row.style.cssText =
        "position:relative;display:grid;column-gap:inherit;min-height:0";
      const rowHeight=m.row_heights?.[ri] ?? m.row_height;
      if(stack)row.style.flex=rowHeight ? "0 0 "+rowHeight+"px" :
        viewport && !(fit&4) ? "1 0 var(--matrix-basis)" : "1 1 0px";
      const line = keys.slice(start, start + length);
      const columns=m.column_widths?.slice(start,start+length);
      const resize = () =>
        (row.style.gridTemplateColumns = layout(
          line.map((k) => k.width),
          computed.columnGap, columns,
        ));
      resize();
      for (const [column, k] of line.entries()) {
        const b = (k.button = el("button", row));
        k.sources = {};
        k.index = start + column;
        k.column = column;
        k.resize = resize;
        b.dataset.key = k.id;
        if (k.controlled & 4) k.ctrl |= 1;
        if (k.controlled & 8) k.ctrl |= 2;
        if (!live) {
          b.onpointerdown = (e) => {
            e.stopPropagation();
            if (source) {
              selection.set(source, k.id);
              choose(source);
            }
          };
          continue;
        }
        b.addEventListener("focus",()=>{
          k.focusKey=b.matches(":focus-visible");
          if(k.focusKey){selected=k.index;refresh();}
        });
        b.addEventListener("blur",()=>{
          k.focusKey=k.editing=false;
          paint(k);
        });
        b.addEventListener("keydown",event=>{
          if(event.key==="Enter" || event.key===" "){
            k.editing=true;
            paint(k);
          }
        });
        b.addEventListener("keyup",()=>{k.editing=false;paint(k);});
        const spec = specs.get(k.id) || {Mask:0};
        k.cancel = bindDraftGesture(
          b, data.draft,
          { ...spec, snapshot:(released,revision)=>snapshot(k,released,revision),
            release: !!(k.ctrl & 80), noRepeat: !!(k.ctrl & 32) },
          d, k.index + 1, {
            begin(p) {
              if (viewport) p.top = d.scrollTop;
              selected = k.index;
              k.down = true;
              refresh();
            },
            cancel() {
              if (!k.down) return;
              k.down = false;
              paint(k);
            },
            scroll: viewport && m.scroll_y ? (p,e,dy) => {
              if(e.pointerType==="mouse") d.scrollTop=p.top-dy;
            } : null,
            commit(accepted) {
              if (!k.down) return;
              k.down = false;
              if (accepted && canPredict(k)) predict(k);
              else if (k.ctrl & 4 && !(k.controlled & 32)) {
                const checked=afterRelease(k);
                if (m.one_checked) for (const other of keys) other.ctrl &= ~8;
                k.ctrl=checked ? k.ctrl|8 : k.ctrl&~8;
                if(checked)lastChecked=k;
              }
              refresh();
            },
          },
        );
      }
      start += length;
    }
    if (live && (m.reset_on_hide || pending)) d.onSceneHide = () => {
      rollback();
      if(m.reset_on_hide)lastChecked=undefined;
      for (const k of keys) {
        if (k.down) k.cancel?.();
        k.down = false;
        if (m.reset_on_hide && !(k.controlled & 32)) k.ctrl &= ~8;
      }
      refresh();
    };
    refresh();
    if(fit)measure();
    return (item, prop, v, errors, target) => {
      const k = byID.get(item);
      if (prop.startsWith("image_tint:image:") || prop.startsWith("anim_image:image:")) {
        const rules=prop.startsWith("anim_image") ? iconLoops : iconTints;
        const id = (item || "")+"/"+prop.split(":")[2];
        if (v == null) rules.delete(id);
        else rules.set(id,v);
        if (k) paintIconStyles(k);
        else for(const key of keys) paintIconStyles(key);
        return true;
      }
      if (k && m.dynamic) {
        if (prop.startsWith("--hmi-js-")) {
          // One section per dynamic row. paint() replaces the button's inline CSS.
          if (v == null && !k.rowVars?.has(prop)) return true;
          const vars = k.rowVars ??= new Map();
          if (vars.get(prop) === v) return true;
          if (v == null) vars.delete(prop);
          else vars.set(prop,v);
          k.button.parentElement.style.setProperty(prop,v ?? "");
          k.lineView?.schedule();
          if (k.indicator?.isConnected) k.indicator.style.setProperty(prop,v ?? "");
          if (fit) queueFit(d);
          return true;
        }
        if (v == null && (flowProperty.test(prop) || prop.startsWith("font_resource:"))) {
          const [name,part,state]=prop.split(":");
          const id=[item,part,state].join("/");
          if(name==="font_resource")faces.delete(id);
          else if(flows.has(id))delete flows.get(id)[name];
          return true;
        }
      }
      const invalid = () => {
        errors.set(target, target + " 更新值无效");
        return true;
      };
      if(flowProperty.test(prop)){
        const [name,part,state]=prop.split(":");
        const id=[item||"",part,state].join("/");
        if(!flows.has(id))flows.set(id,{});
        flows.get(id)[name]=v;
        if(k)paint(k);else keys.forEach(paint);
        return true;
      }
      if (prop.startsWith("font_resource:")) {
        const [,part,state] = prop.split(":");
        const face = resourceManifest[v];
        if (face?.kind !== "font") return invalid();
        faces.set([item || "",part,state].join("/"),
          [face,...(face.fallback || []).map(id=>resourceManifest[id])].map(fontName).join(","));
        if (k) paint(k); else keys.forEach(paint);
        return true;
      }
      if (k) {
        let rolledBack=false;
        if(k.lineView && prop.startsWith("point"))return k.lineView.update(prop,v);
        if (k.icon && prop.startsWith("animation_")) {
          Movies.configure(k.icon, prop.slice(10), v);
          return true;
        }
        if (k.icon && (prop === "bg_resource" || prop.startsWith("icon_"))) {
          if (v !== "none" && resourceManifest[v]?.kind !== "image")
            return invalid();
          k.sources[prop] = v;
          paint(k);
          return true;
        }
        if (textNames.includes(prop)) {
          const text = String(v),
            bytes = size(text), nextBytes = textBytes + bytes - size(k[prop]);
          if (
            !text ||
            text === "\n" ||
            text.includes("\0") ||
            bytes > 1024 || nextBytes > 65536
          )
            return invalid();
          if(m.dynamic && prop==="text" && k.hasText && k.text!==text && !(TextCarousel.encoded(text)&&TextCarousel.encoded(k.text))){
            k.cancel?.();k.down=false;
            rolledBack=rollback(k);
            if(!(k.controlled&32))k.ctrl&=~8;
          }
          if (prop === "text") k.hasText = true;
          textBytes = nextBytes;
          k[prop] = text;
        } else if (prop === "width") {
          if (!Number.isInteger(v) || v < 1 || v > 15) return invalid();
          k.width = v;
          k.resize();
        } else {
          const bit = { hidden: 1, disabled: 2, checkable: 4, checked: 8 }[
            prop
          ];
          if (m.dynamic && prop === "hidden" && v && !(k.ctrl & 1) && !(k.controlled & 32)) k.ctrl &= ~8;
          if(prop==="checked"){
            if(!feedback(k,!!v))return true;
          }else{
            if(((prop==="hidden" || prop==="disabled") && v) || (prop==="checkable" && !v))rolledBack=rollback(k);
            k.ctrl = v ? k.ctrl | bit : k.ctrl & ~bit;
          }
        }
        if (rolledBack || (updateIndicator && prop === "hidden")) refresh();
        else paint(k);
        return true;
      }
      if (prop === "disabled") {
        disabled = !!v;
        if(disabled)rollback();
      }
      else if (prop === "checked_button" || prop === "selected_button") {
        if (v !== "" && !byID.has(v)) return invalid();
        if (prop === "selected_button") selected = byID.get(v)?.index ?? -1;
        else if(!feedback(m,v))return true;
      } else return false;
      refresh();
      return true;
    };
  }
  widgetAdapters.set("buttonmatrix", {
    handlesGestures: true,
    valueChangedAction: true,
    inspect(ctx) {
      ctx.section("按钮矩阵");
      inspectViewport(ctx,false);
      inspectRows(ctx);
    },
    mount,
  });
  widgetAdapters.set("dynamic_buttonmatrix", {
    handlesGestures:true,valueChangedAction:true,mount,
    css:'[data-list-empty=false]>[data-empty-label], [data-empty-label]:has(>span:empty){display:none!important}',
    inspect({field,section,container,kind,n,c}) {
      section("动态按钮矩阵");
      field("items_path","数组或对象路径","entity.attributes.networks","text",true);
      inspectViewport({field,container,n,c},true);
      field("one_checked","单选",true,"checkbox");
      field("checked_button","选中键（单选，行索引字符串）","","yaml",true);
      field("reset_on_hide", "隐藏时清除非受控选中", false, "checkbox");
      field("transition","选中动画 · YAML","","yaml",true);
      field("disabled","整体禁用",false,"yaml");
      field("common_row","公共按键 · YAML",{},"yaml",true);
      const target=el("select",el("label",container(),"轮播文本槽"));
      for(const [name,title] of matrixTexts)el("option",target,title).value=name;
      const add=el("button",container(),"配置消息轮播");
      add.type="button";
      const editor=el("div",container());
      editor.style.display="contents";
      const display=()=>{
        editor.replaceChildren();
        const key=target.value;
        const spec=c.common_row?.[key]?.carousel;
        add.disabled=!!spec;
        if(spec)TextCarousel.inspect(n,"common_row."+key,spec,editor);
      };
      target.value=matrixTexts.find(([name])=>c.common_row?.[name]?.carousel)?.[0]||"text";
      target.onchange=display;
      add.onclick=()=>{
        const key=target.value;
        const val=TextCarousel.initial();
        if(c.common_row?.[key]!=null)val.carousel.messages[0].text=c.common_row[key];
        change(()=>patch(n,{["common_row."+key]:val}));
      };
      display();
      el("small",container(),"各文本槽可用 carousel.messages，单条消息支持 text、show、interval。");
      el("small",container(),"公共按键可配置 "+matrixTextList+"、image 和 line。线条可写 {direction: horizontal, length: 80} 或 points 坐标。styles.items 和 common_row.styles 的各分组、各状态均可用行模板。模板可读 key（对象键名或数组下标）、item（当前值）、index（从 0 开始）和 list（原始数据）。对象按键名自然排序，如设备2 在设备10 前。");
      triggerHelp(container,true);
      section("空列表提示");
      field("empty_text","提示文本 · 支持 JS 模板",kind.initial.empty_text,"multiline",true);
      field("styles.empty","提示样式 · YAML",{},"yaml",true);
      section("按键公共样式");
      el("small",container(),"静态 SVG 在 image 各状态中使用 image-color，支持 item、key、index 和 list 模板，none 恢复原图。");
      el("small",container(),matrixLoopHelp);
    el("small",container(),matrixTextList+" 各状态可用 white-space、text-overflow、overflow-wrap。 图文与线条可直接设置 background-color、border、border-radius、padding、box-shadow 和宽高限制（px）。");
      el("small",container(),"部件 default 下支持 transition，如 color 200ms ease-out、image-color 250ms、background-image 300ms（含动图）。");
      field("styles.items.layout","键内布局 · flex / grid","","yaml",true);
      for(const part of ["container","image","line",...matrixTexts.map(([name])=>name)])
        field("styles.items."+part,part+" · 分状态样式","","yaml",true);
    }
  });
})();
