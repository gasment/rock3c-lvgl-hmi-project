// Single display-thread owner. LVGL still does hit testing, native scroll,
// focus, button matrix selection and immediate pressed-state painting.
static lv_indev_t *touch_pointer;
static uint64_t pointer_us;
static bool multi_contact;

/* The recognizers only see native reports. Consumers explicitly opt in to
 * painting a subpixel position in their own inverse-transformed space. */
void scene_touch_clock(uint64_t source_us,bool multi){
    pointer_us=source_us;
    multi_contact=multi;
    if(multi){
        touch_rs_cancel(&visual_pointer);
        element_t *e=contact.owner;
        if(e && e->model3d)scene_touch_cancel();
    }
}

bool scene_model_dragging(void){
#ifdef HMI_MODEL_WIDGET
    element_t *e=contact.owner;
    return e && e->model3d && model_dragging(e->model3d);
#else
    return false;
#endif
}

bool scene_touch_pending(void){
    return touch_rs_pending(&visual_pointer) && scene_model_dragging();
}

void scene_touch_frame(uint64_t frame_us){
#ifdef HMI_MODEL_WIDGET
    if(!scene_touch_pending())return;
    element_t *e=contact.owner;
    if(!enabled(e) || !lv_obj_is_visible(e->obj)){scene_touch_cancel();return;}
    float x,y;
    if(touch_rs_sample(&visual_pointer,frame_us,&x,&y)){
        bool reset=visual_pointer.count<2 || frame_us>=pointer_us+24000;
        if(model_sample(e->model3d,x,y,frame_us,reset))visual_pointer.pending=true;
    }
#else
    (void)frame_us;
#endif
}

bool scene_touch_pose(float *yaw,float *pitch,unsigned *draws){
#ifdef HMI_MODEL_WIDGET
    element_t *e=contact.owner;
    return e && e->model3d && model_pose(e->model3d,yaw,pitch,draws);
#else
    (void)yaw;(void)pitch;(void)draws;
    return false;
#endif
}

void scene_touch_cancel(void){
    element_t *e=contact.owner;
    touch_rs_cancel(&visual_pointer);
    contact=(touch_contact_t){0};
    if(!e)return;
#ifdef HMI_MODEL_WIDGET
    if(e->model3d)model_cancel(e->model3d);
#endif
    if(e->roller)roller_cancel(e);
    if(e->slider)slider_cancel(e->slider);
    if(e->matrix)bm_cancel(e->matrix);
    if(e->input && strcmp(e->kind,"input")){
        lv_buttonmatrix_set_selected_button(e->obj,LV_BUTTONMATRIX_BUTTON_NONE);
        if(e==input.kb)input.space=false;
    }
}

static bool touch_same_key(element_t *e){
    return !e->matrix || lv_buttonmatrix_get_selected_button(bm_obj(e->matrix))+1==contact.item;
}

static void touch_dispatch(element_t *e,touch_result_t result){
    if(result==TC_HOLD){
        scene_swipe_cancel();
        contact.phase=TC_HELD;
        if(e->roller)roller_send(e,1,e->roller->selected);
        else if(e->slider)slider_send(e->slider,SL_HOLD,e->slider->origin);
        else send_action(HOLD,e-tree,++event_sequence,contact.item);
    }else if(result==TC_TAP){
        if(e->roller && e->roller->dd){
            if(e->mask&TAP)roller_send(e,0,e->roller->selected);
            dropdown_open(e->roller);
            return;
        }
        if(e->toggle)switch_toggle(e->toggle);
        if(!(contact.mask&TAP))return;
        if(e->slider)slider_send(e->slider,SL_TAP,e->slider->origin);
        else send_action(TAP,e-tree,++event_sequence,contact.item);
    }
}

// Share the existing event-loop deadline. Never create a timer per widget.
static uint32_t touch_tick(uint32_t now,uint32_t wait){
    if(input.kb && !touch_pointer && (touch_pointer=lv_indev_get_next(NULL)))
        lv_indev_add_event_cb(touch_pointer,input_pointer,LV_EVENT_PRESSED,NULL);
    element_t *e=contact.owner;
    if(!e || contact.phase!=TC_PENDING || !contact.hold_ms)return wait;
    if(!enabled(e) || !touch_same_key(e)){
        if(e->matrix)touch_forget(e);
        else scene_touch_cancel();
        return wait;
    }
    uint32_t left=touch_deadline(&contact,now);
    if(left)return LV_MIN(wait,left);
    if(e==input.kb){
        if(input.focus && input.open){
            input.repeating=true;
            contact.start=now;
            contact.hold_ms=e->input->interval;
            lv_textarea_delete_char(input.focus->obj);
            return LV_MIN(wait,contact.hold_ms);
        }
        scene_touch_cancel();
    }else touch_dispatch(e,TC_HOLD);
    return wait;
}

// Native controls keep their class-specific click/value processing, including
// synthetic focus/ready events used by the keyboard and PIN verification.
static void touch_native_event(lv_event_t *ev){
    element_t *e=lv_event_get_user_data(ev);
    lv_event_code_t code=lv_event_get_code(ev);
    if(!e){mask_tap(ev);return;}
    if(lv_event_get_target(ev)!=e->obj)return;
    if(code==LV_EVENT_INDEV_RESET){
        if(contact.owner==e)scene_touch_cancel();
        return;
    }
    // An actionable textarea still receives the normal tap/hold lifecycle.
    // Keep native focus + text changes independent from action completion.
    if((e->mask&3) && !strcmp(e->kind,"input")){
        field_event(ev);
        return;
    }
    if(code==LV_EVENT_PRESSED){
        scene_touch_cancel();
        touch_begin(&contact,e,TC_CLICK,0,0,lv_tick_get(),0);
        if(e!=input.kb)contact.phase=TC_NATIVE;
    }
    if(e==input.kb){
        if(code==LV_EVENT_VALUE_CHANGED || contact.owner==e)keyboard_event(ev);
    }else if(!strcmp(e->kind,"input"))field_event(ev);
    else if(code==LV_EVENT_VALUE_CHANGED)pad_event(ev);
    if(code==LV_EVENT_RELEASED || code==LV_EVENT_PRESS_LOST || code==LV_EVENT_SCROLL_BEGIN)
        touch_forget(e);
}

static void touch_native_bind(lv_obj_t *obj,element_t *e){
    lv_obj_add_event_cb(obj,touch_native_event,e?LV_EVENT_ALL:LV_EVENT_SHORT_CLICKED,e);
}

static void touch_scroll(lv_event_t *ev){
    element_t *e=lv_event_get_user_data(ev);
    if(lv_event_get_target(ev)!=e->obj)return;
    if(swipe.candidates && swipe_inside(e-tree))scene_swipe_cancel();
    // A scrollable ancestor can claim the drag after a child has armed
    // its hold. Ignore unrelated scrolling in other branches.
    element_t *owner=contact.owner;
    for(element_t *p=owner;p;p=p->parent?tree+p->parent:NULL){
        if(p==e){scene_touch_cancel();break;}
    }
    if(e->matrix && owner!=e)bm_cancel(e->matrix);
}

static void touch_event(lv_event_t *ev){
    element_t *e=lv_event_get_user_data(ev);
    lv_event_code_t code=lv_event_get_code(ev);
    slider_t *s=e->slider;
    // A matrix's own delete callback may already have freed its adapter.
    lv_obj_t *obj=lv_event_get_current_target(ev);
    if(lv_event_get_target(ev)!=obj)return;
    if(code==LV_EVENT_DELETE){touch_forget(e);return;}
    if(code==LV_EVENT_INDEV_RESET){
        if(contact.owner==e)scene_touch_cancel();
        return;
    }
    if(e->matrix && code==LV_EVENT_VALUE_CHANGED && enabled(e)){
        uint32_t *key=lv_event_get_param(ev),hold;
        if(key && bm_action(e->matrix,*key,&hold)==4){
            scene_swipe_cancel();
            send_action(14,e-tree,++event_sequence,*key+1);
        }
        return;
    }
    bool release=code==LV_EVENT_RELEASED;
    if(e->roller && e->roller->dd && (release || code==LV_EVENT_DEFOCUSED || code==LV_EVENT_LEAVE)){
        // Native release and defocus change visibility outside the gesture arbiter.
        lv_event_stop_processing(ev);
        if(lv_obj_event_base(&lv_dropdown_class,ev)!=LV_RESULT_OK)return;
    }
    if(!release && code!=LV_EVENT_PRESSED && code!=LV_EVENT_PRESSING &&
       code!=LV_EVENT_PRESS_LOST && code!=LV_EVENT_SCROLL_BEGIN)return;
    // Capture geometry before base release removes PRESSED. Suppress the
    // native slider's jump-on-tap while retaining LVGL base class feedback.
    slider_path_t path={0};
    if(s){
        if(release && s->inset>=0)path=slider_path(s,slider_horizontal(s));
        if((s->writable || slider_circular(s)) && code!=LV_EVENT_PRESSED){
            lv_event_stop_processing(ev);
            if(lv_obj_event_base(slider_circular(s)?&lv_arc_class:&lv_slider_class,ev)!=LV_RESULT_OK)return;
        }
    }
    if(code==LV_EVENT_PRESS_LOST || code==LV_EVENT_SCROLL_BEGIN){
        if(e->matrix){
            touch_forget(e);
            bm_cancel(e->matrix);
            bm_release(e->matrix,0);
        }else if(contact.owner==e)scene_touch_cancel();
        return;
    }
    lv_indev_t *dev=lv_indev_active();
    bool pointer=dev && lv_indev_get_type(dev)==LV_INDEV_TYPE_POINTER;
    lv_point_t pt={0};
    if(pointer)lv_indev_get_point(dev,&pt);
#ifdef HMI_MODEL_WIDGET
    if(e->model3d){
        if(!pointer || multi_contact || !enabled(e) || lv_indev_get_scroll_obj(dev)){
            if(contact.owner==e)scene_touch_cancel();
            return;
        }
        lv_obj_transform_point(obj,&pt,LV_OBJ_POINT_TRANSFORM_FLAG_INVERSE_RECURSIVE);
        if(code==LV_EVENT_PRESSED){
            scene_touch_cancel();
            touch_begin(&contact,e,TC_CIRCULAR,pt.x,pt.y,lv_tick_get(),0);
            if(pointer_us)touch_rs_begin(&visual_pointer,pointer_us,pt.x,pt.y);
        }
        if(contact.owner==e){
            if(code==LV_EVENT_PRESSING && pointer_us){
                /* Event mode repeats PRESSING for long-press detection.
                 * It carries no new SYN_REPORT or new visual position. */
                if(visual_pointer.count && pointer_us<=visual_pointer.points[0].us)return;
                touch_rs_push(&visual_pointer,pointer_us,pt.x,pt.y);
            }
            unsigned key=model_touch(e->model3d,code,pt,pointer_us!=0);
            if(release)touch_forget(e);
            if(key)send_action(TAP,e-tree,++event_sequence,key);
        }
        return;
    }
#endif
    if(s && pointer)lv_obj_transform_point(obj,&pt,LV_OBJ_POINT_TRANSFORM_FLAG_INVERSE_RECURSIVE);
    uint32_t now=lv_tick_get();
    if(code==LV_EVENT_PRESSED){
        if(!enabled(e) || ((s||e->matrix) && !pointer) || (e->roller && !e->roller->count))return;
        scene_touch_cancel();
        uint32_t item=0,mask=e->mask,hold=e->hold_ms;
        touch_axis_t axis=TC_CLICK;
        if(e->matrix){
            unsigned key=lv_buttonmatrix_get_selected_button(obj);
            item=key+1;
            mask=bm_action(e->matrix,key,&hold);
            if(swipe.candidates && swipe.id==(unsigned)(e-tree))swipe.item=item;
        }
        if(s){
            if(s->writable)scene_swipe_cancel();
            axis=!s->writable?TC_READONLY:slider_circular(s)?TC_CIRCULAR:slider_horizontal(s)?TC_HORIZONTAL:TC_VERTICAL;
            s->sent=false;
            s->origin=s->pending?s->desired:s->confirmed;
            if(axis==TC_CIRCULAR)slider_arc_begin(s,pt);
        }
        touch_begin(&contact,e,axis,pt.x,pt.y,now,(mask&HOLD)?hold:0);
        contact.item=item;
        contact.mask=mask;
        if(e->matrix && mask==4)contact.phase=TC_NATIVE;
        return;
    }
    unsigned tapped=0;
    if(contact.owner==e){
        if(!enabled(e) || (s&&!pointer) || (pointer && lv_indev_get_scroll_obj(dev))){
            scene_touch_cancel();
        }else if(!touch_same_key(e)){
            touch_forget(e);
        }else{
            touch_result_t r=touch_step(&contact,pt.x,pt.y,now,release);
            if(release && e->matrix && (r==TC_TAP || (contact.phase==TC_NATIVE && contact.mask==4)))
                tapped=contact.item;
            if(r==TC_START || r==TC_UPDATE || r==TC_END){
                slider_drag(s,pt,path,now,release);
            }else{
                touch_dispatch(e,r);
                if(!release && r==TC_CANCEL && e->matrix){
                    // Disarm only the action. LVGL can still commit a check
                    // on this key, or cancel it if the viewport starts scrolling.
                    contact.phase=TC_NATIVE;
                }else if(release || r==TC_CANCEL){
                    if(s)slider_cancel(s);
                    else touch_forget(e);
                }
            }
        }
    }
    // Preserve the before/after key snapshot ordering even for keys without actions.
    if(release && e->matrix)bm_release(e->matrix,tapped);
}

static void touch_bind(element_t *e){
    if(e->model3d){
        lv_obj_add_event_cb(e->obj,touch_event,LV_EVENT_ALL,e);
        return;
    }
    if(e->roller){
        if(!e->roller->dd)roller_bind(e);
        else lv_obj_add_event_cb(e->obj,touch_event,LV_EVENT_ALL|LV_EVENT_PREPROCESS,e);
        return;
    }
    if((e->matrix && bm_scroll(e->matrix)) ||
       (!strcmp(e->kind,"box") && lv_obj_is_scrollable(e->obj)))
        lv_obj_add_event_cb(e->obj,touch_scroll,LV_EVENT_SCROLL_BEGIN,e);
    if(e->input)touch_native_bind(e->obj,e);
    if(e->slider){
        const lv_event_code_t events[]={LV_EVENT_PRESSED,LV_EVENT_PRESSING,LV_EVENT_RELEASED,
                                        LV_EVENT_PRESS_LOST,LV_EVENT_INDEV_RESET};
        for(unsigned i=0;i<sizeof(events)/sizeof(events[0]);i++)
            lv_obj_add_event_cb(e->obj,touch_event,events[i]|LV_EVENT_PREPROCESS,e);
    }else if(e->matrix){
        lv_obj_add_event_cb(bm_obj(e->matrix),touch_event,LV_EVENT_ALL,e);
    }else if(e->toggle || (e->mask&3)){
        lv_obj_set_clickable(e->obj,true);
        lv_obj_add_event_cb(e->obj,touch_event,LV_EVENT_ALL,e);
    }
}
