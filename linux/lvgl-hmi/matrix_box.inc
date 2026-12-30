#include "src/misc/lv_area_private.h"
// Inner parts are virtual: the outer rectangle participates in layout, the
// content rectangle is used for painting. No extra objects or event targets.
static void apply_box_rect(lv_draw_rect_dsc_t *d,unsigned mask,const int32_t *value){
    #define SET(key,field) if(mask&(1u<<key))d->field=value[key]
    #define COLOR(key,field) if(mask&(1u<<key))d->field=lv_color_hex(value[key])
    COLOR(B_BG,bg_color);
    SET(B_ALPHA,bg_opa);
    if(mask&(1u<<B_LOOP))d->bg_opa=(d->bg_opa*value[B_LOOP]+127)/255;
    if(mask&(1u<<B_DIR)){
        d->bg_grad.dir=value[B_DIR];
        if(value[B_DIR]){
            d->bg_grad.stops_count=2;
            d->bg_grad.stops[0].color=d->bg_color;
            d->bg_grad.stops[1].color=lv_color_hex(value[B_END]);
            d->bg_grad.stops[0].opa=value[B_MAIN_A];
            d->bg_grad.stops[1].opa=value[B_END_A];
            d->bg_grad.stops[0].frac=value[B_START];
            d->bg_grad.stops[1].frac=value[B_STOP];
            d->base.id1=0x534d4752u;
            d->base.id2=(unsigned)value[B_ANGLE];
        }
    }
    COLOR(B_BORDER,border_color);
    SET(B_BORDER_A,border_opa);
    SET(B_WIDTH,border_width);
    SET(B_RADIUS,radius);
    COLOR(B_SHADOW,shadow_color);
    SET(B_SHADOW_A,shadow_opa);
    SET(B_BLUR,shadow_width);
    SET(B_X,shadow_offset_x);
    SET(B_Y,shadow_offset_y);
    SET(B_SPREAD,shadow_spread);
    #undef SET
    #undef COLOR
}

static int part_extra(const part_box_t *b,int axis){
    return b?2*b->value[B_WIDTH]+b->value[P_LEFT-axis]+b->value[P_RIGHT-axis]:0;
}
static int part_extent(const part_box_t *b,int axis,int natural){
    if(!b)return natural;
    int inset=part_extra(b,axis);
    int size=(b->mask&(1u<<(B_W+axis)))?b->value[B_W+axis]:natural+inset;
    if(b->mask&(1u<<(B_MAX_W+axis)))size=LV_MIN(size,b->value[B_MAX_W+axis]);
    return LV_MAX(inset,LV_MAX(size,b->value[B_MIN_W+axis]));
}

// Draw the decoration within the key's existing clip. Only constrain content
// when the requested size is smaller than its natural extent.
static bool part_begin(lv_layer_t *layer,const part_box_t *b,int x,int y,const int size[2],
                       int width,int height,unsigned opacity,lv_area_t *content){
    lv_area_t outer={x,y,x+size[0]-1,y+size[1]-1};
    const int32_t *v=b->value;
    if(size[0]<1 || size[1]<1)return false;
    if(opacity && (v[B_ALPHA] || v[B_WIDTH] || v[B_BLUR])){
        lv_draw_rect_dsc_t d;
        lv_draw_rect_dsc_init(&d);
        d.base.layer=layer;
        d.bg_opa=0;
        apply_box_rect(&d,b->mask,v);
        unsigned alpha=(opacity*layer->opa+127)/255;
        d.bg_opa=(d.bg_opa*alpha+127)/255;
        d.border_opa=(d.border_opa*alpha+127)/255;
        d.shadow_opa=(d.shadow_opa*alpha+127)/255;
        lv_draw_rect(layer,&d,&outer);
    }
    int edge=v[B_WIDTH];
    *content=(lv_area_t){outer.x1+edge+v[P_LEFT],outer.y1+edge+v[P_TOP],
                         outer.x2-edge-v[P_RIGHT],outer.y2-edge-v[P_BOTTOM]};
    int w=lv_area_get_width(content),h=lv_area_get_height(content);
    if(w<1 || h<1)return false;
    if(w>=width && h>=height)return true;
    lv_area_t clip;
    if(!lv_area_intersect(&clip,content,&layer->_clip_area))return false;
    layer->_clip_area=clip;
    return true;
}
