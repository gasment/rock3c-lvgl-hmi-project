#include "resources.h"
#include "scene.h"
#include "transition_gl.h"
#include <assert.h>
#include <poll.h>
#include <stdio.h>
#include <string.h>
#ifdef RESOURCE_GLES
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#endif

bool transition_gl_add_item(unsigned page, transition_item_type_t type, unsigned channel, int x, int y, int w,
                            int h, uint32_t color) {
    (void)page;
    (void)type;
    (void)channel;
    (void)x;
    (void)y;
    (void)w;
    (void)h;
    (void)color;
    return false;
}
static const lv_image_dsc_t *wait_image(lv_obj_t *o, int red) {
    for (int i = 0; i < 8; i++) {
        resources_commit();
        const lv_image_dsc_t *p = lv_obj_get_style_bg_image_src(o, 0);
        if (p && p->data[(12 * 32 + 16) * 4 + 2] == red) {
            assert(p->header.w == 32 && p->header.h == 24 && p->data[3] == 0);
            assert(p->data[(12 * 32 + 16) * 4] == 255 - red);
            return p;
        }
        struct pollfd fd = {.fd = resources_fd(), .events = POLLIN};
        assert(poll(&fd, 1, 1500) > 0);
    }
    assert(0);
    return NULL;
}
static void change_image(void) {
    uint32_t values[64] = {0};
    assert(scene_receive(1));
    scene_publish();
    scene_swap();
    scene_apply(values);
}
int main(void) {
    lv_init();
#ifdef RESOURCE_GLES
    lv_display_t *display = lv_opengles_pbuffer_create(1280, 800);
    assert(display);
#else
    lv_display_t *display = lv_display_create(1280, 800);
#endif
    lv_timer_pause(lv_display_get_refr_timer(display));
    lv_obj_t *root = lv_screen_active();
    hmi_scene_t scene = {0};
    assert(scene_load(root, &scene, NULL));
    lv_obj_update_layout(root);
    lv_obj_t *a = lv_obj_get_child(root, 0), *b = lv_obj_get_child(root, 1);
    const lv_image_dsc_t *blue = wait_image(b, 0);
#ifdef RESOURCE_GLES
    lv_refr_now(display);
#endif
    change_image();
    assert(wait_image(a, 0) == blue);
    assert(!resource_set(a, "bg_resource", "../a", 0));
    change_image();
    assert(lv_obj_get_style_bg_image_src(a, 0) == blue);
    resources_commit();
    change_image();
    assert(wait_image(a, 0) == blue);
    change_image();
    assert(wait_image(a, 255) != blue);
    assert(lv_obj_get_style_bg_image_src(b, 0) == blue);
#if LV_USE_FREETYPE
    const lv_font_t *f = lv_obj_get_style_text_font(a, 0);
    assert(f && lv_font_get_glyph_width(f, 'A', 0) > 0);
    assert(resource_set(b, "font_resource", "main", 0));
    assert(resource_font_size(b, 24, 0));
    assert(lv_obj_get_style_text_font(b, 0) == f);
    assert(resource_set(b,"font_weight",NULL,650));
    assert(lv_obj_get_style_text_font(b,0)!=f);
    assert(resource_set(b,"font_weight",NULL,400));
    assert(lv_obj_get_style_text_font(b,0)==f);
#ifdef RESOURCE_GLES
    lv_obj_t *text = lv_label_create(a);
    lv_label_set_text(text, "中文 A");
    lv_refr_now(display);
    puts("offscreen image + text drawn");
#endif
#endif
    puts("resource native OK");
}
