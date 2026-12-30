const assert=require("node:assert/strict");
global.window=global;
require("../src/ha-delta.js");
require("../src/subscriptions.js");
const sent=[],published=[],errors=[];
const stream=OfflineSubscriptions.create({
  request(body,assigned){ sent.push(body); assigned?.(sent.length); return Promise.resolve(); },
  initial:data=>published.push(Object.keys(data)),
  delta:data=>published.push(Object.values(data)[0]?.state),
  onError:e=>errors.push(e)
});
const seed=id=>({a:{[id]:{s:"on",lc:1}}});
stream.set([]);
assert.equal(sent.length,0);
stream.set(["light.a"]);
stream.receive(1,seed("light.a"));
stream.set(["light.a"]);
stream.set(["light.b"]);
stream.set(["light.c"]);
stream.receive(1,{c:{"light.a":{"+":{s:"off",lc:2}}}});
stream.receive(2,seed("light.b"));
assert.deepEqual(published,[[],["light.a"],"off"]);
assert.equal(sent[2].subscription,2);
assert.deepEqual(sent[3].entity_ids,["light.c"]);
stream.receive(4,seed("light.c"));
assert.equal(sent[4].subscription,1);
stream.receive(1,seed("light.a"));
assert.deepEqual(published.at(-1),["light.c"]);
stream.set(null);
assert.deepEqual(sent[5],{type:"subscribe_entities"});
stream.receive(6,{a:{}});
stream.set([]);
assert.equal(sent.at(-1).subscription,6);
assert.equal(sent.some(x=>x.entity_ids?.length===0),false);
assert.equal(errors.length,0);
stream.set(["sensor.test"]);
stream.receive(sent.length,{r:["sensor.test"]});
assert.equal(errors.length,1);
stream.close();

global.OfflineActions={validate:()=>({rules:[{entity:"binary_sensor.test"}]})};
const plan=OfflineSubscriptions.planner(),project={};
const n={yaml:"v1",config:{tap_action:{service:"light.turn_on",target:{entity_id:"light.a"}},opacity:"0.6",text:'[[[ return helpers.state("sensor.x"); ]]]'}};
const read=(needs=[])=>plan(project,1,needs,{v:"sensor.y"},()=>[n],item=>item.config);
assert.deepEqual(read(["panel.datetime","sensor.x","switch.z"]),{ids:["binary_sensor.test","light.a","sensor.x","sensor.y","switch.z"],enumerate:false});
assert.equal(read(["@keys"]).enumerate,true);
n.yaml="v2";n.config={hold_action:{value:"[[[ return Object.keys(states).length; ]]]"}};
assert.deepEqual(plan(project,2,[],{},()=>[n],item=>item.config),{ids:["binary_sensor.test"],enumerate:true});
console.log("Project dependencies, replacement race, stale events, empty subscriptions and malformed baseline OK");
