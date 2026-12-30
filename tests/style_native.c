// Headless integration. Input is the binding snapshot emitted by TestNativeStyles.
#include "style_native.h"
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

int main(void) {
    lv_init();
    lv_display_t *display = lv_display_create(480,320);
    lv_obj_t *obj = lv_obj_create(lv_screen_active());
    char key[64], state[32], value[256];
    int32_t columns[65], rows[65];
    unsigned count = 0;
    while(scanf("%63s %31s %255s",key,state,value)==3) {
        hmi_style_slot_t slot;
        assert(hmi_style_resolve(&slot,key,state));
        if(slot.prop == LV_STYLE_GRID_ROW_DSC_ARRAY || slot.prop == LV_STYLE_GRID_COLUMN_DSC_ARRAY)
            assert(hmi_style_grid(obj,&slot,value,slot.prop == LV_STYLE_GRID_ROW_DSC_ARRAY ? rows : columns));
        else if(slot.prop == LV_STYLE_TEXT_FONT)
            assert(hmi_style_font(obj,&slot,LV_FONT_DEFAULT));
        else
            assert(hmi_style_apply(obj,&slot,atoi(value)));
        count++;
    }
    assert(lv_obj_get_style_width(obj,0) == LV_PCT(75));
    assert(lv_obj_get_style_pad_left(obj,0) == 8);
    assert(lv_obj_get_style_radius(obj,0) == 12);
    assert(lv_obj_get_style_layout(obj,0) == LV_LAYOUT_GRID);
    assert(lv_obj_get_style_grid_column_dsc_array(obj,0)[1] == LV_GRID_FR(2));
    assert(lv_obj_get_style_grid_row_dsc_array(obj,0)[0] == 32);
    assert(lv_obj_get_style_bg_opa(obj,0) == 128);
    assert(lv_color_to_u32(lv_obj_get_style_bg_color(obj,0)) == lv_color_to_u32(lv_color_hex(0x123456)));
    lv_style_value_t pressed;
    assert(lv_obj_get_local_style_prop(obj,LV_STYLE_OPA_LAYERED,&pressed,LV_STATE_PRESSED) == LV_STYLE_RES_FOUND);
    assert(pressed.num == 64);
    lv_display_delete(display);
    lv_deinit();
    printf("native slots verified: %u\n", count);
}
