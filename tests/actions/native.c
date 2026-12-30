#include "scene.h"
#include "backdrop_cache.h"
#include "transition_gl.h"
#include <assert.h>
#include <stdio.h>
#include <unistd.h>

static lv_obj_t *cached;
static unsigned invalidations, preparations;
void hmi_backdrop_set(lv_obj_t *mask) { cached=mask; invalidations++; }
void hmi_backdrop_prepare(lv_display_t *display) { assert(display); preparations++; }

bool transition_gl_add_item(unsigned page,transition_item_type_t type,unsigned channel,int x,int y,int w,int h,uint32_t color){
    (void)page;(void)type;(void)channel;(void)x;(void)y;(void)w;(void)h;(void)color;
    return false;
}

static void pump_until(lv_obj_t *o,bool hidden){
    for(int i=0;i<1500 && lv_obj_is_hidden(o)!=hidden;i++){
        scene_action_tick(lv_tick_get(),NULL);
        usleep(1000);
    }
    assert(lv_obj_is_hidden(o)==hidden);
}
static void condition(void){
    uint32_t values[64]={0};
    assert(scene_receive(1));
    scene_publish();
    scene_swap();
    scene_apply(values);
}
static void advance(unsigned ms){
    lv_tick_inc(ms);
    scene_tick_motions(lv_tick_get());
}
static void finish_enter(lv_obj_t *mask, lv_obj_t *dialog){
    assert(!lv_obj_is_hidden(mask) && lv_obj_is_hidden(dialog));
    assert(scene_active_motions() && !lv_obj_get_style_bg_opa(mask,0));
    advance(60);
    assert(lv_obj_is_hidden(dialog) && lv_obj_get_style_bg_opa(mask,0)==64);
    assert(lv_obj_get_style_blur_radius(mask,0)==4);
    advance(60);
    assert(!lv_obj_is_hidden(dialog) && lv_obj_get_style_bg_opa(mask,0)==128);
    assert(lv_obj_get_style_translate_x(dialog,0)==-60);
    advance(100);
    assert(lv_obj_get_style_translate_x(dialog,0)==0);
}
static void finish_exit(lv_obj_t *mask, lv_obj_t *dialog){
    assert(scene_active_motions() && !lv_obj_is_hidden(mask));
    advance(160);
    assert(lv_obj_is_hidden(dialog) && !lv_obj_is_hidden(mask));
    assert(scene_active_motions() && lv_obj_get_style_bg_opa(mask,0)==128);
    advance(60);
    assert(!lv_obj_is_hidden(mask) && lv_obj_get_style_bg_opa(mask,0)==64);
    assert(lv_obj_get_style_blur_radius(mask,0)==4);
    advance(60);
    assert(lv_obj_is_hidden(mask) && lv_obj_is_hidden(dialog));
    assert(!lv_obj_get_style_blur_radius(mask,0));
}

int main(void){
    lv_init();
    lv_display_t *display=lv_display_create(1280,800);
    lv_timer_pause(lv_display_get_refr_timer(display));
    lv_obj_t *root=lv_screen_active(),*top=lv_display_get_layer_top(display);
    hmi_scene_t scene={0};
    assert(scene_load(root,&scene,NULL));
    assert(preparations==1 && !cached);
    uint32_t readings[64]={0};
    scene_apply(readings);
    scene_action_tick(lv_tick_get(),NULL);
    lv_obj_update_layout(root);
    condition(); // Initial false. Action may still open it.
    lv_obj_t *first=lv_obj_get_child(root,0),*second=lv_obj_get_child(root,1),*popup=lv_obj_get_child(top,0);
    assert(first&&second&&popup&&lv_obj_is_clickable(first));
    assert(!lv_obj_is_hidden(first)&&lv_obj_is_hidden(second)&&lv_obj_is_hidden(popup));
    // Only the left edge is enabled. Reject diagonal, timeout, multi-touch,
    // cancellation and a scroll which owns this axis.
    assert(!scene_swipe_sample(40,400,true,false,false));
    assert(!scene_swipe_sample(300,400,false,true,false));
    assert(!scene_swipe_sample(5,400,true,false,false));
    assert(!scene_swipe_sample(100,490,false,true,false));
    assert(!scene_swipe_sample(5,400,true,false,false));
    lv_tick_inc(610);
    assert(!scene_swipe_sample(140,400,false,true,false));
    assert(!scene_swipe_sample(5,400,true,false,false));
    assert(!scene_swipe_sample(60,400,false,false,true));
    assert(!scene_swipe_sample(150,400,false,true,false));
    assert(!scene_swipe_sample(5,400,true,false,false));
    scene_swipe_cancel();
    assert(!scene_swipe_sample(150,400,false,true,false));
    lv_obj_set_pos(first,0,0);
    lv_obj_set_size(first,1280,800);
    lv_obj_update_layout(root);
    lv_obj_set_scrollable(first,true);
    lv_obj_set_scroll_dir(first,LV_DIR_HOR);
    assert(!scene_swipe_sample(5,400,true,false,false));
    assert(!scene_swipe_sample(150,400,false,true,false));
    lv_obj_set_scroll_dir(first,LV_DIR_VER);
    assert(!scene_swipe_sample(5,400,true,false,false));
    assert(scene_swipe_sample(150,400,false,true,false));
    assert(!scene_swipe_sample(160,400,false,true,false));
    lv_obj_set_scrollable(first,false);
    lv_obj_send_event(first,LV_EVENT_PRESSED,NULL);
    lv_obj_send_event(first,LV_EVENT_PRESS_LOST,NULL);
    lv_tick_inc(700);
    assert(scene_action_tick(lv_tick_get(),NULL)==UINT32_MAX);
    lv_obj_send_event(first,LV_EVENT_PRESSED,NULL);
    lv_tick_inc(499);
    assert(scene_action_tick(lv_tick_get(),NULL)==1);
    lv_obj_send_event(first,LV_EVENT_RELEASED,NULL);
    pump_until(popup,false);
    lv_obj_send_event(popup,LV_EVENT_PRESSED,NULL);
    lv_obj_send_event(popup,LV_EVENT_RELEASED,NULL);
    pump_until(popup,true);
    lv_obj_send_event(first,LV_EVENT_PRESSED,NULL);
    lv_tick_inc(500);
    scene_action_tick(lv_tick_get(),NULL);
    lv_obj_send_event(first,LV_EVENT_RELEASED,NULL);
    pump_until(second,false);
    assert(lv_obj_is_hidden(first));
    lv_obj_send_event(second,LV_EVENT_PRESSED,NULL);
    lv_obj_send_event(second,LV_EVENT_RELEASED,NULL);
    lv_obj_t *dialog=lv_obj_get_child(top,0);
    lv_obj_t *mask=lv_obj_get_child(top,1);
    lv_obj_t *mixed=lv_obj_get_child(top,2);
    lv_obj_update_layout(top);
    assert(lv_obj_get_x(mixed)==172 && lv_obj_get_y(mixed)==80);
    pump_until(mask,false);
    finish_enter(mask,dialog);
    lv_obj_update_layout(top);
    assert(mask==lv_obj_get_child(top,-2));
    assert(dialog==lv_obj_get_child(top,-1) && !lv_obj_is_hidden(mask));
    assert(lv_obj_get_width(dialog)==500 && lv_obj_get_height(dialog)==300);
    assert(lv_obj_get_x(dialog)==390 && lv_obj_get_y(dialog)==250);
    assert(lv_obj_is_clickable(mask) && lv_obj_is_clickable(dialog));
    assert(lv_obj_get_style_bg_opa(mask,0)==128 && lv_obj_get_style_blur_radius(mask,0)==8);
    assert(lv_obj_get_style_blur_backdrop(mask,0));
    assert(cached==mask);
    assert(!scene_swipe_sample(5,400,true,false,false));
    assert(!scene_swipe_sample(150,400,false,true,false));
    assert(!scene_swipe_sample(600,350,true,false,false));
    assert(scene_swipe_sample(600,500,false,true,false));
    unsigned stable=invalidations;
    advance(10);
    assert(stable==invalidations);
    // Two theme frames coalesced with an ordinary update only rebuild once.
    uint32_t values[64];
    for(unsigned i=0;i<3;i++){
        assert(scene_receive(i<2?0x80000000u:0));
        scene_publish();
    }
    scene_swap(); scene_apply(values);
    assert(cached==mask && invalidations==stable+1);
    assert(scene_receive(0));scene_publish();scene_swap();scene_apply(values);
    advance(10);
    assert(cached==mask && invalidations==stable+1);
    condition(); // Condition rises while already open.
    lv_obj_send_event(mask,LV_EVENT_SHORT_CLICKED,NULL);
    for(int i=0;i<1500 && !scene_active_motions();i++){
        scene_action_tick(lv_tick_get(),NULL);
        usleep(1000);
    }
    finish_exit(mask,dialog);
    assert(!cached);
    condition(); // An unchanged true must not undo dismissal.
    assert(lv_obj_is_hidden(dialog));
    condition();
    // An asynchronous modal opening must disarm an underlying pending tap.
    lv_obj_send_event(second,LV_EVENT_PRESSED,NULL);
    condition();
    lv_obj_send_event(second,LV_EVENT_RELEASED,NULL);
    finish_enter(mask,dialog);
    assert(!lv_obj_is_hidden(dialog) && !lv_obj_is_hidden(mask));
    lv_obj_set_size(dialog,600,400);
    lv_obj_update_layout(top);
    assert(lv_obj_get_x(dialog)==340 && lv_obj_get_y(dialog)==200);
    lv_obj_set_size(dialog,1280,800);
    lv_obj_update_layout(top);
    scene_tick_motions(lv_tick_get());
    assert(lv_obj_is_hidden(mask));
    assert(!cached);
    lv_obj_set_size(dialog,500,300);
    lv_obj_update_layout(top);
    scene_tick_motions(lv_tick_get());
    assert(!lv_obj_is_hidden(mask));
    advance(120);
    condition();
    finish_exit(mask,dialog);
    // Reverse while the mask is arriving, and again while it is leaving.
    condition();
    advance(60);
    condition();
    assert(lv_obj_is_hidden(dialog) && lv_obj_get_style_bg_opa(mask,0)==64);
    advance(60);
    assert(lv_obj_get_style_bg_opa(mask,0)==32);
    condition();
    assert(lv_obj_get_style_bg_opa(mask,0)==32);
    advance(120);
    advance(100);
    assert(!lv_obj_is_hidden(dialog) && lv_obj_get_style_bg_opa(mask,0)==128);
    condition();
    advance(160);
    advance(60);
    condition();
    assert(!lv_obj_is_hidden(mask) && lv_obj_get_style_bg_opa(mask,0)==64);
    advance(220);
    condition();
    finish_exit(mask,dialog);
    // No mask delay when the dialog already covers the screen.
    lv_obj_set_size(dialog,1280,800);
    condition();
    assert(!lv_obj_is_hidden(dialog) && !lv_obj_get_style_blur_radius(mask,0));
    advance(100);
    assert(lv_obj_is_hidden(mask));
    condition();
    advance(160);
    assert(!scene_active_motions() && lv_obj_is_hidden(mask));
    assert(!cached);
    // An outgoing dialog must not be baked into the next modal's backdrop.
    lv_obj_set_size(dialog,500,300);
    condition();
    advance(220);
    assert(cached==mask && !lv_obj_is_hidden(dialog));
    condition();
    advance(120);
    assert(!lv_obj_is_hidden(dialog) && !lv_obj_is_hidden(mixed));
    stable=invalidations;
    advance(40);
    assert(lv_obj_is_hidden(dialog) && cached==mask && invalidations>stable);
    stable=invalidations;
    advance(10);
    assert(invalidations==stable);
    condition();
    advance(120);
    assert(!cached);
    puts("LVGL action IPC OK");
}
