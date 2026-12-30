// The LVGL list, its native label and selection highlight are retained. Only
// presentation and commit are mediated here: stock release always closes,
// even on a rejected tap, and stock positioning clips below a modal layer.
#include "src/widgets/dropdown/lv_dropdown_private.h"

static lv_obj_t *dropdown_shield;

static vis_ctx_t *dropdown_vis(void){
    return dropdown_active?dropdown_active->dd->vis:NULL;
}
static void dropdown_symbol(roller_t *r){
    dropdown_t *d=r->dd;
    lv_obj_t *o=r->el->obj;
    const char *s=d->open?d->opened:d->closed;
    bool custom=s && *(const unsigned char *)s>=0xC0;
    // ASCII strings would be interpreted as image paths. The LVGL builtin
    // arrow is in Montserrat; the user's body font need not include it.
    if(!custom)s=d->open?LV_SYMBOL_UP:LV_SYMBOL_DOWN;
    if(!(d->flags&DD_SYMBOL))s=NULL;
    lv_dropdown_set_symbol(o,s);
    if(!custom)lv_obj_set_style_text_font(o,LV_FONT_DEFAULT,LV_PART_INDICATOR);
#if LV_USE_FREETYPE
    else {
        const lv_font_t *font=resource_font_variant(lv_obj_get_style_text_font(o,0),
            d->symbol_font[0]?d->symbol_font:NULL,d->symbol_size,d->symbol_weight);
        if(font)lv_obj_set_style_text_font(o,font,LV_PART_INDICATOR);
    }
#endif
}
static bool dropdown_font(roller_t *r,const route_t *route,int n,const char *text){
    dropdown_t *d=r->dd;
    if((route->style.selector&LV_PART_ANY)==LV_PART_INDICATOR){
        if(route->op==FONT){
            if(!text || strlen(text)>=sizeof(d->symbol_font))return false;
            strcpy(d->symbol_font,text);
        }else if(route->op==FONT_WEIGHT)d->symbol_weight=n;
        else d->symbol_size=n;
        return true;
    }
    if(route->dropdown_list)return roller_font(r,route,n,text);
#if LV_USE_FREETYPE
    lv_obj_t *o=r->el->obj;
    if(route->op==FONT)return resource_set(o,"font_resource",text,n);
    if(route->op==FONT_WEIGHT)return resource_set(o,"font_weight",NULL,n);
    return resource_font_size(o,n,route->style.selector);
#else
    return true;
#endif
}

static lv_area_t dropdown_anchor(lv_obj_t *o){
    lv_area_t a;
    lv_obj_get_coords(o,&a);
    lv_obj_get_transformed_area(o,&a,LV_OBJ_POINT_TRANSFORM_FLAG_RECURSIVE);
    // LVGL 9.6 transforms the exclusive bottom-right corner.
    a.x2--;
    a.y2--;
    return a;
}
static void dropdown_place(roller_t *r,bool scroll){
    dropdown_t *d=r->dd;
    lv_obj_t *o=r->el->obj,*list=lv_dropdown_get_list(o);
    lv_display_t *display=lv_obj_get_display(o);
    int w=lv_display_get_horizontal_resolution(display),h=lv_display_get_vertical_resolution(display);
    lv_area_t a=d->anchor=dropdown_anchor(o);
    int width=LV_CLAMP(1,d->width?d->width:lv_area_get_width(&a),w);
    int space=lv_obj_get_style_text_line_space(list,0);
    int height=LV_MIN(h,r->step*(int)LV_MIN(r->rows,r->count)+
        lv_obj_get_style_space_top(list,0)+lv_obj_get_style_space_bottom(list,0)-space);
    int x=a.x1,y=a.y1;
    if(d->dir==3)x-=width+d->gap;
    else if(d->dir==4)x=a.x2+1+d->gap;
    else {
        int below=h-a.y2-1-d->gap,above=a.y1-d->gap;
        bool top=d->dir==1 || (!d->dir && below<height && above>below);
        int room=top?above:below;
        if(room>=r->step)height=LV_MIN(height,room);
        y=top?a.y1-d->gap-height:a.y2+1+d->gap;
    }
    lv_obj_set_size(list,width,height);
    lv_obj_set_pos(list,LV_CLAMP(0,x,w-width),LV_CLAMP(0,y,h-height));
    // One line per option. Never wrap a long name into the next hit region.
    lv_obj_t *label=lv_obj_get_child(list,0);
    lv_obj_set_width(label,LV_MAX(1,width-lv_obj_get_style_space_left(list,0)-lv_obj_get_style_space_right(list,0)));
    if(scroll){
        lv_obj_update_layout(list);
        int id=r->selected<r->count?(int)r->selected:0;
        lv_obj_scroll_to_y(list,id*r->step,LV_ANIM_OFF);
    }
}
static bool dropdown_measure(roller_t *r){
    lv_obj_t *o=r->el->obj,*list=lv_dropdown_get_list(o);
    const lv_font_t *font=lv_obj_get_style_text_font(o,0);
#if LV_USE_FREETYPE
    font=resource_font_variant(font,r->font[0]?r->font:NULL,r->size,r->weight);
    if(!font)return false;
#endif
    lv_obj_set_style_text_font(list,font,0);
    lv_obj_set_style_text_font(list,font,LV_PART_SELECTED);
    r->step=LV_MAX((int)r->height,font->line_height);
    int space=r->step-font->line_height;
    lv_obj_set_style_text_line_space(list,space,0);
    lv_obj_set_style_text_line_space(list,space,LV_PART_SELECTED);
    lv_obj_set_style_pad_top(list,r->dd->top+space/2,0);
    lv_obj_set_style_pad_bottom(list,r->dd->bottom+space-space/2,0);
    dropdown_symbol(r);
    if(r->dd->open)dropdown_place(r,true);
    return true;
}
// Native lv_dropdown_close is the only public API clearing the pressed
// option. Clear just that field to keep close_on_select:false and exit fade.
static void dropdown_unpress(roller_t *r){
    lv_dropdown_t *native=(lv_dropdown_t *)r->el->obj;
    native->pr_opt_id=0xffff; // LV_DROPDOWN_PR_NONE (LVGL 9.6)
    lv_obj_invalidate(lv_dropdown_get_list(r->el->obj));
}
static void dropdown_sync(roller_t *r,int target){
    dropdown_t *d=r->dd;
    lv_obj_t *o=r->el->obj;
    bool moved=r->rebuild || r->selected!=(target<0?r->count:(unsigned)target);
    r->selected=target<0?r->count:(unsigned)target;
    if(r->rebuild)dropdown_unpress(r);
    const char *text=target>=0?roller_text(r,r->selected):r->count?d->placeholder:r->empty;
    // Providing explicit text also bypasses LVGL's 128-byte display buffer.
    lv_dropdown_set_text(o,text?text:"");
    lv_dropdown_set_selected_highlight(o,target>=0);
    if(r->count)lv_dropdown_set_selected(o,target>=0?r->selected:0);
    dropdown_symbol(r);
    if(d->open && !r->count)dropdown_close(8);
    else if(d->open && moved)dropdown_place(r,true);
}
static void dropdown_tick(uint32_t now){
    roller_t *r=dropdown_active;
    if(!r)return;
    dropdown_t *d=r->dd;
    if(vis_active(d->vis))vis_tick(d->vis,now);
    if(!d->open && vis_phase(d->vis,1)==VIS_HIDDEN){
        dropdown_active=NULL;
        if(dropdown_shield)lv_obj_set_hidden(dropdown_shield,true);
    }else if(d->open){
        lv_area_t a=dropdown_anchor(r->el->obj);
        if(memcmp(&a,&d->anchor,sizeof(a)))dropdown_place(r,false);
    }
}
static void dropdown_close(unsigned phase){
    roller_t *r=dropdown_active;
    if(!r)return;
    dropdown_t *d=r->dd;
    uint32_t now=lv_tick_get();
    if(d->open){
        d->open=false;
        touch_forget(r->el);
        dropdown_unpress(r);
        lv_obj_set_checked(r->el->obj,false);
        dropdown_symbol(r);
        vis_set(d->vis,1,VIS_ROUTE,false);
        vis_commit(d->vis,now);
        roller_send(r->el,phase,r->selected);
    }
    // Owner hide, disable, page or popup replacement: no orphaned overlay.
    if(phase==8 && vis_active(d->vis))vis_tick(d->vis,now+d->exit_ms);
    dropdown_tick(now);
}
static void dropdown_outside(lv_event_t *ev){
    roller_t *r=dropdown_active;
    lv_indev_t *dev=lv_event_get_indev(ev);
    if(!r || !r->dd->open || !dev)return;
    lv_point_t p;
    lv_indev_get_point(dev,&p);
    lv_area_t a=r->dd->anchor;
    if(p.x>=a.x1 && p.x<=a.x2 && p.y>=a.y1 && p.y<=a.y2){
        if(r->el->mask&TAP)roller_send(r->el,0,r->selected);
        dropdown_close(5);
    }else if(r->dd->flags&DD_OUTSIDE)dropdown_close(7);
}
static void dropdown_open(roller_t *r){
    if(!r->count || dropdown_active)return;
    lv_obj_t *o=r->el->obj,*list=lv_dropdown_get_list(o);
    lv_obj_t *top=lv_display_get_layer_top(lv_obj_get_display(o));
    if(!dropdown_shield){
        dropdown_shield=lv_obj_create(top);
        if(!dropdown_shield)return;
        lv_obj_null_on_delete(&dropdown_shield);
        lv_obj_remove_style_all(dropdown_shield);
        lv_obj_set_size(dropdown_shield,lv_pct(100),lv_pct(100));
        lv_obj_set_scrollable(dropdown_shield,false);
        lv_obj_set_click_focusable(dropdown_shield,false);
        lv_obj_set_press_lock(dropdown_shield,true);
        lv_obj_add_event_cb(dropdown_shield,dropdown_outside,LV_EVENT_CLICKED,NULL);
    }
    if(input.focus)input_focus(NULL,false);
    scene_swipe_cancel();
    lv_obj_set_hidden(dropdown_shield,false);
    lv_obj_move_to_index(dropdown_shield,-1);
    if(lv_obj_get_parent(list)!=top)lv_obj_set_parent(list,top);
    lv_obj_move_to_index(list,-1);
    dropdown_active=r;
    r->dd->open=true;
    lv_obj_set_checked(o,true);
    dropdown_symbol(r);
    lv_obj_update_layout(o);
    vis_set(r->dd->vis,1,VIS_ROUTE,true);
    vis_commit(r->dd->vis,lv_tick_get());
    dropdown_place(r,true);
    roller_send(r->el,4,r->selected);
}
static unsigned dropdown_row(roller_t *r,lv_point_t p){
    lv_obj_t *list=lv_dropdown_get_list(r->el->obj);
    lv_area_t a,label;
    lv_obj_get_content_coords(list,&a);
    lv_obj_get_coords(lv_obj_get_child(list,0),&label);
    int y=p.y-label.y1+lv_obj_get_style_text_line_space(list,0)/2;
    if(p.x<a.x1 || p.x>a.x2 || y<0 || !r->step)return r->count;
    return y/r->step;
}
static void dropdown_list_event(lv_event_t *ev){
    roller_t *r=lv_event_get_user_data(ev);
    lv_obj_t *list=lv_event_get_current_target(ev);
    if(lv_event_get_target(ev)!=list)return;
    lv_event_code_t code=lv_event_get_code(ev);
    bool release=code==LV_EVENT_RELEASED;
    if(release){
        lv_event_stop_processing(ev);
        if(lv_obj_event_base(&lv_dropdownlist_class,ev)!=LV_RESULT_OK)return;
    }
    if(r!=dropdown_active || !r->dd->open)return;
    if(code==LV_EVENT_SCROLL_BEGIN || code==LV_EVENT_PRESS_LOST || code==LV_EVENT_INDEV_RESET){
        touch_forget(r->el);
        dropdown_unpress(r);
        return;
    }
    if(!release && code!=LV_EVENT_PRESSED && code!=LV_EVENT_PRESSING)return;
    lv_indev_t *dev=lv_indev_active();
    lv_point_t p;
    if(!dev || !enabled(r->el) || lv_indev_get_scroll_obj(dev)){
        touch_forget(r->el);
        dropdown_unpress(r);
        return;
    }
    lv_indev_get_point(dev,&p);
    unsigned idx=dropdown_row(r,p);
    if(code==LV_EVENT_PRESSED){
        scene_touch_cancel();
        if(idx>=r->count){
            lv_event_stop_processing(ev);
            return;
        }
        touch_begin(&contact,r->el,TC_CLICK,p.x,p.y,lv_tick_get(),0);
        contact.item=idx;
        return;
    }
    if(contact.owner!=r->el)return;
    touch_result_t result=touch_step(&contact,p.x,p.y,lv_tick_get(),release);
    bool commit=result==TC_TAP && idx==contact.item && idx<r->count;
    if(release || result==TC_CANCEL){
        touch_forget(r->el);
        dropdown_unpress(r);
    }
    if(commit){
        roller_choose(r->el,idx,2);
        if(r->dd->flags&DD_SELECT)dropdown_close(6);
    }
}
static vis_motion_t dropdown_motion(int effect,int ms){
    return (vis_motion_t){.effect=effect,.duration=ms,.distance=12,.scale=effect==3?236:256};
}
static bool dropdown_setup(roller_t *r){
    lv_obj_t *o=r->el->obj,*list=lv_dropdown_get_list(o);
    dropdown_t *d=r->dd;
    lv_obj_set_scroll_on_focus(o,false);
    // Never leave the auxiliary list in the scene page's child sequence.
    lv_obj_t *top=lv_display_get_layer_top(lv_obj_get_display(o));
    if(lv_obj_get_parent(list)!=top)lv_obj_set_parent(list,top);
    lv_obj_remove_style_all(list);
    lv_obj_set_clickable(list,true);
    lv_obj_set_scrollable(list,true);
    lv_obj_set_scroll_dir(list,LV_DIR_VER);
    lv_obj_set_scroll_chain(list,false);
    lv_obj_set_scrollbar_mode(list,LV_SCROLLBAR_MODE_AUTO);
    lv_obj_set_press_lock(list,true);
    lv_obj_t *label=lv_obj_get_child(list,0);
    lv_label_set_long_mode(label,LV_LABEL_LONG_MODE_CLIP);
    lv_obj_set_clickable(label,false);
    lv_obj_add_event_cb(list,dropdown_list_event,LV_EVENT_ALL|LV_EVENT_PREPROCESS,r);
    vis_spec_t spec={.enter=dropdown_motion(d->enter,d->enter_ms),.exit=dropdown_motion(d->exit,d->exit_ms)};
    d->vis=vis_create(1);
    if(!d->vis || !vis_register(d->vis,1,0,list,&spec))return false;
    vis_set(d->vis,1,VIS_ROUTE,false);
    vis_commit(d->vis,lv_tick_get());
    return true;
}
static void dropdown_delete(roller_t *r){
    if(dropdown_active==r){
        dropdown_active=NULL;
        if(dropdown_shield)lv_obj_set_hidden(dropdown_shield,true);
    }
    dropdown_t *d=r->dd;
    lv_obj_t *list=lv_dropdown_get_list(r->el->obj);
    if(list)lv_obj_remove_event_cb_with_user_data(list,dropdown_list_event,r);
    vis_destroy(d->vis);
    free(d->options);
    free(d->closed);
    free(d->opened);
    free(d->placeholder);
    free(d);
}
