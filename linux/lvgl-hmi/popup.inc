// One scene-wide backdrop. It is a sibling, never part of the popup's
// transformed/scrollable content. Only the current modal owns input.
enum { POPUP_ROOT=16, MASK_CLOSE=15, DISMISS_ON_MASK=1<<9 };
static lv_obj_t *backdrop;
static unsigned backdrop_owner;
static bool mask_full, mask_dirty, mask_overlap;

#include "motion.h"
#include "backdrop_cache.h"

enum { MASK_FADE_MS=120 };
typedef struct { int32_t r,g,b,alpha,blur; } mask_style_t;
typedef struct {
    mask_style_t from,to,value;
    uint32_t start,duration;
    bool running,leaving;
} mask_fade_t;
static mask_fade_t mask_fade;

// LVGL align subtracts half of the measured size for us, including after a
// content resize. Keep translation free for the visibility scheduler.
static void popup_position(element_t *e,bool y,int32_t value,bool centered) {
    popup_spec_t *p=e->popup;
    lv_obj_t *obj=e->obj;
    bool *axis=y?&p->center_y:&p->center_x;
    if(*axis!=centered) {
        *axis=centered;
        lv_obj_set_align(obj,p->center_x?(p->center_y?LV_ALIGN_CENTER:LV_ALIGN_TOP_MID):
                             (p->center_y?LV_ALIGN_LEFT_MID:LV_ALIGN_TOP_LEFT));
    }
    if(!centered)return; // The normal style route already wrote the pixel value.
    lv_obj_t *host=lv_obj_get_parent(obj);
    int32_t extent=y?lv_obj_get_content_height(host):lv_obj_get_content_width(host);
    int32_t delta=lv_pct_to_px(value,extent)-extent/2;
    if(y)lv_obj_set_y(obj,delta);
    else lv_obj_set_x(obj,delta);
    if(e==tree+backdrop_owner)mask_dirty=true;
}

static void mask_tap(lv_event_t *ev) {
    if(lv_event_get_target(ev)!=backdrop || !popup_id || popup_id!=backdrop_owner || lv_obj_is_hidden(backdrop))return;
    element_t *e=&tree[popup_id];
    if(!e->popup || mask_full || !(e->popup->flags&DISMISS_ON_MASK) || vis_phase(visibility,popup_id)!=VIS_SHOWN)return;
    send_action(MASK_CLOSE,popup_id,++event_sequence,0);
}

static void mask_measure(element_t *e) {
    lv_obj_t *o=e->obj,*host=lv_obj_get_parent(o);
    lv_obj_update_layout(o);
    int32_t x=lv_obj_get_x(o)-sm_pixels(lv_obj_get_style_translate_x(o,0),lv_obj_get_width(o));
    int32_t y=lv_obj_get_y(o)-sm_pixels(lv_obj_get_style_translate_y(o,0),lv_obj_get_height(o));
    mask_full=x<=0 && y<=0 && x+lv_obj_get_width(o)>=lv_obj_get_width(host) &&
              y+lv_obj_get_height(o)>=lv_obj_get_height(host);
    mask_dirty=false;
}

static void mask_geometry(lv_event_t *ev) {
    if(backdrop_owner && lv_event_get_user_data(ev)==tree+backdrop_owner)mask_dirty=true;
}

static void mask_paint(mask_style_t v) {
    mask_style_t old=mask_fade.value;
    if(old.r!=v.r || old.g!=v.g || old.b!=v.b)
        lv_obj_set_style_bg_color(backdrop,lv_color_make(v.r,v.g,v.b),0);
    if(old.alpha!=v.alpha)lv_obj_set_style_bg_opa(backdrop,v.alpha,0);
    if(old.blur!=v.blur) {
        hmi_backdrop_set(v.blur ? backdrop : NULL);
        lv_obj_set_style_blur_radius(backdrop,v.blur,0);
    }
    mask_fade.value=v;
}

static void mask_sample(uint32_t now) {
    mask_fade_t *f=&mask_fade;
    if(!f->running)return;
    uint32_t elapsed=now-f->start;
    if((int32_t)elapsed<0)return;
    if(elapsed>=f->duration){
        f->running=false;
        mask_paint(f->to);
        return;
    }
    int32_t p=motion_curve(elapsed*256/f->duration,3);
#define MIX(k) ((f->from.k*(256-p)+f->to.k*p+128)/256)
    mask_paint((mask_style_t){MIX(r),MIX(g),MIX(b),MIX(alpha),MIX(blur)});
#undef MIX
}

static uint32_t mask_transition(element_t *e,bool leaving,uint32_t now) {
    mask_fade_t *f=&mask_fade;
    mask_sample(now);
    popup_spec_t *p=e->popup;
    bool clear=leaving || mask_full;
    mask_style_t v={(p->rgba>>16)&255,(p->rgba>>8)&255,p->rgba&255,
                    clear?0:p->rgba>>24,clear?0:p->flags&511};
    mask_style_t old=f->value;
    if(!old.alpha){old.r=v.r;old.g=v.g;old.b=v.b;}
    if(!v.alpha){v.r=old.r;v.g=old.g;v.b=old.b;}
    bool same=v.alpha==old.alpha && v.blur==old.blur && v.r==old.r && v.g==old.g && v.b==old.b;
    f->leaving=leaving;
    f->from=old;
    f->to=v;
    f->start=now;
    f->duration=same || mask_full?0:MASK_FADE_MS;
    f->running=f->duration!=0;
    if(!f->running)mask_paint(v);
    return f->duration;
}

static uint32_t mask_enter(unsigned id,uint32_t now) {
    element_t *e=&tree[id];
    mask_overlap=vis_active(visibility)>0;
    hmi_backdrop_set(mask_fade.value.blur ? backdrop : NULL);
    backdrop_owner=id;
    scene_touch_cancel();
    lv_obj_move_to_index(backdrop,-1);
    lv_obj_move_to_index(e->obj,-1);
    mask_measure(e);
    lv_obj_set_hidden(backdrop,false);
    return mask_transition(e,false,now);
}

static void mask_sync(uint32_t now) {
    if(!backdrop_owner)return;
    element_t *e=&tree[backdrop_owner];
    vis_phase_t phase=vis_phase(visibility,backdrop_owner);
    if(phase==VIS_HIDDEN){
        if(!mask_fade.leaving)mask_transition(e,true,now);
    }else if(mask_dirty){
        bool was_full=mask_full;
        mask_measure(e);
        if(was_full!=mask_full)mask_transition(e,false,now);
    }
    mask_sample(now);
    // A replaced dialog exits below the new mask. Rebuild while it moves
    // and once more when it disappears. Never retain it in the background.
    if(mask_overlap) {
        if(mask_fade.value.blur)hmi_backdrop_set(backdrop);
        mask_overlap=false;
        for(unsigned i=1;i<=node_count;i++) {
            if(i!=backdrop_owner && (tree[i].mask&8) && vis_phase(visibility,i)==VIS_EXIT) {
                mask_overlap=true;
                break;
            }
        }
    }
    bool done=phase==VIS_HIDDEN && !mask_fade.running;
    bool hide=done || (mask_full && phase==VIS_SHOWN);
    if(lv_obj_is_hidden(backdrop)!=hide)lv_obj_set_hidden(backdrop,hide);
    if(done)backdrop_owner=0;
}

static void mask_legacy(unsigned id) {
    if(backdrop){
        mask_fade.running=false;
        mask_paint((mask_style_t){0});
        lv_obj_set_hidden(backdrop,true);
    }
    backdrop_owner=0;
    lv_obj_move_to_index(tree[id].obj,-1);
}

static bool mask_attach(element_t *e) {
    if(!backdrop) {
        backdrop=lv_obj_create(lv_obj_get_parent(e->obj));
        if(!backdrop)return false;
        lv_obj_remove_style_all(backdrop);
        // Match the initial tween value. A style-less LVGL object defaults to white.
        lv_obj_set_style_bg_color(backdrop,lv_color_black(),0);
        lv_obj_set_style_bg_opa(backdrop,LV_OPA_TRANSP,0);
        lv_obj_set_size(backdrop,lv_pct(100),lv_pct(100));
        lv_obj_set_scrollable(backdrop,false);
        lv_obj_set_clickable(backdrop,true);
        lv_obj_set_hidden(backdrop,true);
        lv_obj_set_style_blur_backdrop(backdrop,true,0);
        touch_native_bind(backdrop,NULL);
    }
    lv_obj_set_clickable(e->obj,true);
    lv_obj_add_event_cb(e->obj,mask_geometry,LV_EVENT_SIZE_CHANGED,e);
    return true;
}
