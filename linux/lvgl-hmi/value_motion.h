#pragma once
#include "motion.h"
#include <stdbool.h>

// Intrusive active list, driven by the existing scene clock. A new target
// starts at the last painted position, not the previous destination.
typedef struct value_motion value_motion_t;
struct value_motion {
    value_motion_t **owner,*next;
    int32_t from,to;
    uint32_t start,duration,ease;
    void (*paint)(value_motion_t *,int32_t,bool);
};
static value_motion_t *value_running;
static unsigned value_count;

static void value_stop(value_motion_t *m){
    if(!m->owner)return;
    *m->owner=m->next;
    if(m->next)m->next->owner=m->owner;
    m->owner=NULL;
    value_count--;
}
static void value_start(value_motion_t *m,int32_t from,int32_t to,uint32_t now,uint32_t duration,unsigned ease){
    value_stop(m);
    m->from=from;m->to=to;m->start=now;m->duration=duration;m->ease=ease;
    if(!duration || from==to){
        m->paint(m,to,true);
        return;
    }
    m->next=value_running;
    m->owner=&value_running;
    if(m->next)m->next->owner=&m->next;
    value_running=m;
    value_count++;
}
static void value_tick(uint32_t now){
    for(value_motion_t *m=value_running,*next;m;m=next){
        next=m->next;
        int32_t elapsed=(int32_t)(now-m->start);
        if(elapsed<=0)continue;
        bool end=(uint32_t)elapsed>=m->duration;
        int p=end?256:motion_curve(elapsed*256/(int)m->duration,m->ease);
        if(end)value_stop(m);
        m->paint(m,(int32_t)(m->from+((int64_t)m->to-m->from)*p/256),end);
    }
}
