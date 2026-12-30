#pragma once
#include "lvgl.h"
typedef struct slot resource_part_t;
resource_part_t *resource_part_create(lv_obj_t *owner,int w,int h,int fit);
void resource_part_destroy(resource_part_t *s);
bool resource_transition(lv_obj_t *o,resource_part_t *part,unsigned timing);
bool resource_image_loop(lv_obj_t *o,lv_style_selector_t selector,unsigned code);
bool resource_part_valid(const char *id);
bool resource_part_source(resource_part_t *s,const char *id);
bool resource_part_control(resource_part_t *s,unsigned op,int n);
void resource_part_hidden(resource_part_t *s,bool hidden);
void resource_part_draw(resource_part_t *s,lv_layer_t *layer,const lv_area_t *box,lv_opa_t opacity,int32_t tint,unsigned strength);
const char *resource_model_path(const char *id);
bool resources_load(uint32_t count);
int resources_fd(void);
uint32_t resources_tick(uint32_t now);
bool resources_full_rate(uint32_t period_ns);
void resources_report(void);
bool resource_control(lv_obj_t *obj,unsigned op,int n);
void resources_commit(void);
bool resource_set(lv_obj_t *o, const char *key, const char *id, int value);
bool resource_auto_size(lv_obj_t *obj,unsigned flags);
int resource_font_leading_x2(const lv_font_t *font);
bool resource_font_size(lv_obj_t *o, int size, uint32_t selector);
const lv_font_t *resource_font_styled(const lv_font_t *base,const char *id,int size,int weight,bool italic);
const lv_font_t *resource_font_variant(const lv_font_t *base, const char *id, int size, int weight);
void resources_prepare_gpu(void);
