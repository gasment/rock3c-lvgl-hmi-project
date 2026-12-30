"use strict";

// Only follow typed references within a widget. Button IDs, entity IDs,
// resources, free-form strings and service payloads have their own namespaces.
function remapWidgetReferences(yaml, ids, groups = new Map()) {
  if (!yaml?.trim()) return yaml;
  const options = {schema: jsyaml.CORE_SCHEMA.withTags(jsyaml.mergeTag)};
  const source = jsyaml.load(yaml, options);
  const pageVariable = "--hmi-current-page";
  const events = ["tap_action", "hold_action", "slide_action", "value_changed_action",
    "on_focus", "on_blur", "on_change", "on_open", "on_close", "on_submit", "on_success", "on_error"];
  const lookup = id => ids.get(id) ?? id;
  function destination(value, path = false) {
    if (typeof value !== "string") return value;
    // As in uiTarget, only the last path component identifies a page.
    const replace = s => {
      if (!path) return lookup(s);
      const base = s.split(/[?#]/, 1)[0].replace(/\/+$/, "");
      const start = base.lastIndexOf("/") + 1;
      return base.slice(0, start) + lookup(base.slice(start)) + s.slice(base.length);
    };
    if (!value.trimStart().startsWith("[[[")) return replace(value);
    // A constant return is unambiguous. Never evaluate or search/replace JS.
    return value.replace(/^(\s*\[\[\[\s*return[ \t]*\(?\s*(["'`]))([^"'\x60\\$]*)(\2\s*\)?\s*;?\s*\]\]\]\s*)$/,
      (_, start, quote, id, end) => start + replace(id) + end);
  }

  // Copy on write. YAML aliases can share objects between action arguments
  // and unrelated data that should keep its original value.
  function fields(node, rules) {
    if (!node || typeof node !== "object" || Array.isArray(node)) return node;
    let result = node;
    for (const [key, rewrite] of Object.entries(rules)) {
      if (!Object.hasOwn(node, key)) continue;
      const value = rewrite(node[key]);
      if (value === node[key]) continue;
      if (result === node) result = {...node};
      if (value === undefined) delete result[key];
      else result[key] = value;
    }
    return result;
  }
  function list(items, rewrite) {
    if (!Array.isArray(items)) return items;
    const next = items.map(item => rewrite(item));
    return next.some((item, i) => item !== items[i]) ? next : items;
  }
  function condition(node) {
    if (Array.isArray(node)) return list(node, condition);
    const isPage = node?.variable === pageVariable || node?.variable === "var(--hmi-current-page)";
    return fields(node, {and:condition, or:condition, all:condition, any:condition, not:condition,
      ...(isPage ? {value:lookup, equals:lookup} : {})});
  }
  function action(node) {
    if (Array.isArray(node)) return list(node, action);
    if (!node || typeof node !== "object") return node;
    if (Array.isArray(node.action)) return fields(node, {action});
    const cases = rows => list(rows, row => fields(row, {condition, then:action}));
    if (Array.isArray(node.choose)) return fields(node, {choose:cases, default:action});
    function args(name, v) {
      switch (name.replaceAll("_", "-")) {
        case "model-set-view": case "model-reset-view":
        case "widget-disabled": case "animation": case "show-keyboard":
          return fields(v, {target:destination});
        case "popup": case "open-popup": case "close-popup":
          return fields(v, {popup:destination, popup_id:destination});
        case "navigate":
          return fields(v, {navigation_path: path => destination(path, true)});
        case "multi-actions":
          return fields(v, {actions:action});
        case "if": case "while": case "repeat": case "wait-until": case "condition":
          return fields(v, {condition, then:action, else:action, on_timeout:action});
        case "choose":
          return fields(v, {cases, default:action});
        default: return v;
      }
    }
    if (typeof node.action === "string") return args(node.action, node);
    const keys = Object.keys(node);
    if (keys.length !== 1) return node;
    const name = keys[0];
    const guard = name === "condition" ||
      (name.replaceAll("_", "-") === "wait-until" && node[name]?.condition === undefined);
    return fields(node, {[name]: guard ? condition : v => args(name, v)});
  }
  const handlers = Object.fromEntries(events.map(k => [k, action]));
  const key = item => fields(item, handlers);
  const result = fields(source, {
    ...handlers, common_row:key, rows:rows => list(rows, row => list(row, key)),
    devices:obj=>fields(obj,Object.fromEntries(Object.keys(obj||{}).map(id=>[id,key]))),
    show_container:condition, container_show:condition,
    visibilityGroup: name => groups.get(name) ?? name,
    page_group: name => groups.has(name) ? groups.get(name) ?? undefined : name,
  });
  if (source === result) return yaml;

  // Patch only changed scalars and verify against the intended document.
  // Aliases used in different contexts or deleted fields can require a dump.
  const stream = jsyaml.parseEvents(yaml);
  let cursor = 1, offset = 0, text = "";
  function visit(before, after) {
    const event = stream[cursor++];
    if (event.type === jsyaml.EVENT_MAPPING || event.type === jsyaml.EVENT_SEQUENCE) {
      let i = 0;
      while (stream[cursor].type !== jsyaml.EVENT_POP) {
        const k = event.type === jsyaml.EVENT_MAPPING
          ? jsyaml.getScalarValue(yaml, stream[cursor++]) : i++;
        visit(before?.[k], after?.[k]);
      }
      cursor++;
    } else if (event.type === jsyaml.EVENT_SCALAR && before !== after &&
               typeof before === "string" && typeof after === "string") {
      const {valueStart:start, valueEnd:end} = event;
      const raw = yaml.slice(start, end);
      text += yaml.slice(offset, start) + raw.replace(before, () => after);
      offset = end;
    }
  }
  try {
    visit(source, result);
    text += yaml.slice(offset);
    if (JSON.stringify(jsyaml.load(text, options)) === JSON.stringify(result)) return text;
  } catch { /* Complex YAML is serialized from the transformed object. */ }
  return CodeEditor.yaml.dump(result);
}
