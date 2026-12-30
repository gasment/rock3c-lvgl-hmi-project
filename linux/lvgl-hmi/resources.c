/* One immutable scene per process. Only the UI thread owns LVGL objects,
 * descriptors and cache entries. Workers receive copies of immutable keys. */
#define _GNU_SOURCE
#include "style_motion.h"
#include "resources.h"
#include "image_tint.h"
#include "gpu_prepare.h"
#include "src/misc/cache/instance/lv_image_cache.h"
#include <fcntl.h>
#include <math.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/eventfd.h>
#include <sys/mman.h>
#include <sys/stat.h>
#include <unistd.h>
#include "vector.h"
#include "movie.inc"

typedef struct {
    char id[97], hash[65], fallback[389], path[4096];
    bool font, model;
    unsigned movie_bytes,width,height;
    bool vector;
    unsigned frames,layers,alpha_bytes;
} asset_t;
typedef struct {
    asset_t *asset;
    int w, h, fit, pos;
} image_key_t;
typedef struct entry {
    movie_t movie;
    image_key_t key;
    lv_image_dsc_t img;
    unsigned refs;
    uint64_t stamp;
    struct entry *next;
} entry_t;
typedef struct job {
    image_key_t key;
    unsigned char *data;
    struct job *next;
} job_t;
typedef struct slot {
    player_t player;
    player_t *outgoing;
    int shown_w,shown_h,shown_fit,shown_pos,old_fit,old_pos;
    lv_obj_t *obj;
    image_key_t wanted;
    entry_t *shown,*previous;
    sm_job_t fade;
    unsigned duration,start,progress,initial;
    bool painted,fade_events,queued,image_loop;
    asset_t *font;
    int size, weight;
    unsigned auto_size;
    bool part;
    struct slot *next;
} slot_t;

static asset_t assets[256];
static uint32_t total;
static int wake = -1;
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t start = PTHREAD_COND_INITIALIZER;
static job_t *todo, *done;
static image_key_t running[2];
static entry_t *cache;
static slot_t *slots;
static uint64_t epoch;
static size_t bytes, reserved;
static unsigned outstanding;
static bool changed;
#define BUDGET (64u << 20)
static bool animated(asset_t *a){return a->movie_bytes||a->layers;}
static size_t cost(image_key_t k) {
    asset_t *a=k.asset;
    if(a->vector)return vector_plan(a->width,a->height,a->frames,a->layers,a->alpha_bytes,k.w,k.h,k.fit,k.pos).bytes;
    return a->movie_bytes?a->movie_bytes:(size_t)k.w*k.h*4;
}
#include "vector_worker.inc"
static bool same(image_key_t a, image_key_t b) {
    return a.asset == b.asset && ((a.asset&&a.asset->movie_bytes)||(a.w == b.w && a.h == b.h && a.fit == b.fit && a.pos == b.pos));
}
static asset_t *find(const char *id, bool font) {
    for (unsigned i = 0; id && i < total; i++)
        if (!assets[i].model && assets[i].font == font && !strcmp(id, assets[i].id))
            return assets + i;
    return NULL;
}

/* Scale and crop into one LVGL background. Interpolate premultiplied samples
 * and convert back to straight BGRA, including transparent padding. */
static unsigned char *prepare(image_key_t k) {
    int fd = open(k.asset->path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW);
    struct stat st;
    if (fd < 0)
        return NULL;
    if(k.asset->vector)return render_vector(fd,k);
    if(k.asset->movie_bytes){
        size_t left=cost(k);
        unsigned char *data=malloc(left);
        while(data&&left){
            ssize_t n=read(fd,data+cost(k)-left,left);
            if(n<=0){free(data);data=NULL;break;}
            left-=(size_t)n;
        }
        close(fd);return data;
    }
    if (fstat(fd, &st) || st.st_size < 12 || st.st_size > (32 << 20) + 8) {
        close(fd);
        return NULL;
    }
    uint32_t *raw = mmap(NULL, st.st_size, PROT_READ, MAP_PRIVATE, fd, 0);
    close(fd);
    if (raw == MAP_FAILED)
        return NULL;
    int w = raw[0], h = raw[1];
    unsigned char *out = NULL;
    if (w < 1 || h < 1 || w > 8192 || h > 8192 || st.st_size != 8 + w * h * 4)
        goto end;
    out = calloc(1, cost(k));
    if (!out)
        goto end;
    const unsigned char *pixels = (const unsigned char *)(raw + 2);
    if (w == k.w && h == k.h) {
        memcpy(out, pixels, cost(k));
        goto end;
    }
    double sx = (double)k.w / w, sy = (double)k.h / h;
    if (k.fit != 2) {
        double scale = k.fit == 1 ? fmax(sx, sy) : fmin(sx, sy);
        sx = sy = k.fit == 3 ? 1 : k.fit == 4 ? fmin(1, scale) : scale;
    }
    double left = (k.w - sx * w) * (k.pos / 101) / 100.0, top = (k.h - sy * h) * (k.pos % 101) / 100.0;
    for (int y = 0; y < k.h; y++) {
        double v = (y + .5 - top) / sy;
        if (v < 0 || v >= h)
            continue;
        v = fmax(0, v - .5);
        int y0 = v, y1 = y0 + 1 < h ? y0 + 1 : y0;
        float fy = v - y0;
        for (int x = 0; x < k.w; x++) {
            double u = (x + .5 - left) / sx;
            if (u < 0 || u >= w)
                continue;
            u = fmax(0, u - .5);
            int x0 = u, x1 = x0 + 1 < w ? x0 + 1 : x0;
            float fx = u - x0;
            float weights[] = {(1 - fy) * (1 - fx), (1 - fy) * fx, fy * (1 - fx), fy * fx};
            int off[] = {y0 * w + x0, y0 * w + x1, y1 * w + x0, y1 * w + x1};
            float a = 0, c[3] = {0};
            for (int j = 0; j < 4; j++) {
                const unsigned char *p = pixels + off[j] * 4;
                float alpha = weights[j] * p[3];
                a += alpha;
                for (int i = 0; i < 3; i++)
                    c[i] += p[i] * alpha;
            }
            unsigned char *d = out + 4 * (y * k.w + x);
            d[3] = (unsigned char)(a + .5f);
            if (a > 0)
                for (int i = 0; i < 3; i++)
                    d[i] = (unsigned char)(c[i] / a + .5f);
        }
    }
end:
    munmap(raw, st.st_size);
    return out;
}
static void *worker(void *arg) {
    unsigned idx = (uintptr_t)arg;
    for (;;) {
        pthread_mutex_lock(&lock);
        while (!todo)
            pthread_cond_wait(&start, &lock);
        job_t *job = todo;
        todo = job->next;
        running[idx] = job->key;
        pthread_mutex_unlock(&lock);
        job->data = prepare(job->key);
        pthread_mutex_lock(&lock);
        running[idx] = (image_key_t){0};
        job->next = done;
        done = job;
        pthread_mutex_unlock(&lock);
        eventfd_write(wake, 1);
    }
    return NULL;
}
static bool read_string(char *dest, size_t cap) {
    uint32_t n;
    if (fread(&n, 4, 1, stdin) != 1 || n >= cap || fread(dest, 1, n, stdin) != n || memchr(dest, 0, n))
        return false;
    dest[n] = 0;
    return true;
}
const char *resource_model_path(const char *id) {
    for (unsigned i=0; i<total; i++)
        if (assets[i].model && !strcmp(id,assets[i].id)) return assets[i].path;
    return NULL;
}
bool resources_load(uint32_t count) {
    const char *base = getenv("HMI_RESOURCE_CACHE");
    if (!base || base[0] != '/' || !count || count > 256)
        return false;
    bool images = false;
    for (unsigned i = 0; i < count; i++) {
        asset_t *a = assets + i;
        char kind[16];
        if (!read_string(a->id, sizeof a->id) || !read_string(a->hash, sizeof a->hash) ||
            !read_string(kind, sizeof kind) || !read_string(a->fallback, sizeof a->fallback) ||
            strlen(a->hash) != 64 || strspn(a->hash, "0123456789abcdef") != 64 ||
            snprintf(a->path, sizeof a->path, "%s/%s", base, a->hash) >= (int)sizeof a->path)
            return false;
        a->model = !strcmp(kind, "model_3d");
        if (a->model) continue;
        a->font = !strcmp(kind, "font");
        if (!a->font) {
            if(!strcmp(kind,"movie")){
                if(sscanf(a->fallback,"%u,%u,%u",&a->movie_bytes,&a->width,&a->height)<1)return false;
                if(a->movie_bytes<36||a->movie_bytes>BUDGET)return false;
            }else if(!strcmp(kind,"svg")){
                a->vector=true;
                a->alpha_bytes=0;
                if(sscanf(a->fallback,"%u,%u,%u,%u,%u",&a->width,&a->height,&a->frames,&a->layers,&a->alpha_bytes)<4||
                   (a->alpha_bytes&&a->alpha_bytes!=movie_alpha_bytes(a->frames,a->layers))||
                   !a->width||!a->height||a->frames>3600||a->layers>32||(!a->frames!=!a->layers))return false;
            }else if (strcmp(kind, "image"))
                return false;
            else if(*a->fallback && sscanf(a->fallback,"%u,%u",&a->width,&a->height)!=2)return false;
            if(a->width>8192||a->height>8192)return false;
            images = true;
        }
    }
    total = count;
    if (!images)
        return true;
    wake = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
    if (wake < 0)
        return false;
    for (uintptr_t i = 0; i < 2; i++) {
        pthread_t thread;
        if (pthread_create(&thread, NULL, worker, (void *)i))
            return false;
        pthread_detach(thread);
    }
    return true;
}
int resources_fd(void) { return wake; }
static unsigned movie_draws,movie_updates;
#include "src/misc/lv_area_private.h"
#include "movie_mix.inc"

static void draw_movie(lv_event_t *ev){
    slot_t *s=lv_event_get_user_data(ev);
    if(!s->player.movie&&!s->outgoing)return;
    lv_area_t box;
    lv_obj_get_coords(s->obj,&box);
    draw_playback(s,lv_event_get_layer(ev),&box,lv_obj_get_style_image_opa(s->obj,LV_PART_MAIN),0,255);
}
static void set_picture(slot_t *s){
    if(s->part)return;
    const void *src=s->shown&&!s->player.movie&&!s->outgoing?&s->shown->img:NULL;
    if(lv_obj_check_type(s->obj,&lv_image_class))lv_image_set_src(s->obj,src);
    else lv_obj_set_style_bg_image_src(s->obj,src,0);
}
static void fade_end(slot_t *s){
    sm_stop(&s->fade);
    if(s->outgoing){
        free(s->outgoing->transforms);
        free(s->outgoing);
        s->outgoing=NULL;
    }
    if(s->previous){
        s->previous->refs--;
        s->previous->stamp=++epoch;
        s->previous=NULL;
    }
    if(s->queued){
        s->queued=false;
        changed=true;
        if(wake>=0)eventfd_write(wake,1);
    }
}
static bool fade_step(sm_job_t *j,uint32_t now){
    slot_t *s=(slot_t *)((char *)j - offsetof(slot_t,fade));
    unsigned t=sm_progress(s->duration,now-s->start);
    s->progress=sm_lerp(s->initial,256,t);
    if(s->player.has_box)lv_obj_invalidate_area(s->obj,&s->player.box);
    else lv_obj_invalidate(s->obj);
    if(t==256||s->player.part_hidden||!sm_visible(s->obj)){
        bool restore=s->outgoing&&!s->player.movie;
        fade_end(s);
        if(restore)set_picture(s);
        return false;
    }
    return true;
}
static void fade_draw(slot_t *s,lv_draw_image_dsc_t *d){
    s->painted=true;
    if(!s->previous||s->outgoing||s->player.movie)return;
    d->base.id1=0x534d4958u;
    d->base.id2=s->progress;
    d->base.user_data=&s->previous->img;
}
static void fade_event(lv_event_t *ev){
    slot_t *s=lv_event_get_user_data(ev);
    if(lv_event_get_code(ev)==LV_EVENT_DELETE){resource_part_destroy(s);return;}
    lv_draw_image_dsc_t *d=lv_draw_task_get_image_dsc(lv_event_get_draw_task(ev));
    if(d&&s->shown&&d->src==&s->shown->img)fade_draw(s,d);
}
static void attach(slot_t *s, entry_t *e) {
    if (s->shown == e)
        return;
    player_t *p=&s->player;
    bool blend=s->duration&&s->painted&&e&&s->shown&&e->key.asset!=s->shown->key.asset
        &&s->shown_w==s->wanted.w&&s->shown_h==s->wanted.h
        &&!p->part_hidden&&sm_visible(s->obj);
    if(blend&&s->previous&&s->previous!=e){
        s->queued=true;
        return;
    }
    bool reverse=blend&&s->previous==e;
    bool resize=e&&s->shown&&p->movie&&s->shown->key.asset==e->key.asset;
    movie_t *movie=e&&animated(e->key.asset)?&e->movie:NULL;
    player_t *resume=reverse?s->outgoing:NULL;
    float (*transforms)[10]=NULL;
    if(movie&&!resume){
        transforms=calloc(LV_MAX(1u,movie->layers),sizeof *transforms);
        if(!transforms)return; // Never discard the visible image on allocation failure.
    }
    player_t *old=NULL;
    if(blend&&p->movie){
        old=malloc(sizeof *old);
        if(!old)blend=false;
        else {
            *old=*p;
            p->transforms=NULL;
        }
    }
    if(resume)s->outgoing=NULL;
    s->initial=blend&&reverse?256-s->progress:0;
    fade_end(s);
    if(blend){
        s->previous=s->shown;
        s->previous->refs++;
        s->outgoing=old;
        s->old_fit=s->shown_fit;
        s->old_pos=s->shown_pos;
        s->start=lv_tick_get();
        s->progress=s->initial;
        sm_start(&s->fade);
    }else s->painted=false;
    free(p->transforms);
    p->movie=movie;
    p->transforms=transforms;
    if(resume){
        // Resume the existing clock, keeping this slot's current controls and geometry.
        p->frame=resume->frame;
        p->time=resume->time;
        p->tick=resume->tick;
        p->finished=resume->finished;
        p->playing=resume->playing;
        p->transforms=resume->transforms;
        free(resume);
    }else if(movie&&!resize){
        p->playing=p->requested;
        movie_reset(p,lv_tick_get());
    }
    if(movie&&!s->part&&!p->registered){
        lv_obj_add_event_cb(s->obj,draw_movie,LV_EVENT_DRAW_MAIN,s);
        p->registered=true;
    }
    s->shown_fit=s->wanted.fit;
    s->shown_pos=s->wanted.pos;
    s->shown_w=s->wanted.w;
    s->shown_h=s->wanted.h;
    if(p->has_box)lv_obj_invalidate_area(s->obj,&p->box);
    else lv_obj_invalidate(s->obj);
    if (s->shown) {
        s->shown->refs--;
        s->shown->stamp = ++epoch;
    }
    s->shown = e;
    set_picture(s);
    if(s->image_loop)sm_image_available(s->obj,e!=NULL);
    if (e) {
        e->refs++;
        e->stamp = ++epoch;
    }
}
static void resized(lv_event_t *ev) {
    slot_t *s = lv_event_get_user_data(ev);
    s->wanted.w = lv_obj_get_width(s->obj);
    s->wanted.h = lv_obj_get_height(s->obj);
    changed = true;
    if (wake >= 0)
        eventfd_write(wake, 1);
}
static slot_t *new_slot(lv_obj_t *o,bool part) {
    slot_t *s = calloc(1, sizeof *s);
    if (!s)
        return NULL;
    s->obj = o;
    movie_init(&s->player);
    s->size = 16;
    s->weight = 400;
    s->wanted.pos = 5100;
    s->next = slots;
    slots = s;
    s->part=part;
    if(!part)lv_obj_add_event_cb(o, resized, LV_EVENT_SIZE_CHANGED, s);
    return s;
}
static slot_t *slot(lv_obj_t *o) {
    for (slot_t *s = slots; s; s = s->next)
        if (!s->part && s->obj == o) return s;
    return new_slot(o,false);
}
bool resource_image_loop(lv_obj_t *o,lv_style_selector_t selector,unsigned code){
    slot_t *s=slot(o);
    if(!s||!sm_image_loop_watch(o,selector,code))return false;
    s->image_loop=true;
    sm_image_available(o,s->shown!=NULL);
    return true;
}
bool resource_transition(lv_obj_t *o,slot_t *part,unsigned timing){
    slot_t *s=part?part:slot(o);
    if(!s)return false;
    if(!timing&&s->previous){
        fade_end(s);
        set_picture(s);
        lv_obj_invalidate(o);
    }
    s->duration=timing;
    s->fade.obj=o;
    s->fade.step=fade_step;
    if(!part&&!s->fade_events&&timing){
        s->fade_events=true;
        lv_obj_set_send_draw_task_events(o,true);
        lv_obj_add_event_cb(o,fade_event,LV_EVENT_DRAW_TASK_ADDED,s);
        lv_obj_add_event_cb(o,fade_event,LV_EVENT_DELETE,s);
    }
    return true;
}
resource_part_t *resource_part_create(lv_obj_t *o,int w,int h,int fit){
    slot_t *s=new_slot(o,true);
    if(s)s->wanted=(image_key_t){NULL,w,h,fit,5100};
    return s;
}
void resource_part_destroy(slot_t *s){
    if(!s)return;
    fade_end(s);
    slot_t **link=&slots;
    while(*link&&*link!=s)link=&(*link)->next;
    if(*link)*link=s->next;
    if(s->shown){s->shown->refs--;s->shown->stamp=++epoch;}
    free(s->player.transforms);
    free(s);
}
void resource_part_hidden(slot_t *s,bool hidden){
    if(hidden){s->painted=false;if(s->previous)fade_end(s);}
    s->player.part_hidden=hidden;
}
void resource_part_draw(slot_t *s,lv_layer_t *layer,const lv_area_t *box,lv_opa_t opacity,int32_t tint,unsigned strength){
    s->player.box=*box;
    s->player.has_box=true;
    if(!s->shown)return;
    if(s->player.movie||s->outgoing){
        draw_playback(s,layer,box,opacity,tint,strength);
    }else{
        lv_draw_image_dsc_t d;
        lv_draw_image_dsc_init(&d);
        d.base.obj=s->obj;
        d.src=&s->shown->img;
        d.opa=(lv_obj_get_style_opa_recursive(s->obj,LV_PART_MAIN)*opacity+127)/255;
        if(s->shown->img.header.flags & HMI_STATIC_SVG) hmi_tint_image(&d,tint);
        if(d.recolor_opa)d.recolor_opa=strength;
        fade_draw(s,&d);
        lv_draw_image(layer,&d,box);
    }
}
static bool space(size_t need) {
    while (bytes + reserved + need > BUDGET) {
        entry_t **old = NULL;
        for (entry_t **e = &cache; *e; e = &(*e)->next)
            if (!(*e)->refs && (!old || (*e)->stamp < (*old)->stamp))
                old = e;
        if (!old)
            return false;
        entry_t *e = *old;
        *old = e->next;
        bytes -= cost(e->key);
        if(animated(e->key.asset))movie_destroy(&e->movie);
        else lv_image_cache_drop(&e->img);
        free((void *)e->img.data);
        free(e);
    }
    return true;
}
static void request(slot_t *s) {
    image_key_t k = s->wanted;
    if (!k.asset || k.w <= 0 || k.h <= 0 || k.w > 8192 || k.h > 8192)
        return;
    if (s->shown && same(s->shown->key, k)){
        s->shown_w=k.w;s->shown_h=k.h;
        s->shown_fit=k.fit;s->shown_pos=k.pos;
        return;
    }
    // Don't reserve memory for a third image until the oldest one is released.
    if(s->previous&&s->previous->key.asset!=k.asset&&s->shown_w==k.w&&s->shown_h==k.h){
        s->queued=true;
        return;
    }
    size_t need=cost(k);
    if(!need||need>BUDGET){
        fprintf(stderr,"RESOURCE_BUDGET id=%s size=%dx%d bytes=%zu\n",k.asset->id,k.w,k.h,need);
        return;
    }
    for (entry_t *e = cache; e; e = e->next)
        if (same(e->key, k)) {
            attach(s, e);
            return;
        }
    if (outstanding >= 8)
        return;
    pthread_mutex_lock(&lock);
    bool exists = same(k, running[0]) || same(k, running[1]);
    for (job_t *j = todo; j; j = j->next)
        exists |= same(j->key, k);
    for (job_t *j = done; j; j = j->next)
        exists |= same(j->key, k);
    if (!exists && !space(need)) {
        if (!outstanding)
            fprintf(stderr, "RESOURCE_BUDGET id=%s bytes=%zu\n", k.asset->id, cost(k));
    } else if (!exists) {
        job_t *j = calloc(1, sizeof *j);
        if (j) {
            j->key = k;
            j->next = todo;
            todo = j;
            reserved += need;
            outstanding++;
            pthread_cond_signal(&start);
        }
    }
    pthread_mutex_unlock(&lock);
}
void resources_commit(void) {
    if (wake < 0)
        return;
    eventfd_t n;
    if (eventfd_read(wake, &n) && !changed)
        return;
    changed = false;
    pthread_mutex_lock(&lock);
    job_t *j = done;
    done = NULL;
    pthread_mutex_unlock(&lock);
    while (j) {
        job_t *next = j->next;
        image_key_t k = j->key;
        reserved -= cost(k);
        outstanding--;
        entry_t *e = j->data ? calloc(1, sizeof *e) : NULL;
        if(e&&animated(k.asset)&&!movie_parse(&e->movie,(uint32_t*)j->data,cost(k))){free(e);e=NULL;}
        if (e) {
            e->key = k;
            e->stamp = ++epoch;
            e->img.data = j->data;
            e->img.data_size = cost(k);
            e->img.header = (lv_image_header_t){.magic = LV_IMAGE_HEADER_MAGIC,
                                                .flags = LV_IMAGE_FLAGS_USER1 | (k.asset->vector && !animated(k.asset) ? HMI_STATIC_SVG : 0),
                                                .cf = LV_COLOR_FORMAT_ARGB8888,
                                                .w = k.w,
                                                .h = k.h,
                                                .stride = k.w * 4};
            e->next = cache;
            cache = e;
            bytes += cost(k);
            printf("RESOURCE_READY id=%s size=%dx%d bytes=%zu\n", k.asset->id, k.w, k.h, bytes);
        } else {
            free(j->data);
            fprintf(stderr, "RESOURCE_FAILED id=%s\n", k.asset->id);
            for (slot_t *s = slots; s; s = s->next)
                if (same(s->wanted, k))
                    s->wanted.asset = NULL;
        }
        free(j);
        j = next;
    }
    for (slot_t *s = slots; s; s = s->next)
        request(s);
}
uint32_t resources_tick(uint32_t now){
    uint32_t delay=UINT32_MAX;
    for(slot_t *s=slots;s;s=s->next){
        if(!s->player.movie&&!s->outgoing)continue;
        for(player_t *p=&s->player;p;p=p==&s->player?s->outgoing:NULL){
            if(!p->movie)continue;
            uint32_t before=p->frame;
            uint32_t next=movie_tick(p,s->obj,now);
            if(before!=p->frame)movie_updates++;
            if(next<delay)delay=next;
        }
    }
    return delay;
}
// Only a movie whose current frame lasts one refresh or less requests
// continuous display. Time remaining until its next tick is not its cadence.
bool resources_full_rate(uint32_t period_ns){
    for(slot_t *s=slots;s;s=s->next){
        const player_t *p=&s->player;
        const movie_t *m=p->movie;
        if(!m || !p->playing || !p->enabled || p->hidden || p->part_hidden ||
           m->frames<2 || p->frame>=m->frames || p->rate<=0)continue;
        unsigned ms=m->ends[p->frame]-(p->frame?m->ends[p->frame-1]:0);
        if(ms > ceil(period_ns*p->rate/1000000.0))continue;
        // A route may have hidden an ancestor since the movie tick.
        lv_obj_t *a=s->obj;
        while(a && !lv_obj_is_hidden(a))a=lv_obj_get_parent(a);
        if(!a)return true;
    }
    return false;
}
void resources_report(void){
    unsigned count=0;
    for(slot_t *s=slots;s;s=s->next)count+=(s->player.movie!=NULL)+(s->outgoing!=NULL);
    printf("MOVIE_SUMMARY players=%u frames=%u draws=%u bytes=%zu\n",count,movie_updates,movie_draws,bytes);
}
bool resource_control(lv_obj_t *obj,unsigned op,int n){
    return resource_part_control(slot(obj),op,n);
}
bool resource_part_control(slot_t *s,unsigned op,int n){
    if(!s)return false;
    lv_obj_t *obj=s->obj;
    player_t *p=&s->player;
    if(op>=8&&op<=13&&(!s->wanted.asset||!animated(s->wanted.asset)))return false;
    uint32_t now=lv_tick_get();
    if(op==13&&!p->movie)return false;
    for(;p;p=p==&s->player?s->outgoing:NULL){
        movie_tick(p,obj,now);
        switch(op){
        case 8:if(p->finished)movie_reset(p,now);p->playing=true;break;
        case 9:p->playing=false;break;
        case 10:case 11:movie_reset(p,now);p->playing=op==11;break;
        case 12:if(p->finished)movie_reset(p,now);p->playing=!p->playing;break;
        case 13:p->time=n;p->finished=false;break;
        case 14:p->playing=n!=0;if(n&&p->finished)movie_reset(p,now);break;
        case 15:p->loop=n;break;
        case 16:if(n<0||n>16000)return false;p->rate=n/1000.;break;
        case 17:p->start=n;movie_reset(p,now);break;
        case 18:p->hidden_behavior=n;break;
        case 19:p->enabled=n!=0;break;
        default:return false;
        }
        if((op>=8&&op<=12)||op==14)p->requested=p->playing;
        p->tick=now;
    }
    lv_obj_invalidate(obj);
    return true;
}
#if LV_USE_FREETYPE
#include "src/font/freetype/lv_freetype_private.h"
#include FT_TRUETYPE_TABLES_H
typedef struct {
    asset_t *a;
    int size, weight;
    bool italic;
    lv_font_t *face;
    lv_font_t chain[5];
} font_t;
static font_t fonts[256];
static unsigned nfonts;

// Chromium rounds the two sides of the alphabetic baseline independently.
// FT_Size_Metrics rounds the descender outwards but the total height to the
// nearest pixel. Subtracting those two values biases the baseline upwards.
// Read the active face once, immediately after LVGL selects its size/weight.
// Only the application-owned font copy changes. Bitmap strikes keep their
// native metrics and all sizes continue to share LVGL's glyph cache.
static void font_metrics(lv_font_t *font, int size) {
    const lv_freetype_font_dsc_t *d = font->dsc;
    FT_Face face = d->cache_node->face;
    if (!FT_IS_SCALABLE(face) || !face->units_per_EM || size <= 0 || size > 256)
        return;
    int units = face->units_per_EM;
    int ascent = face->ascender, descent = -face->descender;
    int gap = face->height - ascent - descent;

    // Match Windows Chromium. Fonts opting into USE_TYPO_METRICS already
    // expose their typographic metrics through FreeType. Other SFNT faces
    // use unsigned Win metrics, with no additional hhea line gap.
    const TT_OS2 *os2 = FT_Get_Sfnt_Table(face, ft_sfnt_os2);
    const unsigned use_typo_metrics = 1u << 7;
    if (os2 && os2->version != 0xffff && !(os2->fsSelection & use_typo_metrics) &&
        os2->usWinAscent && os2->usWinAscent + os2->usWinDescent <= 4 * units) {
        ascent = os2->usWinAscent;
        descent = os2->usWinDescent;
        gap = 0;
    }
    if (ascent <= 0 || descent < 0) return;
    int above = (ascent * size + units / 2) / units;
    int below = (descent * size + units / 2) / units;
    int leading = gap > 0 ? (gap * size + units / 2) / units : 0;
    int height = above + below + leading;
    if (above <= 0 || height > 4 * size) return;
    font->line_height = height;
    font->base_line = below + (leading + 1) / 2;
    font->user_data = fonts;  // Tag calibrated resource fonts, including fallback copies.
}
static lv_font_t *font_for(asset_t *a, int size, int weight, bool italic) {
    for (unsigned i = 0; i < nfonts; i++)
        if (fonts[i].a == a && fonts[i].size == size && fonts[i].weight == weight && fonts[i].italic == italic)
            return fonts[i].chain;
    lv_font_t *fallback[4];
    int n = 0;
    if (a && *a->fallback) {
        char ids[389];
        strcpy(ids, a->fallback);
        char *save = NULL;
        for (char *id = strtok_r(ids, ",", &save); id; id = strtok_r(NULL, ",", &save)) {
            asset_t *other = find(id, true);
            if (n >= 4 || !other || *other->fallback || !(fallback[n] = font_for(other, size, weight, italic)))
                return NULL;
            n++;
        }
    }
    if (nfonts >= 256)
        return NULL;
    lv_font_info_t info;
    lv_freetype_init_font_info(&info);
    info.name = a ? a->path : "/opt/rock3c-lvgl-hmi/bin/splash.ttf";
    info.size = size;
    info.weight = weight;
    if(italic)info.style |= LV_FREETYPE_FONT_STYLE_ITALIC;
    lv_font_t *face = lv_freetype_font_create_with_info(&info);
    if (!face)
        return NULL;
    font_t *f = &fonts[nfonts++];
    f->a = a;
    f->size = size;
    f->weight = weight;
    f->italic = italic;
    f->face = face;
    f->chain[0] = *face;
    font_metrics(f->chain, size);
    for (int i = 0; i < n; i++) {
        f->chain[i + 1] = *fallback[i];
        f->chain[i].fallback = &f->chain[i + 1];
    }
    return f->chain;
}
#endif
// Half-pixel units preserve fractional CSS leading for odd font sizes.
// Use the natural line box as a minimum to avoid clipping tall faces.
int resource_font_leading_x2(const lv_font_t *font) {
#if LV_USE_FREETYPE
    if (font && font->user_data == fonts) {
        const lv_freetype_font_dsc_t *d = font->dsc;
        return LV_MAX(0, 3 * (int)d->size - 2 * font->line_height);
    }
#else
    (void)font;
#endif
    return 0;
}
// Resolve overrides against the actual inherited face, never mutate its owner.
const lv_font_t *resource_font_variant(const lv_font_t *base,const char *id,int size,int weight) {
    return resource_font_styled(base,id,size,weight,false);
}
const lv_font_t *resource_font_styled(const lv_font_t *base,const char *id,int size,int weight,bool italic) {
#if LV_USE_FREETYPE
    asset_t *a = id ? find(id,true) : NULL;
    if(id && !a) return NULL;
    for(unsigned i=0;i<nfonts;i++) if(fonts[i].chain==base) {
        if(!id) a=fonts[i].a;
        if(!size) size=fonts[i].size;
        if(!weight) weight=fonts[i].weight;
        break;
    }
    return font_for(a,size ? size : 16,weight ? weight : 400,italic);
#else
    (void)base;(void)id;(void)size;(void)weight;(void)italic;
    return NULL;
#endif
}
bool resource_font_size(lv_obj_t *o, int size, uint32_t selector) {
    if (size < 1 || size > 256)
        return false;
    slot_t *s = slot(o);
    if (!s)
        return false;
    if (!selector)
        s->size = size;
#if LV_USE_FREETYPE
    lv_font_t *f = font_for(s->font, size, s->weight, false);
    if (!f)
        return false;
    lv_obj_set_style_text_font(o, f, selector);
    return true;
#else
    return false;
#endif
}
static void intrinsic_size(slot_t *s){
    asset_t *a=s->wanted.asset;
    if(!a)return;
    if(s->auto_size&2)lv_obj_set_width(s->obj,a->width);
    if(s->auto_size&4)lv_obj_set_height(s->obj,a->height);
}
bool resource_auto_size(lv_obj_t *o,unsigned flags){
    slot_t *s=slot(o);
    if(!s)return false;
    s->auto_size=flags;
    intrinsic_size(s);
    return true;
}
bool resource_set(lv_obj_t *o, const char *key, const char *id, int value) {
    slot_t *s = slot(o);
    if (!s)
        return false;
    if (!strcmp(key, "font_weight")) {
        if (value < 1 || value > 1000) return false;
        int prev = s->weight;
        s->weight = value;
        if (resource_font_size(o, s->size, 0)) return true;
        s->weight = prev;
        return false;
    }
    if (!strcmp(key, "font_resource")) {
        asset_t *a = find(id, true);
        if (!a)
            return false;
        asset_t *prev = s->font;
        s->font = a;
        if (resource_font_size(o, s->size, 0))
            return true;
        s->font = prev;
        return false;
    }
    if (!strcmp(key, "image_fit"))
        s->wanted.fit = value;
    else if (!strcmp(key, "image_position"))
        s->wanted.pos = value;
    else return resource_part_source(s,id);
    return resource_part_source(s,NULL);
}
bool resource_part_valid(const char *id){
    return id && (!strcmp(id,"none")||find(id,false));
}
bool resource_part_source(slot_t *s,const char *id){
    if(s->duration&&!sm_visible(s->obj))s->painted=false;
    if (id && !strcmp(id, "none")) {
        s->wanted.asset = NULL;
        attach(s, NULL);
    } else if(id) {
        asset_t *a = find(id, false);
        if (!a)
            return false;
        for (asset_t *p = assets; p < a; p++)
            if (!strcmp(p->hash, a->hash)) {
                a = p;
                break;
            }
        s->wanted.asset = a;
        intrinsic_size(s);
    }
    if(!s->part){
        s->wanted.w = lv_obj_get_width(s->obj);
        s->wanted.h = lv_obj_get_height(s->obj);
    }
    changed = true;
    if (wake >= 0)
        eventfd_write(wake, 1);
    return true;
}

/* Prime only small immutable textures before their first transition. */
void resources_prepare_gpu(void){
#if LV_USE_DRAW_NANOVG
    lv_draw_nanovg_unit_t *u=hmi_prefetch_unit();
    if(!u)return;
    unsigned count=0,budget=4u<<20;
    for(entry_t *e=cache;e && count<LV_NANOVG_IMAGE_CACHE_CNT/2;e=e->next){
        if(!e->refs)continue;
        unsigned n=e->movie.layers?e->movie.layers:1;
        for(unsigned i=0;i<n && count<LV_NANOVG_IMAGE_CACHE_CNT/2;i++){
            const lv_image_dsc_t *img=e->movie.images_n?&e->movie.images[i]:&e->img;
            if(img->data_size>budget || img->data_size>(256u<<10))continue;
            if(lv_cache_get_free_size(u->image_cache,NULL)<LV_NANOVG_IMAGE_CACHE_CNT/4)return;
            lv_nanovg_image_cache_get_handle(u,img,0,NULL);
            lv_nanovg_clean_up(u);
            budget-=img->data_size;
            count++;
        }
    }
#endif
}
