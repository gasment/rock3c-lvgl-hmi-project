#pragma once
#include "lvgl.h"
// Match backend/scene/capacity.go and client/main.go. No SCN format change.
#define HMI_MAX_DYNAMIC_ROUTES 16384u
#define HMI_MAX_STATIC_ROUTES 32768u
#define HMI_MAX_BATCH_TEXT (24u << 20)
typedef struct {
    lv_obj_t *views[2], *buttons[2];
    unsigned objects, channels, routes;
} hmi_scene_t;
bool scene_load(lv_obj_t *root, hmi_scene_t *s, lv_event_cb_t navigate);
unsigned scene_active_motions(void);
bool scene_prefetch_ready(void);
bool scene_animating(uint32_t now);
void scene_tick_motions(uint32_t now);
int scene_action_fd(void);
void scene_swipe_cancel(void);
bool scene_swipe_sample(int x,int y,bool begin,bool up,bool multi);
void scene_touch_cancel(void);
void scene_touch_clock(uint64_t source_us,bool multi);
bool scene_touch_pending(void);
bool scene_model_dragging(void);
void scene_touch_frame(uint64_t frame_us);
bool scene_touch_pose(float *yaw,float *pitch,unsigned *draws);
bool scene_sensitive(void);
uint32_t scene_action_wait_ms(void);
uint32_t scene_action_tick(uint32_t now, bool (*navigate)(unsigned,bool,uint32_t));
bool scene_receive(uint32_t count);
void scene_publish(void);
void scene_swap(void);
void scene_apply(uint32_t readings[64]);
void scene_prepare_gpu(void);
