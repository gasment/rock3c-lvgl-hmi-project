// Keep the previous stream until the replacement has sent its first snapshot.
// An empty entity_ids array is a wildcard in HA, so never send one.
(() => {
  "use strict";
  function create({request,initial,delta,onError}) {
    let current, pending, wanted, disabled=false, force=false;
    function fail(error) {
      if (!disabled) { close(); onError(error); }
    }
    function close() {
      disabled=true;
      clearTimeout(pending?.timeout);
      pending=current=null;
    }
    function release(stream) {
      if(stream) request({type:"unsubscribe_events",subscription:stream.id}).catch(fail);
    }
    function advance() {
      if(disabled || pending || !wanted || (!force && current?.key===wanted.key))return;
      force=false;
      const target=wanted;
      if(target.ids?.length===0){
        const prev=current;
        current={...target,id:null};
        if(prev?.id)release(prev);
        initial(Object.create(null),target);
        return;
      }
      const next=pending={...target, decoder:HAEntityDelta.create()};
      next.timeout=setTimeout(()=>fail(Error("等待实体初值超时")),16000);
      const body={type:"subscribe_entities"};
      if(target.ids)body.entity_ids=target.ids;
      request(body,id=>{next.id=id}).catch(fail);
    }
    function set(ids,reason,refresh=false) {
      wanted={key:ids===null?"*":ids.join(","),ids,reason};
      force ||= refresh;
      advance();
    }
    function receive(id,event) {
      const stream=pending?.id===id ? pending : current?.id===id ? current : null;
      if(!stream || disabled || !id)return;
      try {
        if(stream===pending && !event?.a)throw Error("缺少订阅初值");
        const updates=stream.decoder.apply(event);
        if(stream===current){delta(updates);return;}
        clearTimeout(stream.timeout);
        pending=null;
        if(stream.key!==wanted.key)release(stream);
        else{
          if(current?.id)release(current);
          current=stream;
          initial(updates,wanted);
        }
        advance();
      }catch(error){fail(error)}
    }
    return {set,receive,close};
  }

  // Templates on the display path are tracked by the Go binding engine.
  // Also reserve IDs for dormant actions, conditions and variables so the
  // first interaction does not have to wait for a state_changed event.
  const valid = id => /^[a-z_][a-z0-9_]*\.[a-z0-9_]+$/.test(id) && !id.startsWith("panel.");
  function planner() {
    const cache=new WeakMap();
    let lastSeq, fixed=new Set(),lastAutomation,lastGestures,lastProject;
    function plan(project,sequence,needs,variables,widgets,config) {
      if(lastSeq!==sequence || lastProject!==project || lastAutomation!==project.automation || lastGestures!==project.gestures) {
        const next=new Set();
        const scan=(val,key,to,visited)=>{
          if(val && typeof val==="object"){
            if(visited.has(val))return;
            visited.add(val);
            for(const [k,v] of Object.entries(val))scan(v,Array.isArray(val)?key:k,to,visited);
          }else if(typeof val==="string"){
            if(!["service","perform_action","action","type","items_path","attribute","path"].includes(key) && !val.includes("[[[")){
              for(const id of val.split(","))if(valid(id.trim()))to.add(id.trim());
            }
            if(val.includes("[[[")){
              // Action templates may only run after a tap, outside the display engine.
              if(/\bObject\.(?:keys|values|entries)\s*\(\s*states\s*\)/.test(val))to.add("@keys");
              for(const m of val.matchAll(/["'`]([a-z0-9_]+\.[a-z0-9_]+)(?:\.attributes(?:\.[\w.]+)?)?["'`]/g))
                if(valid(m[1]) && !/^(variables|item|entity|trigger|computed|attributes|states|helpers)\./.test(m[1]))to.add(m[1]);
            }
          }
        };
        for(const n of widgets()){
          let item=cache.get(n);
          if(!item || item.yaml!==n.yaml){
            const ids=new Set();
            scan(config(n),"",ids,new WeakSet());
            cache.set(n,item={ids,yaml:n.yaml});
          }
          for(const k of item.ids)next.add(k);
        }
        const info=OfflineActions.validate(project.automation,project.gestures,project.canvas);
        scan(info,"",next,new WeakSet());
        fixed=next;lastSeq=sequence;lastAutomation=project.automation;lastGestures=project.gestures;lastProject=project;
      }
      const ids=new Set(fixed);
      const enumerate=ids.delete("@keys") || needs.includes("@keys");
      for(const id of needs)if(valid(id))ids.add(id);
      for(const id of Object.values(variables||{}))if(typeof id==="string" && valid(id))ids.add(id);
      return {ids:[...ids].sort(),enumerate};
    }
    return plan;
  }
  window.OfflineSubscriptions=Object.freeze({create,planner,valid});
})();
