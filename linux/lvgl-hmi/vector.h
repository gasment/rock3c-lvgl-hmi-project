#pragma once
#include <math.h>
#include <stdint.h>
#include <stddef.h>

// SVG1: logical viewport, timing, matrices, optional padded alpha bytes (word 6), then XML.
#define VECTOR_MAGIC 0x31475653u
#define MOVIE_ALPHA_MAGIC 0x32544f4du /* MOT2 */
static inline unsigned movie_alpha_bytes(unsigned n, unsigned layers) {
    return (n*layers+3u)&~3u;
}
typedef struct {
    double sx, sy, x, y;
    unsigned tw, th;
    size_t bytes;
} vector_plan_t;

static inline vector_plan_t vector_plan(unsigned w,unsigned h,unsigned n,unsigned layers,unsigned alpha_bytes,
                                        unsigned dw,unsigned dh,unsigned fit,unsigned pos) {
    vector_plan_t p={0};
    if(!w||!h||!dw||!dh||w>8192||h>8192||dw>8192||dh>8192||fit>4||pos>10200||
       n>3600||layers>32||(!n!=!layers)||
       (alpha_bytes&&alpha_bytes!=movie_alpha_bytes(n,layers)))return p;
    double sx=(double)dw/w,sy=(double)dh/h;
    if(fit!=2){
        double s=fit==1?fmax(sx,sy):fmin(sx,sy);
        sx=sy=fit==3?1:fit==4?fmin(1,s):s;
    }
    if(layers){
        // Keep the whole layer so a rotation can bring cropped geometry into view.
        p.tw=(unsigned)ceil(w*sx-1e-9);
        p.th=(unsigned)ceil(h*sy-1e-9);
        if(p.tw>8192||p.th>8192)return (vector_plan_t){0};
        p.sx=(double)p.tw/w;p.sy=(double)p.th/h;
        p.bytes=32+4*n+24*n*layers+alpha_bytes+(size_t)p.tw*p.th*4*layers;
    }else{
        p.tw=dw;p.th=dh;p.sx=sx;p.sy=sy;
        p.x=(dw-w*sx)*(pos/101)/100.0;p.y=(dh-h*sy)*(pos%101)/100.0;
        p.bytes=(size_t)dw*dh*4;
    }
    return p;
}
