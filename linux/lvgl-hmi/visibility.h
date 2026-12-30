#pragma once
#include "lvgl.h"

// Scene-owned, called only on the LVGL thread. Handles follow preorder, starting at 1.
typedef struct vis_ctx vis_ctx_t;
typedef enum { VIS_CONDITION, VIS_DISPLAY, VIS_ROUTE } vis_source_t;
typedef enum { VIS_HIDDEN, VIS_WAIT, VIS_ENTER, VIS_SHOWN, VIS_EXIT } vis_phase_t;
typedef struct {
    int32_t effect, duration, distance, drop, scale;
} vis_motion_t;
enum { VIS_EXCLUSIVE = 1, VIS_STAGGER = 2, VIS_MATRIX_PAGES = 3 };
typedef struct {
    vis_motion_t enter, exit;
    int32_t mix, grow, shrink;
    uint32_t group, mode, enter_delay, exit_delay;
    union { uint32_t stagger, page_rank; }; // SCN word 26, selected by mode.
    bool fit, modal;
    // Paint the initial pose with the modal, defer independent animation to on_show.
    void (*on_modal_enter)(unsigned id,uint32_t now);
    // Optional prerequisite on the same frame clock, before the enter delay.
    uint32_t (*before_enter)(unsigned id, uint32_t now);
    // Local state cleanup on own or ancestor hide, including interrupted exits.
    void (*on_hide)(unsigned id);
    void (*on_show)(unsigned id,uint32_t now);
} vis_spec_t;
vis_ctx_t *vis_create(unsigned count);
bool vis_register(vis_ctx_t *ctx, unsigned id, unsigned parent, lv_obj_t *obj, const vis_spec_t *spec);
void vis_set(vis_ctx_t *ctx, unsigned id, vis_source_t src, bool value);
void vis_commit(vis_ctx_t *ctx, uint32_t now);
void vis_tick(vis_ctx_t *ctx, uint32_t now);
void vis_unregister(vis_ctx_t *ctx, unsigned id);
void vis_destroy(vis_ctx_t *ctx);
void vis_style_begin(vis_ctx_t *ctx, unsigned id);
void vis_style_end(vis_ctx_t *ctx, unsigned id);
unsigned vis_active(const vis_ctx_t *ctx);
bool vis_animating(const vis_ctx_t *ctx, uint32_t now);
vis_phase_t vis_phase(const vis_ctx_t *ctx, unsigned id);
