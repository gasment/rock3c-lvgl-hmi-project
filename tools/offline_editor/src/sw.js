const prefix="rock3c-offline-", name=prefix+"__VERSION__";
const files=__FILES__;
self.addEventListener("install",e=>e.waitUntil((async()=>{
  const cache=await caches.open(name);
  await cache.addAll(files.map(f=>new Request(f,{cache:"reload"})));
})()));
self.addEventListener("activate",e=>e.waitUntil((async()=>{
  for(const old of await caches.keys())if(old.startsWith(prefix)&&old!==name)await caches.delete(old);
  await self.clients.claim();
})()));
self.addEventListener("fetch",e=>{
  const u=new URL(e.request.url);
  if(u.origin!==location.origin||e.request.method!=="GET")return;
  const path=u.pathname==="/"?"/index.html":u.pathname;
  if(files.includes(path))e.respondWith(caches.open(name).then(c=>c.match(path)).then(v=>v||fetch(e.request)));
});
