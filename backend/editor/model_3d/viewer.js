/* Editor-only view of the binary used by linux/model3d-probe. No scene
 * scripts, paths, entity lookup or actions are evaluated by the renderer. */
(() => {
  'use strict';
  const parsed = new WeakMap();
  const radians = Math.PI / 180;
  const modes = [
    {name:'off',      speed:0,    rgb:[.27,.37,.49],   tint:['#4d5d68','#546775']},
    {name:'cool',     speed:.92,  rgb:[.12,.66,1],     tint:['#326baa','#92c6ff']},
    {name:'heat',     speed:.67,  rgb:[1,.41,.13],     tint:['#d76b39','#ffbd91']},
    {name:'fan_only', speed:1.13, rgb:[.08,.81,.58],   tint:['#168571','#89e4bc']},
    {name:'auto',     speed:.76,  rgb:[.60,.45,.99],   tint:['#7065c5','#c1b5ff']},
    {name:'dry',      speed:.52,  rgb:[.01,.75,.83],   tint:['#168498','#83e5e4']}
  ];
  const clamp = (x, lo, hi) => Math.min(hi, Math.max(lo, x));
  const dot = (a, b) => a[0]*b[0] + a[1]*b[1] + a[2]*b[2];

  function check(condition, section) {
    if (!condition) throw new Error('三维模型数据无效（' + section + '）');
  }

  function parse(buffer) {
    if (parsed.has(buffer)) return parsed.get(buffer);
    check(buffer && buffer.byteLength >= 44, '文件头');
    const dv = new DataView(buffer), bytes = new Uint8Array(buffer);
    let pos = 0;
    const take = n => {
      check(pos + n <= bytes.length, '文件被截断');
      pos += n;
      return pos - n;
    };
    const u32 = () => dv.getUint32(take(4), true);
    const f32 = () => {
      const f = dv.getFloat32(take(4), true);
      check(Number.isFinite(f), '浮点数');
      return f;
    };
    const tag = () => String.fromCharCode(...bytes.subarray(take(8),pos));
    const id = () => {
      const s = String.fromCharCode(...bytes.subarray(take(32),pos));
      check(/^[a-z][a-z0-9_]*\0+$/.test(s), '标识符');
      return s.slice(0, s.indexOf('\0'));
    };
    const vec = () => [f32(), f32(), f32()];
    const magic = tag();
    check(magic === 'HMI3D001' || magic === 'HMI3D002', '版本');
    const n = u32(), ni = u32(), ng = u32(), nv = u32();
    const pivot = vec(), radius = f32(), initial = u32();
    check(n > 0 && n <= 1000000 && ni > 0 && ni <= 6000000 && ng > 0 &&
          ng <= 256 && nv <= 64 && initial < nv && radius > 0, '文件头');
    const groups = [], views = [], devices = [];
    let end = 0;
    for (let i=0; i<ng; ++i) {
      const offset = u32(), count = u32(), normal = vec();
      check(offset === end && count > 0 && count%3 === 0 &&
            normal.every(x => Math.abs(x) <= 1.001), '墙面组');
      groups.push({offset,count,normal,solid:0});
      end += count;
    }
    check(end === ni, '索引总数');
    for (let i=0; i<nv; ++i) {
      const name = id(), yaw = f32(), pitch = f32();
      check(pitch >= 0 && pitch <= 90 && !views.some(v => v.name === name), '相机预设');
      views.push({name,yaw,pitch});
    }
    const base = take(20*n);
    const indices = new Uint32Array(buffer,take(ni*4),ni);
    let lamps = 0, vis = null;
    const local = p => p.map((x,j) => (x-pivot[j])/radius);
    if (magic === 'HMI3D002') {
      const count = u32();
      check(count <= 8, '设备数');
      const world = () => {
        const v = vec();
        check(v.every(x => Math.abs(x) < 1e5), '设备坐标');
        return v;
      };
      for (let i=0; i<count; ++i) {
        const name = id(), nl = u32(), na = u32(), nf = u32();
        check(!devices.some(d => d.id === name) && nl <= 4 && na <= 4 && nf <= 1, '设备表');
        const d = {id:name,lights:[],anchors:[],flow:null};
        for (let j=0; j<nl; ++j) {
          const point = world(), rgb = vec(), gain = f32();
          check(gain >= 0 && gain < 1e5 && rgb.every(x => x>=0 && x<=1), '光源');
          d.lights.push({point,rgb,gain,high:point[1]>pivot[1]+.15*radius});
          ++lamps;
        }
        for (let j=0; j<na; ++j) {
          const anchor = id();
          check(!d.anchors.some(a => a.id === anchor), '热点');
          d.anchors.push({id:anchor,device:i,point:local(world())});
        }
        if (nf) {
          const flow = {id:id(),origin:local(world()),bend:local(world()),tip:local(world()),
                        across:world(),widths:[f32(),f32()],lanes:u32()};
          check(flow.lanes > 0 && flow.lanes <= 64 && flow.widths.every(x => x > 0 && x < 1e4), '出风口');
          flow.widths = flow.widths.map(x => x/radius);
          d.flow = flow;
        }
        devices.push(d);
      }
      if (pos !== bytes.length) {
        check(tag() === 'VISIB001' && u32() === n && u32() === lamps+2, '可见性表');
        vis = bytes.subarray(take(n*(lamps+2)),pos);
      }
    }
    check(pos === bytes.length, '多余数据');
    const positions = new Float32Array(3*n);
    const flags = i => bytes[base+i*20+19];
    for (let i=0; i<n; ++i) {
      for (let k=0; k<3; ++k) {
        const x = (dv.getFloat32(base+20*i+4*k,true)-pivot[k])/radius;
        check(Math.abs(x) <= 1.001, '顶点坐标');
        positions[3*i+k] = x;
      }
      check((flags(i)>>1) <= devices.length, '发光面');
    }
    for (const g of groups) {
      for (let j=0; j<g.count; ++j) {
        const idx = indices[g.offset+j];
        check(idx<n, '顶点索引');
        if (flags(idx)&1) {
          check(g.solid === j, '剔除顺序');
          ++g.solid;
        }
      }
      check(g.solid%3===0, '剔除边界');
    }
    const model = {n,pivot,radius,initial,views,groups,positions,devices,base,bytes,dv,vis,lamps,
                   indices:n<=65536 ? new Uint16Array(indices) : indices, legacy:magic==='HMI3D001'};
    parsed.set(buffer,model);
    return model;
  }

  function inspect(buffer) {
    const m = parse(buffer);
    return {views:m.views.map(v => v.name), initial:m.views[m.initial].name,
            devices:m.devices.map(d => ({id:d.id,anchors:d.anchors.map(a=>a.id),
                                         flows:Number(!!d.flow),lights:d.lights.length}))};
  }

  // Identical additive diffuse basis and tone curve to lighting.h. Only the
  // immutable basis is shared between widgets. Each keeps its own color VBO.
  function lighting(m) {
    const {n,dv,bytes,pivot,radius,devices,vis,lamps} = m;
    const stride = 3*(2+devices.length);
    const terms = new Float32Array(n*stride);
    const warm = [.52,.42,.30], cold = [.062,.115,.213];
    const day = [1.065,1.105,1.18], night = [.165,.262,.363];
    const sun = [-1.1,1.1,.58].map((v,j) => pivot[j]+radius*v);
    const p = [0,0,0], normal = [0,0,0], albedo = [0,0,0];
    let dist = 0;
    function diffuse(light) {
      const x = light[0]-p[0], y = light[1]-p[1], z = light[2]-p[2];
      dist = x*x+y*y+z*z;
      return Math.max(0,(x*normal[0]+y*normal[1]+z*normal[2])/(127*Math.sqrt(.00001+dist)));
    }
    for (let i=0; i<n; ++i) {
      const v = m.base+20*i, t = i*stride, a = i*(2+lamps);
      for (let j=0; j<3; ++j) {
        p[j] = dv.getFloat32(v+4*j,true);
        normal[j] = dv.getInt8(v+12+j);
        albedo[j] = bytes[v+16+j]**2/65025;
      }
      if (m.legacy) {
        const dir = (-.38*normal[0]+.84*normal[1]+.38*normal[2])/127;
        const l = .68+.11*normal[1]/127+.29*Math.max(0,dir);
        for (let k=0; k<3; ++k) terms[t+k] = Math.min(255,l*bytes[v+16+k]);
        continue;
      }
      const sky = .185+(.44+.415*(.53+.47*normal[1]/127))*(vis?vis[a]/255:1);
      const direct = diffuse(sun)*(vis?vis[a+1]/255:1);
      for (let k=0; k<3; ++k) {
        terms[t+k] = albedo[k]*(sky*day[k]+direct*warm[k]);
        terms[t+3+k] = albedo[k]*(sky*night[k]+direct*cold[k]);
      }
      let column = a+2;
      for (let j=0; j<devices.length; ++j) {
        const d = devices[j], out = t+6+3*j;
        for (const lamp of d.lights) {
          const cos = diffuse(lamp.point);
          const bounce=lamp.high ? .32 : .17;
          let l = (lamp.high?9.8:.50)*lamp.gain*(bounce+(1-bounce)*cos)/((lamp.high ? 1.45 : .058)+dist);
          if (vis) l *= bounce+(1-bounce)*vis[column++]/255;
          for (let k=0; k<3; ++k) terms[out+k] += albedo[k]*l*lamp.rgb[k]**2;
        }
        if ((bytes[v+19]>>1)===j+1 && d.lights.length) {
          for (let k=0; k<3; ++k) terms[out+k] += 1.9*d.lights[0].rgb[k]**2;
        }
      }
    }
    return terms;
  }

  // Match ambient_level in lighting.h. Zero means use the theme fallback.
  function ambientLevel(value,previous) {
    if (value==null || String(value).trim()==="") return 0;
    const percent=Number(value);
    if (!Number.isFinite(percent) || percent<0) return 0;
    if (percent===0) return 1;
    if (percent>=100) return 101;
    const x=1+percent;
    return previous && Math.abs(x-previous)<.8 ? previous : Math.round(x);
  }

  function illuminate(m,states,day,colors) {
    const terms = m.terms || (m.terms=lighting(m));
    const stride = 3*(2+m.devices.length);
    const enabled = [];
    m.devices.forEach((d,j) => {
      if (states[j] && d.lights.length) enabled.push(6+3*j);
    });
    for (let i=0; i<m.n; ++i) {
      const owner = (m.bytes[m.base+i*20+19]>>1)-1;
      const led = owner>=0 && m.devices[owner].flow;
      for (let k=0; k<3; ++k) {
        const t = i*stride+k;
        if (m.legacy) colors[3*i+k] = Math.round(terms[t]);
        else if (led) colors[3*i+k] = (states[owner]?255:78)*modes[states[owner]].rgb[k];
        else {
          let l = day*terms[t]+(1-day)*terms[t+3];
          for (let j=0; j<enabled.length; ++j) l += terms[t+enabled[j]];
          const mapped=l<.85?l/(.82+.48*l):1-.307818/(1+1.7666*(l-.85));
          colors[3*i+k] = Math.round(255*Math.sqrt(mapped));
        }
      }
    }
  }

  function projection(camera,w,h) {
    const a=camera.yaw*radians, b=camera.pitch*radians;
    const c=Math.cos(a), s=Math.sin(a), t=Math.sin(b), k=Math.cos(b);
    const zoom=.96*Math.min(w,h), x=zoom/w, y=zoom/h;
    const eye=[s*k,t,c*k];
    return {eye, mat:new Float32Array([
      c*x, -s*t*y, -.96*eye[0],
      0,    k*y,   -.96*eye[1],
     -s*x, -c*t*y, -.96*eye[2]
    ])};
  }

  // Project in logical CSS pixels. Match the collision solver's half-away
  // rounding, including left/up displacements and the dense fallback grid.
  const radius=22, spacing=46, limit=spacing*spacing;
  const distance = (x,y,q) => (x-q.x)**2+(y-q.y)**2;
  const round = x => x<0 ? -Math.round(-x) : Math.round(x);
  const bound = (x,size) => clamp(x,radius,size-1-radius);

  function place(spots,mat,w,h) {
    for (const p of spots) {
      p.x=p.y=-1;
      if (w<=2*radius || h<=2*radius || w>32767 || h>32767) continue;
      const [x,y,z]=p.point;
      const nx=x*mat[0]+y*mat[3]+z*mat[6], ny=x*mat[1]+y*mat[4]+z*mat[7];
      if (Math.abs(nx)>1 || Math.abs(ny)>1) continue;
      p.ax=Math.min(w-1,round(.5*(1+nx)*w));
      p.ay=Math.min(h-1,round(.5*(1-ny)*h));
      p.x=bound(p.ax,w);
      p.y=bound(p.ay-36,h);
    }
    for (let pass=0; pass<6; ++pass) {
      let overlap=false;
      for (let i=0; i<spots.length; ++i) {
        const p=spots[i];
        if (p.x<0) continue;
        for (let j=0; j<i; ++j) {
          const q=spots[j], d2=distance(p.x,p.y,q);
          if (q.x<0 || d2>=limit) continue;
          overlap=true;
          const scale=d2 ? ((spacing+1.5)/Math.sqrt(d2)-1)*.5 : 0;
          const dx=d2 ? round((p.x-q.x)*scale) : spacing/2, dy=round((p.y-q.y)*scale);
          p.x=bound(p.x+dx,w); p.y=bound(p.y+dy,h);
          q.x=bound(q.x-dx,w); q.y=bound(q.y-dy,h);
        }
      }
      if (!overlap) return;
    }
    for (let i=0; i<spots.length; ++i) {
      const p=spots[i];
      const free = (x,y) => {
        for (let j=0; j<i; ++j) if (spots[j].x>=0 && distance(x,y,spots[j])<limit) return false;
        return true;
      };
      if (p.x<0 || free(p.x,p.y)) continue;
      let best=Infinity,bx=-1,by=-1;
      for (let y=radius; y<h-radius; y+=spacing) {
        for (let x=radius; x<w-radius; x+=spacing) {
          const d2=distance(x,y,p);
          if (d2<best && free(x,y)) {best=d2; bx=x; by=y;}
        }
      }
      p.x=bx; p.y=by;
    }
  }

  function drawSpots(ctx,m,spots,states,night) {
    function circle(x,y,r,color) {
      ctx.beginPath();
      ctx.arc(x,y,r,0,2*Math.PI);
      ctx.fillStyle=color;
      ctx.fill();
    }
    ctx.strokeStyle=night?'#e9effbf5':'#fffffff5';
    ctx.lineCap='round';
    for (const p of spots) {
      if (p.x<0) continue;
      const state=states[p.device], flow=m.devices[p.device].flow;
      const color=!flow && state ? (night?'#ffcf87':'#e59929') : modes[state].tint[night?1:0];
      ctx.lineWidth=1.7;
      ctx.beginPath();
      ctx.moveTo(p.ax,p.ay);
      ctx.lineTo(p.x,p.y);
      ctx.stroke();
      circle(p.ax,p.ay,2.5,ctx.strokeStyle);
      ctx.save();
      ctx.translate(p.x,p.y);
      circle(0,1,21,'#0c1b3228');
      circle(0,0,18,color+'f6');
      ctx.stroke();
      if (night && state) ctx.strokeStyle='#324e70';
      ctx.lineWidth=2;
      ctx.beginPath();
      if (flow) {
        ctx.moveTo(-8,-3); ctx.lineTo(2,-3); ctx.bezierCurveTo(7,-3,6,-10,1,-7);
        ctx.moveTo(-9,1); ctx.lineTo(7,1);
        ctx.moveTo(-6,5); ctx.lineTo(1,5); ctx.bezierCurveTo(5,5,4,11,0,9);
      } else {
        ctx.arc(0,-3,6,0,2*Math.PI);
        ctx.moveTo(-3,6); ctx.lineTo(3,6);
        ctx.moveTo(-1,9); ctx.lineTo(1,9);
      }
      ctx.stroke();
      ctx.restore();
    }
  }

  const meshVS = 'attribute vec3 xyz,rgb; uniform mat3 camera; varying lowp vec3 color;'+
                 'void main(){color=rgb;gl_Position=vec4(camera*xyz,1.);}';
  const meshFS = 'precision mediump float; varying lowp vec3 color; uniform float alpha;'+
                 'void main(){gl_FragColor=vec4(color*alpha,alpha);}';
  const airVS = `precision highp float;
attribute vec2 uv;
uniform mat3 camera;
uniform vec3 origin,bend,tip,across;
uniform vec2 widths;
varying mediump vec2 flowUV;
void main(){
  float v=uv.y;
  vec3 center=mix(mix(origin,bend,v),mix(bend,tip,v),v);
  vec3 point=center+across*(uv.x*mix(widths.x,widths.y,v));
  gl_Position=vec4(camera*point,1.);
  flowUV=uv;
}`;

  const airFS = `#ifdef GL_OES_standard_derivatives
#extension GL_OES_standard_derivatives : enable
#endif
precision mediump float;
varying mediump vec2 flowUV;
uniform float lanes,phase;
uniform vec3 color;
void main(){
  float v=flowUV.y;
  float k=flowUV.x*max(1.,lanes-1.);
  float dist=lanes<1.5?abs(k):abs(fract(k+.5*(lanes-1.)+.5)-.5);
  float feather=.04;
#ifdef GL_OES_standard_derivatives
  feather=max(feather,min(.36,1.4*fwidth(k)));
#endif
  float edge=1.-smoothstep(0.,feather,dist);
  float wave=sin(6.2831853*(2.13*v-phase+.1*abs(k)));
  float pulse=smoothstep(.07,.89,wave);
  float veil=.32*(1.-smoothstep(.35,.5,abs(flowUV.x)));
  float alpha=(veil+edge*(.29+.48*pulse))*(1.-smoothstep(.04,.99,v));
  vec3 tint=mix(color,vec3(.97,1.,1.),edge*pulse*.8);
  gl_FragColor=vec4(tint*alpha,alpha);
}`;


  // Share one GPU context across the editor and preview, avoiding the
  // browser's per-page WebGL context limit when a layout contains many rooms.
  // Draw into each widget's own transparent canvas before yielding to the
  // browser. No readPixels, no network activity and no retained frame loop
  // on idle or off-screen widgets.
  let gpu=null;
  const instances = new Set();

  function connect(canvas) {
    const gl=canvas.getContext('webgl',{alpha:true,antialias:false,depth:true,
                                        premultipliedAlpha:true,preserveDrawingBuffer:false});
    if (!gl) throw new Error('三维模型预览需要 WebGL，请启用浏览器硬件加速');
    const wide = gl.getExtension('OES_element_index_uint');
    gl.getExtension('OES_standard_derivatives');
    function program(vs,fs,attributes,uniforms) {
      const p=gl.createProgram();
      try {
        for (const [type,source] of [[gl.VERTEX_SHADER,vs],[gl.FRAGMENT_SHADER,fs]]) {
          const sh=gl.createShader(type);
          gl.shaderSource(sh,source);
          gl.compileShader(sh);
          if (!gl.getShaderParameter(sh,gl.COMPILE_STATUS)) {
            const message=gl.getShaderInfoLog(sh);
            gl.deleteShader(sh);
            throw new Error('三维着色器编译失败 ' + message);
          }
          gl.attachShader(p,sh);
          gl.deleteShader(sh);
        }
        attributes.forEach((name,i)=>gl.bindAttribLocation(p,i,name));
        gl.linkProgram(p);
        if (!gl.getProgramParameter(p,gl.LINK_STATUS)) {
          throw new Error('三维着色器链接失败 ' + gl.getProgramInfoLog(p));
        }
        const result={p};
        for (const name of uniforms) result[name]=gl.getUniformLocation(p,name);
        return result;
      } catch (e) {
        gl.deleteProgram(p);
        throw e;
      }
    }

    function upload(data,target=gl.ARRAY_BUFFER) {
      const buf=gl.createBuffer();
      gl.bindBuffer(target,buf);
      gl.bufferData(target,data,gl.STATIC_DRAW);
      return buf;
    }
    const mesh=program(meshVS,meshFS,['xyz','rgb'],['camera','alpha']);
    const air=program(airVS,airFS,['uv'],['camera','origin','bend','tip','across','widths','lanes','phase','color']);
    const uv=new Float32Array(98*2);
    for (let i=0; i<98; ++i) {
      uv[2*i]=i%2 ? .5 : -.5;
      uv[2*i+1]=Math.floor(i/2)/48;
    }
    const strip=upload(uv);
    const geometry=new Map();
    function release(m,instance) {
      const res=geometry.get(m);
      if (!res) return;
      if (instance) {
        const active=res.lighting.get(instance);
        if (active) gl.deleteBuffer(active.rgb);
        res.lighting.delete(instance);
        if (res.lighting.size) return;
      }
      for (const state of res.lighting.values()) gl.deleteBuffer(state.rgb);
      gl.deleteBuffer(res.xyz);
      gl.deleteBuffer(res.ibo);
      geometry.delete(m);
    }
    function buffers(instance,m,key,states,day) {
      let res=geometry.get(m);
      if (!res) {
        if (m.indices.BYTES_PER_ELEMENT===4 && !wide) throw new Error('浏览器不支持模型所需的 32 位顶点索引');
        res={xyz:upload(m.positions),ibo:upload(m.indices,gl.ELEMENT_ARRAY_BUFFER),
             lighting:new Map()};
        geometry.set(m,res);
      }
      let active=res.lighting.get(instance);
      if (!active) {
        active={rgb:gl.createBuffer(),colors:new Uint8Array(3*m.n),key:null};
        res.lighting.set(instance,active);
      }
      if (active.key!==key) {
        illuminate(m,states,day,active.colors);
        gl.bindBuffer(gl.ARRAY_BUFFER,active.rgb);
        gl.bufferData(gl.ARRAY_BUFFER,active.colors,gl.DYNAMIC_DRAW);
        active.key=key;
      }
      return {xyz:res.xyz,ibo:res.ibo,rgb:active.rgb};
    }

    function render(instance,m,projection,key,states,day,phases,w,h,ctx) {
      const {mat,eye}=projection;
      const {xyz,rgb,ibo}=buffers(instance,m,key,states,day);
      const bytes=m.indices.BYTES_PER_ELEMENT, type=bytes===2 ? gl.UNSIGNED_SHORT : gl.UNSIGNED_INT;
      // Grow the shared target lazily. Different widget sizes shouldn't
      // reallocate the default framebuffer on every animation frame.
      if (w>canvas.width) canvas.width=w;
      if (h>canvas.height) canvas.height=h;
      gl.viewport(0,0,w,h);
      gl.enable(gl.SCISSOR_TEST); gl.scissor(0,0,w,h);
      gl.enable(gl.DEPTH_TEST); gl.depthMask(true);
      gl.clearColor(0,0,0,0);
      gl.clear(gl.COLOR_BUFFER_BIT|gl.DEPTH_BUFFER_BIT);
      gl.disable(gl.BLEND);
      gl.blendFunc(gl.ONE,gl.ONE_MINUS_SRC_ALPHA);
      gl.enableVertexAttribArray(0);
      function pass(fade) {
        gl.useProgram(mesh.p);
        gl.uniformMatrix3fv(mesh.camera,false,mat);
        gl.bindBuffer(gl.ELEMENT_ARRAY_BUFFER,ibo);
        gl.bindBuffer(gl.ARRAY_BUFFER,xyz);
        gl.vertexAttribPointer(0,3,gl.FLOAT,false,0,0);
        gl.enableVertexAttribArray(1);
        gl.bindBuffer(gl.ARRAY_BUFFER,rgb);
        gl.vertexAttribPointer(1,3,gl.UNSIGNED_BYTE,true,0,0);
        for (const g of m.groups) {
          const f=clamp((dot(eye,g.normal)-.012)/.19,0,1);
          if (f===1 || (f>0)!==fade) continue;
          gl.uniform1f(mesh.alpha,1-f*f*(3-2*f));
          if (g.solid) {
            gl.enable(gl.CULL_FACE);
            gl.drawElements(gl.TRIANGLES,g.solid,type,g.offset*bytes);
            gl.disable(gl.CULL_FACE);
          }
          if (g.count>g.solid) gl.drawElements(gl.TRIANGLES,g.count-g.solid,type,(g.offset+g.solid)*bytes);
        }
      }
      pass(false);
      gl.enable(gl.BLEND);
      gl.depthMask(false);
      for (let i=0; i<m.devices.length; ++i) {
        const flow=m.devices[i].flow;
        if (!flow || !states[i]) continue;
        gl.useProgram(air.p);
        gl.uniformMatrix3fv(air.camera,false,mat);
        for (const name of ['origin','bend','tip','across']) gl.uniform3fv(air[name],flow[name]);
        gl.uniform2fv(air.widths,flow.widths);
        gl.uniform1f(air.lanes,flow.lanes);
        gl.uniform1f(air.phase,phases[i]);
        gl.uniform3fv(air.color,modes[states[i]].rgb);
        gl.bindBuffer(gl.ARRAY_BUFFER,strip);
        gl.disableVertexAttribArray(1);
        gl.vertexAttribPointer(0,2,gl.FLOAT,false,0,0);
        gl.drawArrays(gl.TRIANGLE_STRIP,0,98);
      }
      gl.depthMask(true);
      pass(true);
      ctx.setTransform(1,0,0,1,0,0);
      ctx.clearRect(0,0,ctx.canvas.width,ctx.canvas.height);
      ctx.drawImage(canvas,0,canvas.height-h,w,h,0,0,ctx.canvas.width,ctx.canvas.height);
    }

    function dispose() {
      for (const m of geometry.keys()) release(m);
      gl.deleteBuffer(strip);
      gl.deleteProgram(air.p);
      gl.deleteProgram(mesh.p);
      canvas.width=canvas.height=1;
      gl.getExtension('WEBGL_lose_context')?.loseContext();
    }
    return {render,release,dispose,canvas,lost:false};
  }

  function ensureGPU() {
    if (gpu) return;
    const target=document.createElement('canvas');
    gpu=connect(target);
    target.addEventListener('webglcontextlost',event => {
      if (gpu?.canvas!==target) return;
      event.preventDefault();
      gpu.lost=true;
      for (const view of instances) view.pause();
    });
    target.addEventListener('webglcontextrestored',() => {
      if (gpu?.canvas!==target) return;
      try {
        gpu=connect(target);
        for (const view of instances) view.request();
      } catch(e) {
        for (const view of instances) view.error(e);
      }
    });
  }

  let releaseTask=0;
  function mount(host,buffer,options={}) {
    const model=parse(buffer);
    const canvas=document.createElement('canvas');
    canvas.style.cssText='display:block;position:relative;width:100%;height:100%;touch-action:none;user-select:none';
    const ctx=canvas.getContext('2d');
    if (!ctx) throw new Error('无法创建三维模型预览画布');
    ensureGPU();
    clearTimeout(releaseTask);
    const spots=model.devices.flatMap(d=>d.anchors.map(a=>({...a,x:-1,y:-1})));
    const phases=new Float32Array(model.devices.length);
    let opts={},camera=null,states=[],key='',wind=false,contact=null;
    let level=0, day=1;
    // The property inspector explicitly opts out of preview-only touch dispatch.
    const touch=options.touch===false ? null : options.touch || (typeof PreviewTouch!=='undefined' ? PreviewTouch : null);
    let cancelTouch=null, home, motion=null, alarm=0;
    const curves=["linear","ease-in","ease-out","ease-in-out"];
    const yaw=a=>a%360>180?a%360-360:a%360< -180?a%360+360:a%360;
    function pose(target) {
      if (Number.isFinite(target?.yaw) && Number.isFinite(target?.pitch))
        return {yaw:yaw(target.yaw),pitch:clamp(target.pitch,17,90)};
      const p=target ? model.views.find(v=>v.name===target) : model.views[model.initial];
      return p && {yaw:p.yaw,pitch:p.pitch};
    }
    function stopMotion(){
      motion=null;
      clearTimeout(alarm);
      alarm=0;
    }
    function setCamera(angle){
      camera=angle;
      opts.onCamera?.({...angle});
    }
    // Match the native camera in pixel space, before yaw wrapping. The
    // browser already coalesces pointer events. Never delay the final point.
    function follow(now, release=false) {
      const p=contact.target, old=contact.follow;
      const dt=old?now-old.time:0;
      const weight=!release && dt>0 && dt<=32 && now-p.time<24 ? 3/(3+dt) : 0;
      function axis(value,delta,prior,shown) {
        if(!weight || !delta || delta*prior<0 || delta*(value-shown)<=0)return value;
        const residual=(value-shown)*weight;
        return Math.abs(residual)<.05?value:value-clamp(residual,-2,2);
      }
      const dx=p.x-(old?.target.x??0),dy=p.y-(old?.target.y??0);
      const x=axis(p.x,dx,old?.dx,old?.x), y=axis(p.y,dy,old?.dy,old?.y);
      contact.follow={time:now,target:p,x,y,dx,dy};
      const f=1/(contact.size*radians);
      setCamera({yaw:yaw(contact.camera.yaw-4.1*x*f),pitch:clamp(contact.camera.pitch+2.08*y*f,17,90)});
      if(x===p.x && y===p.y)contact.target=null;
      else request();
    }
    function scheduleReturn(){
      const cfg=opts.auto_reset;
      clearTimeout(alarm);
      if(!live || !cfg || cfg.enabled===false || contact || motion ||
          (!yaw(camera.yaw-home.yaw) && camera.pitch===home.pitch))return;
      alarm=setTimeout(()=>command({kind:0,ms:cfg.duration??600,easing:cfg.easing??3}),cfg.delay??5000);
    }
    function command({kind=0,view,yaw:azimuth,pitch,ms=500,easing=3}={}){
      if(!live || contact)return;
      const to=kind===0?home:pose(kind===1?{yaw:azimuth,pitch}:view);
      if(!to)return;
      stopMotion();
      const delta=yaw(to.yaw-camera.yaw);
      if(ms>0 && (delta || to.pitch!==camera.pitch)){
        motion={from:camera,to,delta,start:performance.now(),ms,
                curve:typeof easing==="number"?easing:curves.indexOf(easing)};
      }else{
        setCamera(to);
        scheduleReturn();
      }
      request();
    }
    function advance(now){
      const {from,to,delta,start,ms,curve}=motion;
      const t=clamp((now-start)/ms,0,1);
      if(t>=1){
        motion=null;
        setCamera(to);
        scheduleReturn();
        return;
      }
      const q=curve===0?t:curve===1?t*t:curve===2?t*(2-t):t*t*(3-2*t);
      setCamera({yaw:yaw(from.yaw+delta*q),pitch:from.pitch+(to.pitch-from.pitch)*q});
    }
    let live=true, visible=true, frame=0,last=0,width=0,height=0;
    const view={model,pause,request,error};
    function pause() {
      if (frame) cancelAnimationFrame(frame);
      frame=last=0;
    }
    function error(e) {
      pause();
      opts.onError?.(e.message || String(e));
    }
    function request() {
      if (live && visible && !frame && !gpu.lost && !document.hidden) frame=requestAnimationFrame(draw);
    }
    function draw(now) {
      frame=0;
      if (!live || !visible || gpu.lost) return;
      width=canvas.clientWidth;
      height=canvas.clientHeight;
      if (!width || !height || !canvas.isConnected) {last=0; return;}
      try {
        const seconds=last ? (now-last)/1000 : 0;
        last=wind ? now : 0;
        for (let i=0; i<states.length; ++i) {
          if (model.devices[i].flow && states[i]) phases[i]=(phases[i]+seconds*modes[states[i]].speed)%1;
        }
        const scale=Math.min(window.devicePixelRatio||1,2,2048/Math.max(width,height));
        const w=Math.max(1,Math.round(width*scale)), h=Math.max(1,Math.round(height*scale));
        if (canvas.width!==w) canvas.width=w;
        if (canvas.height!==h) canvas.height=h;
        if(contact?.target)follow(now);
        else if(motion)advance(now);
        const p=projection(camera,width,height);
        const factor=Math.min(2,2048/Math.max(width,height));
        gpu.render(view,model,p,key,states,day,phases,Math.max(1,Math.round(width*factor)),
                   Math.max(1,Math.round(height*factor)),ctx);
        if (opts.hotspots!==false) {
          place(spots,p.mat,width,height);
          ctx.setTransform(w/width,0,0,h/height,0,0);
          drawSpots(ctx,model,spots,states,opts.night);
        }
        if (wind || motion) request();
      } catch(e) {error(e);}
    }

    function hit(x,y) {
      if (opts.hotspots===false || x<0 || y<0 || x>=width || y>=height) return null;
      return spots.find(p=>p.x>=0 && distance(x,y,p)<=radius*radius);
    }
    function point(e) {
      const b=canvas.getBoundingClientRect();
      if (b.width<=0 || b.height<=0) return null;
      return {x:round((e.clientX-b.left)*width/b.width), y:round((e.clientY-b.top)*height/b.height)};
    }
    function reset() {
      const old=contact;
      contact=null;
      if (old && cancelTouch) cancelTouch();
      else if (old && canvas.hasPointerCapture(old.id)) canvas.releasePointerCapture(old.id);
      if(old)scheduleReturn();
      canvas.style.cursor=opts.interactive && opts.rotate!==false ? 'grab' : 'default';
    }
    function start(e) {
      if (contact || !opts.interactive || !e.isPrimary || e.button!==0 || !width || !height) return;
      const p=point(e);
      if (!p) return;
      const spot=hit(p.x,p.y);
      if (!spot && opts.rotate===false) return;
      e.stopPropagation(); e.preventDefault();
      stopMotion();
      if (!touch) canvas.setPointerCapture(e.pointerId);
      contact={...p,id:e.pointerId,spot,camera,drag:false,size:Math.min(width,height)};
    }
    function move(e) {
      if (!opts.interactive) return;
      const p=point(e);
      if (!contact) {
        if (p && e.type==='pointermove')
          canvas.style.cursor=hit(p.x,p.y)?'pointer':opts.rotate===false?'default':'grab';
        return;
      }
      if (contact.id!==e.pointerId) return;
      e.stopPropagation();
      if (!p) {reset(); return;}
      const dx=p.x-contact.x,dy=p.y-contact.y;
      if (Math.max(Math.abs(dx),Math.abs(dy))>=8) contact.drag=true;
      if (contact.drag && opts.rotate!==false) {
        canvas.style.cursor='grabbing';
        contact.target={x:dx,y:dy,time:performance.now()};
        if(e.type==='pointerup')follow(contact.target.time,true);
        request();
      }
      if (e.type==='pointerup' && contact) {
        const spot=!contact.drag && contact.spot;
        reset();
        if (spot && spot===hit(p.x,p.y)) opts.onTap?.(model.devices[spot.device].id,spot.id);
      }
    }
    function cancel(e) {
      if (e.pointerId===contact?.id) reset();
    }
    function click(e) {
      if (opts.interactive) e.stopPropagation();
    }
    function visibility() {
      if (document.hidden) {reset(); pause();}
      else request();
    }

    function update(next={}) {
      if (!live) return;
      const before=opts;
      opts={...opts,...next};
      const changedView=!camera || before.view!==opts.view;
      const changedInput=before.interactive!==opts.interactive || before.hotspots!==opts.hotspots ||
                         before.rotate!==opts.rotate;
      const override=next.camera;
      const custom=Number.isFinite(override?.yaw) && Number.isFinite(override?.pitch);
      const changedCamera=changedView || custom;
      if (changedCamera || changedInput) reset();
      if (changedCamera) {
        stopMotion();
        home=pose(custom?override:opts.view)||pose();
        setCamera(home);
      }
      canvas.style.pointerEvents=opts.interactive?'auto':'none';
      if (opts.interactive && touch && !cancelTouch) {
        cancelTouch=touch.bind(canvas,{
          active:()=>live && visible && opts.interactive && (opts.active?.() ?? true),
          preventDefault:true,
          axis:()=> 'xy',
          begin:(_,e)=>start(e),
          drag:(_,e)=>{
            if (contact) contact.drag=true;
            move(e);
          },
          tap:(_,e)=>move(e),
          finish:reset
        });
      }
      const oldKey=key;
      states=model.devices.map(d=>{
        const v=opts.states?.[d.id];
        if (d.flow) return Math.max(0,modes.findIndex(mode=>mode.name===v));
        return Number(v===true || v===1 || v==='on' || v==='1' || v==='true');
      });
      wind=states.some((state,j)=>state && model.devices[j].flow);
      level=ambientLevel(opts.ambient_level,level);
      day=level ? (level-1)/100 : opts.night ? 0 : 1;
      key=day+":"+states.join('');
      if (opts.hotspots!==false && !!before.night!==!!opts.night) request();
      if (oldKey!==key || changedCamera || changedInput) request();
    }

    // A model can already be outside the viewport before its parent hides.
    // Intersection alone would miss display:none in that case.
    const size=new ResizeObserver(()=>{
      if(opts.reset_on_hide && !canvas.getClientRects().length){
        reset();
        stopMotion();
        setCamera(home);
      }
      request();
    });
    const viewport=new IntersectionObserver(entries=>{
      visible=entries[entries.length-1].isIntersecting;
      if (visible) request();
      else {
        reset();
        pause();
      }
    });
    const events=new AbortController(), signal=events.signal;
    function destroy() {
      if (!live) return;
      live=false;
      stopMotion(); pause(); reset(); events.abort();
      size.disconnect(); viewport.disconnect();
      instances.delete(view);
      canvas.remove();
      gpu.release(model,view);
      // Editor rebuilds often remove and reinsert the same widget in one task.
      if (!instances.size) releaseTask=setTimeout(()=>{
        if (!instances.size && gpu) {
          const prev=gpu;
          gpu=null;
          prev.dispose();
        }
      },250);
    }
    instances.add(view);
    host.appendChild(canvas);
    size.observe(canvas); viewport.observe(canvas);
    if (touch) {
      canvas.addEventListener('pointermove',e=>{ if (!contact) move(e); },{signal});
    } else {
      canvas.addEventListener('pointerdown',start,{signal});
      canvas.addEventListener('pointermove',move,{signal});
      canvas.addEventListener('pointerup',move,{signal});
      canvas.addEventListener('pointercancel',cancel,{signal});
      canvas.addEventListener('lostpointercapture',cancel,{signal});
      window.addEventListener('blur',reset,{signal});
    }
    canvas.addEventListener('click',click,{signal});
    window.addEventListener('resize',request,{signal});
    document.addEventListener('visibilitychange',visibility,{signal});
    update(options);
    return {update,destroy,command,camera:()=>({...camera})};
  }

  window.HMIModel3D=Object.freeze({mount,inspect});
})();
