/* TestImageAnimation exports a real scene, resource cache and four binding batches.
 * Use the product GPU path with a deterministic clock and no DRM takeover. */
#include "../linux/lvgl-hmi/resources.c"
#include "scene.h"
#include "transition_gl.h"
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#include "glad/gles2.h"
#include <assert.h>
#include <poll.h>

bool transition_gl_add_item(unsigned page,transition_item_type_t type,unsigned channel,int x,int y,int w,int h,uint32_t color){
    (void)page;(void)type;(void)channel;(void)x;(void)y;(void)w;(void)h;(void)color;
    return false;
}
static uint32_t now;
static uint32_t clock_ms(void){return now;}
static lv_display_t *display;
static lv_draw_buf_t *pixels;
static unsigned errors;
static void frame(unsigned delta){
    now+=delta;
    resources_tick(now);
    scene_tick_motions(now);
    lv_refr_now(display);
}
static void check(unsigned step){
    assert(lv_opengles_pbuffer_read_to_draw_buf(display,pixels)==LV_RESULT_OK);
    /* A blue icon over white at 50% is #7f7fff. When both icon and
     * background breathe, white over black is halved a second time. */
    static const unsigned rgb[][6]={
        {0x000080,0x7f7fff,0x7f7fff,0x7f7fff,0x0000ff,0xffffff},
        {0x0000ff,0x0000ff,0x0000ff,0x0000ff,0x7f7fff,0xffffff},
        {0x0000ff,0x4040c0,0x0000ff,0x0000ff,0x0000ff,0x808080},
        {0xff0000,0xc04040,0x0000ff,0x0000ff,0x0000ff,0x808080},
    };
    const unsigned loops[]={4,1,2,2};
    printf("animation step=%u loops=%u",step,sm_repeating());
    if(sm_repeating()!=loops[step])errors++;
    for(unsigned i=0;i<6;i++){
        const uint8_t *px=lv_draw_buf_goto_xy(pixels,i<3?32+i*64:i==5?80:224,i==3?16:i==4?48:32);
        printf(" %02x%02x%02x",px[2],px[1],px[0]);
        for(int j=0;j<3;j++)
            if(abs((int)px[j]-(int)((rgb[step][i]>>(8*j))&255))>4)errors++;
    }
    puts("");
}
int main(void){
    setbuf(stdout,NULL);
    lv_init();
    display=lv_opengles_pbuffer_create(256,64);
    assert(display);
    printf("GPU %s rotation=%d\n",glGetString(GL_RENDERER),lv_display_get_rotation(display));
    lv_tick_set_cb(clock_ms);
    lv_obj_t *root=lv_screen_active();
    hmi_scene_t scene={0};
    assert(scene_load(root,&scene,NULL));
    lv_obj_set_style_bg_color(root,lv_color_black(),0);
    pixels=lv_draw_buf_create(256,64,LV_COLOR_FORMAT_XRGB8888,LV_STRIDE_AUTO);
    assert(pixels);
    for(unsigned i=0;i<4;i++){
        uint32_t count,readings[64]={0};
        assert(fread(&count,4,1,stdin)==1 && scene_receive(count));
        scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        for(int retry=0;;retry++){
            assert(retry<32);
            resources_commit();
            if(!outstanding)break;
            struct pollfd fd={.fd=resources_fd(),.events=POLLIN};
            assert(poll(&fd,1,3000)>0);
        }
        if(!i){scene_prepare_gpu();resources_prepare_gpu();}
        frame(0);
        // A source change alone must not restart either envelope.
        if(i!=3)frame(500);
        check(i);
    }
    lv_obj_t *pic=lv_obj_get_child(root,0);
    assert(resource_image_loop(pic,0,(1u<<19)|1000));
    frame(0);frame(500);
    assert(lv_opengles_pbuffer_read_to_draw_buf(display,pixels)==LV_RESULT_OK);
    const uint8_t *px=lv_draw_buf_goto_xy(pixels,32,32);
    printf("multi-layer SVG %02x%02x%02x\n",px[2],px[1],px[0]);
    assert(abs(px[2]-128)<=4&&px[0]<4&&px[1]<4);
    assert(sm_repeating()==3);
    assert(resource_part_source(slot(pic),"none"));
    frame(20);
    assert(sm_repeating()==2);
    lv_obj_set_hidden(lv_obj_get_child(root,1),true);
    frame(20);
    assert(!sm_repeating());
    assert(!errors);
    puts("IMAGE ANIMATION PASS");
}
