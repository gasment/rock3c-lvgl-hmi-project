#include "visibility.h"
#include "style_native.h"
#include "style_motion.h"
#include <assert.h>
#include <stdio.h>

static unsigned shown[10];
static void observed_show(unsigned id,uint32_t now){
    (void)now;
    shown[id]++;
}

#define SET(i, x) vis_set(c, i, VIS_CONDITION, x)
#define PHASE(i, x) assert(vis_phase(c, i) == VIS_##x)
#define ALPHA(i) lv_obj_get_style_opa_layered(o[i], 0)

// No binding wakeups between commits. Check every completion against the
// absolute frame clock, including simultaneous removals from the active list.
static void check_batch(unsigned count, unsigned gap) {
    vis_ctx_t *c = vis_create(count);
    lv_obj_t *o[17];
    vis_spec_t s = {.enter = {2, 320, 8, 0, 240}, .exit = {1, 280, 0, 0, 256},
                    .mode = gap ? 2 : 0, .group = 1, .stagger = gap};
    for (unsigned i = 1; i <= count; i++) {
        o[i] = lv_obj_create(lv_screen_active());
        lv_obj_remove_style_all(o[i]);
        lv_obj_set_scrollable(o[i], false);
        lv_obj_set_style_bg_opa(o[i], 255, 0);
        assert(vis_register(c, i, 0, o[i], &s));
        SET(i, false);
    }
    vis_commit(c, 0);
    for (unsigned pass = 0; pass < 2; pass++) {
        unsigned start = 100 + pass * 2000, duration = pass ? 280 : 320;
        for (unsigned i = count; i; --i)
            SET(i, !pass);
        vis_commit(c, start);
        for (unsigned t = 0; t <= 1600; t += 16) {
            vis_tick(c, start + t);
            unsigned pending = 0;
            for (unsigned i = 1; i <= count; i++) {
                unsigned delay = (i - 1) * gap;
                if (t < delay + duration) {
                    pending++;
                    if (t == delay + duration / 2)
                        assert(lv_obj_get_style_opa(o[i], 0) == 127);
                } else {
                    assert(lv_obj_is_hidden(o[i]) == (bool)pass);
                    assert(lv_obj_get_style_opa(o[i], 0) == 255);
                }
            }
            assert(vis_active(c) == pending);
        }
    }
    vis_destroy(c);
    for (unsigned i = 1; i <= count; i++)
        lv_obj_delete(o[i]);
}

static void check_fit_motion(lv_layout_t layout) {
    vis_ctx_t *c = vis_create(2);
    lv_obj_t *box = lv_obj_create(lv_screen_active());
    lv_obj_remove_style_all(box);
    lv_obj_set_size(box, LV_SIZE_CONTENT, LV_SIZE_CONTENT);
    lv_obj_set_layout(box, layout);
    lv_obj_t *item = lv_obj_create(box);
    lv_obj_remove_style_all(item);
    lv_obj_set_size(item, 120, 50);
    lv_obj_set_pos(item, 13, 7);
    if (layout == LV_LAYOUT_GRID) {
        static const int32_t tracks[] = {LV_GRID_CONTENT, LV_GRID_TEMPLATE_LAST};
        lv_obj_set_grid_dsc_array(box, tracks, tracks);
        lv_obj_set_grid_cell(item, LV_GRID_ALIGN_START, 0, 1, LV_GRID_ALIGN_START, 0, 1);
    }
    const int w = layout ? 120 : 133, h = layout ? 50 : 57;
    vis_spec_t parent = {.fit = true, .grow = 64, .shrink = 48};
    vis_spec_t child = {.enter = {9, 320, 70, 24, 256}, .exit = {9, 320, -50, -25, 256}};
    assert(vis_register(c, 1, 0, box, &parent));
    assert(vis_register(c, 2, 1, item, &child));
    SET(2, false);
    vis_commit(c, 0);
    lv_obj_update_layout(box);
    for (int pass = 0; pass < 2; ++pass) {
        unsigned start = 500 + 500 * pass;
        SET(2, !pass);
        vis_commit(c, start);
        for (unsigned t = 0; t <= 400; t += 16) {
            vis_tick(c, start + t);
            if (t == 192) lv_obj_set_size(item, 140, 60);
            if (t == 256) lv_obj_set_size(item, 120, 50);
            bool resized = t >= 192 && t < 256;
            lv_obj_update_layout(box);
            bool present = !pass || t < 368;
            assert(lv_obj_get_width(box) == (present ? w + 20 * resized : 0));
            assert(lv_obj_get_height(box) == (present ? h + 10 * resized : 0));
            if (t == 160) {
                assert(lv_obj_get_x(item) != w - 120);
                assert(lv_obj_get_y(item) != h - 50);
            }
        }
    }
    vis_destroy(c);
    lv_obj_delete(box);
}

// A page transition must not leak its temporary offset into the next CSS move.
static void check_position_visibility(void) {
    vis_ctx_t *c = vis_create(1);
    lv_obj_t *o = lv_obj_create(lv_screen_active());
    lv_obj_remove_style_all(o);
    lv_obj_set_size(o, 120, 50);
    lv_obj_update_layout(o);
    vis_spec_t spec = {.enter = {4, 200, 100, 0, 256}, .exit = {5, 200, 100, 0, 256}};
    assert(vis_register(c, 1, 0, o, &spec));
    hmi_style_slot_t tx;
    assert(hmi_style_resolve(&tx, "translate_x_len", ""));
    assert(sm_watch(o, 0, SM_TRANSFORM, 200));
    SET(1, false);
    vis_commit(c, 0);
    assert(hmi_style_apply(o, &tx, (1<<24)+50));
    SET(1, true);
    vis_commit(c, 100);
    assert(lv_obj_get_style_translate_x(o, 0) == -40);
    lv_obj_send_event(o, LV_EVENT_DRAW_MAIN_BEGIN, NULL);
    vis_style_begin(c, 1);
    assert(hmi_style_apply(o, &tx, 20));
    vis_style_end(c, 1);
    vis_tick(c, 200);
    assert(!sm_active() && lv_obj_get_style_translate_x(o, 0) == -30);
    vis_tick(c, 300);
    lv_obj_send_event(o, LV_EVENT_DRAW_MAIN_BEGIN, NULL);
    assert(hmi_style_apply(o, &tx, 60));
    sm_tick(350);sm_tick(450);
    assert(lv_obj_get_style_translate_x(o, 0) == 40);
    SET(1, false);
    vis_commit(c, 450);
    vis_tick(c, 650);
    assert(!sm_active() && lv_obj_get_style_translate_x(o, 0) == 60);
    vis_destroy(c);
    lv_obj_delete(o);
}
// A clean, idle screen has no binding heartbeat to trigger another paint.
static void check_slow_start(void) {
    vis_ctx_t *c = vis_create(1);
    lv_obj_t *obj = lv_obj_create(lv_screen_active());
    lv_obj_remove_style_all(obj);
    vis_spec_t spec = {.enter = {4, 400, 1280, 0, 256}, .exit = {5, 400, 1280, 0, 256}};
    assert(vis_register(c, 1, 0, obj, &spec));
    SET(1, false);
    vis_commit(c, 0);
    SET(1, true);
    vis_commit(c, 1000);
    int prev = lv_obj_get_style_translate_x(obj, 0);
    assert(prev == -1280);
    for (int ms = 8; ms <= 400; ms += 8) {
        vis_tick(c, 1000 + ms);
        int x = lv_obj_get_style_translate_x(obj, 0);
        assert(x > prev && x <= 0);
        if (ms == 200) assert(x == -640);
        prev = x;
    }
    assert(prev == 0 && !vis_active(c));
    SET(1, false);
    vis_commit(c, 1600);
    vis_tick(c, 1610);
    assert(lv_obj_get_style_translate_x(obj, 0) > 0);
    vis_tick(c, 2000);
    assert(!vis_active(c) && lv_obj_is_hidden(obj));
    vis_destroy(c);
    lv_obj_delete(obj);
}

// Check LVGL's transformed geometry in screen coordinates. Reading scale
// alone cannot distinguish a centered zoom from one pinned to the top left.
static void check_zoom_pose(lv_obj_t *obj, bool explicit_origin) {
    lv_obj_update_layout(obj);
    lv_area_t bounds;
    lv_obj_get_coords(obj, &bounds);
    assert(bounds.x1 == 113 && bounds.y1 == 79);
    lv_point_t pivot = {
        bounds.x1 + (explicit_origin ? 0 : lv_area_get_width(&bounds) / 2),
        bounds.y1 + (explicit_origin ? 0 : lv_area_get_height(&bounds) / 2)
    };
    lv_point_t points[] = {pivot, {pivot.x + 32, pivot.y + 32}};
    lv_obj_transform_point_array(obj, points, 2, LV_OBJ_POINT_TRANSFORM_FLAG_NONE);
    assert(points[0].x == pivot.x && points[0].y == pivot.y);
    // Halfway between 50% and 100%, a point 32 px away must be 24 px away.
    assert(points[1].x == pivot.x + 24 && points[1].y == pivot.y + 24);
}

static void check_zoom_visibility(bool explicit_origin) {
    vis_ctx_t *c = vis_create(1);
    lv_obj_t *obj = lv_obj_create(lv_screen_active());
    lv_obj_remove_style_all(obj);
    lv_obj_set_pos(obj, 113, 79);
    lv_obj_set_size(obj, 200, 96);
    if (explicit_origin) {
        lv_obj_set_style_transform_pivot_x(obj, 0, 0);
        lv_obj_set_style_transform_pivot_y(obj, 0, 0);
    }
    vis_spec_t spec = {.enter = {3, 200, 0, 0, 128}, .exit = {3, 200, 0, 0, 128}};
    assert(vis_register(c, 1, 0, obj, &spec));
    SET(1, false);
    vis_commit(c, 0);
    SET(1, true);
    vis_commit(c, 100);
    vis_tick(c, 200);
    PHASE(1, ENTER);
    check_zoom_pose(obj, explicit_origin);
    // A layout change without a new animation tick must move the center.
    lv_obj_set_size(obj, 317, 153);
    check_zoom_pose(obj, explicit_origin);
    vis_tick(c, 300);
    PHASE(1, SHOWN);
    SET(1, false);
    vis_commit(c, 400);
    vis_tick(c, 500);
    PHASE(1, EXIT);
    check_zoom_pose(obj, explicit_origin);
    SET(1, true);
    vis_commit(c, 500);
    PHASE(1, ENTER);
    check_zoom_pose(obj, explicit_origin);
    vis_tick(c, 600);
    PHASE(1, SHOWN);
    assert(lv_obj_get_style_transform_scale_x(obj, 0) == 256);
    assert(lv_obj_get_style_transform_scale_y(obj, 0) == 256);
    vis_destroy(c);
    lv_obj_delete(obj);
}

// The scene order intentionally differs from the fixed matrix order.
static void check_matrix_pages(void) {
    const unsigned ids[] = {4, 1, 3, 2};
    lv_obj_t *o[5];
    for (unsigned from = 0; from < 4; ++from) {
        for (unsigned to = 0; to < 4; ++to) {
            if (from == to) continue;
            vis_ctx_t *c = vis_create(4);
            vis_spec_t spec = {.mode = VIS_MATRIX_PAGES, .group = 1, .mix = 200,
                               .enter = {4, 200, 420, 0, 256}, .exit = {4, 200, 420, 0, 256}};
            for (unsigned rank = 0; rank < 4; ++rank) {
                unsigned id = ids[rank];
                o[id] = lv_obj_create(lv_screen_active());
                lv_obj_remove_style_all(o[id]);
                spec.page_rank = rank + 1;
                assert(vis_register(c, id, 0, o[id], &spec));
                SET(id, rank == from);
            }
            unsigned a = ids[from], b = ids[to];
            int sign = to > from ? 1 : -1;
            vis_commit(c, 0);
            vis_tick(c, 100);
            assert(lv_obj_get_style_translate_x(o[a], 0) == -210); // original initial effect
            vis_tick(c, 200);
            SET(b, true);
            SET(a, false);
            vis_commit(c, 300);
            vis_tick(c, 400);
            assert(lv_obj_get_style_translate_x(o[a], 0) == -210 * sign);
            assert(lv_obj_get_style_translate_x(o[b], 0) == 210 * sign);
            SET(a, true);
            SET(b, false);
            vis_commit(c, 400);
            assert(lv_obj_get_style_translate_x(o[a], 0) == -210 * sign);
            vis_tick(c, 450);
            assert(lv_obj_get_style_translate_x(o[a], 0) == -105 * sign);
            assert(lv_obj_get_style_translate_x(o[b], 0) == 315 * sign);
            vis_tick(c, 510);
            PHASE(a, SHOWN);
            PHASE(b, HIDDEN);
            assert(!vis_active(c));
            vis_destroy(c);
            for (unsigned i = 1; i <= 4; i++) lv_obj_delete(o[i]);
        }
    }
    puts("matrix page direction: 12 pairs and reversals OK");
}

int main(void) {
    lv_init();
    lv_display_t *display = lv_display_create(1280, 800);
    lv_timer_pause(lv_display_get_refr_timer(display));
    check_matrix_pages();
    check_slow_start();
    check_position_visibility();
    check_zoom_visibility(false);
    check_zoom_visibility(true);
    check_fit_motion(LV_LAYOUT_NONE);
    check_fit_motion(LV_LAYOUT_FLEX);
    check_fit_motion(LV_LAYOUT_GRID);
    for (unsigned i = 1; i <= 16; i++) {
        check_batch(i, 0);
        check_batch(i, 30);
        check_batch(i, 80);
    }
    vis_ctx_t *c = vis_create(9);
    lv_obj_t *o[10] = {lv_screen_active()};
    vis_spec_t spec = {.enter = {1, 400, 0, 0, 256}, .exit = {1, 360, 0, 0, 256}, .mix = 120};
    for (unsigned i = 1; i <= 9; i++) {
        unsigned parent = i == 8 ? 7 : 0;
        o[i] = lv_obj_create(o[parent]);
        if (i == 3 || i == 5 || i == 7) {
            lv_obj_remove_style_all(o[i]);
            lv_obj_set_scrollable(o[i], false);
            lv_obj_set_style_bg_opa(o[i], LV_OPA_COVER, 0);
            if (i == 5)
                lv_obj_set_style_border_width(o[i], 1, 0);
        }
        lv_obj_set_clickable(o[i], true);
        spec.group = spec.mode = i <= 2 ? 1 : (i >= 4 && i <= 6 ? 2 : 0);
        spec.stagger = 60;
        spec.fit = i == 7;
        spec.grow = 100;
        spec.shrink = 60;
        spec.enter_delay = i == 9 ? 200 : 0;
        spec.on_show = i >= 8 ? observed_show : NULL;
        assert(vis_register(c, i, parent, o[i], &spec));
        if (i != 1 && i != 7)
            SET(i, false);
    }
    vis_commit(c, 0);
    vis_tick(c, 500);
    PHASE(1, SHOWN);
    PHASE(2, HIDDEN);
    SET(1, false);
    SET(2, true);
    SET(3, true);
    SET(6, true);
    SET(5, true);
    SET(4, true);
    vis_commit(c, 1000);
    PHASE(1, EXIT);
    PHASE(2, WAIT);
    PHASE(3, ENTER);
    PHASE(4, ENTER);
    PHASE(5, WAIT);
    PHASE(6, WAIT);
    vis_tick(c, 1060);
    PHASE(5, ENTER);
    PHASE(6, WAIT);
    vis_tick(c, 1120);
    assert(ALPHA(3) == 255 && lv_obj_get_style_opa(o[3], 0) > 0 && lv_obj_get_style_opa(o[3], 0) < 255);
    assert(ALPHA(5) < 255 && lv_obj_get_style_opa(o[5], 0) == 255);
    vis_style_begin(c, 3);
    lv_obj_set_style_shadow_width(o[3], 4, 0);
    vis_style_end(c, 3);
    assert(ALPHA(3) < 255 && lv_obj_get_style_opa(o[3], 0) == 255);
    PHASE(6, ENTER);
    vis_tick(c, 1239);
    PHASE(2, WAIT);
    vis_tick(c, 1240);
    PHASE(2, ENTER);
    assert(!lv_obj_is_clickable(o[1]) && !lv_obj_is_clickable(o[2]));
    vis_tick(c, 1700);
    PHASE(2, SHOWN);
    PHASE(1, HIDDEN);
    assert(lv_obj_is_clickable(o[2]));
    // Reversal samples the rendered pose. An updated base value survives cleanup.
    SET(2, false);
    vis_commit(c, 1800);
    vis_tick(c, 1980);
    int a = ALPHA(2);
    assert(a >= 126 && a <= 129);
    SET(2, true);
    vis_commit(c, 1980);
    assert(ALPHA(2) == a);
    vis_style_begin(c, 2);
    lv_obj_set_style_opa_layered(o[2], 180, 0);
    vis_style_end(c, 2);
    assert(ALPHA(2) == 90);
    vis_tick(c, 2180);
    PHASE(2, SHOWN);
    assert(ALPHA(2) == 180);
    // Same-frame coalescing, display:none and condition have independent inputs.
    SET(3, false);
    SET(3, true);
    vis_commit(c, 2200);
    PHASE(3, SHOWN);
    vis_set(c, 3, VIS_DISPLAY, false);
    vis_commit(c, 2300);
    vis_tick(c, 2700);
    PHASE(3, HIDDEN);
    SET(3, false);
    vis_set(c, 3, VIS_DISPLAY, true);
    vis_commit(c, 2800);
    PHASE(3, HIDDEN);
    // No stale delayed enter, even over tick wrap.
    SET(9, true);
    vis_commit(c, UINT32_MAX - 100);
    PHASE(9, WAIT);
    SET(9, false);
    vis_commit(c, 30);
    PHASE(9, HIDDEN);
    vis_tick(c, 700);
    PHASE(9, HIDDEN);
    assert(!shown[9]);
    // A parent's exit masks all child interaction. Preserve new child intent.
    SET(7, false);
    vis_commit(c, 800);
    vis_tick(c, 850);
    assert(ALPHA(7) < 255 && lv_obj_get_style_opa(o[7], 0) == 255);
    SET(8, true);
    vis_commit(c, 900);
    assert(!lv_obj_is_clickable(o[8]));
    vis_tick(c, 1200);
    PHASE(7, HIDDEN);
    SET(7, true);
    assert(!shown[8]);
    vis_commit(c, 1300);
    assert(shown[8]==1);
    assert(!lv_obj_is_hidden(o[8]) && !lv_obj_is_clickable(o[8]));
    vis_tick(c, 1800);
    assert(lv_obj_is_clickable(o[8]));
    SET(4, false);
    vis_commit(c, 1900);
    lv_obj_delete(o[4]);
    vis_tick(c, 2400);
    SET(8, false);
    vis_commit(c, 2500);
    vis_tick(c, 2860);
    assert(!lv_obj_is_hidden(o[8]) && ALPHA(8) == 0);
    vis_tick(c, 2920);
    PHASE(8, HIDDEN);
    SET(8, true);
    vis_commit(c, 3000);
    PHASE(8, WAIT);
    assert(shown[8]==1);
    assert(!lv_obj_is_hidden(o[8]));
    vis_tick(c, 3100);
    assert(shown[8]==2);
    PHASE(8, ENTER);
    vis_tick(c, 3200);
    int frozen = ALPHA(8);
    SET(7, false);
    vis_commit(c, 3200);
    vis_tick(c, 3300);
    assert(ALPHA(8) == frozen && frozen > 0 && frozen < 255);
    vis_tick(c, 3600);
    PHASE(7, HIDDEN);
    vis_destroy(c);
    lv_display_delete(display);
    puts("visibility scheduler OK");
}
