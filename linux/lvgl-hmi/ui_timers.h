#pragma once
#include "lvgl.h"

/* LVGL resumes its display timer on every invalidation, including those
 * issued by a pressed input's read timer inside lv_timer_handler(). Pause
 * it again in this later listener. Otherwise the same timer pass can
 * present a stale frame before the DRM loop prepares the scene. */
static inline void ui_request_refresh(lv_event_t *event){
    lv_display_t *display=lv_event_get_target(event);
    lv_timer_pause(lv_display_get_refr_timer(display));
    bool *dirty=lv_event_get_user_data(event);
    *dirty=true;
}

// LVGL clears its cached wait on create, resume, ready, reset or period
// change. The DRM poll loop must not sleep through a newly armed timer.
// Presentation remains owned by the flip loop, never by lv_timer_handler.
static inline uint64_t ui_timer_deadline(lv_timer_t *refresh,uint64_t now,uint64_t due){
    if(now<due && lv_timer_get_time_until_next()!=0)return due;
    lv_timer_pause(refresh);
    uint32_t wait=lv_timer_handler();
    return wait==LV_NO_TIMER_READY ? UINT64_MAX : now+(wait?wait:1u);
}
