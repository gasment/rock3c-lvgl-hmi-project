#include "scene.h"
#include "transition_gl.h"
#include <assert.h>
#include <stdio.h>
#include <string.h>

bool transition_gl_add_item(unsigned page,transition_item_type_t type,unsigned channel,int x,int y,int width,int height,uint32_t color){
    (void)page;(void)type;(void)channel;(void)x;(void)y;(void)width;(void)height;(void)color;
    return false;
}

int main(void){
    lv_init();
    lv_display_t *d=lv_display_create(480,320);
    lv_obj_t *root=lv_screen_active();
    hmi_scene_t scene={0};
    assert(scene_load(root,&scene,NULL));
    lv_obj_t *group=lv_obj_get_child(root,0);
    lv_obj_t *msg=lv_obj_get_child(group,0);
    for(int i=0;i<2;i++){
        uint32_t n,readings[64];
        uint64_t ts[2];
        assert(fread(&n,4,1,stdin)==1&&fread(ts,8,2,stdin)==2);
        assert(scene_receive(n));
        scene_publish();scene_swap();scene_apply(readings);
        assert(!strcmp(lv_label_get_text(msg),i?"Ready":"Hello"));
        assert(lv_color_to_u32(lv_obj_get_style_text_color(msg,0))==lv_color_to_u32(lv_color_hex(i?0xaabbcc:0x123456)));
        assert(lv_slider_get_value(lv_obj_get_child(group,1))==32);
        assert(lv_obj_has_state(lv_obj_get_child(group,2),LV_STATE_CHECKED));
        assert(lv_bar_get_value(lv_obj_get_child(group,3))==32);
        assert(lv_obj_has_state(lv_obj_get_child(group,4),LV_STATE_DISABLED));
        assert(lv_arc_get_value(lv_obj_get_child(group,5))==32);
        assert(lv_led_get_brightness(lv_obj_get_child(group,6))==LV_LED_BRIGHT_MIN);
        assert(lv_keyboard_get_textarea(lv_obj_get_child(group,9))==lv_obj_get_child(group,8));
    }
    lv_display_delete(d);
    lv_deinit();
    puts("widget routes OK");
}
