// One native roller. Bindings update source slots, then one flush per scene batch
// compacts nonempty, unique IDs and reconciles the selection by ID.
enum { RL_LOOP=1, RL_OPT=2, RL_BOUND=4, RL_CHANGE=8, RL_NUMBER=16, RL_DYNAMIC=32 };
enum { RL_SELECTED=512, RL_EMPTY=513, RL_PLACEHOLDER=515, RL_CLOSED=517, RL_OPENED=519, RL_ACTION=32, RL_TICK=33 };
enum { DD_SELECT=1, DD_OUTSIDE=2, DD_SYMBOL=4, DD_OPEN=8, DD_CLOSE=16 };
typedef struct {
    int32_t dir,width,gap,flags,enter,enter_ms,exit,exit_ms;
    int32_t top,bottom,symbol_size,symbol_weight;
    char symbol_font[129],*placeholder,*closed,*opened,*options;
    vis_ctx_t *vis;
    lv_area_t anchor;
    bool open;
} dropdown_t;
typedef struct roller_state {
    struct roller_state *next;
    dropdown_t *dd;
    element_t *el;
    uint32_t cap,rows,height,duration,timeout,flags,start;
    unsigned count,selected,tick;
    uint32_t last_tick;
    int32_t step,size,weight;
    bool rebuild,dirty,font_dirty,measuring,commit,gliding;
    char *empty;
    char font[129],confirmed[129],pending[129],current[129];
    uint16_t slot[256];
    char *fields[];
} roller_t;
static roller_t *rollers;
static roller_t *dropdown_active;
static void dropdown_close(unsigned phase);
static bool dropdown_setup(roller_t *r);
static void dropdown_sync(roller_t *r,int target);
static bool dropdown_measure(roller_t *r);
static void dropdown_delete(roller_t *r);

static bool roller_read(element_t *e,bool dropdown){
    uint32_t v[6];
    if(fread(v,4,6,stdin)!=6 || !v[0] || v[0]>256 || !v[1] || v[1]>31 ||
       v[2]>4096 || v[3]>10000 || !v[4] || v[4]>600000 || v[5]>191)return false;
    roller_t *r=calloc(1,sizeof(*r)+2*v[0]*sizeof(char *));
    if(!r)return false;
    *r=(roller_t){.el=e,.cap=v[0],.rows=v[1],.height=v[2],.duration=v[3],
        .timeout=v[4],.flags=v[5],.rebuild=true,.dirty=true,.font_dirty=true};
    if(dropdown){
        uint32_t d[8];
        if(!v[2] || v[3] || (v[5]&~62u) || fread(d,4,8,stdin)!=8 ||
           d[0]>4 || d[1]>4096 || d[2]>4096 || d[3]>31 || d[4]>9 ||
           d[5]>10000 || d[6]>9 || d[7]>10000 || !(r->dd=calloc(1,sizeof(*r->dd)))){
            free(r);
            return false;
        }
        *r->dd=(dropdown_t){.dir=d[0],.width=d[1],.gap=d[2],.flags=d[3],
            .enter=d[4],.enter_ms=d[5],.exit=d[6],.exit_ms=d[7]};
    }
    e->roller=r;
    return true;
}
static bool roller_route(roller_t *r,const char *key,uint32_t *out){
    if(!strcmp(key,"selected"))*out=RL_SELECTED;
    else if(!strcmp(key,"empty"))*out=RL_EMPTY;
    else if(r->dd && !strcmp(key,"placeholder"))*out=RL_PLACEHOLDER;
    else if(r->dd && !strcmp(key,"closed"))*out=RL_CLOSED;
    else if(r->dd && !strcmp(key,"opened"))*out=RL_OPENED;
    else {
        bool text=!strncmp(key,"text_",5);
        if(!text && strncmp(key,"id_",3))return false;
        const char *p=key+(text?5:3);
        char *end;
        unsigned long i=strtoul(p,&end,10);
        if(end==p||*end||i>=r->cap)return false;
        *out=2*i+text;
    }
    return true;
}
static bool roller_set(element_t *e,unsigned k,const char *value){
    roller_t *r=e->roller;
    if(!value)value="";
    if(strpbrk(value,"\r\n") || strlen(value)>((k&1)?512u:128u))value="";
    if(k==RL_SELECTED){
        strcpy(r->confirmed,value);
        r->dirty=true;
        return true;
    }
    char **dst=k==RL_EMPTY?&r->empty:k==RL_PLACEHOLDER?&r->dd->placeholder:
        k==RL_CLOSED?&r->dd->closed:k==RL_OPENED?&r->dd->opened:&r->fields[k];
    if(*dst && !strcmp(*dst,value))return true;
    char *copy=malloc(strlen(value)+1);
    if(!copy)return false;
    strcpy(copy,value);
    free(*dst);
    *dst=copy;
    if(!r->dd || k<RL_SELECTED)r->rebuild=true;
    r->dirty=true;
    return true;
}
static bool roller_font(roller_t *r,const route_t *route,int n,const char *text){
    if(route->op==FONT){
        if(!text || strlen(text)>=sizeof(r->font))return false;
        strcpy(r->font,text);
    }else if(route->op==FONT_WEIGHT)r->weight=n;
    else r->size=n;
    return true;
}
static void roller_measure(roller_t *r){
    if(r->measuring)return;
    r->measuring=true;
    lv_obj_t *o=r->el->obj;
    int h=lv_obj_get_style_text_font(o,0)->line_height;
    int step=r->height?(int)r->height:((r->el->opts[0]&4)?44:lv_obj_get_content_height(o)/(int)r->rows);
    r->step=LV_MAX(h,step);
    if(lv_obj_get_style_text_line_space(o,0)!=r->step-h)
        lv_obj_set_style_text_line_space(o,r->step-h,0);
    if(r->el->opts[0]&4)lv_roller_set_visible_row_count(o,r->rows);
    r->measuring=false;
}
static const char *roller_id(roller_t *r,unsigned i){return r->fields[2*r->slot[i]];}
static const char *roller_text(roller_t *r,unsigned i){return r->fields[2*r->slot[i]+1];}
static int roller_index(roller_t *r,const char *id){
    if(!*id)return -1;
    char *end;
    double v=strtod(id,&end);
    for(unsigned i=0;i<r->count;i++){
        const char *key=roller_id(r,i);
        if(!strcmp(id,key)||((r->flags&RL_NUMBER)&&!*end&&v==strtod(key,NULL)))return (int)i;
    }
    return -1;
}
static bool roller_rebuild(roller_t *r){
    r->count=0;
    size_t len=0;
    for(unsigned i=0;i<r->cap;i++){
        char *id=r->fields[2*i],*text=r->fields[2*i+1];
        if(!id||!*id||!text||!*text||roller_index(r,id)>=0)continue;
        r->slot[r->count++]=i;
        len+=strlen(text)+1;
    }
    char *buf=NULL;
    if(len){
        buf=malloc(len);
        if(!buf)return false;
        char *p=buf;
        for(unsigned i=0;i<r->count;i++){
            const char *text=roller_text(r,i);
            if(i)*p++='\n';
            strcpy(p,text);
            p+=strlen(text);
        }
    }
    lv_obj_t *o=r->el->obj;
    if(r->dd){
        // Rebind the one native label before freeing the old borrowed buffer.
        lv_obj_t *label=lv_obj_get_child(lv_dropdown_get_list(o),0);
        const char *options=buf?buf:"";
        if(buf)lv_dropdown_set_options_static(o,options);
        else lv_dropdown_clear_options(o);
        lv_label_set_text_static(label,options);
        free(r->dd->options);
        r->dd->options=buf;
        return true;
    }
    bool loop=(r->flags&RL_LOOP)&&r->count>1 &&
        lv_obj_get_style_text_letter_space(o,0)>-(int)lv_obj_get_style_text_font(o,0)->line_height;
    const char *fallback=tc_bind(o,buf?"":r->empty?r->empty:"",TC_EMPTY,NULL,NULL);
    lv_roller_set_options(o,buf?buf:(*fallback?fallback:" "),
                          loop?LV_ROLLER_MODE_INFINITE:LV_ROLLER_MODE_NORMAL);
    free(buf);
    return true;
}
static void roller_sync(roller_t *r){
    int confirmed=roller_index(r,r->confirmed),pending=roller_index(r,r->pending);
    if(pending==confirmed || pending<0){r->pending[0]=0;pending=-1;}
    int target=pending>=0?pending:confirmed;
    if(r->dd){
        dropdown_sync(r,target);
        r->dirty=r->rebuild=false;
        return;
    }
    if(target<0)target=roller_index(r,r->current);
    r->selected=target<0?0:(unsigned)target;
    strcpy(r->current,r->count?roller_id(r,r->selected):"");
    if(r->rebuild || lv_roller_get_selected(r->el->obj)!=r->selected){
        r->gliding=false;
        lv_roller_set_selected(r->el->obj,r->selected,r->rebuild?LV_ANIM_OFF:LV_ANIM_ON);
    }
    r->dirty=r->rebuild=false;
}
static bool roller_flush(void){
    for(roller_t *r=rollers;r;r=r->next){
        if(r->dd && r->font_dirty){
            if(!dropdown_measure(r))return false;
            r->font_dirty=false;
        }
        if(r->font_dirty){
#if LV_USE_FREETYPE
            lv_obj_t *o=r->el->obj;
            const lv_font_t *font=resource_font_variant(lv_obj_get_style_text_font(o,0),
                r->font[0]?r->font:NULL,r->size,r->weight);
            if(!font)return false;
            lv_obj_set_style_text_font(o,font,LV_PART_SELECTED);
#endif
            roller_measure(r);
            r->font_dirty=false;
        }
        if(!r->dirty)continue;
        if(contact.owner==r->el){
            if(!r->rebuild)continue;
            touch_forget(r->el);
        }
        if(r->rebuild && !roller_rebuild(r))return false;
        roller_sync(r);
    }
    return true;
}
static void roller_cancel(element_t *e){
    roller_t *r=e->roller;
    r->commit=r->gliding=false;
    if(r->rebuild)return;
    roller_sync(r);
    if(!r->dd)lv_roller_set_selected(e->obj,r->selected,LV_ANIM_OFF);
}
static void roller_reset(element_t *e){
    if(e->roller==dropdown_active)dropdown_close(8);
    e->roller->pending[0]=0;
    roller_cancel(e);
}
static void roller_hide(unsigned id){
    touch_hidden(id);
    roller_reset(tree+id);
}
static uint32_t roller_poll(uint32_t now,uint32_t wait){
    for(roller_t *r=rollers;r;r=r->next){
        if(!r->pending[0])continue;
        uint32_t elapsed=now-r->start;
        if(elapsed<r->timeout)wait=LV_MIN(wait,r->timeout-elapsed);
        else {
            r->pending[0]=0;
            r->dirty=true;
            if(contact.owner!=r->el)roller_sync(r);
        }
    }
    return wait;
}
static void roller_send(element_t *e,unsigned phase,unsigned to){
    roller_t *r=e->roller;
    unsigned from=r->selected;
    if(action_fd<0 || (to>=r->count && !r->dd) || (phase>=2 && phase<=3 && !(r->flags&RL_CHANGE)))return;
    if(phase>=4 && (!r->dd || !(r->dd->flags & (phase==4?DD_OPEN:DD_CLOSE))))return;
    uint32_t head[]={RL_ACTION,(unsigned)(e-tree),++event_sequence,phase,list_revision,
        from<r->count?r->slot[from]:UINT32_MAX,to<r->count?r->slot[to]:UINT32_MAX};
    const char *v[]={from<r->count?roller_id(r,from):"",from<r->count?roller_text(r,from):"",
                     to<r->count?roller_id(r,to):"",to<r->count?roller_text(r,to):""};
    struct iovec vec[5]={{head,sizeof(head)}};
    for(int i=0;i<4;i++)vec[i+1]=(struct iovec){(void *)v[i],strlen(v[i])+(i!=3)};
    struct msghdr msg={.msg_iov=vec,.msg_iovlen=5};
    if(sendmsg(action_fd,&msg,MSG_DONTWAIT|MSG_NOSIGNAL)<0)fprintf(stderr,"roller action send failed %d\n",errno);
}
static void roller_choose(element_t *e,unsigned to,unsigned phase){
    roller_t *r=e->roller;
    if(to>=r->count)return;
    if(to!=r->selected){
        roller_send(e,phase,to);
        const char *id=roller_id(r,to);
        if(!(r->flags&RL_BOUND))strcpy(r->confirmed,id);
        else if(r->flags&RL_OPT){
            strcpy(r->pending,id);
            r->start=lv_tick_get();
        }
    }
    roller_sync(r);
}
// The native label moves on PRESSING, while VALUE_CHANGED fires only at release.
// Sample the row under the indicator, not the number of pointer events.
static void roller_tick(roller_t *r){
    unsigned mode=r->flags>>6;
    if(!mode || r->count<2 || action_fd<0 || r->step<1)return;
    lv_obj_t *o=r->el->obj;
    lv_obj_t *label=lv_obj_get_child(o,0);
    if(!label)return;
    int origin=lv_obj_get_content_height(o)/2-lv_obj_get_style_text_font(o,0)->line_height/2;
    int dy=origin-lv_obj_get_y_aligned(label),step=r->step,n=(int)r->count;
    int i=(dy+(dy<0?-step:step)/2)/step;
    i=(r->flags&RL_LOOP)?((i%n+n)%n):LV_CLAMP(0,i,n-1);
    if((unsigned)i==r->tick)return;
    r->tick=(unsigned)i;
    uint32_t now=lv_tick_get();
    if(r->last_tick && now-r->last_tick<(mode==2?12U:120U))return;
    r->last_tick=now;
    uint32_t msg[]={RL_TICK,(unsigned)(r->el-tree),++event_sequence,r->slot[i]};
    (void)send(action_fd,msg,sizeof(msg),MSG_DONTWAIT|MSG_NOSIGNAL);
}
static void roller_event(lv_event_t *ev){
    element_t *e=lv_event_get_user_data(ev);
    roller_t *r=e->roller;
    lv_event_code_t code=lv_event_get_code(ev);
    lv_obj_t *o=e->obj;
    if(lv_event_get_target(ev)!=o)return;
    if(code==LV_EVENT_DELETE){
        touch_forget(e);
        roller_t **it=&rollers;
        while(*it && *it!=r)it=&(*it)->next;
        if(*it)*it=r->next;
        if(r->dd)dropdown_delete(r);
        for(unsigned i=0;i<2*r->cap;i++)free(r->fields[i]);
        free(r->empty);
        free(r);
        e->roller=NULL;
    }else if(r->dd)return;
    else if(code==LV_EVENT_SIZE_CHANGED)roller_measure(r);
    else if(code==LV_EVENT_PRESSING && contact.owner==e && contact.phase==TC_DRAG)roller_tick(r);
    else if(code==LV_EVENT_VALUE_CHANGED && r->commit){
        r->commit=false;
        unsigned to=lv_roller_get_selected(o);
        roller_choose(e,to,3);
        // Only follow the native throw from a committed drag. A rebind,
        // rollback, tap or hide must never generate detent feedback.
        r->gliding=(r->flags>>6)==2 && r->selected==to && r->duration &&
                   lv_anim_get(lv_obj_get_child(o,0),NULL)!=NULL;
    }else if(code==LV_EVENT_DRAW_MAIN_BEGIN && r->gliding){
        roller_tick(r);
        if(!lv_anim_get(lv_obj_get_child(o,0),NULL))r->gliding=false;
    }
}
static bool roller_create(element_t *e,lv_obj_t *parent){
    lv_obj_t *o=e->obj=e->roller->dd?lv_dropdown_create(parent):lv_roller_create(parent);
    if(!o)return false;
    roller_t *r=e->roller;
    r->next=rollers;
    rollers=r;
    lv_obj_remove_style_all(o);
    lv_obj_set_clickable(o,true);
    lv_obj_set_scrollable(o,false);
    lv_obj_set_press_lock(o,true);
    lv_obj_set_style_text_align(o,r->dd?LV_TEXT_ALIGN_LEFT:LV_TEXT_ALIGN_CENTER,0);
    lv_obj_set_style_anim_duration(o,r->duration,0);
    lv_obj_add_event_cb(o,roller_event,LV_EVENT_ALL,e);
    return !r->dd || dropdown_setup(r);
}
static void touch_dispatch(element_t *e,touch_result_t result);
static void roller_pointer(lv_event_t *ev){
    element_t *e=lv_event_get_user_data(ev);
    lv_obj_t *o=e->obj;
    if(lv_event_get_target(ev)!=o)return;
    roller_t *r=e->roller;
    lv_event_code_t code=lv_event_get_code(ev);
    lv_indev_t *dev=lv_indev_active();
    if(code==LV_EVENT_INDEV_RESET){
        if(contact.owner==e)scene_touch_cancel();
        return;
    }
    bool valid=dev && lv_indev_get_type(dev)==LV_INDEV_TYPE_POINTER && enabled(e) && r->count;
    lv_point_t p={0};
    lv_area_t a;
    lv_obj_get_coords(o,&a);
    if(valid){
        lv_indev_get_point(dev,&p);
        lv_obj_transform_point(o,&p,LV_OBJ_POINT_TRANSFORM_FLAG_INVERSE_RECURSIVE);
    }
    int dy=p.y-(a.y1+a.y2)/2,step=LV_MAX(r->step,1);
    int delta=(dy+(dy<0?-step:step)/2)/step;
    if(code==LV_EVENT_PRESSED){
        if(!valid)return;
        scene_touch_cancel();
        r->commit=r->gliding=false;
        r->tick=r->selected;
        touch_begin(&contact,e,TC_VERTICAL,p.x,p.y,lv_tick_get(),!delta&&(e->mask&HOLD)?e->hold_ms:0);
        return;
    }
    bool release=code==LV_EVENT_RELEASED;
    if(contact.owner==e){
        if(!valid || code==LV_EVENT_PRESS_LOST || lv_indev_get_scroll_obj(dev))scene_touch_cancel();
        else {
            touch_result_t result=touch_step(&contact,p.x,p.y,lv_tick_get(),release);
            if(result==TC_START || result==TC_UPDATE || result==TC_END){
                scene_swipe_cancel();
                if(release){
                    touch_forget(e);
                    r->commit=true;
                }
                return; // LVGL moves the native label and snaps on release.
            }
            if(result==TC_TAP){
                int i=(int)r->selected+delta,n=(int)r->count;
                if(r->flags&RL_LOOP)i=(i%n+n)%n;
                if(!delta && (e->mask&TAP))roller_send(e,0,r->selected);
                touch_forget(e);
                if(i>=0 && i<n && delta)roller_choose(e,i,2);
                else roller_cancel(e);
            }else if(result==TC_HOLD)touch_dispatch(e,result);
            if(release || result==TC_CANCEL)scene_touch_cancel();
        }
    }
    // Native PRESS_LOST commits too. Keep the base's pressed feedback only.
    lv_event_stop_processing(ev);
    lv_obj_event_base(&lv_roller_class,ev);
}
static void roller_bind(element_t *e){
    const lv_event_code_t codes[]={LV_EVENT_PRESSED,LV_EVENT_PRESSING,LV_EVENT_RELEASED,
                                   LV_EVENT_PRESS_LOST,LV_EVENT_INDEV_RESET};
    for(unsigned i=0;i<sizeof(codes)/sizeof(*codes);i++)
        lv_obj_add_event_cb(e->obj,roller_pointer,codes[i]|LV_EVENT_PREPROCESS,e);
}
