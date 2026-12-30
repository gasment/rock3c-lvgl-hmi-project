/* Single display thread. One SOCK_SEQPACKET record per batch, little endian
 * uint32_t words on ROCK 3C. See backend/performance.go. Never wait for Go. */
#include <sys/socket.h>
#include "perf_drag.h"

enum { PERF_START=1, PERF_UPDATE, PERF_STOP, PERF_BATCH=32 };
static int perf_fd=-1;
static uint32_t perf_period_ns=16666667;
static struct {
    uint64_t start, end, flush, paint, last_frame;
    uint32_t packet[4+4*PERF_BATCH]; // session, terminal, period_ns, dropped; [time_us, seq, render_us, demand]
    unsigned count, pending_us, fps100, p95, missed, render, interval_us;
    bool pending_demand, demand, synthetic, idle, close, last_demand, stalled, gap;
    bool drag_v1, show_drag;
    perf_drag_t drag;
    perf_drag_window_t drag_window;
    lv_obj_t *label;
} perf;

static void perf_send(unsigned terminal) {
    perf.packet[1]=terminal;
    perf.packet[2]=perf_period_ns;
    size_t bytes=(4+4*perf.count)*sizeof(uint32_t);
    if(send(perf_fd,perf.packet,bytes,MSG_DONTWAIT|MSG_NOSIGNAL)!=(ssize_t)bytes){
        perf.packet[3]+=perf.count;
        if(perf.count)perf.gap=true;
    }
    perf.count=0;
}

static void perf_flip(unsigned seq,uint64_t flip) {
    if(!perf.pending_us)return;
    unsigned render=perf.pending_us;
    perf.pending_us=0;
    if(flip<perf.start || flip>=perf.end)return;
    uint32_t *p=perf.packet+4+4*perf.count++;
    p[0]=(uint32_t)(flip-perf.start);
    p[1]=seq;
    p[2]=render;
    p[3]=perf.pending_demand;
    if(perf.drag_v1){
        p[3]|=perf_drag_flip(&perf.drag,flip);
        perf_drag_record(&perf.drag_window,p[0],p[3]);
    }
    perf.last_demand=perf.pending_demand;
    perf.last_frame=flip;
    if(perf.count==PERF_BATCH)perf_send(0);
}

// Keep the native bitmap and atlas. Give ASCII glyphs a fixed 10 px advance.
static bool perf_glyph(const lv_font_t *font,lv_font_glyph_dsc_t *d,uint32_t c,uint32_t next) {
    (void)font; (void)next;
    const lv_font_t *base=lv_font_get_default();
    if(!base->get_glyph_dsc(base,d,c,0))return false;
    d->ofs_x=(10-(int)d->box_w)/2;
    d->adv_w=10;
    return true;
}

static void perf_label(lv_display_t *display,uint64_t now,bool idle) {
    static lv_font_t mono;
    if(!perf.label){
        mono=*lv_font_get_default();
        mono.get_glyph_dsc=perf_glyph;
        lv_obj_t *o=perf.label=lv_label_create(lv_display_get_layer_sys(display));
        lv_obj_remove_style_all(o);
        lv_obj_set_clickable(o,false);
        lv_obj_set_scrollable(o,false);
        lv_obj_set_click_focusable(o,false);
        lv_obj_set_gesture_bubble(o,false);
        lv_obj_set_event_bubble(o,false);
        lv_obj_set_floating(o,true);
        lv_obj_set_ignore_layout(o,true);
        lv_obj_set_style_bg_color(o,lv_color_black(),0);
        lv_obj_set_style_bg_opa(o,LV_OPA_COVER,0);
        lv_obj_set_style_text_color(o,lv_color_white(),0);
        lv_obj_set_style_text_font(o,&mono,0);
        lv_obj_set_style_text_line_space(o,3,0);
        lv_obj_set_style_pad_all(o,6,0);
        lv_label_set_long_mode(o,LV_LABEL_LONG_MODE_CLIP);
        lv_obj_set_size(o,242,18+3*mono.line_height);
        lv_obj_align(o,LV_ALIGN_TOP_RIGHT,0,0);
    }
    char fps[16]="--",interval[20]="--",text[160],render[24]="--",p95[24]="--";
    if(!perf.gap){
        if(perf.stalled){
            snprintf(fps,sizeof fps,"0.00");
            snprintf(interval,sizeof interval,"%.1f",(now-perf.last_frame)/1000.);
        }else if(idle || !perf.fps100){
            snprintf(fps,sizeof fps,"%.2f",1e9/perf_period_ns);
            snprintf(interval,sizeof interval,"%.2f",perf_period_ns/1e6);
        }else{
            snprintf(fps,sizeof fps,"%.2f",perf.fps100/100.);
            snprintf(interval,sizeof interval,"%.2f",perf.interval_us/1000.);
        }
    }
    if(perf.render)snprintf(render,sizeof render,"%.2f",perf.render/1000.);
    if(perf.p95)snprintf(p95,sizeof p95,"%.2f",perf.p95/1000.);
    char status[16]="IDLE";
    if(perf.gap)snprintf(status,sizeof status,"GAP");
    else if(perf.stalled)snprintf(status,sizeof status,"STALL");
    else if(!idle)snprintf(status,sizeof status,"%us",(unsigned)((perf.end-now+999999)/1000000));
    snprintf(text,sizeof text,"%6s FPS %8s ms\nDRAW %5s  P95 %5s\nMISS %5u  REC %5s",
             fps,interval,render,p95,perf.missed,status);
    const perf_drag_window_t *w=&perf.drag_window;
    bool show=!idle && !perf.gap && !perf.stalled && perf.drag.tracking && w->count>1;
    if(show){
        unsigned last=(w->first+w->count-1)%PERF_DRAG_HISTORY;
        double rate=1e6/(w->frames[last].us-w->frames[w->first].us);
        size_t n=strlen(text);
        snprintf(text+n,sizeof text-n,"\nFLIP %4.1f  3D %4.1f",(w->count-1)*rate,w->changes*rate);
    }
    if(show!=perf.show_drag){
        perf.show_drag=show;
        lv_obj_set_height(perf.label,18+3*mono.line_height+(show?3+mono.line_height:0));
    }
    lv_label_set_text(perf.label,text);
    perf.paint=now+250000;
    perf.idle=idle;
}

// Called even in render-ahead iterations that never enter poll().
static void perf_control(uint64_t now) {
    uint32_t cmd[9];
    for(int i=0;i<8 && perf_fd>=0;i++){
        ssize_t n=recv(perf_fd,cmd,sizeof cmd,MSG_DONTWAIT|MSG_TRUNC);
        if(n<0 && (errno==EAGAIN || errno==EWOULDBLOCK || errno==EINTR))break;
        if(n!=(ssize_t)sizeof cmd){
            close(perf_fd);
            perf_fd=-1;
            perf.close=true;
            break;
        }
        if(cmd[1]==PERF_START && cmd[0] && cmd[4]>=1 && cmd[4]<=600 && !perf.end){
            uint64_t start=cmd[2]|((uint64_t)cmd[3]<<32);
            if(start>now+1000000)continue;
            memset(&perf,0,sizeof perf);
            perf.packet[0]=cmd[0];
            perf.drag_v1=cmd[5]==PERF_DRAG_V1;
            perf.start=start;
            perf.end=start+cmd[4]*1000000ULL;
            perf.flush=now+250000;
            perf_send(0); // acknowledge even on a completely static page
        }else if(perf.end && cmd[0]==perf.packet[0]){
            if(cmd[1]==PERF_STOP)perf.close=true;
            if(cmd[1]==PERF_UPDATE){
                perf.interval_us=cmd[4]; perf.fps100=cmd[5]; perf.p95=cmd[6]; perf.missed=cmd[7]; perf.render=cmd[8];
                perf.gap=!perf.fps100;
            }
        }
    }
    if(!perf.end)return;
    if(perf.close || now>=perf.end){
        if(perf_fd>=0)perf_send(now>=perf.end?1:2);
        if(perf.label)lv_obj_delete(perf.label);
        memset(&perf,0,sizeof perf);
    }else if(now>=perf.flush){
        perf_send(0);
        perf.flush=now+250000;
    }
}

static uint64_t perf_deadline(void) {
    uint64_t due=LV_MIN(perf.end,perf.flush);
    if(!perf.idle && !perf.stalled && perf.last_frame)due=LV_MIN(due,perf.last_frame+500000);
    return (due+999)/1000;
}

// Piggyback on application frames. Only opening, a single idle/stall transition
// and closing may invalidate a quiet display. Exclude those paints from data.
static void perf_before_draw(lv_display_t *display,uint64_t now,bool dirty,bool demand) {
    perf.synthetic=!dirty;
    perf.demand=demand;
    bool quiet=!dirty && (!perf.last_frame || now>=perf.last_frame+500000);
    bool idle=quiet && !perf.last_demand;
    bool stalled=quiet && perf.last_demand;
    if(now<perf.end && (!perf.label || (dirty && (perf.idle || perf.stalled || now>=perf.paint ||
                        (perf.show_drag && !perf.drag.tracking))) ||
                        (quiet && (idle!=perf.idle || stalled!=perf.stalled)))){
        perf.stalled=stalled;
        perf_label(display,now,idle);
    }
}
