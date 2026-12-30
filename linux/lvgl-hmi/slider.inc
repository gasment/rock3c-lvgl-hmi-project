#include "value_motion.h"
#include <math.h>

enum { SL_REVERSE=1, SL_LIVE=2, SL_GROW=4, SL_ACTION=8, SL_BUBBLE=16, SL_TEMPLATE=32, SL_NO_KNOB=64 };
enum { SL_BUBBLE_OP=29 };
enum { SL_TAP, SL_HOLD, SL_DRAG, SL_RELEASE };
typedef struct slider_state {
    value_motion_t motion; // first member for the generic paint callback
    element_t *el;
    lv_obj_t *bubble;
    int32_t scale,gap,inset,feedback;
    int32_t min,max,step,axis,duration,ease,grow,grow_ease,interval,timeout,rate,extend,flags;
    int32_t confirmed,desired,origin,last_sent,visual_scale;
    struct {
        int32_t start,sweep,width,visual;
        double last,travel;
    } arc;
    bool writable,bound,valid,shown,grew,pending,drag,sent;
    uint32_t last_grow,deadline,last_write;
    lv_point_t anchor,lower;
    char *caption;
    uint32_t request,reply_due;
    bool bubble_open,waiting;
    lv_point_t bubble_size;
    struct slider_state *next;
} slider_t;

static uint32_t bubble_sequence;
static slider_t *slider_waiting;
static slider_t *active_slider(void){
    element_t *e=contact.owner;
    return e?e->slider:NULL;
}
static bool slider_horizontal(slider_t *s){
    lv_obj_t *o=s->el->obj;
    return s->axis==1 || (!s->axis && lv_obj_get_width(o)>=lv_obj_get_height(o));
}
static bool slider_circular(const slider_t *s){return s->axis==3;}
static int32_t slider_snap(slider_t *s,int32_t n){
    if(n<=s->min)return s->min;
    if(n>=s->max)return s->max;
    int64_t delta=(int64_t)n-s->min;
    int64_t lower=s->min+delta/s->step*s->step;
    int64_t upper=LV_MIN(lower+s->step,s->max);
    return (int32_t)(n-lower<upper-n?lower:upper);
}
// Keep touch and IPC values on the configured step grid. Only the drawing
// range uses substeps so even 0 -> 1 has intermediate frames.
static int32_t slider_visual(slider_t *s,int32_t n){
    return (n-s->min)*s->visual_scale;
}
#include "slider_arc.inc"
static int32_t slider_current(slider_t *s){
    return slider_circular(s)?s->arc.visual:lv_bar_get_value(s->el->obj);
}
static void slider_set_visual(slider_t *s,int32_t n){
    if(!slider_circular(s)){lv_bar_set_value(s->el->obj,n,LV_ANIM_OFF);return;}
    // lv_arc's internal lv_map multiplies two int32s. Keep LVGL in degrees
    // and retain the full substep value for the next transition/reversal.
    s->arc.visual=n;
    lv_arc_set_value(s->el->obj,(int32_t)((int64_t)n*s->arc.sweep/slider_visual(s,s->max)));
}
static void slider_paint(value_motion_t *motion,int32_t n,bool final){
    slider_t *s=(slider_t *)motion;
    lv_obj_t *o=s->el->obj;
    int32_t old=slider_current(s);
    if(old==n)return;
    if(!final&&!slider_circular(s)){
        int64_t length=slider_horizontal(s)?lv_obj_get_width(o):lv_obj_get_height(o);
        int32_t span=slider_visual(s,s->max);
        if(old*length/span==n*length/span)return;
    }
    slider_set_visual(s,n);
}
static bool slider_grows(slider_t *s,int32_t n,uint32_t now){
    return (s->flags&SL_GROW) && s->grow && n>s->min &&
           (!s->grew || now-s->last_grow>=(unsigned)s->interval);
}
static void slider_modal_enter(unsigned id,uint32_t now){
    slider_t *s=tree[id].slider;
    if(!s->valid)return;
    int32_t n=s->pending?s->desired:s->confirmed;
    slider_set_visual(s,slider_grows(s,n,now)?0:slider_visual(s,n));
}
static void slider_target(slider_t *s,int32_t n,uint32_t now,bool entering){
    bool grow=entering && slider_grows(s,n,now);
    if(grow){
        s->last_grow=now;s->grew=true;
        slider_set_visual(s,0);
    }
    n=slider_visual(s,n);
    if(!entering && s->motion.owner && s->motion.to==n)return;
    value_start(&s->motion,slider_current(s),n,now,grow?s->grow:entering?0:s->duration,grow?s->grow_ease:s->ease);
}
static void slider_show(unsigned id,uint32_t now){
    slider_t *s=tree[id].slider;
    s->shown=true;
    if(s->valid)slider_target(s,s->pending?s->desired:s->confirmed,now,true);
}
static void slider_unwait(slider_t *s){
    if(!s->pending)return;
    slider_t **p=&slider_waiting;
    while(*p && *p!=s)p=&(*p)->next;
    if(*p)*p=s->next;
    s->pending=false;
    s->next=NULL;
}
static void slider_confirm(slider_t *s,int32_t raw){
    int32_t n=slider_snap(s,raw);
    bool first=!s->valid;
    s->valid=true;
    s->confirmed=n;
    if(s->pending && n==s->desired)slider_unwait(s);
    if(s->pending || s->drag || !s->shown)return;
    slider_target(s,n,lv_tick_get(),first);
}
static void bubble_deleted(lv_event_t *ev){
    slider_t *s=lv_event_get_user_data(ev);
    s->bubble=NULL;
}
// Reserve the largest content measured in this drag, without overriding stylesheet limits.
static void slider_bubble_measure(lv_event_t *ev){
    slider_t *s=lv_event_get_user_data(ev);
    if(!s->bubble_open)return;
    lv_point_t *p=lv_event_get_param(ev);
    if(p->x>=0)p->x=s->bubble_size.x=LV_MAX(p->x,s->bubble_size.x);
    if(p->y>=0)p->y=s->bubble_size.y=LV_MAX(p->y,s->bubble_size.y);
}
static lv_obj_t *slider_bubble(slider_t *s){
    if(s->bubble)return s->bubble;
    lv_obj_t *b=lv_label_create(lv_display_get_layer_top(lv_obj_get_display(s->el->obj)));
    s->bubble=b;
    lv_obj_set_hidden(b,true);
    lv_obj_set_clickable(b,false);
    lv_obj_set_scrollable(b,false);
    lv_obj_set_style_bg_color(b,lv_color_hex(0x1e293b),0);
    lv_obj_set_style_bg_opa(b,LV_OPA_COVER,0);
    lv_obj_set_style_text_color(b,lv_color_white(),0);
    lv_obj_set_style_pad_hor(b,10,0);
    lv_obj_set_style_pad_ver(b,5,0);
    lv_obj_set_style_radius(b,8,0);
    if(s->flags&SL_TEMPLATE){
        lv_obj_set_style_text_align(b,LV_TEXT_ALIGN_CENTER,0);
        lv_obj_add_event_cb(b,slider_bubble_measure,LV_EVENT_GET_SELF_SIZE,s);
    }
    lv_obj_add_event_cb(b,bubble_deleted,LV_EVENT_DELETE,s);
    return b;
}
// Inside mode maps the knob's bounding box independently of the bar indicator.
// Coordinates are inclusive. Retain at least one pixel of travel if possible.
typedef struct { lv_area_t box; int travel; } slider_path_t;
static slider_path_t slider_path(slider_t *s,bool hor){
    lv_obj_t *o=s->el->obj;
    lv_area_t a;lv_obj_get_coords(o,&a);
    int w=lv_area_get_width(&a),h=lv_area_get_height(&a),side=hor?h:w;
    int l=lv_obj_get_style_pad_left(o,LV_PART_KNOB),r=lv_obj_get_style_pad_right(o,LV_PART_KNOB);
    int t=lv_obj_get_style_pad_top(o,LV_PART_KNOB),b=lv_obj_get_style_pad_bottom(o,LV_PART_KNOB);
    int kw=LV_MAX(1,side+l+r),kh=LV_MAX(1,side+t+b);
    int room=LV_MAX(0,hor?w-kw:h-kh);
    int pad=LV_MIN(s->inset,LV_MAX(0,room-1)/2);
    int x=a.x1+(hor?pad:-l),y=a.y1+(hor?-t:pad);
    if(hor)kw=LV_MIN(kw,w);else kh=LV_MIN(kh,h);
    return (slider_path_t){{x,y,x+kw-1,y+kh-1},room-2*pad};
}
static lv_area_t slider_box(slider_t *s,bool hor,int32_t visual){
    slider_path_t path=slider_path(s,hor);
    int span=slider_visual(s,s->max);
    bool rev=!!(s->flags&SL_REVERSE) != (hor && lv_obj_get_style_base_dir(s->el->obj,0)==LV_BASE_DIR_RTL);
    if(hor==rev)visual=span-visual;
    int shift=(int)(((int64_t)visual*path.travel+span/2)/span);
    lv_area_move(&path.box,hor?shift:0,hor?0:shift);
    return path.box;
}
static void slider_draw_custom(lv_event_t *ev){
    slider_t *s=lv_event_get_user_data(ev);
    lv_obj_t *o=s->el->obj;
    if(lv_event_get_target(ev)!=o)return;
    // Run lv_bar's draw handler unchanged, replacing only lv_slider's knob pass.
    lv_event_stop_processing(ev);
    if(lv_obj_event_base(&lv_slider_class,ev)!=LV_RESULT_OK || (s->flags&SL_NO_KNOB))return;
    lv_area_t box=slider_box(s,slider_horizontal(s),lv_bar_get_value(o));
    lv_draw_rect_dsc_t rect;
    lv_draw_rect_dsc_init(&rect);
    lv_obj_init_draw_rect_dsc(o,LV_PART_KNOB,&rect);
    lv_draw_rect(lv_event_get_layer(ev),&rect,&box);
}
static void slider_place_label(slider_t *s){
    lv_obj_t *b=s->bubble,*o=s->el->obj;
    lv_point_t p=s->anchor,lower=s->lower;
    lv_obj_transform_point(o,&p,LV_OBJ_POINT_TRANSFORM_FLAG_RECURSIVE);
    lv_display_t *display=lv_obj_get_display(o);
    int w=lv_obj_get_width(b),h=lv_obj_get_height(b);
    int y=p.y-s->gap-h;
    if(y<0){
        lv_obj_transform_point(o,&lower,LV_OBJ_POINT_TRANSFORM_FLAG_RECURSIVE);
        y=lower.y+s->gap;
    }
    lv_obj_set_pos(b,LV_MAX(0,LV_MIN(p.x-w/2,lv_display_get_horizontal_resolution(display)-w)),
                     LV_MAX(0,LV_MIN(y,lv_display_get_vertical_resolution(display)-h)));
}
static void slider_message_changed(tc_track_t *t){
    lv_label_set_text(t->job.obj,tc_current(t));
    lv_obj_update_layout(t->job.obj);
    slider_place_label(t->host);
}
static void slider_caption(slider_t *s,const char *text){
    lv_obj_t *b=s->bubble;
    s->waiting=false;
    char number[32];
    if(!text || !*text){
        int32_t v=s->feedback;
        unsigned mag=v<0?0u-(unsigned)v:(unsigned)v;
        int digits=s->scale==1000?3:s->scale==100?2:s->scale==10?1:0;
        if(digits)snprintf(number,sizeof(number),"%s%u.%0*u",v<0?"-":"",mag/s->scale,digits,mag%s->scale);
        else snprintf(number,sizeof(number),"%d",v);
        text=number;
    }
    if(lv_obj_is_hidden(b))lv_obj_set_hidden(b,false);
    lv_label_set_text(b,tc_bind(b,text,TC_LABEL,slider_message_changed,s));
    lv_obj_update_layout(b);
    slider_place_label(s);
}
static void slider_reply(const uint32_t *msg,const char *text){
    slider_t *s=active_slider();
    if(!s || !s->drag || !s->waiting || s->el-tree!=msg[1] ||
       s->request!=msg[2] || (uint32_t)s->feedback!=msg[3] || !s->bubble)return;
    slider_caption(s,text);
}
static void slider_linear_anchor(slider_t *s,int32_t v,const lv_area_t *a,bool hor,bool reverse){
    lv_obj_t *o=s->el->obj;
    int span=hor?a->x2-a->x1:a->y2-a->y1;
    int pos=(int)((int64_t)(v-s->min)*span/(s->max-s->min));
    if(reverse)pos=span-pos;
    lv_point_t p={hor?a->x1+pos:(a->x1+a->x2)/2,hor?(a->y1+a->y2)/2:a->y2-pos};
    int up=(hor?lv_obj_get_height(o):lv_obj_get_width(o))/2+lv_obj_get_style_pad_top(o,LV_PART_KNOB);
    int down=(hor?lv_obj_get_height(o):lv_obj_get_width(o))/2+lv_obj_get_style_pad_bottom(o,LV_PART_KNOB);
    if(s->flags&SL_NO_KNOB){
        // Anchor to the filled edge, independent of any saved knob styles.
        if(hor){p.y=a->y1;down=lv_area_get_height(a);}
        else down=0;
        up=0;
    }else if(s->inset>=0){
        lv_area_t box=slider_box(s,hor,slider_visual(s,v));
        p.x=box.x1+lv_area_get_width(&box)/2;
        p.y=box.y1;
        up=0;down=lv_area_get_height(&box);
    }
    s->lower=(lv_point_t){p.x,p.y+down};
    p.y-=up;
    s->anchor=p;
}
static void slider_feedback(slider_t *s,int32_t v,const lv_area_t *a,bool hor,bool reverse){
    if(!(s->flags&SL_BUBBLE))return;
    lv_obj_t *o=s->el->obj,*b=slider_bubble(s);
    bool opening=!s->bubble_open,changed=opening || s->feedback!=v;
    if(opening){
        s->bubble_open=true;
        s->bubble_size=(lv_point_t){0};
        lv_obj_move_foreground(b);
        lv_obj_set_state(b,LV_STATE_PRESSED,true);
        lv_obj_set_state(b,LV_STATE_FOCUSED,lv_obj_has_state(o,LV_STATE_FOCUSED));
        lv_obj_set_state(b,LV_STATE_HOVERED,lv_obj_has_state(o,LV_STATE_HOVERED));
    }else if(!changed && s->inset<0 && !slider_circular(s))return;
    if(slider_circular(s))slider_arc_anchor(s);
    else slider_linear_anchor(s,v,a,hor,reverse);
    if(changed){
        s->feedback=v;
        if((s->flags&SL_TEMPLATE) && action_fd>=0){
            s->request=++bubble_sequence;
            uint32_t packet[]={SL_BUBBLE_OP,(unsigned)(s->el-tree),s->request,SL_DRAG,(uint32_t)s->origin,(uint32_t)v};
            if(send(action_fd,packet,sizeof(packet),MSG_DONTWAIT|MSG_NOSIGNAL)==sizeof(packet)){
                if(!s->waiting)s->reply_due=lv_tick_get()+150;
                s->waiting=true;
                if(!lv_obj_is_hidden(b))slider_place_label(s);
                return;
            }
        }
        if(opening || !s->caption){slider_caption(s,s->caption);return;}
    }
    if(!lv_obj_is_hidden(b))slider_place_label(s);
}
static void slider_cancel(slider_t *s){
    s->bubble_open=s->waiting=false;
    if(s->bubble)lv_obj_set_hidden(s->bubble,true);
    touch_forget(s->el);
    bool drag=s->drag;
    s->drag=false;
    lv_obj_set_pressed(s->el->obj,false);
    if(s->writable && !slider_circular(s)){
        bool hor=slider_horizontal(s);
        lv_obj_set_scroll_chain_hor(s->el->obj,!hor);
        lv_obj_set_scroll_chain_ver(s->el->obj,hor);
    }
    if(drag && s->shown)slider_target(s,s->pending?s->desired:s->confirmed,lv_tick_get(),false);
}
static void slider_hide(unsigned id){
    sm_cancel(tree[id].obj,false);
    swipe_hidden(id);
    slider_t *s=tree[id].slider;
    s->shown=false;
    value_stop(&s->motion);
    slider_cancel(s);
}
static bool slider_send(slider_t *s,unsigned phase,int32_t value){
    if(action_fd<0)return false;
    uint32_t msg[]={28,(unsigned)(s->el-tree),++event_sequence,phase,(uint32_t)s->origin,(uint32_t)value};
    if(send(action_fd,msg,sizeof(msg),MSG_NOSIGNAL|MSG_DONTWAIT)!=(ssize_t)sizeof(msg)){
        fprintf(stderr,"SLIDER send failed %d\n",errno);
        return false;
    }
    last_hold=phase==SL_HOLD?lv_tick_get():0;
    if(phase!=SL_DRAG){sent_at=lv_tick_get();awaiting_ui=true;}
    return true;
}
static void slider_expect(slider_t *s,int32_t n,uint32_t now){
    s->desired=n;
    if(!s->pending){s->pending=true;s->next=slider_waiting;slider_waiting=s;}
    s->deadline=now+s->timeout;
}
static void slider_commit(slider_t *s,int32_t n,uint32_t now,bool release){
    if(!release && (!(s->flags&SL_LIVE) || (s->sent && now-s->last_write<(unsigned)s->rate)))return;
    if(s->sent && s->last_sent==n){
        // Feedback may have changed again while the finger was down.
        if(release && s->bound && (s->pending || s->confirmed!=n))slider_expect(s,n,now);
        return;
    }
    if((s->flags&SL_ACTION) && !slider_send(s,release?SL_RELEASE:SL_DRAG,n)){
        if(release)slider_target(s,s->pending?s->desired:s->confirmed,now,false);
        return;
    }
    s->last_sent=n;s->sent=true;s->last_write=now;
    if(!s->bound){s->confirmed=n;s->valid=true;return;}
    slider_expect(s,n,now);
}
// Confirmation deadlines share the input wake-up, without keeping rendering active.
static uint32_t slider_poll(uint32_t now,uint32_t wait){
    for(slider_t *s=slider_waiting,*next;s;s=next){
        next=s->next;
        int32_t left=(int32_t)(s->deadline-now);
        if(left>0){wait=LV_MIN(wait,(uint32_t)left);continue;}
        slider_unwait(s);
        if(s->shown && !s->drag)slider_target(s,s->confirmed,now,false);
    }
    slider_t *s=active_slider();
    if(s && s->waiting && s->bubble){
        int32_t left=(int32_t)(s->reply_due-now);
        if(left<=0)slider_caption(s,NULL);
        else wait=LV_MIN(wait,(uint32_t)left);
    }
    return wait;
}
// The manager owns timing, pointer identity and direction. This adapter
// handles only slider-specific state and conversion into a track value.
static int32_t slider_linear_value(slider_t *s,lv_point_t pt,slider_path_t pressed,bool release){
    lv_obj_t *o=s->el->obj;
    bool hor=slider_horizontal(s);
    lv_area_t area;lv_obj_get_coords(o,&area);
    area.x1+=lv_obj_get_style_pad_left(o,0);
    area.x2-=lv_obj_get_style_pad_right(o,0);
    area.y1+=lv_obj_get_style_pad_top(o,0);
    area.y2-=lv_obj_get_style_pad_bottom(o,0);
    if(s->inset>=0){
        slider_path_t path=release?pressed:slider_path(s,hor);
        lv_obj_get_coords(o,&area);
        if(path.travel>0){
            if(hor){
                area.x1=path.box.x1+lv_area_get_width(&path.box)/2;
                area.x2=area.x1+path.travel;
            }else{
                area.y1=path.box.y1+lv_area_get_height(&path.box)/2;
                area.y2=area.y1+path.travel;
            }
        }
    }
    int len=hor?area.x2-area.x1:area.y2-area.y1;
    if(len<=0){slider_cancel(s);return s->origin;}
    int pos=LV_CLAMP(0,hor?pt.x-area.x1:area.y2-pt.y,len);
    bool reverse=!!(s->flags&SL_REVERSE) != (hor && lv_obj_get_style_base_dir(o,0)==LV_BASE_DIR_RTL);
    if(reverse)pos=len-pos;
    int32_t v=slider_snap(s,(int32_t)(s->min+((int64_t)pos*(s->max-s->min)+len/2)/len));
    lv_slider_set_value(o,slider_visual(s,v),LV_ANIM_OFF);
    if(!release)slider_feedback(s,v,&area,hor,reverse);
    return v;
}
static void slider_drag(slider_t *s,lv_point_t pt,slider_path_t pressed,uint32_t now,bool release){
    if(!s->drag){
        s->drag=true;
        lv_obj_set_scroll_chain(s->el->obj,false);
        value_stop(&s->motion);
    }
    int32_t v;
    if(slider_circular(s)){
        v=slider_arc_value(s,pt);
        slider_set_visual(s,slider_visual(s,v));
        if(!release)slider_feedback(s,v,NULL,false,false);
    }else{
        v=slider_linear_value(s,pt,pressed,release);
        if(!s->drag)return;
    }
    slider_commit(s,v,now,release);
    if(release){s->drag=false;slider_cancel(s);}
}
static void slider_delete(lv_event_t *ev){
    slider_t *s=lv_event_get_user_data(ev);
    touch_forget(s->el);
    value_stop(&s->motion);
    slider_unwait(s);
    if(s->bubble)lv_obj_delete(s->bubble);
    s->el->slider=NULL;
    free(s->caption);
    free(s);
}
static bool slider_read(element_t *e,bool writable){
    int32_t v[20]={0};
    unsigned version=e->opts[0]>>16;
    unsigned words=version==5?20:version>=3?16:version==2?15:13;
    if((version==3||version==4) && !writable)return false;
    if(fread(v,4,words,stdin)!=words || (v[15]<(version>=4?-1:0) || v[15]>4096) || v[1]<=v[0] || (int64_t)v[1]-v[0]>INT32_MAX ||
       v[2]<=0 || v[2]>v[1]-v[0] || (version==5?v[3]!=3:(unsigned)v[3]>2) || (unsigned)v[4]>10000 ||
       (unsigned)v[5]>3 || (unsigned)v[6]>10000 || (unsigned)v[7]>3 || (unsigned)v[8]>86400000 ||
       v[9]<1 || v[9]>600000 || v[10]<1 || v[10]>60000 || (unsigned)v[11]>128 ||
       (words>=15 && ((v[13]!=1 && v[13]!=10 && v[13]!=100 && v[13]!=1000) || (unsigned)v[14]>256)) ||
       (unsigned)v[12]>(version>=4?127u:words>=15?31u:15u) || (writable?(v[12]&SL_GROW):(v[12]&(SL_LIVE|SL_ACTION|SL_BUBBLE|SL_TEMPLATE))))return false;
    if(version==5 && (v[15]!=-1 || (unsigned)v[16]>=360 || v[17]<1 || v[17]>360 ||
       v[18]<1 || v[18]>4096 || (unsigned)v[19]>1))return false;
    slider_t *s=e->slider=calloc(1,sizeof(*s));
    if(!s)return false;
    if(version>=4){
        char text[1025];
        if(!string(text,sizeof(text)) || ((v[12]&SL_TEMPLATE) && text[0])){free(s);e->slider=NULL;return false;}
        if(text[0]){
            s->caption=malloc(strlen(text)+1);
            if(!s->caption){free(s);e->slider=NULL;return false;}
            strcpy(s->caption,text);
        }
    }
    s->inset=version>=3 && !(v[12]&SL_NO_KNOB)?v[15]:-1;
    s->scale=v[13];s->gap=v[14];
    s->el=e;s->writable=writable;s->motion.paint=slider_paint;
    s->min=v[0];s->max=v[1];s->step=v[2];s->axis=v[3];s->duration=v[4];s->ease=v[5];
    s->grow=v[6];s->grow_ease=v[7];s->interval=v[8];s->timeout=v[9];s->rate=v[10];s->extend=v[11];s->flags=v[12];
    s->confirmed=s->min;
    s->arc.start=v[16];s->arc.sweep=v[17];s->arc.width=v[18];
    if(v[19])s->flags|=SL_ROUNDED;
    return true;
}
static void slider_setup(element_t *e){
    slider_t *s=e->slider;
    lv_obj_t *o=e->obj;
    lv_obj_remove_style_all(o);
    s->visual_scale=LV_MIN(256,INT32_MAX/(s->max-s->min));
    if(!slider_circular(s)){
        lv_bar_set_orientation(o,(lv_bar_orientation_t)s->axis);
        int32_t span=slider_visual(s,s->max);
        lv_bar_set_range(o,(s->flags&SL_REVERSE)?span:0,(s->flags&SL_REVERSE)?0:span);
        lv_bar_set_value(o,0,LV_ANIM_OFF);
    }
    lv_obj_set_scrollable(o,false);
    lv_obj_set_clickable(o,s->writable || (e->mask&3));
    lv_obj_set_ext_click_area(o,s->extend);
    lv_obj_set_press_lock(o,true);
    const unsigned parts[]={LV_PART_MAIN,LV_PART_INDICATOR,LV_PART_KNOB};
    const unsigned colors[]={0x64748b,0x247ade,0xffffff};
    bool knob=s->writable && !(s->flags&SL_NO_KNOB);
    if(slider_circular(s))slider_arc_setup(s,colors);
    for(unsigned i=slider_circular(s)?2u:0u;i<(knob?3u:2u);i++){
        lv_obj_set_style_bg_opa(o,LV_OPA_COVER,parts[i]);
        lv_obj_set_style_bg_color(o,lv_color_hex(colors[i]),parts[i]);
        lv_obj_set_style_radius(o,LV_RADIUS_CIRCLE,parts[i]);
    }
    if(knob)lv_obj_set_style_pad_all(o,4,LV_PART_KNOB);
    if(!slider_circular(s) && (s->inset>=0 || (s->flags&SL_NO_KNOB)))lv_obj_add_event_cb(o,slider_draw_custom,LV_EVENT_DRAW_MAIN|LV_EVENT_PREPROCESS,s);
    lv_obj_add_event_cb(o,slider_delete,LV_EVENT_DELETE,s);
}
