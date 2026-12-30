#pragma once
#include "lvgl.h"
#include "indicator.h"
#include "content_layout.h"
#include <stdio.h>
typedef struct matrix matrix_t;
void bm_disable(matrix_t *m, bool disabled);
void bm_fit(matrix_t *m,unsigned axes);
typedef enum {
    BM_INVALID,
    BM_TEXT,
    BM_WIDTH,
    BM_HIDDEN,
    BM_DISABLED,
    BM_CHECKABLE,
    BM_CHECKED,
    BM_SELECTED,
    BM_GROUP,
    BM_SRC,
    BM_ON,
    BM_PRESS,
    BM_OFF,
    BM_TEXT2 = 13,
    BM_PLAY = 14,
    BM_LOOP,
    BM_SPEED,
    BM_START,
    BM_HIDE,
    BM_ENABLE,
    BM_TEXT3,
    BM_TEXT4,
    BM_POINT // followed by a zero-based coordinate index
} bm_field_t;
static inline int bm_text_index(bm_field_t field) {
    if(field==BM_TEXT)return 0;
    if(field==BM_TEXT2)return 1;
    return field>=BM_TEXT3 && field<=BM_TEXT4 ? 2+(int)field-BM_TEXT3 : -1;
}
// Shared by lv_line and the virtual line slot of a key.
static inline int line_coordinate(const char *key,unsigned count) {
    const char *p=key+5; // caller matched the "point" prefix
    if(*p<'0' || *p>'9' || (*p=='0' && p[1]!='_'))return -1;
    unsigned index=0;
    while(*p>='0' && *p<='9'){
        index=index*10+(unsigned)(*p++-'0');
        if(index>=count)return -1;
    }
    if(*p!='_' || (p[1]!='x' && p[1]!='y') || p[2])return -1;
    return (int)(2*index+(p[1]=='y'));
}
matrix_t *bm_create(lv_obj_t *parent, FILE *input, uint32_t length);
lv_obj_t *bm_obj(matrix_t *m);
lv_obj_t *bm_host(matrix_t *m);
unsigned bm_scroll(matrix_t *m);
bool bm_bind_empty(matrix_t *m,unsigned id,void (*show)(unsigned,bool));
// Header, two text/image snapshots, and one NUL between consecutive fields.
#define BM_EVENT_MAX (13+2*(CONTENT_TEXTS*(1024+1)+96)-1)
size_t bm_action_snapshot(matrix_t *m,unsigned item,uint32_t revision,char out[BM_EVENT_MAX],bool released);
static inline size_t bm_event_snapshot(matrix_t *m,unsigned item,uint32_t revision,char out[BM_EVENT_MAX]){
    return bm_action_snapshot(m,item,revision,out,false);
}
bm_field_t bm_route(matrix_t *m, uint32_t item, const char *key);
bool bm_set(matrix_t *m, uint32_t item, bm_field_t field, int32_t n, const char *text);
typedef struct { uint8_t part, state, property; } bm_style_route_t;
bool bm_style_route(matrix_t *m,unsigned item,const char *part,const char *state,const char *key,bm_style_route_t *out);
bool bm_style_apply(matrix_t *m,unsigned item,bm_style_route_t route,int32_t value,const char *text);
void bm_flush(void);
unsigned bm_scrolling(void);
void bm_scroll_tick(uint32_t now);
uint32_t bm_action(matrix_t *m, uint32_t index, uint32_t *hold);
void bm_release(matrix_t *m,unsigned tapped);
uint32_t bm_poll(uint32_t now,uint32_t wait);
void bm_cancel(matrix_t *m);
void bm_hide(matrix_t *m);

typedef void (*bm_text_visitor_t)(const lv_font_t *, const char *, unsigned *);
void bm_visit_text(matrix_t *m, bm_text_visitor_t visit, unsigned *budget);
