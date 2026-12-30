#pragma once
#include <stdbool.h>
#include <stdint.h>

/* One stream per captured pointer, in a consistent coordinate space. Only
 * consumers painting a drag use this history. Hit tests, gesture recognition
 * and release actions must continue to use the original reports. */
typedef struct {
    uint64_t us;
    int x, y;
} touch_rs_point_t;

typedef struct {
    touch_rs_point_t points[4]; /* newest first, no heap or per-frame allocation */
    unsigned count;
    bool pending;
} touch_resample_t;

static inline void touch_rs_cancel(touch_resample_t *r)
{
    *r = (touch_resample_t){0};
}

static inline void touch_rs_begin(touch_resample_t *r, uint64_t us, int x, int y)
{
    *r = (touch_resample_t){.points = {{us, x, y}}, .count = 1, .pending = true};
}

static inline void touch_rs_push(touch_resample_t *r, uint64_t us, int x, int y)
{
    if (!r->count || us < r->points[0].us) return;
    uint64_t dt = us - r->points[0].us;
    if (dt > 32000) {
        /* Don't interpolate across a hold, startup delay or lost reports. */
        touch_rs_begin(r, us, x, y);
        return;
    }
    if (dt) {
        if (r->count < sizeof r->points / sizeof *r->points) r->count++;
        for (unsigned i = r->count - 1; i; --i) r->points[i] = r->points[i - 1];
    }
    r->points[0] = (touch_rs_point_t){us, x, y};
    r->pending = true;
}

static inline bool touch_rs_pending(const touch_resample_t *r)
{
    return r->pending;
}

/* Predict only while both recent segments agree on this axis. A sudden
 * deceleration limits the estimate to the smaller of the two velocities.
 * Nothing predicted ever enters the next raw sample or velocity calculation. */
static inline float touch_rs_predict(int a, int b, int c, float ab, float bc)
{
    if (!((a > b && b > c) || (a < b && b < c))) return (float)a;
    float u = ((float)a - (float)b) * ab, v = ((float)b - (float)c) * bc;
    float step = u > 0 ? (u < v ? u : v) : (u > v ? u : v);
    return (float)a + (step > 8 ? 8 : step < -8 ? -8 : step);
}

/* Call once at the start of a drawable frame. Input and frame times must
 * use the same monotonic clock. A 6 ms lookback reduces phase jitter without
 * adding a full 60 Hz frame. Return false if no visual sample is due. */
static inline bool touch_rs_sample(touch_resample_t *r, uint64_t frame_us, float *x, float *y)
{
    if (!r->pending) return false;
    const touch_rs_point_t *p = r->points;
    uint64_t target = frame_us < 6000 ? 0 : frame_us - 6000;
    *x = (float)p->x;
    *y = (float)p->y;
    if (target < p->us && r->count > 1) {
        unsigned i = 1;
        while (i + 1 < r->count && target < p[i].us) ++i;
        const touch_rs_point_t *a = &p[i], *b = &p[i - 1];
        float t = target <= a->us ? 0.f : (float)(target - a->us) / (float)(b->us - a->us);
        *x = (float)a->x + ((float)b->x - (float)a->x) * t;
        *y = (float)a->y + ((float)b->y - (float)a->y) * t;
    } else if (target > p->us && frame_us - p->us < 24000 && r->count >= 3) {
        uint64_t ab = p->us - p[1].us, bc = p[1].us - p[2].us;
        if (ab >= 2000 && bc >= 2000) {
            uint64_t dt = target - p->us;
            if (dt > 8000) dt = 8000;
            float u = (float)dt / (float)ab, v = (float)dt / (float)bc;
            *x = touch_rs_predict(p->x, p[1].x, p[2].x, u, v);
            *y = touch_rs_predict(p->y, p[1].y, p[2].y, u, v);
        }
    }
    /* A sample exactly on a moving report may still bridge the next late
     * report. Otherwise only a prediction or interpolation needs to settle. */
    r->pending = *x != (float)p->x || *y != (float)p->y ||
                 (target == p->us && r->count >= 3 &&
                  (p->x != p[1].x || p->y != p[1].y));
    return true;
}

static inline void touch_rs_end(touch_resample_t *r, int x, int y, float *out_x, float *out_y)
{
    touch_rs_cancel(r);
    *out_x = (float)x;
    *out_y = (float)y;
}
