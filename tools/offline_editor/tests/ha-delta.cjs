"use strict";
const assert = require("node:assert/strict");
global.window = {};
require("../src/ha-delta.js");
const { create } = window.HAEntityDelta;
const id = "light.bedroom", sensor = "sensor.test";
const decoder = create();
const state = (s = "off", lc = 100) => ({ s, a: { brightness: 120, old: "old" }, lc, c: "abc" });
const change = (plus, minus) => ({ c: { [id]: { "+": plus, "-": minus } } });
const time = s => new Date(s * 1000).toISOString();
assert.equal(Object.keys(decoder.apply({ a: {} })).length, 0);
const initial = decoder.apply({ a: {
  [id]: { ...state(), lu: 100.125, c: { id: "abc", parent_id: "parent", user_id: "user" } },
  [sensor]: state("unknown")
} });
assert.equal(initial[id].last_updated, time(100.125));
assert.equal(initial[id].last_changed, time(100));
assert.equal(initial[sensor].last_updated, time(100));
assert.deepEqual(initial[sensor].context, { id: "abc", parent_id: null, user_id: null });
const one = decoder.apply(change({ a: { brightness: 130, new: null }, lu: 111, c: "def" }, { a: ["old"] }));
assert.deepEqual(Object.keys(one), [id]);
assert.deepEqual(one[id], {
  entity_id: id, state: "off", attributes: { brightness: 130, new: null },
  last_changed: time(100), last_updated: time(111),
  context: { id: "def", parent_id: "parent", user_id: "user" }
});
const two = decoder.apply(change({ s: "on", lc: 112, c: { user_id: null } }));
assert.equal(two[id].last_changed, time(112));
assert.equal(two[id].last_updated, time(112));
assert.deepEqual(two[id].context, { id: "def", parent_id: "parent", user_id: null });
assert.equal(two[id].attributes, one[id].attributes);
assert.equal(one[id].state, "off");
assert.equal(one[id].context.user_id, "user");
assert.deepEqual(initial[id].attributes, { brightness: 120, old: "old" });
for (const invalid of [
  null, [], {}, { a: [] }, { a: { bad: state() } }, { r: {} },
  { a: { [id]: state() } }, { a: { "light.missing_time": { s: "on" } } },
  { c: { "switch.not_added": { "+": { s: "on" } } } },
  change(null), change({ a: [] }), change({ lu: Infinity }), change({ lu: 100.00001 }),
  change({ c: 12 }), change({ s: [] }), change({}, { a: "brightness" }),
  { ...change({ s: "pending", lc: 114 }), r: [id] },
  { ...change({ s: "pending", lc: 114 }), r: ["switch.missing"] }
]) assert.throws(() => decoder.apply(invalid), /需要重新同步/);
assert.equal(decoder.apply(change({ lu: 113 }))[id].state, "on");
const removed = decoder.apply({ r: [id] });
assert.equal(removed[id], null);
assert.throws(() => decoder.apply(change({ s: "off" })));
assert.equal(decoder.apply({ a: { [id]: state("unavailable") } })[id].state, "unavailable");
// A new subscription never reuses another subscription's base.
const many = create();
assert.throws(() => many.apply(change({ s: "on" })));
many.apply({ a: Object.fromEntries(Array.from({length: 2000}, (_, i) => ["sensor.x" + i, state()])) });
for (let i = 0; i < 500; i++) {
  const delta = many.apply({ c: { "sensor.x12": { "+": { lc: 200 + i, s: String(i) } } } });
  assert.deepEqual(Object.keys(delta), ["sensor.x12"]);
  assert.equal(delta["sensor.x12"].state, String(i));
}
console.log("HA subscribe_entities compressed snapshots, patches, tombstones and resync guards OK");
