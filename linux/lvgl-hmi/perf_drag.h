#pragma once
#include <stdint.h>
#include <stdbool.h>

/* Negotiated in the otherwise unused FPS word of PERF_START. Keep the
 * fixed packet size and bit zero (continuous demand) for existing peers. */
enum {
    PERF_DRAG_V1=0x54443401, PERF_DRAG=2, PERF_POSE=4, PERF_REDRAW=8,
    PERF_DRAG_START=16, PERF_DRAG_HISTORY=128
};
typedef struct {
    uint64_t source, pending_source;
    unsigned moves, draws, pending_flags;
    float yaw, pitch;
    bool tracking;
} perf_drag_t;

static inline void perf_drag_input(perf_drag_t *d,uint64_t source,bool move)
{
    /* Never clear an already submitted frame awaiting its flip callback. */
    if(!move || source<d->source || source-d->source>50000){
        d->tracking=false;
        d->moves=0;
    }
    d->source=move?source:0;
    if(move && d->moves<255)d->moves++;
}

static inline void perf_drag_submit(perf_drag_t *d,uint64_t frame,bool dragging,
                                    float yaw,float pitch,unsigned draws)
{
    d->pending_flags=0;
    d->pending_source=0;
    if(!dragging || !d->source || (!d->moves && frame>d->source+50000)){
        perf_drag_input(d,0,false);
        return;
    }
    unsigned flags=PERF_DRAG|(d->moves<<8);
    if(!d->tracking)flags|=PERF_DRAG_START;
    else {
        float delta=yaw-d->yaw;
        if(pitch!=d->pitch || (delta!=0 && delta!=360 && delta!=-360))flags|=PERF_POSE;
        if(draws!=d->draws)flags|=PERF_REDRAW;
    }
    d->tracking=true;
    d->yaw=yaw; d->pitch=pitch; d->draws=draws;
    d->pending_flags=flags;
    d->pending_source=d->source;
    d->moves=0;
}

static inline uint32_t perf_drag_flip(perf_drag_t *d,uint64_t flip)
{
    uint32_t flags=d->pending_flags;
    if(d->pending_source && flip>d->pending_source){
        uint64_t age=flip-d->pending_source;
        flags|=(uint32_t)(age>65535?65535:age)<<16;
    }
    d->pending_source=0;
    d->pending_flags=0;
    return flags;
}

/* A short ring for the local overlay. Only count presented intervals within
 * a continuous drag, using the same 1 s window as the gateway. */
typedef struct {
    struct { uint32_t us; bool changed; } frames[PERF_DRAG_HISTORY];
    unsigned first,count,changes;
} perf_drag_window_t;

static inline void perf_drag_record(perf_drag_window_t *w,uint32_t us,uint32_t flags)
{
    if(!(flags&PERF_DRAG) || (flags&PERF_DRAG_START)){
        w->count=w->first=w->changes=0;
        if(!(flags&PERF_DRAG))return;
    }
    while(w->count && (w->count==PERF_DRAG_HISTORY || us-w->frames[w->first].us>1000000)){
        w->first=(w->first+1)%PERF_DRAG_HISTORY;
        if(--w->count)w->changes-=w->frames[w->first].changed;
    }
    unsigned i=(w->first+w->count)%PERF_DRAG_HISTORY;
    w->frames[i].us=us;
    w->frames[i].changed=w->count && (flags&PERF_POSE);
    w->changes+=w->frames[i].changed;
    w->count++;
}
