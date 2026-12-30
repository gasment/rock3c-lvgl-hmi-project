// Single-contact recognizer, after wake filtering and logical rotation.
// Read-only hit testing also finds non-clickable text, images and boxes.
// No overlay, timer, JS or IPC on moves.
typedef struct {
    uint32_t dir, edge, min, max, width, ratio, dead;
    uint32_t page, popup, target, within, count, exclude[16];
} swipe_rule_t;
_Static_assert(sizeof(swipe_rule_t)==28*4,"gesture wire size");
static struct {
    uint32_t epoch, count;
    uint64_t require_end_inside;
    swipe_rule_t rules[64];
} gestures;
static struct {
    uint64_t candidates;
    unsigned hit, id, item, revision;
    int x,y;
    uint32_t start;
    lv_dir_t scroll;
} swipe;

void scene_swipe_cancel(void){swipe.candidates=0;}

static void swipe_config(const uint32_t *msg,const char *body,size_t size){
    if(msg[2]>64 || size!=msg[2]*sizeof(swipe_rule_t))return;
    scene_swipe_cancel();
    gestures.count=msg[2];
    gestures.epoch=msg[1];
    memcpy(gestures.rules,body,size);
    gestures.require_end_inside=0;
    for(unsigned i=0;i<gestures.count;i++){
        if(gestures.rules[i].dir&(1u<<31)){
            gestures.require_end_inside|=UINT64_C(1)<<i;
            gestures.rules[i].dir&=~(1u<<31);
        }
    }
}
static bool swipe_inside(unsigned id){
    for(unsigned i=swipe.hit;i;i=tree[i].parent)if(i==id)return true;
    return false;
}
static void swipe_hidden(unsigned id){
    if(swipe.candidates && swipe_inside(id))scene_swipe_cancel();
}
static unsigned swipe_hit(lv_obj_t *obj,lv_point_t p){
    if(!obj || lv_obj_is_hidden(obj))return 0;
    lv_obj_transform_point(obj,&p,LV_OBJ_POINT_TRANSFORM_FLAG_INVERSE);
    lv_area_t area;
    lv_obj_get_coords(obj,&area);
    bool inside=lv_area_is_point_on(&area,&p,0);
    if(!inside && !lv_obj_is_overflow_visible(obj))return 0;
    uintptr_t id=(uintptr_t)lv_obj_get_user_data(obj);
    if(id>node_count || tree[id].obj!=obj)id=0;
    if(id && tree[id].slider && slider_circular(tree[id].slider) && !slider_arc_hit(tree[id].slider,p))return 0;
    if(!id || (!tree[id].matrix && !tree[id].input)){
        for(unsigned i=lv_obj_get_child_count(obj);i>0;i--){
            unsigned hit=swipe_hit(lv_obj_get_child(obj,i-1),p);
            if(hit)return hit;
        }
    }
    return inside?(unsigned)id:0;
}
static bool swipe_ready(bool begin){
    if(!visibility || (page_id && vis_phase(visibility,page_id)!=VIS_SHOWN) || input_blocks_swipe() || mask_fade.running ||
       (backdrop_owner && backdrop_owner!=popup_id))return false;
    if(popup_id && vis_phase(visibility,popup_id)!=VIS_SHOWN)return false;
    bool allow=false;
    // Keep the physical hit for exclusions and cancellation. A disabled
    // leaf cannot own a gesture, supply a button id or reserve a drag axis.
    unsigned owner=swipe.hit;
    for(unsigned i=swipe.hit;i;i=tree[i].parent){
        element_t *e=tree+i;
        if(!allow && (e->mask&32))return false;
        if(e->input || lv_obj_is_hidden(e->obj) ||
           vis_phase(visibility,i)!=VIS_SHOWN)return false;
        if(lv_obj_is_disabled(e->obj)){
            if(i!=owner || i==popup_id)return false;
            owner=e->parent;
            continue;
        }
        if(e->mask&64)allow=true;
        if(e->model3d || (e->slider && e->slider->writable))return false;
    }
    if(begin)swipe.id=owner;
    return swipe.id==owner;
}
static bool swipe_scope(const swipe_rule_t *r,int x,int y){
    if(r->page && r->page!=page_id)return false;
    if(r->popup!=popup_id && !(r->popup==UINT32_MAX-1 && popup_id))return false;
    if(r->target && r->target!=swipe.id)return false;
    if(r->within){
        unsigned i=swipe.id;
        while(i && i!=r->within)i=tree[i].parent;
        if(!i)return false;
    }
    for(unsigned i=0;i<r->count && i<16;i++)if(swipe_inside(r->exclude[i]))return false;
    int edge[]={0,x,1279-x,y,799-y};
    return r->edge<5 && edge[r->edge]<(int)r->width;
}
// Only test the requested ancestor's current border box, not the widget
// underneath the release. Descendants, overlaps and pointer capture do not
// redefine the scope. All candidates belong to the initial hit's layer.
static uint64_t swipe_end_inside(uint64_t bits,int x,int y){
    if(!bits || !swipe.id)return 0;
    lv_obj_update_layout(tree[swipe.id].obj);
    uint64_t inside=0;
    for(;bits;bits&=bits-1){
        unsigned i=__builtin_ctzll(bits),id=gestures.rules[i].within;
        if(!id || id>node_count)continue;
        lv_obj_t *obj=tree[id].obj;
        lv_point_t pt={x,y};
        lv_obj_transform_point(obj,&pt,LV_OBJ_POINT_TRANSFORM_FLAG_INVERSE_RECURSIVE);
        lv_area_t box;
        lv_obj_get_coords(obj,&box);
        if(lv_area_is_point_on(&box,&pt,0))inside|=UINT64_C(1)<<i;
    }
    return inside;
}
bool scene_swipe_sample(int x,int y,bool begin,bool up,bool multi){
    if(!gestures.count || action_fd<0 || !visibility)return false;
    if(dropdown_active){scene_swipe_cancel();return false;}
    if(begin)scene_swipe_cancel();
    if(multi || x<0 || y<0 || x>=1280 || y>=800){scene_swipe_cancel();return false;}
    if(begin){
        lv_point_t pt={x,y};
        lv_display_t *display=lv_obj_get_display(tree[0].obj);
        unsigned id=swipe_hit(lv_display_get_layer_top(display),pt);
        if(!popup_id){
            if(!id)id=swipe_hit(tree[0].obj,pt);
            if(!id)id=swipe_hit(lv_display_get_layer_bottom(display),pt);
        }
        swipe.hit=id;
        if(popup_id && !swipe_inside(popup_id))swipe.hit=0;
        if(!swipe_ready(true))return false;
        swipe.item=0;swipe.revision=list_revision;
        swipe.x=x;swipe.y=y;swipe.start=lv_tick_get();swipe.scroll=LV_DIR_NONE;
        for(unsigned i=swipe.id;i;i=tree[i].parent){
            lv_obj_t *o=tree[i].obj;
            if(tree[i].roller && !tree[i].roller->dd)swipe.scroll|=LV_DIR_VER;
            if((tree[i].matrix || !strcmp(tree[i].kind,"box")) && lv_obj_is_scrollable(o))
                swipe.scroll|=lv_obj_get_scroll_dir(o);
        }
        for(unsigned i=0;i<gestures.count;i++)
            if(swipe_scope(&gestures.rules[i],x,y))swipe.candidates|=UINT64_C(1)<<i;
        return false;
    }
    if(!swipe.candidates)return false;
    uint32_t dt=lv_tick_elaps(swipe.start);
    int dx=x-swipe.x,dy=y-swipe.y;
    unsigned ax=abs(dx),ay=abs(dy),dist=LV_MAX(ax,ay);
    unsigned dir=ax>ay?(dx<0?1:2):(dy<0?3:4);
    bool scroll=swipe.scroll&(ax>ay?LV_DIR_HOR:LV_DIR_VER);
    for(uint64_t bits=swipe.candidates;bits;bits&=bits-1){
        unsigned i=__builtin_ctzll(bits);
        const swipe_rule_t *r=gestures.rules+i;
        if(dt>r->max || (dist>r->dead && scroll) ||
           (up && (dir!=r->dir || dist<r->min || ax==ay || dist*1000<LV_MIN(ax,ay)*r->ratio)))
            swipe.candidates&=~(UINT64_C(1)<<i);
    }
    if(!up || !swipe.candidates)return false;
    uint64_t matched=swipe.candidates;
    scene_swipe_cancel();
    if(!swipe_ready(false) || (swipe.item && swipe.revision!=list_revision))return false;
    uint64_t inside=swipe_end_inside(matched&gestures.require_end_inside,x,y);
    // Even if no rule remains, consume the completed swipe instead of
    // turning it into a tap. A regular ancestor can still claim it.
    if(!inside && !(matched&~gestures.require_end_inside))return true;
    // The gateway re-ranks matching rules. Keep the compact legacy packet
    // unless it needs the two end-position mask words, keyed by rule index.
    uint32_t redirected=swipe.hit==swipe.id?0:swipe.hit;
    uint32_t msg[]={31,swipe.id,++event_sequence,gestures.epoch,swipe.x,swipe.y,x,y,dt,
                    page_id,popup_id,swipe.item,swipe.revision,redirected,
                    (uint32_t)inside,(uint32_t)(inside>>32)};
    size_t len=gestures.require_end_inside?sizeof(msg):(redirected?14:13)*sizeof(uint32_t);
    if(send(action_fd,msg,len,MSG_DONTWAIT|MSG_NOSIGNAL)==(ssize_t)len){
        awaiting_ui=true;sent_at=lv_tick_get();
    }
    return true;
}
