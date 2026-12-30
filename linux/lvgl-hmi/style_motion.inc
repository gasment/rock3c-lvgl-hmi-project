/* All coordinates on this timeline use the same clock as scene_tick_motions. */
#include "src/core/lv_obj_private.h"
#include "src/core/lv_obj_style_private.h"
static sm_job_t *sm_jobs;
static unsigned sm_count,sm_loops;
static lv_style_prop_t loop_prop,image_loop_prop;
unsigned sm_repeating(void){return sm_loops;}
unsigned sm_active(void){return sm_count;}
void sm_start(sm_job_t *j){
    if(j->prev)return;
    j->next=sm_jobs;
    if(sm_jobs)sm_jobs->prev=&j->next;
    j->prev=&sm_jobs;
    sm_jobs=j;
    sm_count++;
    if(j->repeating)sm_loops++;
}
void sm_stop(sm_job_t *j){
    if(!j->prev)return;
    *j->prev=j->next;
    if(j->next)j->next->prev=j->prev;
    j->prev=NULL;
    sm_count--;
    if(j->repeating)sm_loops--;
}
static void sm_set_repeating(sm_job_t *j,bool value){
    if(j->repeating==value)return;
    if(j->prev){
        if(value)sm_loops++;else sm_loops--;
    }
    j->repeating=value;
}
void sm_tick(uint32_t now){
    for(sm_job_t *j=sm_jobs,*next;j;j=next){
        next=j->next;
        if(!j->step(j,now))sm_stop(j);
    }
}
bool sm_visible(lv_obj_t *o){
    for(;o;o=lv_obj_get_parent(o))if(lv_obj_is_hidden(o))return false;
    return true;
}
static float sm_bezier(float a,float b,float t){
    return t*(3*(1-t)*((1-t)*a+t*b)+t*t);
}
unsigned sm_progress(unsigned code,uint32_t elapsed){
    if((int32_t)elapsed<0)elapsed=0; // A resource may attach after main sampled the clock.
    unsigned ms=code&65535,curve=(code>>16)&7,delay=code>>19;
    if(!ms||elapsed>=ms+delay)return 256;
    if(elapsed<=delay)return 0;
    unsigned x=((elapsed-delay)*256+ms/2)/ms;
    if(!curve||curve>4)return x;
    // CSS timing curves, tabulated once instead of solving per pixel or widget.
    static uint16_t lut[5][257];
    if(!lut[curve][256]){
        static const float coeff[][4]={{0},{.42f,0,1,1},{0,0,.58f,1},{.42f,0,.58f,1},{.25f,.1f,.25f,1}};
        const float *c=coeff[curve];
        for(unsigned i=1;i<256;i++){
            float l=0,r=1;
            for(int k=0;k<13;k++){
                float m=(l+r)/2;
                if(sm_bezier(c[0],c[2],m)*256<i)l=m;else r=m;
            }
            lut[curve][i]=lroundf(256*sm_bezier(c[1],c[3],(l+r)/2));
        }
        lut[curve][256]=256;
    }
    return lut[curve][x];
}

bool sm_loop_valid(unsigned code){
    unsigned ms=code&65535,kind=code>>19;
    return !code || (ms>=100 && ms<=60000 && ((code>>16)&7)<=4 && kind>=1 && kind<=3);
}
// An envelope multiplies the current background or image alpha. It never feeds its
// own result into a transition, so a palette change keeps the same phase.
unsigned sm_background_alpha(unsigned code,uint32_t elapsed){
    if(!code)return 255;
    unsigned ms=code&65535,kind=code>>19;
    unsigned phase=elapsed%ms;
    if(kind==3)return phase*2<ms?255:0;
    unsigned t=sm_progress(code&0x7ffff,(phase*2)%ms);
    int low=kind==1?128:0;
    return phase*2<ms?sm_lerp(255,low,t):sm_lerp(low,255,t);
}
// Keep the origin within one cycle even across a wrap of the LVGL clock.
unsigned sm_loop_alpha(unsigned code,uint32_t *origin,uint32_t now){
    if(!code)return 255;
    uint32_t elapsed=now-*origin,period=code&65535u;
    if((int32_t)elapsed<0)elapsed=0; // This frame may predate attachment.
    if(elapsed>=period){
        elapsed%=period;
        *origin=now-elapsed;
    }
    return sm_background_alpha(code,elapsed);
}
typedef struct {int v[9];unsigned strength;} sm_value_t;
typedef struct {
    sm_job_t job;
    lv_part_t part;
    lv_style_t *overlay;
    lv_style_prop_t props[9];
    unsigned group,code,n,start;
    unsigned loop,origin,last_alpha;
    bool has_loop,alpha_set;
    bool drawn,dirty,running,blocked;
    sm_value_t from,to,current;
} sm_style_t;
typedef struct sm_link {sm_style_t track;struct sm_link *next;} sm_link_t;
// Bucket by object so an entity update never scans the rest of the page.
static sm_link_t *sm_buckets[128];
#define SM_BUCKET(o) sm_buckets[((uintptr_t)(o)>>4)&127]
static bool sm_position(unsigned g){
    return g==SM_LEFT||g==SM_TOP||g==SM_TRANSFORM;
}
static bool sm_color(unsigned g,unsigned i){
    if(sm_position(g)||g==SM_IMAGE_LOOP)return false;
    return g!=SM_TINT && g!=SM_OPACITY && (!i || (g==SM_BG&&i==3));
}
static sm_value_t sm_read(sm_style_t *s){
    sm_value_t value={.strength=255};
    lv_obj_t *o=s->job.obj;
    bool skip=o->skip_trans;
    o->skip_trans=true;
    for(unsigned i=0;i<s->n;i++){
        lv_style_value_t v=lv_obj_get_style_prop(o,s->part,s->props[i]);
        value.v[i]=sm_color(s->group,i)?(int)(lv_color_to_u32(v.color)&0xffffff):v.num;
    }
    o->skip_trans=skip;
    return value;
}
static void sm_write(sm_style_t *s,bool clear){
    lv_obj_t *o=s->job.obj;
    for(unsigned i=0;i<s->n;i++){
        lv_style_prop_t prop=s->props[i];
        if(clear){lv_style_remove_prop(s->overlay,prop);continue;}
        lv_style_value_t v={.num=s->current.v[i]};
        if(s->loop && (prop==LV_STYLE_BG_OPA||prop==LV_STYLE_IMAGE_OPA||prop==LV_STYLE_ARC_OPA))v.num=s->last_alpha;
        if(sm_color(s->group,i))v.color=lv_color_hex(s->current.v[i]);
        lv_style_set_prop(s->overlay,prop,v);
#if LV_OBJ_STYLE_CACHE
        {
            uint32_t *bits=s->part?&o->style_other_prop_is_set:&o->style_main_prop_is_set;
            *bits|=1u<<(prop>>3);
        }
#endif
    }
    if(sm_position(s->group)){
        // The override bypasses setters. Refresh layout once for both axes,
        // including when handing a percentage target back to LVGL.
        lv_obj_refresh_style(o,LV_PART_MAIN,s->props[0]);
        return;
    }
    if(s->group==SM_OPACITY)lv_obj_update_layer_type(o);
    lv_obj_invalidate(o);
}
static void sm_gradient(int *v,lv_obj_t *o){
    if(!v[2]){
        v[3]=v[0];v[4]=v[5]=v[1];v[6]=0;v[7]=255;
    }else{
        v[4]=v[4]*v[1]/255;v[5]=v[5]*v[1]/255;
        if(v[2]==1)v[8]=180000;
        if(v[2]==2)v[8]=90000;
        if(v[8]<0){
            hmi_gradient_vector_t d=hmi_gradient_vector(v[8],lv_obj_get_width(o),lv_obj_get_height(o));
            v[8]=(360000+(int)lroundf(atan2f(d.x,-d.y)*57295.78f))%360000;
        }
    }
    v[1]=255;
}
void sm_blend_gradient(lv_obj_t *o,const int *from,const int *to,int *v,unsigned t){
    int x[9],y[9];
    memcpy(x,from,sizeof x);memcpy(y,to,sizeof y);
    if(t==256){memcpy(v,to,sizeof y);return;}
    if(!x[2]&&!y[2]){
        v[0]=sm_mix_color(x[0],x[1],y[0],y[1],t);
        v[1]=sm_lerp(x[1],y[1],t);v[2]=0;
        return;
    }
    sm_gradient(x,o);sm_gradient(y,o);
    if(!x[2])x[8]=y[8];
    if(!y[2])y[8]=x[8];
    v[0]=sm_mix_color(x[0],x[4],y[0],y[4],t);
    v[1]=255;v[2]=3;
    v[3]=sm_mix_color(x[3],x[5],y[3],y[5],t);
    for(int i=4;i<=7;i++)v[i]=sm_lerp(x[i],y[i],t);
    int delta=(y[8]-x[8]+540000)%360000-180000;
    v[8]=(x[8]+sm_lerp(0,delta,t)+360000)%360000;
}
static void sm_interpolate(sm_style_t *s,unsigned t){
    sm_value_t a=s->from,b=s->to;
    int *x=a.v,*y=b.v,*v=s->current.v;
    unsigned g=s->group;
    if(g==SM_BG)sm_blend_gradient(s->job.obj,x,y,v,t);
    else if(sm_position(g)){
        lv_obj_t *o=s->job.obj;
        for(unsigned i=0;i<s->n;i++){
            int32_t a0=x[i],b0=y[i];
            if(LV_COORD_IS_PCT(a0)||LV_COORD_IS_PCT(b0)){
                int32_t size;
                if(g==SM_TRANSFORM)size=i?lv_obj_get_height(o):lv_obj_get_width(o);
                else{
                    lv_obj_t *parent=lv_obj_get_parent(o);
                    size=!parent?0:g==SM_TOP?lv_obj_get_content_height(parent):lv_obj_get_content_width(parent);
                }
                a0=sm_pixels(a0,size);
                b0=sm_pixels(b0,size);
            }
            v[i]=(int)(((int64_t)a0*(256-t)+(int64_t)b0*t+128)>>8);
        }
    }
    else if(g==SM_OPACITY)v[0]=sm_lerp(x[0],y[0],t);
    else if(g==SM_TINT){
        s->current.strength=sm_lerp(x[0]?a.strength:0,y[0]?255:0,t);
        v[0]=sm_tint(x[0],y[0],t);
    }else{
        v[0]=sm_mix_color(x[0],x[1],y[0],y[1],t);
        v[1]=sm_lerp(x[1],y[1],t);
    }
}
static void sm_loop_sync(sm_style_t *s,uint32_t now){
    if(!s->has_loop)return;
    lv_style_prop_t prop=s->group==SM_IMAGE_LOOP?image_loop_prop:loop_prop;
    unsigned code=lv_obj_get_style_prop(s->job.obj,s->part,prop).num;
    if(s->loop==code)return;
    s->loop=code;
    s->origin=now;
    sm_set_repeating(&s->job,code!=0);
    if(code)sm_start(&s->job);
}
static void sm_clear(sm_style_t *s){
    if(s->running || s->alpha_set)sm_write(s,true);
    s->alpha_set=false;
    s->running=s->drawn=s->dirty=false;
    s->loop=0;
    sm_set_repeating(&s->job,false);
}
static bool sm_style_step(sm_job_t *j,uint32_t now){
    sm_style_t *s=(sm_style_t *)j;
    if(!sm_visible(j->obj) || (s->loop && !lv_obj_is_visible(j->obj))){
        sm_clear(s);
        return false;
    }
    if(s->dirty){
        sm_loop_sync(s,now);
        sm_value_t next=sm_read(s);
        s->dirty=false;
        if(memcmp(next.v,s->to.v,sizeof next.v)){
            s->from=s->current;s->to=next;s->start=now;s->running=true;
        }
    }
    if(s->has_loop){
        unsigned t=s->running?sm_progress(s->code,now-s->start):256;
        if(t!=256)sm_interpolate(s,t);
        else if(s->running){
            s->current=s->to;
            s->running=false;
            sm_write(s,true);
            s->alpha_set=false;
        }
        unsigned idx=s->group==SM_IMAGE_LOOP?0:1;
        unsigned alpha=(s->current.v[idx]*sm_loop_alpha(s->loop,&s->origin,now)+127)/255;
        if(s->running){
            s->last_alpha=alpha;
            sm_write(s,false);
        }else if(s->loop && (!s->alpha_set || alpha!=s->last_alpha)){
            lv_style_prop_t prop=s->props[idx];
            lv_style_set_prop(s->overlay,prop,(lv_style_value_t){.num=(int)alpha});
#if LV_OBJ_STYLE_CACHE
            uint32_t *bits=s->part?&j->obj->style_other_prop_is_set:&j->obj->style_main_prop_is_set;
            *bits|=1u<<(prop>>3);
#endif
            s->last_alpha=alpha;
            s->alpha_set=true;
            lv_obj_invalidate(j->obj);
        }else if(!s->loop && s->alpha_set){
            sm_write(s,true);
            s->alpha_set=false;
        }
        return s->running||s->loop;
    }
    if(!s->running)return false;
    unsigned t=sm_progress(s->code,now-s->start);
    if(t==256){
        s->current=s->to;s->running=false;
        sm_write(s,true);
        return false;
    }
    if(sm_position(s->group)){
        int x=s->current.v[0],y=s->current.v[1];
        sm_interpolate(s,t);
        if(now!=s->start && x==s->current.v[0] && y==s->current.v[1])return true;
    }else sm_interpolate(s,t);
    sm_write(s,false);
    return true;
}
// An initially transparent object receives no DRAW_MAIN_BEGIN. Seed its
// opacity from the committed first frame, after the complete binding batch.
void sm_seed_transparent(void){
    for(unsigned i=0;i<128;i++)for(sm_link_t *p=sm_buckets[i];p;p=p->next){
        sm_style_t *s=&p->track;
        // An object translated entirely offscreen may receive no draw event either.
        if(!s->blocked&&!s->drawn&&!s->part&&sm_visible(s->job.obj) &&
           (sm_position(s->group) || (s->group==SM_OPACITY&&lv_obj_get_style_opa_layered(s->job.obj,0)<=LV_OPA_MIN))){
            s->current=s->to=sm_read(s);
            s->drawn=true;
        }
    }
}
static unsigned sm_strength(lv_obj_t *o){
    for(sm_link_t *p=SM_BUCKET(o);p;p=p->next)if(p->track.job.obj==o&&p->track.group==SM_TINT&&p->track.running)return p->track.current.strength;
    return 255;
}
#include "size_motion.inc"

static void sm_reset(sm_style_t *s){
    sm_stop(&s->job);
    sm_clear(s);
}
// A missing resource can still have a visible box. Suspend just its image
// envelope until a still or movie has actually attached to the object.
void sm_image_available(lv_obj_t *o,bool available){
    for(sm_link_t *p=SM_BUCKET(o);p;p=p->next){
        sm_style_t *s=&p->track;
        if(s->job.obj!=o||s->group!=SM_IMAGE_LOOP||s->blocked==!available)continue;
        s->blocked=!available;
        sm_reset(s);
    }
}
// Visibility temporarily writes the local translate properties. Never take
// an enter/exit offset as the start of the next authored CSS transition.
void sm_visibility(lv_obj_t *o,bool active){
    for(sm_link_t *p=SM_BUCKET(o);p;p=p->next){
        sm_style_t *s=&p->track;
        if(s->job.obj!=o||s->part||s->group!=SM_TRANSFORM||s->blocked==active)continue;
        s->blocked=active;
        sm_reset(s);
    }
}
void sm_cancel(lv_obj_t *o,bool alpha_only){
    if(!alpha_only)sm_size_cancel(o);
    for(sm_link_t *p=SM_BUCKET(o);p;p=p->next){
        sm_style_t *s=&p->track;
        if(s->job.obj!=o || (alpha_only&&(s->group!=SM_OPACITY||s->part)))continue;
        sm_reset(s);
    }
}
static void sm_schedule(sm_style_t *s){
    if(!s->drawn)return;
    if(!sm_visible(s->job.obj)){sm_cancel(s->job.obj,false);return;}
    s->dirty=true;
    sm_start(&s->job);
}
void sm_dirty(lv_obj_t *obj,lv_style_prop_t prop){
    for(sm_link_t *p=SM_BUCKET(obj);p;p=p->next){
        sm_style_t *s=&p->track;
        if(s->job.obj==obj)for(unsigned i=0;i<s->n;i++)if(prop==s->props[i]){sm_schedule(s);break;}
    }
}
static void sm_event(lv_event_t *ev){
    sm_link_t *p=lv_event_get_user_data(ev);
    sm_style_t *s=&p->track;
    if(lv_event_get_target(ev)!=s->job.obj)return;
    switch(lv_event_get_code(ev)){
    case LV_EVENT_DRAW_MAIN_BEGIN:
        if(!s->blocked&&!s->drawn){s->current=s->to=sm_read(s);s->drawn=true;sm_loop_sync(s,lv_tick_get());}
        break;
    case LV_EVENT_STATE_CHANGED:sm_schedule(s);break;
    case LV_EVENT_DELETE:{
        sm_stop(&s->job);
        sm_link_t **link=&SM_BUCKET(s->job.obj);
        while(*link!=p)link=&(*link)->next;
        *link=p->next;
        free(p);
        break;
    }
    default:break;
    }
}
bool sm_watch(lv_obj_t *o,lv_part_t part,unsigned g,unsigned code){
    if(!code && g!=SM_BG && g!=SM_ARC && g!=SM_IMAGE_LOOP)return true;
    if(g==SM_WIDTH||g==SM_HEIGHT)return !part&&sm_size_watch(o,g==SM_HEIGHT,code);
    if(g==SM_BG || g==SM_ARC){
        for(sm_link_t *l=SM_BUCKET(o);l;l=l->next){
            sm_style_t *s=&l->track;
            if(s->job.obj==o&&s->group==g&&s->part==part){s->code=code;return true;}
        }
        if(g==SM_BG && !gradient_angle)gradient_angle=lv_style_register_prop(0);
    }
    if(g==SM_TINT&&!image_tint)image_tint=lv_style_register_prop(0);
    const lv_style_prop_t props[SM_ARC+1][9]={
        [SM_ARC]={LV_STYLE_ARC_COLOR,LV_STYLE_ARC_OPA},
        [SM_IMAGE_LOOP]={LV_STYLE_IMAGE_OPA},
        [SM_BG]={LV_STYLE_BG_COLOR,LV_STYLE_BG_OPA,LV_STYLE_BG_GRAD_DIR,LV_STYLE_BG_GRAD_COLOR,LV_STYLE_BG_MAIN_OPA,LV_STYLE_BG_GRAD_OPA,LV_STYLE_BG_MAIN_STOP,LV_STYLE_BG_GRAD_STOP,gradient_angle},
        [SM_TEXT]={LV_STYLE_TEXT_COLOR,LV_STYLE_TEXT_OPA},
        [SM_BORDER]={LV_STYLE_BORDER_COLOR,LV_STYLE_BORDER_OPA},
        [SM_OUTLINE]={LV_STYLE_OUTLINE_COLOR,LV_STYLE_OUTLINE_OPA},
        [SM_OPACITY]={part?LV_STYLE_OPA:LV_STYLE_OPA_LAYERED},
        [SM_TINT]={image_tint},
        [SM_STROKE]={LV_STYLE_LINE_COLOR,LV_STYLE_LINE_OPA},
        [SM_LEFT]={LV_STYLE_X},
        [SM_TOP]={LV_STYLE_Y},
        [SM_TRANSFORM]={LV_STYLE_TRANSLATE_X,LV_STYLE_TRANSLATE_Y}
    };
    if(g>SM_ARC||!props[g][0]||(part&&sm_position(g)))return false;
    sm_link_t *p=calloc(1,sizeof *p);
    if(!p)return false;
    sm_style_t *s=&p->track;
    s->job.obj=o;s->job.step=sm_style_step;
    s->group=g;s->part=part;s->code=code;
    memcpy(s->props,props[g],sizeof s->props);
    while(s->n<9&&s->props[s->n])s->n++;
    // LVGL owns the transition style and frees it with the object. Share it
    // across all groups of a part, leaving the authored local styles intact.
    for(sm_link_t *l=SM_BUCKET(o);l;l=l->next)if(l->track.job.obj==o&&l->track.part==part)s->overlay=l->track.overlay;
    if(!s->overlay){
        s->overlay=lv_malloc(sizeof *s->overlay);
        if(!s->overlay){free(p);return false;}
        lv_style_init(s->overlay);
        lv_obj_add_style(o,s->overlay,part);
        unsigned idx=0;
        while(idx<o->style_cnt&&o->styles[idx].style!=s->overlay)idx++;
        if(idx==o->style_cnt){lv_free(s->overlay);free(p);return false;}
        lv_obj_style_t tmp=o->styles[idx];
        memmove(o->styles+1,o->styles,idx*sizeof tmp);
        tmp.is_trans=1;o->styles[0]=tmp;
    }
    p->next=SM_BUCKET(o);SM_BUCKET(o)=p;
    lv_obj_add_event_cb(o,sm_event,LV_EVENT_ALL,p);
    return true;
}

static bool sm_watch_loop(lv_obj_t *o,lv_style_selector_t selector,unsigned code,unsigned group,lv_style_prop_t *prop){
    if(!sm_loop_valid(code))return false;
    if(!*prop)*prop=lv_style_register_prop(0);
    if(!*prop)return false;
    lv_part_t part=selector&LV_PART_ANY;
    lv_style_value_t old;
    if(lv_obj_get_local_style_prop(o,*prop,&old,selector)==LV_STYLE_RES_FOUND && old.num==(int)code)return true;
    lv_obj_set_local_style_prop(o,*prop,(lv_style_value_t){.num=(int)code},selector);
    for(sm_link_t *l=SM_BUCKET(o);l;l=l->next){
        sm_style_t *s=&l->track;
        if(s->job.obj==o&&s->part==part&&s->group==group){
            s->has_loop=true;
            sm_schedule(s);
            return true;
        }
    }
    if(!sm_watch(o,part,group,0))return false;
    sm_style_t *s=&SM_BUCKET(o)->track;
    s->has_loop=true;
    return true;
}
bool sm_loop_watch(lv_obj_t *o,lv_style_selector_t selector,unsigned code){
    return sm_watch_loop(o,selector,code,SM_BG,&loop_prop);
}
bool sm_arc_loop_watch(lv_obj_t *o,lv_style_selector_t selector,unsigned code){
    return sm_watch_loop(o,selector,code,SM_ARC,&loop_prop);
}
bool sm_image_loop_watch(lv_obj_t *o,lv_style_selector_t selector,unsigned code){
    return sm_watch_loop(o,selector,code,SM_IMAGE_LOOP,&image_loop_prop);
}
