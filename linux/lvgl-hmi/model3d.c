/* All callbacks run on the LVGL thread. Bind the shared render routines to
 * one instance only for the duration of a load, render or draw task. */
#include "model3d.h"
#include "gpu_prepare.h"
#include "glad/gles2.h"
#include "src/drivers/opengles/lv_opengles_egl_private.h"
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#include <fcntl.h>
#include <setjmp.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>
#include "model3d/mesh.h"
#include "model3d/camera.h"
#undef NANOVG_GLES2_IMPLEMENTATION
#define NANOVG_GLES2 1
#include "src/libs/nanovg/nanovg_gl.h"

typedef struct hmi_model {
    m3_mesh mesh;
    m3_follow_t follow;
    m3_camera_motion camera;
    m3_room lights;
    lv_obj_t *obj;
    NVGcontext *vg;
    int image;
    bool wind,markers,failed;
    unsigned count,index[8],action[8];
    struct hmi_model *next;
} instance;
static instance *head,*current;
static jmp_buf failure;
static void require3(int ok,const char *why)
{
    if(ok)return;
    fprintf(stderr,"model_3d: %s\n",why);
    longjmp(failure,1);
}
static void read3(FILE *f,void *dst,size_t size)
{
    require3(fread(dst,1,size,f)==size,"truncated asset");
}

#define model (current->mesh)
#define room (current->lights)
#define m3_auto false
#define m3_wind (current->wind)
#include "model3d/renderer.inc"
#include "model3d/markers.h"

static void room_tick(void)
{
    lv_area_t a;
    lv_obj_get_content_coords(current->obj,&a);
    int w=lv_area_get_width(&a),h=lv_area_get_height(&a);
    if(current->markers){
        m3_camera_t c=m3_camera(model.orbit,model.h.radius,w,h);
        m3_place(room.spots,room.nspots,&c,model.h.pivot,w,h);
    }
    uint32_t now=lv_tick_get();
    float dt=room.last?lv_tick_elaps((uint32_t)room.last)*.001f:0;
    room.last=now;
    for(unsigned i=0;i<room.count;i++){
        m3_device *d=&room.devices[i];
        if(d->info.flows && d->state)
            d->phase=fmodf(d->phase+dt*climates[d->state].speed,1.f);
    }
}
#undef model
#undef room
#undef m3_auto
#undef m3_wind

static void dispose(instance *m)
{
    if(m->image)nvgDeleteImage(m->vg,m->image);
    m3_mesh *p=&m->mesh;
    glDeleteBuffers(1,&p->vbo);glDeleteBuffers(1,&p->ibo);
    glDeleteProgram(p->shader);glDeleteRenderbuffers(1,&p->depth);
    glDeleteFramebuffers(1,&p->fbo);glDeleteTextures(1,&p->color);
    free(p->staging);free(m->lights.vertices);free(m->lights.terms);free(m->lights.vis);
    free(m);
}

static bool preset(const instance *m,const char *name,m3_orbit_t *view)
{
    for(unsigned i=0;i<m->mesh.h.views;i++){
        if(!strcmp(m->mesh.views[i].name,name)){
            *view=m->mesh.views[i].angle;
            return true;
        }
    }
    return false;
}

instance *model_load(const char *path,const char *view,unsigned flags,const uint32_t config[5],unsigned count,char ids[][32],uint32_t *actions)
{
    if(!path || count>8)return NULL;
    int fd=open(path,O_RDONLY|O_CLOEXEC|O_NOFOLLOW);
    if(fd<0)return NULL;
    FILE *f=fdopen(fd,"rb");
    if(!f){close(fd);return NULL;}
    instance *m=calloc(1,sizeof *m);
    if(!m){fclose(f);return NULL;}
    current=m;
    if(setjmp(failure)){
        fclose(f);dispose(m);return NULL;
    }
    m3_load(f);
    m->markers=(flags&MODEL_SHOW_MARKERS)!=0;
    m->count=count;
    if(flags&MODEL_CUSTOM){
        require3(!*view && m3_custom_view(config[0],config[1],&m->mesh.orbit),"invalid camera");
    }else{
        require3(!config[0] && !config[1],"unexpected camera coordinates");
        if(*view)require3(preset(m,view,&m->mesh.orbit),"unknown view");
    }
    require3(config[2]<=3600000 && config[3]<=10000 && config[4]<=3,"invalid auto reset");
    m->camera=(m3_camera_motion){
        .home=m->mesh.orbit,.delay=config[2],.reset_ms=config[3],.reset_ease=config[4],
        .automatic=(flags&MODEL_AUTO)!=0,.reset_on_hide=(flags&MODEL_HIDE)!=0
    };
    for(unsigned i=0;i<count;i++){
        unsigned k=0;
        while(k<m->lights.count && strcmp(ids[i],m->lights.devices[k].info.id))k++;
        require3(k<m->lights.count,"unknown device");
        m->index[i]=k;
        m->action[k]=actions[i]?i+1:0;
    }
    fclose(f);
    m->next=head;head=m;
    return m;
}

lv_obj_t *model_create(instance *m,lv_obj_t *parent)
{
    lv_obj_t *o=m?lv_3dtexture_create(parent):lv_obj_create(parent);
    lv_obj_remove_style_all(o);
    lv_obj_set_scrollable(o,false);
    lv_obj_set_clickable(o,m!=NULL);
    if(m){
        m->obj=o;
        lv_obj_set_press_lock(o,true);
        lv_3dtexture_set_flip(o,false,true);
    }
    return o;
}

bool model_update(instance *m,unsigned item,const char *value)
{
    if(!m || !m->lights.terms)return true;
    m3_room *r=&m->lights;
    bool on=!strcmp(value,"1") || !strcmp(value,"true") || !strcmp(value,"on");
    if(!item){
        if(r->night==on)return true;
        r->night=on;
        if(r->ambient && !m->markers)return true;
    }else if(item==MODEL_AMBIENT_LEVEL){
        char *end;
        double percent=strtod(value,&end);
        unsigned level=ambient_level(end!=value && !*end?percent:-1,r->ambient);
        if(level==r->ambient)return true;
        r->ambient=level;
    }else{
        if(item>m->count)return false;
        m3_device *d=r->devices+m->index[item-1];
        unsigned state=on;
        if(d->info.flows){
            state=0;
            static const char *const mode[]={"off","cool","heat","fan_only","auto","dry"};
            for(unsigned i=0;i<6;i++)if(!strcmp(value,mode[i]))state=i;
        }
        if(d->state==state)return true;
        d->state=state;
        m->wind=false;
        for(unsigned i=0;i<r->count;i++)
            if(r->devices[i].info.flows && r->devices[i].state)m->wind=true;
    }
    r->dirty=true;
    lv_obj_invalidate(m->obj);
    return true;
}

bool model_command(instance *m,const char *body,size_t size,uint32_t now)
{
    uint32_t p[5]; // kind, yaw*100, pitch*100, duration in ms, easing
    if(!m || !m->obj || m->failed || size<sizeof p || size>sizeof p+31 ||
       m->mesh.drag.contact.phase!=TC_IDLE)return false;
    memcpy(p,body,sizeof p);
    size_t len=size-sizeof p;
    if(p[3]>10000 || p[4]>3 || (p[0]!=2 && len))return false;
    m3_orbit_t target;
    switch(p[0]){
    case 0: target=m->camera.home;break;
    case 1: if(!m3_custom_view(p[1],p[2],&target))return false;break;
    case 2:{
        char name[32];
        if(!len || memchr(body+sizeof p,0,len))return false;
        memcpy(name,body+sizeof p,len);
        name[len]=0;
        if(!preset(m,name,&target))return false;
        break;
    }
    default: return false;
    }
    m3_target(&m->camera,&m->mesh.orbit,target,p[3],p[4],now);
    lv_obj_invalidate(m->obj);
    return true;
}

void model_cancel(instance *m)
{
    if(m->mesh.drag.contact.phase==TC_IDLE)return;
    m3_cancel(&m->mesh.drag);
    m->lights.pressed=-1;
    m3_arm(&m->camera,m->mesh.orbit,lv_tick_get());
}

unsigned model_touch(instance *m,lv_event_code_t code,lv_point_t pt,bool sampled)
{
    lv_area_t a;
    lv_obj_get_content_coords(m->obj,&a);
    int x=pt.x-a.x1,y=pt.y-a.y1,w=lv_area_get_width(&a),h=lv_area_get_height(&a);
    m3_room *r=&m->lights;
    m3_mesh *p=&m->mesh;
    if(code==LV_EVENT_PRESSED){
        m->follow=(m3_follow_t){0};
        m3_stop(&m->camera);
        r->pressed=m->markers?m3_hit(r->spots,r->nspots,x,y):-1;
        m3_begin(&p->drag,p->orbit,x,y,w,h);
    }else{
        /* The raw recognizer owns taps, capture and the exact final pose.
         * A burst of MOVE reports must not change the rendered camera
         * between display ticks, even if another animation is running. */
        if(sampled && code==LV_EVENT_PRESSING){
            touch_step(&p->drag.contact,x,y,0,false);
            return 0;
        }
        touch_result_t result=m3_move(&p->drag,&p->orbit,x,y,code==LV_EVENT_RELEASED);
        if(result==TC_START || result==TC_UPDATE || result==TC_END){
            p->orbit.pitch=fmaxf(17.f,p->orbit.pitch);
            p->orbit.yaw=m3_yaw_delta(0,p->orbit.yaw);
            lv_obj_invalidate(m->obj);
        }
        if(code==LV_EVENT_RELEASED || result==TC_CANCEL)
            m3_arm(&m->camera,p->orbit,lv_tick_get());
        if(result==TC_TAP && r->pressed>=0 && m3_hit(r->spots,r->nspots,x,y)==r->pressed)
            return m->action[r->spots[r->pressed].device];
    }
    return 0;
}
const char *model_anchor(instance *m){return m->lights.anchor_id[m->lights.pressed];}

bool model_dragging(const instance *m)
{
    return m->mesh.drag.contact.phase==TC_DRAG;
}

bool model_sample(instance *m,float x,float y,uint64_t now,bool reset)
{
    if(!model_dragging(m))return false;
    lv_area_t a;
    lv_obj_get_content_coords(m->obj,&a);
    const m3_drag_t *d=&m->mesh.drag;
    if(reset)m->follow=(m3_follow_t){0};
    bool settle=m3_follow(&m->follow,now,x-a.x1-d->contact.x,y-a.y1-d->contact.y);
    m3_orbit_t next;
    m3_displace(d,&next,m->follow.x,m->follow.y);
    next.pitch=fmaxf(17.f,next.pitch);
    next.yaw=m3_yaw_delta(0,next.yaw);
    if(!m3_same_view(next,m->mesh.orbit)){
        m->mesh.orbit=next;
        lv_obj_invalidate(m->obj);
    }
    return settle;
}

bool model_pose(const instance *m,float *yaw,float *pitch,unsigned *draws)
{
    if(m->failed || !m->mesh.draws || !lv_obj_is_visible(m->obj))return false;
    *yaw=m->mesh.last.yaw;
    *pitch=m->mesh.last.pitch;
    *draws=m->mesh.draws;
    return true;
}

uint32_t models_poll(uint32_t wait)
{
    for(instance *m=head;m;m=m->next){
        if(!m->camera.waiting || m->failed || !lv_obj_is_visible(m->obj))continue;
        uint32_t left=m3_wait(&m->camera,&m->mesh.orbit,lv_tick_get());
        if(!left)lv_obj_invalidate(m->obj);
        if(left<wait)wait=left;
    }
    return wait;
}

static bool animating(const instance *m)
{
    return (m->wind || m->camera.moving) && !m->failed && lv_obj_is_visible(m->obj);
}

unsigned models_active(void)
{
    for(instance *m=head;m;m=m->next)
        if(animating(m))return 1;
    return 0;
}
void models_tick(void)
{
    for(instance *m=head;m;m=m->next){
        if(!animating(m))continue;
        if(m->camera.moving)m3_advance(&m->camera,&m->mesh.orbit,lv_tick_get());
        lv_obj_invalidate(m->obj);
    }
}

static void prepare(instance *m)
{
    current=m;
    GLint previous;
    glGetIntegerv(GL_FRAMEBUFFER_BINDING,&previous);
    if(setjmp(failure)){
        glBindFramebuffer(GL_FRAMEBUFFER,previous);
        m->failed=true;
        return;
    }
    if(!m->mesh.color){
        int side=LV_MIN(lv_obj_get_content_width(m->obj),lv_obj_get_content_height(m->obj));
        if(side<1)return;
        m3_init(LV_CLAMP(128,2*side,1536));
        lv_3dtexture_set_src(m->obj,m->mesh.color);
    }
    m3_frame();
}
void models_frame(void)
{
    for(instance *m=head;m;m=m->next){
        if(m->failed || !m->obj)continue;
        lv_obj_update_layout(m->obj);
        if(!lv_obj_is_visible(m->obj)){
            m->lights.last=0;
            // A clipped scroll viewport need not reset its content. Only a
            // hidden flag (including an ancestor's) ends a visible session.
            if(m->camera.reset_on_hide){
                for(lv_obj_t *o=m->obj;o;o=lv_obj_get_parent(o)){
                    if(!lv_obj_is_hidden(o))continue;
                    m3_cancel(&m->mesh.drag);
                    m3_stop(&m->camera);
                    m->mesh.orbit=m->camera.home;
                    break;
                }
            }
            continue;
        }
        prepare(m);
    }
}
void models_shutdown(void)
{
    while(head){instance *m=head;head=m->next;dispose(m);}
    if(m3_air.program)air_close();
}

void __real_lv_draw_nanovg_3d(lv_draw_task_t *,const lv_draw_3d_dsc_t *,const lv_area_t *);
void __wrap_lv_draw_nanovg_3d(lv_draw_task_t *t,const lv_draw_3d_dsc_t *d,const lv_area_t *a)
{
    instance *m=head;
    while(m && m->mesh.color!=d->tex_id)m=m->next;
    if(!m || !d->tex_id){__real_lv_draw_nanovg_3d(t,d,a);return;}
    if(m->failed)return;
    current=m;
    NVGcontext *vg=((lv_draw_nanovg_unit_t*)t->draw_unit)->vg;
    if(!m->image){
        m->vg=vg;
        m->image=nvglCreateImageFromHandleGLES2(vg,d->tex_id,m->mesh.size,m->mesh.size,
            NVG_IMAGE_NODELETE|NVG_IMAGE_PREMULTIPLIED|(d->v_flip?NVG_IMAGE_FLIPY:0));
        if(!m->image)return;
    }
    // The 3D task uses the object's border box. Orbit projection and touch use
    // its content box, including asymmetric borders/padding inside a layer.
    lv_area_t box,content;
    lv_obj_get_coords(m->obj,&box);
    lv_obj_get_content_coords(m->obj,&content);
    float left=a->x1+content.x1-box.x1,top=a->y1+content.y1-box.y1;
    float w=lv_area_get_width(&content),h=lv_area_get_height(&content),side=LV_MIN(w,h);
    if(side<1)return;
    float x=left+(w-side)/2,y=top+(h-side)/2;
    nvgSave(vg);
    nvgGlobalAlpha(vg,d->opa/255.f);
    nvgBeginPath(vg);nvgRect(vg,x,y,side,side);
    nvgFillPaint(vg,nvgImagePattern(vg,x,y,side,side,0,m->image,1.f));
    nvgFill(vg);
    if(m->markers && m->lights.nspots)draw_markers(vg,left,top);
    nvgRestore(vg);
}

#include "model3d/check.inc"
int models_check(lv_display_t *d,const char *path){return model3d_check(d,path);}
