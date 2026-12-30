#pragma once

#include "orbit.h"
#include "../motion.h"

/* One per widget. Waiting contributes a single deadline to the host poll(),
 * not an active frame timer. Input always starts from the last visible pose. */
typedef struct {
    m3_orbit_t home, from, to;
    uint32_t delay, reset_ms, reset_ease;
    uint32_t start, duration, ease;
    bool automatic, reset_on_hide, waiting, moving;
} m3_camera_motion;

static inline bool m3_custom_view(uint32_t yaw, uint32_t pitch, m3_orbit_t *angle)
{
    if ((int32_t)yaw < -18000 || (int32_t)yaw > 18000 || pitch < 1700 || pitch > 9000) return false;
    *angle = (m3_orbit_t){ (int32_t)yaw / 100.f, pitch / 100.f };
    return true;
}

static inline float m3_yaw_delta(float from, float to)
{
    float d = fmodf(to - from, 360.f);
    return d > 180.f ? d - 360.f : d < -180.f ? d + 360.f : d;
}

static inline bool m3_same_view(m3_orbit_t a, m3_orbit_t b)
{
    return a.pitch == b.pitch && m3_yaw_delta(a.yaw, b.yaw) == 0.f;
}

static inline void m3_stop(m3_camera_motion *m)
{
    m->moving = m->waiting = false;
}

static inline void m3_arm(m3_camera_motion *m, m3_orbit_t view, uint32_t now)
{
    m->moving = false;
    m->waiting = m->automatic && !m3_same_view(view, m->home);
    m->start = now;
}

static inline void m3_target(m3_camera_motion *m, m3_orbit_t *view, m3_orbit_t to,
                             uint32_t duration, uint32_t ease, uint32_t now)
{
    if (!duration || m3_same_view(*view, to)) {
        *view = to;
        m3_arm(m, *view, now);
        return;
    }
    m->waiting = false;
    m->moving = true;
    m->from = *view;
    m->to = to;
    m->duration = duration;
    m->ease = ease;
    m->start = now;
}

/* Sample the same curves as motion_curve, retaining sub-degree precision
 * for long camera arcs. Finish on the exact configured yaw, even at ±180. */
static inline void m3_advance(m3_camera_motion *m, m3_orbit_t *view, uint32_t now)
{
    if (!m->moving) return;
    uint32_t dt = now - m->start;
    if (dt >= m->duration) {
        *view = m->to;
        m3_arm(m, *view, now);
        return;
    }
    float t = (float)dt / m->duration;
    switch (m->ease) {
        case 1: t *= t; break;
        case 2: t *= 2.f - t; break;
        case 3: t = motion_smooth_q16(dt, m->duration) / 65536.f; break;
    }
    view->yaw = m3_yaw_delta(0.f, m->from.yaw + m3_yaw_delta(m->from.yaw, m->to.yaw) * t);
    view->pitch = m->from.pitch + (m->to.pitch - m->from.pitch) * t;
}

static inline uint32_t m3_wait(m3_camera_motion *m, m3_orbit_t *view, uint32_t now)
{
    if (!m->waiting) return UINT32_MAX;
    uint32_t dt = now - m->start;
    if (dt < m->delay) return m->delay - dt;
    m3_target(m, view, m->home, m->reset_ms, m->reset_ease, now);
    return 0;
}