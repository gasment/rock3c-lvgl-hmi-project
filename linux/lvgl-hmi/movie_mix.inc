/* A complete source frame has to be weighted once. Fading each SVG layer
 * separately would let a lower layer show through the opaque parts above it.
 * All temporary layers are the size of this icon, and live only for the draw. */
static void frame_layer(lv_layer_t *parent,lv_layer_t *src,const lv_area_t *area,
                        unsigned opacity,bool additive){
    lv_draw_image_dsc_t d;
    lv_draw_image_dsc_init(&d);
    d.src=src;
    d.opa=opacity;
    if(additive)d.blend_mode=LV_BLEND_MODE_ADDITIVE;
    lv_draw_layer(parent,&d,area);
}

static void mix_source(slot_t *s,lv_layer_t *mix,const lv_area_t *box,bool old,
                       unsigned weight,int32_t tint,unsigned strength){
    if(!weight)return;
    player_t *p=old?s->outgoing:&s->player;
    entry_t *e=old?s->previous:s->shown;
    if(p&&p->movie){
        int fit=old?s->old_fit:s->shown_fit,pos=old?s->old_pos:s->shown_pos;
        p->box=*box;
        p->has_box=s->part;
        lv_layer_t *group=p->movie->layers>1?
            lv_draw_layer_create(mix,LV_COLOR_FORMAT_ARGB8888,box):NULL;
        if(group){
            movie_frame(p,s->obj,group,fit,pos,255,false);
            frame_layer(mix,group,box,weight,true);
        }else movie_frame(p,s->obj,mix,fit,pos,weight,true);
        movie_draws++;
    }else{
        lv_draw_image_dsc_t d;
        lv_draw_image_dsc_init(&d);
        d.base.obj=s->obj;
        d.src=&e->img;
        d.opa=weight;
        d.blend_mode=LV_BLEND_MODE_ADDITIVE;
        // Standalone images receive tint through their existing draw event.
        if(s->part&&(e->img.header.flags&HMI_STATIC_SVG)){
            hmi_tint_image(&d,tint);
            if(d.recolor_opa)d.recolor_opa=strength;
        }
        lv_draw_image(mix,&d,box);
    }
}

static void draw_playback(slot_t *s,lv_layer_t *layer,const lv_area_t *box,
                          unsigned opacity,int32_t tint,unsigned strength){
    if(!opacity||!lv_area_is_on(box,&layer->_clip_area))return;
    s->painted=true;
    if(!s->previous){
        // Fade overlapping SVG layers as one image, just like cross-fades.
        // Stills, single layers and opaque frames retain the direct path.
        lv_layer_t *group=opacity<255 && s->player.movie->layers>1 ?
            lv_draw_layer_create(layer,LV_COLOR_FORMAT_ARGB8888,box):NULL;
        if(group){
            group->opa=LV_OPA_COVER;
            movie_frame(&s->player,s->obj,group,s->shown_fit,s->shown_pos,255,false);
            frame_layer(layer,group,box,(lv_obj_get_style_opa_recursive(s->obj,LV_PART_MAIN)*opacity+127)/255,false);
        }else movie_draw(&s->player,s->obj,layer,s->shown_fit,s->shown_pos,opacity);
        movie_draws++;
        return;
    }
    unsigned opa=(lv_obj_get_style_opa_recursive(s->obj,LV_PART_MAIN)*opacity+127)/255;
    unsigned weight=(255*s->progress+128)>>8;
    lv_layer_t *mix=lv_draw_layer_create(layer,LV_COLOR_FORMAT_ARGB8888,box);
    if(!mix)return;
    mix->opa=LV_OPA_COVER;
    mix_source(s,mix,box,true,255-weight,tint,strength);
    mix_source(s,mix,box,false,weight,tint,strength);
    frame_layer(layer,mix,box,opa,false);
}
