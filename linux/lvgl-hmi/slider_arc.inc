#include "src/core/lv_obj_event_private.h"
// Geometry adapter only. Ownership, values, actions and confirmations stay in Slider.
enum { SL_ROUNDED=128 };
typedef struct {int x,y,r,width;} slider_circle_t;
static slider_circle_t slider_circle(slider_t *s){
    lv_obj_t *o=s->el->obj;
    lv_area_t a;lv_obj_get_coords(o,&a);
    int w=lv_area_get_width(&a),h=lv_area_get_height(&a);
    int r=LV_MAX(0,LV_MIN(w,h)/2);
    return (slider_circle_t){a.x1+w/2,a.y1+h/2,r,LV_MIN(r,s->arc.width)};
}
// lv_arc anchors the inscribed circle at the top left. Reserve the surplus
// on the long axis only when layout changes, never during value ticks.
static void slider_arc_resize(lv_event_t *ev){
    slider_t *s=lv_event_get_user_data(ev);
    lv_obj_t *o=s->el->obj;
    slider_circle_t g=slider_circle(s);
    int left=lv_obj_get_width(o)/2-g.r,top=lv_obj_get_height(o)/2-g.r;
    if(lv_obj_get_style_pad_left(o,0)!=left)lv_obj_set_style_pad_left(o,left,0);
    if(lv_obj_get_style_pad_top(o,0)!=top)lv_obj_set_style_pad_top(o,top,0);
    if(lv_obj_get_style_arc_width(o,0)!=g.width){
        lv_obj_set_style_arc_width(o,g.width,LV_PART_MAIN);
        lv_obj_set_style_arc_width(o,g.width,LV_PART_INDICATOR);
    }
}
static double slider_arc_angle(slider_t *s,int x,int y){
    double a=atan2((double)y,x)*57.29577951308232-s->arc.start;
    return a<-360?a+720:a<0?a+360:a;
}
static bool slider_arc_hit(slider_t *s,lv_point_t pt){
    slider_circle_t g=slider_circle(s);
    if(!g.r)return false;
    int dx=pt.x-g.x,dy=pt.y-g.y;
    double d2=(double)dx*dx+(double)dy*dy;
    int outer=g.r+s->extend,inner=LV_MAX(1,g.r-g.width-s->extend);
    if(d2<(double)inner*inner||d2>(double)outer*outer)return false;
    if(s->arc.sweep==360)return true;
    double a=slider_arc_angle(s,dx,dy);
    if(a<=s->arc.sweep)return true;
    // Include the round end caps and their touch allowance, never the whole gap.
    int end=s->arc.start+(a-s->arc.sweep<360-a?s->arc.sweep:0);
    double radius=g.r-g.width*.5;
    double x=dx-radius*lv_trigo_sin(end+90)/(1<<LV_TRIGO_SHIFT);
    double y=dy-radius*lv_trigo_sin(end)/(1<<LV_TRIGO_SHIFT);
    double cap=s->extend+(s->flags&SL_ROUNDED?g.width*.5:0);
    return x*x+y*y<=cap*cap;
}
static void slider_arc_hit_event(lv_event_t *ev){
    lv_hit_test_info_t *hit=lv_event_get_param(ev);
    hit->res=slider_arc_hit(lv_event_get_user_data(ev),*hit->point);
    lv_event_stop_processing(ev);
}
static void slider_arc_block_edit(lv_event_t *ev){
    // Native key/encoder edits would change the drawing in degrees without
    // applying Slider's fixed-point step, write policy or read-only guard.
    lv_event_stop_processing(ev);
}
static void slider_arc_begin(slider_t *s,lv_point_t p){
    slider_circle_t g=slider_circle(s);
    double a=slider_arc_angle(s,p.x-g.x,p.y-g.y);
    s->arc.last=a;
    if(s->arc.sweep==360 && (a<=1||a>=359)){
        bool high=(int64_t)s->origin*2>(int64_t)s->max+s->min;
        a=high!=!!(s->flags&SL_REVERSE)?360:0;
    }
    s->arc.travel=a;
}
static int32_t slider_arc_value(slider_t *s,lv_point_t pt){
    slider_circle_t g=slider_circle(s);
    double sweep=s->arc.sweep;
    if(pt.x!=g.x||pt.y!=g.y){
        double a=slider_arc_angle(s,pt.x-g.x,pt.y-g.y);
        if(sweep==360){
            // Unwrap consecutive samples before clamping. A stroke past the
            // common endpoint must never send a 100% -> 0% discontinuity.
            double delta=a-s->arc.last;
            if(delta>180)delta-=360;
            if(delta<-180)delta+=360;
            s->arc.travel=LV_CLAMP(0.,s->arc.travel+delta,360.);
        }else s->arc.travel=a;
        s->arc.last=a;
    }
    double v=s->arc.travel;
    if(v>sweep)v=v-sweep<360-v?sweep:0;
    if(s->flags&SL_REVERSE)v=sweep-v;
    return slider_snap(s,s->min+(int32_t)llround((s->max-s->min)*v/sweep));
}
static void slider_arc_anchor(slider_t *s){
    lv_obj_t *o=s->el->obj;
    slider_circle_t g=slider_circle(s);
    int angle=s->arc.start+((s->flags&SL_REVERSE)?lv_arc_get_angle_start(o):lv_arc_get_angle_end(o));
    int half=g.width/2,r=g.r-half;
    int x=g.x+((r*lv_trigo_sin(angle+90))>>LV_TRIGO_SHIFT);
    int y=g.y+((r*lv_trigo_sin(angle))>>LV_TRIGO_SHIFT);
    int up=half,down=half;
    if(!(s->flags&SL_NO_KNOB)){
        x+=(lv_obj_get_style_pad_right(o,LV_PART_KNOB)-lv_obj_get_style_pad_left(o,LV_PART_KNOB))/2;
        up+=lv_obj_get_style_pad_top(o,LV_PART_KNOB);
        down+=lv_obj_get_style_pad_bottom(o,LV_PART_KNOB);
    }
    s->anchor=(lv_point_t){x,y-up};
    s->lower=(lv_point_t){x,y+down};
}
static void slider_arc_setup(slider_t *s,const unsigned colors[]){
    lv_obj_t *o=s->el->obj;
    lv_arc_set_rotation(o,s->arc.start);
    lv_arc_set_bg_angles(o,0,s->arc.sweep);
    lv_arc_set_range(o,0,s->arc.sweep);
    lv_arc_set_mode(o,(s->flags&SL_REVERSE)?LV_ARC_MODE_REVERSE:LV_ARC_MODE_NORMAL);
    lv_arc_set_value(o,0);
    lv_obj_set_adv_hittest(o,true);
    lv_obj_set_scroll_chain(o,!s->writable);
    for(unsigned i=0;i<2;i++){
        lv_part_t part=i?LV_PART_INDICATOR:LV_PART_MAIN;
        lv_obj_set_style_arc_width(o,s->arc.width,part);
        lv_obj_set_style_arc_rounded(o,!!(s->flags&SL_ROUNDED),part);
        lv_obj_set_style_arc_color(o,lv_color_hex(colors[i]),part);
        lv_obj_set_style_arc_opa(o,LV_OPA_COVER,part);
    }
    lv_obj_add_event_cb(o,slider_arc_resize,LV_EVENT_SIZE_CHANGED,s);
    lv_obj_add_event_cb(o,slider_arc_hit_event,LV_EVENT_HIT_TEST|LV_EVENT_PREPROCESS,s);
    lv_obj_add_event_cb(o,slider_arc_block_edit,LV_EVENT_KEY|LV_EVENT_PREPROCESS,s);
    lv_obj_add_event_cb(o,slider_arc_block_edit,LV_EVENT_ROTARY|LV_EVENT_PREPROCESS,s);
}
