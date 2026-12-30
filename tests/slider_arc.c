/* HMI_ARC_SCENE / HMI_ARC_BENCH fixtures, offscreen only. Re-enter
 * through the same Slider visibility hook without reloading the tree. */
#define _POSIX_C_SOURCE 200809L
#include <assert.h>
#include <time.h>
#include "../linux/lvgl-hmi/scene.c"
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#include "glad/gles2.h"
bool transition_gl_add_item(unsigned page,transition_item_type_t type,unsigned channel,int x,int y,int w,int h,uint32_t color){
    (void)page;(void)type;(void)channel;(void)x;(void)y;(void)w;(void)h;(void)color;
    return false;
}
static uint32_t simulation;
static unsigned renders;
// Pbuffer's default flush copies the entire framebuffer to CPU memory.
// Keep explicit readback for pixel checks only. Timed draws wait on glFinish.
static void offscreen_ready(lv_display_t *d,const lv_area_t *area,uint8_t *buf){
    (void)area;(void)buf;
    if(lv_display_flush_is_last(d))renders++;
    lv_display_flush_ready(d);
}
static uint32_t sim_clock(void){return simulation;}
static double clock_us(void){
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC,&t);
    return t.tv_sec*1e6+t.tv_nsec*.001;
}
static int cmp_sample(const void *a,const void *b){
    double d=*(const double*)a-*(const double*)b;
    return (d>0)-(d<0);
}
static void arc_pixel(lv_draw_buf_t *buf,int x,int y,int rgb){
    const uint8_t *px=lv_draw_buf_goto_xy(buf,x,y);
    printf(" (%d,%d)=%02x%02x%02x",x,y,px[2],px[1],px[0]);
    for(int j=0;j<3;j++)assert(abs(px[j]-((rgb>>(8*j))&255))<5);
}
int main(int argc,char **argv){
    setbuf(stdout,NULL);
    lv_init();
    lv_display_t *d=lv_opengles_pbuffer_create(1280,800);
    assert(d);
    printf("GPU %s rotation=%d\n",glGetString(GL_RENDERER),lv_display_get_rotation(d));
    lv_tick_set_cb(sim_clock);
    lv_obj_t *root=lv_screen_active();
    hmi_scene_t sc={0};
    assert(scene_load(root,&sc,NULL));
    lv_obj_set_style_bg_color(root,lv_color_black(),0);
    uint32_t readings[64]={0};
    assert(scene_receive(0));
    scene_publish();scene_swap();scene_apply(readings);
    lv_obj_update_layout(root);
    scene_prepare_gpu();lv_refr_now(d);glFinish();
    if(argc==1){
        simulation=400;scene_tick_motions(simulation);lv_refr_now(d);
        lv_draw_buf_t *buf=lv_draw_buf_create(1280,800,LV_COLOR_FORMAT_XRGB8888,LV_STRIDE_AUTO);
        assert(buf && lv_opengles_pbuffer_read_to_draw_buf(d,buf)==LV_RESULT_OK);
        arc_pixel(buf,30,120,0x247ade);arc_pixel(buf,210,120,0x334455);
        arc_pixel(buf,120,30,0xffffff);arc_pixel(buf,120,120,0);
        arc_pixel(buf,120,210,0);arc_pixel(buf,268,120,0x69cb91);
        arc_pixel(buf,425,55,0x334455);arc_pixel(buf,600,120,0);
        arc_pixel(buf,600,28,0x247ade);arc_pixel(buf,692,120,0x247ade);
        arc_pixel(buf,600,212,0x247ade);arc_pixel(buf,508,120,0x247ade);
        slider_confirm(tree[3].slider,0);
        simulation+=1000;scene_tick_motions(simulation);lv_refr_now(d);
        assert(lv_opengles_pbuffer_read_to_draw_buf(d,buf)==LV_RESULT_OK);
        arc_pixel(buf,600,28,0x334455);arc_pixel(buf,692,120,0x334455);
        puts(" OK");return 0;
    }
    enum {N=600};
    lv_display_set_flush_cb(d,offscreen_ready);
    double cost[N],sum=0;
    int n=0,slow=0;
    for(int round=0;round<=N/60;round++){
        uint32_t start=simulation;
        for(unsigned i=1;i<=3;i++)slider_show(i,simulation);
        for(int frame=1;frame<=60;frame++){
            simulation=start+frame*1000/60;
            double t=clock_us();
            scene_tick_motions(simulation);lv_refr_now(d);glFinish();
            double us=clock_us()-t;
            if(round){cost[n++]=us;sum+=us;slow+=us>1e6/60;}
            if(frame==30)assert(scene_active_motions()==3);
        }
        assert(!scene_active_motions());
    }
    assert(renders==N+60);
    qsort(cost,N,sizeof(double),cmp_sample);
    printf("%s n=%d us mean=%.1f p50=%.1f p95=%.1f max=%.1f over_budget=%d\n",
           argv[1],n,sum/N,cost[N/2-1],cost[95*N/100-1],cost[N-1],slow);
    return 0;
}
