// Native labels draw from their content origin. Translate block alignment
// into vertical padding without moving the object or its hit area.
typedef struct {
    int32_t authored_top, authored_bottom;
    bool updating;
} label_align_t;

static void label_align_update(lv_obj_t *o,label_align_t *a){
    if(!a || a->updating)return;
    a->updating=true;
    int32_t top=lv_obj_get_style_pad_top(o,0);
    int32_t bottom=lv_obj_get_style_pad_bottom(o,0);
    int32_t wanted=a->authored_top, lower=a->authored_bottom;
    lv_flex_align_t align=lv_obj_get_style_flex_track_place(o,0);
    if((align==LV_FLEX_ALIGN_CENTER || align==LV_FLEX_ALIGN_END) &&
       lv_obj_get_style_height(o,0)!=LV_SIZE_CONTENT && lv_obj_get_width(o)>0){
        int32_t height=lv_obj_get_height(o)-lv_obj_get_style_space_top(o,0)
                       -lv_obj_get_style_space_bottom(o,0)+top-a->authored_top+bottom-a->authored_bottom;
        int32_t text=lv_obj_get_self_height(o);
        int32_t extra=height-text;
        if(extra>0)wanted+=align==LV_FLEX_ALIGN_CENTER ? (extra+1)/2 : extra;
        else if(extra<0 && align==LV_FLEX_ALIGN_CENTER && height>0 &&
                text==lv_font_get_line_height(lv_obj_get_style_text_font(o,0))){
            // A single line can have leading outside a short box. Distribute
            // both edges so LVGL still sees a full line, even in scroll mode.
            // Keep overflowing multi-line content anchored at the first line.
            wanted+=extra/2;
            lower+=extra-extra/2;
        }
    }
    if(wanted!=top)lv_obj_set_style_pad_top(o,wanted,0);
    if(lower!=bottom)lv_obj_set_style_pad_bottom(o,lower,0);
    a->updating=false;
}

static void label_align_event(lv_event_t *ev){
    label_align_t *a=lv_event_get_user_data(ev);
    if(lv_event_get_code(ev)==LV_EVENT_DELETE){
        free(a);
        return;
    }
    label_align_update(lv_event_get_current_target(ev),a);
}

static label_align_t *label_align_attach(lv_obj_t *o){
    label_align_t *a=calloc(1,sizeof(*a));
    if(!a)return NULL;
    a->authored_top=lv_obj_get_style_pad_top(o,0);
    a->authored_bottom=lv_obj_get_style_pad_bottom(o,0);
    lv_obj_add_event_cb(o,label_align_event,LV_EVENT_DELETE,a);
    lv_obj_add_event_cb(o,label_align_event,LV_EVENT_SIZE_CHANGED,a);
    lv_obj_add_event_cb(o,label_align_event,LV_EVENT_STYLE_CHANGED,a);
    label_align_update(o,a);
    return a;
}
