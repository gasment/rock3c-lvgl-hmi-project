import assert from "node:assert/strict";
import {readFile} from "node:fs/promises";

const src = await readFile(new URL("../backend/web/style-bridge.js", import.meta.url));
const {styleProject, submitStyles, previewVariables} = await import("data:text/javascript;base64,"+src.toString("base64"));
const props=new Map();
const sync=previewVariables({style:{setProperty:(k,v)=>props.set(k,v),removeProperty:k=>props.delete(k)}});
sync({css_variables:{values:{"--a":"red"}},automation_variables:{"--a":"blue"}});
assert.equal(props.get("--a"),"blue");
sync({});
assert.equal(props.size,0);
function element(localName, attrs, children = []) {
  return {localName, id:attrs.id, children, getAttribute:name=>attrs[name] ?? null,
    attributes:Object.entries(attrs).map(([name,value])=>({name,value}))};
}
const el=element("button",{id:"lamp",class:"tile","data-type":"button","data-room":"A",style:"color:var(--ink)",onclick:"no"});
const home=element("section",{"data-page":"home"},[el]);
const input={revision:4,layout:{pages:{home:{containers:[{id:"lamp",type:"button",yaml:""}],popups:[]}}}};
const output=styleProject(input,{home},":root{--ink:#fff}");
const node=output.layout.pages.home.containers[0];
assert.equal(node.tag,"button");
assert.equal(node.style,"color:var(--ink)");
assert.deepEqual(node.attrs,{"data-room":"A"});
assert.equal(input.layout.css,undefined);
globalThis.fetch=async (url,options)=>{
  const save=options.method==="PUT";
  assert.equal(url,save?"/api/layout":"/api/styles/preview");
  assert.deepEqual(JSON.parse(options.body),output);
  return {ok:true,json:async()=>({save})};
};
assert.equal((await submitStyles(output)).save,false);
assert.equal((await submitStyles(output,{save:true})).save,true);
el.id="wrong";
assert.throws(()=>styleProject(input,{home},""));
