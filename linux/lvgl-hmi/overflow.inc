// SCN3 axes: hidden, clip, auto, scroll, visible. Only explicitly
// scrollable/visible boxes need tracking. One scene per display process.
typedef struct overflow_box {
    lv_obj_t *obj;
    struct overflow_box *next;
    int32_t x, y, xmax, ymax, extent;
    lv_dir_t allowed, always;
    bool pending, correcting;
} overflow_box_t;

static overflow_box_t *overflow_dirty;
static unsigned overflow_count;

static void overflow_mark(overflow_box_t *box){
    if(box->pending)return;
    // Before LVGL's intermediate readjust_scroll can discard a valid offset.
    box->x=lv_obj_get_scroll_x(box->obj);
    box->y=lv_obj_get_scroll_y(box->obj);
    box->pending=true;
    box->next=overflow_dirty;
    overflow_dirty=box;
}

static int32_t overflow_extent(lv_obj_t *obj){
    lv_area_t bounds;
    lv_obj_get_coords(obj,&bounds);
    int32_t extent=0;
    for(uint32_t i=0;i<lv_obj_get_child_count(obj);i++){
        lv_obj_t *child=lv_obj_get_child(obj,i);
        if(lv_obj_is_hidden(child))continue;
        lv_area_t a;
        lv_obj_get_coords(child,&a);
        int32_t extra=lv_obj_calculate_ext_draw_size(child,LV_PART_MAIN);
        if(lv_obj_is_overflow_visible(child))extra=LV_MAX(extra,overflow_extent(child));
        lv_area_increase(&a,extra,extra);
        lv_obj_get_transformed_area(child,&a,LV_OBJ_POINT_TRANSFORM_FLAG_NONE);
        extent=LV_MAX(extent,LV_MAX(bounds.x1-a.x1,a.x2-bounds.x2));
        extent=LV_MAX(extent,LV_MAX(bounds.y1-a.y1,a.y2-bounds.y2));
    }
    return extent;
}

static void overflow_clamp(overflow_box_t *box,int32_t x,int32_t y){
    lv_obj_t *obj=box->obj;
    int32_t dx=lv_obj_get_scroll_x(obj)-LV_CLAMP(0,x,box->xmax);
    int32_t dy=lv_obj_get_scroll_y(obj)-LV_CLAMP(0,y,box->ymax);
    if(dx||dy){
        box->correcting=true;
        lv_obj_scroll_by(obj,dx,dy,LV_ANIM_OFF);
        box->correcting=false;
    }
}

static void overflow_commit(lv_event_t *ev){
    (void)ev;
    while(overflow_dirty){
        overflow_box_t *box=overflow_dirty;
        overflow_dirty=box->next;
        box->pending=false;
        lv_obj_t *obj=box->obj;
        if(lv_obj_is_overflow_visible(obj)){
            int32_t extent=overflow_extent(obj);
            if(extent!=box->extent){
                lv_obj_invalidate(obj);
                box->extent=extent;
                lv_obj_refresh_ext_draw_size(obj);
            }
            continue;
        }
        // The layout engine may have made several passes (percent/calc,
        // content sizing, Flex/Grid). Clamp only against the final bounds.
        lv_dir_t dir=box->allowed;
        int32_t x=lv_obj_get_scroll_x(obj),y=lv_obj_get_scroll_y(obj);
        int32_t xmax=(dir&LV_DIR_HOR)?x+lv_obj_get_scroll_right(obj):0;
        int32_t ymax=(dir&LV_DIR_VER)?y+lv_obj_get_scroll_bottom(obj):0;
        if(box->always){
            lv_dir_t effective=box->always|(xmax>0?LV_DIR_HOR:0)|(ymax>0?LV_DIR_VER:0);
            if(effective!=lv_obj_get_scroll_dir(obj)){
                lv_obj_set_scroll_dir(obj,effective);
                lv_obj_invalidate(obj);
            }
        }
        box->xmax=LV_MAX(0,xmax);
        box->ymax=LV_MAX(0,ymax);
        lv_point_t end;
        lv_obj_get_scroll_end(obj,&end);
        if(end.x>box->xmax||end.y>box->ymax)lv_obj_stop_scroll_anim(obj);
        overflow_clamp(box,box->x,box->y);
    }
}

static void overflow_event(lv_event_t *ev){
    overflow_box_t *box=lv_event_get_user_data(ev);
    lv_obj_t *obj=box->obj;
    if(lv_event_get_target(ev)!=obj)return;
    switch(lv_event_get_code(ev)){
    case LV_EVENT_DELETE:{
        overflow_box_t **p=&overflow_dirty;
        while(*p && *p!=box)p=&(*p)->next;
        if(*p)*p=box->next;
        if(!--overflow_count)
            lv_display_remove_event_cb_with_user_data(lv_obj_get_display(obj),overflow_commit,NULL);
        free(box);
        break;
    }
    case LV_EVENT_REFR_EXT_DRAW_SIZE:
        if(box->extent)lv_event_set_ext_draw_size(ev,box->extent);
        break;
    case LV_EVENT_SCROLL:
        // A fast pointer step can overshoot the trailing edge even with
        // elastic scrolling disabled in 9.6. Never draw the excess offset.
        if(!box->pending && !box->correcting && box->allowed)
            overflow_clamp(box,lv_obj_get_scroll_x(obj),lv_obj_get_scroll_y(obj));
        break;
    case LV_EVENT_CHILD_CHANGED:
    case LV_EVENT_STYLE_CHANGED:
    case LV_EVENT_SIZE_CHANGED:
        overflow_mark(box);
        if(lv_obj_is_overflow_visible(obj)){
            lv_obj_t *parent=lv_obj_get_parent(obj);
            if(parent && lv_obj_is_overflow_visible(parent))
                lv_obj_send_event(parent,LV_EVENT_CHILD_CHANGED,obj);
        }
        break;
    default:break;
    }
}

// Only the thumb changes. Keep gesture ownership, offset and the effective
// scroll direction intact, including mixed auto/scroll during relayout.
static void overflow_scrollbar(lv_obj_t *obj,uint32_t flags,bool show){
    bool always=((flags>>7)&7)==3 || ((flags>>10)&7)==3;
    lv_obj_set_scrollbar_mode(obj,!show?LV_SCROLLBAR_MODE_OFF:
                                  always?LV_SCROLLBAR_MODE_ON:LV_SCROLLBAR_MODE_AUTO);
}

static bool overflow_setup(lv_obj_t *obj,uint32_t flags){
    unsigned x=(flags>>7)&7,y=(flags>>10)&7;
    if(x>4||y>4||(x==4)!=(y==4))return false;
    if(x<2 && y<2)return true;
    overflow_box_t *box=calloc(1,sizeof(*box));
    if(!box)return false;
    box->obj=obj;
    if(x==4){
        lv_obj_set_overflow_visible(obj,true);
    }else{
        lv_dir_t dir=(x>=2?LV_DIR_HOR:0)|(y>=2?LV_DIR_VER:0);
        box->allowed=dir;
        box->always=(x==3?LV_DIR_HOR:0)|(y==3?LV_DIR_VER:0);
        lv_obj_set_scroll_dir(obj,dir);
        lv_obj_set_scroll_elastic(obj,false);
        lv_obj_set_scrollable(obj,true);
        lv_obj_set_clickable(obj,true);
        // LVGL has a single scrollbar mode per object. Resolve mixed
        // auto/scroll after layout, retaining the auto axis only if needed.
        overflow_scrollbar(obj,flags,true);
        lv_obj_set_style_width(obj,4,LV_PART_SCROLLBAR);
        lv_obj_set_style_radius(obj,2,LV_PART_SCROLLBAR);
        lv_obj_set_style_bg_color(obj,lv_color_hex(0x94a3b8),LV_PART_SCROLLBAR);
        lv_obj_set_style_bg_opa(obj,LV_OPA_60,LV_PART_SCROLLBAR);
    }
    if(!overflow_count++)
        lv_display_add_event_cb(lv_obj_get_display(obj),overflow_commit,LV_EVENT_UPDATE_LAYOUT_COMPLETED,NULL);
    lv_obj_add_event_cb(obj,overflow_event,LV_EVENT_ALL,box);
    overflow_mark(box);
    return true;
}
