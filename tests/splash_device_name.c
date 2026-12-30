// Offscreen regression, no DRM device or input required.
// cc tests/splash_device_name.c $(pkg-config --cflags --libs libdrm freetype2) -lm -o /tmp/splash-name
// /tmp/splash-name backend/testdata/private/font/HarmonyOS_Sans_SC_Regular.ttf
#define main splash_main
#include "../linux/lvgl-hmi/splash.c"
#undef main
#include <assert.h>

static uint64_t rendered_subtitle(void){
    layout();
    unsigned bg=color(0xffffff,0x141d26);
    int left=W,right=0;
    uint64_t hash=0;
    for(int x=361;x<919;x++)for(int y=493;y<532;y++){
        unsigned pixel=pixels[x][H-1-y];
        if(pixel==bg)continue;
        if(x<left)left=x;
        if(x>right)right=x;
        hash=hash*31+pixel;
    }
    assert(left<right && left>=382 && right<=898 && abs(left+right-1280)<=5);
    return hash;
}

int main(int argc,char **argv){
    FT_Library ft;
    assert(argc==2);
    assert(!FT_Init_FreeType(&ft) && !FT_New_Face(ft,argv[1],0,&face));
    unsetenv("HMI_DEVICE_NAME");
    load_device_name();
    uint64_t original=rendered_subtitle();
    setenv("HMI_DEVICE_NAME","",1);
    load_device_name();
    assert(rendered_subtitle()==original);
    setenv("HMI_DEVICE_NAME","2F主卧控制面板",1);
    load_device_name();
    assert(wcscmp(device_name,L"2F主卧控制面板")==0);
    assert(rendered_subtitle()!=original);
    // U+2167 has the largest advance in the packaged font.
    setenv("HMI_DEVICE_NAME","ⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧⅧ",1);
    load_device_name();
    assert(wcslen(device_name)==30);
    assert(rendered_subtitle()!=original);
    const char *full="主卧面板一主卧面板二主卧面板三主卧面板四主卧面板五主卧面板六";
    setenv("HMI_DEVICE_NAME",full,1);
    load_device_name();
    assert(wcslen(device_name)==30);
    for(int theme=0;theme<2;theme++){
        dark=theme;
        saving=failed=complete=false;
        uint64_t startup=rendered_subtitle();
        saving=true;
        assert(rendered_subtitle()==startup);
        failed=true;
        assert(rendered_subtitle()==startup);
        failed=false;
        complete=true;
        assert(rendered_subtitle()==startup);
    }
    setenv("HMI_DEVICE_NAME","1234567890123456789012345678901",1);
    load_device_name();
    assert(!device_name[0]);
    setenv("HMI_DEVICE_NAME","\xff",1);
    load_device_name();
    assert(!device_name[0]);
    FT_Done_Face(face);
    FT_Done_FreeType(ft);
    puts("splash device name: OK");
    return 0;
}
