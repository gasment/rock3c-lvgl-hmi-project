// Relative cost of extra native shadow objects. Offscreen software backend.
// This is a workload probe, not an implementation of CSS shadow composition.
#define _POSIX_C_SOURCE 200809L
#include "lvgl.h"
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <time.h>

enum { W=480, H=320, CARDS=12, SAMPLES=120 };
static uint32_t buffer[W*H];
static unsigned frames;
static void flush(lv_display_t *d,const lv_area_t *a,uint8_t *p) {
    (void)a;
    (void)p;
    frames++;
    lv_display_flush_ready(d);
}
static uint64_t now_ns(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC,&t);
    return (uint64_t)t.tv_sec*1000000000+t.tv_nsec;
}
static int compare(const void *a,const void *b) {
    uint64_t x=*(const uint64_t*)a, y=*(const uint64_t*)b;
    return (x>y)-(x<y);
}
static size_t used(void) {
    lv_mem_monitor_t m;
    lv_mem_monitor(&m);
    return m.total_size-m.free_size;
}
int main(void) {
    lv_init();
    lv_display_t *display=lv_display_create(W,H);
    lv_display_set_buffers(display,buffer,NULL,sizeof(buffer),LV_DISPLAY_RENDER_MODE_FULL);
    lv_display_set_flush_cb(display,flush);
    lv_obj_t *root=lv_screen_active();
    lv_refr_now(display);
    for(int layers=1;layers<=3;layers++){
        size_t start=used();
        for(int i=0;i<CARDS;i++){
            for(int j=layers-1;j>=0;j--){
                lv_obj_t *o=lv_obj_create(root);
                lv_obj_remove_style_all(o);
                lv_obj_set_clickable(o,false);
                lv_obj_set_size(o,96,78);
                lv_obj_set_pos(o,12+(i%4)*120,12+(i/4)*106);
                lv_obj_set_style_radius(o,10,0);
                lv_obj_set_style_bg_color(o,lv_color_hex(0x345678),0);
                lv_obj_set_style_bg_opa(o,j?0:255,0);
                lv_obj_set_style_shadow_width(o,8,0);
                lv_obj_set_style_shadow_offset_y(o,2*(j+1),0);
                lv_obj_set_style_shadow_opa(o,100,0);
            }
        }
        uint64_t samples[SAMPLES];
        for(int i=-10;i<SAMPLES;i++){
            unsigned before=frames;
            lv_obj_invalidate(root);
            uint64_t t=now_ns();
            lv_refr_now(display);
            if(i>=0) samples[i]=now_ns()-t;
            assert(frames>before);
        }
        qsort(samples,SAMPLES,sizeof(*samples),compare);
        printf("objects=%d heap_delta=%zu median_us=%.1f p95_us=%.1f\n",
               CARDS*layers,used()-start,samples[SAMPLES/2]/1e3,samples[113]/1e3);
        lv_obj_clean(root);
        lv_refr_now(display);
    }
    lv_display_delete(display);
    lv_deinit();
}
