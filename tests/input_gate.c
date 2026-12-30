#define _POSIX_C_SOURCE 200809L
#include "touch_source.h"
#include "touch.h"
#include "lvgl.h"
#include "ui_timers.h"
#include <assert.h>
#include <stdio.h>
#include <fcntl.h>

static touch_source_t source;
static lv_indev_t *pointer;
static bool down;
static int presses, clicks, holds, releases;
static unsigned flushes;

static void count_flush(lv_display_t *d,const lv_area_t *area,uint8_t *buf)
{
    (void)area;
    (void)buf;
    ++flushes;
    lv_display_flush_ready(d);
}

static void read_cb(lv_indev_t *dev, lv_indev_data_t *data)
{
    (void)dev;
    data->point = (lv_point_t){35,35};
    data->state = down ? LV_INDEV_STATE_PRESSED : LV_INDEV_STATE_RELEASED;
}

static void event_cb(lv_event_t *e)
{
    switch (lv_event_get_code(e)) {
        case LV_EVENT_PRESSED: ++presses; break;
        case LV_EVENT_PRESSING: lv_obj_invalidate(lv_event_get_target(e)); break;
        case LV_EVENT_CLICKED: ++clicks; break;
        case LV_EVENT_LONG_PRESSED: ++holds; break;
        case LV_EVENT_RELEASED: ++releases; break;
        default: break;
    }
}

static void send_event(int type, int code, int value, int us)
{
    struct input_event event = {.type=type, .code=code, .value=value};
    event.input_event_usec=us;
    touch_frame_t frame=touch_feed(&source,&event);
    down=source.down;
    if(frame==TS_CANCEL)lv_indev_reset(pointer,NULL);
    if(frame!=TS_WAIT)lv_indev_read(pointer);
}

static void contact(int slot, int id, int us)
{
    send_event(EV_ABS, ABS_MT_SLOT, slot, us);
    send_event(EV_ABS, ABS_MT_TRACKING_ID, id, us);
    send_event(EV_SYN, SYN_REPORT, 0, us);
}

int main(void)
{
    lv_init();
    lv_display_t *disp = lv_display_create(200,100);
    lv_timer_pause(lv_display_get_refr_timer(disp));
    lv_obj_t *obj = lv_button_create(lv_screen_active());
    lv_obj_set_size(obj, 100, 80);
    lv_obj_add_event_cb(obj, event_cb, LV_EVENT_ALL, NULL);
    lv_obj_update_layout(obj);
    pointer = lv_indev_create();
    lv_indev_set_type(pointer, LV_INDEV_TYPE_POINTER);
    lv_indev_set_mode(pointer, LV_INDEV_MODE_EVENT);
    lv_indev_set_read_cb(pointer, read_cb);
    lv_indev_set_display(pointer, disp);

    FILE *file=tmpfile();
    assert(file && ftruncate(fileno(file),8)==0);
    uint64_t *wake=mmap(NULL,8,PROT_READ|PROT_WRITE,MAP_SHARED,fileno(file),0);
    assert(wake!=MAP_FAILED);
    char number[24];
    snprintf(number,sizeof number,"%d",dup(fileno(file)));
    assert(setenv("HMI_INPUT_FD",number,1)==0);
    assert(hmi_input_open(&source.gate,fileno(file)));

    *wake=UINT64_MAX;
    contact(0,1,10);
    *wake=20;
    lv_tick_inc(1000);
    send_event(EV_ABS,ABS_MT_POSITION_X,90,21);
    send_event(EV_SYN,SYN_REPORT,0,21);
    contact(1,2,22);
    contact(0,-1,23);
    contact(1,-1,24);
    assert(!down && !presses && !clicks && !holds && !releases);
    // Gateway woke first. A tap already queued in the evdev reader is suppressed.
    *wake=40;
    contact(0,3,35);
    contact(0,-1,45);
    assert(!presses && !clicks && !releases);
    // No arbitrary debounce interval. A distinct tap immediately works.
    contact(0,4,46);
    contact(0,-1,47);
    assert(presses==1 && releases==1 && clicks==1);
    // BTN_TOUCH-only hardware, including a held wake gesture.
    *wake=UINT64_MAX;
    send_event(EV_KEY,BTN_TOUCH,1,50);
    send_event(EV_SYN,SYN_REPORT,0,50);
    *wake=55;
    lv_tick_inc(2000);
    send_event(EV_SYN,SYN_REPORT,0,60);
    send_event(EV_KEY,BTN_TOUCH,0,61);
    send_event(EV_SYN,SYN_REPORT,0,61);
    assert(presses==1 && releases==1 && clicks==1 && !holds);
    contact(0,5,62);
    assert(down && source.x==90 && presses==2);
    send_event(EV_SYN,SYN_DROPPED,0,63);
    assert(!down && !lv_obj_has_state(obj,LV_STATE_PRESSED));
    send_event(EV_SYN,SYN_REPORT,0,64);
    contact(0,-1,65);
    assert(releases==1 && clicks==1);
    contact(0,6,66);
    contact(0,-1,67);
    assert(presses==3 && releases==2 && clicks==2);
    touch_contact_t c;
    touch_begin(&c,obj,TC_CLICK,0,0,UINT32_MAX-100,500);
    assert(touch_deadline(&c,398)==1);
    assert(touch_step(&c,12,12,398,true)==TC_TAP);
    assert(touch_step(&c,12,12,399,true)==TC_HOLD);
    assert(touch_step(&c,13,0,399,true)==TC_CANCEL);
    touch_begin(&c,obj,TC_HORIZONTAL,0,0,0,300);
    assert(touch_step(&c,7,7,10,false)==TC_WAIT);
    assert(touch_step(&c,8,8,20,false)==TC_CANCEL);
    touch_begin(&c,obj,TC_HORIZONTAL,0,0,0,300);
    assert(touch_step(&c,8,7,20,false)==TC_START);
    assert(touch_deadline(&c,400)==UINT32_MAX);
    assert(touch_step(&c,0,0,410,true)==TC_END);
    touch_begin(&c,obj,TC_READONLY,0,0,0,300);
    assert(touch_step(&c,8,0,290,true)==TC_CANCEL);
    puts("wake gate: queued press, hold, multi-touch, release and next tap OK");

    /* A held event-mode pointer invalidates from its own LVGL timer.
     * Reproduce the extra flush that bypassed the model preparation pass. */
    static uint32_t pixels[200*100];
    static bool dirty;
    lv_display_set_buffers(disp,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_FULL);
    lv_display_set_flush_cb(disp,count_flush);
    lv_display_add_event_cb(disp,ui_request_refresh,LV_EVENT_REFR_REQUEST,&dirty);
    lv_timer_t *refresh=lv_display_get_refr_timer(disp);
    contact(0,7,70);
    lv_refr_now(disp);
    for(int i=0;i<20;i++){
        unsigned before=flushes;
        dirty=false;
        lv_tick_inc(50);
        ui_timer_deadline(refresh,lv_tick_get(),0);
        assert(dirty && flushes==before && lv_timer_get_paused(refresh));
        lv_refr_now(disp);
        assert(flushes==before+1);
    }
    contact(0,-1,1000070);
    assert(holds==1 && releases==3);
    puts("held input: long press delivered, no extra presentation in timer pass");
    return 0;
}
