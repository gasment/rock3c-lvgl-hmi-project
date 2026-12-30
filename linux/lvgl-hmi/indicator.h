#pragma once
#include "lvgl.h"

// Local coordinates follow their owner through scrolling and visibility animations.
typedef struct {
    lv_area_t area;
    int alpha, scale;
} indicator_pose_t;
typedef struct indicator {
    lv_obj_t *owner;
    uint32_t effects, duration, easing, scale, start, target;
    int32_t padding;
    bool running, entering;
    indicator_pose_t from, current, outgoing;
    lv_area_t destination;
    struct indicator *next;
} indicator_t;
unsigned indicator_active(void);
void indicator_tick(uint32_t now);
void indicator_stop(indicator_t *a);
void indicator_to(indicator_t *a, uint32_t target, lv_area_t rect, lv_area_t origin);
lv_area_t indicator_bounds(indicator_pose_t pose);
