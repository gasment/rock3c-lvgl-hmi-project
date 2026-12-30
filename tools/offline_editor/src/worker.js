"use strict";
importScripts("/wasm_exec.js");
const loaded=(async()=>{
  const go=new Go();
  const response=await fetch("/editor.wasm");
  if(!response.ok)throw Error("无法加载编辑器核心");
  const {instance}=await WebAssembly.instantiate(await response.arrayBuffer(),go.importObject);
  go.run(instance).catch(e=>postMessage({fatal:e.message}));
  if(!self.offlineCore)throw Error("WebAssembly 启动失败");
})();
onmessage=async({data:{id,request}})=>{
  try{
    await loaded;
    const start=performance.now();
    const result=JSON.parse(self.offlineCore(JSON.stringify(request)));
    postMessage({id,result,ms:performance.now()-start});
  }catch(err){postMessage({id,result:{error:err.message}})}
};
