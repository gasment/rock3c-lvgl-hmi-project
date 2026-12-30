/* Product NanoVG shader regression. EGL pbuffer only, no DRM master. */
#include "lvgl.h"
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#include "style_native.h"
#include "glad/gles2.h"
#include <assert.h>
#include <stdio.h>
#include <stdlib.h>

static lv_display_t *display;
static lv_draw_buf_t *pixels;
static int errors;
static void refresh(void) {
    lv_refr_now(display);
    assert(lv_opengles_pbuffer_read_to_draw_buf(display, pixels) == LV_RESULT_OK);
}
static unsigned rgb(int x, int y) {
    uint8_t *p = lv_draw_buf_goto_xy(pixels, x, y);
    return ((unsigned)p[2] << 16) | (p[1] << 8) | p[0];
}
static void expect(int x, int y, unsigned color) {
    unsigned v = rgb(x, y);
    printf("(%d,%d) %06x expected %06x\n", x, y, v, color);
    if (v != color)
        errors++;
}
static void set(lv_obj_t *obj, const char *prop, const char *state, int n) {
    hmi_style_slot_t slot;
    assert(hmi_style_resolve(&slot, prop, state));
    assert(hmi_style_apply(obj, &slot, n));
}
static lv_obj_t *box(lv_obj_t *parent, int x, int y, int w, int h, int color) {
    lv_obj_t *obj = lv_obj_create(parent);
    lv_obj_remove_style_all(obj);
    lv_obj_set_pos(obj, x, y);
    lv_obj_set_size(obj, w, h);
    lv_obj_set_style_bg_color(obj, lv_color_hex(color), 0);
    lv_obj_set_style_bg_opa(obj, 255, 0);
    lv_obj_set_scrollable(obj, false);
    return obj;
}
int main(void) {
    setbuf(stdout, NULL);
    lv_init();
    display = lv_opengles_pbuffer_create(360, 240);
    assert(display);
    pixels = lv_draw_buf_create(360, 240, LV_COLOR_FORMAT_XRGB8888, LV_STRIDE_AUTO);
    assert(pixels);
    lv_obj_t *root = lv_screen_active();
    lv_obj_set_style_bg_color(root, lv_color_hex(0), 0);
    printf("GPU %s rotation=%d\n",glGetString(GL_RENDERER),lv_display_get_rotation(display));
    /* Two-stop CSS gradients use the same rounded path as solid colors. */
    lv_obj_t *gradient = box(root, 20, 20, 300, 100, 0xff0000);
    set(gradient, "bg_grad_dir", "", LV_GRAD_DIR_LINEAR);
    set(gradient, "bg_grad_angle", "", 136000);
    set(gradient, "bg_grad_color", "", 0x0000ff);
    set(gradient, "bg_main_stop", "", 0);
    set(gradient, "bg_grad_stop", "", 255);
    set(gradient, "bg_main_opa", "", 255);
    set(gradient, "bg_grad_opa", "", 255);
    set(gradient, "radius", "", 12);
    refresh();
    expect(20,20,0);
    printf("GRADIENT 136deg %06x %06x %06x\n",rgb(30,30),rgb(170,70),rgb(309,109));
    assert((rgb(30,30)>>16)>230 && (rgb(309,109)&255)>230);
    assert(abs((int)(rgb(170,70)&255)-128)<=2);
    assert(abs((int)(rgb(245,70)&255)-175)<=2);
    set(gradient, "bg_grad_angle", "checked", -1);
    set(gradient, "bg_grad_color", "checked", 0x00ff00);
    lv_obj_add_state(gradient, LV_STATE_CHECKED);
    for(int w=300; w>=100; w-=200) {
        lv_obj_set_width(gradient,w);
        refresh();
        unsigned color=rgb(20+3*w/4,70);
        printf("GRADIENT corner width=%d %06x\n",w,color);
        assert(abs((int)((color>>8)&255)-160)<=2 && (color&255)==0);
    }
    lv_obj_remove_state(gradient, LV_STATE_CHECKED);
    set(gradient, "bg_grad_dir", "", LV_GRAD_DIR_HOR);
    set(gradient, "bg_main_stop", "", 64);
    set(gradient, "bg_grad_stop", "", 191);
    set(gradient, "bg_main_opa", "", 128);
    refresh();
    assert(abs((int)(rgb(35,70)>>16)-128)<=2);
    expect(105,70,0x0000ff);
    set(gradient, "bg_grad_dir", "", LV_GRAD_DIR_VER);
    refresh();
    expect(70,105,0x0000ff);
    set(gradient, "bg_grad_dir", "", LV_GRAD_DIR_NONE);
    refresh();
    expect(70,105,0xff0000);
    lv_obj_delete(gradient);
    lv_draw_buf_destroy(pixels);
    lv_opengles_pbuffer_t *pb = lv_opengles_pbuffer_get_handle(display);
    lv_deinit();
    lv_opengles_pbuffer_destroy(pb);
    printf("GRADIENTS %s\n", errors ? "FAIL" : "PASS");
    return errors != 0;
}
