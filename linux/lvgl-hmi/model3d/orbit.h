#pragma once

#include <limits.h>
#include <math.h>
#include "../touch.h"

/* Public angles in degrees, vectors in glTF root space (+Y up).
 * Subtract the pivot before projecting onto right, up, and -eye. */
typedef struct { float yaw, pitch; } m3_orbit_t;
typedef struct {
    float eye[3], right[3], up[3];
    float zoom_x, zoom_y;
} m3_camera_t;

#define M3_RAD_PER_DEG 0.01745329251994329577f

static inline m3_camera_t m3_camera(m3_orbit_t o, float radius, int width, int height)
{
    if (width <= 0 || height <= 0 || !(radius > 0.f) || !isfinite(radius) ||
        !isfinite(o.yaw) || !isfinite(o.pitch)) return (m3_camera_t){0};
    const float yaw = o.yaw * M3_RAD_PER_DEG, pitch = o.pitch * M3_RAD_PER_DEG;
    const float s = sinf(yaw), c = cosf(yaw), t = sinf(pitch), k = cosf(pitch);
    /* The bounding sphere is constant through a complete orbit. Use the
     * shorter side for both axes, preserving meters per pixel on rectangles. */
    const float scale = .96f * (float)(width < height ? width : height) / radius;
    return (m3_camera_t){
        .eye = { s*k, t, c*k },
        .right = { c, 0.f, -s },
        .up = { -s*t, k, -c*t },
        .zoom_x = scale / (float)width,
        .zoom_y = scale / (float)height
    };
}

static inline float m3_opacity(const m3_camera_t *cam, const float outward[3])
{
    /* A zero normal denotes the fixed base. As in the web preview, keep
     * edge-on walls visible in plan view, then fade out the near faces. */
    const float dot = cam->eye[0]*outward[0] + cam->eye[1]*outward[1] +
                      cam->eye[2]*outward[2];
    const float f = (dot - .012f) / .19f;
    if (f <= 0.f) return 1.f;
    if (f >= 1.f) return 0.f;
    return 1.f - f*f*(3.f - 2.f*f);
}

typedef struct {
    touch_contact_t contact;
    m3_orbit_t start;
    int size;
} m3_drag_t;

/* Filter displacement in pixels, before yaw wraps or pitch is clamped.
 * Use the real frame spacing. Never integrate velocity into the next
 * target, or carry residual movement through a direction reversal. */
typedef struct {
    uint64_t frame;
    float x, y, last_x, last_y, dx, dy;
} m3_follow_t;

static inline float m3_follow_axis(float value,float delta,float prior,float shown,float weight)
{
    if(!delta || delta*prior<0.f || delta*(value-shown)<=0.f)return value;
    float residual=(value-shown)*weight;
    if(fabsf(residual)<.05f)return value;
    return value-fmaxf(-2.f,fminf(2.f,residual));
}

static inline bool m3_follow(m3_follow_t *f,uint64_t now,float x,float y)
{
    uint64_t dt=now-f->frame;
    float w=f->frame && dt && dt<=32000 ? 3000.f/(3000.f+(float)dt) : 0.f;
    float dx=x-f->last_x,dy=y-f->last_y;
    float sx=m3_follow_axis(x,dx,f->dx,f->x,w);
    float sy=m3_follow_axis(y,dy,f->dy,f->y,w);
    *f=(m3_follow_t){now,sx,sy,x,y,dx,dy};
    return sx!=x || sy!=y;
}

static inline void m3_cancel(m3_drag_t *d)
{
    *d = (m3_drag_t){0};
}

static inline void m3_begin(m3_drag_t *d, m3_orbit_t o, int x, int y, int width, int height)
{
    m3_cancel(d);
    if (width <= 0 || height <= 0) return;
    d->start = o;
    d->size = width < height ? width : height;
    /* TC_CIRCULAR already permits both axes without a dominant direction.
     * No hold action or timer is armed in the probe. */
    touch_begin(&d->contact, d, TC_CIRCULAR, x, y, 0, 0);
}

/* The physical recognizer and subpixel display samples use the same origin.
 * Never accumulate deltas from a previous, possibly predicted, pose. */
static inline void m3_displace(const m3_drag_t *d, m3_orbit_t *o, float dx, float dy)
{
    const float factor = 1.f / ((float)d->size * M3_RAD_PER_DEG);
    o->yaw = d->start.yaw - 4.1f * dx * factor;
    const float pitch = d->start.pitch + 2.08f * dy * factor;
    o->pitch = fminf(90.f, fmaxf(.295f / M3_RAD_PER_DEG, pitch));
}

static inline touch_result_t m3_move(m3_drag_t *d, m3_orbit_t *o, int x, int y, bool release)
{
    if (d->contact.phase == TC_IDLE) return TC_WAIT;
    const int64_t dx = (int64_t)x - d->contact.x, dy = (int64_t)y - d->contact.y;
    if (dx < -INT_MAX || dx > INT_MAX || dy < -INT_MAX || dy > INT_MAX) {
        m3_cancel(d);
        return TC_CANCEL;
    }
    touch_result_t result = touch_step(&d->contact, x, y, 0, release);
    if (result == TC_START || result == TC_UPDATE || result == TC_END) {
        /* Always measure from the original contact. Dropping intermediate
         * events must not change the final view or turn a drag into a tap. */
        m3_displace(d, o, (float)dx, (float)dy);
    }
    if (release || result == TC_CANCEL) m3_cancel(d);
    return result;
}
