// Shared by the browser canvas and the Qt Quick Canvas.
var HMILineChartGeometry = (() => {
  function number(value) {
    if (typeof value !== 'number' && (typeof value !== 'string' || !value.trim())) return null;
    const numeric = Number(value);
    return Number.isFinite(numeric) ? numeric : null;
  }

  function length(value, fallback = 0) {
    if (typeof value === 'number') return Number.isFinite(value) ? value : fallback;
    const match = /^\s*(-?(?:\d+(?:\.\d+)?|\.\d+))(?:px)?\s*$/i.exec(String(value));
    return match ? Number(match[1]) : fallback;
  }

  // Same data-unit padding and outward snapping as plot_bound in line_chart.inc.
  function bound(limit,span,padding,step,upper) {
    const delta=typeof padding==="string" && padding.endsWith("%")
      ? span*(Number(padding.slice(0,-1))/100) : Number(padding||0);
    const value=upper?limit+delta:limit-delta;
    if(!Number.isFinite(value))return limit;
    if(!(step>0))return value;
    let units=value/step;
    const nearest=Math.round(units);
    if(Math.abs(units-nearest)<=4*Number.EPSILON*Math.abs(units))units=nearest;
    const result=(upper?Math.ceil(units):Math.floor(units))*step;
    return Number.isFinite(result)?result:value;
  }

  function calculate(width,height,padding,model) {
    const [top,right,bottom,left] = padding;
    const innerWidth = Math.max(0,width-left-right);
    const available = [];
    for (const point of model.points)
      for (const entry of point.series) if (entry.value !== null) available.push(entry.value);
    let min = number(model.min) ?? (available.length ? Math.min(...available) : 0);
    let max = number(model.max) ?? (available.length ? Math.max(...available) : 1);
    if (max <= min) {
      if (number(model.max) !== null && number(model.min) === null) min = max-Math.max(Math.abs(max)*0.1,1);
      else max = min+Math.max(Math.abs(min)*0.1,1);
    }
    if(available.length) {
      const span=max-min,step=model.range_step;
      const low=number(model.min)===null?bound(min,span,model.range_padding_bottom,step,false):min;
      const high=number(model.max)===null?bound(max,span,model.range_padding_top,step,true):max;
      if(high>low && Number.isFinite(high-low)){min=low;max=high;}
    }
    const names = model.points.map(point => point.showName && point.name ? length(point.styles.name['font-size'],16) : 0);
    let stateRoom = 0;
    for (const point of model.points)
      for (const entry of point.series)
        if (entry.showState && entry.value !== null && entry.state)
          stateRoom = Math.max(stateRoom,length(entry.styles.state['font-size'],15));
    const nameRoom = Math.max(0,...names);
    const axisY = Math.max(0,height-bottom-(nameRoom ? nameRoom*1.35+10 : 0));
    const plotTop = Math.min(axisY,top+(stateRoom ? stateRoom*1.35+12 : 0));
    const intervals = Math.max(0,model.points.length-1);
    const desiredGap = length(model.gap,NaN);
    const gap = Number.isFinite(desiredGap) && desiredGap > 0 ? desiredGap : intervals ? innerWidth/intervals : 0;
    const x0 = left+(innerWidth-gap*intervals)/2;
    const extent = Math.max(0,axisY-plotTop);
    const readings = [];
    const points = model.points.map((point,index) => {
      const x = x0+index*gap;
      const series = point.series.map(entry => {
        const value = entry.value;
        const y = value === null ? null : axisY-Math.max(0,Math.min(1,(value-min)/(max-min)))*extent;
        const size = Math.max(0,length(entry.styles.point.size,9));
        const reading = Object.assign({},entry,{x,y,size,stateY:y === null ? 0 : y-size/2-7});
        readings.push(reading);
        return reading;
      });
      return Object.assign({},point,{x,nameY:axisY+10,series});
    });
    return {min,max,axisY,left,right:Math.max(left,width-right),points,readings};
  }

  function paint(ctx,geometry,styles) {
    function stroke(s, fallbackWidth) {
      ctx.strokeStyle = s.color;
      ctx.lineWidth = Math.max(0,length(s.width,fallbackWidth));
      ctx.lineCap = 'round';
      ctx.lineJoin = 'round';
      ctx.globalAlpha = Math.max(0,Math.min(1,length(s.opacity,1)));
      return length(s.width,fallbackWidth) > 0;
    }
    if (stroke(styles.x_axis,1)) {
      ctx.beginPath();
      ctx.moveTo(geometry.left,geometry.axisY);
      ctx.lineTo(geometry.right,geometry.axisY);
      ctx.stroke();
    }
    const count = geometry.points[0]?.series.length ?? 0;
    for (let col = 0; col < count; col++) {
      let previous;
      let lastStyle;
      let drawing = false;
      for (const point of geometry.points) {
        const next = point.series[col];
        if (previous?.y != null && next.y !== null) {
          const style = previous.styles.line;
          const key = String(style.color)+'/'+length(style.width,3)+'/'+length(style.opacity,1);
          if (!drawing || key !== lastStyle) {
            if (drawing) ctx.stroke();
            drawing = stroke(style,3);
            if (drawing) {
              ctx.beginPath();
              ctx.moveTo(previous.x,previous.y);
            }
            lastStyle = key;
          }
          if (drawing) ctx.lineTo(next.x,next.y);
        } else if (drawing) {
          ctx.stroke();
          drawing = false;
        }
        previous = next;
      }
      if (drawing) ctx.stroke();
    }
    for (const point of geometry.points) {
      for (const entry of point.series) {
        if (entry.y === null || entry.size <= 0) continue;
        const s = entry.styles.point;
        ctx.globalAlpha = Math.max(0,Math.min(1,length(s.opacity,1)));
        ctx.beginPath();
        ctx.arc(entry.x,entry.y,entry.size/2,0,2*Math.PI);
        ctx.fillStyle = s.color;
        ctx.fill();
        const border = Math.max(0,length(s['border-width']));
        if (border && s['border-color']) {
          ctx.strokeStyle = s['border-color'];
          ctx.lineWidth = border;
          ctx.stroke();
        }
      }
    }
    ctx.globalAlpha = 1;
  }

  const palette = ['#247add','#c4551f','#218467','#8154cf','#ba4769','#157f91'];
  function seriesColor(index) { return palette[index % palette.length]; }

  return {number,length,calculate,paint,seriesColor};
})();
