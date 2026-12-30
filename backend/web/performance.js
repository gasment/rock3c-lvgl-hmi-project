'use strict';

// Uses admin.js request() and tab selection. The browser never owns the timer.
(() => {
  const el = key => document.getElementById('perf-' + key);
  const seconds = el('seconds'), form = el('form'), start = el('start'), stop = el('stop');
  const states = {idle:'未采集',collecting:'采集中',completed:'采集完成',stopped:'已提前停止',error:'采集中断'};
  const path = 'system/performance';
  let frames = [], session = '', data, timer, generation = 0, busy = false, dirty = false;
  let failure = '', actionError = '';
  const visible = () => active === 'system' && !document.hidden;
  const collecting = () => data?.state === 'collecting';
  const fields = [
    ['fps','实时 FPS'], ['active_fps','全程活动 FPS'], ['render','最近渲染 · ms'],
    ['frame_interval','上屏间隔 · ms'], ['render_avg','平均渲染 · ms'], ['render_p50','P50 · ms'],
    ['render_p95','P95 · ms'], ['render_p99','P99 · ms'], ['render_max','最大耗时 · ms'],
    ['frames','采样帧数'], ['missed_vblank','漏刷次数'], ['miss_rate','漏刷率 · %']
  ];
  const createMetrics = (id, fields) => fields.map(([key, caption]) => {
    const box = document.createElement('div'), dt = document.createElement('dt'), dd = document.createElement('dd');
    dt.textContent = caption;
    box.append(dt, dd);
    el(id).append(box);
    return [key, dd];
  });
  const metrics = createMetrics('metrics', fields);
  const dragMetrics = createMetrics('drag', [
    ['drag_fps','实时翻页 FPS'], ['pose_fps','实时视角 FPS'],
    ['touch_hz','实时移动上报 · Hz'], ['drag_intervals','有效拖动帧间隔数'],
    ['drag_avg_fps','全程翻页 FPS'], ['pose_avg_fps','全程视角 FPS'],
    ['touch_age_avg_ms','触摸到上屏 · ms'], ['pose_repeat_pct','视角重复率 · %']
  ]);

  function controls() {
    const running = collecting();
    seconds.disabled = busy || !data;
    start.disabled = busy || !data?.ready || running || !!failure;
    stop.disabled = busy || !running || data.stopping;
    el('save').disabled = busy || !dirty;
    const m = data?.metrics;
    el('error').textContent = [failure, actionError, m?.error, m?.stalled ? '连续刷新等待中' :
      m?.missing && m?.budget && !m?.error && !m?.dropped ? '暂未收到采集数据' : '', m?.dropped ?
      '采集通道丢失 ' + m.dropped + ' 帧数据，统计可能不完整。' : ''].filter(Boolean).join(' ');
  }

  function paint() {
    const m = data.metrics;
    const running = collecting();
    if (!dirty) seconds.value = data.seconds;
    const status = el('status');
    status.textContent = data.stopping ? '正在停止' : states[data.state];
    status.dataset.state = running ? 'running' : data.state === 'error' ? 'failed' : '';
    const progress = el('progress');
    progress.max = m?.duration || data.seconds;
    progress.value = (data.elapsed_ms || 0) / 1000;
    const info = running ? '剩余 ' + m.remaining + ' 秒 · 本次 ' + m.duration + ' 秒，修改时长对下次生效。' :
      m ? '本次采集 ' + progress.value.toFixed(1) + ' 秒 · 新采集将覆盖当前数据。' :
      '单次采集 1–600 秒，开始时自动保存时长。结束后自动关闭板端监视。';
    el('tip').textContent = (!data.ready ? 'LVGL 面板未就绪。' : '') + info;
    const link = el('export');
    link.hidden = running || !session;
    link.href = '/api/' + path + '/export?session=' + session;
    for (const [key, value] of metrics) {
      const n = m?.[key];
      let text = '—';
      if (key === 'frames') text = String(n ?? 0);
      else if (key === 'fps' || key === 'frame_interval') {
        if (m && !m.missing && !failure && (key !== 'fps' || running)) text = n.toFixed(2);
      }
      else if (key === 'missed_vblank' && m) text = String(n);
      else if (['active_fps', 'miss_rate'].includes(key) && !m?.intervals) text = '—';
      else if (m?.frames) text = n.toFixed(2);
      value.textContent = text;
      value.classList.toggle('warn', !!n && (key === 'missed_vblank' || key === 'miss_rate' ||
        (key.startsWith('render') && n > m.budget)));
    }
    // A quiet page can show target FPS above, but cannot provide a drag sample.
    for (const [key, value] of dragMetrics) {
      const n = m?.[key];
      const live = key === 'drag_fps' || key === 'pose_fps' || key === 'touch_hz';
      let text = '—';
      if (key === 'drag_intervals') text = String(n ?? 0);
      else if (m?.drag_intervals && Number.isFinite(n) && (!live || (running && !m.missing && !failure)))
        text = n.toFixed(2);
      value.textContent = text;
    }
    controls();
    charts();
  }

  function plot(canvas, fps, begin, end, first) {
    const w = canvas.clientWidth, h = canvas.clientHeight;
    if (!w || !h) return;
    const dpr = Math.min(3, window.devicePixelRatio || 1);
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
    const c = canvas.getContext('2d');
    c.scale(dpr, dpr);
    const budget = data?.metrics?.budget || 0;
    const left = 46, right = w - 18, top = 24, bottom = h - 23;
    const x = t => left + (right-left)*(t-begin)/(end-begin);
    const target = budget ? 1000/budget : 0;
    const value = f => fps ? (f.active && f.interval_us ? Math.min(target,1e6/f.interval_us) : target) : f.render_us/1000;
    let peak = fps ? (target || 60)*1.08 : Math.max(20, budget*1.1);
    for(let i=first; i<frames.length; i++) peak = Math.max(peak, value(frames[i]) || 0);
    const ceiling = Math.ceil(peak/4)*4, y = v => bottom - (bottom-top)*v/ceiling;
    c.font = '12px system-ui';
    c.fillStyle = '#506077';
    c.fillText(fps ? 'FPS' : 'ms', 4, 12);
    c.textAlign = 'right';
    c.strokeStyle = '#e2e8f0';
    for(let i=0; i<=4; i++){
      const v = i*ceiling/4;
      c.fillText(String(v), left-8, y(v)+4);
      c.beginPath(); c.moveTo(left,y(v)); c.lineTo(right,y(v)); c.stroke();
    }
    const ticks = w < 420 ? 2 : 5;
    c.textAlign = 'center';
    for(let i=0; i<=ticks; i++){
      const t = begin+(end-begin)*i/ticks;
      c.fillText(+(t/1e6).toFixed(end-begin<5e6 ? 2 : 1)+'s', x(t),h-4);
    }
    if(!fps && budget){
      c.fillStyle = c.strokeStyle = '#bd374a';
      c.textAlign = 'right';
      c.fillText('预算 ' + budget.toFixed(3) + ' ms',right,12);
      c.setLineDash([5,4]); c.beginPath(); c.moveTo(left,y(budget)); c.lineTo(right,y(budget)); c.stroke();
      c.setLineDash([]);
    }
    c.strokeStyle = c.fillStyle = fps ? '#1759bb' : '#00846d';
    c.lineWidth = 1.5;
    c.beginPath();
    let drawn = false;
    if (fps && target) {
      // A step spans only its own interval. Never interpolate a missed
      // refresh across a quiet page or bridge missing telemetry.
      let connected=false;
      const segment=(from,to,v)=>{
        if(to<=begin || to<=from)return;
        if(connected)c.lineTo(x(from),y(v));
        else c.moveTo(x(Math.max(from,begin)),y(v));
        c.lineTo(x(to),y(v));
        drawn=connected=true;
      };
      for(let i=first; i<frames.length; i++){
        const f=frames[i];
        if(f.gap){connected=false; continue;}
        segment(frames[i-1]?.us || 0,f.us,value(f));
      }
      const last=frames.at(-1), m=data.metrics;
      if(!failure && !m.missing && (!last?.demand || m.stalled))
        segment(last?.us || 0,Math.min(end,data.elapsed_ms*1000),m.stalled ? 0 : target);
    } else if (!fps) {
      for(let i=first; i<frames.length; i++){
        const f=frames[i], px=x(f.us), py=y(value(f));
        if(i===first || f.gap || (!f.active && f.interval_us>100000)){
          c.moveTo(px,py); c.fillRect(px-1,py-1,2,2);
        }else c.lineTo(px,py);
        drawn=true;
      }
    }
    c.stroke();
    c.fillStyle = '#cc610e';
    for(let i=first; i<frames.length; i++){
      const f = frames[i];
      if(f.missed){c.beginPath(); c.arc(x(f.us),y(value(f)),3,0,Math.PI*2); c.fill();}
    }
    if(!drawn){
      c.textAlign='center'; c.fillStyle='#506077'; c.fillText('暂无采样帧', (right+left)/2, y(ceiling/2)-7);
    }
  }

  function charts() {
    if(!visible()) return;
    const span = Number(el('window').value)*1e6;
    const end = Math.max(1e6,(data?.elapsed_ms || 0)*1000,frames.at(-1)?.us || 0);
    const begin = span ? Math.max(0,end-span) : 0;
    let first=0;
    while(first<frames.length && frames[first].us<begin)first++;
    plot(el('fps'),true,begin,end,first);
    plot(el('render'),false,begin,end,first);
  }

  async function refreshCapture(){
    clearTimeout(timer);
    const token=++generation;
    if(!visible() || busy)return;
    try {
      const result=await request(path+'?session='+session+'&from='+frames.length);
      if(token!==generation)return;
      data=result;
      if(!data.from)frames=[];
      if(data.frames) for(const frame of data.frames) frames.push(frame);
      session=data.session || '';
      failure='';
      paint();
    } catch(error) {
      if(token!==generation)return;
      failure=error.message;
      if(data)paint(); else controls();
    } finally {
      if(token===generation && visible())timer=setTimeout(refreshCapture, collecting() && !failure ? 250 : 2000);
    }
  }

  async function act(op){
    if(busy || (op!=='stop' && !form.reportValidity()))return;
    busy=true;
    generation++;
    clearTimeout(timer);
    actionError='';
    controls();
    try{
      if(op==='stop')await request(path+'/stop','POST',{session});
      else {
        if(dirty){
          await request('command','POST',{binding:'panel.performance_duration',action:'number.set_value',data:{value:seconds.valueAsNumber}});
          dirty=false;
        }
        if(op==='start')await request('command','POST',{binding:'panel.performance_capture',action:'button.press'});
      }
    }catch(error){actionError=error.message;}
    finally {busy=false;controls();refreshCapture();}
  }
  seconds.addEventListener('input',()=>{dirty=true; controls();});
  form.addEventListener('submit',e=>{e.preventDefault(); if(!start.disabled)act('start');});
  el('save').addEventListener('click',()=>act('save'));
  stop.addEventListener('click',()=>act('stop'));
  el('window').addEventListener('change',charts);
  new ResizeObserver(charts).observe(el('fps'));
  window.addEventListener('hashchange',refreshCapture);
  document.addEventListener('visibilitychange',refreshCapture);
  refreshCapture();
})();
