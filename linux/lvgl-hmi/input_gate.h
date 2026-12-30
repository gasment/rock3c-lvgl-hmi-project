#pragma once
#include <linux/input.h>
#include <errno.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>

/* The shared word is written by input_gate.go. Event timestamps and the
 * last completed wake are both CLOCK_MONOTONIC, in microseconds. */
typedef struct {
    const uint64_t *wake;
    uint64_t slots;
    unsigned slot;
    bool button, blocked, dropped;
} hmi_input_gate_t;

static inline bool hmi_input_open(hmi_input_gate_t *gate, int device)
{
    const char *value = getenv("HMI_INPUT_FD");
    int clock_id = CLOCK_MONOTONIC;
    int rc = ioctl(device, EVIOCSCLOCKID, &clock_id);
    if (!value) return true; /* standalone rendering tests */
    int fd = atoi(value);
    /* Test event streams are pipes with monotonic timestamps, not evdev. */
    if ((rc < 0 && errno != ENOTTY) || fd < 3) return false;
    void *p = mmap(NULL, sizeof(uint64_t), PROT_READ, MAP_SHARED, fd, 0);
    close(fd);
    if (p == MAP_FAILED) return false;
    gate->wake = p;
    /* A restarted panel must not adopt a finger already on the glass. */
    uint8_t keys[KEY_MAX / 8 + 1] = {0};
    if (ioctl(device, EVIOCGKEY(sizeof(keys)), keys) >= 0 &&
        (keys[BTN_TOUCH / 8] & (1u << (BTN_TOUCH % 8)))) {
        gate->button = gate->blocked = true;
    }
    return true;
}

/* Return true only at a complete frame. A blocked contact never generates
 * a press, hold, move or release, even if the screen wakes mid-gesture. */
static inline bool hmi_input_frame(hmi_input_gate_t *g, const struct input_event *e, bool *pressed)
{
    if (e->type == EV_SYN && e->code == SYN_DROPPED) {
        g->blocked = g->dropped = true;
        g->slots = 0;
        g->slot = 0;
    }
    if (g->dropped) {
        if (e->type == EV_SYN && e->code == SYN_REPORT) g->dropped = false;
        return false;
    }
    if (e->type == EV_ABS && e->code == ABS_MT_SLOT) g->slot = (unsigned)e->value;
    if (e->type == EV_ABS && e->code == ABS_MT_TRACKING_ID && g->slot < 64) {
        uint64_t bit = UINT64_C(1) << g->slot;
        if (e->value < 0) g->slots &= ~bit;
        else g->slots |= bit;
    }
    if (e->type == EV_KEY && e->code == BTN_TOUCH) g->button = e->value != 0;
    if (e->type != EV_SYN || e->code != SYN_REPORT) return false;

    bool down = g->button || g->slots != 0;
    if (down && g->wake) {
        uint64_t wake = __atomic_load_n(g->wake, __ATOMIC_ACQUIRE);
        uint64_t when = (uint64_t)e->input_event_sec * 1000000 + e->input_event_usec;
        if (wake && when <= wake) g->blocked = true;
    }
    *pressed = down && !g->blocked;
    if (!down) g->blocked = false;
    return true;
}
