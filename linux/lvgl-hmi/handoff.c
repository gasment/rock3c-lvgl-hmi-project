// Cross-fade the last independent KMS frame over the first live scene.
#include "handoff.h"
#include "glad/gles2.h"
#include <stdio.h>
#include <stdlib.h>
static GLuint program, texture;
static uint64_t begin;
static GLuint compile(GLenum type,const char *source){
    GLuint shader=glCreateShader(type);
    glShaderSource(shader,1,&source,NULL);
    glCompileShader(shader);
    GLint ok=0;glGetShaderiv(shader,GL_COMPILE_STATUS,&ok);
    return ok?shader:0;
}
bool handoff_begin(void){
    FILE *f=fopen("handoff.rgb","rb");
    if(!f)return false;
    size_t bytes=800*1280*4;
    unsigned char *p=malloc(bytes);
    bool ok=p && fread(p,1,bytes,f)==bytes;
    fclose(f);
    if(!ok){free(p);return false;}
    GLuint vs=compile(GL_VERTEX_SHADER,"#version 300 es\nout vec2 uv;void main(){vec2 p=vec2((gl_VertexID<<1)&2,gl_VertexID&2);uv=vec2(p.x,1.-p.y);gl_Position=vec4(p*2.-1.,0.,1.);}");
    GLuint fs=compile(GL_FRAGMENT_SHADER,"#version 300 es\nprecision highp float;uniform sampler2D frame;uniform float opacity;in vec2 uv;out vec4 frag;void main(){frag=vec4(texture(frame,uv).bgr,opacity);}");
    if(!vs||!fs){free(p);return false;}
    program=glCreateProgram();glAttachShader(program,vs);glAttachShader(program,fs);
    glLinkProgram(program);glDeleteShader(vs);glDeleteShader(fs);
    GLint linked=0;glGetProgramiv(program,GL_LINK_STATUS,&linked);
    if(!linked){free(p);return false;}
    GLint old;glGetIntegerv(GL_TEXTURE_BINDING_2D,&old);
    glGenTextures(1,&texture);glBindTexture(GL_TEXTURE_2D,texture);
    glTexParameteri(GL_TEXTURE_2D,GL_TEXTURE_MIN_FILTER,GL_LINEAR);
    glTexParameteri(GL_TEXTURE_2D,GL_TEXTURE_MAG_FILTER,GL_LINEAR);
    glTexImage2D(GL_TEXTURE_2D,0,GL_RGBA,800,1280,0,GL_RGBA,GL_UNSIGNED_BYTE,p);
    free(p);glBindTexture(GL_TEXTURE_2D,old);
    return true;
}
bool handoff_draw(uint64_t now){
    if(!begin)begin=now;
    if(now-begin>=360){
        glDeleteTextures(1,&texture);glDeleteProgram(program);
        return false;
    }
    float t=1.f-(now-begin)/360.f;
    GLint prog,unit,tex,src,dst,sa,da,eq,ea;
    glGetIntegerv(GL_CURRENT_PROGRAM,&prog);glGetIntegerv(GL_ACTIVE_TEXTURE,&unit);
    glActiveTexture(GL_TEXTURE0);glGetIntegerv(GL_TEXTURE_BINDING_2D,&tex);
    glGetIntegerv(GL_BLEND_SRC_RGB,&src);glGetIntegerv(GL_BLEND_DST_RGB,&dst);
    glGetIntegerv(GL_BLEND_SRC_ALPHA,&sa);glGetIntegerv(GL_BLEND_DST_ALPHA,&da);
    glGetIntegerv(GL_BLEND_EQUATION_RGB,&eq);glGetIntegerv(GL_BLEND_EQUATION_ALPHA,&ea);
    GLenum caps[]={GL_STENCIL_TEST,GL_SCISSOR_TEST,GL_DEPTH_TEST,GL_CULL_FACE,GL_BLEND};
    GLboolean enabled[5];
    for(int i=0;i<5;i++){enabled[i]=glIsEnabled(caps[i]);glDisable(caps[i]);}
    glEnable(GL_BLEND);glBlendEquation(GL_FUNC_ADD);glBlendFunc(GL_SRC_ALPHA,GL_ONE_MINUS_SRC_ALPHA);
    glUseProgram(program);glBindTexture(GL_TEXTURE_2D,texture);
    glUniform1f(glGetUniformLocation(program,"opacity"),t*t*t);
    glDrawArrays(GL_TRIANGLES,0,3);
    glBindTexture(GL_TEXTURE_2D,tex);glActiveTexture(unit);glUseProgram(prog);
    glBlendEquationSeparate(eq,ea);glBlendFuncSeparate(src,dst,sa,da);
    for(int i=0;i<5;i++){if(enabled[i])glEnable(caps[i]);else glDisable(caps[i]);}
    return true;
}
