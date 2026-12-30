import chromium from '@sparticuz/chromium';
import {chromium as pw} from 'playwright';
import assert from 'node:assert/strict';
const browser=await pw.launch({args:chromium.args,executablePath:await chromium.executablePath()});
try {
  const page=await browser.newPage({viewport:{width:1280,height:920}});
  const errors=[];
  page.on('pageerror',e=>errors.push(e.message));
  page.on('response',r=>{if(r.status()>=400)errors.push(r.url()+' '+r.status())});
  page.setDefaultTimeout(6500);
  const url=process.argv[2];
  assert.equal((await page.request.post(url+'/api/login',{data:{username:'admin',password:'integration-password'}})).status(),200);
  await page.goto(url+'/#system');
  await page.getByRole('heading',{name:'LVGL性能诊断',exact:true}).waitFor();
  const input=page.locator('#perf-seconds');
  const drag=page.locator('#perf-drag dd');
  const noDrag=['—','—','—','0','—','—','—','—'];
  await page.locator('#perf-start:enabled').waitFor();
  assert.deepEqual(await drag.allTextContents(),noDrag);
  await input.fill('3');
  await page.click('#perf-start');
  await page.waitForFunction(()=>document.querySelector('#perf-metrics').textContent.includes('60.08'));
  await page.waitForFunction(()=>{
    const [flip,pose,hz,count]=[...document.querySelectorAll('#perf-drag dd')].map(e=>Number(e.textContent));
    return count>=20 && flip===60.08 && hz===60.08 && Math.abs(pose-30)<2;
  });
  await page.reload();
  await page.waitForFunction(()=>document.querySelector('#perf-status').textContent==='采集中');
  await page.selectOption('#perf-window','0');
  await page.waitForFunction(()=>document.querySelector('#perf-status').textContent==='采集完成');
  assert.equal(await input.inputValue(),'3');
  const summary=await drag.allTextContents();
  assert.deepEqual(summary.slice(0,3),['—','—','—']);
  assert.ok(Number(summary[3])>100);
  assert.equal(summary[4],'60.08');
  assert.ok(Math.abs(Number(summary[5])-30)<1);
  assert.equal(summary[6],'12.00');
  assert.ok(Math.abs(Number(summary[7])-50)<1);
  for(const id of ['perf-fps','perf-render']){
    assert.ok(await page.locator('#'+id).evaluate(el=>{
      const pixels=el.getContext('2d').getImageData(0,0,el.width,el.height).data;
      let n=0;
      for(let i=0;i<pixels.length;i+=4)if(pixels[i]<45 && pixels[i+1]>55 && pixels[i+2]>90 && pixels[i+3]>100)n++;
      return n>100;
    }));
  }
  const download=page.waitForEvent('download');
  await page.click('#perf-export');
  assert.match((await download).suggestedFilename(),/performance-.*csv/);
  await page.setViewportSize({width:375,height:800});
  assert.ok(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.click('#perf-start');
  // Second run is entirely static. The FPS baseline must appear even
  // with no raw frames and the render plot must stay empty.
  await page.waitForFunction(()=>{
    const fields=[...document.querySelectorAll('#perf-metrics dd')].map(e=>e.textContent);
    return document.querySelector('#perf-status').textContent==='采集中' &&
      fields[0]==='60.08' && fields[1]==='—' && fields[2]==='—' &&
      Math.abs(Number(fields[3])-16.645)<0.006 && fields[9]==='0' &&
      document.querySelector('#perf-progress').value>=0.5;
  });
  assert.deepEqual(await drag.allTextContents(),noDrag);
  assert.ok(await page.locator('#perf-fps').evaluate(el=>{
    const pixels=el.getContext('2d').getImageData(0,0,el.width,el.height).data;
    let blue=0;
    for(let i=0;i<pixels.length;i+=4)if(pixels[i]<40 && pixels[i+2]>150 && pixels[i+3]>100)blue++;
    return blue>50;
  }));
  await page.click('#perf-stop');
  await page.waitForFunction(()=>document.querySelector('#perf-status').textContent==='已提前停止');
  assert.deepEqual(errors,[]);
  console.log('Web OK · capture, model pose vs flip, idle reset, chart pixels, reload, CSV, mobile, stop');
} finally {await browser.close()}
