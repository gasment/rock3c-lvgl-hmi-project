#define _POSIX_C_SOURCE 200809L
#include "scene.h"
#include "carousel.h"
#include "resources.h"
#include "ui_timers.h"
#include "buttonmatrix.h"
#include "src/widgets/buttonmatrix/lv_buttonmatrix_private.h"
#include <sys/socket.h>
#include <stdlib.h>
#include <unistd.h>
#include <time.h>
#include "corners.h"
#include "transition_gl.h"
#include <assert.h>
#include <stdio.h>
#include <string.h>

bool transition_gl_add_item(unsigned page,transition_item_type_t type,unsigned channel,int x,int y,int w,int h,uint32_t color){
    (void)page;(void)type;(void)channel;(void)x;(void)y;(void)w;(void)h;(void)color;
    return false;
}
static void check_labels(lv_obj_t *root) {
    const lv_label_long_mode_t modes[] = {
        LV_LABEL_LONG_MODE_WRAP, LV_LABEL_LONG_MODE_DOTS, LV_LABEL_LONG_MODE_SCROLL,
        LV_LABEL_LONG_MODE_SCROLL_CIRCULAR, LV_LABEL_LONG_MODE_CLIP
    };
    lv_obj_update_layout(root);
    assert(lv_obj_get_child_count(root)==5);
    for(int i=0;i<5;i++){
        lv_obj_t *label=lv_obj_get_child(root,i);
        assert(lv_obj_check_type(label,&lv_label_class));
        assert(!lv_obj_get_child_count(label));
        assert(lv_label_get_long_mode(label)==modes[i]);
        assert(lv_obj_get_width(label)==96);
        assert(lv_obj_get_style_text_align(label,0)==LV_TEXT_ALIGN_CENTER);
        if(i==1)assert(strstr(lv_label_get_text(label),"...")!=NULL);
        if(i==2 || i==3)assert(lv_anim_get(label,NULL)!=NULL);
        if(i==4)assert(!strcmp(lv_label_get_text(label),"abcdefghijklmnopqrstuvwxyz0123456789"));
    }
    const char *expected[]={"23.5","false","ready"};
    for(int i=0;i<3;i++){
        uint32_t readings[64];
        assert(scene_receive(1));
        scene_publish();scene_swap();scene_apply(readings);
        assert(!strcmp(lv_label_get_text(lv_obj_get_child(root,0)),expected[i]));
    }
    lv_obj_t *wrap=lv_obj_get_child(root,0);
    lv_obj_update_layout(root);
    int before=lv_obj_get_height(wrap);
    uint32_t readings[64];
    assert(scene_receive(1));
    scene_publish();scene_swap();scene_apply(readings);
    lv_obj_update_layout(root);
    assert(lv_obj_get_height(wrap)>before);
    puts("native labels OK");
}
static lv_indev_data_t sample;
static void read_sample(lv_indev_t *indev,lv_indev_data_t *data){
    (void)indev;
    *data=sample;
}
static void swipe(lv_obj_t *box,int dx,int dy){
    lv_obj_move_foreground(box);
    lv_obj_update_layout(box);
    lv_indev_t *pointer=lv_indev_create();
    lv_indev_set_type(pointer,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(pointer,read_sample);
    lv_indev_set_mode(pointer,LV_INDEV_MODE_EVENT);
    sample=(lv_indev_data_t){.point={80,60},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    for(int i=0;i<4;i++){
        sample.point.x-=dx;sample.point.y-=dy;
        lv_tick_inc(16);
        lv_indev_read(pointer);
        lv_obj_update_layout(box);
    }
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    lv_indev_delete(pointer);
}
static void check_overflow(lv_obj_t *root){
    uint32_t readings[64];
    assert(scene_receive(2));
    scene_publish();scene_swap();scene_apply(readings);
    lv_obj_update_layout(root);
    lv_obj_t *x=lv_obj_get_child(root,0), *y=lv_obj_get_child(root,1);
    lv_obj_t *both=lv_obj_get_child(root,2), *visible=lv_obj_get_child(root,3);
    lv_obj_t *mixed=lv_obj_get_child(root,5), *dyn=lv_obj_get_child(root,6);
    assert(lv_obj_is_scrollable(x)&&lv_obj_is_clickable(x)&&lv_obj_get_scroll_dir(x)==LV_DIR_HOR);
    assert(lv_obj_get_scroll_dir(y)==LV_DIR_VER&&lv_obj_get_scrollbar_mode(y)==LV_SCROLLBAR_MODE_ON);
    assert(lv_obj_get_scrollbar_mode(x)==LV_SCROLLBAR_MODE_OFF);
    assert(lv_obj_get_style_width(y,LV_PART_SCROLLBAR)==6);
    assert(lv_obj_get_style_radius(y,LV_PART_SCROLLBAR)==3);
    assert(lv_obj_get_style_pad_top(y,LV_PART_SCROLLBAR)==5 && lv_obj_get_style_pad_right(y,LV_PART_SCROLLBAR)==2);
    assert(lv_obj_get_style_opa(y,LV_PART_SCROLLBAR)==128);
    assert((lv_color_to_u32(lv_obj_get_style_bg_color(y,LV_PART_SCROLLBAR))&0xffffff)==0x123456);
    assert(lv_obj_get_scroll_dir(both)==LV_DIR_ALL);
    assert(lv_obj_get_style_width(both,LV_PART_SCROLLBAR)==4 && lv_obj_get_style_bg_opa(both,LV_PART_SCROLLBAR)==153);
    assert(lv_obj_get_scroll_dir(lv_obj_get_child(root,4))==LV_DIR_VER);
    assert(!lv_obj_is_scrollable(lv_obj_get_child(root,7)));
    assert(lv_obj_is_overflow_visible(visible)&&!lv_obj_is_scrollable(visible));
    lv_area_t a={160,90,170,100},b=a;
    assert(lv_obj_area_is_visible(lv_obj_get_child(visible,0),&a));
    assert(!lv_obj_area_is_visible(lv_obj_get_child(x,0),&b));
    assert(lv_obj_get_scroll_dir(mixed)==LV_DIR_ALL);
    lv_obj_set_height(lv_obj_get_child(mixed,0),20);
    lv_obj_update_layout(root);
    assert(lv_obj_get_scroll_dir(mixed)==LV_DIR_HOR);
    lv_obj_scroll_to(both,100,90,LV_ANIM_OFF);
    lv_obj_set_size(lv_obj_get_child(both,0),130,100);
    lv_obj_update_layout(root);
    assert(lv_obj_get_scroll_x(both)==30&&lv_obj_get_scroll_y(both)==20);
    lv_obj_set_size(lv_obj_get_child(both,0),20,10);
    lv_obj_update_layout(root);
    assert(!lv_obj_get_scroll_x(both)&&!lv_obj_get_scroll_y(both));
    lv_obj_scroll_to(dyn,85,70,LV_ANIM_OFF);
    const int positions[][2]={{85,70},{40,40},{40,40}};
    for(unsigned i=0;i<3;i++){
        assert(scene_receive(2));
        scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        assert(lv_obj_get_width(lv_obj_get_child(dyn,0))==2*lv_obj_get_width(dyn));
        assert(lv_obj_get_height(lv_obj_get_child(dyn,0))==2*lv_obj_get_height(dyn)+10);
        assert(lv_obj_get_scroll_x(dyn)==positions[i][0]&&lv_obj_get_scroll_y(dyn)==positions[i][1]);
    }
    swipe(x,0,10);
    assert(!lv_obj_get_scroll_y(x)&&!lv_obj_get_scroll_x(x));
    swipe(x,10,0);
    assert(lv_obj_get_scroll_x(x)>0&&!lv_obj_get_scroll_y(x));
    swipe(y,10,0);
    assert(!lv_obj_get_scroll_y(y)&&!lv_obj_get_scroll_x(y));
    swipe(y,0,10);
    assert(lv_obj_get_scroll_y(y)>0&&!lv_obj_get_scroll_x(y));
    lv_obj_scroll_to(x,149,0,LV_ANIM_OFF);
    swipe(x,10,0);
    assert(lv_obj_get_scroll_x(x)==150);
    lv_obj_t *child=lv_obj_get_child(x,0);
    lv_obj_set_hidden(child,true);
    lv_obj_send_event(x,LV_EVENT_CHILD_CHANGED,child);
    lv_obj_update_layout(root);
    assert(lv_obj_get_scroll_x(x)==0);
    lv_obj_set_hidden(child,false);
    lv_obj_send_event(x,LV_EVENT_CHILD_CHANGED,child);
    lv_obj_update_layout(root);
    swipe(x,10,0);
    assert(lv_obj_get_scroll_x(x)>0);
    lv_obj_scroll_to(y,0,119,LV_ANIM_OFF);
    swipe(y,0,10);
    assert(lv_obj_get_scroll_y(y)==120);
    lv_obj_clean(root);
    lv_obj_update_layout(root);
    puts("native overflow OK");
}
static uint32_t pixels[800][1280];
static void matrix_flush(lv_display_t *d,const lv_area_t *area,uint8_t *buf) {
    (void)area; (void)buf;
    lv_display_flush_ready(d);
}
static void set_widget_disabled(int fd,uint32_t id,bool off){
    uint32_t req[]={off?25u:26u,id,77,0},ack[4];
    assert(send(fd,req,sizeof(req),0)==16);
    scene_action_tick(lv_tick_get(),NULL);
    assert(recv(fd,ack,sizeof(ack),MSG_DONTWAIT)==16);
    assert(ack[0]==7&&ack[1]==id&&ack[2]==77&&ack[3]==1);
}
static void check_fixed_matrix(lv_obj_t *root,int fd){
    lv_display_t *display=lv_display_get_default();
    lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(display,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(display,matrix_flush);
    lv_obj_update_layout(root);
    lv_refr_now(display);
    lv_obj_t *host=lv_obj_get_child(root,0),*clipped=lv_obj_get_child(root,1),*fit=lv_obj_get_child(root,2);
    lv_obj_t *m=lv_obj_get_child(host,0);
    lv_obj_t *mixed=lv_obj_get_child(root,3),*shared=lv_obj_get_child(root,4),*fitted=lv_obj_get_child(root,5);
    assert(lv_obj_check_type(m,&lv_buttonmatrix_class)&&lv_obj_get_child_count(host)==1);
    assert(lv_obj_get_height(host)==140&&lv_obj_get_height(m)==196&&lv_obj_get_width(m)==308);
    assert(lv_obj_get_style_pad_column(m,0)==8&&lv_obj_get_scroll_bottom(host)==68);
    assert(lv_obj_get_scroll_dir(host)==LV_DIR_VER&&lv_obj_get_scrollbar_mode(host)==LV_SCROLLBAR_MODE_AUTO);
    lv_area_t hor, ver;
    lv_obj_get_scrollbar_area(host,&hor,&ver);
    assert(lv_area_get_width(&ver)==6 && lv_area_get_height(&ver)==88);
    assert(ver.y1==lv_obj_get_y(host)+4 && ver.x2==lv_obj_get_x(host)+317);
    assert(lv_obj_get_style_opa(host,LV_PART_SCROLLBAR)==128);
    assert(lv_obj_get_style_radius(host,LV_PART_SCROLLBAR)==3);
    assert(!lv_obj_is_scrollable(clipped)&&lv_obj_get_height(lv_obj_get_child(clipped,0))==128);
    assert(lv_obj_get_height(fit)==140&&lv_obj_get_scrollbar_mode(fit)==LV_SCROLLBAR_MODE_ON);
    assert(lv_buttonmatrix_has_button_ctrl(m,0,LV_BUTTONMATRIX_CTRL_CLICK_TRIG));
    assert(lv_buttonmatrix_has_button_ctrl(m,0,LV_BUTTONMATRIX_CTRL_NO_REPEAT));
    uint32_t msg[64];
    swipe(host,0,10);
    assert(lv_obj_get_scroll_y(host)>0&&lv_obj_get_scroll_x(host)==0);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)<0);
    for(int i=0;i<5;i++)assert(!lv_buttonmatrix_has_button_ctrl(m,i,LV_BUTTONMATRIX_CTRL_CHECKED));
    lv_obj_stop_scroll_anim(host);
    lv_obj_scroll_to_y(host,68,LV_ANIM_OFF);
    lv_indev_t *pointer=lv_indev_create();
    lv_indev_set_type(pointer,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(pointer,read_sample);
    lv_indev_set_mode(pointer,LV_INDEV_MODE_EVENT);
    sample=(lv_indev_data_t){.point={240,100},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)>=34&&msg[0]==1&&msg[3]==5);
    assert(lv_buttonmatrix_has_button_ctrl(m,4,LV_BUTTONMATRIX_CTRL_CHECKED)&&indicator_active());
    lv_obj_set_style_pad_row(host,12,0);
    lv_obj_set_style_pad_column(host,14,0);
    lv_obj_update_layout(root);
    assert(lv_obj_get_height(m)==204&&lv_obj_get_style_pad_column(m,0)==14);
    lv_obj_set_height(host,260);
    lv_obj_update_layout(root);
    assert(lv_obj_get_scroll_y(host)==0&&lv_obj_get_height(m)==204);
    lv_obj_t *obj=lv_obj_get_child(mixed,0);
    assert(lv_obj_get_height(obj)==204 && lv_obj_get_scroll_bottom(mixed)==76);
    assert(lv_obj_get_width(fitted)==235 && lv_obj_get_height(fitted)==118);
    lv_area_t *areas=((lv_buttonmatrix_t *)obj)->button_areas;
    lv_area_t *common=((lv_buttonmatrix_t *)shared)->button_areas;
    assert(common[0].x1==6 && common[2].x2==85 && common[3].x1==94 && common[3].x2==313);
    assert(lv_area_get_height(common)==50 && common[2].y1==64);
    const lv_area_t expected[6]={{0,0,79,37},{88,0,307,37},{0,46,76,141},
                                 {85,46,239,141},{248,46,307,141},{0,150,307,203}};
    assert(memcmp(areas,expected,sizeof expected)==0);
    set_widget_disabled(fd,4,true);
    set_widget_disabled(fd,4,false);
    lv_obj_update_layout(root);
    assert(memcmp(areas,expected,sizeof expected)==0);
    // At x=92 the original equal-width layout would hit the first key.
    sample=(lv_indev_data_t){.point={458,285},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)>=34 && msg[1]==4 && msg[3]==4);
    assert(lv_buttonmatrix_has_button_ctrl(obj,3,LV_BUTTONMATRIX_CTRL_CHECKED));
    lv_obj_scroll_to_y(mixed,76,LV_ANIM_OFF);
    sample=(lv_indev_data_t){.point={410,310},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)>=34 && msg[1]==4 && msg[3]==6);
    assert(lv_buttonmatrix_has_button_ctrl(obj,5,LV_BUTTONMATRIX_CTRL_CHECKED) && indicator_active());
    lv_obj_set_style_pad_row(mixed,12,0);
    lv_obj_set_style_pad_column(mixed,10,0);
    lv_obj_set_width(mixed,341);
    lv_obj_update_layout(root);
    assert(lv_obj_get_height(obj)==212 && areas[5].y1==158 && areas[5].x2==328);
    assert(areas[1].x1==90 && areas[2].x2==82 && areas[4].x1==269);
    lv_refr_now(display);
    lv_indev_delete(pointer);
    puts("native fixed matrix viewport OK");
}
static void matrix_feedback(unsigned count){
    uint32_t readings[64];
    assert(scene_receive(count));
    scene_publish();scene_swap();scene_apply(readings);
}
static void matrix_tap(lv_indev_t *pointer,int fd,int x,int y,unsigned index,bool expected){
    sample=(lv_indev_data_t){.point={x,y},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    uint32_t packet[128];
    assert(recv(fd,packet,sizeof(packet),MSG_DONTWAIT)>=30);
    assert(packet[0]==1 && packet[3]==index+1);
    assert((((unsigned char *)packet)[28]&1)==expected);
}
static void check_optimistic_matrix(lv_obj_t *root,unsigned count,int fd){
    matrix_feedback(count);
    lv_obj_update_layout(root);
    lv_indev_t *p=lv_indev_create();
    lv_indev_set_type(p,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(p,read_sample);
    lv_indev_set_mode(p,LV_INDEV_MODE_EVENT);
    lv_obj_t *a=lv_obj_get_child(root,0),*b=lv_obj_get_child(root,1);
    lv_obj_t *c=lv_obj_get_child(lv_obj_get_child(root,2),0),*d=lv_obj_get_child(lv_obj_get_child(root,3),0);
#define ON(obj,i) lv_buttonmatrix_has_button_ctrl(obj,i,LV_BUTTONMATRIX_CTRL_CHECKED)
    assert(ON(a,0)&&ON(b,0)&&ON(c,0)&&ON(d,0));
    uint32_t event[128];
    sample=(lv_indev_data_t){.point={150,60},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(p);
    lv_tick_inc(501);
    scene_action_tick(lv_tick_get(),NULL);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(p);
    assert(recv(fd,event,sizeof(event),MSG_DONTWAIT)>=30 && event[0]==2 && !(((unsigned char *)event)[28]&1));
    assert(ON(a,0)&&!ON(a,1)&&bm_poll(lv_tick_get(),UINT32_MAX)==UINT32_MAX);
    sample.state=LV_INDEV_STATE_PRESSED;
    lv_indev_read(p);
    sample.point.x+=20;
    lv_indev_read(p);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(p);
    assert(recv(fd,event,sizeof(event),MSG_DONTWAIT)<0 && ON(a,0)&&!ON(a,1));
    matrix_tap(p,fd,50,60,0,true);
    assert(bm_poll(lv_tick_get(),UINT32_MAX)==UINT32_MAX);
    matrix_tap(p,fd,150,60,1,true);
    assert(!ON(a,0)&&ON(a,1));
    matrix_feedback(1); // stale 0
    assert(ON(a,1));
    lv_tick_inc(200);
    matrix_tap(p,fd,250,60,2,true);
    matrix_feedback(1); // 1 belongs to the earlier request
    lv_tick_inc(101);
    assert(bm_poll(lv_tick_get(),UINT32_MAX)==199 && ON(a,2));
    lv_tick_inc(199);
    scene_action_tick(lv_tick_get(),NULL);
    assert(ON(a,1)&&!ON(a,2));
    matrix_tap(p,fd,250,60,2,true);
    matrix_feedback(1); // confirmed
    assert(ON(a,2)&&bm_poll(lv_tick_get(),UINT32_MAX)==UINT32_MAX);
    matrix_tap(p,fd,70,200,0,false);
    matrix_tap(p,fd,220,200,1,true);
    matrix_feedback(1);
    assert(!ON(b,0)&&ON(b,1));
    matrix_tap(p,fd,100,370,1,true);
    matrix_tap(p,fd,100,450,0,false);
    matrix_tap(p,fd,100,510,1,true);
    assert(!ON(c,0)&&ON(c,1)&&!ON(d,0)&&ON(d,1));
    matrix_feedback(1); // d[0] ack
    matrix_feedback(1); // c[1] replaced
    assert(ON(c,0)&&!ON(c,1));
    matrix_feedback(1); // d[1] removed
    lv_tick_inc(300);
    scene_action_tick(lv_tick_get(),NULL);
    assert(ON(b,0)&&ON(b,1)&&!ON(d,0)&&!ON(d,1));
    matrix_tap(p,fd,70,200,0,false);
    set_widget_disabled(fd,2,true);
    assert(ON(b,0));
    matrix_tap(p,fd,150,60,1,true);
    lv_indev_delete(p);
    lv_obj_clean(root);
    assert(bm_poll(lv_tick_get(),UINT32_MAX)==UINT32_MAX);
#undef ON
}

static void check_matrix(lv_obj_t *root,int fd){
    lv_display_t *display=lv_display_get_default();
    lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(display,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(display,matrix_flush);
    uint32_t readings[64],msg[4];
    assert(scene_receive(3));scene_publish();scene_swap();scene_apply(readings);
    lv_obj_update_layout(root);
    lv_obj_t *o=lv_obj_get_child(root,0),*ctrl=lv_obj_get_child(root,1);
    assert(lv_obj_get_child_count(root)==3&&lv_obj_check_type(o,&lv_buttonmatrix_class));
    assert(lv_obj_get_child_count(o)==0&&lv_buttonmatrix_get_one_checked(o));
    assert(!strcmp(lv_buttonmatrix_get_button_text(o,0),"Updated"));
    assert(!strcmp(lv_buttonmatrix_get_button_text(o,2),"C"));
    assert(lv_buttonmatrix_has_button_ctrl(o,1,LV_BUTTONMATRIX_CTRL_CHECKED));
    assert(lv_buttonmatrix_has_button_ctrl(ctrl,0,LV_BUTTONMATRIX_CTRL_CHECKED));
    set_widget_disabled(fd,1,true);
    assert(lv_obj_is_disabled(o)&&lv_buttonmatrix_has_button_ctrl(o,1,LV_BUTTONMATRIX_CTRL_DISABLED));
    set_widget_disabled(fd,1,false);
    assert(!lv_obj_is_disabled(o)&&!lv_buttonmatrix_has_button_ctrl(o,1,LV_BUTTONMATRIX_CTRL_DISABLED));
    assert(lv_buttonmatrix_has_button_ctrl(o,3,LV_BUTTONMATRIX_CTRL_DISABLED));
    assert(lv_buttonmatrix_has_button_ctrl(o,1,LV_BUTTONMATRIX_CTRL_CHECKED));
    // Key b's radius and fill must not leak into the native matrix defaults.
    assert(lv_obj_get_style_radius(o,LV_PART_ITEMS)==6);
    assert(lv_obj_get_style_pad_column(o,0)==6);
    lv_indev_t *pointer=lv_indev_create();
    lv_indev_set_type(pointer,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(pointer,read_sample);
    lv_indev_set_mode(pointer,LV_INDEV_MODE_EVENT);
    lv_refr_now(display);
    assert((pixels[12][140]&0xffffff)==0x123456);
    const unsigned events[]={1,2,14,0,0};
    for(unsigned i=0;i<5;i++){
        sample=(lv_indev_data_t){.point={i==3?240:40,i==4?180:i>=2?90:25},.state=LV_INDEV_STATE_PRESSED};
        lv_indev_read(pointer);
        if(i==2)lv_obj_send_event(o,LV_EVENT_LONG_PRESSED_REPEAT,NULL);
        if(i==1){
            lv_tick_inc(500);
            scene_action_tick(lv_tick_get(),NULL);
        }
        sample.state=LV_INDEV_STATE_RELEASED;
        lv_indev_read(pointer);
        if(events[i]){
            char payload[256];
            int len=recv(fd,payload,sizeof(payload),MSG_DONTWAIT);
            assert(len>=34 && !memcmp(payload+16,"\0BM1",4));
            memcpy(msg,payload,16);
            assert(msg[0]==events[i]&&msg[1]==1&&msg[3]==(i==2?3u:1u));
            assert(payload[24]==(i==0?2:1));
            assert(payload[28]==(i==2?2:3));
            assert(!strcmp(payload+29,i==2?"C":i==1?"Again":"Updated"));
            if(i==0)assert(!strcmp(payload+29+strlen("Updated")+3,"B"));
        }
        assert(recv(fd,msg,16,MSG_DONTWAIT)<0);
        if(i==0){
            assert(indicator_active()==1);
            lv_tick_inc(150);
            scene_tick_motions(lv_tick_get());
            lv_refr_now(display);
            assert((pixels[12][120]&0xffffff)==0x654321);
            assert((pixels[12][20]&0xffffff)==0x404050);
            lv_tick_inc(150);
            scene_tick_motions(lv_tick_get());
            lv_refr_now(display);
            assert(!indicator_active());
            assert((pixels[12][120]&0xffffff)==0x404050);
            assert((pixels[12][20]&0xffffff)==0x654321);
            assert(scene_receive(3));scene_publish();scene_swap();scene_apply(readings);
            assert(indicator_active()==1);
            assert(lv_buttonmatrix_has_button_ctrl(ctrl,1,LV_BUTTONMATRIX_CTRL_CHECKED));
            lv_tick_inc(250);
            scene_tick_motions(lv_tick_get());
            assert(!indicator_active());
            assert(!strcmp(lv_buttonmatrix_get_button_text(o,0),"Again"));
            assert(lv_buttonmatrix_has_button_ctrl(o,0,LV_BUTTONMATRIX_CTRL_CHECKED));
            assert(!lv_buttonmatrix_has_button_ctrl(o,1,LV_BUTTONMATRIX_CTRL_CHECKED));
        }
    }
    assert(lv_buttonmatrix_has_button_ctrl(ctrl,1,LV_BUTTONMATRIX_CTRL_CHECKED));
    assert(!lv_buttonmatrix_has_button_ctrl(ctrl,0,LV_BUTTONMATRIX_CTRL_CHECKED));
    lv_indev_delete(pointer);
    lv_obj_clean(root);
    // SCN4 first record in this fixture has action words and no resources.
    assert(fseek(stdin,8+16+4+strlen("buttonmatrix")+4+27*4+8,SEEK_SET)==0);
    uint32_t length;
    assert(fread(&length,4,1,stdin)==1);
    long start=ftell(stdin);
    assert(!bm_create(root,stdin,length-1));
    for(int i=0;i<100;i++){
        assert(fseek(stdin,start,SEEK_SET)==0);
        matrix_t *m=bm_create(root,stdin,length);
        assert(m && bm_set(m,1,BM_TEXT,0,"更新"));
        bm_disable(m,true);
        bm_flush();
        assert(lv_buttonmatrix_has_button_ctrl(bm_obj(m),0,LV_BUTTONMATRIX_CTRL_DISABLED));
        bm_disable(m,false);
        bm_flush();
        assert(!lv_buttonmatrix_has_button_ctrl(bm_obj(m),0,LV_BUTTONMATRIX_CTRL_DISABLED));
        assert(lv_buttonmatrix_has_button_ctrl(bm_obj(m),3,LV_BUTTONMATRIX_CTRL_DISABLED));
        lv_obj_set_size(bm_obj(m),320,120);
        lv_obj_update_layout(root);
        assert(bm_set(m,0,BM_GROUP,0,""));
        bm_flush();
        assert(!indicator_active());
        char event[BM_EVENT_MAX];
        assert(bm_event_snapshot(m,1,0,event)>=18 && !event[8] && !event[12]);
        assert(bm_set(m,0,BM_GROUP,0,"b"));
        bm_flush();
        assert(bm_event_snapshot(m,1,0,event)>=18 && event[8]==2 && event[12]==2);
        assert(bm_event_snapshot(m,2,0,event)>=18 && event[8]==2 && event[12]==3);
        assert(indicator_active()==1);
        lv_tick_inc(301);
        indicator_tick(lv_tick_get());
        assert(!indicator_active());
        assert(bm_set(m,0,BM_GROUP,0,"a"));
        bm_flush();
        assert(indicator_active()==1);
        lv_tick_inc(100);
        indicator_tick(lv_tick_get());
        lv_refr_now(display);
        uint32_t before=pixels[12][225];
        assert((before&0xffffff)==0x2563eb);
        assert(bm_set(m,0,BM_GROUP,0,"b"));
        bm_flush();
        lv_refr_now(display);
        assert(indicator_active()==1 && pixels[12][225]==before);
        assert(bm_set(m,1,BM_TEXT,0,"pending"));
        lv_obj_delete(bm_obj(m));
        bm_flush();
        assert(!indicator_active());
    }
    assert(!lv_obj_get_child_count(root));
    puts("native buttonmatrix OK");
}
static void check_layout(lv_obj_t *root) {
    lv_obj_update_layout(root);
    lv_obj_t *grid=lv_obj_get_child(root,0), *flow=lv_obj_get_child(root,1);
    assert(lv_obj_get_child_count(grid)==4 && lv_obj_get_child_count(flow)==4);
    lv_obj_t *automatic=lv_obj_get_child(grid,0), *span=lv_obj_get_child(grid,1);
    lv_obj_t *end=lv_obj_get_child(grid,2), *pin=lv_obj_get_child(grid,3);
    assert(lv_obj_get_x(automatic)==190 && lv_obj_get_y(automatic)==0);
    assert(lv_obj_get_width(span)==180 && lv_obj_get_height(span)==60);
    assert(lv_obj_get_x(end)==280 && lv_obj_get_y(end)==160);
    assert(lv_obj_is_ignore_layout(pin) && lv_obj_get_x(pin)==0 && lv_obj_get_y(pin)==45);
    assert(lv_obj_get_x(lv_obj_get_child(flow,1))==70);
    assert(lv_obj_get_y(lv_obj_get_child(flow,2))==32);
    assert(lv_obj_get_y(lv_obj_get_child(flow,3))==12);
    lv_obj_set_width(grid,420);
    lv_obj_set_width(flow,230);
    lv_obj_update_layout(root);
    assert(lv_obj_get_width(span)==230 && lv_obj_get_x(end)==380);
    assert(lv_obj_get_x(pin)==0 && lv_obj_get_y(pin)==45);
    assert(lv_obj_get_x(lv_obj_get_child(flow,2))==140);
    lv_obj_t *weighted=lv_obj_get_child(root,2);
    lv_obj_t *fixed=lv_obj_get_child(weighted,0), *small=lv_obj_get_child(weighted,1);
    lv_obj_t *large=lv_obj_get_child(weighted,2);
    assert(lv_obj_get_x(fixed)==10 && lv_obj_get_y(fixed)==4);
    assert(lv_obj_get_x(small)==105 && lv_obj_get_width(small)==105);
    assert(lv_obj_get_x(large)==220 && lv_obj_get_width(large)==210);
    lv_obj_t *inset=lv_obj_get_child(lv_obj_get_child(root,3),0);
    assert(lv_obj_get_x(inset)==4 && lv_obj_get_y(inset)==3);
    assert(lv_obj_get_width(inset)==130 && lv_obj_get_height(inset)==92);
    lv_obj_t *rows=lv_obj_get_child(root,4), *cols=lv_obj_get_child(root,5), *rev=lv_obj_get_child(root,6);
    assert(lv_obj_get_child_count(rows)==7 && lv_obj_get_child_count(cols)==7 && lv_obj_get_child_count(rev)==7);
    assert(lv_obj_get_style_layout(rows,LV_PART_MAIN)==LV_LAYOUT_FLEX);
    for(int i=0;i<6;i++){
        lv_obj_t *a=lv_obj_get_child(rows,i), *b=lv_obj_get_child(cols,i), *c=lv_obj_get_child(rev,5-i);
        assert(lv_obj_get_x(a)==(i%3)*45 && lv_obj_get_y(a)==(i/3)*25);
        assert(lv_obj_get_x(b)==(i/2)*45 && lv_obj_get_y(b)==(i%2)*25);
        assert(lv_obj_get_x(c)==(i%2)*45 && lv_obj_get_y(c)==(i/2)*25);
    }
    assert(lv_obj_get_x(lv_obj_get_child(rows,6))==180 && lv_obj_get_y(lv_obj_get_child(rows,6))==12);
    lv_obj_t *first=lv_obj_get_child(rows,0), *fourth=lv_obj_get_child(rows,3);
    lv_obj_set_hidden(first,true);
    lv_obj_set_hidden(lv_obj_get_child(rev,5),true);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(fourth)==90 && lv_obj_get_y(fourth)==0);
    assert(lv_obj_get_x(lv_obj_get_child(rev,3))==45 && lv_obj_get_y(lv_obj_get_child(rev,3))==0);
    lv_obj_set_hidden(first,false);
    lv_obj_set_width(rows,110);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(fourth)==0 && lv_obj_get_y(fourth)==25);
    assert(lv_obj_get_x(lv_obj_get_child(rows,2))==90);
    // A fixed slot survives empty preceding cells, a hidden sibling and a resize.
    lv_obj_t *slots=lv_obj_get_child(root,7), *column_slots=lv_obj_get_child(root,8);
    assert(lv_obj_get_style_layout(slots,LV_PART_MAIN)==LV_LAYOUT_GRID && lv_obj_get_child_count(slots)==3);
    lv_obj_t *sixth=lv_obj_get_child(slots,0), *second=lv_obj_get_child(slots,1);
    assert(lv_obj_get_x(sixth)==220 && lv_obj_get_y(sixth)==80);
    assert(lv_obj_get_width(sixth)==60 && lv_obj_get_height(sixth)==30);
    assert(lv_obj_get_x(second)==110 && lv_obj_get_y(second)==0);
    assert(lv_obj_is_ignore_layout(lv_obj_get_child(slots,2)));
    lv_obj_set_hidden(second,true);
    lv_obj_set_width(slots,400);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(sixth)==260 && lv_obj_get_y(sixth)==80);
    lv_obj_set_hidden(second,false);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(second)==130 && lv_obj_get_x(sixth)==260);
    assert(lv_obj_get_child_count(column_slots)==3);
    assert(lv_obj_get_x(lv_obj_get_child(column_slots,0))==220);
    assert(lv_obj_get_x(lv_obj_get_child(column_slots,2))==0 && lv_obj_get_y(lv_obj_get_child(column_slots,2))==80);
    lv_obj_t *spans=lv_obj_get_child(root,9);
    assert(lv_obj_get_style_layout(spans,LV_PART_MAIN)==LV_LAYOUT_GRID && lv_obj_get_child_count(spans)==2);
    lv_obj_t *wide=lv_obj_get_child(spans,0), *tall=lv_obj_get_child(spans,1);
    assert(lv_obj_get_x(wide)==0 && lv_obj_get_y(wide)==80);
    assert(lv_obj_get_width(wide)==210 && lv_obj_get_height(wide)==70);
    assert(lv_obj_get_x(tall)==220 && lv_obj_get_y(tall)==0);
    assert(lv_obj_get_width(tall)==100 && lv_obj_get_height(tall)==150);
    lv_obj_set_width(spans,380);
    lv_obj_update_layout(root);
    assert(lv_obj_get_width(wide)==250 && lv_obj_get_x(tall)==260 && lv_obj_get_width(tall)==120);
    // Fixed slots use each column's widest visible single-cell item.
    lv_obj_t *ranked=lv_obj_get_child(root,10);
    lv_obj_t *name=lv_obj_get_child(ranked,0), *meter=lv_obj_get_child(ranked,1);
    lv_obj_t *value=lv_obj_get_child(ranked,2), *second_meter=lv_obj_get_child(ranked,3);
    assert(lv_obj_get_content_width(ranked)==401);
    assert(lv_obj_get_x(name)==0 && lv_obj_get_x(meter)==84 && lv_obj_get_x(value)==302);
    assert(lv_obj_get_x(second_meter)==84);
    lv_obj_set_width(ranked,520);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(name)==28 && lv_obj_get_x(meter)==141 && lv_obj_get_x(value)==380);
    lv_obj_set_width(second_meter,260);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(second_meter)==120 && lv_obj_get_x(meter)==141 && lv_obj_get_x(value)==390);
    lv_obj_set_hidden(second_meter,true);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(value)==380);
    lv_obj_set_style_pad_column(ranked,10,0);
    lv_obj_set_style_margin_left(meter,10,0);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(name)==21 && lv_obj_get_x(meter)==146 && lv_obj_get_x(value)==387);
    lv_obj_set_width(ranked,320);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(name)==0 && lv_obj_get_x(meter)==104 && lv_obj_get_x(value)==332);
    lv_obj_set_width(ranked,520);
    lv_obj_set_style_margin_left(meter,0,0);
    lv_obj_set_style_pad_column(ranked,0,0);
    lv_obj_set_hidden(second_meter,false);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(second_meter)==120 && lv_obj_get_x(value)==390);
    lv_obj_t *px=lv_obj_get_child(root,11);
    lv_obj_t *px_wide=lv_obj_get_child(px,0), *px_last=lv_obj_get_child(px,1), *px_span=lv_obj_get_child(px,2);
    assert(lv_obj_get_x(px_wide)==79 && lv_obj_get_y(px_wide)==5);
    assert(lv_obj_get_x(px_last)==324 && lv_obj_get_y(px_last)==55);
    assert(lv_obj_get_y(px_span)==90 && lv_obj_get_width(px_span)==308 && lv_obj_get_height(px_span)==40);
    lv_obj_set_width(px,600);
    lv_obj_set_width(px_wide,280);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(px_wide)==59 && lv_obj_get_x(px_last)==324);
    lv_obj_t *mixed=lv_obj_get_child(root,12);
    lv_obj_t *mix_top=lv_obj_get_child(mixed,0), *mix_fill=lv_obj_get_child(mixed,2), *mix_last=lv_obj_get_child(mixed,3);
    assert(lv_obj_get_x(mix_fill)==84 && lv_obj_get_width(mix_fill)==218 && lv_obj_get_x(mix_last)==302);
    assert(lv_obj_get_y(mix_fill)==35 && lv_obj_get_height(mix_fill)==60 && lv_obj_get_y(mix_last)==100);
    lv_obj_set_width(mixed,521);
    lv_obj_set_height(mix_top,45);
    lv_obj_update_layout(root);
    assert(lv_obj_get_width(mix_fill)==318 && lv_obj_get_x(mix_last)==402);
    assert(lv_obj_get_y(mix_fill)==50 && lv_obj_get_height(mix_fill)==55 && lv_obj_get_y(mix_last)==110);
    lv_obj_t *weighted_slots=lv_obj_get_child(root,13);
    lv_obj_t *measure=lv_obj_get_child(weighted_slots,0), *part=lv_obj_get_child(weighted_slots,1);
    assert(lv_obj_get_x(part)==260 && lv_obj_get_width(part)==90);
    assert(lv_obj_get_y(part)==63 && lv_obj_get_height(part)==117);
    lv_obj_set_hidden(measure,true);
    lv_obj_update_layout(root);
    assert(lv_obj_get_x(part)==240 && lv_obj_get_width(part)==110);
    assert(lv_obj_get_y(part)==30 && lv_obj_get_height(part)==150);
    // A column-spanning header participates in row sizing even with explicit columns.
    lv_obj_t *rank_rows=lv_obj_get_child(root,14);
    lv_obj_t *header=lv_obj_get_child(rank_rows,0), *bar=lv_obj_get_child(rank_rows,1);
    lv_obj_t *fill=lv_obj_get_child(rank_rows,4);
    assert(lv_obj_get_y(header)==0 && lv_obj_get_y(bar)==75 && lv_obj_get_y(fill)==110);
    assert(lv_obj_get_x(bar)==63 && lv_obj_get_height(fill)==38);
    lv_obj_set_style_margin_top(header,6,0);
    lv_obj_set_style_margin_bottom(header,4,0);
    lv_obj_set_style_pad_row(rank_rows,2,0);
    lv_obj_update_layout(root);
    assert(lv_obj_get_y(header)==6 && lv_obj_get_y(bar)==87 && lv_obj_get_y(fill)==124);
    lv_obj_set_height(header,94);
    lv_obj_update_layout(root);
    assert(lv_obj_get_y(bar)==111 && lv_obj_get_y(fill)==148);
    lv_obj_set_hidden(header,true);
    lv_obj_update_layout(root);
    assert(lv_obj_get_y(bar)==47 && lv_obj_get_y(fill)==84);
    lv_obj_set_hidden(header,false);
    lv_obj_set_height(rank_rows,220);
    lv_obj_update_layout(root);
    assert(lv_obj_get_y(bar)==111 && lv_obj_get_y(fill)==148);
    lv_obj_set_height(rank_rows,1026);
    lv_obj_update_layout(root);
    assert(lv_obj_get_y(bar)==152 && lv_obj_get_y(fill)==224 && lv_obj_get_height(fill)==110);
    puts("native flex/grid, compact, adaptive rows and columns, fixed pixel and mixed slots with spans OK");
}
static void check_layers(lv_display_t *d,lv_obj_t *root,lv_obj_t *top){
    lv_obj_t *bottom=lv_display_get_layer_bottom(d);
    assert(lv_obj_get_child_count(root)==1 && lv_obj_get_child_count(top)==1);
    assert(lv_obj_get_child_count(bottom)==1 && lv_obj_get_child_count(lv_obj_get_child(bottom,0))==1);
    assert(!lv_obj_is_clickable(root) && lv_obj_get_style_bg_opa(root,0)==LV_OPA_TRANSP);
    assert(lv_obj_get_style_bg_opa(bottom,0)==LV_OPA_COVER);
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_refr_now(d);
    uint32_t *row=pixels[50];
    assert((row[30]&0xffffff)==0xff0000 && (row[90]&0xffffff)==0x00ff00);
    assert((row[150]&0xffffff)==0x0000ff && (row[210]&0xffffff)==0x10151f);
    lv_obj_set_hidden(lv_obj_get_child(bottom,0),true);
    lv_refr_now(d);
    assert((row[150]&0xffffff)==0x10151f);
    puts("native layer pixels OK");
}
static int ink(int left,int top,unsigned color){
    int count=0;
    for(int y=top;y<top+50;y++)for(int x=left;x<left+160;x++)
        if((pixels[y][x]&0xffffff)==color)count++;
    return count;
}
static void check_matrix_text(lv_display_t *d,lv_obj_t *root){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_obj_t *m=lv_obj_get_child(root,0);
    assert(lv_obj_get_child_count(m)==0);
    uint32_t readings[64];
    assert(scene_receive(2));scene_publish();scene_swap();scene_apply(readings);
    lv_refr_now(d);
    assert((pixels[10][60]&0xffffff)==0x102030 && (pixels[10][200]&0xffffff)==0);
    assert((pixels[0][60]&0xffffff)==0x8833aa);
    int red=ink(0,0,0xff0000), green=ink(160,0,0x00ff00), pink=ink(0,50,0xff00ff);
    int first=160,last=0;
    for(int y=0;y<100;y++)for(int x=0;x<160;x++){
        if((pixels[y][x]&0xffffff)==0xff0000 && x<first)first=x;
        if((pixels[y][x]&0xffffff)==0xff00ff && x>last)last=x;
    }
    fprintf(stderr,"position x=%d..%d\n",first,last);
    assert(first>=15 && first<24 && last>=138 && last<=149);
    fprintf(stderr,"MDI 40px=%d 24px=%d title=%d\n",red,green,pink);
    assert(green>5 && red>2*green && pink>0);
    unsigned peak=0;
    for(int y=50;y<100;y++)for(int x=160;x<320;x++)
        if(!(pixels[y][x]&0xffff00) && (pixels[y][x]&255)>peak)peak=pixels[y][x]&255;
    fprintf(stderr,"title blue peak=%x\n",peak);
    assert(peak>=120 && peak<=128);
    lv_buttonmatrix_clear_button_ctrl(m,0,LV_BUTTONMATRIX_CTRL_CHECKED);
    lv_refr_now(d);
    assert(ink(0,0,0xffff00)>0 && ink(0,50,0x0000ff)>0);
    assert(scene_receive(2));scene_publish();scene_swap();scene_apply(readings);
    lv_refr_now(d);
    assert(ink(0,50,0x0000ff)>0 && ink(160,50,0x7e0000)>0);
    lv_buttonmatrix_set_selected_button(m,0);
    lv_obj_set_pressed(m,true);
    lv_refr_now(d);
    assert(ink(0,0,0xffffff)>0);
    lv_buttonmatrix_set_button_ctrl(m,0,LV_BUTTONMATRIX_CTRL_CHECKED);
    lv_refr_now(d);
    assert((pixels[10][60]&0xffffff)==0x345678);
    lv_buttonmatrix_clear_button_ctrl(m,0,LV_BUTTONMATRIX_CTRL_CHECKED);
    lv_obj_set_pressed(m,false);
    lv_buttonmatrix_set_button_ctrl(m,0,LV_BUTTONMATRIX_CTRL_DISABLED);
    lv_refr_now(d);
    assert(ink(0,0,0x00ffff)>0);
    lv_buttonmatrix_set_button_ctrl(m,0,LV_BUTTONMATRIX_CTRL_CHECKED);
    lv_refr_now(d);
    assert((pixels[10][60]&0xffffff)==0xabcdef);
    lv_obj_delete(m);
    puts("matrix text pixels OK");
}
static void switch_frame(void){
    uint32_t readings[64];
    assert(scene_receive(1));scene_publish();scene_swap();scene_apply(readings);
}
static void switch_tap(lv_obj_t *o){
    lv_obj_send_event(o,LV_EVENT_PRESSED,NULL);
    lv_obj_send_event(o,LV_EVENT_RELEASED,NULL);
}
static bool toggle_dirty;
static void toggle_refresh(lv_event_t *ev){ (void)ev;toggle_dirty=true; }
static void check_toggle(lv_display_t *d,lv_obj_t *root){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_obj_t *o=lv_obj_get_child(root,0);
    lv_timer_t *refresh=lv_display_get_refr_timer(d);
    switch_frame();
    lv_refr_now(d);
    assert(lv_obj_get_style_anim_duration(o,0)==200);
    assert((pixels[53][607]&0xffffff)==0xe9effb);
    lv_display_add_event_cb(d,toggle_refresh,LV_EVENT_REFR_REQUEST,NULL);
    uint64_t due=0;
    for(int pass=0;pass<3;pass++){
        lv_tick_inc(5000);
        due=ui_timer_deadline(refresh,lv_tick_get(),0);
        assert(due>lv_tick_get()+200);
        if(pass==1)switch_frame(); // External HA change after idle.
        else switch_tap(o);
        unsigned start=lv_tick_get(),poses=0,last=0;
        while(lv_tick_get()-start<240){
            due=ui_timer_deadline(refresh,lv_tick_get(),due);
            if(toggle_dirty){
                toggle_dirty=false;
                lv_refr_now(d);
            }
            unsigned x=580;
            while(x<708&&(pixels[53][x]&0xffffff)!=0xe9effb)x++;
            assert(x<708);
            if(x!=last){
                poses++;last=x;
                if(pass==0 && poses==3)switch_frame(); // Acknowledge mid-slide.
            }
            if(due>start+240)break;
            lv_tick_inc((uint32_t)(due-lv_tick_get()));
        }
        assert(poses>=5);
        assert((pixels[53][pass==1?607:681]&0xffffff)==0xe9effb);
        if(pass==2){
            assert(due==start+3000);
            lv_tick_inc((uint32_t)(due-lv_tick_get()));
            ui_timer_deadline(refresh,lv_tick_get(),due);
            assert(!(lv_obj_get_state(o)&LV_STATE_CHECKED));
        }
        printf("switch pass=%d poses=%u\n",pass,poses);
    }
    puts("native HA toggle OK");
}
static void check_switch(lv_display_t *d,lv_obj_t *root,int fd){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_obj_t *o=lv_obj_get_child(root,0);
    assert(lv_obj_check_type(o,&lv_switch_class)&&!lv_obj_get_child_count(o));
    switch_frame();
    lv_refr_now(d);
    assert((pixels[20][20]&0xffffff)==0xffffff && (pixels[20][60]&0xffffff)==0xff0000);
    lv_timer_t *refresh=lv_display_get_refr_timer(d);
    lv_tick_inc(500);
    uint64_t deadline=ui_timer_deadline(refresh,lv_tick_get(),0);
    assert(deadline>lv_tick_get()+160);
    lv_indev_t *pointer=lv_indev_create();
    lv_indev_set_type(pointer,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(pointer,read_sample);
    lv_indev_set_mode(pointer,LV_INDEV_MODE_EVENT);
    sample=(lv_indev_data_t){.point={20,20},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    set_widget_disabled(fd,1,true);
    set_widget_disabled(fd,1,false);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    uint32_t interrupted[4];
    assert(recv(fd,interrupted,sizeof(interrupted),MSG_DONTWAIT)<0);
    assert(!(lv_obj_get_state(o)&LV_STATE_CHECKED));
    sample.state=LV_INDEV_STATE_PRESSED;
    lv_indev_read(pointer);
    assert(lv_obj_get_style_pad_top(o,LV_PART_KNOB)==-2);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    uint32_t msg[4];
    assert(recv(fd,msg,16,MSG_DONTWAIT)==16 && msg[0]==1 && msg[1]==1);
    assert(lv_obj_get_state(o)&LV_STATE_CHECKED);
    switch_frame(); // stale off must not cancel optimism
    assert(lv_obj_get_state(o)&LV_STATE_CHECKED);
    unsigned start=lv_tick_get();
    unsigned frames=0;
    while(lv_tick_get()-start<80){
        deadline=ui_timer_deadline(refresh,lv_tick_get(),deadline);
        assert(deadline<=lv_tick_get()+40);
        lv_tick_inc((uint32_t)(deadline-lv_tick_get()));
        frames++;
    }
    assert(frames>=2);
    lv_refr_now(d);
    assert((pixels[20][40]&0xffffff)==0xffff00);
    lv_tick_inc(120);lv_timer_handler();lv_refr_now(d);
    assert((pixels[20][60]&0xffffff)==0xffff00 && (pixels[20][20]&0xffffff)==0x00ff00);
    assert((pixels[20][0]&0xffffff)==0x223344);
    lv_tick_inc(310);lv_timer_handler();
    assert(!(lv_obj_get_state(o)&LV_STATE_CHECKED));
    switch_tap(o);
    switch_frame(); // confirmed on
    lv_tick_inc(600);lv_timer_handler();
    assert(lv_obj_get_state(o)&LV_STATE_CHECKED);
    lv_obj_set_disabled(o,true);
    switch_tap(o);
    lv_refr_now(d);
    assert((lv_obj_get_state(o)&LV_STATE_CHECKED) && (pixels[20][20]&0xffffff)==0x0000ff);
    lv_obj_set_disabled(o,false);
    switch_tap(o);
    lv_tick_inc(350);lv_timer_handler();
    switch_tap(o);
    switch_frame(); // delayed off for previous request
    lv_tick_inc(200);lv_timer_handler();
    assert(lv_obj_get_state(o)&LV_STATE_CHECKED);
    switch_frame();
    assert(lv_obj_get_state(o)&LV_STATE_CHECKED);
    while(recv(fd,msg,16,MSG_DONTWAIT)>0){}
    sample.state=LV_INDEV_STATE_PRESSED;
    lv_indev_read(pointer);
    lv_tick_inc(260);
    scene_action_tick(lv_tick_get(),NULL);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    assert(recv(fd,msg,16,MSG_DONTWAIT)==16 && msg[0]==2 && msg[1]==1);
    assert(recv(fd,msg,16,MSG_DONTWAIT)<0 && (lv_obj_get_state(o)&LV_STATE_CHECKED));
    lv_indev_delete(pointer);
    puts("native switch OK");
}
static void check_vertical(lv_display_t *d,lv_obj_t *root){
    uint32_t readings[64];
    assert(scene_receive(1));scene_publish();scene_swap();scene_apply(readings);
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_refr_now(d);
    lv_obj_t *about=lv_obj_get_child(lv_obj_get_child(root,0),0);
    lv_obj_t *row=lv_obj_get_child(about,2);
    lv_obj_t *objects[]={lv_obj_get_child(about,0),lv_obj_get_child(about,1),row,lv_obj_get_child(row,0),lv_obj_get_child(row,1)};
    // Windows Edge at 100% zoom. Compare each visible extent, not just
    // the object coordinate (a 23px HarmonyOS line has a 24px ascent).
    const int expected[][3]={{220,236,276},{350,350,351},{350,359,381},{350,359,381},{350,361,379}};
    for(int i=0;i<5;i++){
        lv_area_t a;
        lv_obj_get_coords(objects[i],&a);
        const lv_font_t *font=lv_obj_get_style_text_font(objects[i],0);
        int first=800,last=0;
        for(int y=a.y1-2;y<=a.y2+2;y++)for(int x=a.x1;x<=a.x2;x++){
            uint32_t c=pixels[y][x];
            if(i==1 ? ((c>>16)&255)>160 && (c&255)<100 : (c&255)>128){
                first=LV_MIN(first,y);
                last=LV_MAX(last,y);
            }
        }
        fprintf(stderr,"object %d y=%d ink=%d..%d font=%d base=%d\n",i,a.y1,first,last,font->line_height,font->base_line);
        assert(a.y1==expected[i][0]);
        assert(abs(first-expected[i][1])<=1 && abs(last-expected[i][2])<=1);
    }
    // Pixel bounds relative to the top of the key or label. Compare actual
    // glyph coverage, not just the position of the outer LVGL object.
    // Windows Chromium at 1x, >50% coverage. Allow one pixel at each edge.
    const int regions[][7]={{1,50,210,0,51,14,36},{1,2,49,0,51,13,41},
                            {2,10,200,0,50,20,42},{2,10,200,50,100,58,80},
                            {3,10,200,0,50,23,45},{3,10,200,50,100,56,78},
                            {4,10,200,0,50,20,42},{4,10,200,200,250,208,230}};
    for(unsigned i=0;i<sizeof regions/sizeof regions[0];i++){
        const int *r=regions[i];
        lv_area_t a;
        lv_obj_get_coords(lv_obj_get_child(root,r[0]),&a);
        int first=800,last=-1;
        for(int y=r[3];y<r[4];y++)for(int x=r[1];x<r[2];x++){
            if((pixels[a.y1+y][a.x1+x]&255)>128){
                first=LV_MIN(first,y);
                last=LV_MAX(last,y);
            }
        }
        fprintf(stderr,"font region %u ink=%d..%d\n",i,first,last);
        assert(abs(first-r[5])<=1 && abs(last-r[6])<=1);
        if(i==0)assert(first==14 && last==36);
    }
    lv_obj_t *title=objects[0];
    const lv_font_t *title_font=lv_obj_get_style_text_font(title,0);
    assert(title_font->line_height==53 && title_font->base_line==11);
    const lv_font_t *regular=lv_obj_get_style_text_font(objects[3],0);
    assert(regular->line_height==33 && regular->base_line==7);
    const lv_font_t *small=resource_font_variant(regular,NULL,23,400);
    assert(small && small->line_height==30 && small->base_line==6);
    assert(resource_font_variant(regular,NULL,23,400)==small);
    const lv_font_t *icon=resource_font_variant(regular,"mdi",35,400);
    assert(icon && icon->line_height==36 && icon->base_line==5);
    for(int i=0;i<2;i++){
        assert(scene_receive(1));scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        assert(lv_obj_get_style_pad_top(title,0)==(i?4:0));
    }
    lv_obj_set_height(title,81);
    lv_obj_update_layout(root);
    assert(lv_obj_get_style_pad_top(title,0)==14);
    lv_label_set_text(title,"Pwrby LVGL");
    lv_obj_set_width(title,95);
    lv_obj_update_layout(root);
    assert(lv_obj_get_style_pad_top(title,0)==0);
    lv_obj_set_width(title,259);
    lv_obj_update_layout(root);
    assert(lv_obj_get_style_pad_top(title,0)==14);
    lv_obj_set_height(title,46);
    lv_obj_update_layout(root);
    assert(lv_obj_get_style_pad_top(title,0)==-3 && lv_obj_get_style_pad_bottom(title,0)==-4);
    lv_obj_set_width(title,95);
    lv_obj_update_layout(root);
    assert(lv_obj_get_style_pad_top(title,0)==0 && lv_obj_get_style_pad_bottom(title,0)==0);
    lv_obj_set_width(title,259);
    lv_obj_set_height(title,81);
    lv_obj_update_layout(root);
    assert(lv_obj_get_style_pad_top(title,0)==14 && lv_obj_get_style_pad_bottom(title,0)==0);
}
static void check_chart(lv_display_t *d,lv_obj_t *root,bool single){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_obj_t *o=lv_obj_get_child(root,0);
    assert(lv_obj_check_type(o,&lv_chart_class)&&!lv_obj_get_child_count(o));
    if(single){
        assert(lv_chart_get_point_count(o)==1);
        lv_obj_update_layout(root);
        lv_refr_now(d);
        assert((pixels[80][100]&0xffffff)==0xff0000);
        int state=0,name=0;
        for(int y=40;y<69;y++)for(int x=86;x<114;x++)state+=(pixels[y][x]&0xffffff)!=0xffffff;
        for(int y=122;y<143;y++)for(int x=115;x<145;x++)name+=(pixels[y][x]&0xffffff)!=0xffffff;
        assert(state>5 && name>5);
        puts("native single chart: centered dot, state, offset name OK");
        return;
    }
    assert(lv_chart_get_point_count(o)==5);
    for(unsigned frame=0;frame<3;frame++){
        unsigned count;
        assert(fread(&count,4,1,stdin)==1);
        uint32_t readings[64];
        assert(scene_receive(count));scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        lv_refr_now(d);
        assert((pixels[40][45]&0xffffff)==0x0000dd);
        assert((pixels[40][95]&0xffffff)==0xff00dd);
        assert((pixels[70][45]&0xffffff)==(frame==0?0xdd0000:0xffffff));
        assert((pixels[70][70]&0xffffff)==(frame==0?0x00dd00:0xffffff));
        assert((pixels[110][220]&0xffffff)==0xdd0000);
        assert((pixels[90][170]&0xffffff)==0xffffff);
        assert((pixels[120][90]&0xffffff)==0);
        if(frame==2)assert((pixels[110][70]&0xffffff)==0);
    }
    puts("native chart series, overrides, null gap, isolated point and updates OK");
}
static void check_line(lv_display_t *d,lv_obj_t *root){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_obj_t *o=lv_obj_get_child(root,0);
    assert(lv_obj_check_type(o,&lv_line_class)&&!lv_obj_get_child_count(o));
    assert(lv_line_get_point_count(o)==4 && lv_obj_get_style_line_width(o,0)==4);
    assert(lv_obj_get_style_line_rounded(o,0));
    for(int x=100;x>=60;x-=40){
        uint32_t readings[64];
        assert(scene_receive(1));scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        assert(lv_line_get_points(o)[3].x==x && lv_obj_get_width(o)==x && lv_obj_get_height(o)==50);
        lv_refr_now(d);
        assert((pixels[10][20]&0xffffff)==0xff2200 && (pixels[30][40]&0xffffff)==0xff2200);
        assert(((pixels[50][80]&0xffffff)==0xff2200)==(x==100));
    }
    puts("native line pixels OK");
}
static void check_fit(lv_obj_t *root){
    int first=0;
    for(int frame=0;frame<3;frame++){
        uint32_t readings[64];
        assert(scene_receive(1));scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        int w[8],h[8];
        for(int i=0;i<8;i++){
            lv_obj_t *o=lv_obj_get_child(root,i);
            w[i]=lv_obj_get_width(o);h[i]=lv_obj_get_height(o);
            fprintf(stderr,"%d:%dx%d ",i,w[i],h[i]);
        }
        fprintf(stderr,"\n");
        assert(w[0]==164 && h[0]==132);
        assert(w[1]==230 && h[1]>0 && w[2]>0 && h[2]==88);
        assert(w[3]>0 && h[3]>0 && w[4]>0 && h[4]>0);
        assert(w[5]==82 && h[5]==57);
        assert(w[6]==60 && h[6]==40 && w[7]==60 && h[7]==40);
        if(!frame)first=w[2];
        else assert(frame==1?w[2]>first:w[2]==first);
    }
    puts("native fit OK");
}
#include "content_layout.h"
static void check_grid_center(void){
    content_layout_t l={.direction=4,.align={1,1},.count={1,1},.tracks={{-100},{-100}}};
    content_position_t p={0};
    // Odd vertical remainders round up for centered content.
    for(int i=0;i<2;i++)for(int a=0;a<2;a++){
        p.cells[i][a]=(content_cell_t){.span=1,.align=1};
    }
    int size[CONTENT_SLOTS][2]={{35,53},{23,35}},pos[CONTENT_SLOTS][2]={{0}};
    content_place(&l,&p,36,54,size,pos);
    assert(pos[0][0]==0 && pos[1][0]==6 && pos[0][1]==1 && pos[1][1]==10);
    content_place(&l,&p,36,52,size,pos);
    assert(pos[0][1]==0 && pos[1][1]==9);
    l.align[1]=2;
    content_place(&l,&p,36,56,size,pos);
    assert(pos[0][1]==3 && pos[1][1]==12);
}
static void key_touch(lv_indev_t *pointer,int x,int y){
    lv_obj_update_layout(lv_screen_active());
    sample=(lv_indev_data_t){.point={x,y},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
}
static void check_entry_align(lv_obj_t *o,int mode){
    lv_obj_update_layout(o);
    lv_area_t box,line;
    lv_obj_get_content_coords(o,&box);
    lv_obj_get_coords(lv_textarea_get_label(o),&line);
    int upper=line.y1-box.y1,lower=box.y2-line.y2;

    if(!(mode==0?upper==0:mode==1?abs(upper-lower)<=1:lower==0)){
        fprintf(stderr,"alignment %d upper=%d lower=%d\n",mode,upper,lower);
        abort();
    }
}
static void check_auto_toast(int fd){
    uint32_t values[64],ack[4],cmd[128]={27,1|(1<<3),80,0};
    scene_apply(values);
    lv_obj_t *sys=lv_display_get_layer_sys(lv_display_get_default()),*box=lv_obj_get_child(sys,-1);
    const char *messages[]={"OK","More than ten letters",
        "A long sentence with enough words for wrapping into several lines without overflowing the display. "
        "Another long sentence with enough words for wrapping into several lines without overflowing the display.",
        "A\nB\nC","OK","OK","OK","OK"};
    lv_obj_t *label=lv_obj_get_child(box,1),*icon=lv_obj_get_child(box,0);
    // Match the metrics of 23px HarmonyOS Sans without shipping the font.
    static lv_font_t font;
    font=*lv_obj_get_style_text_font(label,0);
    font.line_height=27;
    font.base_line=6;
    for(unsigned i=0;i<8;i++){
        if(i==5){
            lv_obj_set_style_text_font(label,&font,0);
            lv_obj_set_style_min_height(box,60,0);
            lv_obj_set_style_pad_ver(box,0,0);
        }
        if(i>=6)lv_obj_set_style_margin_top(label,i==6?3:0,0);
        size_t n=strlen(messages[i]);
        // A nonempty "none" reserves the icon slot without loading an asset.
        const char *asset=(i==1||i>=5)?"none":"";
        size_t prefix=strlen(asset)+1;
        memcpy(cmd+4,asset,prefix);
        memcpy((char *)(cmd+4)+prefix,messages[i],n);
        assert(send(fd,cmd,16+prefix+n,0)==(ssize_t)(16+prefix+n));
        scene_action_tick(lv_tick_get(),NULL);
        assert(recv(fd,ack,16,MSG_DONTWAIT)==16&&ack[3]);
        lv_tick_inc(250);
        scene_tick_motions(lv_tick_get());
        lv_obj_update_layout(sys);
        int w=lv_obj_get_width(box),h=lv_obj_get_height(box);
        fprintf(stderr,"auto toast %u %dx%d\n",i,w,h);
        if(i>=5){
            assert(h==60 && !lv_obj_is_hidden(icon) && lv_obj_get_height(icon)==35);
            assert(lv_obj_get_y(icon)==13 && lv_obj_get_height(label)==27);
            assert(lv_obj_get_y(label)==(i==6?18:17));
        }else{
            int gap=lv_obj_get_content_height(box)-lv_obj_get_height(label);
            assert(lv_obj_get_y(label)==(gap+(gap>0))/2);
        }
        assert(lv_obj_get_x(box)==640-w/2 && lv_obj_get_y(box)==400-h/2);
        assert(w>=120&&w<=240&&h>=48&&h<=96);
        if(i==0||i==4)assert(w==120&&h==48);
        if(i==1)assert(w>120);
        if(i==2)assert(w==240&&h==96);
        if(i==3)assert(w==120&&h>48);
    }
}
static void check_toast(int fd){
    lv_obj_t *sys=lv_display_get_layer_sys(lv_display_get_default()),*box=lv_obj_get_child(sys,-1);
    assert(lv_obj_is_hidden(box));
    uint32_t cmd[5]={27,1|(1<<1)|(2<<3)|(40<<5),80,0},ack[4];
    memcpy(cmd+4,"\0OK",3);
    assert(send(fd,cmd,19,0)==19);
    scene_action_tick(lv_tick_get(),NULL);
    assert(recv(fd,ack,16,MSG_DONTWAIT)==16&&ack[3]);
    lv_tick_inc(250);
    scene_tick_motions(lv_tick_get());
    lv_obj_update_layout(sys);
    lv_obj_t *label=lv_obj_get_child(box,1);
    assert(!lv_obj_is_hidden(box)&&!lv_obj_is_clickable(box)&&!lv_obj_is_clickable(label));
    assert(lv_obj_is_hidden(lv_obj_get_child(box,0))&&!strcmp(lv_label_get_text(label),"OK"));
    assert(lv_obj_get_width(box)==420&&lv_obj_get_height(box)==64);
    assert(lv_obj_get_y(box)==lv_obj_get_height(sys)-104);
    assert(lv_obj_get_width(label)>300);
    assert(lv_obj_get_y(label)==(64-lv_obj_get_height(label)+1)/2);
    assert(lv_color_to_u32(lv_obj_get_style_bg_color(box,0))%0x1000000==0x137553);
    for(unsigned pos=0;pos<3;pos++){
        int dx=pos==1?55:-32,dy=pos==0?16:-18;
        cmd[1]=1|(pos<<3)|(40<<5);
        cmd[3]=(uint16_t)dx|((uint32_t)(uint16_t)dy<<16);
        assert(send(fd,cmd,19,0)==19);
        scene_action_tick(lv_tick_get(),NULL);
        assert(recv(fd,ack,16,MSG_DONTWAIT)==16&&ack[3]);
        lv_obj_update_layout(sys);
        assert(lv_obj_get_x(box)==(lv_obj_get_width(sys)-420)/2+dx);
        int y=pos==0?40:pos==1?(lv_obj_get_height(sys)-64)/2:lv_obj_get_height(sys)-104;
        assert(lv_obj_get_y(box)==y+dy);
    }
    cmd[1]=cmd[3]=0;
    assert(send(fd,cmd,16,0)==16);
    scene_action_tick(lv_tick_get(),NULL);
    assert(recv(fd,ack,16,MSG_DONTWAIT)==16&&ack[3]);
    assert(!lv_obj_is_hidden(box));
    lv_tick_inc(200);
    scene_tick_motions(lv_tick_get());
    assert(lv_obj_is_hidden(box));
}
// The scene-wide redaction flag must never decide whether an unrelated
// control can start a swipe. Exercise the same packet used for hot reload.
static void install_test_swipe(int fd){
    uint32_t cfg[4+28]={30,17,1,0, 1,0,80,600,32,1500,12};
    assert(send(fd,cfg,sizeof(cfg),0)==sizeof(cfg));
    scene_action_tick(lv_tick_get(),NULL);
}
static void swipe_end_config(int fd,unsigned parent,unsigned child,bool legacy){
    // Strict rules at the edges of both mask words, with a regular parent
    // fallback. Unused slots point at an unresolved widget handle.
    uint32_t cfg[4+64*28]={30,18,64};
    for(unsigned i=0;i<64;i++){
        uint32_t *r=cfg+4+28*i;
        r[0]=2;r[2]=60;r[3]=600;r[4]=32;r[5]=1500;r[6]=12;
        r[10]=UINT32_MAX;
        if(i==0 || i==31 || i==32 || i==63){
            r[10]=i==31?parent:child;
            if(!legacy)r[0]|=1u<<31;
        }else if(i==33)r[10]=parent;
    }
    assert(send(fd,cfg,sizeof(cfg),0)==sizeof(cfg));
    scene_action_tick(lv_tick_get(),NULL);
}
static void swipe_end_packet(int fd,int x,int y,unsigned owner,unsigned hit,
                             uint32_t low,uint32_t high,bool legacy){
    assert(scene_swipe_sample(x,y,false,true,false));
    uint32_t msg[16];
    ssize_t n=recv(fd,msg,sizeof(msg),MSG_DONTWAIT|MSG_TRUNC);
    assert(n==(legacy?(hit?56:52):64));
    assert(msg[0]==31 && msg[1]==owner && msg[3]==18);
    assert(msg[6]==(unsigned)x && msg[7]==(unsigned)y);
    if(!legacy || hit)assert(msg[13]==hit);
    if(!legacy){
        if(msg[14]!=low || msg[15]!=high)
            fprintf(stderr,"swipe release (%d,%d): got %x %x, expected %x %x\n",x,y,msg[14],msg[15],low,high);
        assert(msg[14]==low && msg[15]==high);
    }
}
static void check_swipe_end(lv_obj_t *top,int fd){
    uint32_t values[64]={0};
    for(int i=0;i<2;i++){
        assert(scene_receive(1));scene_publish();scene_swap();scene_apply(values);
    }
    lv_tick_inc(500);scene_tick_motions(lv_tick_get());
    lv_obj_t *parent=lv_obj_get_child(top,0),*child=lv_obj_get_child(parent,0);
    unsigned a=(uintptr_t)lv_obj_get_user_data(parent),b=(uintptr_t)lv_obj_get_user_data(child);
    assert(a && b);
    lv_obj_set_layout(parent,LV_LAYOUT_NONE);
    lv_obj_set_style_pad_all(parent,0,0);
    lv_obj_set_pos(parent,100,120);lv_obj_set_size(parent,520,240);
    lv_obj_set_pos(child,20,10);lv_obj_set_size(child,220,100);
    // The E2 fixture uses calc(100% - 4px). Limit the resolved width.
    lv_obj_set_style_max_width(child,220,0);
    lv_obj_update_layout(top);
    swipe_end_config(fd,a,b,false);
    const uint32_t both=0x80000001u;
    // A temporary excursion does not disqualify a release back inside.
    assert(!scene_swipe_sample(160,200,true,false,false));
    assert(!scene_swipe_sample(430,200,false,false,false));
    swipe_end_packet(fd,339,229,b,0,both,both,false);
    assert(!scene_swipe_sample(160,200,true,false,false));
    swipe_end_packet(fd,340,200,b,0,1u<<31,0,false);
    assert(!scene_swipe_sample(160,200,true,false,false));
    swipe_end_packet(fd,330,230,b,0,1u<<31,0,false);
    assert(!scene_swipe_sample(160,200,true,false,false));
    swipe_end_packet(fd,700,200,b,0,0,0,false);
    // Moving the child via a scrolled ancestor changes its end boundary.
    lv_obj_set_scrollable(parent,true);
    lv_obj_set_scroll_dir(parent,LV_DIR_VER);
    lv_obj_set_y(child,200);
    lv_obj_update_layout(top);
    lv_obj_scroll_to_y(parent,50,LV_ANIM_OFF);
    assert(lv_obj_get_scroll_y(parent)==50);
    assert(!scene_swipe_sample(160,300,true,false,false));
    swipe_end_packet(fd,330,280,b,0,both,both,false);
    assert(!scene_swipe_sample(160,300,true,false,false));
    swipe_end_packet(fd,330,269,b,0,1u<<31,0,false);
    lv_obj_scroll_to_y(parent,0,LV_ANIM_OFF);
    lv_obj_set_scrollable(parent,false);
    lv_obj_set_y(child,10);
    lv_obj_update_layout(top);
    // No intervening render. Read the bounds at release after a resize.
    assert(!scene_swipe_sample(160,200,true,false,false));
    lv_obj_set_style_max_width(child,320,0);
    swipe_end_packet(fd,410,200,b,0,both,both,false);
    lv_obj_set_style_max_width(child,220,0);
    lv_obj_set_style_translate_x(child,40,0);
    lv_obj_set_style_transform_pivot_x(parent,0,0);
    lv_obj_set_style_transform_scale_x(parent,512,0);
    lv_obj_update_layout(top);
    assert(!scene_swipe_sample(270,200,true,false,false));
    swipe_end_packet(fd,600,200,b,0,both,both,false);
    assert(!scene_swipe_sample(270,200,true,false,false));
    swipe_end_packet(fd,660,200,b,0,1u<<31,0,false);
    lv_obj_set_disabled(child,true);
    assert(!scene_swipe_sample(270,200,true,false,false));
    swipe_end_packet(fd,600,200,a,b,1u<<31,0,false);
    swipe_end_config(fd,a,b,true);
    assert(!scene_swipe_sample(270,200,true,false,false));
    swipe_end_packet(fd,600,200,a,b,0,0,true);
    lv_obj_set_disabled(child,false);
    assert(!scene_swipe_sample(270,200,true,false,false));
    swipe_end_packet(fd,660,200,b,0,0,0,true);
    // No regular fallback. An out-of-bounds swipe is consumed, never a tap.
    uint32_t strict[4+28]={30,19,1,0,(1u<<31)|2u,0,60,600,32,1500,12,0,0,0,b};
    assert(send(fd,strict,sizeof(strict),0)==sizeof(strict));
    scene_action_tick(lv_tick_get(),NULL);
    assert(!scene_swipe_sample(270,200,true,false,false));
    assert(scene_swipe_sample(660,200,false,true,false));
    assert(recv(fd,strict,sizeof(strict),MSG_DONTWAIT)<0);
    puts("native swipe release scope OK");
}
static void check_left_swipe(int fd,int x,int y,bool expected){
    assert(scene_sensitive());
    assert(!scene_swipe_sample(x,y,true,false,false));
    assert(!scene_swipe_sample(x-60,y,false,false,false));
    assert(scene_swipe_sample(x-150,y,false,true,false)==expected);
    uint32_t msg[13];
    ssize_t n=recv(fd,msg,sizeof(msg),MSG_DONTWAIT);
    if(expected){
        assert(n==sizeof(msg)&&msg[0]==31&&msg[3]==17);
        assert(msg[4]==(unsigned)x&&msg[6]==(unsigned)(x-150));
    }else assert(n<0);
}
static void check_keyboard(lv_obj_t *root,lv_obj_t *top,int fd){
    uint32_t readings[64],msg[8];
    scene_apply(readings);
    lv_indev_t *pointer=lv_indev_create();
    lv_indev_set_type(pointer,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(pointer,read_sample);
    lv_indev_set_mode(pointer,LV_INDEV_MODE_EVENT);
    scene_action_tick(lv_tick_get(),NULL);
    lv_obj_t *first=lv_obj_get_child(root,0),*second=lv_obj_get_child(root,1),*pad=lv_obj_get_child(root,2),*kb=lv_obj_get_child(top,-1);
    assert(scene_sensitive()&&lv_obj_is_hidden(kb));
    install_test_swipe(fd);
    lv_obj_update_layout(root);
    check_left_swipe(fd,550,70,false); // password field
    check_left_swipe(fd,900,270,false); // PIN keypad
    check_left_swipe(fd,600,420,true);
    check_entry_align(first,1);
    check_entry_align(second,0);
    lv_obj_set_height(first,71);
    check_entry_align(first,1);
    lv_obj_set_height(first,60);
    key_touch(pointer,40,665);
    assert(!lv_obj_is_hidden(kb)&&lv_obj_get_style_translate_y(first,0)<0);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)==16 && msg[0]==1 && msg[1]==1);
    lv_obj_send_event(first,LV_EVENT_PRESSED,NULL);
    lv_tick_inc(350);
    scene_action_tick(lv_tick_get(),NULL);
    lv_obj_send_event(first,LV_EVENT_RELEASED,NULL);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)==16 && msg[0]==2 && msg[1]==1);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)<0 && !lv_obj_is_hidden(kb));
    check_left_swipe(fd,600,420,false); // keyboard open
    check_toast(fd);
    key_touch(pointer,50,525);
    assert(!strcmp(lv_textarea_get_text(first),"q"));
    key_touch(pointer,50,525);
    key_touch(pointer,50,525);
    lv_area_t kb_area;
    lv_obj_get_coords(kb,&kb_area);
    sample=(lv_indev_data_t){.point={kb_area.x2-45,kb_area.y1+lv_area_get_height(&kb_area)*5/8},
                            .state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    assert(!strcmp(lv_buttonmatrix_get_button_text(kb,lv_buttonmatrix_get_selected_button(kb)),"Del"));
    lv_tick_inc(2000);
    uint32_t next=scene_action_tick(lv_tick_get(),NULL);
    assert(next>0 && next<=500 && !strcmp(lv_textarea_get_text(first),"qq"));
    lv_tick_inc(next);
    scene_action_tick(lv_tick_get(),NULL);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    lv_tick_inc(1000);
    scene_action_tick(lv_tick_get(),NULL);
    assert(!strcmp(lv_textarea_get_text(first),"q"));
    check_entry_align(first,1);
    set_widget_disabled(fd,1,true);
    assert(lv_obj_is_disabled(first)&&lv_obj_is_hidden(kb));
    check_entry_align(first,2);
    set_widget_disabled(fd,1,false);
    assert(!lv_obj_is_disabled(first));
    check_entry_align(first,1);
    key_touch(pointer,415,60);
    assert(!lv_obj_is_hidden(kb)&&!lv_obj_get_style_translate_y(first,0));
    key_touch(pointer,80,520);
    assert(!strcmp(lv_textarea_get_text(second),"1"));
    check_entry_align(second,1);
    assert(lv_textarea_get_password_mode(second));
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)==17&&msg[0]==20&&msg[1]==2&&!memcmp(msg+4,"1",1));
    key_touch(pointer,900,270);
    assert(lv_obj_is_hidden(kb));
    check_left_swipe(fd,600,420,true);
    uint32_t idx=9;lv_obj_send_event(pad,LV_EVENT_VALUE_CHANGED,&idx);
    for(idx=0;idx<4;idx++)lv_obj_send_event(pad,LV_EVENT_VALUE_CHANGED,&idx);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)==20&&msg[0]==22&&msg[1]==3&&!memcmp(msg+4,"1234",4));
    lv_obj_t *bar=lv_obj_get_child(pad,-1);
    assert(lv_obj_check_type(bar,&lv_bar_class)&&!lv_obj_is_hidden(bar));
    for(int i=0;i<4;i++)assert(lv_obj_is_hidden(lv_obj_get_child(pad,i)));
    lv_obj_update_layout(root);
    assert(lv_obj_get_width(bar)==72&&lv_obj_get_height(bar)==10);
    assert(lv_bar_get_start_value(bar)==0&&lv_bar_get_value(bar)==1000);
    for(int i=0;i<4;i++){
        lv_tick_inc(160);
        scene_action_tick(lv_tick_get(),NULL);
        const int positions[]={1000,2000,1000,0};
        assert(lv_bar_get_start_value(bar)==positions[i]);
        assert(lv_bar_get_value(bar)==positions[i]+1000);
    }
    idx=12;
    lv_obj_send_event(pad,LV_EVENT_VALUE_CHANGED,&idx);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)<0);
    uint32_t reply[]={24,3,7,msg[2]};
    assert(send(fd,reply,16,0)==16);
    scene_action_tick(lv_tick_get(),NULL);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)==16&&msg[0]==7&&msg[3]==1);
    assert(!lv_obj_has_state(lv_obj_get_child(pad,0),LV_STATE_CHECKED));
    assert(lv_obj_is_hidden(bar)&&!lv_obj_is_hidden(lv_obj_get_child(pad,1)));
    for(idx=0;idx<4;idx++)lv_obj_send_event(pad,LV_EVENT_VALUE_CHANGED,&idx);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)==20&&msg[0]==22);
    lv_tick_inc(4001);
    scene_action_tick(lv_tick_get(),NULL);
    assert(lv_obj_is_hidden(bar)&&!lv_obj_is_hidden(lv_obj_get_child(pad,0)));
    assert(lv_obj_is_disabled(lv_obj_get_child(pad,0)));
    for(idx=0;idx<4;idx++)lv_obj_send_event(pad,LV_EVENT_VALUE_CHANGED,&idx);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)==20&&msg[0]==22);
    assert(!lv_obj_is_hidden(bar));
    set_widget_disabled(fd,3,true);
    assert(lv_obj_is_hidden(bar)&&!lv_obj_is_hidden(lv_obj_get_child(pad,0)));
    set_widget_disabled(fd,3,false);
    puts("native keyboard OK");
}
static void password_route(int fd,uint32_t op){
    uint32_t req[]={op,1,88,0},ack[4];
    assert(send(fd,req,16,0)==16);
    scene_action_tick(lv_tick_get(),NULL);
    assert(recv(fd,ack,16,MSG_DONTWAIT)==16&&ack[0]==7&&ack[3]);
}
static void check_password_popup(lv_obj_t *top,int fd){
    uint32_t values[64];
    assert(scene_receive(2));scene_publish();scene_swap();scene_apply(values);
    install_test_swipe(fd);
    check_left_swipe(fd,850,400,true); // password popup exists but is closed
    password_route(fd,4);
    lv_tick_inc(300);scene_tick_motions(lv_tick_get()); // mask precedes actual entry
    lv_obj_t *dialog=NULL;
    for(unsigned i=0;i<lv_obj_get_child_count(top);i++){
        lv_obj_t *o=lv_obj_get_child(top,i);
        if(lv_obj_get_child_count(o)==5&&lv_obj_check_type(lv_obj_get_child(o,0),&lv_textarea_class))dialog=o;
    }
    assert(dialog);
    lv_obj_t *secret=lv_obj_get_child(dialog,0),*normal=lv_obj_get_child(dialog,1);
    lv_obj_t *reset=lv_obj_get_child(dialog,3),*keep=lv_obj_get_child(dialog,4);
    lv_obj_t *clock=lv_obj_get_child(dialog,2);
    assert(!strcmp(lv_textarea_get_text(clock),"0700"));
    lv_obj_send_event(clock,LV_EVENT_CLICKED,NULL);
    lv_textarea_set_text(clock,"2560");
    lv_obj_send_event(clock,LV_EVENT_READY,NULL);
    lv_obj_send_event(clock,LV_EVENT_CLICKED,NULL);
    assert(!strcmp(lv_textarea_get_text(clock),"0700"));
    assert(scene_receive(1));scene_publish();scene_swap();scene_apply(values);
    assert(!strcmp(lv_textarea_get_text(clock),"1630"));
    assert(lv_buttonmatrix_has_button_ctrl(reset,0,LV_BUTTONMATRIX_CTRL_CHECKED));
    assert(lv_textarea_get_password_mode(secret));
    lv_textarea_set_text(normal,"keep");
    for(int i=0;i<2;i++){
        lv_textarea_set_text(clock,"9999");
        lv_textarea_set_text(secret,"test");
        lv_obj_send_event(secret,LV_EVENT_CLICKED,NULL);
        assert(!strcmp(lv_textarea_get_text(secret),"test"));
        password_route(fd,5);
        lv_tick_inc(i?250:20);
        scene_tick_motions(lv_tick_get());
        password_route(fd,4);
        lv_tick_inc(300);scene_tick_motions(lv_tick_get());
        assert(!lv_obj_is_hidden(dialog));
        assert(!*lv_textarea_get_text(secret)&&!*lv_label_get_text(lv_textarea_get_label(secret)));
        assert(!strcmp(lv_textarea_get_placeholder_text(secret),"Password"));
        assert(!strcmp(lv_textarea_get_text(normal),"keep"));
        assert(!strcmp(lv_textarea_get_text(clock),"1630"));
        assert(!lv_buttonmatrix_has_button_ctrl(reset,0,LV_BUTTONMATRIX_CTRL_CHECKED));
        assert(lv_buttonmatrix_has_button_ctrl(reset,1,LV_BUTTONMATRIX_CTRL_CHECKED));
        assert(lv_buttonmatrix_has_button_ctrl(keep,0,LV_BUTTONMATRIX_CTRL_CHECKED));
    }
    puts("native password popup OK");
}
static void check_slots(lv_display_t *d,lv_obj_t *root,int fd,const char *mode){
    bool flex=!strcmp(mode,"slots-flex"),four=flex||!strcmp(mode,"slots-grid");
    check_grid_center();
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    lv_obj_t *m=lv_obj_get_child(root,0);
    assert(!lv_obj_get_child_count(m));
    switch_frame();
    lv_refr_now(d);
    if(!strcmp(mode,"slots-line")){
        assert(ink(0,6,0x284169)>3000 && ink(0,6,0xbada55)>100 && ink(160,6,0x556677)>50);
        int before=ink(0,6,0xff2200);
        assert(before>0 && ink(160,6,0x00ffff)>0);
        switch_frame();
        lv_refr_now(d);
        assert(ink(0,6,0xff2200)>before);
        lv_indev_t *p=lv_indev_create();
        lv_indev_set_type(p,LV_INDEV_TYPE_POINTER);
        lv_indev_set_read_cb(p,read_sample);
        lv_indev_set_mode(p,LV_INDEV_MODE_EVENT);
        key_touch(p,64,22);
        lv_refr_now(d);
        assert(ink(0,6,0x00ff00)>0 && !ink(0,6,0xff2200));
        assert(ink(0,6,0x449977)>3000 && !ink(0,6,0x284169));
        assert(ink(160,6,0x00ffff)>0);
        char msg[128];
        assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)>0);
        lv_indev_delete(p);
        puts("native key line points, style and hit OK");
        return;
    }
    if(!flex){
        assert(ink(320,6,0x223344)>2500);
        assert(ink(320,6,0x116633)==2*(112+34)-4);
    }
    if(flex)assert(ink(0,6,0x00ffff)>0);
    else {
        assert(ink(0,6,0xff0000)>0 && ink(160,6,0x00ff00)>0 && ink(320,6,0x0000ff)>0);
        if(four)assert(ink(480,6,0x00ffff)>0);
    }
    switch_frame();
    lv_indev_t *p=lv_indev_create();
    lv_indev_set_type(p,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(p,read_sample);
    lv_indev_set_mode(p,LV_INDEV_MODE_EVENT);
    key_touch(p,120,30);
    lv_refr_now(d);
    if(!flex)assert(ink(320,6,0xff00ff)>0 && ink(320,6,0x783421)>2500);
    if(four)assert(ink(flex?0:480,6,0xffff00)>0);
    char msg[150];
    int len=recv(fd,msg,sizeof(msg),MSG_DONTWAIT);
    const char expected[]="Room\0" "23\0Updated";
    const char expected4[]="Room\0" "23\0Third\0Updated";
    if(four)assert(len>=29+(int)sizeof(expected4) && !memcmp(msg+16,"\0BM3",4) && !memcmp(msg+29,expected4,sizeof(expected4)));
    else assert(len>45 && !memcmp(msg+16,"\0BM2",4) && !memcmp(msg+29,expected,sizeof(expected)));
    lv_indev_delete(p);
    printf("native matrix %s pixels and snapshot OK\n",mode);
}
#include "slider.inc"
#include "roller.inc"
#include "dropdown.inc"
#include "dropdown_popup.inc"
int main(int argc, char **argv){
    lv_init();
    lv_display_t *display=lv_display_create(1280,800);
    lv_timer_pause(lv_display_get_refr_timer(display));
    lv_obj_t *root=lv_screen_active(), *top=lv_display_get_layer_top(display);
    hmi_scene_t scene={0};
    int fd[2];
    if(argc==2&&(!strncmp(argv[1],"dropdown",8)||!strcmp(argv[1],"circular")||!strcmp(argv[1],"swipe-end")||!strncmp(argv[1],"slots",5)||!strcmp(argv[1],"slider-popup")||!strcmp(argv[1],"roller")||!strcmp(argv[1],"slider")||!strcmp(argv[1],"auto-toast")||!strcmp(argv[1],"matrix")||!strcmp(argv[1],"optimistic")||!strcmp(argv[1],"switch")||!strcmp(argv[1],"fixed-matrix")||!strcmp(argv[1],"dynamic-matrix")||!strcmp(argv[1],"password")||!strcmp(argv[1],"keyboard"))){
        assert(!socketpair(AF_UNIX,SOCK_SEQPACKET,0,fd));
        char buf[32];snprintf(buf,sizeof(buf),"%d",fd[0]);setenv("HMI_ACTION_FD",buf,1);
    }
    if(argc==2&&!strcmp(argv[1],"bad")){assert(!scene_load(root,&scene,NULL));return 0;}
    assert(scene_load(root,&scene,NULL));
    if(argc==2&&!strcmp(argv[1],"swipe-end")){check_swipe_end(top,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"route-capacity")){
        assert(scene.routes==HMI_MAX_DYNAMIC_ROUTES);
        lv_obj_t *line=lv_obj_get_child(root,0);
        const lv_point_precise_t *points=lv_line_get_points(line);
        uint32_t readings[64]={0};
        for(int i=0;i<2;i++){
            uint32_t count;
            uint64_t times[2];
            assert(fread(&count,sizeof(count),1,stdin)==1 && fread(times,sizeof(times),1,stdin)==1);
            assert(count==(i==0?(0xc0000000u|scene.routes):1u));
            assert(scene_receive(count));
            scene_publish();scene_swap();scene_apply(readings);
            assert(points[0].x==1 && points[0].y==2);
            assert(points[scene.routes/2-1].y==(i==0?(int)scene.routes:-123));
        }
        assert(!scene_receive(scene.routes+1));
        puts("native dynamic route capacity OK");
        return 0;
    }
    if(argc==2&&(!strcmp(argv[1],"carousel")||!strcmp(argv[1],"tc-size"))){
        bool timed=!strcmp(argv[1],"tc-size");
        lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
        lv_display_set_buffers(display,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
        lv_display_set_flush_cb(display,matrix_flush);
        uint32_t values[64]={0};
        assert(scene_receive(scene.routes));
        scene_publish();scene_swap();scene_apply(values);
        lv_refr_now(display);
        lv_obj_t *a=lv_obj_get_child(root,0),*b=lv_obj_get_child(root,1);
        int w=lv_obj_get_width(a),k=lv_obj_get_width(b);
        assert(tc_get(a)&&!strcmp(lv_label_get_text(a),"A"));
        lv_tick_inc(501);
        tc_poll(lv_tick_get(),UINT32_MAX);
        lv_refr_now(display);
        assert(!strcmp(lv_label_get_text(a),"Longer caption"));
        int wide=lv_obj_get_width(a),wide_button=lv_obj_get_width(b);
        if(timed){
            assert(wide==w&&wide_button==k);
            assert(sm_active()==6);
        }else{
            assert(wide>w&&wide_button>k);
            assert(sm_active()==4);
        }
        int mid=0,mid_button=0;
        for(int j=0;j<5;j++){
            lv_tick_inc(40);
            scene_tick_motions(lv_tick_get());
            lv_refr_now(display);
            if(timed){
                if(j==1){mid=lv_obj_get_width(a);mid_button=lv_obj_get_width(b);}
                assert(lv_obj_get_x(b)==lv_obj_get_content_width(root)/2-lv_obj_get_width(b)/2);
            }
        }
        if(timed){
            wide=lv_obj_get_width(a);
            wide_button=lv_obj_get_width(b);
            assert(mid>w && mid<wide && mid_button>k && mid_button<wide_button);
        }
        assert(!sm_active());
        lv_tick_inc(501);tc_poll(lv_tick_get(),UINT32_MAX);
        lv_refr_now(display);
        assert(!strcmp(lv_label_get_text(a),"A"));
        for(int j=0;j<5;j++){
            fprintf(stderr,"exit %d label=%d/%d button=%d/%d\n",j,lv_obj_get_width(a),wide,lv_obj_get_width(b),wide_button);
            assert(lv_obj_get_width(a)==wide&&lv_obj_get_width(b)==wide_button);
            lv_tick_inc(40);
            scene_tick_motions(lv_tick_get());
            lv_refr_now(display);
        }
        if(timed){
            assert(lv_obj_get_width(a)==wide&&lv_obj_get_width(b)==wide_button);
            for(int j=0;j<2;j++){
                lv_tick_inc(100);
                scene_tick_motions(lv_tick_get());
                lv_refr_now(display);
                assert(lv_obj_get_x(b)==lv_obj_get_content_width(root)/2-lv_obj_get_width(b)/2);
                if(!j){
                    assert(lv_obj_get_width(b)>k&&lv_obj_get_width(b)<wide_button);
                    assert(lv_obj_get_width(a)>w&&lv_obj_get_width(a)<wide);
                }
            }
            assert(!sm_active());
            printf("carousel width label %d -> %d -> %d, centered button %d -> %d -> %d\n",w,mid,wide,k,mid_button,wide_button);
        }
        assert(lv_obj_get_width(a)==w&&lv_obj_get_width(b)==k);
        lv_obj_set_hidden(a,true);
        lv_tick_inc(501);tc_poll(lv_tick_get(),UINT32_MAX);
        assert(!strcmp(lv_label_get_text(a),"A"));
        lv_obj_set_hidden(a,false);lv_refr_now(display);
        tc_label(a,TC_MAGIC "1:3:200:1:0\037Empty\0361\037500\0370\037A\0362\037500\0371\037B");
        assert(!strcmp(lv_label_get_text(a),"B"));
        tc_label(a,TC_MAGIC "1:3:200:1:0\037Empty\0361\037500\0370\037A\0362\037500\0370\037B");
        assert(!strcmp(lv_label_get_text(a),"Empty"));
        tc_label(a,"static");
        assert(!strcmp(lv_label_get_text(a),"static"));
        lv_obj_clean(root);
        assert(!sm_active()&&tc_poll(lv_tick_get(),999)==999);
        puts("carousel label + button auto width, placeholder, roller, slide, hide and cleanup OK");
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"loop")){
        lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
        lv_display_set_buffers(display,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
        lv_display_set_flush_cb(display,matrix_flush);
        lv_obj_t *a=lv_obj_get_child(root,0),*b=lv_obj_get_child(root,1);
        assert(lv_obj_check_type(a,&lv_buttonmatrix_class));
        uint32_t values[64];
        assert(scene_receive(scene.routes));
        scene_publish();scene_swap();scene_apply(values);
        lv_refr_now(display);
        assert(scene_active_motions()==2 && scene_prefetch_ready());
        assert(lv_obj_get_style_bg_opa(b,0)==128);
        unsigned start=pixels[35][24]&0xffffff;
        assert(start==0x00ff00);
        for(unsigned i=0;i<4;i++){
            lv_tick_inc(1000);
            scene_tick_motions(lv_tick_get());
            lv_refr_now(display);
            assert(lv_obj_get_style_bg_opa(b,0)==(i%2?128:0));
            assert(((pixels[35][24]&0xffffff)==start)==(i%2!=0));
        }
        lv_tick_inc(750);
        assert(scene_receive(scene.routes));
        scene_publish();scene_swap();scene_apply(values);
        lv_refr_now(display);
        lv_tick_inc(250);
        scene_tick_motions(lv_tick_get());
        lv_refr_now(display);
        unsigned blue=pixels[35][24]&0xffffff;
        assert(blue!=0x0000ff && (blue&255)>=(blue>>16)+110);
        lv_tick_inc(1000);
        scene_tick_motions(lv_tick_get());
        lv_refr_now(display);
        assert((pixels[35][24]&0xffffff)==0x0000ff);
        lv_buttonmatrix_clear_button_ctrl(a,0,LV_BUTTONMATRIX_CTRL_CHECKED);
        lv_refr_now(display);
        lv_tick_inc(250);
        scene_tick_motions(lv_tick_get());
        lv_refr_now(display);
        assert(scene_active_motions()==1);
        assert((pixels[35][24]&0xffffff)==0xff0000);
        lv_obj_set_hidden(b,true);
        scene_tick_motions(lv_tick_get());
        assert(!scene_active_motions());
        lv_obj_set_hidden(b,false);
        lv_refr_now(display);
        assert(scene_active_motions()==1);
        lv_obj_delete(b);
        assert(!scene_active_motions());
        puts("native loop pixels, states, hide, resume, delete OK");
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"matrix-pages")){
        lv_obj_t *first=lv_obj_get_child(root,1), *last=lv_obj_get_child(root,0);
        assert(scene.routes==3);
        for(int step=0; step<3; step++){
            uint32_t values[64];
            assert(scene_receive(scene.routes));
            scene_publish();scene_swap();scene_apply(values);
            uint32_t now=lv_tick_get();
            scene_tick_motions(now+100);
            if(step){
                assert(lv_obj_get_style_translate_x(first,0)<0);
                assert(lv_obj_get_style_translate_x(last,0)>0);
            }
            scene_tick_motions(now+210);
            assert(lv_obj_is_hidden(first)==(step==1));
            assert(lv_obj_is_hidden(last)==(step!=1));
        }
        puts("native CSS -> matrix selection + page motion OK");
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"optimistic")){check_optimistic_matrix(root,scene.routes,fd[1]);puts("native optimistic matrices OK");return 0;}
    if(argc==2&&!strcmp(argv[1],"fixed-matrix")){check_fixed_matrix(root,fd[1]);return 0;}
    if(argc==2&&!strncmp(argv[1],"slots",5)){check_slots(display,root,fd[1],argv[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"slider-popup")){check_slider_popup(display,top,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"roller")){check_roller(display,root,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"dropdown")){check_dropdown(display,root,fd[1],scene.routes);return 0;}
    if(argc==2&&!strcmp(argv[1],"dropdown-popup")){check_dropdown_popup(display,top,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"circular")){check_slider_arc(display,root,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"slider")){check_slider(display,root,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"auto-toast")){check_auto_toast(fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"keyboard")){check_keyboard(root,top,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"password")){check_password_popup(top,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"keyboard-ipc")){
        uint32_t values[64];scene_apply(values);
        lv_obj_t *pad=lv_obj_get_child(root,2),*kb=lv_obj_get_child(top,-1);
        for(uint32_t i=0;i<4;i++)lv_obj_send_event(pad,LV_EVENT_VALUE_CHANGED,&i);
        struct timespec wait={0,2000000};
        while(lv_obj_is_hidden(kb)){scene_action_tick(lv_tick_get(),NULL);nanosleep(&wait,NULL);lv_tick_inc(2);}
        assert(lv_obj_has_state(lv_obj_get_child(root,0),LV_STATE_FOCUSED));
        lv_obj_t *toast=lv_obj_get_child(lv_display_get_layer_sys(display),-1);
        assert(!lv_obj_is_hidden(toast)&&lv_obj_has_state(toast,LV_STATE_CHECKED));
        assert(!strcmp(lv_label_get_text(lv_obj_get_child(toast,1)),"Connected"));
        puts("native PIN to gateway to persistent toast to keyboard OK");return 0;
    }
    if(argc==2 && !strcmp(argv[1],"text-flow")){
        lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
        lv_display_set_buffers(display,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
        lv_display_set_flush_cb(display,matrix_flush);
        lv_obj_t *label=lv_obj_get_child(root,0);
        lv_obj_t *matrix=lv_obj_get_child(root,2);
        lv_label_long_mode_t modes[]={LV_LABEL_LONG_MODE_DOTS,LV_LABEL_LONG_MODE_CLIP,LV_LABEL_LONG_MODE_SCROLL_CIRCULAR};
        for(unsigned i=0;i<3;i++){
            uint32_t readings[64];
            assert(scene_receive(scene.routes));scene_publish();scene_swap();scene_apply(readings);
            lv_obj_update_layout(root);
            lv_refr_now(display);
            assert(lv_label_get_long_mode(label)==modes[i]);
            if(!i)assert(strstr(lv_label_get_text(label),"..."));
            else assert(!strcmp(lv_label_get_text(label),"abcdefghijklmnopqrstuvwxyz0123456789"));
            assert(bm_scrolling()==(i==1?2u:1u));
            lv_tick_inc(100);
            scene_tick_motions(lv_tick_get());
            lv_refr_now(display);
        }
        lv_obj_set_hidden(matrix,true);
        scene_tick_motions(lv_tick_get());
        assert(!bm_scrolling());
        lv_obj_set_hidden(label,true);
        lv_refr_now(display);
        assert(lv_anim_get(label,NULL) && lv_anim_is_paused(lv_anim_get(label,NULL)));
        lv_obj_set_hidden(label,false);
        lv_refr_now(display);
        assert(!lv_anim_is_paused(lv_anim_get(label,NULL)));
        lv_obj_clean(root);
        puts("native text flow OK");return 0;
    }
    if(argc==2&&!strcmp(argv[1],"dynamic-matrix")){
        lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
        lv_display_set_buffers(display,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
        lv_display_set_flush_cb(display,matrix_flush);
        lv_obj_t *o=lv_obj_get_child(root,0);
        lv_indev_t *pointer=lv_indev_create();
        lv_indev_set_type(pointer,LV_INDEV_TYPE_POINTER);
        lv_indev_set_read_cb(pointer,read_sample);
        lv_indev_set_mode(pointer,LV_INDEV_MODE_EVENT);
        const char expected[]={0,'B','B','B',0,'B',0,0};
        for(unsigned i=0;i<sizeof(expected);i++){
            uint32_t readings[64],msg[260];
            assert(scene_receive(scene.routes|(1u<<30)));scene_publish();
            assert(scene_receive(0));scene_publish();scene_swap();scene_apply(readings);
            lv_obj_update_layout(root);
            lv_refr_now(display);
            assert(lv_obj_get_child_count(o)==2);
            assert(lv_obj_get_scrollbar_mode(o)==(i==1?LV_SCROLLBAR_MODE_OFF:LV_SCROLLBAR_MODE_AUTO));
            assert(lv_obj_get_style_width(o,LV_PART_SCROLLBAR)==5 && lv_obj_get_style_bg_opa(o,LV_PART_SCROLLBAR)==128);
            lv_obj_t *matrix=lv_obj_get_child(o,0),*empty=lv_obj_get_child(o,1);
            if(i>=6){
                assert(lv_obj_is_hidden(o)==(i==6));
                assert(!lv_buttonmatrix_has_button_ctrl(matrix,1,LV_BUTTONMATRIX_CTRL_CHECKED));
                assert(!indicator_active() && recv(fd[1],msg,sizeof(msg),MSG_DONTWAIT)<0);
                continue;
            }
            assert(lv_obj_is_hidden(empty)==!!expected[i] && !lv_obj_is_clickable(empty));
            if(!expected[i]){
                assert(!strcmp(lv_label_get_text(empty),i?"No networks":"Scanning"));
                assert((lv_color_to_u32(lv_obj_get_style_text_color(empty,0))&0xffffff)==0x147abc);
                assert(lv_obj_get_style_text_align(empty,0)==LV_TEXT_ALIGN_CENTER);
                assert(lv_obj_get_width(empty)==300 && lv_obj_get_height(empty)==180);
                assert(lv_obj_get_style_pad_top(empty,0)>50);
            }
            const int heights[]={0,356,86,176,0,176};
            const int auto_heights[]={0,364,180,180,0,180};
            assert(lv_obj_get_height(matrix)==(getenv("DYNAMIC_MATRIX_AUTO")?auto_heights[i]:heights[i]));
            if(i==1) {
                // Verify the two visible background colors from the row templates
                // in both fixed and automatic height modes.
                int x=lv_obj_get_x(o)+80,y=lv_obj_get_y(o);
                assert((pixels[y+22][x]&0xffffff)==0x284766);
                assert((pixels[y+126][x]&0xffffff)==0x752e3b);
                assert(ink(x,y+20,0x00ff88)>180 && ink(x,y+110,0xcc2200)>110);
                assert(lv_obj_get_scroll_dir(o)==LV_DIR_VER);
                sample=(lv_indev_data_t){.point={60,145},.state=LV_INDEV_STATE_PRESSED};
                lv_indev_read(pointer);
                for(int y=125;y>=45;y-=20){
                    sample.point.y=y;
                    lv_tick_inc(16);
                    lv_indev_read(pointer);
                }
                sample.state=LV_INDEV_STATE_RELEASED;
                lv_indev_read(pointer);
                assert(lv_obj_get_scroll_y(o)>0);
                assert(recv(fd[1],msg,sizeof(msg),MSG_DONTWAIT)<0);
                for(int j=0;j<4;j++)assert(!lv_buttonmatrix_has_button_ctrl(matrix,j,LV_BUTTONMATRIX_CTRL_CHECKED));
                lv_obj_scroll_to_y(o,176,LV_ANIM_OFF);
                assert(lv_obj_get_scroll_y(o)==176);
            } else assert(lv_obj_get_scroll_y(o)==0);
            sample=(lv_indev_data_t){.point={60,i==2?40:140},.state=LV_INDEV_STATE_PRESSED};
            lv_indev_read(pointer);
            sample.state=LV_INDEV_STATE_RELEASED;
            lv_indev_read(pointer);
            int n=recv(fd[1],msg,sizeof(msg),MSG_DONTWAIT);
            if(!expected[i])assert(n<0);
            else {
                const char *body=(const char *)msg+16;
                assert(n>=34 && msg[0]==1 && msg[3]==(i==1?4u:i==2?1u:2u));
                assert(!memcmp(body,"\0BM1",4) && body[13]==(i==1?'D':expected[i]));
                assert((body[12]&1) && msg[5]==i+1);
                if(i==1)assert(!body[8]&&!strcmp(body+15,"4 50%"));
            }
            assert(lv_obj_get_child_count(matrix)==0);
            if(i==5)assert(lv_buttonmatrix_has_button_ctrl(matrix,1,LV_BUTTONMATRIX_CTRL_CHECKED));
            if(i==1){
                assert(indicator_active()==1);
                lv_tick_inc(150);
                indicator_tick(lv_tick_get());
                lv_refr_now(display);
                assert(indicator_active()==1);
                lv_tick_inc(160);
                indicator_tick(lv_tick_get());
                assert(!indicator_active());
            }
        }
        puts("native dynamic matrix OK");return 0;
    }
    if(argc==2&&!strcmp(argv[1],"position")){
        lv_obj_t *o=lv_obj_get_child(root,0);
        assert(scene.routes==4);
        for(int i=0;i<3;i++){
            uint32_t values[64];
            assert(scene_receive(scene.routes));
            scene_publish();scene_swap();scene_apply(values);
            uint32_t start=lv_tick_get();
            lv_obj_update_layout(root);
            int right=lv_obj_get_content_width(root)*40/100;
            assert(lv_obj_get_x(o)==(i==2?right:56));
            assert(lv_obj_get_y(o)==(i==2?37:150));
            if(i){
                scene_tick_motions(start+100);
                lv_obj_update_layout(root);
                assert(lv_obj_get_x(o)>56 && lv_obj_get_x(o)<right);
                assert(lv_obj_get_y(o)>37 && lv_obj_get_y(o)<150);
            }
            scene_tick_motions(start+310);
            lv_obj_update_layout(root);
            assert(lv_obj_get_x(o)==(i==1?right:56));
            assert(lv_obj_get_y(o)==(i==1?37:150));
            lv_tick_inc(400);
        }
        puts("native CSS + JS -> scene -> position OK");
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"styles")){
        lv_obj_t *o=lv_obj_get_child(root,0);
        const uint32_t colors[]={0x123456,0x67cc96,0xf21212};
        for(int i=0;i<3;i++){
            uint32_t readings[64];
            assert(scene_receive(7));scene_publish();scene_swap();scene_apply(readings);
            lv_obj_update_layout(root);
            assert(lv_color_eq(lv_obj_get_style_text_color(o,0),lv_color_hex(colors[i])));
            assert(lv_obj_get_style_text_opa(o,0)==(i?255:128));
            assert(lv_obj_get_width(o)==(i==1?lv_obj_get_content_width(root)/2:90));
            assert(lv_obj_get_style_pad_left(o,0)==4);
        }
        puts("native dynamic CSS OK");
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"button")){
        lv_obj_t *o=lv_obj_get_child(root,0);
        lv_obj_update_layout(root);
        assert(lv_obj_check_type(o,&lv_buttonmatrix_class) && !lv_obj_get_child_count(o));
        assert(lv_buttonmatrix_has_button_ctrl(o,0,LV_BUTTONMATRIX_CTRL_CHECKED));
        assert(lv_obj_get_width(o)>20 && lv_obj_get_height(o)>8);
        content_layout_t l={.gap={2,4}};
        content_position_t p={.before={0,1,2},.cross={0,0,3}};
        int size[CONTENT_SLOTS][2]={{10,10},{20,10},{12,8}}, pos[CONTENT_SLOTS][2]={0};
        const bool present[CONTENT_SLOTS]={true,true,true};
        content_flex(&l,&p,50,20,size,pos,present,NULL);
        assert(pos[2][0]==0 && pos[2][1]==12 && pos[1][0]==14 && pos[0][0]==36);
        l.direction=8|2;
        content_flex(&l,&p,34,24,size,pos,present,NULL);
        assert(pos[2][0]==22 && pos[1][0]==0 && pos[0][1]==14);
        puts("native button OK");
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"toggle")){check_toggle(display,root);return 0;}
    if(argc==2&&!strcmp(argv[1],"switch")){check_switch(display,root,fd[1]);return 0;}
    if(argc==2&&!strcmp(argv[1],"vertical")){check_vertical(display,root);return 0;}
    if(argc==2&&!strcmp(argv[1],"chart-range")){
        lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
        lv_display_set_buffers(display,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
        lv_display_set_flush_cb(display,matrix_flush);
        lv_obj_update_layout(root);
        lv_refr_now(display);
        // [5,25], [2,25], [10,23], [-15,0], [0.3,0.6], [19,23].
        const int y[][2]={{150,50},{133,46},{189,35},{180,47},{220,20},{170,170}};
        for(int i=0;i<6;i++){
            int x=i*210+100;
            if(i!=5)assert((pixels[y[i][0]][x]&0xffffff)==0xdd0000);
            assert((pixels[y[i][1]][x]&0xffffff)==0x0000dd);
        }
        puts("native chart range: padding, steps, fixed limits, negatives, fractions and flat values OK");
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"chart")){check_chart(display,root,false);return 0;}
    if(argc==2&&!strcmp(argv[1],"chart-single")){check_chart(display,root,true);return 0;}
    if(argc==2&&!strcmp(argv[1],"line")){check_line(display,root);return 0;}
    if(argc==2&&!strcmp(argv[1],"line-two")){
        lv_obj_t *o=lv_obj_get_child(root,0);
        assert(lv_line_get_point_count(o)==2 && lv_line_get_points(o)[1].x==710);
        assert(lv_obj_get_style_line_width(o,0)==1);
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"line-many")){
        lv_obj_t *o=lv_obj_get_child(root,0);
        assert(lv_line_get_point_count(o)==11);
        uint32_t readings[64];
        assert(scene_receive(1));scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        assert(lv_line_get_points(o)[10].x==80 && lv_line_get_points(o)[10].y==5);
        assert(lv_obj_get_width(o)==80);
        return 0;
    }
    if(argc==2&&!strcmp(argv[1],"fit")){check_fit(root);return 0;}
    if(argc==2&&!strcmp(argv[1],"matrix-text")){check_matrix_text(display,root);return 0;}
    if(argc==2&&!strcmp(argv[1],"layers")){check_layers(display,root,top);return 0;}
    assert(lv_obj_get_style_bg_opa(root,0)==LV_OPA_COVER);
    if(argc==2&&!strcmp(argv[1],"layout")){check_layout(root);return 0;}
    if(argc==2&&!strcmp(argv[1],"matrix")){check_matrix(root,fd[1]);return 0;}
    if(argc==2 && !strcmp(argv[1],"overflow")){check_overflow(root);return 0;}
    if(argc==2 && !strcmp(argv[1],"label")){check_labels(root);return 0;}
    assert(lv_obj_get_child_count(root)==0 && lv_obj_get_child_count(top)==1);
    lv_obj_t *box=lv_obj_get_child(top,0);
    assert(lv_obj_get_child_count(box)==1);
    uint32_t readings[64];
    for(int i=0;i<3;i++){
        assert(scene_receive(1));
        scene_publish();scene_swap();scene_apply(readings);
        if(i==1){
            assert(!lv_obj_is_hidden(box));
            lv_obj_update_layout(box);
            float r[4];
            assert(hmi_radii(box,r));
            assert(r[0]==32 && r[1]==0 && r[2]==20 && r[3]==4);
            assert(lv_obj_get_style_shadow_offset_x(box, 0) == 10);
            assert(lv_obj_get_style_shadow_offset_y(box, 0) == 10);
            assert(lv_obj_get_style_shadow_width(box, 0) == 5);
            assert(lv_obj_get_style_shadow_spread(box, 0) == 0);
            assert(lv_obj_get_style_shadow_opa(box, 0) == 255);
            assert(lv_color_to_u32(lv_obj_get_style_shadow_color(box, 0)) % 0x1000000 == 0x888888);
            assert(lv_obj_get_style_opa_layered(box,0)==0);
            assert(scene_active_motions());
            for(int n=0;n<30;n++){
                lv_tick_inc(20);
                if(scene_active_motions())scene_tick_motions(lv_tick_get());
            }
            assert(!scene_active_motions());
            assert(lv_obj_get_style_opa_layered(box,0)==255);
            lv_obj_update_layout(top);
            fprintf(stderr,"box %d child %d\n",lv_obj_get_width(box),lv_obj_get_width(lv_obj_get_child(box,0)));
            assert(lv_obj_get_width(lv_obj_get_child(box,0))==236);
        }else assert(lv_obj_is_hidden(box));
    }
    puts("native editor OK");
}
