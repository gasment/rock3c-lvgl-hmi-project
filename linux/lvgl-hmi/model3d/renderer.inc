static void room_tick(void);
#include "lighting.h"

static void m3_load(FILE *f)
{
    require3(f!=NULL,"HMI_3D_MODEL must name a readable file");
    m3_header *h=&model.h;
    read3(f,h,sizeof *h);
    require3((!memcmp(h->magic,"HMI3D001",8) || !memcmp(h->magic,"HMI3D002",8)) && h->vertices && h->vertices<=1000000 &&
        h->indices && h->indices<=6000000 && h->groups && h->groups<=256 &&
        h->views<=64 && h->initial<h->views && h->radius>0 && isfinite(h->radius),"invalid header");
    struct stat info;
    size_t bytes=sizeof *h+h->groups*sizeof(m3_group)+h->views*sizeof(m3_preset)+
        h->vertices*sizeof(m3_vertex)+h->indices*sizeof(uint32_t);
    require3(fstat(fileno(f),&info)==0 && (size_t)info.st_size>=bytes,"length mismatch");
    if(h->magic[7]=='2')device_table(f,bytes,info.st_size);
    else require3((size_t)info.st_size==bytes,"trailing bytes");
    read3(f,model.groups,h->groups*sizeof(m3_group));
    read3(f,model.views,h->views*sizeof(m3_preset));
    uint32_t end=0;
    for(unsigned i=0;i<h->groups;i++){
        m3_group g=model.groups[i];
        require3(g.offset==end && g.count && g.count%3==0 && g.count<=h->indices-end,"index range");
        for(int j=0;j<3;j++)require3(fabsf(g.outward[j])<=1.001f,"bad wall vector");
        end+=g.count;
    }
    require3(end==h->indices,"index coverage");
    for(unsigned i=0;i<h->views;i++){
        m3_preset p=model.views[i];
        require3(memchr(p.name,0,32)!=NULL && isfinite(p.angle.yaw) &&
                 p.angle.pitch>=0 && p.angle.pitch<=90,"bad view");
    }
    model.orbit=model.views[h->initial].angle;
    m3_gpu *data=room.vertices=malloc(h->vertices*sizeof *data);
    uint32_t *indices=model.staging=malloc(h->indices*sizeof *indices);
    require3(data && indices,"mesh memory");
    for(unsigned i=0;i<h->vertices;i++){
        m3_vertex v;
        read3(f,&v,sizeof v);
        /* Bake a fixed diffuse probe into the upload. No room-specific geometry. */
        float sun=(-.38f*v.normal[0]+.84f*v.normal[1]+.38f*v.normal[2])/127.f;
        float light=.68f+.11f*v.normal[1]/127.f+.29f*fmaxf(0,sun);
        for(int j=0;j<3;j++){
            float p=(v.pos[j]-h->pivot[j])/h->radius;
            require3(fabsf(p)<=1.001f,"invalid normalized position");
            data[i].pos[j]=p;
            data[i].color[j]=(uint8_t)fminf(255,light*v.color[j]+.5f);
        }
        require3((v.color[3]>>1)<=room.count,"unsupported flags");
        if(room.terms)lighting_basis(i,&v);
        data[i].color[3]=v.color[3];
    }
    read3(f,indices,h->indices*sizeof *indices);

    for(unsigned i=0;i<h->indices;i++)require3(indices[i]<h->vertices,"index out of bounds");
    for(unsigned i=0;i<h->groups;i++){
        m3_group g=model.groups[i];
        for(uint32_t j=0;j<g.count;j++){
            unsigned flag=data[indices[g.offset+j]].color[3]&1;
            if(flag){
                require3(model.solid[i]==j,"non-contiguous solid batch");
                model.solid[i]++;
            }
        }
        require3(model.solid[i]%3==0,"split triangle");
    }
    model.index_width=h->vertices<=65536?2:4;
    if(model.index_width==2){
        for(uint32_t j=0;j<h->indices;j++){
            uint16_t small=(uint16_t)indices[j];
            memcpy((uint8_t*)indices+j*2,&small,sizeof small);
        }
    }
    free(room.vis);room.vis=NULL;
    if(room.terms){room.vertices=data;illuminate(data);}
    glGenBuffers(1,&model.vbo);
    glBindBuffer(GL_ARRAY_BUFFER,model.vbo);
    glBufferData(GL_ARRAY_BUFFER,h->vertices*sizeof *data,data,GL_STATIC_DRAW);
    glBindBuffer(GL_ARRAY_BUFFER,0);
    glGenBuffers(1,&model.ibo);
    glBindBuffer(GL_ELEMENT_ARRAY_BUFFER,model.ibo);
    glBufferData(GL_ELEMENT_ARRAY_BUFFER,h->indices*model.index_width,indices,GL_STATIC_DRAW);
    glBindBuffer(GL_ELEMENT_ARRAY_BUFFER,0);
    if(!room.terms){free(data);room.vertices=NULL;}
    free(indices);model.staging=NULL;
    printf("M3_ASSET vertices=%u triangles=%u groups=%u presets=%u size=%zu geometry=%zu\n",
        h->vertices,h->indices/3,h->groups,h->views,(size_t)info.st_size,h->vertices*sizeof *data+h->indices*model.index_width);
}

static GLuint compile3(GLenum type,const char *source)
{
    GLuint sh=glCreateShader(type);
    glShaderSource(sh,1,&source,NULL);
    glCompileShader(sh);
    GLint ok=0;
    glGetShaderiv(sh,GL_COMPILE_STATUS,&ok);
    if(!ok){char log[512]={0};glGetShaderInfoLog(sh,sizeof log,NULL,log);require3(0,log);}
    return sh;
}

#include "air.h"
static void mesh_bind(const float mat[9])
{
    glUseProgram(model.shader);
    glUniformMatrix3fv(model.mat,1,GL_FALSE,mat);
    glBindBuffer(GL_ARRAY_BUFFER,model.vbo);
    glBindBuffer(GL_ELEMENT_ARRAY_BUFFER,model.ibo);
    glEnableVertexAttribArray(0);glEnableVertexAttribArray(1);
    glVertexAttribPointer(0,3,GL_FLOAT,GL_FALSE,16,NULL);
    glVertexAttribPointer(1,3,GL_UNSIGNED_BYTE,GL_TRUE,16,(void*)12);
}


static void m3_init(int size)
{
    model.size=size;
    if(room.count && !m3_air.program)air_init();
    model.discard=(void (GLAD_API_PTR *)(GLenum,GLsizei,const GLenum *))eglGetProcAddress("glInvalidateFramebuffer");
    GLuint vs=compile3(GL_VERTEX_SHADER,
        "attribute highp vec3 xyz; attribute lowp vec3 rgb; uniform highp mat3 camera;"
        "varying lowp vec3 color; void main(){color=rgb;gl_Position=vec4(camera*xyz,1.);}");
    GLuint fs=compile3(GL_FRAGMENT_SHADER,
        "precision mediump float; varying lowp vec3 color; uniform float alpha;"
        "void main(){gl_FragColor=vec4(color*alpha,alpha);}");
    GLuint p=model.shader=glCreateProgram();
    glAttachShader(p,vs);glAttachShader(p,fs);
    glBindAttribLocation(p,0,"xyz");glBindAttribLocation(p,1,"rgb");
    glLinkProgram(p);
    GLint ok,prev;
    glGetProgramiv(p,GL_LINK_STATUS,&ok);
    require3(ok,"program link");
    glDeleteShader(vs);glDeleteShader(fs);
    model.mat=glGetUniformLocation(p,"camera"); model.alpha=glGetUniformLocation(p,"alpha");
    glGetIntegerv(GL_FRAMEBUFFER_BINDING,&prev);
    glGenFramebuffers(1,&model.fbo);
    glBindFramebuffer(GL_FRAMEBUFFER,model.fbo);
    glGenTextures(1,&model.color);
    glBindTexture(GL_TEXTURE_2D,model.color);
    glTexParameteri(GL_TEXTURE_2D,GL_TEXTURE_MIN_FILTER,GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D,GL_TEXTURE_MAG_FILTER,GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D,GL_TEXTURE_WRAP_S,GL_CLAMP_TO_EDGE);
    glTexParameteri(GL_TEXTURE_2D,GL_TEXTURE_WRAP_T,GL_CLAMP_TO_EDGE);
    glTexImage2D(GL_TEXTURE_2D,0,GL_RGBA,size,size,0,GL_RGBA,GL_UNSIGNED_BYTE,NULL);
    glFramebufferTexture2D(GL_FRAMEBUFFER,GL_COLOR_ATTACHMENT0,GL_TEXTURE_2D,model.color,0);
    glGenRenderbuffers(1,&model.depth);
    glBindRenderbuffer(GL_RENDERBUFFER,model.depth);
    glRenderbufferStorage(GL_RENDERBUFFER,GL_DEPTH_COMPONENT16,size,size);
    glFramebufferRenderbuffer(GL_FRAMEBUFFER,GL_DEPTH_ATTACHMENT,GL_RENDERBUFFER,model.depth);
    require3(glCheckFramebufferStatus(GL_FRAMEBUFFER)==GL_FRAMEBUFFER_COMPLETE,"FBO incomplete");
    glBindFramebuffer(GL_FRAMEBUFFER,prev);
    glBindRenderbuffer(GL_RENDERBUFFER,0);
    glBindTexture(GL_TEXTURE_2D,0);
    require3(glGetError()==GL_NO_ERROR,"GPU setup");
}

static void m3_frame(void)
{
    if(m3_auto){
        float phase=(model.draws%600)*.6f;
        model.orbit=(m3_orbit_t){model.views[model.h.initial].angle.yaw+phase,
                                 52.f+34.f*sinf(phase*M3_RAD_PER_DEG)};
    }
    if(room.count)room_tick();
    if(!m3_wind && !room.dirty && model.draws && model.last.yaw==model.orbit.yaw && model.last.pitch==model.orbit.pitch){
        model.hits++;return;
    }
    m3_camera_t c=m3_camera(model.orbit,1,model.size,model.size);
    float mat[9];
    for(int j=0;j<3;j++){
        mat[3*j]=c.right[j]*c.zoom_x;
        mat[3*j+1]=c.up[j]*c.zoom_y;
        mat[3*j+2]=-c.eye[j]*.96f;
    }
    GLint fbo,vp[4];
    glGetIntegerv(GL_FRAMEBUFFER_BINDING,&fbo);
    glGetIntegerv(GL_VIEWPORT,vp);
    glBindFramebuffer(GL_FRAMEBUFFER,model.fbo);
    glViewport(0,0,model.size,model.size);
    glDisable(GL_SCISSOR_TEST);glDisable(GL_STENCIL_TEST);glDisable(GL_CULL_FACE);
    glEnable(GL_DEPTH_TEST);glDepthFunc(GL_LESS);glDepthMask(GL_TRUE);
    glColorMask(GL_TRUE,GL_TRUE,GL_TRUE,GL_TRUE);
    glClearColor(0,0,0,0);glClearDepthf(1);
    glClear(GL_COLOR_BUFFER_BIT|GL_DEPTH_BUFFER_BIT);
    if(room.dirty){
        illuminate(room.vertices);
        glBindBuffer(GL_ARRAY_BUFFER,model.vbo);
        glBufferData(GL_ARRAY_BUFFER,model.h.vertices*sizeof(m3_gpu),room.vertices,GL_DYNAMIC_DRAW);
    }
    mesh_bind(mat);
    room.air_frames+=m3_wind;
    room.day_frames+=!room.night;
    GLenum kind=model.index_width==2?GL_UNSIGNED_SHORT:GL_UNSIGNED_INT;
    glFrontFace(GL_CCW);glCullFace(GL_BACK);
    glDisable(GL_BLEND);
    /* Draw solid batches first. Keep depth testing for the fading shell. */
    for(int fade=0;fade<=1;fade++){
        if(fade && m3_wind){
            for(unsigned i=0;i<room.count;i++){
                m3_device *d=room.devices+i;
                if(!d->state || !d->info.flows)continue;
                air_draw(&d->flow,mat,d->phase,climates[d->state].rgb);
                model.passes++;
            }
            mesh_bind(mat);
        }
        if(fade){glEnable(GL_BLEND);glBlendFunc(GL_ONE,GL_ONE_MINUS_SRC_ALPHA);}
        for(unsigned i=0;i<model.h.groups;i++){
            const m3_group *g=model.groups+i;
            float alpha=m3_opacity(&c,g->outward);
            if(alpha==0 || (alpha<1)!=fade)continue;
            glUniform1f(model.alpha,alpha);
            unsigned solid=model.solid[i];
            if(solid){
                glEnable(GL_CULL_FACE);
                glDrawElements(GL_TRIANGLES,solid,kind,(void*)(uintptr_t)(model.index_width*g->offset));
                glDisable(GL_CULL_FACE);
                model.passes++;
            }
            if(g->count>solid){
                glDrawElements(GL_TRIANGLES,g->count-solid,kind,(void*)(uintptr_t)(model.index_width*(g->offset+solid)));
                model.passes++;
            }
        }
    }
    if(model.discard){
        const GLenum attachment=GL_DEPTH_ATTACHMENT;
        model.discard(GL_FRAMEBUFFER,1,&attachment);
    }
    glDisableVertexAttribArray(0);glDisableVertexAttribArray(1);
    glBindBuffer(GL_ARRAY_BUFFER,0);glBindBuffer(GL_ELEMENT_ARRAY_BUFFER,0);
    glDisable(GL_DEPTH_TEST);glUseProgram(0);
    glBindFramebuffer(GL_FRAMEBUFFER,fbo);glViewport(vp[0],vp[1],vp[2],vp[3]);
    require3(glGetError()==GL_NO_ERROR,"mesh draw");
    model.last=model.orbit;model.draws++;
}

