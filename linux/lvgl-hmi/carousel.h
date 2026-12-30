#pragma once
#include "style_motion.h"
#include "src/misc/lv_text_private.h"
#define TC_MAGIC "\036TC1:"
typedef struct tc_track tc_track_t;
static inline bool tc_encoded(const char *s){return s && !strncmp(s,TC_MAGIC,5);}
typedef void (*tc_change_t)(tc_track_t *);
enum { TC_LABEL, TC_HINT, TC_EMPTY, TC_KEY };
struct tc_track {
    sm_job_t job;
    tc_track_t *next, **prev;
    void *host;
    tc_change_t change;
    struct tc_list *list;
    char *old;
    uint32_t due,start,rest;
    unsigned kind,idx,progress;
    lv_area_t clip;
    bool paused,started,painting;
};
const char *tc_current(const tc_track_t *t);
bool tc_update(tc_track_t *t,const char *raw);
void tc_clear(tc_track_t *t);
void tc_visible(tc_track_t *t,const lv_area_t *area);
void tc_extent(const tc_track_t *t,lv_point_t *size,const lv_font_t *font,lv_text_attributes_t attr);
void tc_paint(tc_track_t *t,lv_layer_t *layer,lv_draw_label_dsc_t *d,const lv_area_t *area);
uint32_t tc_poll(uint32_t now,uint32_t wait);
tc_track_t *tc_get(lv_obj_t *o);
const char *tc_bind(lv_obj_t *o,const char *raw,unsigned kind,tc_change_t change,void *host);
void tc_label(lv_obj_t *o,const char *raw);
