#pragma once
#include "lvgl.h"
#include <string.h>
enum { SM_BG=1,SM_TEXT,SM_BORDER,SM_OUTLINE,SM_OPACITY,SM_IMAGE,SM_TINT,SM_STROKE,SM_LEFT,SM_TOP,SM_TRANSFORM,SM_WIDTH,SM_HEIGHT,SM_COUNT };
enum { SM_LOOP=SM_COUNT, SM_IMAGE_LOOP, SM_ARC, SM_ARC_LOOP };
static inline unsigned sm_group(const char *key){
    if(!strcmp(key,"anim_bg"))return SM_LOOP;
    if(!strcmp(key,"anim_image"))return SM_IMAGE_LOOP;
    if(strncmp(key,"tr_",3))return 0;
    static const char *const names[]={"","bg","text","border","outline","opacity","image","tint","stroke","left","top","transform","width","height"};
    for(unsigned i=1;i<SM_COUNT;i++)if(!strcmp(key+3,names[i]))return i;
    return 0;
}
typedef struct sm_job {
    struct sm_job *next, **prev;
    bool (*step)(struct sm_job *,uint32_t);
    lv_obj_t *obj;
    bool repeating;
} sm_job_t;
void sm_start(sm_job_t *job);
void sm_stop(sm_job_t *job);
void sm_seed_transparent(void);
void sm_tick(uint32_t now);
unsigned sm_active(void);
unsigned sm_repeating(void);
bool sm_loop_valid(unsigned code);
unsigned sm_background_alpha(unsigned code,uint32_t elapsed);
unsigned sm_loop_alpha(unsigned code,uint32_t *origin,uint32_t now);
bool sm_loop_watch(lv_obj_t *o,lv_style_selector_t selector,unsigned code);
bool sm_arc_loop_watch(lv_obj_t *o,lv_style_selector_t selector,unsigned code);
bool sm_image_loop_watch(lv_obj_t *o,lv_style_selector_t selector,unsigned code);
void sm_image_available(lv_obj_t *o,bool available);
bool sm_visible(lv_obj_t *obj);
void sm_blend_gradient(lv_obj_t *o,const int *from,const int *to,int *v,unsigned t);
unsigned sm_progress(unsigned code,uint32_t elapsed);
bool sm_watch(lv_obj_t *obj,lv_part_t part,unsigned group,unsigned code);
void sm_cancel(lv_obj_t *o,bool alpha_only);
void sm_size_cancel(lv_obj_t *o);
void sm_visibility(lv_obj_t *o,bool active);
static inline int32_t sm_pixels(int32_t value,int32_t size){
    return LV_COORD_IS_PCT(value)?(int32_t)((int64_t)LV_COORD_GET_PCT(value)*size/100):value;
}
void sm_dirty(lv_obj_t *obj,lv_style_prop_t prop);
static inline int sm_lerp(int a,int b,int t){return (a*(256-t)+b*t+128)>>8;}
static inline int sm_rgb(int a,int b,int t){
    unsigned result=0;
    for(int shift=0;shift<24;shift+=8)result|=sm_lerp((a>>shift)&255,(b>>shift)&255,t)<<shift;
    return result;
}
static inline int sm_mix_color(int a,int aa,int b,int ab,int t){
    int w=aa*(256-t)+ab*t;
    return sm_rgb(a,b,w?(ab*t*256+w/2)/w:t);
}
// The caller keeps the original image available when fading to/from none.
static inline int sm_tint(int a,int b,int t){
    if(!t)return a;
    if(t==256)return b;
    int aa=a?(unsigned)a>>24:255, ab=b?(unsigned)b>>24:255;
    unsigned alpha=sm_lerp(aa,ab,t);
    return alpha?(alpha<<24)|sm_mix_color(a?a:b,aa,b?b:a,ab,t):1;
}
