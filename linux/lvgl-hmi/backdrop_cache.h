#pragma once
#include "lvgl.h"

#if LV_USE_DRAW_NANOVG
struct _lv_draw_nanovg_unit_t;
void hmi_backdrop_init(struct _lv_draw_nanovg_unit_t *unit);
void hmi_backdrop_prepare(lv_display_t *display);
void hmi_backdrop_set(lv_obj_t *mask);
lv_obj_t *hmi_backdrop_cover(lv_display_t *display, lv_layer_t *layer);
bool hmi_backdrop_draw(lv_draw_task_t *task, const lv_draw_blur_dsc_t *dsc, const lv_area_t *area);
void hmi_backdrop_destroy(void);
#elif defined(HMI_TEST_BACKDROP)
void hmi_backdrop_prepare(lv_display_t *display);
void hmi_backdrop_set(lv_obj_t *mask);
#else
static inline void hmi_backdrop_prepare(lv_display_t *display) { (void)display; }
static inline void hmi_backdrop_set(lv_obj_t *mask) { (void)mask; }
#endif
