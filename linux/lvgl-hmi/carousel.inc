// The display owns the playlist. Waiting slots share one poll deadline;
// only active transitions join the scene frame clock.
#include "carousel.h"
#include "src/misc/lv_area_private.h"
#include "src/misc/lv_text_private.h"
#include "src/draw/lv_draw_private.h"

typedef struct { char *text; uint32_t dwell; bool active; } tc_entry_t;
typedef struct tc_list {
    unsigned effect,ease,duration,flags,delay,count;
    tc_entry_t rows[33]; // zero is the fallback
    char data[];
} tc_list_t;
static tc_track_t *tc_waiters;
// A frame can spend several ms in font setup and drawing. Use a single
// epoch for every slot becoming visible between two main-loop polls.
static uint32_t tc_epoch;
static bool tc_epoch_valid;

static bool tc_num(char **s,unsigned max,char end,unsigned *out){
    unsigned n=0;
    if(**s<'0'||**s>'9')return false;
    while(**s>='0' && **s<='9'){
        n=n*10+*(*s)++-'0';
        if(n>max)return false;
    }
    if(**s!=end)return false;
    ++*s;
    *out=n;
    return true;
}
static tc_list_t *tc_decode(const char *raw){
    if(!tc_encoded(raw))return NULL;
    size_t len=strlen(raw+5);
    if(len>4096)return NULL;
    tc_list_t *l=calloc(1,sizeof(*l)+len+1);
    if(!l)return NULL;
    char *s=memcpy(l->data,raw+5,len+1);
    if(!tc_num(&s,5,':',&l->effect)||!tc_num(&s,4,':',&l->ease)||
       !tc_num(&s,5000,':',&l->duration)||!tc_num(&s,3,':',&l->flags)||
       !tc_num(&s,86400000,31,&l->delay))goto bad;
    l->rows[0].text=s;
    while((s=strchr(s,30))){
        *s++=0;
        unsigned index,ms,show;
        if(!tc_num(&s,32,31,&index)||index!=l->count+1||
           !tc_num(&s,86400000,31,&ms)||ms<100||!tc_num(&s,1,31,&show))goto bad;
        l->rows[++l->count]=(tc_entry_t){s,ms,show};
    }
    if(l->count)return l;
bad:
    free(l);
    return NULL;
}
const char *tc_current(const tc_track_t *t){
    return t&&t->list?t->list->rows[t->idx].text:"";
}
static unsigned tc_next(tc_list_t *l,unsigned from){
    for(unsigned i=0;i<l->count;i++){
        unsigned j=(from+i)%l->count+1;
        if(l->rows[j].active)return j;
    }
    return 0;
}
static void tc_unlink(tc_track_t *t){
    if(!t->prev)return;
    *t->prev=t->next;
    if(t->next)t->next->prev=t->prev;
    t->prev=NULL;
}
static void tc_finish(tc_track_t *t){
    sm_stop(&t->job);
    free(t->old);
    t->old=NULL;
}
void tc_clear(tc_track_t *t){
    if(!t)return;
    tc_unlink(t);
    tc_finish(t);
    free(t->list);
    t->list=NULL;
    t->started=t->paused=false;
    t->idx=0;
}
static void tc_wait(tc_track_t *t,uint32_t now,bool initial){
    tc_unlink(t);
    if(!t->idx||tc_next(t->list,t->idx)==t->idx)return;
    t->due=now+t->list->rows[t->idx].dwell+(initial?t->list->delay:0);
    t->prev=&tc_waiters;
    t->next=tc_waiters;
    if(t->next)t->next->prev=&t->next;
    tc_waiters=t;
}
static bool tc_area(tc_track_t *t,lv_area_t *a){
    lv_obj_t *o=t->job.obj;
    if(!sm_visible(o))return false;
    if(t->kind==TC_HINT && *lv_textarea_get_text(o))return false;
    *a=t->clip;
    lv_area_move(a,o->coords.x1,o->coords.y1);
    return lv_obj_area_is_visible(o,a);
}
static void tc_pause(tc_track_t *t,uint32_t now){
    t->rest=t->prev && (int32_t)(t->due-now)>0?t->due-now:t->list->rows[t->idx].dwell;
    t->paused=true;
    tc_unlink(t);
}
// The outgoing text participates in intrinsic sizing until its last frame.
// Only autosized hosts need a new measurement when that contribution ends.
static void tc_release_outgoing(tc_track_t *t){
    free(t->old);t->old=NULL;
    if(!(t->list->flags&1))return;
    if(t->kind==TC_KEY){
        if(t->change)t->change(t);
    }else if(t->kind==TC_LABEL){
        lv_obj_refresh_self_size(t->job.obj);
        if(t->change)t->change(t);
    }
}
static bool tc_step(sm_job_t *j,uint32_t now){
    tc_track_t *t=(tc_track_t *)j;
    lv_area_t a;
    if(!(t->list->flags&2) && !tc_area(t,&a)){
        tc_pause(t,now);
        tc_release_outgoing(t);
        return false;
    }
    t->progress=sm_progress(t->list->duration|(t->list->ease<<16),now-t->start);
    if(t->list->flags&2)lv_obj_invalidate(j->obj);
    else lv_obj_invalidate_area(j->obj,&a);
    if(t->progress<256)return true;
    tc_release_outgoing(t);
    // Preserve the period when a transition completes between vblanks.
    tc_wait(t,t->start+t->list->duration,false);
    return false;
}
static void tc_switch(tc_track_t *t,unsigned index,const char *out,uint32_t now){
    tc_finish(t);
    tc_unlink(t);
    t->idx=index;
    tc_list_t *l=t->list;
    lv_area_t area;
    if(t->started&&!t->paused && l->effect && l->duration && *out && *tc_current(t) && tc_area(t,&area)){
        t->old=malloc(strlen(out)+1);
        if(t->old){
            strcpy(t->old,out);
            t->start=now;
            t->progress=0;
            t->job.step=tc_step;
            t->job.repeating=true;
            sm_start(&t->job);
        }
    }
    if(!t->old&&!t->paused&&t->started)tc_wait(t,now,false);
    if(t->paused)t->rest=l->rows[index].dwell;
}
bool tc_update(tc_track_t *t,const char *raw){
    tc_list_t *l=tc_decode(raw);
    if(!l){tc_clear(t);return false;}
    tc_list_t *old=t->list;
    uint32_t now=lv_tick_get();
    unsigned index=t->idx;
    t->list=l;
    if(!old){
        t->idx=tc_next(l,0);
    }else if(index>l->count||!l->rows[index].active){
        unsigned next=tc_next(l,index);
        if(next!=index || !next)tc_switch(t,next,old->rows[index].text,now);
    }else if(t->started && !t->old && !t->paused){
        if(tc_next(l,index)==index)tc_unlink(t);
        else if(!t->prev)tc_wait(t,now,false);
    }
    free(old);
    return true;
}
void tc_visible(tc_track_t *t,const lv_area_t *area){
    if(!t||!t->list)return;
    lv_obj_t *o=t->job.obj;
    t->clip=*area;
    lv_area_move(&t->clip,-o->coords.x1,-o->coords.y1);
    if(t->started&&!t->paused)return;
    if(!tc_epoch_valid){tc_epoch=lv_tick_get();tc_epoch_valid=true;}
    uint32_t now=tc_epoch;
    tc_wait(t,now,!t->started);
    if(t->paused)t->due=now+t->rest;
    t->paused=false;t->started=true;
}
uint32_t tc_poll(uint32_t now,uint32_t wait){
    tc_epoch_valid=false;
    for(tc_track_t *t=tc_waiters,*next;t;t=next){
        next=t->next;
        int32_t left=(int32_t)(t->due-now);
        if(left>0){
            if(!(t->list->flags&2) && !sm_visible(t->job.obj)){tc_pause(t,now);continue;}
            wait=LV_MIN(wait,(unsigned)left);continue;
        }
        lv_area_t a;
        bool visible=tc_area(t,&a);
        if(!visible && !(t->list->flags&2)){tc_pause(t,now);continue;}
        tc_switch(t,tc_next(t->list,t->idx),tc_current(t),now);
        if(t->change)t->change(t);
        if(visible)lv_obj_invalidate_area(t->job.obj,&a);
        if(t->prev)wait=LV_MIN(wait,t->due-now);
    }
    return wait;
}
void tc_extent(const tc_track_t *t,lv_point_t *size,const lv_font_t *font,lv_text_attributes_t attr){
    if(!t||!t->list)return;
    bool current=t->list->flags&1;
    if(current&&!t->old)return;
    unsigned end=current?0:t->list->count;
    for(unsigned i=0;i<=end;i++){
        const char *s=current?t->old:t->list->rows[i].text;
        if((!current&&i==t->idx)||!*s)continue;
        lv_point_t p;
        lv_text_get_size_attributes(&p,s,font,&attr);
        size->x=LV_MAX(size->x,p.x);
        size->y=LV_MAX(size->y,p.y);
    }
}
static void tc_pose(const tc_track_t *t,lv_draw_label_dsc_t *d,const lv_area_t *a,bool outgoing){
    unsigned fx=t->list->effect;
    int progress=t->progress;
    if(fx==5){d->opa=(d->opa*(outgoing?256-progress:progress)+128)/256;return;}
    int delta=sm_lerp(0,fx<=2?lv_area_get_height(a):lv_area_get_width(a),progress);
    if(!outgoing)delta-=fx<=2?lv_area_get_height(a):lv_area_get_width(a);
    if(fx==1||fx==3)delta=-delta;
    if(fx<=2)d->ofs_y+=delta;
    else d->ofs_x+=delta;
}
void tc_paint(tc_track_t *t,lv_layer_t *layer,lv_draw_label_dsc_t *d,const lv_area_t *a){
    lv_area_t save=layer->_clip_area,clip;
    if(!lv_area_intersect(&clip,&save,a))return;
    layer->_clip_area=clip;
    lv_draw_label_dsc_t out=*d;
    out.text=t->old;
    out.text_local=true;
    out.flag|=LV_TEXT_FLAG_EXPAND;
    tc_pose(t,&out,a,true);
    lv_draw_label(layer,&out,a);
    tc_pose(t,d,a,false);
    lv_draw_label(layer,d,a);
    layer->_clip_area=save;
}

static void tc_draw_event(lv_event_t *ev){
    tc_track_t *t=lv_event_get_user_data(ev);
    lv_obj_t *o=t->job.obj;
    if(lv_event_get_target(ev)!=o)return;
    lv_event_code_t code=lv_event_get_code(ev);
    if(code==LV_EVENT_DELETE){
        tc_clear(t);free(t);
        return;
    }
    if(!t->list)return;
    if(code==LV_EVENT_GET_SELF_SIZE && t->kind==TC_LABEL && (t->old || !(t->list->flags&1))){
        lv_point_t *p=lv_event_get_param(ev),s={0};
        lv_text_attributes_t attr={.max_width=lv_obj_get_style_width(o,0)==LV_SIZE_CONTENT?LV_COORD_MAX:LV_MAX(1,lv_obj_get_content_width(o)),
            .letter_space=lv_obj_get_style_text_letter_space(o,0),.line_space=lv_obj_get_style_text_line_space(o,0)};
        tc_extent(t,&s,lv_obj_get_style_text_font(o,0),attr);
        if(p->x>=0)p->x=LV_MAX(p->x,s.x);
        if(p->y>=0)p->y=LV_MAX(p->y,s.y);
    }
    if(code==LV_EVENT_DRAW_MAIN_BEGIN){
        t->painting=false;
        if(t->kind!=TC_HINT || !*lv_textarea_get_text(o))tc_visible(t,&o->coords);
    }
    if(code!=LV_EVENT_DRAW_TASK_ADDED||!t->old||t->painting)return;
    lv_draw_task_t *task=lv_event_get_draw_task(ev);
    lv_draw_label_dsc_t *d=lv_draw_task_get_label_dsc(task);
    if(!d || (t->kind==TC_HINT && d->base.part!=LV_PART_TEXTAREA_PLACEHOLDER) ||
        (t->kind==TC_EMPTY && d->base.part!=LV_PART_SELECTED))return;
    lv_layer_t *layer=task->target_layer;
    lv_area_t before=layer->_clip_area,clip;
    if(!lv_area_intersect(&clip,&task->area,&task->clip_area))return;
    t->painting=true;
    layer->_clip_area=task->clip_area=clip;
    lv_draw_label_dsc_t out=*d;
    out.text=t->old;
    out.text_local=true;
    out.text_length=LV_TEXT_LEN_MAX;
    out.ofs_x=out.ofs_y=0;
    out.hint=NULL;
    out.base.drop_shadow_opa=0;
    tc_pose(t,&out,&task->area,true);
    tc_pose(t,d,&task->area,false);
    lv_draw_label(layer,&out,&task->area);
    layer->_clip_area=before;
    t->painting=false;
}
tc_track_t *tc_get(lv_obj_t *o){
    if(!lv_obj_is_send_draw_task_events(o))return NULL;
    for(unsigned i=0;i<lv_obj_get_event_count(o);i++){
        lv_event_dsc_t *d=lv_obj_get_event_dsc(o,i);
        if(d && lv_event_dsc_get_cb(d)==tc_draw_event)return lv_event_dsc_get_user_data(d);
    }
    return NULL;
}
static void tc_replace(tc_track_t *t){
    const char *s=tc_current(t);
    switch(t->kind){
        case TC_LABEL:lv_label_set_text(t->job.obj,s);break;
        case TC_HINT:lv_textarea_set_placeholder_text(t->job.obj,s);break;
        case TC_EMPTY:lv_roller_set_options(t->job.obj,*s?s:" ",LV_ROLLER_MODE_NORMAL);break;
    }
}
const char *tc_bind(lv_obj_t *o,const char *raw,unsigned kind,tc_change_t change,void *host){
    tc_track_t *t=tc_get(o);
    if(!tc_encoded(raw)){
        if(t)tc_clear(t);
        return raw;
    }
    if(!t){
        t=calloc(1,sizeof(*t));
        if(!t)return "";
        t->job.obj=o;
        lv_obj_set_send_draw_task_events(o,true);
        lv_obj_add_event_cb(o,tc_draw_event,LV_EVENT_ALL,t);
    }
    t->kind=kind;
    t->host=host;
    t->change=change?change:tc_replace;
    if(!tc_update(t,raw))return "";
    return tc_current(t);
}
void tc_label(lv_obj_t *o,const char *raw){
    lv_label_set_text(o,tc_bind(o,raw,TC_LABEL,NULL,NULL));
}
