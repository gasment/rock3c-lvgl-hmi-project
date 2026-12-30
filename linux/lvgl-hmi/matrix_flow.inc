#include "src/misc/lv_area_private.h"
// Run widths are resolved before the normal content placement pass. A short
// sibling keeps its intrinsic width, while constrained runs share space.
typedef struct {
    text_cache_t *cache;
    const char *text;
    lv_point_t *size;
    const lv_font_t *font;
    lv_text_attributes_t attr;
    int mode, natural, step_x2;
} run_box_t;

unsigned bm_scrolling(void) { return scrolling_count; }

void bm_scroll_tick(uint32_t now) {
    for(run_motion_t *r=scrolling,*next;r;r=next) {
        next=r->next;
        lv_area_t clip=r->area,outer;
        lv_obj_get_coords(r->owner,&outer);
        lv_area_move(&clip,outer.x1,outer.y1);
        if(!lv_obj_area_is_visible(r->owner,&clip) || now-r->last>250) {
            run_stop(r);
            continue;
        }
        lv_obj_invalidate_area(r->owner,&clip);
    }
}

static void run_init(run_box_t *b,text_cache_t *c,lv_draw_label_dsc_t *d,const char *text,lv_point_t *size) {
    if(!c)return;
    int *v=c->result.value;
    int mode=text_mode(v[T_SPACE],v[T_OVERFLOW],v[T_WRAP],-1);
    if(mode<0){run_stop(&c->motion);return;}
    *b=(run_box_t){.cache=c,.text=text,.size=size,.font=d->font,.mode=mode,.natural=size->x,
        .attr={.letter_space=d->letter_space,.line_space=d->line_space,.text_flags=d->flag}};
    if(v[T_WRAP]==2 && mode==FLOW_WRAP)d->flag|=LV_TEXT_FLAG_BREAK_ALL;
    b->attr.text_flags=d->flag;
}

static void run_layout(const content_layout_t *l,const content_position_t *p,const icon_t *icon,
                       int w,int h,int sizes[CONTENT_SLOTS][2],run_box_t *runs,const part_box_t **boxes) {
    int room[CONTENT_SLOTS]={0}, count=0;
    for(int j=0;j<CONTENT_SLOTS;j++)room[j]=w;
    int box[CONTENT_SLOTS][2]={{0}}, pos[CONTENT_SLOTS][2]={{0}};
    int margin[CONTENT_SLOTS]={0};
    for(int j=0;j<CONTENT_SLOTS;j++)if(sizes[j][0]) {
        margin[j]=p->margin[j][1]+p->margin[j][3];
        box[j][0]=sizes[j][0]+margin[j];
        count++;
    }
    if(l && l->direction==4) {
        content_grid_rooms(l,p,0,w,box,pos,room);
    } else if(l ? !(l->direction&9) : (icon->layout==2 || icon->layout==3)) {
        int available=w-box[0][0]-box[CONTENT_LINE][0]-LV_MAX(0,count-1)*(int)(l?l->gap[0]:icon->gap);
        int flexible=0;
        for(int j=1;j<=CONTENT_TEXTS;j++){
            if(runs[j-1].cache && !(boxes[j] && (boxes[j]->mask&(1u<<B_W))))flexible++;
            else available-=box[j][0];
        }
        // Reserve short runs first, share the rest among overflowing runs.
        bool fixed[CONTENT_SLOTS]={0};
        while(flexible){
            int share=LV_MAX(0,available/flexible);
            bool changed=false;
            for(int j=1;j<=CONTENT_TEXTS;j++){
                if(!runs[j-1].cache || fixed[j] || (boxes[j] && (boxes[j]->mask&(1u<<B_W))))continue;
                room[j]=share;
                if(box[j][0]<=share){
                    fixed[j]=changed=true;
                    available-=box[j][0];
                    flexible--;
                }
            }
            if(!changed)break;
        }
    }
    for(int i=0;i<CONTENT_TEXTS;i++){
        run_box_t *b=runs+i;
        if(!b->cache)continue;
        int width=LV_CLAMP(0,room[i+1]-margin[i+1],w);
        const part_box_t *decor=boxes[i+1];
        if(decor){
            int extra=part_extra(decor,0);
            width=LV_MAX(0,part_extent(decor,0,LV_MIN(b->natural,width-extra))-extra);
        }
        if(b->mode==FLOW_WRAP && width>0 && b->natural>width) {
            b->attr.max_width=width;
            lv_text_get_size_attributes(b->size,b->text,b->font,&b->attr);
            b->size->x=width;
        }else b->size->x=LV_MIN(b->natural,width);
        if(decor)b->size->x=width;
        b->size->y=LV_MIN(b->size->y,LV_MAX(0,h-part_extra(decor,1)));
        box[i+1][1]=part_extent(decor,1,b->size->y)+p->margin[i+1][0]+p->margin[i+1][2];
    }
    if(l && l->direction==4 && h!=LV_COORD_MAX) {
        if(sizes[CONTENT_LINE][1])box[CONTENT_LINE][1]=sizes[CONTENT_LINE][1]+p->margin[CONTENT_LINE][0]+p->margin[CONTENT_LINE][2];
        box[0][1]=sizes[0][1]+p->margin[0][0]+p->margin[0][2];
        content_grid_rooms(l,p,1,h,box,pos,room);
        for(int j=1;j<=CONTENT_TEXTS;j++)if(runs[j-1].cache){
            int height=LV_MAX(0,room[j]-p->margin[j][0]-p->margin[j][2]);
            if(boxes[j] && (boxes[j]->mask&(1u<<B_H)))continue;
            height=LV_MAX(0,height-part_extra(boxes[j],1));
            runs[j-1].size->y=LV_MIN(runs[j-1].size->y,height);
        }
    }
}

static void run_draw(run_box_t *b,lv_obj_t *obj,lv_layer_t *layer,lv_draw_label_dsc_t *d,lv_area_t *area) {
    // A plain span with fractional line height has only explicit breaks.
    // Position each line from the block origin so rounding never accumulates.
    // LVGL copies text_length bytes for these text_local draw descriptors.
    if(b->step_x2){
        lv_draw_label_dsc_t line=*d;
        lv_area_t box=*area;
        for(int i=0;*line.text;i++){
            const char *end=strchr(line.text,'\n');
            line.text_length=end ? (uint32_t)(end-line.text) : LV_TEXT_LEN_MAX;
            box.y1=area->y1+(i*b->step_x2+1)/2;
            box.y2=box.y1+b->step_x2/2;
            if(box.y1>layer->_clip_area.y2)break;
            if(line.text_length && box.y2>=layer->_clip_area.y1)lv_draw_label(layer,&line,&box);
            if(!end)break;
            line.text=end+1;
        }
        return;
    }
    if(!b->cache){lv_draw_label(layer,d,area);return;}
    run_motion_t *r=&b->cache->motion;
    int width=b->size->x, excess=b->natural-width;
    bool moving=excess>0 && (b->mode==FLOW_SCROLL || b->mode==FLOW_LOOP);
    if(!moving || r->mode!=b->mode) {
        run_stop(r);
        r->elapsed=0;
        r->mode=b->mode;
    }
    lv_area_t saved=layer->_clip_area, clip;
    area->x2--;area->y2--;
    if(width<=0 || !lv_area_intersect(&clip,area,&saved))return;
    layer->_clip_area=clip;
    char dots[1028]; // Matrix input is bounded to 1024 UTF-8 bytes.
    if(b->mode!=FLOW_WRAP)d->flag|=LV_TEXT_FLAG_EXPAND;
    if(b->mode==FLOW_DOTS && excess>0 && text_ellipsis(dots,d->text,width,d->font,b->attr))d->text=dots;
    if(moving) {
        uint32_t now=lv_tick_get();
        if(!r->owner) {
            r->owner=obj;
            r->next=scrolling;
            scrolling=r;
            scrolling_count++;
        }else r->elapsed+=now-r->last;
        r->last=now;
        lv_area_t outer;
        lv_obj_get_coords(obj,&outer);
        r->area=*area;
        lv_area_move(&r->area,-outer.x1,-outer.y1);
        int advance=b->natural+24;
        int shift=(r->elapsed/25)%(b->mode==FLOW_LOOP?advance:2*excess);
        if(b->mode==FLOW_SCROLL && shift>excess)shift=2*excess-shift;
        area->x1-=shift;
        area->x2=area->x1+b->natural-1;
        d->align=LV_TEXT_ALIGN_LEFT;
        if(b->mode==FLOW_LOOP && shift+width>advance) {
            lv_area_t copy=*area;
            lv_area_move(&copy,advance,0);
            lv_draw_label(layer,d,&copy);
        }
    }
    lv_draw_label(layer,d,area);
    layer->_clip_area=saved;
}
