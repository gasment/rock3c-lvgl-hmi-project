/* Filter each resolved axis just before LVGL commits the border box. This
 * keeps LV_SIZE_CONTENT, percentages, min/max and the local style intact.
 * Never commit a speculative target size or synthesize a size-change event. */
extern void (*hmi_resolved_size)(lv_obj_t *,int32_t *,int32_t *);

typedef struct {
    unsigned code;
    uint32_t start;
    int32_t from, target, value;
    bool running;
} sm_axis_t;

typedef struct sm_size {
    sm_job_t job;
    struct sm_size *next;
    sm_axis_t axis[2];
    bool ready, pending;
} sm_size_t;

static sm_size_t *size_buckets[128];
static unsigned size_count;
static sm_size_t **sm_size_find(lv_obj_t *o){
    sm_size_t **p=&size_buckets[((uintptr_t)o>>4)&127];
    while(*p && (*p)->job.obj!=o)p=&(*p)->next;
    return p;
}

static void sm_size_seed(sm_size_t *s){
    s->axis[0].target=lv_obj_get_width(s->job.obj);
    s->axis[1].target=lv_obj_get_height(s->job.obj);
    s->ready=true;
}
// Empty labels and collapsed containers may not emit DRAW_MAIN_BEGIN.
// Seed after the first layout frame, never from a half-applied style batch.
static void sm_size_after_frame(lv_event_t *ev){
    sm_size_t *s=lv_event_get_user_data(ev);
    lv_display_remove_event_cb_with_user_data(lv_event_get_target(ev),sm_size_after_frame,s);
    s->pending=false;
    if(!s->ready && sm_visible(s->job.obj))sm_size_seed(s);
}

static void sm_size_reset(sm_size_t *s){
    s->ready=false;
    if(s->axis[0].running || s->axis[1].running){
        s->axis[0].running=s->axis[1].running=false;
        lv_obj_mark_layout_as_dirty(s->job.obj);
    }
}
void sm_size_cancel(lv_obj_t *o){
    if(!size_count)return;
    sm_size_t *s=*sm_size_find(o);
    if(s){sm_stop(&s->job);sm_size_reset(s);}
}

static bool sm_size_step(sm_job_t *job,uint32_t now){
    sm_size_t *s=(sm_size_t *)job;
    if(!sm_visible(job->obj)){sm_size_reset(s);return false;}
    bool changed=false,active=false;
    for(int i=0;i<2;i++){
        sm_axis_t *a=s->axis+i;
        if(!a->running)continue;
        unsigned t=sm_progress(a->code,now-a->start);
        int32_t value=(int32_t)(((int64_t)a->from*(256-t)+(int64_t)a->target*t+128)>>8);
        changed |= value!=a->value;
        a->value=value;
        a->running=t<256;
        active |= a->running;
    }
    if(changed)lv_obj_mark_layout_as_dirty(job->obj);
    return active;
}

static void sm_resolve_size(lv_obj_t *o,int32_t *w,int32_t *h){
    sm_size_t *s=*sm_size_find(o);
    if(!s)return;
    if(!s->ready){
        if(!s->pending && (!*w || !*h) && sm_visible(o))
            s->pending=lv_display_add_event_cb(lv_obj_get_display(o),sm_size_after_frame,LV_EVENT_REFR_READY,s)!=NULL;
        return;
    }
    if(!sm_visible(o)){sm_size_cancel(o);return;}
    int32_t *pixels[]={w,h};
    for(int i=0;i<2;i++){
        sm_axis_t *a=s->axis+i;
        if(!a->code)continue;
        if(i?o->h_layout:o->w_layout){
            a->running=false;
            a->target=*pixels[i];
            continue;
        }
        if(*pixels[i]!=a->target){
            // An update during a transition starts at the last committed
            // position, even if a tick was queued before this layout pass.
            a->from=a->value=i?lv_obj_get_height(o):lv_obj_get_width(o);
            a->target=*pixels[i];
            a->start=lv_tick_get();
            a->running=a->target!=a->from;
            if(a->running)sm_start(&s->job);
        }
        if(a->running)*pixels[i]=a->value;
    }
}

static void sm_size_event(lv_event_t *ev){
    sm_size_t *s=lv_event_get_user_data(ev);
    lv_obj_t *o=s->job.obj;
    if(lv_event_get_target(ev)!=o)return;
    if(lv_event_get_code(ev)==LV_EVENT_DELETE){
        sm_stop(&s->job);
        if(s->pending)lv_display_remove_event_cb_with_user_data(lv_obj_get_display(o),sm_size_after_frame,s);
        *sm_size_find(o)=s->next;
        if(!--size_count)hmi_resolved_size=NULL;
        free(s);
    }else if(!s->ready && lv_event_get_code(ev)==LV_EVENT_DRAW_MAIN_BEGIN){
        sm_size_seed(s);
    }
}

static bool sm_size_watch(lv_obj_t *o,bool height,unsigned code){
    sm_size_t **p=sm_size_find(o);
    if(!*p){
        sm_size_t *s=calloc(1,sizeof(*s));
        if(!s)return false;
        s->job.obj=o;
        s->job.step=sm_size_step;
        *p=s;
        size_count++;
        hmi_resolved_size=sm_resolve_size;
        lv_obj_add_event_cb(o,sm_size_event,LV_EVENT_ALL,s);
    }
    (*p)->axis[height].code=code;
    return true;
}
