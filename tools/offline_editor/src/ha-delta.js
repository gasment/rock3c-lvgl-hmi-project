// One decoder per Home Assistant subscribe_entities subscription ID. Wire
// format: core.State.as_compressed_state and websocket_api.messages._state_diff_event.
(() => {
  "use strict";
  const own = Object.hasOwn;
  const record = obj => obj !== null && typeof obj === "object" && !Array.isArray(obj);
  function check(valid) {
    if (!valid) throw Error("HA 实体增量格式或顺序无效，需要重新同步");
  }
  function iso(seconds) {
    check(Number.isFinite(seconds) && Math.abs(seconds) <= 8.64e12);
    return new Date(seconds * 1000).toISOString();
  }
  function context(value, prev) {
    // Context strings in diffs replace the ID only. Explicit nulls clear
    // user_id and parent_id, whereas omitted keys keep their previous values.
    const next = { id: null, user_id: null, parent_id: null, ...prev };
    if (typeof value === "string") next.id = value;
    else if (value !== undefined) {
      check(record(value));
      for (const key of Object.keys(next)) if (own(value, key)) {
        check(typeof value[key] === "string" || value[key] === null);
        next[key] = value[key];
      }
    }
    return next;
  }
  function unpack(id, add, remove, previous) {
    check(record(add) && (!own(add, "a") || record(add.a)));
    const old = previous?.entity;
    const state = own(add, "s") ? add.s : old?.state;
    check(typeof state === "string");
    const changed = own(add, "lc") ? iso(add.lc) : old?.last_changed;
    const stamp = own(add, "lu") ? add.lu : own(add, "lc") ? add.lc : previous?.stamp;
    const updated = iso(stamp);
    check(changed && (!previous || stamp >= previous.stamp));
    let attributes = old?.attributes || {};
    if (add.a || remove !== undefined) {
      attributes = { ...attributes, ...add.a };
      if (remove !== undefined) {
        check(record(remove) && Array.isArray(remove.a));
        for (const key of remove.a) {
          check(typeof key === "string" && !own(add.a || {}, key));
          delete attributes[key];
        }
      }
    }
    const entity = {
      entity_id: id, state, attributes, last_changed: changed, last_updated: updated,
      context: context(add.c, old?.context)
    };
    return { entity, stamp };
  }
  function create() {
    const states = new Map();
    function apply(event) {
      check(record(event) && ["a", "c", "r"].some(k => own(event, k)));
      const { a = {}, c = {}, r = [] } = event;
      check(record(a) && record(c) && Array.isArray(r));
      const delta = Object.create(null), writes = [];
      function stage(id, value) {
        check(typeof id === "string" && /^[a-z0-9_]+\.[a-z0-9_]+$/.test(id) && !own(delta, id));
        delta[id] = value?.entity ?? null;
        writes.push([id, value]);
      }
      for (const id in a) {
        check(own(a, id) && !states.has(id));
        stage(id, unpack(id, a[id]));
      }
      for (const id in c) {
        const diff = c[id];
        check(own(c, id) && states.has(id) && record(diff) && (own(diff, "+") || own(diff, "-")));
        stage(id, unpack(id, own(diff, "+") ? diff["+"] : {}, diff["-"], states.get(id)));
      }
      for (const id of r) {
        check(states.has(id));
        stage(id, null);
      }
      // Validate a whole message before touching the baseline. No iteration
      // over unrelated states on a single-entity update.
      for (const [id, value] of writes) {
        if (value) states.set(id, value);
        else states.delete(id);
      }
      return delta;
    }
    return { apply };
  }
  window.HAEntityDelta = Object.freeze({ create });
})();
