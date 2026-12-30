#pragma once
static void validate3(const float v[3])
{
    for(int i=0;i<3;i++)require3(fabsf(v[i])<1e5f,"invalid vector");
}

static void device_table(FILE *f,size_t base,size_t length)
{
    require3(length>base && !fseek(f,base,SEEK_SET),"device table");
    read3(f,&room.count,4);
    require3(room.count<=8,"device count");
    for(unsigned i=0;i<room.count;i++){
        m3_device *d=room.devices+i;
        read3(f,&d->info,sizeof d->info);
        require3(d->info.id[0] && memchr(d->info.id,0,32) && d->info.lights<=4 &&
                 d->info.anchors<=4 && d->info.flows<=1,"device fields");
        for(unsigned j=0;j<i;j++)require3(strcmp(d->info.id,room.devices[j].info.id)!=0,"duplicate device");
        for(unsigned j=0;j<d->info.lights;j++){
            m3_light *l=d->lights+j;
            read3(f,l,sizeof *l);
            validate3(l->pos);
            for(int k=0;k<3;k++)require3(l->rgb[k]>=0 && l->rgb[k]<=1,"light RGB");
            require3(l->gain>=0 && l->gain<1e5f,"light gain");
            room.nlights++;
        }
        for(unsigned j=0;j<d->info.anchors;j++){
            m3_anchor a;
            read3(f,&a,sizeof a);
            validate3(a.world);
            require3(a.id[0] && memchr(a.id,0,32),"anchor id");
            memcpy(room.anchor_id[room.nspots],a.id,32);
            m3_hotspot *s=&room.spots[room.nspots++];
            memcpy(s->world,a.world,sizeof a.world);s->device=i;
        }
        if(d->info.flows){
            m3_flow *p=&d->flow;
            read3(f,p,sizeof *p);
            validate3(p->start);validate3(p->control);validate3(p->end);validate3(p->across);
            require3(p->width[0]>0 && p->width[1]>0 && p->width[0]<1e4f &&
                     p->width[1]<1e4f && p->lanes>0 && p->lanes<=64,"outlet dimensions");
        }
    }
    unsigned n=model.h.vertices;
    if((size_t)ftell(f)!=length){
        char tag[8];uint32_t entries,cols;
        read3(f,tag,8);read3(f,&entries,4);read3(f,&cols,4);
        require3(!memcmp(tag,"VISIB001",8) && entries==n && cols==room.nlights+2 &&
                 (size_t)ftell(f)+n*cols==length,"visibility table");
        room.vis=malloc(n*cols);
        require3(room.vis!=NULL,"visibility memory");
        read3(f,room.vis,n*cols);
    }
    require3(!fseek(f,sizeof(model.h),SEEK_SET),"mesh position");
    room.stride=3*(2+room.count);
    room.terms=calloc(n*room.stride,sizeof(float));
    require3(room.terms!=NULL,"lighting memory");
    printf("M345_DEVICES devices=%u lights=%u anchors=%u baked=%d\n",room.count,room.nlights,room.nspots,room.vis!=NULL);
}

static float diffuse3(const m3_vertex *v,const float p[3],float *dist2)
{
    float d=0,cosine=0;
    for(int j=0;j<3;j++){
        float delta=p[j]-v->pos[j];
        d+=delta*delta;cosine+=delta*v->normal[j];
    }
    *dist2=d;
    return fmaxf(0,cosine/(127*sqrtf(.00001f+d)));
}

/* Linear additive basis per device. Visibility and attenuation never change
 * as the camera moves. Bake once at load and release the ray table. */
static void lighting_basis(unsigned i,const m3_vertex *v)
{
    float *t=room.terms+i*room.stride;
    const uint8_t *vis=room.vis?room.vis+i*(room.nlights+2):NULL;
    const float day[]={1.065f,1.105f,1.18f},night[]={.165f,.262f,.363f};
    const float warm[]={.52f,.42f,.30f},cold[]={.062f,.115f,.213f},dir[]={-1.1f,1.1f,.58f};
    float sun[3],albedo[3],d;
    for(int k=0;k<3;k++){
        sun[k]=model.h.pivot[k]+dir[k]*model.h.radius;
        albedo[k]=v->color[k]*v->color[k]/65025.f;
    }
    // Retain diffuse bounce under furniture and along partially occluded walls.
    float sky=.185f+(.44f+.415f*(.53f+.47f*v->normal[1]/127.f))*(vis?vis[0]/255.f:1);
    float direct=diffuse3(v,sun,&d)*(vis?vis[1]/255.f:1);
    for(int k=0;k<3;k++){
        t[k]=albedo[k]*(sky*day[k]+direct*warm[k]);
        t[3+k]=albedo[k]*(sky*night[k]+direct*cold[k]);
    }
    unsigned column=2;
    for(unsigned j=0;j<room.count;j++){
        m3_device *dev=room.devices+j;
        float *out=t+6+3*j;
        for(unsigned r=0;r<dev->info.lights;r++,column++){
            m3_light *l=dev->lights+r;
            float cosine=diffuse3(v,l->pos,&d);
            bool high=l->pos[1]>model.h.pivot[1]+.15f*model.h.radius;
            // Elevated luminaires have broad indirect fill. Keep near-field
            // lights local, with the same baked occlusion and source gain.
            float bounce=high?.32f:.17f;
            float a=(high?9.8f:.50f)*l->gain*(bounce+(1-bounce)*cosine)/((high?1.45f:.058f)+d);
            if(vis)a*=bounce+(1-bounce)*vis[column]/255.f;
            for(int k=0;k<3;k++)out[k]+=albedo[k]*a*l->rgb[k]*l->rgb[k];
        }
        if((v->color[3]>>1)==j+1 && dev->info.lights){
            for(int k=0;k<3;k++)out[k]+=1.9f*dev->lights[0].rgb[k]*dev->lights[0].rgb[k];
        }
    }
}

// Percentage with a small hysteresis around each bin.
// Keep in sync with ambientLevel in the WebGL viewer.
static inline unsigned ambient_level(double percent,unsigned previous)
{
    if(!isfinite(percent) || percent<0)return 0;
    if(percent==0)return 1;
    if(percent>=100)return 101;
    double x=1+percent;
    if(previous && fabs(x-previous)<.8)return previous;
    return (unsigned)floor(x+.5);
}

static void illuminate(m3_gpu *data)
{
    float day=room.ambient?(room.ambient-1)/100.f:(room.night?0.f:1.f);
    unsigned offsets[8],count=0;
    for(unsigned j=0;j<room.count;j++)
        if(room.devices[j].state && room.devices[j].info.lights)offsets[count++]=6+3*j;
    for(unsigned i=0;i<model.h.vertices;i++){
        const float *t=room.terms+i*room.stride;
        unsigned owner=data[i].color[3]>>1;
        const m3_device *led=owner?room.devices+owner-1:NULL;
        if(led && led->info.flows){
            for(int k=0;k<3;k++)
                data[i].color[k]=(uint8_t)((led->state?255:78)*climates[led->state].rgb[k]);
            continue;
        }
        for(int k=0;k<3;k++){
            float a=day*t[k]+(1.f-day)*t[k+3];
            for(unsigned j=0;j<count;j++)a+=t[offsets[j]+k];
            // Smooth shoulder (matching value and slope at .85) leaves room
            // for warm light on pale surfaces instead of clipping to white.
            float mapped=a<.85f?a/(.82f+.48f*a):1-.307818f/(1+1.7666f*(a-.85f));
            data[i].color[k]=(uint8_t)(255*sqrtf(mapped)+.5f);
        }
    }
    room.dirty=false;
}
