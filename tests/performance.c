// Local LVGL + real sequenced-packet IPC. Synthetic KMS timing, no hardware calls.
#define _POSIX_C_SOURCE 200809L
#include "lvgl.h"
#include <unistd.h>
#include <stdint.h>
#include <errno.h>
#include <stdlib.h>
#include <string.h>
#include <stdio.h>
#include <time.h>
#include <assert.h>
#include "performance.inc"

static uint32_t pixels[240][640];
static void flush(lv_display_t *d,const lv_area_t *area,uint8_t *buf) {
    (void)area; (void)buf;
    lv_display_flush_ready(d);
}
static uint64_t clock_us(void){
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC,&t);
    return (uint64_t)t.tv_sec*1000000+t.tv_nsec/1000;
}

int main(void){
    lv_init();
    lv_display_t *d=lv_display_create(640,240);
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof pixels,LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,flush);
    lv_obj_t *sys=lv_display_get_layer_sys(d);
    lv_point_t pt={610,21};
    // A quiet display with outstanding demand is not a healthy idle screen.
    perf.end=2000000;
    perf.last_frame=100000;
    perf.last_demand=true;
    perf_before_draw(d,600000,false,false);
    assert(perf.synthetic && !perf.idle && perf.stalled);
    assert(strstr(lv_label_get_text(perf.label),"0.00 FPS") && strstr(lv_label_get_text(perf.label),"STALL"));
    perf.gap=true;
    perf_before_draw(d,610000,true,false);
    assert(strstr(lv_label_get_text(perf.label),"-- FPS") && strstr(lv_label_get_text(perf.label),"GAP"));
    lv_obj_delete(perf.label);
    memset(&perf,0,sizeof perf);
    perf_drag_t drag={0};
    perf_drag_input(&drag,100000,true);
    perf_drag_submit(&drag,102000,true,180,20,1);
    perf_drag_input(&drag,116000,true);
    assert(perf_drag_flip(&drag,120000)==((20000u<<16)|256|PERF_DRAG|PERF_DRAG_START));
    perf_drag_submit(&drag,121000,true,-180,20,2);
    perf_drag_input(&drag,0,false);
    assert(perf_drag_flip(&drag,135000)==((19000u<<16)|256|PERF_DRAG|PERF_REDRAW));
    perf_drag_input(&drag,160000,true);
    perf_drag_submit(&drag,162000,true,20,30,3);
    assert(perf_drag_flip(&drag,240000)==((65535u<<16)|256|PERF_DRAG|PERF_DRAG_START));
    perf_drag_submit(&drag,245000,true,20,30,3);
    assert(!perf_drag_flip(&drag,247000));
    perf_drag_window_t window={0};
    for(unsigned j=0;j<=300;j++)
        perf_drag_record(&window,j*10000,PERF_DRAG|(j%2?PERF_POSE:0));
    assert(window.count==101 && window.changes==50);
    perf_drag_record(&window,5000000,PERF_DRAG|PERF_POSE);
    assert(window.count==1 && !window.changes);
    perf_fd=3;
    perf_period_ns=16645000;
    int runs=0;
    uint64_t next=0,begin=0;
    unsigned seq=0;
    bool feedback=false;
    while(perf_fd>=0){
        uint64_t now=clock_us();
        bool started=perf.end!=0;
        perf_control(now);
        if(!started && perf.end){
            runs++;
            begin=now;
            next=now+16645;
            feedback=false;
            perf_before_draw(d,now,false,false);
            assert(perf.synthetic && perf.idle);
            const char *text=lv_label_get_text(perf.label);
            assert(strstr(text,"60.08 FPS") && strstr(text,"16.64 ms") && strstr(text,"DRAW    --"));
            lv_refr_now(d);
            assert(lv_obj_get_parent(perf.label)==sys && lv_obj_get_x(perf.label)==398 && lv_obj_get_y(perf.label)==0);
            assert(!lv_indev_search_obj(sys,&pt));
            assert((pixels[0][639]&0xffffff)==0);
            for(int line=0;line<3;line++){
                int ink=0;
                for(int y=6+19*line;y<22+19*line;y++)for(int x=405;x<636;x++)
                    if((pixels[y][x]&0xffffff)==0xffffff)ink++;
                assert(ink>5);
            }
        }
        if(started && !perf.end){
            assert(!perf.label && !lv_obj_get_child_count(sys));
            if(runs==1 && now>=begin+900000)assert(feedback);
            puts("OVERLAY_REMOVED");
            fflush(stdout);
        }
        if(perf.end){
            assert(perf_deadline()<=((perf.end+999)/1000));
            bool dirty=runs!=2 && now>=next;
            perf_before_draw(d,now,dirty,true);
            if(dirty){
                perf.pending_us=8000+seq%6*1000;
                perf.pending_demand=perf.demand;
                if(perf.drag_v1 && runs==1){
                    perf_drag_input(&perf.drag,next-12000,true);
                    perf_drag_submit(&perf.drag,next-11000,true,(float)(seq/2),30,seq+1);
                }
                perf_flip(++seq,next);
                next+=16645;
                if(perf.fps100==6008 && perf.p95 && strstr(lv_label_get_text(perf.label),"60.08 FPS"))feedback=true;
                lv_refr_now(d);
                if(perf.drag_v1 && runs==1 && now>begin+600000){
                    assert(strstr(lv_label_get_text(perf.label),"FLIP 60.1  3D"));
                    assert(!lv_indev_search_obj(sys,&pt));
                }
            }
            if(runs==2){
                assert(perf.synthetic && perf.idle && !perf.count);
                assert(strstr(lv_label_get_text(perf.label),"60.08 FPS"));
            }
        }
        struct timespec ts={0,2000000};
        nanosleep(&ts,NULL);
    }
    lv_display_delete(d);
    return 0;
}
