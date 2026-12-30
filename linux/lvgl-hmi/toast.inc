// Wire format: four little-endian words followed by resource ID, NUL, UTF-8.
static unsigned toast_id;
static bool toast_has_icon;

// A browser centers each margin box in the full single flex line and
// rounds once. LVGL centers the track, then rounds each child separately.
// Correct only the residual after flex has resolved wrapping and margins.
static void toast_center_line(lv_event_t *ev){
    lv_obj_t *box=lv_event_get_current_target(ev);
    if(lv_obj_get_style_flex_cross_place(box,0)!=LV_FLEX_ALIGN_CENTER ||
       lv_obj_get_style_flex_track_place(box,0)!=LV_FLEX_ALIGN_CENTER)return;
    int height=lv_obj_get_content_height(box);
    for(unsigned i=0;i<2;i++){
        lv_obj_t *o=lv_obj_get_child(box,i);
        if(!o || lv_obj_is_hidden(o))continue;
        int gap=height-lv_obj_get_height(o)+lv_obj_get_style_margin_top(o,0)
                -lv_obj_get_style_margin_bottom(o,0);
        int target=gap/2+(gap>0 && gap%2);
        int delta=target-lv_obj_get_y(o);
        if(delta)lv_obj_set_style_translate_y(o,lv_obj_get_style_translate_y(o,0)+delta,0);
    }
}

// Resolve the natural width first. Only wrapped text needs a second pass.
// The label is flex-grow:1, so asking the parent for LV_SIZE_CONTENT would
// measure the flex placeholder instead of the message.
static int toast_space(lv_obj_t *o,bool horizontal){
    if(horizontal)return lv_obj_get_style_space_left(o,0)+lv_obj_get_style_space_right(o,0);
    return lv_obj_get_style_space_top(o,0)+lv_obj_get_style_space_bottom(o,0);
}
static int toast_margin(lv_obj_t *o,bool horizontal){
    if(horizontal)return lv_obj_get_style_margin_left(o,0)+lv_obj_get_style_margin_right(o,0);
    return lv_obj_get_style_margin_top(o,0)+lv_obj_get_style_margin_bottom(o,0);
}
static bool toast_metric(const route_t *r){
    if(r->op==FONT || r->op==FONT_WEIGHT)return true;
    if(r->op!=STYLE)return false;
    switch(r->style.prop){
    case LV_STYLE_TEXT_FONT:case LV_STYLE_TEXT_LETTER_SPACE:case LV_STYLE_TEXT_LINE_SPACE:
    case LV_STYLE_PAD_TOP:case LV_STYLE_PAD_BOTTOM:case LV_STYLE_PAD_LEFT:case LV_STYLE_PAD_RIGHT:
    case LV_STYLE_PAD_COLUMN:case LV_STYLE_BORDER_WIDTH:case LV_STYLE_BORDER_SIDE:
    case LV_STYLE_MARGIN_TOP:case LV_STYLE_MARGIN_BOTTOM:case LV_STYLE_MARGIN_LEFT:case LV_STYLE_MARGIN_RIGHT:
    case LV_STYLE_MIN_WIDTH:case LV_STYLE_MAX_WIDTH:case LV_STYLE_MIN_HEIGHT:case LV_STYLE_MAX_HEIGHT:
        return true;
    default:return false;
    }
}
static void toast_measure(void){
    element_t *e=tree+toast_id;
    int axes=e->opts[0]&6;
    if(!axes)return;
    lv_obj_t *box=e->obj,*icon=e[1].obj,*label=e[2].obj;
    int extra=toast_space(box,true)+toast_space(label,true)+toast_margin(label,true);
    int ih=0;
    if(toast_has_icon){
        extra+=lv_obj_get_style_width(icon,0)+toast_margin(icon,true)+lv_obj_get_style_pad_column(box,0);
        ih=lv_obj_get_style_height(icon,0)+toast_margin(icon,false);
    }
    const lv_font_t *font=lv_obj_get_style_text_font(label,0);
    const char *text=lv_label_get_text(label);
    lv_text_attributes_t attr={
        .letter_space=lv_obj_get_style_text_letter_space(label,0),
        .line_space=lv_obj_get_style_text_line_space(label,0),
        .max_width=LV_COORD_MAX
    };
    lv_point_t sz={0};
    int w=lv_obj_get_style_width(box,0);
    if(axes&2){
        lv_text_get_size_attributes(&sz,text,font,&attr);
        tc_extent(tc_get(label),&sz,font,attr);
        w=LV_CLAMP(lv_obj_get_style_min_width(box,0),sz.x+extra,lv_obj_get_style_max_width(box,0));
        lv_obj_set_width(box,w);
    }
    if(axes&4){
        attr.max_width=LV_MAX(1,w-extra);
        if(!(axes&2) || sz.x>attr.max_width)
            lv_text_get_size_attributes(&sz,text,font,&attr);
        tc_extent(tc_get(label),&sz,font,attr);
        int h=toast_space(box,false)+LV_MAX(ih,sz.y+toast_space(label,false)+toast_margin(label,false));
        lv_obj_set_height(box,LV_CLAMP(lv_obj_get_style_min_height(box,0),h,lv_obj_get_style_max_height(box,0)));
    }
}

static void toast_message_changed(tc_track_t *t){
    lv_label_set_text(t->job.obj,tc_current(t));
    toast_measure();
}

static bool toast_command(uint32_t meta,uint32_t xy,char *body,size_t len,uint32_t now){
    if(!toast_id || !visibility)return false;
    if(meta){
        unsigned pos=(meta>>3)&3,offset=meta>>5;
        int x=(int16_t)xy,y=(int16_t)(xy>>16);
        if(x < -1280 || x > 1280 || y < -800 || y > 800)return false;
        char *sep=memchr(body,0,len);
        if(!(meta&1)||pos>2||offset>800||!sep||sep-body>96)return false;
        size_t bytes=len-(size_t)(sep-body)-1;
        if(!bytes||bytes>1024||memchr(sep+1,0,bytes))return false;
        body[len]=0;
        lv_obj_t *box=tree[toast_id].obj,*icon=tree[toast_id+1].obj,*label=tree[toast_id+2].obj;
        if((*body||toast_has_icon)&&!resource_set(icon,"bg_resource",*body?body:"none",0))return false;
        toast_has_icon=*body!=0;
        vis_set(visibility,toast_id+1,VIS_ROUTE,toast_has_icon);
        const lv_state_t states[]={LV_STATE_FOCUS_KEY,LV_STATE_CHECKED,LV_STATE_EDITED,LV_STATE_DISABLED};
        lv_state_t state=states[(meta>>1)&3];
        for(unsigned i=0;i<3;i+=2){
            lv_obj_t *obj=tree[toast_id+i].obj;
            lv_obj_remove_state(obj,LV_STATE_FOCUS_KEY|LV_STATE_CHECKED|LV_STATE_EDITED|LV_STATE_DISABLED);
            lv_obj_add_state(obj,state);
        }
        tc_clear(tc_get(label));
        lv_label_set_text(label,tc_bind(label,sep+1,TC_LABEL,toast_message_changed,NULL));
        toast_measure();
        lv_obj_align(box,pos==0?LV_ALIGN_TOP_MID:pos==1?LV_ALIGN_CENTER:LV_ALIGN_BOTTOM_MID,
                     x,y+(pos==0?(int)offset:pos==1?0:-(int)offset));
    }else if(len)return false;
    vis_set(visibility,toast_id,VIS_ROUTE,meta!=0);
    vis_commit(visibility,now);
    return true;
}
