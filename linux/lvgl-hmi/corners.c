/* Product-only NanoVG paths. The renderer owns a single GL context. */
#include "corners.h"
#if LV_USE_DRAW_NANOVG
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/eventfd.h>
#include <unistd.h>

static void expand(float r[4], float delta, float w, float h) {
    for (int i = 0; i < 4; i++)
        if (r[i] > 0)
            r[i] = fmaxf(0, r[i] + delta);
    hmi_normalize(r, w, h);
}

/* nvgRoundedRectVarying clamps each corner at half the shorter side. CSS
 * allows a larger isolated corner, so emit already-normalized arcs directly. */
static void path(NVGcontext *vg, float x, float y, float w, float h, const float r[4]) {
    float a = x + w, b = y + h, k = 1.f - 0.5522847498f;
    nvgMoveTo(vg, x, y + r[0]);
    nvgLineTo(vg, x, b - r[3]);
    if (r[3])
        nvgBezierTo(vg, x, b - k * r[3], x + k * r[3], b, x + r[3], b);
    nvgLineTo(vg, a - r[2], b);
    if (r[2])
        nvgBezierTo(vg, a - k * r[2], b, a, b - k * r[2], a, b - r[2]);
    nvgLineTo(vg, a, y + r[1]);
    if (r[1])
        nvgBezierTo(vg, a, y + k * r[1], a - k * r[1], y, a - r[1], y);
    nvgLineTo(vg, x + r[0], y);
    if (r[0])
        nvgBezierTo(vg, x + k * r[0], y, x, y + k * r[0], x, y + r[0]);
    nvgClosePath(vg);
}

bool hmi_corner_path(NVGcontext *vg, lv_obj_t *obj, float x, float y, float w, float h, float inset) {
    float r[4];
    if (w <= 2 * inset || h <= 2 * inset || !hmi_radii(obj, r))
        return false;
    float delta = (w - lv_obj_get_width(obj)) / 2 - inset;
    w -= 2 * inset;
    h -= 2 * inset;
    expand(r, delta, w, h);
    path(vg, x + inset, y + inset, w, h, r);
    return true;
}

/* A8 masks are shared across widgets. Offset, color, opacity and the punched
 * out border box are applied at draw time and never enter the texture key. */
#define CACHE_LIMIT (8u * 1024 * 1024)
#define MAX_MASK (4u * 1024 * 1024)
#define CACHE_SLOTS 128
typedef struct {
    int w, h, pad, blur;
    float r[4];
} shape_t;
typedef struct wait_obj {
    lv_obj_t *obj;
    struct wait_obj *next;
} wait_obj_t;
typedef struct mask {
    shape_t shape;
    int image;
    unsigned char *pixels;
    unsigned long stamp;
    bool pending;
    wait_obj_t *wait;
    struct mask *next;
} mask_t;
static mask_t cache[CACHE_SLOTS];
static unsigned long stamp, hits, misses, blocked, evictions;
static size_t used;
static int wake = -1;
static pthread_t worker;
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t signal_job = PTHREAD_COND_INITIALIZER;
static mask_t *head, *tail, *done;
static bool stopping;

/* Intersection with the left or right edge of a rounded box at a scanline. */
static float cut(float y, float h, float top, float bottom) {
    float r, d;
    if (y < top) {
        r = top;
        d = r - y;
    } else if (h - y < bottom) {
        r = bottom;
        d = r - h + y;
    } else
        return 0;
    return r - sqrtf(fmaxf(0, r * r - d * d));
}

/* Running box sum with transparent pixels beyond the texture. Three
 * separable passes approximate a Gaussian without a radius-dependent loop. */
static void blur_pass(const unsigned char *in, unsigned char *out, int w, int h, int radius) {
    int size = radius * 2 + 1;
    for (int y = 0; y < h; y++) {
        const unsigned char *row = in + y * w;
        unsigned sum = 0;
        for (int i = 0; i < radius && i < w; i++)
            sum += row[i];
        for (int x = 0; x < w; x++) {
            if (x + radius < w)
                sum += row[x + radius];
            out[x * h + y] = (sum + radius) / size;
            if (x >= radius)
                sum -= row[x - radius];
        }
    }
}

static unsigned char *raster(const shape_t *s) {
    int w = s->w, h = s->h, p = s->pad;
    const float *r = s->r;
    unsigned char *data = calloc((size_t)w, h);
    if (!data)
        return NULL;
    for (int y = p; y < h - p; y++) {
        float pos = y - p + .5f;
        float l = p + cut(pos, h - 2 * p, r[0], r[3]), right = w - p - cut(pos, h - 2 * p, r[1], r[2]);
        int first = (int)l, last = (int)ceilf(right) - 1;
        if (first > last)
            continue;
        unsigned char *row = data + y * w;
        if (last > first)
            memset(row + first, 255, last - first + 1);
        row[first] = (unsigned char)(255 * fmaxf(0, fminf(right, first + 1) - l));
        if (last > first)
            row[last] = (unsigned char)(255 * (right - last));
    }
    if (s->blur > 1) {
        unsigned char *tmp = malloc((size_t)w * h);
        if (!tmp) {
            free(data);
            return NULL;
        }
        for (int i = 0; i < 3; i++) {
            int radius = (s->blur + i) / 3;
            if (radius) {
                blur_pass(data, tmp, w, h, radius);
                blur_pass(tmp, data, h, w, radius);
            }
        }
        free(tmp);
    }
    return data;
}

/* No LVGL, GL or object pointers are touched on the raster worker. */
static void *raster_thread(void *unused) {
    (void)unused;
    pthread_mutex_lock(&lock);
    for (;;) {
        while (!head && !stopping)
            pthread_cond_wait(&signal_job, &lock);
        if (stopping)
            break;
        mask_t *m = head;
        head = m->next;
        if (!head)
            tail = NULL;
        pthread_mutex_unlock(&lock);
        unsigned char *data = raster(&m->shape);
        pthread_mutex_lock(&lock);
        m->pixels = data;
        m->next = done;
        done = m;
        eventfd_write(wake, 1);
    }
    pthread_mutex_unlock(&lock);
    return NULL;
}
static bool enqueue(mask_t *m) {
    if (wake < 0) {
        wake = eventfd(0, EFD_NONBLOCK | EFD_CLOEXEC);
        if (wake < 0)
            return false;
        if (pthread_create(&worker, NULL, raster_thread, NULL)) {
            close(wake);
            wake = -1;
            return false;
        }
    }
    m->pending = true;
    pthread_mutex_lock(&lock);
    if (tail)
        tail->next = m;
    else
        head = m;
    tail = m;
    pthread_cond_signal(&signal_job);
    pthread_mutex_unlock(&lock);
    return true;
}
static void deleted(lv_event_t *e) {
    wait_obj_t *w = lv_event_get_user_data(e);
    w->obj = NULL;
}
static void watch(mask_t *m, lv_obj_t *obj) {
    for (wait_obj_t *w = m->wait; w; w = w->next)
        if (w->obj == obj)
            return;
    wait_obj_t *w = malloc(sizeof *w);
    if (!w)
        return;
    *w = (wait_obj_t){obj, m->wait};
    if (!lv_obj_add_event_cb(obj, deleted, LV_EVENT_DELETE, w)) {
        free(w);
        return;
    }
    m->wait = w;
}
static void release_waiters(mask_t *m, bool refresh) {
    while (m->wait) {
        wait_obj_t *w = m->wait;
        m->wait = w->next;
        if (w->obj) {
            lv_obj_remove_event_cb_with_user_data(w->obj, deleted, w);
            if (refresh)
                lv_obj_invalidate(w->obj);
        }
        free(w);
    }
}
int hmi_corner_fd(void) { return wake; }
void hmi_corner_commit(void) {
    eventfd_t events;
    if (wake < 0 || eventfd_read(wake, &events))
        return;
    pthread_mutex_lock(&lock);
    mask_t *m = done;
    done = NULL;
    pthread_mutex_unlock(&lock);
    while (m) {
        mask_t *next = m->next;
        m->pending = false;
        release_waiters(m, true);
        m = next;
    }
}
static void discard(NVGcontext *vg, mask_t *m) {
    if (m->image > 0)
        nvgDeleteImage(vg, m->image);
    free(m->pixels);
    used -= (size_t)m->shape.w * m->shape.h;
    *m = (mask_t){0};
}
static unsigned long flushed;
static mask_t *lookup(NVGcontext *vg, const shape_t *shape) {
    mask_t *empty = NULL;
    for (unsigned i = 0; i < CACHE_SLOTS; i++) {
        mask_t *m = &cache[i];
        if (!m->stamp) {
            empty = m;
            continue;
        }
        if (!memcmp(&m->shape, shape, sizeof *shape)) {
            m->stamp = ++stamp;
            hits++;
            return m;
        }
    }
    size_t size = (size_t)shape->w * shape->h;
    while (!empty || used + size > CACHE_LIMIT) {
        mask_t *old = NULL;
        for (unsigned i = 0; i < CACHE_SLOTS; i++) {
            mask_t *m = &cache[i];
            if (!m->stamp || m->pending || m->stamp > flushed)
                continue;
            if (!old || old->stamp > m->stamp)
                old = m;
        }
        if (!old)
            return NULL;
        discard(vg, old);
        evictions++;
        empty = old;
    }
    misses++;
    used += size;
    *empty = (mask_t){.shape = *shape, .stamp = ++stamp};
    if (size <= 16384 || !enqueue(empty))
        empty->pixels = raster(shape);
    return empty;
}

bool hmi_corner_shadow(NVGcontext *vg, lv_obj_t *obj, const lv_area_t *area,
                       const lv_draw_box_shadow_dsc_t *d, NVGcolor color) {
    float r[4];
    if (!hmi_radii(obj, r))
        return false;
    int w = lv_area_get_width(area), h = lv_area_get_height(area);
    int sw = w + 2 * d->spread, sh = h + 2 * d->spread;
    if (sw <= 0 || sh <= 0)
        return true;
    int pad = d->width + 1;
    shape_t s = {sw + 2 * pad, sh + 2 * pad, pad, d->width, {0}};
    memcpy(s.r, r, sizeof r);
    expand(s.r, d->spread, sw, sh);
    mask_t *m = NULL;
    if (s.w <= 4096 && s.h <= 4096 && (size_t)s.w * s.h <= MAX_MASK)
        m = lookup(vg, &s);
    if (m && m->pending) {
        watch(m, obj);
        return true;
    }
    if (m && !m->image && m->pixels) {
        m->image = nvgCreateImage(vg, s.w, s.h, 0, NVG_TEXTURE_ALPHA, m->pixels);
        free(m->pixels);
        m->pixels = NULL;
    }
    if (!m || m->image <= 0) {
        if (!blocked++)
            fprintf(stderr, "CORNER_SHADOW_BUDGET size=%dx%d\n", s.w, s.h);
        return true;
    }
    float x = area->x1, y = area->y1, l = x + d->ofs_x - d->spread - pad, t = y + d->ofs_y - d->spread - pad;
    NVGpaint paint = nvgImagePattern(vg, l, t, s.w, s.h, 0, m->image, 1);
    paint.innerColor = paint.outerColor = color;
    /* The outer path contains the complete hole even for negative spread
     * or large offsets. Transparent padding prevents texture edge bleeding. */
    float left = fminf(l, x - 1), top = fminf(t, y - 1);
    nvgBeginPath(vg);
    nvgRect(vg, left, top, fmaxf(l + s.w, x + w + 1) - left, fmaxf(t + s.h, y + h + 1) - top);
    path(vg, x, y, w, h, r);
    nvgPathWinding(vg, NVG_HOLE);
    nvgFillPaint(vg, paint);
    nvgFill(vg);
    return true;
}
void hmi_corner_flush(NVGcontext *vg, bool destroy) {
    flushed = stamp;
    if (!destroy)
        return;
    if (wake >= 0) {
        pthread_mutex_lock(&lock);
        stopping = true;
        pthread_cond_signal(&signal_job);
        pthread_mutex_unlock(&lock);
        pthread_join(worker, NULL);
        close(wake);
        wake = -1;
        head = tail = done = NULL;
        stopping = false;
    }
    for (unsigned i = 0; i < CACHE_SLOTS; i++) {
        release_waiters(&cache[i], false);
        discard(vg, &cache[i]);
    }
}
void hmi_corner_report(void) {
    if (misses || blocked)
        printf("CORNER_SUMMARY hits=%lu misses=%lu blocked=%lu bytes=%zu evictions=%lu\n", hits, misses, blocked, used, evictions);
}
#endif
