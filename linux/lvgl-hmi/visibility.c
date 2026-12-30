#include "visibility.h"
#include "style_motion.h"
#include "motion.h"
#include <stdlib.h>

// All changed and active lists are allocated once. The frame loop drives active nodes.
typedef struct {
    int32_t x, y, scale, alpha;
} pose_t;
static const pose_t shown = {0, 0, 256, 256};
typedef struct node {
    vis_ctx_t *ctx;
    lv_obj_t *obj;
    vis_spec_t spec;
    unsigned id, parent, child, next, slot;
    bool condition, display, route, target, dirty, blocked, click, styled, initialized;
    bool observes_show, exposed;
    vis_phase_t phase;
    uint32_t start, duration, hold, space_at;
    pose_t from, to, pose;
    int32_t base[5];
    unsigned local, written;
    lv_style_prop_t alpha_prop;
} node_t;
typedef struct {
    uint32_t batch, wait;
    union {
        uint32_t rank[2];
        struct { uint32_t leaving, arriving; } pages;
    };
} group_t;
struct vis_ctx {
    unsigned count, ndirty, nactive, batch;
    node_t *nodes;
    unsigned *dirty, *active;
    group_t *groups;
};
static const lv_style_prop_t props[] = {LV_STYLE_TRANSLATE_X, LV_STYLE_TRANSLATE_Y,
                                        LV_STYLE_TRANSFORM_SCALE_X, LV_STYLE_TRANSFORM_SCALE_Y};

// Multiplying a single source by alpha is equivalent to blending the layer.
// Preserve group opacity for overlapping primitives, descendants and unknown
// draw implementations. Translation and scale then use LVGL's native matrix.
static bool single_source(lv_obj_t *o) {
    if (lv_obj_get_child_count(o) || lv_obj_get_style_opa_layered(o, 0) != LV_OPA_COVER ||
        lv_obj_get_style_border_width(o, 0) || lv_obj_get_style_shadow_width(o, 0) ||
        lv_obj_get_style_outline_width(o, 0) || lv_obj_get_style_bg_image_src(o, 0) ||
        lv_obj_is_scrollable(o))
        return false;
    if (lv_obj_check_type(o, &lv_obj_class))
        return true;
    if (lv_obj_get_style_bg_opa(o, 0) != LV_OPA_TRANSP)
        return false;
#if LV_USE_IMAGE
    if (lv_obj_check_type(o, &lv_image_class))
        return true;
#endif
    return false;
}
static lv_style_prop_t property(node_t *n, unsigned i) { return i == 4 ? n->alpha_prop : props[i]; }
static void capture(node_t *n) {
    n->local = 0;
    n->written = 0;
    n->alpha_prop = single_source(n->obj) ? LV_STYLE_OPA : LV_STYLE_OPA_LAYERED;
    for (unsigned i = 0; i < 5; i++) {
        lv_style_value_t v;
        if (lv_obj_get_local_style_prop(n->obj, property(n, i), &v, 0) == LV_STYLE_RES_FOUND)
            n->local |= 1u << i;
        n->base[i] = lv_obj_get_style_prop(n->obj, 0, property(n, i)).num;
    }
}
static void restore(node_t *n) {
    if (!n->styled)
        return;
    for (unsigned i = 0; i < 5; i++) {
        if (!(n->written & (1u << i)))
            continue;
        if (n->local & (1u << i))
            lv_obj_set_local_style_prop(n->obj, property(n, i), (lv_style_value_t){.num = n->base[i]}, 0);
        else
            lv_obj_remove_local_style_prop(n->obj, property(n, i), 0);
    }
    n->styled = false;
}
static void paint(node_t *n, pose_t p) {
    if (!n->styled)
        capture(n);
    pose_t prev = n->styled ? n->pose : shown;
    if (p.x != prev.x) {
        n->written |= 1;
        lv_obj_set_style_translate_x(n->obj, sm_pixels(n->base[0], lv_obj_get_width(n->obj)) + p.x, 0);
    }
    if (p.y != prev.y) {
        n->written |= 2;
        lv_obj_set_style_translate_y(n->obj, sm_pixels(n->base[1], lv_obj_get_height(n->obj)) + p.y, 0);
    }
    if (p.scale != prev.scale) {
        n->written |= 12;
        lv_obj_set_style_transform_scale_x(n->obj, LV_MAX(1, n->base[2] * p.scale / 256), 0);
        lv_obj_set_style_transform_scale_y(n->obj, LV_MAX(1, n->base[3] * p.scale / 256), 0);
    }
    if (p.alpha != prev.alpha) {
        n->written |= 16;
        lv_obj_set_local_style_prop(n->obj, n->alpha_prop,
                                    (lv_style_value_t){.num = n->base[4] * p.alpha / 256}, 0);
    }
    n->styled = true;
    n->pose = p;
}
void vis_style_begin(vis_ctx_t *c, unsigned id) { restore(&c->nodes[id]); }
void vis_style_end(vis_ctx_t *c, unsigned id) {
    node_t *n = &c->nodes[id];
    if (n->slot)
        paint(n, n->pose);
}
static void deactivate(node_t *n) {
    if (!n->slot)
        return;
    vis_ctx_t *c = n->ctx;
    unsigned last = c->active[c->nactive--];
    c->active[n->slot] = last;
    c->nodes[last].slot = n->slot;
    n->slot = 0;
}
static void set_hidden(lv_obj_t *obj, bool hidden) {
    if(lv_obj_is_hidden(obj)==hidden)return;
    if(hidden)sm_cancel(obj,false);
    lv_obj_set_hidden(obj,hidden);
    // LVGL doesn't notify absolute parents when a child's hidden flag changes.
    lv_obj_t *parent=lv_obj_get_parent(obj);
    if(parent && (lv_obj_is_scrollable(parent) || lv_obj_is_overflow_visible(parent)))
        lv_obj_send_event(parent,LV_EVENT_CHILD_CHANGED,obj);
}
static void set_interactive(lv_obj_t *obj,bool on) {
    if(!on && lv_obj_is_clickable(obj) && lv_obj_has_state(obj,LV_STATE_PRESSED))
        lv_obj_send_event(obj,LV_EVENT_PRESS_LOST,NULL);
    lv_obj_set_clickable(obj,on);
}
static void settle(node_t *n, bool visible) {
    deactivate(n);
    set_hidden(n->obj, !visible);
    restore(n);
    sm_visibility(n->obj,false);
    sm_cancel(n->obj,true);
    n->phase = visible ? VIS_SHOWN : VIS_HIDDEN;
    n->pose = shown;
    n->pose.alpha = visible ? 256 : 0;
    set_interactive(n->obj, visible && n->click && !n->blocked);
}
static bool wants(node_t *n) { return n->condition && n->display && n->route; }
// A parent's transition owns the subtree. Keep the last child intent while
// leaving, then synchronize descendants before exposing the parent again.
static void descendants(node_t *n, bool block, bool sync, bool hiding) {
    node_t *tree = n->ctx->nodes;
    for (unsigned i = n->child; i; i = tree[i].next) {
        node_t *child = tree + i;
        if (!child->obj)
            continue;
        if (hiding) child->exposed=false;
        // The parent may hide without changing any child's own hidden flag.
        if (sync && block) sm_size_cancel(child->obj);
        if (hiding && child->spec.on_hide)
            child->spec.on_hide(child->id);
        child->blocked = block;
        child->target = wants(child);
        if (sync)
            settle(child, child->target);
        else {
            // Keep the actual pose (including a delayed hidden child) until
            // the enclosing transition finishes. Never flash a waiting node.
            deactivate(child);
            set_interactive(child->obj, false);
        }
        descendants(child, block || !child->target, sync, hiding);
    }
}
// Only paths with registered consumers are visited. Fire at the actual
// entry boundary, including a descendant revealed by its parent.
static void expose(node_t *n,uint32_t now,bool entering_modal){
    if(!n->observes_show || !n->target || lv_obj_is_hidden(n->obj))return;
    if(entering_modal && n->spec.on_modal_enter)n->spec.on_modal_enter(n->id,now);
    else {
        if(!n->exposed && n->spec.on_show)n->spec.on_show(n->id,now);
        n->exposed=true;
    }
    for(unsigned i=n->child;i;i=n->ctx->nodes[i].next){
        node_t *child=n->ctx->nodes+i;
        if(child->obj && child->observes_show)expose(child,now,entering_modal);
    }
}
static void finish(node_t *n, bool hiding,uint32_t now) {
    settle(n, n->target);
    descendants(n, !n->target, true, hiding);
    expose(n,now,false);
}
// Keep subpixel progress until the final property conversion. Quantizing
// before smoothstep can hold long translations at the origin for a frame.
static int32_t blend(int32_t a, int32_t b, int32_t p) {
    return a + (int32_t)(((int64_t)b - a) * p / 65536);
}
static void step(node_t *n, uint32_t now) {
    if (n->target && (int32_t)(now - n->space_at) >= 0 && lv_obj_is_hidden(n->obj))
        set_hidden(n->obj, false);
    int32_t elapsed = (int32_t)(now - n->start);
    if (elapsed < 0)
        return;
    if ((uint32_t)elapsed >= n->duration + n->hold) {
        finish(n, false,now);
        return;
    }
    if(n->phase==VIS_WAIT && n->target)expose(n,now,n->spec.modal);
    n->phase = n->target ? VIS_ENTER : VIS_EXIT;
    int32_t p = motion_smooth_q16((uint32_t)elapsed, n->duration);
    pose_t a = n->from, b = n->to;
    paint(n, (pose_t){blend(a.x, b.x, p), blend(a.y, b.y, p), blend(a.scale, b.scale, p),
                      blend(a.alpha, b.alpha, p)});
}
void vis_tick(vis_ctx_t *c, uint32_t now) {
    for (unsigned i = 1; i <= c->nactive;) {
        node_t *n = c->nodes + c->active[i];
        step(n, now);
        if (n->slot)
            i++;
    }
}
static pose_t offscreen(vis_motion_t m) {
    pose_t p = {0, 0, m.scale, 0};
    switch (m.effect) {
    case 2:
    case 7:
        p.y = m.distance;
        break;
    case 4:
        p.x = -m.distance;
        break;
    case 5:
    case 8:
        p.x = m.distance;
        break;
    case 6:
        p.y = -m.distance;
        break;
    case 9:
        p.x = m.distance;
        p.y = m.drop;
        break;
    }
    return p;
}
static group_t *group(node_t *n) {
    group_t *g = n->ctx->groups + n->spec.group;
    if (g->batch != n->ctx->batch)
        *g = (group_t){.batch = n->ctx->batch};
    return g;
}
static void plan(node_t *n, uint32_t now, bool first) {
    vis_ctx_t *c = n->ctx;
    bool enter = n->target;
    vis_spec_t *s = &n->spec;
    uint32_t lead = enter && s->before_enter ? s->before_enter(n->id, now) : 0;
    vis_motion_t m = enter ? s->enter : s->exit;
    if(!first)sm_cancel(n->obj,true);
    if (first && !enter) {
        finish(n, false,now);
        return;
    }
    if (n->slot && ((!enter && !n->pose.alpha) || (enter && n->pose.alpha == 256))) {
        finish(n, !enter,now);
        return;
    }
    group_t *g = group(n);
    uint32_t delay = enter ? lead + s->enter_delay : s->exit_delay;
    if (s->mode == VIS_MATRIX_PAGES && (m.effect == 4 || m.effect == 5)) {
        unsigned from = g->pages.leaving, to = g->pages.arriving;
        if (from && to && from != to)
            m.effect = (enter == (to > from)) ? 5 : 4;
    }
    if ((s->mode == VIS_EXCLUSIVE || s->mode == VIS_MATRIX_PAGES) && enter && g->wait > (uint32_t)s->mix)
        delay += g->wait - s->mix;
    if (s->mode == VIS_STAGGER)
        delay += g->rank[enter]++ * s->stagger;
    const vis_spec_t *parent = &c->nodes[n->parent].spec;
    int grow = parent->fit && !first && enter ? parent->grow : 0;
    int shrink = parent->fit && !enter ? parent->shrink : 0;
    n->duration = m.effect ? m.duration : 0;
    if (n->slot) {
        n->duration = n->duration * (enter ? 256 - n->pose.alpha : n->pose.alpha) / 256;
        n->from = n->pose;
    } else
        n->from = enter ? offscreen(m) : shown;
    n->to = enter ? shown : offscreen(m);
    n->hold = LV_MAX(0, shrink);
    if (shrink < 0)
        n->duration = (uint32_t)LV_MAX(0, (int)n->duration + shrink);
    n->start = now + delay + LV_MAX(0, grow);
    n->space_at = now + delay;
    if (grow < 0)
        n->space_at += LV_MIN((uint32_t)-grow, n->duration);
    if (!delay && !n->duration && !n->hold && grow <= 0) {
        finish(n, !enter,now);
        return;
    }
    if (!n->slot) {
        n->slot = ++c->nactive;
        c->active[n->slot] = n->id;
    }
    set_interactive(n->obj, false);
    if (enter && n->from.alpha == 0 && (int32_t)(n->space_at - now) > 0)
        set_hidden(n->obj, true);
    descendants(n, true, enter, !enter);
    n->phase = enter ? VIS_WAIT : VIS_EXIT;
    sm_visibility(n->obj,true);
    paint(n, n->from);
    step(n, now);
}

static int by_id(const void *a, const void *b) {
    return (int)*(const unsigned *)a - (int)*(const unsigned *)b;
}
void vis_commit(vis_ctx_t *c, uint32_t now) {
    if (!c->ndirty)
        return;
    ++c->batch;
    if (c->nactive)
        vis_tick(c, now);
    qsort(c->dirty, c->ndirty, sizeof(unsigned), by_id);
    // Both halves need the same direction before planning the first exit.
    // Only use actual target changes in this batch, never stale animation poses.
    for (unsigned j = 0; j < c->ndirty; j++) {
        node_t *n = c->nodes + c->dirty[j];
        if (n->spec.mode != VIS_MATRIX_PAGES || !n->obj || !n->initialized ||
            n->blocked || n->target == wants(n))
            continue;
        group_t *g = group(n);
        if (n->target) g->pages.leaving = n->spec.page_rank;
        else g->pages.arriving = n->spec.page_rank;
    }
    // Resolve exits before entries. A group can overlap a still-running exit
    // from a previous commit, but an interrupted exit cannot delay a sibling.
    for (unsigned pass = 0; pass < 2; pass++) {
        if (pass)
            for (unsigned j = 1; j <= c->nactive; j++) {
                node_t *n = c->nodes + c->active[j];
                if ((n->spec.mode != VIS_EXCLUSIVE && n->spec.mode != VIS_MATRIX_PAGES) || wants(n) || n->blocked)
                    continue;
                group_t *g = group(n);
                int32_t left = (int32_t)(n->start + n->duration - now);
                if (left > 0 && (unsigned)left > g->wait)
                    g->wait = (unsigned)left;
            }
        for (unsigned j = 0; j < c->ndirty; j++) {
            node_t *n = c->nodes + c->dirty[j];
            if (!n->obj || wants(n) != pass)
                continue;
            n->dirty = false;
            bool first = !n->initialized;
            n->initialized = true;
            if (!first && n->target == wants(n))
                continue;
            n->target = wants(n);
            if(!n->target)n->exposed=false;
            if (!first && !n->target && n->spec.on_hide)
                n->spec.on_hide(n->id);
            if (n->blocked) {
                if (c->nodes[n->parent].target)
                    settle(n, n->target);
                continue;
            }
            plan(n, now, first);
        }
    }
    c->ndirty = 0;
}
static void mark(node_t *n) {
    if (!n->dirty) {
        n->ctx->dirty[n->ctx->ndirty++] = n->id;
        n->dirty = true;
    }
}
void vis_set(vis_ctx_t *c, unsigned id, vis_source_t src, bool value) {
    if (!id || id > c->count || !c->nodes[id].obj)
        return;
    node_t *n = c->nodes + id;
    bool *field = src == VIS_ROUTE ? &n->route : src == VIS_DISPLAY ? &n->display : &n->condition;
    if (*field != value) {
        *field = value;
        mark(n);
    }
}
unsigned vis_active(const vis_ctx_t *c) { return c ? c->nactive : 0; }
bool vis_animating(const vis_ctx_t *c, uint32_t now) {
    for (unsigned i = 1; c && i <= c->nactive; i++) {
        const node_t *n = c->nodes + c->active[i];
        if (now - n->start < n->duration) return true; // Exclude enter delay and end hold.
    }
    return false;
}
vis_phase_t vis_phase(const vis_ctx_t *c, unsigned id) { return c->nodes[id].phase; }
static void deleted(lv_event_t *ev) {
    node_t *n = lv_event_get_user_data(ev);
    deactivate(n);
    n->obj = NULL;
}
void vis_unregister(vis_ctx_t *c, unsigned id) {
    node_t *n = c->nodes + id;
    if (!n->obj)
        return;
    deactivate(n);
    restore(n);
    sm_visibility(n->obj,false);
    lv_obj_remove_event_cb_with_user_data(n->obj, deleted, n);
    n->obj = NULL;
}
void vis_destroy(vis_ctx_t *c) {
    if (!c)
        return;
    if (c->nodes)
        for (unsigned i = 1; i <= c->count; i++)
            vis_unregister(c, i);
    free(c->dirty);
    free(c->nodes);
    free(c->groups);
    free(c->active);
    free(c);
}
vis_ctx_t *vis_create(unsigned count) {
    vis_ctx_t *c = calloc(1, sizeof(*c));
    if (!c)
        return NULL;
    c->count = count;
    c->nodes = calloc(count + 1, sizeof(node_t));
    c->groups = calloc(count + 1, sizeof(group_t));
    c->dirty = calloc(count + 1, sizeof(unsigned));
    c->active = calloc(count + 1, sizeof(unsigned));
    if (!c->nodes || !c->dirty || !c->active || !c->groups) {
        vis_destroy(c);
        return NULL;
    }
    return c;
}
bool vis_register(vis_ctx_t *c, unsigned id, unsigned parent, lv_obj_t *obj, const vis_spec_t *spec) {
    if (!obj || !id || id > c->count || parent >= id || spec->group > c->count || spec->mode > VIS_MATRIX_PAGES ||
        (spec->mode == VIS_MATRIX_PAGES && (!spec->group || !spec->page_rank || spec->page_rank > 256)))
        return false;
    node_t *n = c->nodes + id;
    if (n->id)
        return false;
    // CSS scales around the box center. Keep the same pivot for the whole
    // pose, including any base rotation/scale before and after the motion.
    // Percentages follow layout changes; explicit CSS (even 0 0) wins.
    if ((spec->enter.effect && spec->enter.scale != 256) ||
        (spec->exit.effect && spec->exit.scale != 256)) {
        if (!lv_obj_has_style_prop(obj, LV_PART_MAIN, LV_STYLE_TRANSFORM_PIVOT_X))
            lv_obj_set_style_transform_pivot_x(obj, lv_pct(50), LV_PART_MAIN);
        if (!lv_obj_has_style_prop(obj, LV_PART_MAIN, LV_STYLE_TRANSFORM_PIVOT_Y))
            lv_obj_set_style_transform_pivot_y(obj, lv_pct(50), LV_PART_MAIN);
    }
    *n = (node_t){.ctx = c,
                  .id = id,
                  .obj = obj,
                  .parent = parent,
                  .spec = *spec,
                  .condition = true,
                  .route = true,
                  .display = true,
                  .click = lv_obj_is_clickable(obj),
                  .next = c->nodes[parent].child};
    c->nodes[parent].child = id;
    if(spec->on_show)for(unsigned i=id;i;i=c->nodes[i].parent)c->nodes[i].observes_show=true;
    lv_obj_add_event_cb(obj, deleted, LV_EVENT_DELETE, n);
    mark(n);
    return true;
}
