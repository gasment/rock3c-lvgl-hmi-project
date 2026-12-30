/* TestImageTint emits the production scene and four binding updates.
 * Verify final pixels on the product renderer without taking over DRM. */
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

int main(void){
    setbuf(stdout,NULL);
    lv_init();
    lv_display_t *display=lv_opengles_pbuffer_create(704,64);
    assert(display);
    printf("GPU %s rotation=%d\n",glGetString(GL_RENDERER),lv_display_get_rotation(display));
    lv_tick_set_cb(clock_ms);
    lv_obj_t *root=lv_screen_active();
    hmi_scene_t scene={0};
    assert(scene_load(root,&scene,NULL));
    lv_obj_set_style_bg_color(root,lv_color_black(),0);
    lv_draw_buf_t *pixels=lv_draw_buf_create(704,64,LV_COLOR_FORMAT_XRGB8888,LV_STRIDE_AUTO);
    assert(pixels);
    unsigned errors=0;
    for(int step=0;step<4;step++){
        uint32_t count,readings[64]={0};
        assert(fread(&count,4,1,stdin)==1 && scene_receive(count));
        scene_publish();scene_swap();scene_apply(readings);
        lv_obj_update_layout(root);
        lv_obj_t *keys=lv_obj_get_child(root,2);
        assert(lv_obj_check_type(keys,&lv_buttonmatrix_class));
        if(step%2)lv_buttonmatrix_set_button_ctrl(keys,0,LV_BUTTONMATRIX_CTRL_CHECKED);
        else lv_buttonmatrix_clear_button_ctrl(keys,0,LV_BUTTONMATRIX_CTRL_CHECKED);
        for(int retry=0;;retry++){
            assert(retry<32);
            resources_commit();
            if(!outstanding)break;
            struct pollfd fd={.fd=resources_fd(),.events=POLLIN};
            assert(poll(&fd,1,3000)>0);
        }
        if(!step){scene_prepare_gpu();resources_prepare_gpu();}
        if(!step)now+=50;
        scene_tick_motions(now);
        lv_refr_now(display);
        if(step){
            now+=100;resources_tick(now);scene_tick_motions(now);lv_refr_now(display);
            assert(lv_opengles_pbuffer_read_to_draw_buf(display,pixels)==LV_RESULT_OK);
            printf("TINT mid=%d active=%u",step,sm_active());
            for(int i=0;i<7;i++){
                const uint8_t *v=lv_draw_buf_goto_xy(pixels,32+64*i,i==3?16:32);
                printf(" %02x%02x%02x",v[2],v[1],v[0]);
                if(i>=4 && (abs(v[0]-128)>4||abs(v[2]-128)>4||abs(v[1]-(i==6?128:0))>4))errors++;
                if(i==3 && (abs(v[1]-128)>4||abs(v[2]-128)>4||v[0]<250))errors++;
            }
            unsigned mixing=0;
            for(slot_t *s=slots;s;s=s->next){
                if(!s->previous||(!s->outgoing&&!s->player.movie))continue;
                mixing++;
                if(step==2){
                    assert(s->outgoing&&s->player.movie);
                    assert(s->outgoing->time>=300 && s->player.time==100);
                    assert(s->outgoing->frame!=s->player.frame);
                }
            }
            printf(" movies=%u",mixing);
            if(mixing!=5)errors++;
            for(int i=0;i<5;i++){
                const uint8_t *v=lv_draw_buf_goto_xy(pixels,480+64*LV_MIN(i,3),i<3?32:i==3?16:48);
                printf(" %02x%02x%02x",v[2],v[1],v[0]);
                if(abs(v[0]-128)>4||v[1]>4||abs(v[2]-128)>4)errors++;
            }
            const uint8_t *bg=lv_draw_buf_goto_xy(pixels,207,16);
            printf(" key-bg=%02x%02x%02x",bg[2],bg[1],bg[0]);
            if(abs(bg[0]-128)>4||bg[1]>4||abs(bg[2]-128)>4)errors++;
            puts("");
            now+=120;scene_tick_motions(now);
        }
        resources_tick(now);
        lv_refr_now(display);
        assert(lv_opengles_pbuffer_read_to_draw_buf(display,pixels)==LV_RESULT_OK);
        const unsigned icon[]={0xff0000,0,0x0000ff,0x123d6f};
        const unsigned expected[]={icon[step],0x008000,step%2?0x0000ff:0xffff00,
            step%2?0x00ffff:0xff00ff,step%2?0xff00ff:0x00ffff};
        printf("TINT step=%d",step);
        for(slot_t *s=slots;s;s=s->next)assert(!s->previous&&!s->outgoing);
        for(int i=0;i<5;i++){
            const uint8_t *v=lv_draw_buf_goto_xy(pixels,480+64*LV_MIN(i,3),i<3?32:i==3?16:48);
            if(v[1]>4||v[step%2?2:0]<250||v[step%2?0:2]>4)errors++;
        }
        for(unsigned i=0;i<5;i++){
            const uint8_t *px=lv_draw_buf_goto_xy(pixels,i<3?32+i*64:224,i<3?32:i==3?16:48);
            printf(" %02x%02x%02x",px[2],px[1],px[0]);
            for(int j=0;j<3;j++)
                if(abs((int)px[j]-(int)((expected[i]>>(8*j))&255))>1)errors++;
        }
        puts("");
    }
    assert(!sm_active());
    slot_t *pic=slot(lv_obj_get_child(root,7));
    const char *sources[]={"three","tiles","pair"};
    // After 100 ms the new WebP or GIF is green, the atlas is red.
    // At 320 ms the outgoing WebP has wrapped to blue.
    const int mid[][3]={{128,128,0},{128,0,128},{128,128,0}};
    for(int i=0;i<3;i++){
        assert(resource_part_source(pic,sources[i]));
        for(int retry=0;retry<10;retry++){
            resources_commit();
            if(!outstanding)break;
            struct pollfd fd={.fd=resources_fd(),.events=POLLIN};
            assert(poll(&fd,1,3000)>0);
        }
        assert(pic->previous&&pic->player.movie);
        now+=100;resources_tick(now);scene_tick_motions(now);lv_refr_now(display);
        assert(pic->player.frame==1);
        assert((pic->player.movie->aw>0)==(i==1));
        assert(lv_opengles_pbuffer_read_to_draw_buf(display,pixels)==LV_RESULT_OK);
        const uint8_t *v=lv_draw_buf_goto_xy(pixels,480,32);
        printf("MIX %s %02x%02x%02x\n",sources[i],v[2],v[1],v[0]);
        for(int j=0;j<3;j++)if(abs(v[2-j]-mid[i][j])>4)errors++;
        now+=120;resources_tick(now);scene_tick_motions(now);lv_refr_now(display);
        assert(!pic->previous&&!pic->outgoing&&!sm_active());
    }
    assert(resource_part_source(pic,"none"));
    assert(!pic->shown&&!pic->player.movie);
    resources_report();
    assert(!errors);
    puts("TINT PASS");
}
