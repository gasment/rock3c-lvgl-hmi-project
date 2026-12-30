#pragma once
#include "input_gate.h"

// Common evdev adapter for the scene and standalone splash. Coordinates
// stay in the device space until each display applies its own rotation.
typedef struct {
    hmi_input_gate_t gate;
    int x, y;
    bool down;
} touch_source_t;
typedef enum { TS_WAIT, TS_BEGIN, TS_MOVE, TS_END, TS_CANCEL } touch_frame_t;

static inline touch_frame_t touch_feed(touch_source_t *s, const struct input_event *ev)
{
    if (ev->type == EV_ABS) {
        if (ev->code == ABS_MT_POSITION_X || ev->code == ABS_X) s->x = ev->value;
        if (ev->code == ABS_MT_POSITION_Y || ev->code == ABS_Y) s->y = ev->value;
    }
    bool was = s->down;
    bool complete = hmi_input_frame(&s->gate, ev, &s->down);
    if (s->gate.dropped || s->gate.blocked) {
        s->down = false;
        return was ? TS_CANCEL : TS_WAIT;
    }
    if (!complete) return TS_WAIT;
    if (s->down) return was ? TS_MOVE : TS_BEGIN;
    return was ? TS_END : TS_WAIT;
}
