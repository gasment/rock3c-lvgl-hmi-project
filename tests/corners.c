#include "src/misc/cache/instance/lv_image_cache.h"
/* Offscreen only. No DRM master, touchscreen, or panel service required. */
#include "corners.h"
#include "gpu_prepare.h"
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#include "style_native.h"
#include <assert.h>
#include <poll.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include "vector.h"
#include "movie.inc"

static void animated_layer(lv_event_t *event) {
    movie_draw(lv_event_get_user_data(event), lv_event_get_current_target(event), lv_event_get_layer(event),
               2, 5100, LV_OPA_COVER);
}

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
/* Exercise the generic fill + mask path without relying on a widget class.
 * The split variant adds a second fill and must use ordinary FBO composition. */
static void masked_surface(lv_event_t *event) {
    lv_layer_t *parent = lv_event_get_layer(event);
    int mode = *(int *)lv_event_get_user_data(event);
    lv_area_t bounds = {40,40,139,139};
    lv_layer_t *child = lv_draw_layer_create(parent, LV_COLOR_FORMAT_ARGB8888, &bounds);
    assert(child);
    lv_draw_fill_dsc_t fill;
    lv_draw_fill_dsc_init(&fill);
    fill.color = lv_color_hex(0xff0000);
    lv_draw_fill(child, &fill, &bounds);
    if (mode == 1) {
        lv_area_t half = {80,40,139,139};
        fill.color = lv_color_hex(0x00ff00);
        lv_draw_fill(child, &fill, &half);
    }
    lv_draw_mask_rect_dsc_t mask;
    lv_draw_mask_rect_dsc_init(&mask);
    mask.radius = 30;
    mask.area = (lv_area_t){40,40,220,139};
    lv_draw_mask_rect(child, &mask);
    lv_draw_image_dsc_t image;
    lv_draw_image_dsc_init(&image);
    image.src = child;
    if (mode == 2) image.opa = 128;
    lv_draw_layer(parent, &image, &bounds);
    fill.color = lv_color_hex(0x0000ff);
    lv_draw_fill(parent, &fill, &(lv_area_t){180,60,205,80});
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
#if LV_USE_DRAW_NANOVG
    hmi_prefetch_layers(300,180,true);
    lv_draw_nanovg_unit_t *unit=hmi_prefetch_unit();
    assert(unit);
    hmi_prefetch_glyph(unit,LV_FONT_DEFAULT,'A');
    lv_nanovg_clean_up(unit);
#endif
    int mode;
    lv_obj_t *surface = box(root, 0, 0, 300, 180, 0);
    lv_obj_add_event_cb(surface, masked_surface, LV_EVENT_DRAW_MAIN, &mode);
    for (mode = 0; mode < 3; ++mode) {
        lv_obj_invalidate(surface);
        refresh();
        expect(41, 41, 0);
        expect(41, 138, 0);
        expect(140, 70, 0);
        expect(190, 70, 0x0000ff);
        if (mode < 2) {
            expect(41, 70, 0xff0000);
            expect(139, 70, mode == 1 ? 0x00ff00 : 0xff0000);
        } else {
            assert(abs((int)(rgb(70, 70) >> 16) - 128) <= 2);
        }
    }
    lv_obj_delete(surface);
    // Check that pooled FBO padding never stretches a translucent layer.
    lv_obj_t *group = box(root, 0, 0, 350, 180, 0xff0000);
    box(group, 130, 0, 90, 180, 0x00ff00);
    lv_obj_set_style_opa_layered(group, 128, 0);
    for (int x = -110; x <= 80; x += 19) {
        lv_obj_set_x(group, x);
        refresh();
        unsigned left = rgb(x+124, 80), middle = rgb(x+135, 80), right = rgb(x+225, 80);
        assert((left >> 16) >= 126 && (left >> 16) <= 130 && !(left & 65535));
        assert((middle >> 8) >= 126 && (middle >> 8) <= 130 && !(middle & 0xff00ff));
        assert(right == left);
    }
    lv_obj_delete(group);
    // Move across a height bucket boundary. Vertical offsets must remain 1:1.
    group = box(root, 0, 0, 260, 225, 0xff0000);
    box(group, 0, 90, 260, 12, 0x00ff00);
    lv_obj_set_style_opa_layered(group, 128, 0);
    for (int y = -64; y <= 64; y += 4) {
        lv_obj_set_y(group, y);
        refresh();
        unsigned top = rgb(125, y+89), middle = rgb(125, y+90);
        printf("VERTICAL y=%d before=%06x first=%06x last=%06x after=%06x\n",
               y, top, middle, rgb(125, y+101), rgb(125, y+102));
        assert((top >> 16) >= 126 && (top >> 16) <= 130 && !(top & 65535));
        assert((middle >> 8) >= 126 && (middle >> 8) <= 130 && !(middle & 0xff00ff));
        assert(rgb(125, y+101) == middle && rgb(125, y+102) == top);
    }
    lv_obj_delete(group);
    puts("LAYER geometry PASS");
    // A square fill inside a rounded track forces a second offscreen layer.
    // Returning from that mask must preserve the popup and earlier siblings.
    group=box(root,10,10,340,160,0xff0000);
    box(group,20,10,36,24,0x00ff00);
    lv_obj_t *bar=lv_bar_create(group);
    lv_obj_remove_style_all(bar);
    lv_obj_set_pos(bar,20,40);
    lv_obj_set_size(bar,300,60);
    lv_obj_set_style_bg_color(bar,lv_color_hex(0x0000ff),0);
    lv_obj_set_style_bg_opa(bar,255,0);
    lv_obj_set_style_radius(bar,10,0);
    lv_obj_set_style_bg_color(bar,lv_color_hex(0xffffff),LV_PART_INDICATOR);
    lv_obj_set_style_bg_opa(bar,255,LV_PART_INDICATOR);
    lv_obj_set_style_radius(bar,0,LV_PART_INDICATOR);
    lv_bar_set_value(bar,60,LV_ANIM_OFF);
    box(group,20,110,36,24,0x00ff00);
    for(int i=1;i<=7;i++){
        int y=60-i*7, a=i*32;
        lv_obj_set_y(group,y);
        lv_obj_set_style_opa_layered(group,a,0);
        refresh();
        unsigned bg=rgb(100,y+15),before=rgb(40,y+20),track=rgb(290,y+70);
        unsigned fill=rgb(80,y+70),after=rgb(40,y+120);
        printf("NESTED alpha=%d bg=%06x before=%06x track=%06x fill=%06x after=%06x\n",a,bg,before,track,fill,after);
        if(abs((int)(bg>>16)-a)>2 || before!=after || abs((int)(before>>8)-a)>2 ||
           abs((int)track-a)>2 || abs((int)(fill&255)-a)>2 || fill!=(fill&255)*0x010101u)errors++;
    }
    lv_obj_delete(group);
    // Equal-sized parent and child must not alias the same pooled texture.
    group=box(root,20,20,120,90,0xff0000);
    lv_obj_t *same=box(group,0,0,120,90,0x00ff00);
    lv_obj_set_style_opa_layered(group,128,0);
    lv_obj_set_style_opa_layered(same,128,0);
    refresh();
    unsigned mix=rgb(60,60);
    printf("NESTED equal-size %06x\n",mix);
    if(abs((int)(mix>>16)-64)>2 || abs((int)((mix>>8)&255)-64)>2 || (mix&255))errors++;
    lv_obj_delete(group);
    lv_obj_t *label = lv_label_create(root);
    lv_obj_set_style_text_color(label, lv_color_hex(0xffffff), 0);
    lv_obj_set_pos(label, 10, 10);
    lv_label_set_text(label, "A Sensor 01 99.5 %");
    refresh();
    unsigned count = 0, checksum = 0;
    for(int y=10;y<42;y++) for(int x=10;x<210;x++) {
        unsigned pixel = rgb(x,y);
        if(pixel) count++;
        checksum = checksum*31u + pixel;
    }
    printf("GLYPHS count=%u checksum=%u\n",count,checksum);
    assert(count>200);
    lv_obj_set_style_opa_layered(label, 128, 0);
    refresh();
    unsigned faded = 0;
    for(int y=10;y<42;y++) for(int x=10;x<210;x++) {
        unsigned pixel = rgb(x,y);
        if(pixel) faded++;
        assert((pixel & 255)<=130);
    }
    assert(faded>count*9/10);
    // Two glyph runs share a texture but have different parent clips. Compare
    // visible pixels with the unclipped run, including partially cut glyphs.
    lv_obj_set_style_opa_layered(label, 255, 0);
    lv_obj_t *clips[2];
    for(int i=0;i<2;i++){
        clips[i]=box(root,13+i*19,63+i*50,69,10,0);
        lv_obj_t *run=lv_label_create(clips[i]);
        lv_obj_set_style_text_color(run,lv_color_hex(0xffffff),0);
        lv_obj_set_pos(run,-3-i*19,-3);
        lv_label_set_text(run,lv_label_get_text(label));
    }
    refresh();
    for(int i=0;i<2;i++){
        int left=13+i*19;
        unsigned lit=0;
        for(int y=0;y<32;y++)for(int x=10;x<210;x++){
            bool inside=x>=left && x<left+69 && y>=3 && y<13;
            unsigned expected=inside?rgb(x,y+10):0;
            unsigned actual=rgb(x,y+60+i*50);
            if(actual!=expected)errors++;
            lit+=actual!=0;
        }
        printf("GLYPH_CLIP run=%d pixels=%u errors=%d\n",i,lit,errors);
        assert(lit>30);
        lv_obj_delete(clips[i]);
    }
    lv_obj_delete(label);
    lv_obj_t *o = box(root, 48, 40, 200, 140, 0xff0000);
    set(o, "radius_tl", "", 90);
    set(o, "radius_br", "", 50);
    set(o, "radius_tl", "pressed", 0);
    set(o, "border_width", "", 6);
    set(o, "border_color", "", 0x00ff00);
    set(o, "outline_pad", "", 4);
    set(o, "outline_width", "", 6);
    set(o, "outline_color", "", 0x0000ff);
    set(o, "shadow_width", "", 8);
    set(o, "shadow_offset_x", "", 32);
    set(o, "shadow_color", "", 0xffffff);
    set(o, "shadow_opa", "", 255);
    refresh();
    struct pollfd p = {.fd = hmi_corner_fd(), .events = POLLIN};
    assert(p.fd >= 0 && poll(&p, 1, 3000) > 0);
    hmi_corner_commit();
    refresh();
    expect(52, 44, 0);
    expect(240, 48, 0xff0000);
    expect(51, 175, 0x00ff00);
    expect(93, 56, 0x00ff00);
    expect(130, 32, 0x0000ff);
    expect(130, 37, 0);
    expect(150, 110, 0xff0000);
    expect(265, 94, 0xffffff);
    expect(290, 90, 0);
    lv_point_t point = {52, 44};
    assert(!lv_obj_hit_test(o, &point));
    lv_obj_set_pressed(o, true);
    refresh();
    assert(lv_obj_hit_test(o, &point));
    expect(56, 48, 0xff0000);
    lv_obj_set_pressed(o, false);
    set(o, "shadow_offset_x", "", -32);
    set(o, "shadow_color", "", 0xff00ff);
    lv_obj_set_style_bg_opa(o, 0, 0);
    refresh();
    expect(150, 110, 0);
    expect(27, 140, 0xff00ff);
    expect(265, 94, 0);
    set(o, "border_width", "", 0);
    set(o, "outline_width", "", 0);
    set(o, "shadow_width", "", 0);
    lv_obj_t *child = box(o, 0, 0, 200, 140, 0x00ffff);
    refresh();
    assert(lv_indev_search_obj(o, &point) == NULL);
    lv_point_t inner = {150, 110};
    assert(lv_indev_search_obj(o, &inner) == child);
    expect(55, 47, 0);
    expect(239, 48, 0x00ffff);
    expect(54, 171, 0x00ffff);
    expect(241, 172, 0);
    expect(150, 110, 0x00ffff);
    lv_obj_delete(child);
    static uint32_t data[200 * 140];
    for (unsigned i = 0; i < 200 * 140; i++)
        data[i] = 0xffffaa00;
    lv_image_dsc_t img = {.header = {.magic = LV_IMAGE_HEADER_MAGIC,
                                     .cf = LV_COLOR_FORMAT_ARGB8888,
                                     .w = 200,
                                     .h = 140,
                                     .stride = 800},
                          .data_size = sizeof(data),
                          .data = (uint8_t *)data};
    lv_obj_set_style_bg_image_src(o, &img, 0);
    refresh();
    expect(55, 47, 0);
    expect(239, 48, 0xffaa00);
    expect(241, 172, 0);
    expect(150, 110, 0xffaa00);
    lv_obj_set_style_bg_image_src(o, NULL, 0);
    float transforms[1][10], matrix[6] = {1, 0, 0, 1, 0, 0};
    movie_t movie = {.images = &img, .w = 200, .h = 140, .layers = 1, .matrices = matrix};
    player_t player = {.movie = &movie, .transforms = transforms};
    lv_obj_add_event_cb(o, animated_layer, LV_EVENT_DRAW_MAIN, &player);
    refresh();
    expect(55, 47, 0);
    expect(239, 48, 0xffaa00);
    matrix[4] = 65;
    lv_obj_invalidate(o);
    refresh();
    expect(80, 110, 0);
    expect(150, 110, 0xffaa00);
    expect(241, 172, 0);
    lv_obj_remove_event_cb(o, animated_layer);
    lv_image_cache_drop(&img);
    lv_obj_set_size(o, 80, 64);
    set(o, "radius_tl", "", 20);
    set(o, "radius_br", "", 16);
    set(o, "outline_pad", "", -8);
    set(o, "outline_width", "", 4);
    set(o, "shadow_width", "", 4);
    set(o, "shadow_spread", "", -3);
    refresh();
    expect(86, 45, 0x0000ff);
    expect(86, 37, 0);
    expect(25, 72, 0xff00ff);
    // Exercise LRU replacement across flushes, then revisit the original shape.
    for (int i = 0; i < 134; i++) {
        set(o, "radius_tl", "", 5 + i % 32);
        set(o, "radius_tr", "", 5 + 6 * (i / 32));
        lv_refr_now(display);
    }
    set(o, "radius_tl", "", 20);
    set(o, "radius_tr", "", 0);
    refresh();
    expect(25, 72, 0xff00ff);
    set(o, "shadow_width", "", 0);
    lv_obj_set_size(o, 200, 140);
    lv_obj_update_layout(o);
    set(o, "radius_tl", "", 300);
    set(o, "radius_tr", "", 300);
    float r[4];
    assert(hmi_radii(o, r));
    assert(fabsf(r[0] - 100) < .01 && fabsf(r[1] - 100) < .01);
    hmi_corner_report();
    lv_draw_buf_destroy(pixels);
    lv_opengles_pbuffer_t *pb = lv_opengles_pbuffer_get_handle(display);
    lv_deinit();
    lv_opengles_pbuffer_destroy(pb);
    printf("CORNERS %s\n", errors ? "FAIL" : "PASS");
    return errors != 0;
}
