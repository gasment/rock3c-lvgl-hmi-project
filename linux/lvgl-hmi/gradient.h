#pragma once
#include "lvgl.h"
#include <math.h>

int32_t hmi_gradient_angle(const lv_obj_t *obj, lv_part_t part);

typedef struct {
    float x, y; /* vector from the 0% stop to the 100% stop */
} hmi_gradient_vector_t;

/* CSS uses clockwise millidegrees from north. Corner keywords use the
 * perpendicular to the other diagonal, which changes with aspect ratio. */
static inline hmi_gradient_vector_t hmi_gradient_vector(int32_t angle, int w, int h) {
    if(angle == 90000) return (hmi_gradient_vector_t){w, 0};
    if(angle == 180000) return (hmi_gradient_vector_t){0, h};
    float dx, dy;
    if(angle < 0) {
        float norm = hypotf(w, h);
        dx = (angle == -1 || angle == -4 ? h : -h) / norm;
        dy = (angle == -1 || angle == -2 ? w : -w) / norm;
    } else {
        float rad = angle * (3.14159265358979323846f / 180000.f);
        dx = sinf(rad);
        dy = -cosf(rad);
    }
    float span = fabsf(w * dx) + fabsf(h * dy);
    return (hmi_gradient_vector_t){dx * span, dy * span};
}

#if LV_USE_DRAW_NANOVG
#include "src/libs/nanovg/nanovg.h"

static inline NVGcolor hmi_gradient_color(const lv_grad_stop_t *stop, lv_opa_t opa) {
    return nvgRGBA(stop->color.red, stop->color.green, stop->color.blue,
                   (stop->opa * opa + 127) / 255);
}

static inline bool hmi_gradient_paint(NVGcontext *vg, const lv_draw_fill_dsc_t *dsc, const lv_area_t *area) {
    const lv_grad_dsc_t *g = &dsc->grad;
    if(g->stops_count != 2) return false;
    int32_t angle;
    switch(g->dir) {
        case LV_GRAD_DIR_VER: angle = 180000; break;
        case LV_GRAD_DIR_HOR: angle = 90000; break;
        case LV_GRAD_DIR_LINEAR:
            angle = dsc->base.id1==0x534d4752u ? (int32_t)dsc->base.id2 : hmi_gradient_angle(dsc->base.obj, dsc->base.part);
            break;
        default: return false;
    }
    int w = lv_area_get_width(area), h = lv_area_get_height(area);
    if(w <= 0 || h <= 0) return false;
    /* Single NanoVG draw thread. Translation and recoloring reuse the vector. */
    static struct { int32_t angle, w, h; hmi_gradient_vector_t v; } cache[16];
    unsigned i = ((unsigned)angle * 31u + w * 17u + h) % 16u;
    if(cache[i].angle != angle || cache[i].w != w || cache[i].h != h) {
        cache[i].v = hmi_gradient_vector(angle, w, h);
        cache[i].angle = angle;
        cache[i].w = w;
        cache[i].h = h;
    }
    hmi_gradient_vector_t v = cache[i].v;
    float cx = area->x1 + w * 0.5f, cy = area->y1 + h * 0.5f;
    float lo = g->stops[0].frac / 255.f - 0.5f;
    float hi = g->stops[1].frac / 255.f - 0.5f;
    if(hi <= lo) { /* keep the direction for coincident stops */
        float half = 0.5f / hypotf(v.x, v.y);
        hi = lo + half;
        lo -= half;
    }
    NVGpaint paint = nvgLinearGradient(vg, cx + lo * v.x, cy + lo * v.y,
                                      cx + hi * v.x, cy + hi * v.y,
                                      hmi_gradient_color(&g->stops[0], dsc->opa),
                                      hmi_gradient_color(&g->stops[1], dsc->opa));
    nvgPathWinding(vg, NVG_CCW);
    nvgGlobalCompositeOperation(vg, NVG_SOURCE_OVER);
    nvgFillPaint(vg, paint);
    nvgFill(vg);
    return true;
}
#endif
