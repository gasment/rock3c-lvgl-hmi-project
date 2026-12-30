// Use the production resource scheduler with a deterministic clock.
#include "../linux/lvgl-hmi/resources.c"
#include "scene.h"
#include "buttonmatrix.h"
#include "transition_gl.h"
#include <assert.h>
#include <poll.h>
bool transition_gl_add_item(unsigned page,transition_item_type_t type,unsigned channel,int x,int y,int w,int h,uint32_t color){
    (void)page;(void)type;(void)channel;(void)x;(void)y;(void)w;(void)h;(void)color;
    return false;
}
static uint32_t now;
static uint32_t clock_ms(void){return now;}
static void wait_assets(slot_t *a,slot_t *b){
    for(int i=0;i<10;i++){
        resources_commit();
        if(a->shown&&b->shown&&same(a->wanted,a->shown->key)&&same(b->wanted,b->shown->key))return;
        struct pollfd fd={.fd=resources_fd(),.events=POLLIN};
        assert(poll(&fd,1,1000)>0);
    }
    assert(0);
}
static bool flushed;
static lv_indev_data_t sample;
static void pointer_read(lv_indev_t *indev,lv_indev_data_t *out){(void)indev;*out=sample;}
static void flush(lv_display_t *d,const lv_area_t *area,uint8_t *px){
    (void)area;(void)px;flushed=true;lv_display_flush_ready(d);
}
// Two virtual image keys in a dynamic matrix. Feed a tiny in-memory decoded
// resource to keep this regression independent of GPU/asset import support.
static void check_matrix_animation(lv_display_t *display,lv_obj_t *root){
    uint32_t data[]={
        4,8,0,2,2, 0,1,1,1,0,0,0,0, 1,1,
        4,0x3165796b,4,0x20202020,1,4,4,0,0,16,16,0,0,0,1,1,0,
        4,0x3265796b,4,0x20202020,1,4,4,0,0,16,16,0,0,0,1,1,0,
    };
    FILE *input=fmemopen(data,sizeof(data),"rb");
    assert(input);
    matrix_t *m=bm_create(root,input,sizeof(data));
    fclose(input);
    assert(m);
    lv_obj_t *obj=bm_obj(m);
    assert(!lv_obj_get_child_count(obj));
    lv_obj_set_size(obj,160,120);
    static uint32_t frame[120][320],blue[16*16];
    for(unsigned i=0;i<16*16;i++)blue[i]=0xff0000ff;
    lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(display,frame,NULL,sizeof frame,LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(display,flush);
    assets[0]=(asset_t){.id="blue",.width=16,.height=16};
    total=1;
    entry_t image={.key={assets,16,16,0,5100},
        .img={.data=(const uint8_t *)blue,.data_size=sizeof blue,
              .header={.magic=LV_IMAGE_HEADER_MAGIC,.cf=LV_COLOR_FORMAT_ARGB8888,.w=16,.h=16,.stride=64}}};
    cache=&image;
    slot_t *second=slots,*first=slots->next;
    bm_style_route_t shared,checked,local,bg;
    assert(!bm_style_route(m,1,"container","default","anim_image",&shared));
    assert(bm_style_route(m,0,"image","default","anim_image",&shared));
    assert(bm_style_route(m,0,"image","checked","anim_image",&checked));
    assert(bm_style_route(m,2,"image","default","anim_image",&local));
    assert(bm_style_route(m,1,"image","default","anim_bg",&bg));
    int blink=(3<<19)|1000;
    assert(!bm_style_apply(m,0,shared,1,NULL));
    assert(bm_style_apply(m,0,shared,blink,NULL));
    assert(bm_style_apply(m,0,checked,0,NULL));
    assert(bm_style_apply(m,2,local,0,NULL));
    for(unsigned i=1;i<=2;i++){
        assert(bm_set(m,i,BM_SRC,0,"blue"));
        assert(bm_set(m,i,BM_HIDDEN,0,NULL));
    }
    bm_flush();request(first);request(second);
    assert(first->shown==cache&&second->shown==cache);
    lv_refr_now(display);
    assert(first->player.has_box&&second->player.has_box&&sm_repeating()==1);
    uint32_t *a=&frame[first->player.box.y1+8][first->player.box.x1+8];
    uint32_t *b=&frame[second->player.box.y1+8][second->player.box.x1+8];
    assert((*a&0xffffff)==255&&(*b&0xffffff)==255);
    now=400;
    assert(bm_style_apply(m,0,shared,blink,NULL));
    assert(bm_style_apply(m,1,bg,blink,NULL));
    lv_refr_now(display);
    assert(sm_repeating()==2);
    sm_tick(now=510);lv_refr_now(display);
    assert((*a&0xffffff)!=255&&(*b&0xffffff)==255);
    assert(bm_style_apply(m,1,bg,0,NULL));
    assert(bm_set(m,1,BM_CHECKED,1,NULL));
    bm_flush();lv_refr_now(display);
    assert(!sm_active()&&(*a&0xffffff)==255);
    assert(bm_set(m,1,BM_CHECKED,0,NULL));
    assert(bm_style_apply(m,2,local,blink,NULL));
    bm_flush();lv_refr_now(display);
    assert(sm_repeating()==2);
    assert(bm_set(m,1,BM_SRC,0,"none"));
    assert(bm_set(m,2,BM_HIDDEN,1,NULL));
    bm_flush();
    assert(!sm_active());
    sm_tick(++now);lv_refr_now(display);
    assert(!sm_active());
    assert(bm_set(m,1,BM_SRC,0,"blue"));
    assert(bm_set(m,2,BM_HIDDEN,0,NULL));
    bm_flush();request(first);lv_refr_now(display);
    assert(sm_repeating()==2);
    lv_obj_set_hidden(obj,true);sm_tick(++now);
    assert(!sm_active());
    lv_obj_set_hidden(obj,false);lv_refr_now(display);
    assert(sm_repeating()==2);
    lv_obj_delete(obj);
    assert(!sm_active()&&!slots&&!image.refs);
    cache=NULL;
    puts("matrix image loops: same value, states, row overrides, none, shrink, resume and deletion OK");
}
static void check_matrix(lv_display_t *display,lv_obj_t *root,const char *mode){
    lv_obj_t *o=lv_obj_get_child(root,0);
    assert(lv_obj_check_type(o,&lv_buttonmatrix_class)&&!lv_obj_get_child_count(o));
    if(!strcmp(mode,"wrap")){
        lv_obj_update_layout(root);
        assert(lv_obj_get_height(o)==50);
        lv_obj_set_width(o,60);
        lv_obj_update_layout(root);
        assert(lv_obj_get_height(o)>55);
        lv_obj_set_width(o,200);
        lv_obj_update_layout(root);
        assert(lv_obj_get_height(o)==50);
        puts("matrix images OK");
        return;
    }
    if(!strcmp(mode,"fit")){
        lv_obj_update_layout(root);
        assert(lv_obj_get_width(o)==74 && lv_obj_get_height(o)==138);
        puts("matrix images OK");
        return;
    }
    slot_t *b=slots,*a=b->next;
    assert(a->part&&b->part&&a->obj==o&&b->obj==o);
    wait_assets(a,b);
    assert(a->shown&&!a->player.movie&&b->player.movie&&!b->player.playing&&b->player.frame==2);
    static uint32_t pixels[320*120];
    lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(display,pixels,NULL,sizeof pixels,LV_DISPLAY_RENDER_MODE_FULL);
    lv_display_set_flush_cb(display,flush);
    lv_refr_now(display);
    assert(flushed&&movie_draws>0&&a->player.has_box);
    assert((pixels[50*320+74]&0xffffff)==(!strcmp(mode,"grid")?0x247ade:0x0000ff));
    assert(b->player.box.y1<a->player.box.y1);
    if(!strcmp(mode,"grid")) {
        assert(b->player.box.y1==8 && b->player.box.x1==163);
        assert((pixels[6*320+161]&0xffffff)==0x123499);
    }
    if(!strcmp(mode,"flex")) assert(b->player.box.x1==165);
    lv_indev_t *pointer=lv_indev_create();
    lv_indev_set_type(pointer,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(pointer,pointer_read);
    lv_indev_set_mode(pointer,LV_INDEV_MODE_EVENT);
    sample=(lv_indev_data_t){.point={74,50},.state=LV_INDEV_STATE_PRESSED};
    lv_indev_read(pointer);
    assert(!a->shown&&!a->wanted.asset);
    sample.state=LV_INDEV_STATE_RELEASED;
    lv_indev_read(pointer);
    lv_indev_delete(pointer);
    assert(lv_buttonmatrix_has_button_ctrl(o,0,LV_BUTTONMATRIX_CTRL_CHECKED));
    wait_assets(a,b);
    assert(a->player.movie&&b->player.movie&&a->player.playing);
    assert(a->player.movie->aw==16&&a->player.movie->ah==16);
    assert(b->player.movie->aw==(unsigned)LV_MIN(b->wanted.w,b->wanted.h));
    assert((a->player.movie==b->player.movie)==same(a->wanted,b->wanted));
    assert(scene_active_motions()==1);
    scene_tick_motions(now=150);
    lv_refr_now(display);
    assert(a->player.box.x1==66 && b->player.box.y1<a->player.box.y1);
    assert((pixels[20*320+74]&0xffffff)!=(uint32_t)0x334155);
    assert((pixels[20*320+74]&0xffffff)!=(uint32_t)0x2563eb);
    scene_tick_motions(now=300);
    assert(!scene_active_motions());
    resources_tick(now=300);
    assert(a->player.frame>0&&b->player.frame==2);
    resource_part_hidden(a,true);resources_tick(now=310);
    double paused=a->player.time;
    resources_tick(now=700);assert(a->player.time==paused);
    resource_part_hidden(a,false);resources_tick(now=710);
    resources_tick(now=810);assert(a->player.time>paused);
    lv_obj_clean(root);
    assert(!slots);
    puts("matrix images OK");
}
int main(int argc,char **argv){
    (void)argv;
    lv_init();
    lv_tick_set_cb(clock_ms);
    lv_display_t *display=argc==2?lv_display_create(320,120):lv_display_create(1280,800);
    lv_timer_pause(lv_display_get_refr_timer(display));
    lv_obj_t *root=lv_screen_active();
    if(argc==2&&!strcmp(argv[1],"matrix-animation")){check_matrix_animation(display,root);return 0;}
    hmi_scene_t scene={0};
    assert(scene_load(root,&scene,NULL));
    lv_obj_update_layout(root);
    if(argc==2){check_matrix(display,root,argv[1]);return 0;}
    assert(lv_obj_get_child_count(root)==2);
    lv_obj_t *a=lv_obj_get_child(root,0),*b=lv_obj_get_child(root,1);
    assert(lv_obj_check_type(a,&lv_image_class)&&lv_obj_check_type(b,&lv_image_class));
    assert(!lv_obj_get_child_count(a)&&!lv_obj_get_child_count(b));
    assert(lv_obj_is_clickable(a)&&lv_obj_get_width(a)==16&&lv_obj_get_height(a)==12);
    slot_t *sa=slot(a),*sb=slot(b);
    wait_assets(sa,sb);
    assert(lv_image_get_src(a)==&sa->shown->img);
    player_t *p=&sb->player;
    assert(p->movie&&!p->playing&&!p->enabled&&p->frame==2&&p->rate==1.5);
    assert(resource_control(b,8,0));
    resources_tick(now=1000);
    assert(p->frame==2);
    assert(resource_control(b,19,1));
    resources_tick(now=1300);
    assert(p->frame!=2);
    uint32_t frame=p->frame;
    lv_obj_set_size(b,120,80);
    lv_obj_update_layout(root);
    wait_assets(sa,sb);
    assert(p->movie->aw==80&&p->movie->ah==80&&p->frame==frame&&p->playing);
    lv_obj_set_size(b,40,40);
    lv_obj_update_layout(root);
    wait_assets(sa,sb);
    assert(p->movie->aw==40&&p->frame==frame);
    assert(resource_set(a,"bg_resource","spin",0));
    lv_obj_update_layout(root);
    wait_assets(sa,sb);
    assert(sa->player.movie==p->movie&&sa->player.frame==0&&lv_image_get_src(a)==NULL);
    assert(lv_obj_get_width(a)==40&&lv_obj_get_height(a)==40);
    assert(resource_set(a,"bg_resource","still",0));
    lv_obj_update_layout(root);
    wait_assets(sa,sb);
    assert(!sa->player.movie&&lv_image_get_src(a)==&sa->shown->img);
    assert(resource_set(b,"bg_resource","fade",0));
    lv_obj_update_layout(root);
    wait_assets(sa,sb);
    assert(p->movie&&p->movie->alpha&&p->movie->frames==120&&p->movie->layers==1);
    assert(p->movie->alpha[0]==0&&p->movie->alpha[15]==132&&p->movie->alpha[60]==255);
    assert(p->movie->images[0].data[3]==255);
    assert(resource_control(b,16,1000)&&resource_control(b,9,0));
    static uint32_t canvas[1280*800];
    lv_display_set_color_format(display,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(display,canvas,NULL,sizeof canvas,LV_DISPLAY_RENDER_MODE_FULL);
    lv_display_set_flush_cb(display,flush);
    lv_obj_set_style_bg_color(root,lv_color_black(),0);
    lv_obj_set_style_bg_opa(root,LV_OPA_COVER,0);
    lv_obj_set_pos(b,200,200);
    lv_obj_update_layout(root);
    lv_area_t box;
    lv_obj_get_coords(b,&box);
    unsigned index=(box.y1+20)*1280+box.x1+20;
    const int times[]={0,250,1000,1817,2000};
    const int expected[]={0,132,255,128,0};
    for(unsigned i=0;i<5;i++){
        assert(resource_control(b,13,times[i]));
        resources_tick(now);
        lv_refr_now(display);
        int red=(canvas[index]>>16)&255;
        assert(abs(red-expected[i])<=2);
    }
    puts("image native OK");
}
