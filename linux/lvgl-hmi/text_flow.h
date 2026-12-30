#pragma once
#include "lvgl.h"
#include "src/misc/lv_text_private.h"
#include <string.h>

// CSS wire values start at 1. Zero means that the author supplied no CSS.
enum { FLOW_WRAP, FLOW_DOTS, FLOW_SCROLL, FLOW_LOOP, FLOW_CLIP };
static inline int text_mode(int space, int overflow, int wrap, int legacy) {
    if(overflow>=2)return overflow-1;
    if(space==2)return FLOW_CLIP;
    if(space==1 || wrap)return FLOW_WRAP;
    return overflow==1 ? FLOW_CLIP : legacy;
}

// Retain UTF-8 boundaries and measure the actual face, kerning and spacing.
static inline bool text_ellipsis(char *out,const char *text,int width,const lv_font_t *font,
                                 lv_text_attributes_t attr) {
    size_t bytes=strlen(text);
    attr.text_flags|=LV_TEXT_FLAG_EXPAND;
    if(lv_text_get_width(text,bytes,font,&attr)<=width)return false;
    int room=width-lv_text_get_width("...",3,font,&attr)-attr.letter_space;
    unsigned i=0;
    while(i<bytes && room>0) {
        unsigned next=i;
        uint32_t ch=lv_text_encoded_next(text,&next);
        if(next<=i || ch=='\n' || ch=='\r')break;
        unsigned after=next;
        int advance=lv_font_get_glyph_width(font,ch,lv_text_encoded_next(text,&after));
        if(advance)advance+=attr.letter_space;
        if(advance>room)break;
        room-=advance;
        i=next;
    }
    memcpy(out,text,i);
    memcpy(out+i,"...",4);
    return true;
}
