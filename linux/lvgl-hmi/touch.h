#pragma once
#include <stdint.h>
#include <stdbool.h>
#include <stdlib.h>

// One contact, one owner. Unsigned tick deltas deliberately wrap at 2^32.
typedef enum { TC_IDLE, TC_PENDING, TC_DRAG, TC_HELD, TC_NATIVE } touch_phase_t;
typedef enum { TC_CLICK, TC_READONLY, TC_HORIZONTAL, TC_VERTICAL, TC_CIRCULAR } touch_axis_t;
typedef enum { TC_WAIT, TC_TAP, TC_HOLD, TC_START, TC_UPDATE, TC_END, TC_CANCEL } touch_result_t;
typedef struct {
    void *owner;
    touch_phase_t phase;
    touch_axis_t axis;
    uint32_t start, hold_ms, mask, item;
    int32_t x, y;
} touch_contact_t;

static inline void touch_begin(touch_contact_t *c, void *owner, touch_axis_t axis,
                               int32_t x, int32_t y, uint32_t now, uint32_t hold_ms)
{
    *c = (touch_contact_t){.owner=owner, .phase=TC_PENDING, .axis=axis,
                          .x=x, .y=y, .start=now, .hold_ms=hold_ms};
}

static inline uint32_t touch_deadline(const touch_contact_t *c, uint32_t now)
{
    if (c->phase != TC_PENDING || !c->hold_ms) return UINT32_MAX;
    uint32_t elapsed = now - c->start;
    return elapsed >= c->hold_ms ? 0 : c->hold_ms - elapsed;
}

static inline touch_result_t touch_step(touch_contact_t *c, int32_t x, int32_t y,
                                        uint32_t now, bool release)
{
    if (c->phase == TC_IDLE || c->phase == TC_NATIVE) return TC_WAIT;
    if (c->phase == TC_HELD) return release ? TC_CANCEL : TC_WAIT;
    if (c->phase == TC_DRAG) return release ? TC_END : TC_UPDATE;
    int dx = abs(x - c->x), dy = abs(y - c->y);
    if (c->axis == TC_CLICK) {
        if (dx > 12 || dy > 12) return TC_CANCEL;
    } else if (dx >= 8 || dy >= 8) {
        if (c->axis == TC_READONLY || (c->axis == TC_HORIZONTAL && dy >= dx) ||
            (c->axis == TC_VERTICAL && dx >= dy))
            return TC_CANCEL;
        c->phase = TC_DRAG;
        return release ? TC_END : TC_START;
    }
    if (!release) return TC_WAIT;
    return touch_deadline(c, now) == 0 ? TC_HOLD : TC_TAP;
}
