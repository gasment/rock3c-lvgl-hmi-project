// Independent KMS scanout. Keep this framebuffer alive during LVGL/GBM startup.
#define _GNU_SOURCE
#include <xf86drm.h>
#include <xf86drmMode.h>
#include <ft2build.h>
#include FT_FREETYPE_H
#include <linux/input.h>
#include "touch_source.h"
#include <sys/mman.h>
#include <sys/poll.h>
#include <fcntl.h>
#include <locale.h>
#include <wchar.h>
#include <math.h>
#include <time.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <stdbool.h>

#define W 1280
#define H 800
static uint32_t pixels[W][H], *scan;
static int stride;
static FT_Face face;
static bool dark, saving, failed, complete;
static wchar_t device_name[31];
static unsigned long long ms(void){
    struct timespec t; clock_gettime(CLOCK_MONOTONIC,&t);
    return (unsigned long long)t.tv_sec*1000+t.tv_nsec/1000000;
}
static unsigned color(unsigned day,unsigned night){return dark?night:day;}
static unsigned blend(unsigned bg,unsigned fg,int a){
    unsigned rb=(((bg&0xff00ff)*(256-a)+(fg&0xff00ff)*a)>>8)&0xff00ff;
    return rb|((((bg&0xff00)*(256-a)+(fg&0xff00)*a)>>8)&0xff00);
}
static void put(int x,int y,unsigned c,float a){
    if((unsigned)x>=W || (unsigned)y>=H || a<=0) return;
    unsigned *p=&pixels[x][H-1-y];
    *p=a>=1?c:blend(*p,c,(int)(a*256));
}
static void box(int x,int y,int w,int h,int r,unsigned fill,unsigned border){
    for(int i=0;i<w;i++) for(int j=0;j<h;j++){
        int dx=r-(i<w-i-1?i:w-i-1),dy=r-(j<h-j-1?j:h-j-1);
        float z=r-hypotf(dx>0?dx-.5f:0,dy>0?dy-.5f:0);
        put(x+i,y+j,border,z+.5f);put(x+i,y+j,fill,z-.5f);
    }
}
static int text_width(const wchar_t *s,int size){
    FT_Set_Pixel_Sizes(face,0,size);
    int width=0;
    for(const wchar_t *p=s;*p;p++) if(!FT_Load_Char(face,*p,FT_LOAD_DEFAULT))width+=face->glyph->advance.x>>6;
    return width;
}
static void text(const wchar_t *s,int cx,int cy,int size,unsigned c){
    int x=cx-text_width(s,size)/2;
    for(;*s;s++){
        if(FT_Load_Char(face,*s,FT_LOAD_RENDER))continue;
        FT_GlyphSlot g=face->glyph;
        for(unsigned y=0;y<g->bitmap.rows;y++) for(unsigned i=0;i<g->bitmap.width;i++)
            put(x+g->bitmap_left+i,cy+size*3/8-g->bitmap_top+y,c,g->bitmap.buffer[y*g->bitmap.pitch+i]/255.f);
        x+=g->advance.x>>6;
    }
}
static void load_device_name(void){
    const char *name=getenv("HMI_DEVICE_NAME");
    // The systemd service can start in the ASCII C locale.
    size_t cap=sizeof device_name/sizeof *device_name;
    if(!name || !setlocale(LC_CTYPE,"C.UTF-8") || mbstowcs(device_name,name,cap)>=cap)
        device_name[0]=0;
}
static void subtitle(void){
    const wchar_t *name=device_name[0]?device_name:L"ROCK 3C · 控制面板";
    int size=19;
    // 30 CJK characters fit at 17 px; a few glyphs are wider than one em.
    while(size>11 && text_width(name,size)>512)size--;
    text(name,640,512,size,color(0x71849a,0x91a8bd));
}
static void layout(void){
    for(int y=0;y<H;y++){
        unsigned c=blend(color(0xf5f7fb,0x0d131a),color(0xe7edf6,0x18232e),y*256/H);
        for(int x=0;x<W;x++) pixels[x][H-1-y]=c;
    }
    box(360,190,560,420,34,color(0xffffff,0x141d26),color(0xd9e2ef,0x2a3a49));
    box(588,231,104,104,30,color(0xeef4ff,0x1b2a38),color(0xc9daf2,0x35516a));
    text(L"HMI",640,283,34,color(0x1d4f91,0xdcecff));
    text(failed?L"UI加载失败，请检查后台服务":complete?L"加载完成":saving?L"正在应用新布局":L"正在加载界面",640,464,30,color(0x1a2734,0xeef6ff));
    subtitle();
    text(failed?L"加载超时，请检查网关或场景日志":L"启动可能需要1~2分钟，请稍候",640,552,16,
         failed?color(0xb3261e,0xffb4a8):color(0x93a2b3,0x6f8498));
    if(failed){
        box(1048,22,210,58,16,color(0xffffff,0x183044),color(0xb8cde8,0x3d6688));
        text(L"进入临时控制台",1153,51,19,color(0x174a78,0xdceeff));
    }
}
static void draw(bool full,unsigned long long now){
    float a=(now%1320)*2*M_PI/1320-M_PI/2,b=a+M_PI*.72;
    float x1=29*cosf(a),y1=29*sinf(a),x2=29*cosf(b),y2=29*sinf(b);
    for(int x=-34;x<=34;x++) for(int y=-34;y<=34;y++){
        float d=fabsf(hypotf(x,y)-29);
        if(d>4)continue;
        put(640+x,390+y,color(0xffffff,0x141d26),1);
        put(640+x,390+y,color(0xd7e2f1,0x2e465b),4-d);
        if(x1*y-y1*x<0 || x*y2-y*x2<0)d=fminf(hypotf(x-x1,y-y1),hypotf(x-x2,y-y2));
        put(640+x,390+y,color(0x2b78d0,0x69b6ff),4-d);
    }
    for(int i=full?0:605;i<(full?W:676);i++){
        int off=full?0:H-426;
        memcpy(scan+i*stride+off,pixels[i]+off,(full?H:72)*4);
    }
}
static int card,crtc,connector;
static uint32_t fb;
static drmModeModeInfo mode;
static int display(const char *path){
    card=open(path,O_RDWR|O_CLOEXEC);
    if(card<0 || drmSetMaster(card))return -1;
    drmModeRes *res=drmModeGetResources(card);
    if(!res)return -1;
    for(int i=0;i<res->count_connectors;i++){
        drmModeConnector *c=drmModeGetConnector(card,res->connectors[i]);
        if(!c)continue;
        if(c->connector_type==DRM_MODE_CONNECTOR_DSI && c->connection==DRM_MODE_CONNECTED && c->count_modes){
            connector=c->connector_id;mode=c->modes[0];
            drmModeEncoder *enc=drmModeGetEncoder(card,c->encoder_id);
            if(enc){crtc=enc->crtc_id;drmModeFreeEncoder(enc);}
            if(!crtc && c->count_encoders){
                enc=drmModeGetEncoder(card,c->encoders[0]);
                if(enc){for(int j=0;j<res->count_crtcs;j++)if(enc->possible_crtcs&(1u<<j)){crtc=res->crtcs[j];break;}drmModeFreeEncoder(enc);}
            }
        }
        drmModeFreeConnector(c);
    }
    drmModeFreeResources(res);
    if(!crtc || mode.hdisplay!=H || mode.vdisplay!=W)return -1;
    struct drm_mode_create_dumb bo={.width=H,.height=W,.bpp=32};
    if(drmIoctl(card,DRM_IOCTL_MODE_CREATE_DUMB,&bo) ||
        drmModeAddFB(card,H,W,24,32,bo.pitch,bo.handle,&fb))return -1;
    struct drm_mode_map_dumb map={.handle=bo.handle};
    if(drmIoctl(card,DRM_IOCTL_MODE_MAP_DUMB,&map))return -1;
    scan=mmap(NULL,bo.size,PROT_WRITE|PROT_READ,MAP_SHARED,card,map.offset);
    if(scan==MAP_FAILED)return -1;
    stride=bo.pitch/4;
    draw(true,ms());
    uint32_t conn=connector;
    if(drmModeSetCrtc(card,crtc,fb,0,0,&conn,1,&mode))return -1;
    return drmDropMaster(card);
}
static void capture(const char *name){
    // The LVGL child may begin reading the last frame during a theme change.
    const char *tmp="splash-frame.tmp";
    FILE *f=fopen(tmp,"wb");
    if(!f)return;
    size_t n=fwrite(pixels,1,sizeof pixels,f);
    if(!fclose(f) && n==sizeof pixels)rename(tmp,name);
    else unlink(tmp);
}
static touch_source_t touch_source;
static void input(int fd){
    static bool armed;
    struct input_event e;
    while(read(fd,&e,sizeof e)==sizeof e){
        touch_frame_t frame=touch_feed(&touch_source,&e);
        if(frame==TS_WAIT)continue;
        if(frame==TS_CANCEL){armed=false;continue;}
        int x=touch_source.y,y=799-touch_source.x;
        bool inside=failed && x>=1048 && x<1258 && y>=22 && y<80;
        if(frame==TS_BEGIN)armed=inside;
        if(frame==TS_END && armed && inside)puts("CONSOLE");
    }
}
int main(int argc,char **argv){
    if(argc!=6)return 2;
    setvbuf(stdout,NULL,_IOLBF,0);
    FT_Library ft;
    if(FT_Init_FreeType(&ft)||FT_New_Face(ft,argv[3],0,&face))return 3;
    dark=!strcmp(argv[4],"dark");saving=!strcmp(argv[5],"save");
    load_device_name();
    layout();
    if(display(argv[1])){perror("splash KMS");return 4;}
    int touch=open(argv[2],O_RDONLY|O_NONBLOCK|O_CLOEXEC);
    if(touch>=0 && !hmi_input_open(&touch_source.gate,touch)){
        perror("splash input gate");
        close(touch);
        touch=-1;
    }
    printf("VISIBLE fb=%u crtc=%d touch=%d theme=%s\n",fb,crtc,touch,dark?"dark":"light");
    if(getenv("HMI_CAPTURE"))capture("loading.rgb");
    struct pollfd fds[]={{0,POLLIN,0},{touch,POLLIN,0}};
    unsigned long long next=ms()+33;
    unsigned frames=0;
    for(;;){
        unsigned long long now=ms();
        if(now>=next){draw(false,now);next=now+33;frames++;}
        if(poll(fds,2,(int)(next-now))<0)return 5;
        if(fds[0].revents){
            char op;
            if(read(0,&op,1)!=1 || op=='q')break;
            bool recolor=op=='d'||op=='l';
            if(recolor)dark=op=='d';
            else if(op=='f'||op=='c'){failed=op=='f';complete=op=='c';}
            else continue;
            layout();draw(true,ms());
            // A child can stall after its first modeset but before the fade
            // completes. The supervisor reaps it before asking for recovery.
            if(failed && !recolor){
                uint32_t conn=connector;
                if(drmSetMaster(card)||drmModeSetCrtc(card,crtc,fb,0,0,&conn,1,&mode)||drmDropMaster(card)){
                    perror("splash reclaim");return 6;
                }
            }
            if(complete)capture("handoff.rgb");
            if(failed && getenv("HMI_CAPTURE"))capture("failure.rgb");
            if(recolor)printf("THEME current=%s phase=%s frames=%u\n",dark?"dark":"light",
                              failed?"failed":complete?"complete":"loading",frames);
            else printf("%s frames=%u\n",failed?"FAILED":"COMPLETE",frames);
        }
        if(fds[1].revents&POLLIN)input(touch);
    }
    return 0;
}
