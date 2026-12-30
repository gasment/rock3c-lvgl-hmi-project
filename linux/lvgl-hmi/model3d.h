#pragma once
#include "lvgl.h"
#ifdef HMI_MODEL_WIDGET
struct hmi_model;
enum { MODEL_CAMERA_OP=34, MODEL_SHOW_MARKERS=1, MODEL_CUSTOM=2, MODEL_AUTO=4, MODEL_HIDE=8 };
enum { MODEL_AMBIENT_LEVEL = 9 }; // 0 night, 1..8 device slots
struct hmi_model *model_load(const char *path,const char *view,unsigned flags,const uint32_t config[5],unsigned count,char ids[][32],uint32_t *actions);
lv_obj_t *model_create(struct hmi_model *m,lv_obj_t *parent);
bool model_update(struct hmi_model *m,unsigned item,const char *value);
unsigned model_touch(struct hmi_model *m,lv_event_code_t code,lv_point_t pt,bool sampled);
bool model_dragging(const struct hmi_model *m);
bool model_sample(struct hmi_model *m,float x,float y,uint64_t now,bool reset);
bool model_pose(const struct hmi_model *m,float *yaw,float *pitch,unsigned *draws);
const char *model_anchor(struct hmi_model *m);
void model_cancel(struct hmi_model *m);
bool model_command(struct hmi_model *m,const char *body,size_t size,uint32_t now);
uint32_t models_poll(uint32_t wait);
unsigned models_active(void);
void models_tick(void);
void models_frame(void);
void models_shutdown(void);
int models_check(lv_display_t *d,const char *path);
#else
#define models_poll(wait) (wait)
#define models_active() 0u
#define models_tick() ((void)0)
#endif
