/* LVGL 9.6 keeps key rectangles private. Use its layout and state selectors,
 * including weighted rounding, popovers and RTL. No child objects or hit areas. */
#include "src/misc/lv_area_private.h"
#include "src/misc/lv_text_private.h"
#include "src/widgets/buttonmatrix/lv_buttonmatrix_private.h"

static void sync_icons(matrix_t *m) {
    unsigned selected = lv_buttonmatrix_get_selected_button(m->obj);
    for (unsigned i = 0; i < m->count; i++) {
        icon_t *v = m->keys[i].icon;
        if (!v || !v->part)
            continue;
        unsigned c = m->ctrl[i];
        resource_part_hidden(v->part, !!(c & CTRL(HIDDEN)));
        bool disabled = m->disabled || (c & CTRL(DISABLED));
        int state = disabled && v->sources[3][0]                                ? 3
                    : !disabled && m->down && selected == i && v->sources[2][0] ? 2
                    : (c & CTRL(CHECKED)) && v->sources[1][0]                   ? 1
                                                                                : 0;
        if (v->active == state)
            continue;
        // Switching to/from 'none' also changes the text position.
        bool picture = v->sources[state][0] && strcmp(v->sources[state], "none");
        if (v->picture != picture) {
            v->picture = picture;
            // A missing image no longer participates in layout or paint.
            if(!picture && m->keys[i].styles)reset_part_motion(m->keys[i].styles->cache[ICON]);
            lv_obj_invalidate(m->obj);
        }
        v->active = state;
        resource_part_source(v->part, v->sources[state][0] ? v->sources[state] : "none");
    }
}

static int offset(int space, unsigned align) { return space * (int)align / 2; }
// Line geometry uses the same virtual layout box as images and text.
// Recompute automatic extents once per batch of coordinate changes.
static void line_size(key_line_t *l,int thickness,int size[2]){
    if(l->dirty){
        if(!l->width || !l->height){
            l->extent[0]=l->extent[1]=0;
            for(unsigned j=0;j<2u*l->count;j++)l->extent[j&1]=LV_MAX(l->extent[j&1],l->xy[j]);
        }
        l->dirty=false;
    }
    int fallback=l->count?1:LV_MAX(1,thickness);
    size[0]=l->width?l->width:LV_MAX(fallback,l->extent[0]);
    size[1]=l->height?l->height:LV_MAX(fallback,l->extent[1]);
}
static void draw_key_line(lv_layer_t *layer,const key_line_t *l,const text_rule_t *style,
                          int width,int x,int y){
    if(width<=0)return;
    lv_draw_line_dsc_t d;
    lv_draw_line_dsc_init(&d);
    d.width=width;
    d.color=lv_color_white();
    unsigned opa=layer->opa;
    if(style){
        if(style->mask&(1u<<T_COLOR))d.color=lv_color_hex(style->value[T_COLOR]);
        if(style->mask&(1u<<T_ALPHA))opa=(opa*style->value[T_ALPHA]+127)/255;
        if(style->mask&(1u<<T_OPACITY))opa=(opa*style->value[T_OPACITY]+127)/255;
        d.round_start=d.round_end=style->value[L_ROUNDED];
    }
    d.opa=opa;
    if(opa<=LV_OPA_MIN)return;
    int ax=x+(l->count?l->xy[0]:l->height?width/2:0);
    int ay=y+(l->count?l->xy[1]:l->width?width/2:0);
    for(unsigned j=1;j<(l->count?l->count:2u);j++){
        int bx=l->count?x+l->xy[2*j]:ax+l->width;
        int by=l->count?y+l->xy[2*j+1]:ay+l->height;
        if(ax==bx && ay==by)continue;
        d.p1=(lv_point_precise_t){ax,ay};
        d.p2=(lv_point_precise_t){bx,by};
#if LV_USE_FLOAT
        // The NanoVG lv_line adjustment only covers actual lv_line objects.
        if((width&1) && ay==by)d.p1.y=d.p2.y=ay+0.5f;
        if((width&1) && ax==bx)d.p1.x=d.p2.x=ax+0.5f;
#endif
        lv_draw_line(layer,&d);
        d.round_start=0;
        ax=bx; ay=by;
    }
}

static void tc_matrix_changed(tc_track_t *t){
    matrix_t *m=t->host;
    if(m->fit)lv_obj_refresh_self_size(m->obj);
}
// Measurement and drawing share state, font, icon and padding resolution.
static void layout_content(matrix_t *m, lv_layer_t *layer, bool include_plain,int measured[][2]) {
    lv_obj_t *obj = m->obj;
    lv_buttonmatrix_t *bm = (lv_buttonmatrix_t *)obj;
    lv_area_t outer;
    lv_obj_get_coords(obj, &outer);
    lv_area_t saved = layer ? layer->_clip_area : (lv_area_t){0};
    for (unsigned i = 0; i < m->active; i++) {
        icon_t plain = {.align = 1, .justify = 1};
        icon_t *v = m->keys[i].icon;
        if (!v && (include_plain || m->layout || m->custom_labels)) {
            plain.text = m->keys[i].label ? m->keys[i].label : m->map[m->keys[i].slot];
            v = &plain;
        }
        if (!v)
            continue;
        unsigned c = bm->ctrl_bits[i];
        if (!measured && (c & CTRL(HIDDEN)))
            continue;
        lv_state_t state =
            (c & CTRL(CHECKED) ? LV_STATE_CHECKED : 0) | (c & CTRL(DISABLED) ? LV_STATE_DISABLED : 0);
        if (bm->btn_id_sel == i)
            state |=
                obj->state & (LV_STATE_PRESSED | LV_STATE_FOCUSED | LV_STATE_FOCUS_KEY | LV_STATE_EDITED);
        lv_area_t a = bm->button_areas[i];
        lv_area_move(&a, outer.x1, outer.y1);
        int w = lv_area_get_width(&a), h = lv_area_get_height(&a);
        int pad[4]={0};
        if(measured){
            if(m->fit&2)w=LV_COORD_MAX;
            if(m->fit&4)h=LV_COORD_MAX;
        }else{
            if (w <= 0 || h <= 0)
                continue;
            if ((state & LV_STATE_PRESSED) && (c & CTRL(POPOVER)))
                lv_area_move(&a, 0, -h);
            lv_area_t clip;
            if (!lv_area_intersect(&clip, &a, &saved))
                continue;
            layer->_clip_area = clip;
        }
        text_cache_t *boxStyle=resolve_part(m,i,BOX,state,NULL);
        if (m->layout || boxStyle) {
            const content_position_t *p=m->positions ? &m->positions[i] : NULL;
            for(int j=0;j<4;j++) {
                if(p && (p->mask&(1u<<j)))pad[j]=p->padding[j];
                if(boxStyle && (boxStyle->result.mask&(1u<<(P_TOP+j))))pad[j]=boxStyle->result.value[P_TOP+j];
            }
            // Keep clipping and hit testing at the original button bounds.
            a.x1+=pad[3]; a.y1+=pad[0];
            w=LV_MAX(0,w-pad[3]-pad[1]);
            h=LV_MAX(0,h-pad[0]-pad[2]);
        }
        const char *texts[CONTENT_TEXTS]={v->text};
        bool present[CONTENT_SLOTS]={v->picture};
        tc_track_t **slots=m->keys[i].playlists;
        bool has_text=false;
        for(int j=0;j<CONTENT_TEXTS;j++){
            if(j)texts[j]=m->keys[i].extra[j-1];
            if(slots && slots[j]){
                texts[j]=tc_current(slots[j]);
                if(!measured)tc_visible(slots[j],&a);
            }
            present[j+1]=texts[j] && *texts[j] && strcmp(texts[j]," ");
            has_text|=present[j+1];
        }
        bool label=present[1];
        bool picture = v->picture;
        int iw = picture ? (int)v->w : 0, ih = picture ? (int)v->h : 0;
        int gap = picture && label ? (int)v->gap : 0;
        lv_point_t extent[CONTENT_TEXTS]={{0}};
        lv_draw_label_dsc_t desc[CONTENT_TEXTS];
        run_box_t runs[CONTENT_TEXTS]={{0}};
        bool flow=false;
        if (has_text) {
            lv_draw_label_dsc_t d;
            lv_draw_label_dsc_init(&d);
            d.base.layer = layer;
            lv_state_t old = obj->state;
            unsigned skip = obj->skip_trans;
            obj->state = state;
            obj->skip_trans = 1;
            if(measured){
                d.font=lv_obj_get_style_text_font(obj,LV_PART_ITEMS);
                d.letter_space=lv_obj_get_style_text_letter_space(obj,LV_PART_ITEMS);
                d.line_space=lv_obj_get_style_text_line_space(obj,LV_PART_ITEMS);
            }else lv_obj_init_draw_label_dsc(obj, LV_PART_ITEMS, &d);
            lv_opa_t inherited = layer ? layer->opa : 255;
            if(m->keys[i].styles) {
                inherited = (inherited * lv_obj_get_style_opa(obj, LV_PART_ITEMS) + 127) / 255;
                // LVGL skips the rest of the descriptor when the base text is transparent.
                if(d.opa<=LV_OPA_MIN){
                    d.font=lv_obj_get_style_text_font(obj,LV_PART_ITEMS);
                    d.letter_space=lv_obj_get_style_text_letter_space(obj,LV_PART_ITEMS);
                    d.line_space=lv_obj_get_style_text_line_space(obj,LV_PART_ITEMS);
                    d.align=lv_obj_get_style_text_align(obj,LV_PART_ITEMS);
                    d.decor=lv_obj_get_style_text_decor(obj,LV_PART_ITEMS);
                }
            }
            obj->state = old;
            obj->skip_trans = skip;
            if (c & CTRL(RECOLOR))
                d.flag |= LV_TEXT_FLAG_RECOLOR;
            for(int j=0;j<CONTENT_TEXTS;j++){
                if(!present[j+1])continue;
                lv_draw_label_dsc_t *run=&desc[j];
                *run=d;
                style_run(m,i,j,state,inherited,run);
                text_cache_t *cache=m->keys[i].styles?m->keys[i].styles->cache[j]:NULL;
                bool constrained=cache && (cache->result.mask>>T_SPACE);
                // Plain spans inherit the editor line height. The common
                // overflow/wrapping span explicitly uses normal font metrics.
                int leading=constrained ? 0 : resource_font_leading_x2(run->font);
                run->line_space+=(leading+1)/2;
                run->ofs_y+=leading/4;
                lv_text_attributes_t attr={.letter_space=run->letter_space,.line_space=run->line_space,
                    .text_flags=run->flag,.max_width=!constrained && !measured && v==&plain && !m->layout ?
                        lv_area_get_width(&outer) : LV_COORD_MAX};
                lv_text_get_size_attributes(&extent[j],texts[j],run->font,&attr);
                if(slots)tc_extent(slots[j],&extent[j],run->font,attr);
                // LVGL excludes the final line space from the measured box.
                extent[j].y+=(leading+1)/2;
                if((leading&1) && attr.max_width==LV_COORD_MAX && !(run->flag&LV_TEXT_FLAG_RECOLOR)){
                    int step=run->font->line_height+run->line_space;
                    if(extent[j].y>step && step>0 && strchr(texts[j],'\n') && !strchr(texts[j],'\r')){
                        int lines=(extent[j].y+run->line_space-(leading+1)/2)/step;
                        extent[j].y-=lines/2;
                        runs[j].step_x2=2*step-1;
                    }
                }
                run_init(&runs[j],cache,run,texts[j],&extent[j]);
                flow|=runs[j].cache!=NULL;
            }
        }
        int ix=0,iy=0,tx=0,ty=0;
        unsigned opacity=255,strength=255;
        unsigned key_alpha=boxStyle&&(boxStyle->result.mask&(1u<<B_OPACITY))?boxStyle->result.value[B_OPACITY]:255;
        int32_t tint=0;
        content_position_t position={0};
        if(m->layout)position=m->positions[i];
        text_rules_t *rules=m->keys[i].styles;
        key_line_t *line=m->keys[i].line;
        const text_rule_t *stroke=NULL;
        const part_box_t *boxes[CONTENT_SLOTS]={0};
        unsigned alpha[CONTENT_SLOTS]={0};
        present[CONTENT_LINE]=line!=NULL;
        if(rules)for(int j=0;j<CONTENT_SLOTS;j++){
            if(!present[j])continue;
            text_cache_t *cache=j==0?resolve_part(m,i,ICON,state,NULL):
                                j==CONTENT_LINE?resolve_part(m,i,STROKE,state,NULL):rules->cache[j-1];
            if(!cache)continue;
            const text_rule_t *r=&cache->result;
            if(r->box && r->box->mask){
                boxes[j]=r->box;
                alpha[j]=(r->mask&(1u<<T_OPACITY))?(unsigned)r->value[T_OPACITY]:255;
            }
            if(j==CONTENT_LINE)stroke=r;
            if(!j && (r->mask&(1u<<T_OPACITY)))opacity=r->value[T_OPACITY];
            // Only the resource fades. The image box has its own background loop.
            if(!j && (r->mask&(1u<<T_IMAGE_LOOP)))opacity=(opacity*r->value[T_IMAGE_LOOP]+127)/255;
            if(!j && (r->mask&(1u<<T_COLOR)))tint=r->value[T_COLOR];
            if(!j&&cache->transitions&&tint)strength=cache->strength;
            alpha[j]=alpha[j]*key_alpha/255;
            for(int side=0;side<4;side++)if(r->mask&(1u<<(M_TOP+side)))
                position.margin[j][side]=LV_CLAMP(-32767,r->value[M_TOP+side],32767);
            for(int axis=0;axis<2;axis++){
                if(r->mask&(1u<<(SELF_X+axis))){
                    if(m->layout && m->layout->direction==4)position.cells[j][axis].align=r->value[SELF_X+axis];
                    else position.cross[j]=1+r->value[SELF_X+axis];
                }
                if(r->mask&(1u<<(OFF_X+axis)))position.offset[j][axis]=LV_CLAMP(-32767,r->value[OFF_X+axis],32767);
                else if(r->mask&(1u<<(OFF_RIGHT+axis)))position.offset[j][axis]=-LV_CLAMP(-32767,r->value[OFF_RIGHT+axis],32767);
            }
        }
        int sizes[CONTENT_SLOTS][2]={{iw,ih}},positions[CONTENT_SLOTS][2]={{0}};
        int thickness=stroke && (stroke->mask&(1u<<L_WIDTH)) ? LV_CLAMP(0,stroke->value[L_WIDTH],32767) : 1;
        if(line)line_size(line,thickness,sizes[CONTENT_LINE]);
        for(int j=0;j<CONTENT_TEXTS;j++){
            sizes[j+1][0]=extent[j].x;
            sizes[j+1][1]=extent[j].y;
        }
        int line_w=sizes[CONTENT_LINE][0],line_h=sizes[CONTENT_LINE][1];
        for(int j=0;j<CONTENT_SLOTS;j++)if(boxes[j]){
            sizes[j][0]=part_extent(boxes[j],0,sizes[j][0]);
            sizes[j][1]=part_extent(boxes[j],1,sizes[j][1]);
        }
        if(flow){
            run_layout(m->layout,&position,v,w,h,sizes,runs,boxes);
            for(int j=0;j<CONTENT_TEXTS;j++)if(runs[j].cache){
                sizes[j+1][0]=part_extent(boxes[j+1],0,extent[j].x);
                sizes[j+1][1]=part_extent(boxes[j+1],1,extent[j].y);
            }
        }
        if(measured){
            fit_key(m->layout,&position,v,sizes,w,h,measured[i]);
            measured[i][0]+=pad[1]+pad[3];
            measured[i][1]+=pad[0]+pad[2];
            continue;
        }
        lv_point_t size={sizes[1][0],sizes[1][1]};
        iw=sizes[0][0];ih=sizes[0][1];
        if (m->layout) {
            content_place(m->layout,&position,w,h,sizes,positions);
            ix=positions[0][0]; iy=positions[0][1];
        } else if (v->layout < 2) {
            ix = offset(w - iw, v->align);
            tx = offset(w - size.x, v->align);
            iy = ty = content_vertical(h - ih - size.y - gap, v->justify);
            if (v->layout == 0)
                ty += ih + gap;
            else
                iy += size.y + gap;
        } else if (v->layout < 4) {
            iy = offset(h - ih, v->align);
            ty = content_vertical(h - size.y, v->align);
            ix = tx = offset(w - iw - size.x - gap, v->justify);
            if (v->layout == 2)
                tx += iw + gap;
            else
                ix += size.x + gap;
        } else {
            ix = offset(w - iw, v->justify);
            tx = offset(w - size.x, v->justify);
            iy = offset(h - ih, v->align);
            ty = content_vertical(h - size.y, v->align);
        }
        if(!m->layout){
            ix+=position.offset[0][0];iy+=position.offset[0][1];
            positions[1][0]=tx+position.offset[1][0];positions[1][1]=ty+position.offset[1][1];
        }
        positions[0][0]=ix;positions[0][1]=iy;
        lv_area_t key_clip=layer->_clip_area;
        for(int j=0;j<CONTENT_SLOTS;j++){
            if(!present[j])continue;
            int x=a.x1+positions[j][0],y=a.y1+positions[j][1];
            int width=j==0?(int)v->w:j==CONTENT_LINE?line_w:extent[j-1].x;
            int height=j==0?(int)v->h:j==CONTENT_LINE?line_h:extent[j-1].y;
            if(boxes[j]){
                lv_area_t inner;
                if(!part_begin(layer,boxes[j],x,y,sizes[j],width,height,alpha[j],&inner))continue;
                int room=lv_area_get_width(&inner);
                y=inner.y1+LV_MAX(0,lv_area_get_height(&inner)-height)/2;
                x=inner.x1;
                if(!j || j==CONTENT_LINE)x+=LV_MAX(0,room-width)/2;
                else if(room<width)desc[j-1].flag|=LV_TEXT_FLAG_EXPAND;
                else width=room;
            }
            if(!j){
                lv_area_t image={x,y,x+width-1,y+height-1};
                resource_part_draw(v->part,layer,&image,opacity*key_alpha/255,tint,strength);
            }else if(j==CONTENT_LINE){
                lv_opa_t prev_opa=layer->opa;
                layer->opa=prev_opa*key_alpha/255;
                draw_key_line(layer,line,stroke,thickness,x,y);
                layer->opa=prev_opa;
            }else{
                int t=j-1;
                lv_area_t text={x,y,x+width,y+height};
                desc[t].opa=desc[t].opa*key_alpha/255;
                desc[t].text=texts[t];
                desc[t].text_local=true;
                desc[t].base.id1=i;
                if(slots && slots[t] && slots[t]->old){
                    text.x2--;text.y2--;
                    tc_paint(slots[t],layer,&desc[t],&text);
                }else run_draw(&runs[t],obj,layer,&desc[t],&text);
            }
            if(boxes[j])layer->_clip_area=key_clip;
        }
        layer->_clip_area = saved;
    }
}

static void draw_content(matrix_t *m,lv_layer_t *layer,bool include_plain){
    layout_content(m,layer,include_plain,NULL);
}

static void measure_content(lv_event_t *ev){
    matrix_t *m=lv_event_get_user_data(ev);
    if(lv_event_get_target(ev)!=m->obj)return;
    int sizes[256][2];
    layout_content(m,NULL,true,sizes);
    fit_matrix(m,lv_event_get_param(ev),sizes);
}

// A wrapping key depends on the final button bounds along its fixed axis.
static void fit_after_resize(lv_event_t *ev){
    matrix_t *m=lv_event_get_user_data(ev);
    if(lv_event_get_target(ev)!=m->obj)return;
    const lv_area_t *old=lv_event_get_param(ev);
    if(!old)return;
    if((m->fit==4 && lv_area_get_width(old)!=lv_obj_get_width(m->obj)) ||
       (m->fit==2 && lv_area_get_height(old)!=lv_obj_get_height(m->obj)))
        lv_obj_refresh_self_size(m->obj);
}

void bm_fit(matrix_t *m,unsigned axes){
    if(m->viewport) {
        if(axes&2)lv_obj_set_width(m->obj,LV_SIZE_CONTENT);
        if(m->row_height || m->row_heights)axes&=~4u;
        if(axes&4)lv_obj_set_height(m->obj,LV_SIZE_CONTENT);
        if(!axes)return;
    }
    m->fit=axes;
    if(m->layout && (m->layout->direction&8) && axes==((m->layout->direction&1)?2u:4u))
        lv_obj_add_event_cb(m->obj,fit_after_resize,LV_EVENT_SIZE_CHANGED,m);
    lv_obj_add_event_cb(m->obj,measure_content,LV_EVENT_GET_SELF_SIZE,m);
}

static void content_event(lv_event_t *ev) {
    lv_event_code_t code = lv_event_get_code(ev);
    if (code != LV_EVENT_DRAW_MAIN && code != LV_EVENT_PRESSING)
        return;
    matrix_t *m = lv_event_get_user_data(ev);
    if (lv_event_get_target(ev) != m->obj)
        return;
    if (code == LV_EVENT_DRAW_MAIN)
        draw_content(m, lv_event_get_layer(ev), false);
    else if (code == LV_EVENT_PRESSING && m->down && lv_buttonmatrix_get_selected_button(m->obj) == NONE) {
        m->down = false;
        sync_icons(m);
    }
}
