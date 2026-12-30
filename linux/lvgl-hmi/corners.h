#pragma once
#include "lvgl.h"
#include <math.h>

/* CSS overlap rule. Scale all corners together, including asymmetric pairs. */
static inline void hmi_normalize(float r[4], float w, float h) {
    float scale = 1.f;
    for (int i = 0; i < 4; i++) {
        float sum = r[i] + r[(i + 1) % 4], edge = (i % 2) ? h : w;
        if (sum > edge && sum > 0)
            scale = fminf(scale, fmaxf(0, edge) / sum);
    }
    for (int i = 0; i < 4; i++)
        r[i] *= scale;
}
bool hmi_radii(lv_obj_t *obj, float r[4]);
bool hmi_corner_contains(lv_obj_t *obj, const lv_point_t *point);

#if LV_USE_DRAW_NANOVG
#include "src/libs/nanovg/nanovg.h"
bool hmi_corner_path(NVGcontext *vg, lv_obj_t *obj, float x, float y, float w, float h, float inset);
bool hmi_corner_shadow(NVGcontext *vg, lv_obj_t *obj, const lv_area_t *area,
                       const lv_draw_box_shadow_dsc_t *dsc, NVGcolor color);
void hmi_corner_flush(NVGcontext *vg, bool destroy);
void hmi_corner_report(void);
int hmi_corner_fd(void);
void hmi_corner_commit(void);
#endif
