/* Replay the scene emitted by TestMovieRealAssetsRestore on a surfaceless
 * pbuffer. Check the actual rendered pixels after the production warm-up. */
#include "../linux/lvgl-hmi/resources.c"
#include "scene.h"
#include "transition_gl.h"
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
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
    lv_display_t *display=lv_opengles_pbuffer_create(360,80);
    assert(display);
    lv_tick_set_cb(clock_ms);
    lv_obj_t *root=lv_screen_active();
    hmi_scene_t scene={0};
    assert(scene_load(root,&scene,NULL));
    lv_obj_set_style_bg_color(root,lv_color_hex(0x143557),0);
    lv_obj_update_layout(root);
    assert(lv_obj_get_child_count(root)==6);
    slot_t *items[6];
    for(int i=0;i<6;i++)items[i]=slot(lv_obj_get_child(root,i));
    for(int retry=0;;retry++){
        assert(retry<32);
        resources_commit();
        bool ready=true;
        for(int i=0;i<6;i++)ready &= items[i]->player.movie!=NULL;
        if(ready)break;
        struct pollfd fd={.fd=resources_fd(),.events=POLLIN};
        assert(poll(&fd,1,3000)>0);
    }
    assert(items[0]->shown==items[1]->shown && items[1]->shown!=items[2]->shown);
    assert(items[5]->player.movie->alpha);
    scene_prepare_gpu();
    resources_prepare_gpu();
    lv_draw_buf_t *pixels=lv_draw_buf_create(360,80,LV_COLOR_FORMAT_XRGB8888,LV_STRIDE_AUTO);
    assert(pixels);
    unsigned first[6]={0},last[6]={0},changes[6]={0};
    for(unsigned step=0;step<=120;step++){
        now=(step*1000+30)/60;
        resources_tick(now);
        lv_refr_now(display);
        assert(lv_opengles_pbuffer_read_to_draw_buf(display,pixels)==LV_RESULT_OK);
        for(int i=0;i<6;i++){
            player_t *p=&items[i]->player;
            movie_t *m=p->movie;
            assert(m->frames==(i==3?60:120));
            if(i==3 || i==4)assert(m->aw && !m->layers && m->images_n==1);
            unsigned frame=0;
            while(m->ends[frame]<=now%2000)frame++;
            assert(p->frame==frame);
            lv_area_t area;
            lv_obj_get_coords(items[i]->obj,&area);
            assert(area.x1>=0 && area.y1>=0 && area.x2<360 && area.y2<80);
            unsigned hash=0;
            for(int y=area.y1;y<=area.y2;y++)
                for(int x=area.x1;x<=area.x2;x++){
                    const uint8_t *px=lv_draw_buf_goto_xy(pixels,x,y);
                    hash=hash*31u+px[0]+(px[1]<<8)+(px[2]<<16);
                }
            if(step==0)first[i]=hash;
            else changes[i]+=hash!=last[i];
            last[i]=hash;
        }
    }
    for(int i=0;i<6;i++){
        printf("MOVIE %s w=%d frames=%u pixel_changes=%u loop=%d\n",items[i]->wanted.asset->id,
            items[i]->wanted.w,items[i]->player.movie->frames,changes[i],first[i]==last[i]);
        assert(first[i]==last[i] && changes[i]>10);
    }
    resources_report();
    puts("MOVIE RESTORE PASS");
}
