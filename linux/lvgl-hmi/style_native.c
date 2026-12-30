#include "style_motion.h"
#include "style_native.h"
#include "corners.h"
#include "gradient.h"
#include "image_tint.h"
#include "src/core/lv_obj_event_private.h"
#include <math.h>
#include <stdlib.h>
#include <string.h>

static lv_style_prop_t corner_props[4];
static lv_style_prop_t image_tint;
static unsigned sm_strength(lv_obj_t *o);
static void tint_image_task(lv_event_t *ev) {
    lv_draw_image_dsc_t *d = lv_draw_task_get_image_dsc(lv_event_get_draw_task(ev));
    if(!d || !(d->header.flags & HMI_STATIC_SVG)) return;
    lv_obj_t *o = lv_event_get_current_target(ev);
    hmi_tint_image(d, lv_obj_get_style_prop(o, LV_PART_MAIN, image_tint).num);
    if(d->recolor_opa)d->recolor_opa=sm_strength(o);
}

static lv_style_prop_t gradient_angle;
int32_t hmi_gradient_angle(const lv_obj_t *obj, lv_part_t part) {
    return obj && gradient_angle ? lv_obj_get_style_prop(obj, part, gradient_angle).num : 0;
}
static lv_style_prop_t flow_props[3];
int hmi_text_flow(lv_obj_t *obj,unsigned index) {
    return flow_props[index]?lv_obj_get_style_prop(obj,LV_PART_MAIN,flow_props[index]).num:0;
}

bool hmi_radii(lv_obj_t *obj, float r[4]) {
    if (!obj || !corner_props[0] || !lv_obj_get_user_flag(obj, 3))
        return false;
    for (int i = 0; i < 4; i++)
        r[i] = lv_obj_get_style_prop(obj, LV_PART_MAIN, corner_props[i]).num;
    hmi_normalize(r, lv_obj_get_width(obj), lv_obj_get_height(obj));
    return true;
}

static void corner_extent(lv_event_t *event) {
    lv_obj_t *obj = lv_event_get_current_target(event);
    int blur = lv_obj_get_style_shadow_width(obj, 0);
    if (!blur)
        return;
    int offset =
        LV_MAX(abs(lv_obj_get_style_shadow_offset_x(obj, 0)), abs(lv_obj_get_style_shadow_offset_y(obj, 0)));
    lv_event_set_ext_draw_size(event, blur + 1 + offset + lv_obj_get_style_shadow_spread(obj, 0));
}
bool hmi_corner_contains(lv_obj_t *obj, const lv_point_t *point) {
    float r[4];
    if (!hmi_radii(obj, r))
        return true;
    lv_area_t a;
    lv_obj_get_coords(obj, &a);
    for (int i = 0; i < 4; i++) {
        float x = ((i == 1 || i == 2) ? a.x2 - point->x : point->x - a.x1) + 0.5f;
        float y = (i >= 2 ? a.y2 - point->y : point->y - a.y1) + 0.5f;
        if (x < r[i] && y < r[i] && (x - r[i]) * (x - r[i]) + (y - r[i]) * (y - r[i]) > r[i] * r[i])
            return false;
    }
    return true;
}
static void corner_hit(lv_event_t *event) {
    lv_hit_test_info_t *hit = lv_event_get_param(event);
    if(hit->res) hit->res = hmi_corner_contains(lv_event_get_current_target(event),hit->point);
}

typedef struct {
    const char *key;
    lv_style_prop_t prop;
    bool color, percent;
} entry_t;
static const entry_t entries[] = {
    {"width", LV_STYLE_WIDTH, false, true},
    {"height", LV_STYLE_HEIGHT, false, true},
    {"min_width", LV_STYLE_MIN_WIDTH, false, true},
    {"max_width", LV_STYLE_MAX_WIDTH, false, true},
    {"min_height", LV_STYLE_MIN_HEIGHT, false, true},
    {"max_height", LV_STYLE_MAX_HEIGHT, false, true},
    {"x", LV_STYLE_X, false, true},
    {"y", LV_STYLE_Y, false, true},
    {"translate_x", LV_STYLE_TRANSLATE_X, false, true},
    {"translate_y", LV_STYLE_TRANSLATE_Y, false, true},
    {"transform_pivot_x", LV_STYLE_TRANSFORM_PIVOT_X, false, true},
    {"transform_pivot_y", LV_STYLE_TRANSFORM_PIVOT_Y, false, true},
    {"transform_rotation", LV_STYLE_TRANSFORM_ROTATION, false, false},
    {"transform_scale_x", LV_STYLE_TRANSFORM_SCALE_X, false, false},
    {"transform_scale_y", LV_STYLE_TRANSFORM_SCALE_Y, false, false},
    {"pad_top", LV_STYLE_PAD_TOP, false, false},
    {"pad_bottom", LV_STYLE_PAD_BOTTOM, false, false},
    {"pad_left", LV_STYLE_PAD_LEFT, false, false},
    {"pad_right", LV_STYLE_PAD_RIGHT, false, false},
    {"pad_row", LV_STYLE_PAD_ROW, false, false},
    {"pad_column", LV_STYLE_PAD_COLUMN, false, false},
    {"margin_top", LV_STYLE_MARGIN_TOP, false, false},
    {"margin_bottom", LV_STYLE_MARGIN_BOTTOM, false, false},
    {"margin_left", LV_STYLE_MARGIN_LEFT, false, false},
    {"margin_right", LV_STYLE_MARGIN_RIGHT, false, false},
    {"bg_color", LV_STYLE_BG_COLOR, true, false},
    {"bg_opa", LV_STYLE_BG_OPA, false, false},
    {"bg_grad_dir", LV_STYLE_BG_GRAD_DIR, false, false},
    {"bg_grad_color", LV_STYLE_BG_GRAD_COLOR, true, false},
    {"bg_grad_opa", LV_STYLE_BG_GRAD_OPA, false, false},
    {"bg_main_opa", LV_STYLE_BG_MAIN_OPA, false, false},
    {"bg_main_stop", LV_STYLE_BG_MAIN_STOP, false, false},
    {"bg_grad_stop", LV_STYLE_BG_GRAD_STOP, false, false},
    {"border_color", LV_STYLE_BORDER_COLOR, true, false},
    {"border_opa", LV_STYLE_BORDER_OPA, false, false},
    {"border_width", LV_STYLE_BORDER_WIDTH, false, false},
    {"radius", LV_STYLE_RADIUS, false, false},
    {"outline_color", LV_STYLE_OUTLINE_COLOR, true, false},
    {"outline_opa", LV_STYLE_OUTLINE_OPA, false, false},
    {"outline_width", LV_STYLE_OUTLINE_WIDTH, false, false},
    {"outline_pad", LV_STYLE_OUTLINE_PAD, false, false},
    {"shadow_offset_x", LV_STYLE_SHADOW_OFFSET_X, false, false},
    {"shadow_offset_y", LV_STYLE_SHADOW_OFFSET_Y, false, false},
    {"shadow_spread", LV_STYLE_SHADOW_SPREAD, false, false},
    {"shadow_color", LV_STYLE_SHADOW_COLOR, true, false},
    {"shadow_opa", LV_STYLE_SHADOW_OPA, false, false},
    {"shadow_width", LV_STYLE_SHADOW_WIDTH, false, false},
    {"opa_layered", LV_STYLE_OPA_LAYERED, false, false},
    {"opa", LV_STYLE_OPA, false, false},
    {"text_align", LV_STYLE_TEXT_ALIGN, false, false},
    {"line_color", LV_STYLE_LINE_COLOR, true, false},
    {"line_opa", LV_STYLE_LINE_OPA, false, false},
    {"line_width", LV_STYLE_LINE_WIDTH, false, false},
    {"line_rounded", LV_STYLE_LINE_ROUNDED, false, false},
    {"text_color", LV_STYLE_TEXT_COLOR, true, false},
    {"text_opa", LV_STYLE_TEXT_OPA, false, false},
    {"text_letter_space", LV_STYLE_TEXT_LETTER_SPACE, false, false},
    {"text_decor", LV_STYLE_TEXT_DECOR, false, false},
    {"text_outline_stroke_width", LV_STYLE_TEXT_OUTLINE_STROKE_WIDTH, false, false},
    {"text_outline_stroke_color", LV_STYLE_TEXT_OUTLINE_STROKE_COLOR, true, false},
    {"text_outline_stroke_opa", LV_STYLE_TEXT_OUTLINE_STROKE_OPA, false, false},
    {"blend_mode", LV_STYLE_BLEND_MODE, false, false},
    {"layout", LV_STYLE_LAYOUT, false, false},
    {"flex_grow", LV_STYLE_FLEX_GROW, false, false},
    {"flex_flow", LV_STYLE_FLEX_FLOW, false, false},
    {"flex_main_place", LV_STYLE_FLEX_MAIN_PLACE, false, false},
    {"flex_cross_place", LV_STYLE_FLEX_CROSS_PLACE, false, false},
    {"flex_track_place", LV_STYLE_FLEX_TRACK_PLACE, false, false},
    {"grid_column_dsc_array", LV_STYLE_GRID_COLUMN_DSC_ARRAY, false, false},
    {"grid_row_dsc_array", LV_STYLE_GRID_ROW_DSC_ARRAY, false, false},
    {"grid_cell_column_pos", LV_STYLE_GRID_CELL_COLUMN_POS, false, false},
    {"grid_cell_column_span", LV_STYLE_GRID_CELL_COLUMN_SPAN, false, false},
    {"grid_cell_row_pos", LV_STYLE_GRID_CELL_ROW_POS, false, false},
    {"grid_cell_row_span", LV_STYLE_GRID_CELL_ROW_SPAN, false, false},
    {"grid_cell_x_align", LV_STYLE_GRID_CELL_X_ALIGN, false, false},
    {"grid_cell_y_align", LV_STYLE_GRID_CELL_Y_ALIGN, false, false},
    {"font_size", LV_STYLE_TEXT_FONT, false, false},
    {"grid_column_align", LV_STYLE_GRID_COLUMN_ALIGN, false, false},
    {"grid_row_align", LV_STYLE_GRID_ROW_ALIGN, false, false},
};

bool hmi_style_resolve(hmi_style_slot_t *s, const char *key, const char *state) {
    static const struct { const char *name; lv_state_t value; } states[] = {
        {"", LV_STATE_DEFAULT}, {"default", LV_STATE_DEFAULT},
        {"pressed", LV_STATE_PRESSED}, {"checked", LV_STATE_CHECKED},
        {"disabled", LV_STATE_DISABLED}, {"focused", LV_STATE_FOCUSED},
        {"focus_key", LV_STATE_FOCUS_KEY}, {"hovered", LV_STATE_HOVERED},
        {"edited", LV_STATE_EDITED}, {"checked_pressed", LV_STATE_CHECKED|LV_STATE_PRESSED},
        {"checked_disabled", LV_STATE_CHECKED|LV_STATE_DISABLED},
    };
    if(!s || !key || !state) return false;
    *s = (hmi_style_slot_t){0};
    size_t i = 0;
    while(i < sizeof(states)/sizeof(*states) && strcmp(state, states[i].name)) i++;
    if(i == sizeof(states)/sizeof(*states)) return false;
    s->selector = LV_PART_MAIN | states[i].value;
    s->motion=sm_group(key);
    if(s->motion)return true;
    if(!strcmp(key, "image_tint")) {
        if(!image_tint) image_tint = lv_style_register_prop(0);
        s->prop = image_tint;
        return s->prop != LV_STYLE_PROP_INV;
    }
    if(!strcmp(key, "bg_grad_angle")) {
        if(!gradient_angle) gradient_angle = lv_style_register_prop(0);
        s->prop = gradient_angle;
        return s->prop != LV_STYLE_PROP_INV;
    }
    static const char *flow[]={"white_space","text_overflow","overflow_wrap"};
    for(int j=0;j<3;j++)if(!strcmp(key,flow[j])) {
        if(!flow_props[j])flow_props[j]=lv_style_register_prop(0);
        s->prop=flow_props[j];
        return s->prop!=LV_STYLE_PROP_INV;
    }
    static const char *corners[]={"radius_tl","radius_tr","radius_br","radius_bl"};
    for(int j=0;j<4;j++) if(!strcmp(key,corners[j])) {
        if(!corner_props[0]) {
            for(int k=0;k<4;k++)corner_props[k]=lv_style_register_prop(LV_STYLE_PROP_FLAG_EXT_DRAW_UPDATE);
        }
        s->prop=corner_props[j];
        return s->prop!=LV_STYLE_PROP_INV;
    }
    if(!strcmp(key,"hidden")) s->flag = LV_OBJ_FLAG_HIDDEN;
    if(!strcmp(key,"ignore_layout")) s->flag = LV_OBJ_FLAG_IGNORE_LAYOUT;
    if(s->flag) return states[i].value == LV_STATE_DEFAULT;
    size_t n = strlen(key);
    s->percent = n > 4 && !strcmp(key+n-4,"_pct");
    s->dynamic_length = n > 4 && !strcmp(key+n-4,"_len");
    if(s->percent || s->dynamic_length) n -= 4;
    for(i=0; i < sizeof(entries)/sizeof(*entries); i++){
        const entry_t *e = entries+i;
        if(strlen(e->key) != n || strncmp(key,e->key,n)) continue;
        if((s->percent || s->dynamic_length) && !e->percent) return false;
        s->prop = e->prop;
        s->color = e->color;
        return true;
    }
    return false;
}

// Circular sliders use the same compiled background slots as linear sliders.
// Resolve once, leaving the rectangle behind the arc and its center transparent.
void hmi_style_arc(hmi_style_slot_t *s) {
    lv_part_t part=s->selector&LV_PART_ANY;
    if(part!=LV_PART_MAIN && part!=LV_PART_INDICATOR)return;
    if(s->prop==LV_STYLE_BG_COLOR)s->prop=LV_STYLE_ARC_COLOR;
    else if(s->prop==LV_STYLE_BG_OPA)s->prop=LV_STYLE_ARC_OPA;
    else if(s->motion==SM_BG)s->motion=SM_ARC;
    else if(s->motion==SM_LOOP)s->motion=SM_ARC_LOOP;
}

bool hmi_style_apply(lv_obj_t *obj, const hmi_style_slot_t *s, int32_t value) {
    if(!obj || !s) return false;
    if(s->flag){
        if(s->flag == LV_OBJ_FLAG_HIDDEN) lv_obj_set_hidden(obj,value != 0);
        else lv_obj_set_ignore_layout(obj,value != 0);
        return true;
    }
    if(!s->prop || s->prop == LV_STYLE_TEXT_FONT ||
       s->prop == LV_STYLE_GRID_ROW_DSC_ARRAY || s->prop == LV_STYLE_GRID_COLUMN_DSC_ARRAY) return false;
    lv_style_value_t v = {0};
    if(corner_props[0] && s->prop>=corner_props[0] && s->prop<=corner_props[3]){
        if(value<0 || (s->selector & LV_PART_ANY)!=LV_PART_MAIN) return false;
        if(!lv_obj_get_user_flag(obj,3)){
            lv_obj_set_user_flag(obj,3,true);
            lv_obj_set_style_clip_corner(obj,true,LV_PART_MAIN);
            lv_obj_set_adv_hittest(obj,true);
            lv_obj_add_event_cb(obj,corner_hit,LV_EVENT_HIT_TEST,NULL);
            lv_obj_add_event_cb(obj,corner_extent,LV_EVENT_REFR_EXT_DRAW_SIZE,NULL);
        }
    }
    if(s->prop == image_tint) {
        if(!lv_obj_check_type(obj,&lv_image_class)) return false;
        if(!lv_obj_get_user_flag(obj,2)) {
            lv_obj_set_user_flag(obj,2,true);
            lv_obj_set_send_draw_task_events(obj,true);
            lv_obj_add_event_cb(obj,tint_image_task,LV_EVENT_DRAW_TASK_ADDED,NULL);
        }
    }
    if(s->color) v.color = lv_color_hex((uint32_t)value);
    // See csslv.PercentTag. Static and legacy pixel routes are unchanged.
    else if(s->dynamic_length && value >= (1<<24)-1000 && value <= (1<<24)+1000)
        v.num = LV_PCT(value-(1<<24));
    else v.num = s->percent ? LV_PCT(value) : value;
    lv_obj_set_local_style_prop(obj,s->prop,v,s->selector);
    sm_dirty(obj,s->prop);
    return true;
}

bool hmi_style_grid(lv_obj_t *obj, const hmi_style_slot_t *s, const char *tracks, int32_t storage[65]) {
    if(!obj || !s || !tracks || !storage ||
       (s->prop != LV_STYLE_GRID_COLUMN_DSC_ARRAY && s->prop != LV_STYLE_GRID_ROW_DSC_ARRAY)) return false;
    int32_t tmp[65];
    size_t n = 0;
    for(;;){
        char *end;
        long v = strtol(tracks,&end,10);
        if(n == 64 || tracks == end || v < -100 || v > 1000000) return false;
        tmp[n++] = v == -100 ? LV_GRID_CONTENT : v < 0 ? LV_GRID_FR(-v) : (int32_t)v;
        if(!*end) break;
        if(*end != ',') return false;
        tracks = end+1;
    }
    tmp[n++] = LV_GRID_TEMPLATE_LAST;
    memcpy(storage,tmp,n*sizeof(*tmp));
    lv_obj_set_local_style_prop(obj,s->prop,(lv_style_value_t){.ptr=storage},s->selector);
    return true;
}

bool hmi_style_font(lv_obj_t *obj, const hmi_style_slot_t *s, const lv_font_t *font) {
    if(!obj || !s || !font || s->prop != LV_STYLE_TEXT_FONT) return false;
    lv_obj_set_style_text_font(obj,font,s->selector);
    return true;
}

#include "style_motion.inc"
#include "carousel.inc"
