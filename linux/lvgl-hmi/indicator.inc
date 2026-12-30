// Shared scene clock, no per-widget timers or per-frame allocations.
#include "motion.h"
#include "indicator.h"
static indicator_t *motions;
static unsigned motion_count;
unsigned indicator_active(void) { return motion_count; }

lv_area_t indicator_bounds(indicator_pose_t pose) {
    lv_area_t box = pose.area;
    int dx = lv_area_get_width(&box) * (1000 - pose.scale) / 2000;
    int dy = lv_area_get_height(&box) * (1000 - pose.scale) / 2000;
    box.x1 += dx; box.x2 -= dx;
    box.y1 += dy; box.y2 -= dy;
    return box;
}

static void invalidate_pose(indicator_t *a, indicator_pose_t pose) {
    if (!pose.alpha) return;
    lv_area_t box = indicator_bounds(pose), outer;
    lv_obj_get_coords(a->owner, &outer);
    lv_area_move(&box, outer.x1, outer.y1);
    int pad = a->padding + 2;
    lv_area_increase(&box, pad, pad);
    lv_obj_invalidate_area(a->owner, &box);
}

void indicator_stop(indicator_t *a) {
    if (!a || !a->running) return;
    indicator_t **link = &motions;
    while (*link != a) link = &(*link)->next;
    *link = a->next;
    a->running = false;
    motion_count--;
}

static int mix_coord(int x, int y, int p) { return x + (int64_t)(y - x) * p / 256; }

static void sample_indicator(indicator_t *a, unsigned p) {
    bool move = a->effects & 1, fade = a->effects & 2;
    int low = a->effects & 4 ? (int)a->scale : 1000;
    lv_area_t x = a->from.area, y = a->destination;
    if (a->entering) {
        a->outgoing.alpha = 0;
        a->current = (indicator_pose_t){y,fade ? mix_coord(0,255,p) : 255,mix_coord(low,1000,p)};
    } else if (move) {
        // Contract at mid-flight, recovering to the target's actual dimensions.
        int pulse = 4 * p * (256 - p) / 256;
        a->current = (indicator_pose_t){
            {mix_coord(x.x1,y.x1,p), mix_coord(x.y1,y.y1,p),
             mix_coord(x.x2,y.x2,p), mix_coord(x.y2,y.y2,p)},
            mix_coord(mix_coord(a->from.alpha,255,p),fade ? 0 : 255,pulse),
            mix_coord(mix_coord(a->from.scale,1000,p),low,pulse)};
        a->outgoing.alpha = 0;
    } else {
        a->outgoing = (indicator_pose_t){x, mix_coord(a->from.alpha,0,p),
                                         mix_coord(a->from.scale,low,p)};
        a->current = (indicator_pose_t){y, (int)p * 255 / 256, mix_coord(low,1000,p)};
        if (!fade) {
            a->outgoing.alpha = p < 128 ? 255 : 0;
            a->current.alpha = p < 128 ? 0 : 255;
            a->outgoing.scale = mix_coord(a->from.scale,low,LV_MIN(p,128u)*2);
            a->current.scale = mix_coord(low,1000,(LV_MAX(p,128u)-128)*2);
        }
    }
}

void indicator_to(indicator_t *a, uint32_t target, lv_area_t rect, lv_area_t origin) {
    a->entering = a->target == UINT32_MAX;
    if (a->running) {
        invalidate_pose(a,a->outgoing);
        invalidate_pose(a,a->current);
        a->from = a->current.alpha >= a->outgoing.alpha ? a->current : a->outgoing;
    } else {
        a->from = (indicator_pose_t){origin,255,1000};
        a->next = motions;
        motions = a;
        a->running = true;
        motion_count++;
    }
    a->target = target;
    a->destination = rect;
    a->start = lv_tick_get();
    sample_indicator(a,0);
    invalidate_pose(a,a->from);
    invalidate_pose(a,(indicator_pose_t){rect,255,1000});
}

void indicator_tick(uint32_t now) {
    for (indicator_t *a = motions, *next; a; a = next) {
        next = a->next;
        int32_t elapsed = (int32_t)(now - a->start);
        if (elapsed <= 0) continue;
        invalidate_pose(a,a->current);
        invalidate_pose(a,a->outgoing);
        if ((unsigned)elapsed >= a->duration) {
            indicator_stop(a);
            invalidate_pose(a,(indicator_pose_t){a->destination,255,1000});
            continue;
        }
        sample_indicator(a,motion_curve(elapsed * 256 / a->duration,a->easing));
        invalidate_pose(a,a->current);
        invalidate_pose(a,a->outgoing);
    }
}
