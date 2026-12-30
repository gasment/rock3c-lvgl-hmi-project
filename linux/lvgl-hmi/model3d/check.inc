/* Private pbuffer fixture, invoked only by --offscreen with HMI_MODEL_CHECK.
 * The host collects actual tap messages via an isolated SOCK_SEQPACKET pair.
 * Neither pixel readback nor synthetic input runs in the live frame loop. */
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#include <math.h>
#include <stdio.h>

static void model_check_read(lv_indev_t *ptr, lv_indev_data_t *data)
{
    const lv_indev_data_t *sample = lv_indev_get_user_data(ptr);
    data->point = sample->point;
    data->state = sample->state;
}

static void model_check_pointer(lv_indev_t *ptr, int x, int y, bool down)
{
    lv_indev_data_t *sample = lv_indev_get_user_data(ptr);
    sample->point = (lv_point_t){x, y};
    sample->state = down ? LV_INDEV_STATE_PRESSED : LV_INDEV_STATE_RELEASED;
    lv_indev_read(ptr);
}

/* Write the first pose in logical top-down RGBA. Ignore the sidebar and
 * reject a blank model area even if the rest of the LVGL scene is visible. */
static bool model_check_snapshot(lv_display_t *display, const char *path, const lv_area_t *box)
{
    const int w = lv_display_get_horizontal_resolution(display);
    const int h = lv_display_get_vertical_resolution(display);
    if(w != 1280 || h != 800 || lv_display_get_rotation(display) != LV_DISPLAY_ROTATION_0 ||
       !path || !*path || box->x1 < 0 || box->y1 < 0 || box->x2 >= w || box->y2 >= h) return false;
    lv_draw_buf_t *px = lv_draw_buf_create(w,h,LV_COLOR_FORMAT_XRGB8888,LV_STRIDE_AUTO);
    if(!px) return false;
    bool ok = lv_opengles_pbuffer_read_to_draw_buf(display,px) == LV_RESULT_OK;
    FILE *file = ok ? fopen(path,"wb") : NULL;
    unsigned changed = 0;
    if(file) {
        const uint8_t *bg = lv_draw_buf_goto_xy(px,box->x1,box->y1);
        for(int y=0; y<h; ++y) {
            uint8_t row[1280*4];
            const uint8_t *src = lv_draw_buf_goto_xy(px,0,y);
            for(int x=0; x<w; ++x,src+=4) {
                if(y>=box->y1 && y<=box->y2 && x>=box->x1 && x<=box->x2 &&
                   (src[0]!=bg[0] || src[1]!=bg[1] || src[2]!=bg[2])) ++changed;
                row[4*x]=src[2]; row[4*x+1]=src[1]; row[4*x+2]=src[0]; row[4*x+3]=255;
            }
            if(fwrite(row,1,sizeof row,file)!=sizeof row) { ok=false; break; }
        }
        if(fclose(file)!=0) ok=false;
    } else ok=false;
    lv_draw_buf_destroy(px);
    printf("MODEL_PIXELS changed=%u saved=%d\n",changed,ok);
    return ok && changed>10000;
}

#include "scene.h"
/* Consume the same panel-link records as binding_router. The fixture is
 * generated with TestModel3DDynamic and TestModel3DPipe. */
static bool model_check_frame(lv_display_t *display,unsigned frame)
{
    uint32_t count,readings[64];
    uint64_t times[2];
    if(fread(&count,sizeof count,1,stdin)!=1 || fread(times,sizeof times,1,stdin)!=1 ||
       !scene_receive(count))return false;
    scene_publish();scene_swap();scene_apply(readings);
    models_frame();lv_refr_now(display);
    m3_room *r=&head->lights;
    unsigned lamps=0,fan=0;
    for(unsigned i=0;i<r->count;i++){
        m3_device *d=&r->devices[i];
        if(d->info.flows)fan=d->state;
        if(d->info.lights && d->state)lamps++;
    }
    printf("MODEL_BINDING batch=%u night=%d lamps=%u ac=%u active=%u ambient=%u\n",frame,r->night,lamps,fan,models_active(),r->ambient);
    if(getenv("HMI_MODEL_LUX_CHECK")){
        // 35.5 lx, a valid zero and a disconnected sensor.
        const unsigned levels[]={55,1,0};
        if(frame>=3 || r->ambient!=levels[frame])return false;
    }
    return r->night==(frame==0) && lamps==(frame==0?2u:0u) && fan==(frame<2?3u:0u) &&
           models_active()==(frame<2) && !r->dirty && !head->failed;
}

/* Advance the reset clock deterministically, but render intermediate frames
 * through the ordinary mesh cache, hotspot projection and GLES pipeline. */
static bool model_check_camera(lv_display_t *display,lv_point_t point)
{
    instance *m=head;
    m3_camera_motion *cam=&m->camera;
    m3_orbit_t *view=&m->mesh.orbit;
    if(cam->home.yaw!=-145 || cam->home.pitch!=34 || !cam->automatic || !cam->reset_on_hide ||
       cam->delay!=500 || cam->reset_ms!=600 || cam->reset_ease!=3 || !cam->waiting || models_active())
        return false;
    const uint32_t start=cam->start;
    if(m3_wait(cam,view,start+499)!=1 || m3_wait(cam,view,start+500)!=0 || !models_active())return false;
    m3_advance(cam,view,start+800);
    if(fabsf(view->yaw-(cam->from.yaw+cam->home.yaw)*.5f)>.001f)return false;
    models_frame();lv_refr_now(display);
    model_touch(m,LV_EVENT_PRESSED,point,false);
    if(models_active() || cam->waiting)return false;
    model_cancel(m);
    if(!cam->waiting)return false;
    cam->start=lv_tick_get()-500;
    if(models_poll(UINT32_MAX)!=0 || !models_active())return false;
    cam->start=lv_tick_get()-600;
    models_tick();
    if(models_active() || !m3_same_view(*view,cam->home) || cam->waiting)return false;

    uint32_t p[]={1,17000,5400,400,0};
    if(!model_command(m,(const char *)p,sizeof p,start))return false;
    m3_advance(cam,view,start+200);
    if(view->yaw!=-167.5f || view->pitch!=44)return false;
    models_frame();lv_refr_now(display);
    m3_advance(cam,view,start+400);
    if(view->yaw!=170 || !cam->waiting || cam->start!=start+400)return false;
    p[2]=9001;
    if(model_command(m,(const char *)p,sizeof p,start))return false;
    lv_obj_set_hidden(m->obj,true);
    models_frame();
    if(!m3_same_view(*view,cam->home) || cam->moving || cam->waiting)return false;
    lv_obj_set_hidden(m->obj,false);
    models_frame();lv_refr_now(display);
    unsigned hits=m->mesh.hits;
    models_frame();
    if(m->mesh.hits!=hits+1 || !m->lights.nspots || m->failed)return false;
    printf("MODEL_CAMERA_PASS yaw=%.2f pitch=%.2f delay=%u duration=%u hits=%u\n",
           view->yaw,view->pitch,cam->delay,cam->reset_ms,m->mesh.hits);
    if(getenv("HMI_MODEL_CAMERA_IPC")){
        // Four records prequeued by the host: custom, top, reset, reset.
        scene_action_tick(lv_tick_get(),NULL);
        if(!cam->moving || !m3_same_view(cam->to,cam->home) || cam->duration!=500)return false;
        m3_advance(cam,view,cam->start+cam->duration);
        if(models_active() || !m3_same_view(*view,cam->home))return false;
        printf("MODEL_CAMERA_IPC_PASS duration=%u\n",cam->duration);
    }
    return true;
}

static int model3d_check(lv_display_t *display,const char *snapshot_path)
{
    if(!head || !head->obj) return 0;
    bool live=getenv("HMI_MODEL_BATCHES")!=NULL;
    if(live && !model_check_frame(display,0))return 0;
    lv_obj_update_layout(head->obj);
    models_frame();
    lv_refr_now(display);
    lv_area_t box;
    lv_obj_get_content_coords(head->obj,&box);
    if(!model_check_snapshot(display,snapshot_path,&box) || !head->lights.nspots) return 0;
    const int x = box.x1 + head->lights.spots[0].x;
    const int y = box.y1 + head->lights.spots[0].y;
    if(x<box.x1 || x>box.x2 || y<box.y1 || y>box.y2 || lv_area_get_width(&box)<120) return 0;
    lv_indev_data_t sample = {0};
    lv_indev_t *ptr = lv_indev_create();
    if(!ptr) return 0;
    lv_indev_set_type(ptr,LV_INDEV_TYPE_POINTER);
    lv_indev_set_display(ptr,display);
    lv_indev_set_user_data(ptr,&sample);
    lv_indev_set_read_cb(ptr,model_check_read);
    lv_indev_set_mode(ptr,LV_INDEV_MODE_EVENT);
    const float before = head->mesh.orbit.yaw;
    model_check_pointer(ptr,x,y,true);
    model_check_pointer(ptr,x,y,false);
    const float tapped = head->mesh.orbit.yaw;
    /* Drag away and release back inside the original hit circle. A release
     * hit test without a drag guard would emit a second action here. */
    const int dir = x-box.x1 < box.x2-x ? 1 : -1;
    scene_touch_clock(100000,false);
    model_check_pointer(ptr,x,y,true);
    if(scene_touch_pending())return 0;
    scene_touch_clock(116000,false);
    model_check_pointer(ptr,x+dir*56,y,true);
    if(!scene_touch_pending() || head->mesh.orbit.yaw!=before)return 0;
    scene_touch_frame(118000);
    const float fractional=m3_yaw_delta(before,head->mesh.orbit.yaw);
    const float scale=-dir*4.1f/(head->mesh.drag.size*M3_RAD_PER_DEG);
    if(fabsf(fractional-42.f*scale)>.002f)return 0;
    unsigned draws=head->mesh.draws;
    models_frame();lv_refr_now(display);
    if(head->mesh.draws!=draws+1)return 0;
    scene_touch_clock(132000,false);
    model_check_pointer(ptr,x+dir*58,y,true);
    scene_touch_clock(134000,false);
    model_check_pointer(ptr,x+dir*59,y,true);
    if(fabsf(m3_yaw_delta(before,head->mesh.orbit.yaw)-fractional)>.002f)return 0;
    scene_touch_frame(140000);
    float dx=m3_yaw_delta(before,head->mesh.orbit.yaw)/scale;
    if(!scene_touch_pending() || dx<56.99f || dx>=59.f)return 0;
    models_frame();lv_refr_now(display);
    if(head->mesh.draws!=draws+2)return 0;
    scene_touch_frame(159000);
    if(scene_touch_pending() || fabsf(m3_yaw_delta(before,head->mesh.orbit.yaw)-59.f*scale)>.002f)return 0;
    scene_touch_clock(162000,false);
    model_check_pointer(ptr,x+dir*20,y,true);
    scene_touch_frame(168000);
    if(fabsf(m3_yaw_delta(before,head->mesh.orbit.yaw)-20.f*scale)>.002f)return 0;
    scene_touch_clock(170000,false);
    model_check_pointer(ptr,x+dir*16,y,false);
    if(scene_touch_pending() || fabsf(m3_yaw_delta(before,head->mesh.orbit.yaw)-16.f*scale)>.002f)return 0;
    scene_touch_clock(0,false);
    puts("MODEL_TOUCH_TIMING_PASS fractional drag, exact release");
    puts("MODEL_FOLLOW_PASS coalesced reports, bounded correction, reversal and settle");
    lv_indev_delete(ptr);
    const float after = head->mesh.orbit.yaw;
    if(live){
        if(!model_check_frame(display,1) || !model_check_frame(display,2) || after!=head->mesh.orbit.yaw)return 0;
        unsigned hits=head->mesh.hits;
        models_frame();
        if(head->mesh.hits!=hits+1)return 0;
    }
    if(getenv("HMI_MODEL_CAMERA_CHECK") && !model_check_camera(display,(lv_point_t){x,y}))return 0;
    models_frame();
    lv_refr_now(display);
    printf("MODEL_INPUT x=%d y=%d before=%.3f tapped=%.3f dragged=%.3f\n",x,y,before,tapped,after);
    return before==tapped && isfinite(after) && after!=before && glGetError()==GL_NO_ERROR;
}
