// Reuse the native matrix geometry and input, including during checked transitions.
#include "indicator.inc"

static unsigned checked_index(matrix_t *m) {
    for (unsigned i = 0; i < m->active; ++i)
        if ((m->ctrl[i] & (CTRL(CHECKED)|CTRL(HIDDEN))) == CTRL(CHECKED)) return i;
    return m->count;
}

static void sync_indicator(matrix_t *m) {
    indicator_t *a = m->indicator;
    if (!a) return;
    lv_buttonmatrix_t *bm = (lv_buttonmatrix_t *)m->obj;
    unsigned i = checked_index(m), old = a->target;
    bool entering = old >= m->active || (m->ctrl[old] & CTRL(HIDDEN));
    if (m->disabled || i >= m->active || (entering && !(a->effects&6)) ||
        !bm->button_areas || !lv_obj_is_visible(m->obj)) {
        if (a->running) lv_obj_invalidate(m->obj);
        indicator_stop(a);
        a->target = i;
    } else if (old != i) {
        lv_state_t state = m->obj->state;
        m->obj->state = LV_STATE_CHECKED;
        a->padding = lv_obj_calculate_ext_draw_size(m->obj,LV_PART_ITEMS);
        m->obj->state = state;
        if(entering) {
            indicator_stop(a);
            a->target=UINT32_MAX;
            old=i;
        }
        m->previous=old;
        a->padding=LV_MAX(a->padding,m->extra);
        indicator_to(a,i,bm->button_areas[i],bm->button_areas[old]);
    } else if (a->running) {
        a->destination = bm->button_areas[i];
    }
}

static void item_rect(matrix_t *m,unsigned i,lv_layer_t *layer,lv_state_t state,lv_area_t area,int alpha) {
    lv_obj_t *obj=m->obj;
    if (!alpha || area.x2 < area.x1 || area.y2 < area.y1) return;
    lv_draw_rect_dsc_t d;
    lv_draw_rect_dsc_init(&d);
    d.base.layer = layer;
    lv_state_t old = obj->state;
    unsigned skip = obj->skip_trans;
    obj->state = state;
    obj->skip_trans = 1;
    lv_obj_init_draw_rect_dsc(obj,LV_PART_ITEMS,&d);
    obj->state = old;
    obj->skip_trans = skip;
    text_cache_t *cache=resolve_part(m,i,BOX,state,NULL);
    if(cache)apply_box_rect(&d,cache->result.mask,cache->result.value);
    if(cache&&(cache->result.mask&(1u<<B_OPACITY)))alpha=alpha*cache->result.value[B_OPACITY]/255;
    d.bg_opa = d.bg_opa * alpha / 255;
    d.border_opa = d.border_opa * alpha / 255;
    d.shadow_opa = d.shadow_opa * alpha / 255;
    d.outline_opa = d.outline_opa * alpha / 255;
    lv_area_t outer;
    lv_obj_get_coords(obj,&outer);
    lv_area_move(&area,outer.x1,outer.y1);
    lv_draw_rect(layer,&d,&area);
}

static void indicator_event(lv_event_t *ev) {
    matrix_t *m = lv_event_get_user_data(ev);
    indicator_t *a = m->indicator;
    bool flight=a && a->running;
    if ((!flight && !m->boxes) || lv_event_get_target(ev) != m->obj) return;
    lv_buttonmatrix_t *bm = (lv_buttonmatrix_t *)m->obj;
    if (lv_event_get_code(ev) != LV_EVENT_DRAW_MAIN) {
        // Geometry changes invalidate the previous path. Settle on native layout.
        indicator_stop(a);
        lv_obj_invalidate(m->obj);
        return;
    }
    if (lv_obj_event_base(&lv_buttonmatrix_class,ev) != LV_RESULT_OK) return;
    lv_event_stop_processing(ev);
    lv_layer_t *layer = lv_event_get_layer(ev);
    lv_area_t clip = layer->_clip_area, outer;
    lv_obj_get_coords(m->obj,&outer);
    lv_area_move(&clip,-outer.x1,-outer.y1);
    int pad=flight?LV_MAX(a->padding,m->extra):m->extra;
    lv_area_increase(&clip,pad,pad);
    lv_state_t target = LV_STATE_CHECKED;
    for (unsigned i = 0; i < m->active; i++) {
        unsigned c = bm->ctrl_bits[i];
        if (c & CTRL(HIDDEN)) continue;
        lv_state_t state = c & CTRL(DISABLED) ? LV_STATE_DISABLED : LV_STATE_DEFAULT;
        if (!(c & CTRL(DISABLED)) && bm->btn_id_sel == i)
            state |= m->obj->state & (LV_STATE_PRESSED|LV_STATE_FOCUSED|LV_STATE_FOCUS_KEY|LV_STATE_EDITED);
        if (flight && i == a->target) target |= state;
        if (!flight && (c & CTRL(CHECKED))) state|=LV_STATE_CHECKED;
        lv_area_t box = bm->button_areas[i];
        if ((state & LV_STATE_PRESSED) && (c & CTRL(POPOVER))) box.y1 -= lv_area_get_height(&box);
        if (lv_area_is_on(&clip,&box)) item_rect(m,i,layer,state,box,255);
    }
    if(flight) {
        item_rect(m,m->previous,layer,LV_STATE_CHECKED,indicator_bounds(a->outgoing),a->outgoing.alpha);
        item_rect(m,a->target,layer,target,indicator_bounds(a->current),a->current.alpha);
    }
    draw_content(m,layer,true);
}
