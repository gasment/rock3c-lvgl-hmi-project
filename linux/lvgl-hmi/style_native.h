#pragma once
#include "lvgl.h"

// Resolve once per route. Object, font and track storage belong to the scene.
typedef struct {
    lv_style_prop_t prop;
    lv_style_selector_t selector;
    lv_obj_flag_t flag;
    unsigned motion;
    bool color, percent, dynamic_length;
} hmi_style_slot_t;

bool hmi_style_resolve(hmi_style_slot_t *slot, const char *property, const char *state);
void hmi_style_arc(hmi_style_slot_t *slot);
int hmi_text_flow(lv_obj_t *obj,unsigned index);
bool hmi_style_apply(lv_obj_t *obj, const hmi_style_slot_t *slot, int32_t value);
bool hmi_style_grid(lv_obj_t *obj, const hmi_style_slot_t *slot, const char *tracks, int32_t storage[65]);
bool hmi_style_font(lv_obj_t *obj, const hmi_style_slot_t *slot, const lv_font_t *font);
