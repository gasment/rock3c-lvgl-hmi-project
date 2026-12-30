// Optimistic checked state lives on the UI thread. Only pending, bound
// switches have a timer. A deadline never blocks the input or render loop.
typedef struct {
    lv_obj_t *obj;
    lv_timer_t *timer;
    uint32_t timeout;
    bool bound, confirmed, desired;
} switch_state_t;

static void switch_expire(lv_timer_t *timer){
    switch_state_t *s=lv_timer_get_user_data(timer);
    s->timer=NULL;
    lv_obj_set_checked(s->obj,s->confirmed);
}

static void switch_cancel(switch_state_t *s){
    if(s->timer)lv_timer_delete(s->timer);
    s->timer=NULL;
}

static void switch_delete(lv_event_t *ev){
    switch_state_t *s=lv_event_get_user_data(ev);
    switch_cancel(s);
    free(s);
}

static switch_state_t *switch_init(lv_obj_t *o){
    switch_state_t *s=calloc(1,sizeof(*s));
    if(!s)return NULL;
    s->obj=o;
    s->timeout=3000;
    lv_obj_add_event_cb(o,switch_delete,LV_EVENT_DELETE,s);
    // The common tap/hold recognizer owns toggles, including cancelled drags.
    lv_obj_set_checkable(o,false);
    lv_obj_remove_style_all(o);
    lv_obj_set_style_anim_duration(o,180,0);
    lv_obj_set_style_bg_opa(o,LV_OPA_COVER,LV_PART_INDICATOR);
    lv_obj_set_style_bg_color(o,lv_color_hex(0x64748b),LV_PART_INDICATOR);
    lv_obj_set_style_bg_color(o,lv_color_hex(0x14b8a6),LV_PART_INDICATOR|LV_STATE_CHECKED);
    lv_obj_set_style_radius(o,LV_RADIUS_CIRCLE,LV_PART_INDICATOR);
    lv_obj_set_style_radius(o,LV_RADIUS_CIRCLE,LV_PART_KNOB);
    lv_obj_set_style_bg_opa(o,LV_OPA_COVER,LV_PART_KNOB);
    lv_obj_set_style_bg_color(o,lv_color_white(),LV_PART_KNOB);
    lv_obj_set_style_pad_all(o,-4,LV_PART_KNOB);
    return s;
}

static void switch_confirm(switch_state_t *s,bool checked){
    s->confirmed=checked;
    if(s->timer && s->desired!=checked)return;
    switch_cancel(s);
    lv_obj_set_checked(s->obj,checked);
}

static void switch_toggle(switch_state_t *s){
    s->desired=!(lv_obj_get_state(s->obj)&LV_STATE_CHECKED);
    if(s->bound){
        if(s->timer)lv_timer_reset(s->timer);
        else {
            s->timer=lv_timer_create(switch_expire,s->timeout,s);
            if(!s->timer)return;
            lv_timer_set_repeat_count(s->timer,1);
        }
    }
    lv_obj_set_checked(s->obj,s->desired);
}
