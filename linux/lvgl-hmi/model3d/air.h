#pragma once

/* One immutable parameter strip for all outlets.  The quadratic is evaluated
 * in model space, including the world-space width basis from the manifest.
 * The camera and opaque depth attachment are shared with the room pass. */
enum { M3_AIR_STEPS = 48, M3_AIR_VERTICES = (M3_AIR_STEPS + 1) * 2 };
static struct {
    GLuint program, strip;
    GLint camera, origin, bend, tip, across, widths, lanes, phase, color;
} m3_air;

static void air_init(void)
{
    GLuint vs=compile3(GL_VERTEX_SHADER,
        "precision highp float;"
        "attribute vec2 uv;"
        "uniform mat3 camera;"
        "uniform vec3 origin,bend,tip,across;"
        "uniform vec2 widths;"
        "varying mediump vec2 flowUV;"
        "void main(){"
        "  float v=uv.y;"
        "  vec3 center=mix(mix(origin,bend,v),mix(bend,tip,v),v);"
        "  vec3 point=center+across*(uv.x*mix(widths.x,widths.y,v));"
        "  gl_Position=vec4(camera*point,1.);"
        "  flowUV=uv;"
        "}");
    GLuint fs=compile3(GL_FRAGMENT_SHADER,
        "#ifdef GL_OES_standard_derivatives\n"
        "#extension GL_OES_standard_derivatives : enable\n"
        "#endif\n"
        "precision mediump float;\n"
        "varying mediump vec2 flowUV;"
        "uniform float lanes,phase;"
        "uniform vec3 color;"
        "void main(){"
        "  float v=flowUV.y;"
        /* Full width reaches the two outside lanes, as in the reference.
         * The single-lane case always runs along the centerline. */
        "  float k=flowUV.x*max(1.,lanes-1.);"
        "  float dist=lanes<1.5?abs(k):abs(fract(k+.5*(lanes-1.)+.5)-.5);"
        "  float feather=.04;\n"
        "#ifdef GL_OES_standard_derivatives\n"
        "  feather=max(feather,min(.36,1.4*fwidth(k)));\n"
        "#endif\n"
        "  float edge=1.-smoothstep(0.,feather,dist);"
        "  float wave=sin(6.2831853*(2.13*v-phase+.1*abs(k)));"
        "  float pulse=smoothstep(.07,.89,wave);"
        "  float veil=.32*(1.-smoothstep(.35,.5,abs(flowUV.x)));"
        "  float alpha=(veil+edge*(.29+.48*pulse))*(1.-smoothstep(.04,.99,v));"
        "  vec3 tint=mix(color,vec3(.97,1.,1.),edge*pulse*.8);"
        "  gl_FragColor=vec4(tint*alpha,alpha);"
        "}");
    GLuint p=m3_air.program=glCreateProgram();
    glAttachShader(p,vs);
    glAttachShader(p,fs);
    glBindAttribLocation(p,0,"uv");
    glLinkProgram(p);
    glDeleteShader(vs);
    glDeleteShader(fs);
    GLint ok=0;
    glGetProgramiv(p,GL_LINK_STATUS,&ok);
    if(!ok){
        char log[512]={0};
        glGetProgramInfoLog(p,sizeof log,NULL,log);
        require3(0,log);
    }
    m3_air.camera=glGetUniformLocation(p,"camera");
    m3_air.origin=glGetUniformLocation(p,"origin");
    m3_air.bend=glGetUniformLocation(p,"bend");
    m3_air.tip=glGetUniformLocation(p,"tip");
    m3_air.across=glGetUniformLocation(p,"across");
    m3_air.widths=glGetUniformLocation(p,"widths");
    m3_air.lanes=glGetUniformLocation(p,"lanes");
    m3_air.phase=glGetUniformLocation(p,"phase");
    m3_air.color=glGetUniformLocation(p,"color");

    GLfloat strip[M3_AIR_VERTICES][2];
    for(unsigned i=0;i<M3_AIR_VERTICES;i++){
        strip[i][0]=(i&1)?.5f:-.5f;
        strip[i][1]=(float)(i/2)/M3_AIR_STEPS;
    }
    glGenBuffers(1,&m3_air.strip);
    glBindBuffer(GL_ARRAY_BUFFER,m3_air.strip);
    glBufferData(GL_ARRAY_BUFFER,sizeof strip,strip,GL_STATIC_DRAW);
    glBindBuffer(GL_ARRAY_BUFFER,0);
    require3(glGetError()==GL_NO_ERROR,"airflow setup");
}

/* sec is accumulated time scaled by mode speed, in wave cycles.  Off devices
 * have no updates or draw calls.  No framebuffer switch or CPU readback. */
static void air_draw(const m3_flow *flow,const float mat[9],float sec,const float rgb[3])
{
    const float inv=1.f/model.h.radius;
    float a[3],b[3],c[3];
    for(int i=0;i<3;i++){
        a[i]=(flow->start[i]-model.h.pivot[i])*inv;
        b[i]=(flow->control[i]-model.h.pivot[i])*inv;
        c[i]=(flow->end[i]-model.h.pivot[i])*inv;
    }
    glUseProgram(m3_air.program);
    glUniformMatrix3fv(m3_air.camera,1,GL_FALSE,mat);
    glUniform3fv(m3_air.origin,1,a);
    glUniform3fv(m3_air.bend,1,b);
    glUniform3fv(m3_air.tip,1,c);
    glUniform3fv(m3_air.across,1,flow->across);
    glUniform2f(m3_air.widths,flow->width[0]*inv,flow->width[1]*inv);
    glUniform1f(m3_air.lanes,(float)flow->lanes);
    glUniform1f(m3_air.phase,sec-floorf(sec));
    glUniform3fv(m3_air.color,1,rgb);

    glDisable(GL_CULL_FACE);
    glEnable(GL_DEPTH_TEST);
    glDepthMask(GL_FALSE);
    glEnable(GL_BLEND);
    glBlendFunc(GL_ONE,GL_ONE_MINUS_SRC_ALPHA);
    glBindBuffer(GL_ELEMENT_ARRAY_BUFFER,0);
    glBindBuffer(GL_ARRAY_BUFFER,m3_air.strip);
    glEnableVertexAttribArray(0);
    glDisableVertexAttribArray(1);
    glVertexAttribPointer(0,2,GL_FLOAT,GL_FALSE,0,NULL);
    glDrawArrays(GL_TRIANGLE_STRIP,0,M3_AIR_VERTICES);
    glDisableVertexAttribArray(0);
    glBindBuffer(GL_ARRAY_BUFFER,0);
    glUseProgram(0);
    glDepthMask(GL_TRUE);
}

static void air_close(void)
{
    glDeleteBuffers(1,&m3_air.strip);
    glDeleteProgram(m3_air.program);
    m3_air.strip=m3_air.program=0;
}
