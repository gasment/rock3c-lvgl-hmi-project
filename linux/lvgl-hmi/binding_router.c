#define _POSIX_C_SOURCE 200809L
#include "binding_router.h"
#include "style_native.h"
#include "scene.h"
#include <errno.h>
#include <inttypes.h>
#include <pthread.h>
#include <stdio.h>
#include <string.h>
#include <sys/eventfd.h>
#include <time.h>
#include <unistd.h>

// Only the UI thread owns the LVGL objects. A producer publishes the newest
// complete state; an eventfd wakes the same poll loop as touch and KMS.
typedef struct {
    uint32_t value[64], color;
    char text[4097];
    uint64_t at, eval;
    unsigned generation;
} state_t;
static int wake_fd=-1;
static pthread_mutex_t lock=PTHREAD_MUTEX_INITIALIZER;
static state_t latest, applied;
static lv_obj_t *label;
static hmi_style_slot_t label_color;
static unsigned merges, commits, text_changes, color_changes;
typedef struct { uint64_t start, eval, apply, cost, flip; } sample_t;
static sample_t samples[4096], ready, pending;
static unsigned count;

static uint64_t clock_us(clockid_t id){
    struct timespec ts;
    clock_gettime(id,&ts);
    return (uint64_t)ts.tv_sec*1000000 + ts.tv_nsec/1000;
}
static bool exact(void *out, size_t n){
    return fread(out,1,n,stdin)==n;
}
static void *receive(void *unused){
    (void)unused;
    state_t next={0};
    for(;;){
        uint32_t n;
        if(!exact(&n,4) || (label && n>64) || !exact(&next.at,8) || !exact(&next.eval,8)) break;
        if(!label){if(!scene_receive(n))break;}
        else for(uint32_t i=0;i<n;i++){
            uint32_t slot,v;
            if(!exact(&slot,4)||!exact(&v,4)) goto fail;
            if(slot==64){
                if(v>4096 || !exact(next.text,v)) goto fail;
                next.text[v]=0;
            }else if(slot==65) next.color=v;
            else if(slot<64 && slot!=30 && slot!=31 && v<=999) next.value[slot]=v;
            else goto fail;
        }
        if(!n && label) continue;
        next.generation++;
        pthread_mutex_lock(&lock);
        if(!label)scene_publish();
        latest=next;
        pthread_mutex_unlock(&lock);
        if(eventfd_write(wake_fd,1)<0 && errno!=EAGAIN) break;
    }
fail:
    fprintf(stderr,"BINDING_PIPE closed or invalid\n");
    return NULL;
}
int binding_open(lv_obj_t *summary){
    if(!hmi_style_resolve(&label_color,"text_color","default")) return -1;
    label=summary;
    wake_fd=eventfd(0,EFD_NONBLOCK|EFD_CLOEXEC);
    pthread_t thread;
    if(wake_fd<0 || pthread_create(&thread,NULL,receive,NULL)) return -1;
    pthread_detach(thread);
    return wake_fd;
}
bool binding_take(uint32_t values[64]){
    eventfd_t events;
    if(eventfd_read(wake_fd,&events)<0) return false;
    uint64_t start=clock_us(CLOCK_MONOTONIC);
    if(pthread_mutex_trylock(&lock)){
        eventfd_write(wake_fd,1);
        return false;
    }
    state_t next=latest;
    if(!label)scene_swap();
    pthread_mutex_unlock(&lock);
    if(next.generation==applied.generation) return false;
    merges+=next.generation-applied.generation-1;
    if(!label)scene_apply(values);
    if(label && (!commits || strcmp(next.text,applied.text))){
        lv_label_set_text(label,next.text);
        text_changes++;
    }
    if(label && (!commits || next.color!=applied.color)){
        hmi_style_apply(label,&label_color,(int32_t)next.color);
        color_changes++;
    }
    applied=next;
    commits++;
    if(label)memcpy(values,next.value,sizeof(next.value));
    uint64_t real=clock_us(CLOCK_REALTIME),mono=clock_us(CLOCK_MONOTONIC);
    ready=(sample_t){mono-(real-next.at),next.eval,mono,mono-start,0};
    return true;
}
void binding_submit(void){
    pending=ready;
    ready=(sample_t){0};
}
void binding_flip(uint64_t flip){
    if(pending.start && count<4096){
        pending.flip=flip;
        samples[count++]=pending;
    }
    pending=(sample_t){0};
}
void binding_report(void){
    printf("BINDING_SUMMARY commits=%u merges=%u text=%u color=%u presented=%u\n",
        commits,merges,text_changes,color_changes,count);
    for(unsigned i=0;i<count;i++){
        sample_t s=samples[i];
        printf("BINDING_SAMPLE eval_us=%"PRIu64" to_ui_us=%"PRIu64" apply_us=%"PRIu64" to_kms_us=%"PRIu64"\n",
            s.eval,s.apply-s.start,s.cost,s.flip-s.start);
    }
}
