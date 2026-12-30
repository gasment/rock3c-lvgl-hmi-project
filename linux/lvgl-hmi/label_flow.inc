// Native label animations belong to the label itself. Check visibility after
// layout and ancestor scrolling, without a separate polling timer.
static void label_flow_visibility(lv_event_t *ev) {
    element_t *e=lv_event_get_user_data(ev);
    lv_anim_t *a=lv_anim_get(e->obj,NULL);
    if(!a)return;
    bool visible=lv_obj_is_visible(e->obj);
    if(visible && lv_anim_is_paused(a))lv_anim_resume(a);
    else if(!visible && !lv_anim_is_paused(a))lv_anim_pause(a);
}

static void label_watch_scroll(element_t *e,bool watch) {
    if(e->watching_scroll==watch)return;
    lv_display_t *display=lv_obj_get_display(e->obj);
    if(watch)lv_display_add_event_cb(display,label_flow_visibility,LV_EVENT_REFR_READY,e);
    else lv_display_remove_event_cb_with_user_data(display,label_flow_visibility,e);
    e->watching_scroll=watch;
}

// CSS overrides the legacy field independent of static/dynamic route order.
static void label_flow_update(element_t *e) {
    if(e->updating_text)return;
    e->updating_text=true;
    lv_obj_t *o=e->obj;
    int space=hmi_text_flow(o,0), overflow=hmi_text_flow(o,1);
    int mode=text_mode(space,overflow,hmi_text_flow(o,2),e->legacy_mode);
    static const lv_label_long_mode_t modes[]={LV_LABEL_LONG_MODE_WRAP,LV_LABEL_LONG_MODE_DOTS,
        LV_LABEL_LONG_MODE_SCROLL,LV_LABEL_LONG_MODE_SCROLL_CIRCULAR,LV_LABEL_LONG_MODE_CLIP};
    if(lv_label_get_long_mode(o)!=modes[mode])lv_label_set_long_mode(o,modes[mode]);
    label_watch_scroll(e,mode==FLOW_SCROLL || mode==FLOW_LOOP);
    const char *text=e->full_text;
    char *shortened=NULL;
    // Native DOTS uses all available lines. CSS ellipsis must also work in
    // a tall single-line field without changing its box or losing source text.
    int width=lv_obj_get_content_width(o);
    if(text && overflow==2 && width>0 && lv_obj_get_style_width(o,0)!=LV_SIZE_CONTENT) {
        lv_text_attributes_t attr={.letter_space=lv_obj_get_style_text_letter_space(o,0)};
        shortened=malloc(strlen(text)+4);
        if(shortened && text_ellipsis(shortened,text,width,lv_obj_get_style_text_font(o,0),attr))text=shortened;
    }
    if(text && strcmp(lv_label_get_text(o),text))lv_label_set_text(o,text);
    free(shortened);
    label_align_update(o,e->label_align);
    e->updating_text=false;
}

static void label_flow_event(lv_event_t *ev) {
    element_t *e=lv_event_get_user_data(ev);
    if(lv_event_get_code(ev)==LV_EVENT_DELETE){
        label_watch_scroll(e,false);
        free(e->full_text);
        e->full_text=NULL;
    }
    else label_flow_update(e);
}

static void label_flow_attach(element_t *e) {
    e->flow=true;
    const char *text=lv_label_get_text(e->obj);
    if(text) {
        e->full_text=malloc(strlen(text)+1);
        if(e->full_text)strcpy(e->full_text,text);
    }
    lv_obj_add_event_cb(e->obj,label_flow_event,LV_EVENT_STATE_CHANGED,e);
    lv_obj_add_event_cb(e->obj,label_flow_event,LV_EVENT_STYLE_CHANGED,e);
    lv_obj_add_event_cb(e->obj,label_flow_event,LV_EVENT_SIZE_CHANGED,e);
    lv_obj_add_event_cb(e->obj,label_flow_event,LV_EVENT_DELETE,e);
}
