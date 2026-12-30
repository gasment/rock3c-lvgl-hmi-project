// The editor owns the preview DOM. Keep authored CSS (including var()) and
// export only the element tree, never computed pixels or executable markup.
export function styleProject(project, pages, css) {
  const layout = structuredClone(project.layout);
  layout.css = css;
  for (const [page, root] of Object.entries(pages)) {
    const doc = layout.pages[page];
    if (!doc || root.getAttribute("data-page") !== page || root.localName !== "section")
      throw new Error("页面根节点需要 section[data-page] " + page);
    function visit(nodes, parent) {
      if (nodes.length !== parent.children.length)
        throw new Error("预览节点层级与布局不一致 " + page);
      nodes.forEach((node, i) => {
        const el = parent.children[i];
        if (el.id !== node.id || el.getAttribute("data-type") !== node.type)
          throw new Error("预览节点与布局不一致 " + node.id);
        node.tag = el.localName;
        node.class = el.getAttribute("class") ?? "";
        node.style = el.getAttribute("style") ?? "";
        node.attrs = Object.fromEntries(Array.from(el.attributes)
          .filter(a => /^(data-|aria-|role$|title$|lang$|dir$)/.test(a.name) && a.name !== "data-type")
          .map(a => [a.name, a.value]));
        visit(node.children ?? [], el);
      });
    }
    visit([...doc.containers, ...doc.popups], root);
  }
  return {revision: project.revision, layout};
}

// Mount on the isolated preview document's root. Removing an override
// reveals the authored :root default again.
export function previewVariables(root) {
  let previous = new Set();
  return ({css_variables, automation_variables}) => {
    const vars = {...css_variables?.values, ...automation_variables};
    for (const name of previous) if (!Object.hasOwn(vars, name)) root.style.removeProperty(name);
    previous = new Set(Object.keys(vars).filter(name => name.startsWith("--")));
    for (const name of previous) root.style.setProperty(name, vars[name]);
  };
}

export async function submitStyles(project, {save = false, signal} = {}) {
  const response = await fetch(save ? "/api/layout" : "/api/styles/preview", {
    method: save ? "PUT" : "POST", signal,
    headers: {"Content-Type": "application/json"},
    body: JSON.stringify({revision: project.revision, layout: project.layout})
  });
  const body = await response.json();
  if (!response.ok) throw new Error(body.error ?? response.statusText);
  return body;
}
