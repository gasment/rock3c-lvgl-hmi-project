/* State rules are indexed by key and part. Resolve once per state/revision. */
#include "src/widgets/buttonmatrix/lv_buttonmatrix_private.h"
enum { T_FACE, T_SIZE, T_WEIGHT, T_COLOR, T_ALPHA, T_OPACITY, T_SPACING, T_ALIGN, T_DECOR,
       M_TOP,M_RIGHT,M_BOTTOM,M_LEFT,SELF_X,SELF_Y,OFF_X,OFF_Y,OFF_RIGHT,OFF_BOTTOM,T_SPACE,T_OVERFLOW,T_WRAP,L_WIDTH,L_ROUNDED,T_IMAGE_LOOP,T_FIELDS };
enum { B_BG,B_ALPHA,B_BORDER,B_BORDER_A,B_WIDTH,B_RADIUS,B_SHADOW,B_SHADOW_A,B_BLUR,B_X,B_Y,B_SPREAD,
       P_TOP,P_RIGHT,P_BOTTOM,P_LEFT,B_W,B_H,B_MIN_W,B_MIN_H,B_MAX_W,B_MAX_H,
       B_DIR,B_END,B_MAIN_A,B_END_A,B_START,B_STOP,B_ANGLE,B_LOOP,B_COUNT };
enum { B_OPACITY=B_COUNT,T_COUNT=B_COUNT+1 };
_Static_assert(T_COUNT<=32 && (int)T_FIELDS<=(int)T_COUNT,"part mask exceeds 32 bits");
enum { ICON=CONTENT_TEXTS,BOX,STROKE,PARTS };
static const char *const text_parts[CONTENT_TEXTS]={"text","text2","text3","text4"};
static const lv_state_t text_states[] = {
    0, LV_STATE_CHECKED, LV_STATE_FOCUSED, LV_STATE_FOCUS_KEY, LV_STATE_EDITED,
    LV_STATE_PRESSED, LV_STATE_DISABLED, LV_STATE_CHECKED|LV_STATE_PRESSED,
    LV_STATE_CHECKED|LV_STATE_DISABLED
};
#define TEXT_STATES (sizeof(text_states)/sizeof(text_states[0]))
typedef struct {
    unsigned mask;
    int32_t value[B_COUNT];
} part_box_t;
typedef struct {
    part_box_t *box;
    unsigned mask;
    int32_t value[T_COUNT];
    char *face;
} text_rule_t;
typedef struct {
    text_rule_t *rules[TEXT_STATES];
    unsigned timings[SM_STROKE+1],specified;
    unsigned revision;
    bool has_box;
} text_group_t;
typedef struct run_motion {
    struct run_motion *next;
    lv_obj_t *owner;
    lv_area_t area;
    uint32_t elapsed,last;
    int mode;
} run_motion_t;
static run_motion_t *scrolling;
static unsigned scrolling_count;
static void run_stop(run_motion_t *run) {
    if(!run->owner)return;
    run_motion_t **link=&scrolling;
    while(*link!=run)link=&(*link)->next;
    *link=run->next;
    run->owner=NULL;
    scrolling_count--;
}
typedef struct {
    run_motion_t motion;
    struct key_motion *transitions;
    unsigned strength;
    unsigned local, shared;
    lv_state_t state;
    const lv_font_t *base, *font;
    text_rule_t result;
} text_cache_t;
struct text_rules {
    text_group_t *group[PARTS];
    text_cache_t *cache[PARTS];
};
// Virtual matrix parts share the scene clock without creating child widgets.
typedef struct key_motion {
    sm_job_t job;
    struct key_motion *next;
    text_cache_t *cache;
    unsigned group,part,timing,start,source_strength;
    unsigned index;
    struct key_fill {int from[9],target[9],current[9];} *fill;
    bool ready;
    int a,b,from,alpha,target,opacity,current,current_alpha;
} key_motion_t;
static const unsigned fill_props[]={B_BG,B_ALPHA,B_DIR,B_END,B_MAIN_A,B_END_A,B_START,B_STOP,B_ANGLE};
static void reset_part_motion(text_cache_t *c){
    if(!c || !c->transitions)return;
    c->state=LV_STATE_ANY;
    for(key_motion_t *k=c->transitions;k;k=k->next){
        sm_stop(&k->job);
        k->ready=false;
    }
}
static void key_paint(key_motion_t *k,int *v,unsigned *mask){
    for(int i=0;i<9;i++){
        v[fill_props[i]]=k->fill->current[i];
        *mask|=1u<<fill_props[i];
    }
}
// Store only the envelope in the resolved rule. A simultaneous transition
// continues writing its unmodulated color and opacity independently.
static bool key_loop_step(sm_job_t *job,uint32_t now){
    key_motion_t *k=(key_motion_t *)job;
    lv_buttonmatrix_t *bm=(lv_buttonmatrix_t *)job->obj;
    unsigned i=k->index;
    lv_area_t area;
    if(i>=bm->btn_cnt || !bm->button_areas ||
       (bm->ctrl_bits[i]&CTRL(HIDDEN)) || !sm_visible(job->obj))goto stop;
    area=bm->button_areas[i];
    lv_area_move(&area,job->obj->coords.x1,job->obj->coords.y1);
    lv_area_t visible=area;
    if(!lv_obj_area_is_visible(job->obj,&visible))goto stop;
    text_rule_t *r=&k->cache->result;
    int *v=k->group==SM_IMAGE_LOOP ? &r->value[T_IMAGE_LOOP] :
           k->part==BOX ? &r->value[B_LOOP] : &r->box->value[B_LOOP];
    int alpha=sm_loop_alpha(k->timing,&k->start,now);
    if(*v!=alpha){
        *v=alpha;
        lv_obj_invalidate_area(job->obj,&area);
    }
    return true;
stop:
    k->cache->state=LV_STATE_ANY;
    return false;
}
static bool key_step(sm_job_t *job,uint32_t now){
    key_motion_t *k=(key_motion_t *)job;
    unsigned t=sm_progress(k->timing,now-k->start);
    if(!sm_visible(job->obj)){t=256;k->ready=false;}
    unsigned g=k->group;
    unsigned mask=(1u<<k->a)|(1u<<k->b);
    text_rule_t *r=&k->cache->result;
    int *vals=r->value;
    if(k->part!=BOX&&(g==SM_BG||g==SM_BORDER)){
        vals=r->box->value;r->box->mask|=mask;
    }else r->mask|=mask;
    if(g==SM_BG){
        sm_blend_gradient(job->obj,k->fill->from,k->fill->target,k->fill->current,t);
        key_paint(k,vals,k->part==BOX?&r->mask:&r->box->mask);
    }else if(g==SM_TINT){
        vals[k->a]=sm_tint(k->from,k->target,t);
        k->cache->strength=sm_lerp(k->from?k->source_strength:0,k->target?255:0,t);
    }else{
        if(k->a!=k->b)vals[k->a]=sm_mix_color(k->from,k->alpha,k->target,k->opacity,t);
        vals[k->b]=sm_lerp(k->alpha,k->opacity,t);
    }
    k->current=vals[k->a];k->current_alpha=vals[k->b];
    if(now!=k->start||t==256)lv_obj_invalidate(job->obj);
    return t!=256;
}
static void key_resolve(text_cache_t *c,text_group_t **groups,bool skip,lv_state_t state){
    text_rule_t *r=&c->result;
    for(key_motion_t *k=c->transitions;k;k=k->next){
        unsigned g=k->group;
        if(g==SM_LOOP || g==SM_IMAGE_LOOP){
            bool inner=g==SM_LOOP && k->part!=BOX;
            if(inner && !r->box)continue;
            unsigned prop=g==SM_IMAGE_LOOP ? T_IMAGE_LOOP : B_LOOP;
            unsigned mask=inner?r->box->mask:r->mask;
            int *v=inner?r->box->value:r->value;
            unsigned code=(mask&(1u<<prop))?v[prop]:0;
            if(!code||skip){
                sm_stop(&k->job);
                v[prop]=255;
            }else{
                uint32_t now=lv_tick_get();
                if(!k->job.prev || k->timing!=code){
                    k->start=now;
                    k->timing=code;
                    sm_start(&k->job);
                }
                v[prop]=sm_loop_alpha(code,&k->start,now);
            }
            continue;
        }
        text_group_t *config=groups[1]&&(groups[1]->specified&(1u<<g))?groups[1]:groups[0];
        if(!config||!(k->timing=config->timings[g]))continue;
        bool inner=k->part!=BOX&&(g==SM_BG||g==SM_BORDER);
        if(inner&&!r->box)continue;
        unsigned mask=inner?r->box->mask:r->mask;
        int *vals=inner?r->box->value:r->value;
        if(g==SM_BG){
            struct key_fill *f=k->fill;
            int next[]={0,0,0,0,255,255,0,255,0};
            if(!inner && !(mask&(1u<<B_BG))){
                lv_obj_t *o=k->job.obj;
                lv_state_t old=o->state;
                o->state=state;
                next[0]=lv_color_to_u32(lv_obj_get_style_bg_color(o,LV_PART_ITEMS))&0xffffff;
                next[1]=lv_obj_get_style_bg_opa(o,LV_PART_ITEMS);
                o->state=old;
            }
            for(int i=0;i<9;i++)if(mask&(1u<<fill_props[i]))next[i]=vals[fill_props[i]];
            if(!k->ready||skip){
                sm_stop(&k->job);k->ready=!skip;
                memcpy(f->current,next,sizeof next);memcpy(f->target,next,sizeof next);
            }else if(memcmp(f->target,next,sizeof next)){
                memcpy(f->from,f->current,sizeof next);memcpy(f->target,next,sizeof next);
                k->start=lv_tick_get();sm_start(&k->job);
                key_step(&k->job,k->start);
            }else if(k->job.prev)key_paint(k,vals,inner?&r->box->mask:&r->mask);
            continue;
        }
        int color=mask&(1u<<k->a)?vals[k->a]:g==SM_STROKE?0xffffff:0;
        int opacity=mask&(1u<<k->b)?vals[k->b]:255;
        if(g==SM_TEXT && !(mask&(1u<<T_COLOR))){
            lv_obj_t *o=k->job.obj;
            lv_state_t old=o->state;
            o->state=state;
            color=lv_color_to_u32(lv_obj_get_style_text_color(o,LV_PART_ITEMS))&0xffffff;
            opacity=lv_obj_get_style_text_opa(o,LV_PART_ITEMS);
            o->state=old;
        }
        if(!k->ready||skip){
            sm_stop(&k->job);
            k->target=color;k->opacity=opacity;k->ready=!skip;
            if(g==SM_TINT)c->strength=255;
            continue;
        }
        if(color!=k->target||opacity!=k->opacity){
            if(!k->job.prev){
                k->from=k->target;k->alpha=k->opacity;k->source_strength=255;
            }else{k->from=k->current;k->alpha=k->current_alpha;k->source_strength=c->strength;}
            k->target=color;k->opacity=opacity;k->start=lv_tick_get();
            sm_start(&k->job);
            key_step(&k->job,k->start);
        }else if(k->job.prev){
            if(inner)r->box->mask|=(1u<<k->a)|(1u<<k->b);
            else r->mask|=(1u<<k->a)|(1u<<k->b);
            vals[k->a]=k->current;vals[k->b]=k->current_alpha;
        }
    }
}
static void free_text_rules(text_rules_t *rules) {
    if(!rules) return;
    for(unsigned p=0;p<PARTS;p++) {
        text_group_t *g=rules->group[p];
        if(g) for(unsigned s=0;s<TEXT_STATES;s++) if(g->rules[s]) {
            free(g->rules[s]->box);
            free(g->rules[s]->face);
            free(g->rules[s]);
        }
        free(g);
        if(rules->cache[p]){
            for(key_motion_t *k=rules->cache[p]->transitions,*next;k;k=next){
                next=k->next;sm_stop(&k->job);free(k->fill);free(k);
            }
            run_stop(&rules->cache[p]->motion);
            free(rules->cache[p]->result.box);
        }
        free(rules->cache[p]);
    }
    free(rules);
}
static void content_event(lv_event_t *ev);
static void enable_content(matrix_t *m) {
    if(m->layout || m->custom_labels) return;
    m->custom_labels=true;
    // Keep native input and backgrounds. Render glyphs in the content pass.
    if(!m->icons)lv_obj_add_event_cb(m->obj,content_event,LV_EVENT_ALL,m);
    for(unsigned i=0;i<m->count;i++){
        bm_key_t *b=m->keys+i;
        if(!b->icon){b->label=m->map[b->slot];m->map[b->slot]=" ";}
    }
}

static void indicator_event(lv_event_t *ev);
static void box_extent(lv_event_t *ev){
    matrix_t *m=lv_event_get_user_data(ev);
    lv_event_set_ext_draw_size(ev,m->extra);
}
bool bm_style_route(matrix_t *m,unsigned item,const char *part,const char *state,const char *key,bm_style_route_t *out) {
    static const char *states[]={"default","checked","focused","focus_key","edited","pressed","disabled","checked_pressed","checked_disabled"};
    static const char *keys[]={"font_resource","font_size","font_weight","text_color","text_opa","opa_layered","text_letter_space","text_align","text_decor",
        "margin_top","margin_right","margin_bottom","margin_left","grid_cell_x_align","grid_cell_y_align","x","y","offset_right","offset_bottom","white_space","text_overflow","overflow_wrap"};
    static const char *box[]={"bg_color","bg_opa","border_color","border_opa","border_width","radius","shadow_color","shadow_opa","shadow_width","shadow_offset_x","shadow_offset_y","shadow_spread","pad_top","pad_right","pad_bottom","pad_left","width","height","min_width","min_height","max_width","max_height","bg_grad_dir","bg_grad_color","bg_main_opa","bg_grad_opa","bg_main_stop","bg_grad_stop","bg_grad_angle","anim_bg"};
    unsigned p=0,s=0,k=0;
    if(!strcmp(part,"container"))p=BOX;
    else if(!strcmp(part,"image"))p=ICON;
    else if(!strcmp(part,"line"))p=STROKE;
    else {
        while(p<ICON && strcmp(part,text_parts[p]))p++;
        if(p==ICON)return false;
    }
    if(item>m->count || (item && p==ICON && !m->keys[item-1].icon) || (p>0 && p<ICON && !m->layout))return false;
    if(p==STROKE && (!m->layout || (item && !m->keys[item-1].line)))return false;
    unsigned count=p==BOX?B_W:L_WIDTH;
    while(s<TEXT_STATES && strcmp(state,states[s]))s++;
    if(s==TEXT_STATES)return false;
    unsigned b=0;
    while(b<B_COUNT && strcmp(key,box[b]))b++;
    bool inner=p!=BOX && b<B_COUNT;
    if(b==B_LOOP)k=p==BOX?B_LOOP:T_COUNT+B_LOOP;
    else if(!strcmp(key,"anim_image")){
        if(p!=ICON)return false;
        k=T_IMAGE_LOOP;
    }
    else if(sm_group(key))k=128+sm_group(key);
    else if(p==BOX&&!strcmp(key,"opa_layered"))k=B_OPACITY;
    else if(p==BOX&&b>=B_DIR&&b<B_COUNT)k=b;
    else if(inner)k=T_COUNT+b;
    else if(p==ICON && !strcmp(key,"image_tint"))k=T_COLOR;
    else if(p==STROKE && !strcmp(key,"line_color"))k=T_COLOR;
    else if(p==STROKE && !strcmp(key,"line_opa"))k=T_ALPHA;
    else if(p==STROKE && !strcmp(key,"line_width"))k=L_WIDTH;
    else if(p==STROKE && !strcmp(key,"line_rounded"))k=L_ROUNDED;
    else {
        while(k<count && strcmp(key,p==BOX?box[k]:keys[k]))k++;
        if(k==count || ((p==ICON || p==STROKE) && (k<M_TOP || k>=T_SPACE) && k!=T_OPACITY))return false;
    }
    if((p!=BOX && !m->boxes) || (p==BOX && k==B_OPACITY))enable_content(m);
    if(p==BOX && !m->boxes){
        if(!m->indicator)lv_obj_add_event_cb(m->obj,indicator_event,LV_EVENT_DRAW_MAIN | LV_EVENT_PREPROCESS,m);
        lv_obj_add_event_cb(m->obj,box_extent,LV_EVENT_REFR_EXT_DRAW_SIZE,m);
        m->boxes=true;
    }
    // Item zero owns one set of rules. Only the resolved result is per key.
    text_rules_t **slot=item?&m->keys[item-1].styles:&m->shared;
    if(!*slot && !(*slot=calloc(1,sizeof(text_rules_t))))return false;
    text_rules_t *rules=*slot;
    if(!rules->group[p] || (inner && !rules->group[p]->has_box)){
        for(unsigned i=item?item-1:0;i<(item?item:m->count);i++){
            bm_key_t *key_i=&m->keys[i];
            if((p==STROKE&&!key_i->line)||(p==ICON&&!key_i->icon)||(p>0&&p<ICON&&!key_i->extra[p-1]))continue;
            if(!key_i->styles && !(key_i->styles=calloc(1,sizeof(text_rules_t))))return false;
            text_cache_t **cache=&key_i->styles->cache[p];
            if(!*cache && !(*cache=calloc(1,sizeof(text_cache_t))))return false;
            (*cache)->strength=255;
            part_box_t **resolved=&(*cache)->result.box;
            if(inner && !*resolved && !(*resolved=calloc(1,sizeof(part_box_t))))return false;
        }
    }
    if(!rules->group[p] && !(rules->group[p]=calloc(1,sizeof(text_group_t))))return false;
    text_group_t *g=rules->group[p];
    if(!g->rules[s] && !(g->rules[s]=calloc(1,sizeof(text_rule_t))))return false;
    if(inner){
        part_box_t **decl=&g->rules[s]->box;
        if(!*decl && !(*decl=calloc(1,sizeof(part_box_t))))return false;
        g->has_box=true;
    }
    *out=(bm_style_route_t){p+1,s,k};
    return true;
}
bool bm_style_apply(matrix_t *m,unsigned item,bm_style_route_t route,int32_t value,const char *text) {
    text_rules_t *rules=item?m->keys[item-1].styles:m->shared;
    text_group_t *g=rules->group[route.part-1];
    text_rule_t *r=g->rules[route.state];
    unsigned k=route.property;
    bool image_loop=route.part==ICON+1 && k==T_IMAGE_LOOP;
    if(k==B_LOOP||k==T_COUNT+B_LOOP||image_loop){
        if(!sm_loop_valid(value))return false;
        // Repeated binding snapshots need not walk the shared key list.
        if(k>=T_COUNT){
            if(!r->box)return false;
            if((r->box->mask&(1u<<B_LOOP)) && r->box->value[B_LOOP]==value)return true;
        }else if((r->mask&(1u<<k)) && r->value[k]==value)return true;
        unsigned group=image_loop?SM_IMAGE_LOOP:SM_LOOP;
        unsigned p=route.part-1;
        m->has_motion=true;
        for(unsigned i=item?item-1:0;i<(item?item:m->count);i++){
            text_rules_t *local=m->keys[i].styles;
            if(!local||!local->cache[p])continue;
            text_cache_t *c=local->cache[p];
            key_motion_t *loop=c->transitions;
            while(loop&&loop->group!=group)loop=loop->next;
            if(loop)continue;
            loop=calloc(1,sizeof *loop);
            if(!loop)return false;
            loop->next=c->transitions;c->transitions=loop;
            loop->job.obj=m->obj;loop->job.step=key_loop_step;loop->job.repeating=true;
            loop->cache=c;loop->index=i;loop->part=p;loop->group=group;
        }
    }
    if(k>=128){
        unsigned group=k-128,p=route.part-1;
        if(group>SM_STROKE)return false;
        g->timings[group]=value;g->specified|=1u<<group;
        m->has_motion=true;
        for(unsigned i=item?item-1:0;i<(item?item:m->count);i++){
            text_rules_t *local=m->keys[i].styles;
            if(!local||!local->cache[p])continue;
            if(group==SM_IMAGE){
                if(!item&&local->group[p]&&(local->group[p]->specified&(1u<<group)))continue;
                if(m->keys[i].icon&&!resource_transition(m->obj,m->keys[i].icon->part,value))return false;
                continue;
            }
            text_cache_t *c=local->cache[p];
            key_motion_t *k=c->transitions;
            while(k&&k->group!=group)k=k->next;
            if(k)continue;
            k=calloc(1,sizeof *k);
            if(!k)return false;
            k->next=c->transitions;c->transitions=k;
            k->job.obj=m->obj;k->job.step=key_step;
            k->cache=c;k->part=p;k->group=group;
            if(group==SM_BG){k->a=B_BG;k->b=B_ALPHA;k->fill=calloc(1,sizeof *k->fill);if(!k->fill)return false;}
            else if(group==SM_BORDER){k->a=B_BORDER;k->b=B_BORDER_A;}
            else if(group==SM_OPACITY)k->a=k->b=p==BOX?B_OPACITY:T_OPACITY;
            else {k->a=T_COLOR;k->b=group==SM_TINT?T_COLOR:T_ALPHA;}
        }
        g->revision++;
        return true;
    }
    if(route.part==BOX+1 && k==B_OPACITY && (unsigned)value>255)return false;
    if(route.part!=BOX+1 && k==L_ROUNDED && (unsigned)value>1)return false;
    if(route.part!=BOX+1 && k>=T_SPACE && k<=T_WRAP && (value<1 || value>(k==T_OVERFLOW?4:2)))return false;
    bool inner=k>=T_COUNT;
    if(inner){
        unsigned b=k-T_COUNT;
        part_box_t *box=r->box;
        if(!box || b>=B_COUNT || ((b==B_ALPHA||b==B_BORDER_A||b==B_SHADOW_A) && (unsigned)value>255) ||
           (((b>=P_TOP && b<B_DIR) || b==B_WIDTH) && (unsigned)value>32767))return false;
        if((box->mask&(1u<<b)) && box->value[b]==value)return true;
        box->mask|=1u<<b;
        box->value[b]=value;
    }else if(route.part==BOX+1){
        if((k==B_ALPHA||k==B_BORDER_A||k==B_SHADOW_A) && (unsigned)value>255)return false;
        if((r->mask&(1u<<k)) && r->value[k]==value)return true;
        r->value[k]=value;
        if(k>=B_BLUR && k<=B_SPREAD) {
            int ext=LV_MIN(32767,abs(LV_CLAMP(-32767,value,32767))*3+2);
            if(ext>m->extra){m->extra=ext;lv_obj_refresh_ext_draw_size(m->obj);}
        }
    }else if(k==T_FACE){
        if(!text || !*text || strlen(text)>96)return false;
        if(r->face && !strcmp(r->face,text))return true;
        char *copy=malloc(strlen(text)+1);
        if(!copy)return false;
        strcpy(copy,text);
        free(r->face);
        r->face=copy;
    }else{
        if((k==T_SIZE && (value<1 || value>256)) || (k==T_WEIGHT && (value<1 || value>1000)) ||
           ((k==T_ALPHA || k==T_OPACITY) && (unsigned)value>255) ||
           ((k==T_ALIGN || k==T_DECOR) && (unsigned)value>3))return false;
        if((r->mask&(1u<<k)) && r->value[k]==value)return true;
        r->value[k]=value;
    }
    if(!inner)r->mask|=1u<<k;
    g->revision++;
    if(m->fit && !image_loop && (inner ? ((k>=T_COUNT+P_TOP && k<T_COUNT+B_DIR) || k==T_COUNT+B_WIDTH) : (route.part!=BOX+1 && k>=T_SPACE) || (route.part==BOX+1 && k>=P_TOP && k<B_W) ||
        (route.part!=BOX+1 && (k<=T_WEIGHT || k==T_SPACING || (k>=M_TOP && k<=M_LEFT)))))
        lv_obj_refresh_self_size(m->obj);
    if(!m->extra && item && item<=m->active && !(m->ctrl[item-1]&CTRL(POPOVER))) {
        lv_buttonmatrix_t *bm=(lv_buttonmatrix_t *)m->obj;
        lv_area_t rect=bm->button_areas[item-1],outer;
        lv_obj_get_coords(m->obj,&outer);
        lv_area_move(&rect,outer.x1,outer.y1);
        lv_obj_invalidate_area(m->obj,&rect);
    }else lv_obj_invalidate(m->obj);
    return true;
}
static text_cache_t *resolve_part(matrix_t *m,unsigned i,unsigned p,lv_state_t state,const lv_font_t *font) {
    text_rules_t *local=m->keys[i].styles;
    if(!local || !local->cache[p])return NULL;
    text_cache_t *c=local->cache[p];
    text_group_t *groups[]={m->shared?m->shared->group[p]:NULL,local->group[p]};
    unsigned shared=groups[0]?groups[0]->revision:0, own=groups[1]?groups[1]->revision:0;
    if(c->state==state && c->local==own && c->shared==shared && c->base==font)return c;
    text_rule_t *r=&c->result;
    *r=(text_rule_t){.box=r->box};
    if(r->box)memset(r->box,0,sizeof(*r->box));
    for(unsigned j=0;j<TEXT_STATES;j++){
        if((state&text_states[j])!=text_states[j])continue;
        for(unsigned scope=0;scope<2;scope++){
            const text_rule_t *in=groups[scope]?groups[scope]->rules[j]:NULL;
            if(!in)continue;
            if(in->box && r->box){
                for(unsigned k=0;k<B_COUNT;k++)if(in->box->mask&(1u<<k))r->box->value[k]=in->box->value[k];
                r->box->mask|=in->box->mask;
            }
            if(in->face)r->face=in->face;
            for(unsigned k=0;k<T_COUNT;k++)if(in->mask&(1u<<k))r->value[k]=in->value[k];
            r->mask|=in->mask;
        }
    }
    bool skip=c->transitions && (!sm_visible(m->obj) || (p==BOX && m->indicator && m->indicator->running));
    if(c->transitions)key_resolve(c,groups,skip,state);
    // An indicator flight reads normal and checked paints for the same
    // key. Re-resolve once the indicator gives the surface back.
    c->state=skip?LV_STATE_ANY:state;c->local=own;c->shared=shared;c->base=font;
    c->font=font && (r->mask&7)?resource_font_variant(font,r->face,r->value[T_SIZE],r->value[T_WEIGHT]):NULL;
    return c;
}
static void style_run(matrix_t *m,unsigned i,unsigned p,lv_state_t state,lv_opa_t inherited,lv_draw_label_dsc_t *d) {
    text_cache_t *c=resolve_part(m,i,p,state,d->font);
    if(!c)return;
    text_rule_t *r=&c->result;
    if(c->font)d->font=c->font;
    if(r->mask&(1<<T_COLOR))d->color=lv_color_hex(r->value[T_COLOR]);
    if(r->mask&(1<<T_ALPHA))d->opa=(inherited*r->value[T_ALPHA]+127)/255;
    if(r->mask&(1<<T_OPACITY))d->opa=(d->opa*r->value[T_OPACITY]+127)/255;
    if(r->mask&(1<<T_SPACING))d->letter_space=r->value[T_SPACING];
    if(r->mask&(1<<T_ALIGN))d->align=r->value[T_ALIGN];
    if(r->mask&(1<<T_DECOR))d->decor=r->value[T_DECOR];
}
