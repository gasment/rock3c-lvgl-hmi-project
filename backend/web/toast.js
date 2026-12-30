"use strict";

function setupToastEditor() {
  const dialog = $("toastDialog"), y = $("toastYaml"), note = $("toastError");
  CodeEditor.attach(y);
  $("toastSettings").onclick = () => {
    y.value = doc.toast || `toast:
  position: bottom  # top / center / bottom
  offset: 40
  offset_x: 0       # 正值向右，负值向左
  offset_y: 0       # 正值向下，负值向上
  mode: replace     # replace / queue
  duration: 2500
  width: 420        # 或 auto
  height: 64        # 或 auto
  # min_width: 100
  # max_width: 800
  # min_height: 32
  # max_height: 240
  icon_size: 28
  enterEffect: rise
  enterDuration: 180
  exitEffect: fade
  exitDuration: 140
  styles:
    container: {background: '#243044', border-radius: 18px, padding: 0px 20px, gap: 12px}
    text: {color: '#ffffff', text-align: center}
  types:
    success:
      # icon: ok_icon
      styles:
        container: {background: '#137553'}
    warning:
      styles:
        container: {background: '#985407'}
    error:
      styles:
        container: {background: '#b83242'}
`;
    note.textContent = "";
    dialog.showModal();
    y.refreshCode();
  };
  $("toastCancel").onclick = () => dialog.close();
  $("toastApply").onclick = async () => {
    const toast = CodeEditor.textOf(y);
    try {
      await api("styles/preview", "POST", {revision, layout: {...doc, toast}});
      if (dialog.open && toast === CodeEditor.textOf(y)) {
        change(() => (doc.toast = toast));
        dialog.close();
      }
    } catch (e) {
      note.textContent = e.message;
    }
  };
}

function mountToast(owner, n) {
  const box = el("div", root), icon = el("div", box), label = el("div", box);
  const [image, text] = n.children;
  const sel = "#" + CSS.escape(n.id);
  let sheet = sel + "{position:absolute;left:50%;z-index:30!important}" +
    sel + "," + sel + " *{pointer-events:none!important}" +
    sel + ">div{position:relative;min-width:0}";
  for (const [d,node] of [[box,n],[icon,image],[label,text]]) {
    d.id = node.id;
    d.style.cssText = node.style;
    for (const [kind,state] of ["focus_key","checked","edited","disabled"].entries()) {
      const css = inputStyles(node, "main", state);
      if (css) sheet += sel + '[data-kind="' + kind + '"]' +
        (d===box ? "" : " > #" + CSS.escape(node.id)) + "{" + css.replaceAll(";", "!important;") + "}";
    }
  }
  el("style", root, sheet);
  box.dataset.widget = "toast";
  box.setAttribute("role", "status");
  icon.dataset.widget = "image";
  icon.style.flexShrink = "0";
  if (n.options[0]&2) {
    box.style.width="max-content";
    label.style.width="auto";
    label.style.flex="1 1 auto";
  }
  if (n.options[0]&4) {
    box.style.height="auto";
    // Do not inherit the editor toolbar's 1.5 line height.
    label.style.lineHeight ||= "normal";
  }
  label.style.whiteSpace = "pre-wrap";
  label.style.overflowWrap = "anywhere";
  if (!label.style.fontSize) label.style.fontSize = "22px";
  owner.add(n, box, root);
  owner.nodes.get(n.id).condition = false;
  return (m, errors) => {
    if (m.message) {
      box.dataset.kind = String(m.kind);
      const dy = m.offset_y + [m.offset, 0, -m.offset][m.position];
      box.style.left = "calc(50% + " + m.offset_x + "px)";
      box.style.top = "calc(" + m.position * 50 + "% + " + dy + "px)";
      box.style.transform = "translate(-50%, " + ["0","-50%","-100%"][m.position] + ")";
      TextCarousel.dispose(label);
      TextCarousel.set(label,m.message);
      icon.style.display = m.icon ? "block" : "none";
      applyBindings({[image.id+"/bg_resource"]:{value:m.icon || "none"}}, errors);
    }
    owner.commit({[n.id]:{value:!!m.message}});
  };
}
