/* Shared MOT1 textures are pinned by resource cache references. The playback
 * clock and draw descriptors belong to one object, not to the texture. */
typedef struct {
    unsigned w,h,frames,layers,loops,aw,ah;
    const uint32_t *ends;
    const float *matrices;
    const uint8_t *alpha;
    lv_image_dsc_t *images;
    unsigned images_n;
} movie_t;
typedef struct {
    movie_t *movie;
    uint32_t tick,frame,start;
    int loop,hidden_behavior;
    double time,rate;
    bool enabled,requested,playing,hidden,registered,finished;
    bool part_hidden,has_box;
    lv_area_t box;
    float (*transforms)[10];
} player_t;

static bool movie_parse(movie_t *m,const uint32_t *data,size_t length){
    if(length<36||(data[0]!=0x31544f4dU&&data[0]!=MOVIE_ALPHA_MAGIC))return false;
    m->w=data[1];m->h=data[2];m->frames=data[3];m->layers=data[4];m->loops=data[5];m->aw=data[6];m->ah=data[7];
    if(!m->w||!m->h||m->w>8192||m->h>8192||!m->frames||m->frames>3600||m->layers>32||
       m->aw>8192||m->ah>8192||(!m->aw!=!m->ah)||
       (m->aw&&!m->layers&&m->aw/m->w*(m->ah/m->h)<m->frames))return false;
    unsigned w=m->aw?m->aw:m->w, h=m->aw?m->ah:m->h;
    m->images_n=m->layers?m->layers:m->aw?1:m->frames;
    size_t offset=32+4*m->frames+24*m->frames*m->layers;
    m->alpha=NULL;
    if(data[0]==MOVIE_ALPHA_MAGIC){
        if(!m->layers||offset>length)return false;
        m->alpha=(const uint8_t*)data+offset;
        offset+=movie_alpha_bytes(m->frames,m->layers);
    }
    if(length!=offset+(size_t)w*h*4*m->images_n)return false;
    m->ends=data+8;
    for(unsigned i=0;i<m->frames;i++)if(m->ends[i]<=(i?m->ends[i-1]:0))return false;
    m->matrices=(const float*)(m->ends+m->frames);
    m->images=calloc(m->images_n,sizeof *m->images);
    if(!m->images)return false;
    for(unsigned i=0;i<m->images_n;i++){
        lv_image_dsc_t *d=m->images+i;
        d->header=(lv_image_header_t){.magic=LV_IMAGE_HEADER_MAGIC,.flags=LV_IMAGE_FLAGS_USER1,.cf=LV_COLOR_FORMAT_ARGB8888,.w=w,.h=h,.stride=w*4};
        d->data_size=w*h*4;d->data=(const uint8_t*)data+offset+i*d->data_size;
    }
    return true;
}
static void movie_destroy(movie_t *m){
    for(unsigned i=0;m->images&&i<m->images_n;i++)lv_image_cache_drop(m->images+i);
    free(m->images);
}
static void movie_init(player_t *p){
    p->loop=-1;p->rate=1;p->requested=true;p->playing=true;p->enabled=true;
}
static void movie_reset(player_t *p,uint32_t now){
    movie_t *m=p->movie;
    p->finished=false;p->tick=now;p->time=0;p->frame=0;
    if(m){
        p->frame=LV_MIN(p->start,m->frames-1);
        if(p->frame)p->time=m->ends[p->frame-1];
    }
}
static uint32_t movie_tick(player_t *p,lv_obj_t *o,uint32_t now){
    movie_t *m=p->movie;
    if(!m)return UINT32_MAX;
    bool hidden=p->part_hidden;
    for(lv_obj_t *a=o;a;a=lv_obj_get_parent(a))if(lv_obj_is_hidden(a)){hidden=true;break;}
    uint32_t dt=now-p->tick;p->tick=now;
    if(hidden&&p->hidden_behavior==1&&!p->hidden)movie_reset(p,now);
    else if(p->enabled&&p->playing&&(!p->hidden||p->hidden_behavior==2))p->time+=dt*p->rate;
    bool unhide=p->hidden&&!hidden;p->hidden=hidden;
    if(hidden)return UINT32_MAX;
    unsigned duration=m->ends[m->frames-1],loops=p->loop<0?m->loops:(unsigned)p->loop;
    double pos=fmod(p->time,duration);
    if(loops&&p->time>=duration*(double)loops){
        p->playing=false;p->finished=true;pos=duration-1;
    }
    unsigned lo=0,hi=m->frames-1;
    while(lo<hi){unsigned mid=(hi+lo)/2;if(m->ends[mid]<=pos)lo=mid+1;else hi=mid;}
    if(lo!=p->frame||unhide){
        p->frame=lo;
        if(p->has_box)lv_obj_invalidate_area(o,&p->box);
        else lv_obj_invalidate(o);
    }
    if(!p->enabled||!p->playing||p->rate<=0||m->frames==1)return UINT32_MAX;
    return (uint32_t)fmin(60000,fmax(1,ceil((m->ends[lo]-pos)/p->rate)));
}
static void movie_frame(player_t *p,lv_obj_t *o,lv_layer_t *layer,int fit,int pos,unsigned opa,bool add){
    movie_t *m=p->movie;
    if(!m||!p->transforms)return;
    lv_area_t box;
    if(p->has_box)box=p->box;
    else lv_obj_get_coords(o,&box);
    float w=lv_area_get_width(&box),h=lv_area_get_height(&box);
    if(w<=0||h<=0)return;
    float sx=w/m->w,sy=h/m->h;
    if(fit!=2){
        float scale=fit==1?fmaxf(sx,sy):fminf(sx,sy);
        sx=sy=fit==3?1:fit==4?fminf(1,scale):scale;
    }
    float x=box.x1+(w-sx*m->w)*(pos/101)/100.f,y=box.y1+(h-sy*m->h)*(pos%101)/100.f;
    float cx=fmaxf(x,box.x1),cy=fmaxf(y,box.y1);
    float cw=fminf(x+sx*m->w,box.x1+w)-cx,ch=fminf(y+sy*m->h,box.y1+h)-cy;
    if(m->aw&&!m->layers){
        unsigned cols=m->aw/m->w;
        x-=(p->frame%cols)*m->w*sx;y-=(p->frame/cols)*m->h*sy;
    }
    static const float identity[]={1,0,0,1,0,0};
    for(unsigned i=0;i<(m->layers?m->layers:1);i++){
        unsigned layer_opa=m->alpha?(opa*m->alpha[m->layers*p->frame+i]+127)/255:opa;
        if(!layer_opa)continue;
        const float *a=m->layers?m->matrices+(m->layers*p->frame+i)*6:identity;
        float *v=p->transforms[i];
        float t[]={a[0]*sx,a[1]*sy,a[2]*sx,a[3]*sy,x+a[4]*sx,y+a[5]*sy,cx,cy,cw,ch};
        if(m->layers&&m->aw){
            float u=(float)m->w/m->aw,vv=(float)m->h/m->ah;
            t[0]*=u;t[1]*=u;t[2]*=vv;t[3]*=vv;
        }
        memcpy(v,t,sizeof t);
        lv_draw_image_dsc_t d;lv_draw_image_dsc_init(&d);
        d.base.obj=o;
        d.base.id1=0x31544f4dU;d.base.id2=0x484d4921U;d.base.user_data=v;
        d.src=m->images+(m->layers?i:m->aw?0:p->frame);
        d.opa=layer_opa;
        if(add)d.blend_mode=LV_BLEND_MODE_ADDITIVE;
        lv_draw_image(layer,&d,&box);
    }
}

static void movie_draw(player_t *p,lv_obj_t *o,lv_layer_t *layer,int fit,int pos,lv_opa_t opacity){
    unsigned opa=(lv_obj_get_style_opa_recursive(o,LV_PART_MAIN)*opacity+127)/255;
    movie_frame(p,o,layer,fit,pos,opa,false);
}
