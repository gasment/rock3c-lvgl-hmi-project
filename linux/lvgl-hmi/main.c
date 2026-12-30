#define _POSIX_C_SOURCE 200809L

#include "lvgl.h"
#include "ui_timers.h"
#include "transition_gl.h"
#include "binding_router.h"
#include <sys/resource.h>
#include "scene.h"
#include "model3d.h"
#include "resources.h"
#include "corners.h"
#include "handoff.h"
#include "src/drivers/opengles/lv_opengles_pbuffer.h"
#include "glad/gles2.h"
#include "src/drivers/opengles/lv_opengles_egl_private.h"

#include <errno.h>
#include <math.h>
#include <fcntl.h>
#include <linux/input.h>
#include "touch_source.h"
#include <unistd.h>
#include <inttypes.h>
#include <poll.h>
#include <signal.h>
#include <sys/select.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <xf86drm.h>
#include <xf86drmMode.h>

#if LV_USE_DRAW_SW || !LV_USE_DRAW_NANOVG || !LV_LINUX_DRM_USE_EGL
#error This test requires NanoVG and DRM/EGL with software drawing disabled
#endif

static volatile sig_atomic_t stop_requested;
static lv_obj_t *test_markers[4];
static int test_marker_count = 1;
static int touch_fd = -1;
static int touch_logical_w, touch_logical_h;
static touch_source_t touch_source;
static int touch_max_x = 799, touch_max_y = 1279;
static bool status_mode;
static lv_obj_t *status_containers[2];
static lv_obj_t *status_screen;
static lv_obj_t *status_summary;
static int binding_fd=-1;
static bool native_scene;
static hmi_scene_t scene;
static bool managed, fading, first_submit, first_pending, first_presented;
static bool binding_ready;
static unsigned live_changes;
static lv_obj_t *status_buttons[2];
static int status_current = 0;
static int status_target = 0;
static int status_base_x = 40;
static int status_base_y = 110;
static int status_btn_x[2];
static int status_btn_y = 24;
static bool status_switching;
static bool unified_poll;
static bool render_ahead, input_priority;
static unsigned pointer_deferrals;
static bool status_live, status_motion;
static uint32_t metric_from[64], metric_to[64];
static uint64_t motion_start, motion_due;
static unsigned motion_frames;
#define LIVE_MOTION_MS 84u
static unsigned live_batches, live_active_batches;
static uint64_t live_due;
#define LIVE_PERIOD_MS 100u
static lv_display_t *measured_display;
static unsigned max_held_buffers, ahead_frames;
static bool display_dirty = true;
static lv_indev_t *touch_indev;
static unsigned transition_id;
static uint64_t touch_release_us, touch_observed_us, transition_trigger_us;
static uint64_t transition_input_us, transition_callback_us;
static uint64_t refresh_started_us, swap_finished_us, refresh_wait_us;
static bool in_measured_refresh;
static bool transition_touch;
static bool final_frame;
static bool recording;
static bool kms_monotonic;
static unsigned empty_refreshes, poll_calls, poll_drm, poll_touch, poll_timeout;

typedef struct {
    unsigned transition, fb, seq;
    uint64_t trigger_us, submit_us, flip_us;
    uint64_t input_us, callback_us, render_us, swap_us, drm_wait_us;
    unsigned motions;
    bool touch, final;
} frame_sample_t;

static frame_sample_t samples[8192];
static unsigned sample_count;
static frame_sample_t pending_sample;
#include "performance.inc"
#include "touch_timing.inc"

int lvgl_test_drm_dispatch(lv_display_t *display);
void lvgl_test_drm_pipeline(lv_display_t *display, bool enabled);
unsigned lvgl_test_drm_held_buffers(lv_display_t *display);
static uint64_t status_switch_start;
static uint64_t status_auto_last;
static bool status_auto;
static int status_parts = 3;
static bool status_anim_was;
static uint64_t status_anim_first;
static uint64_t status_anim_last;
static unsigned status_anim_frames;
static bool status_single_layer;
static bool status_gpu_layers, status_rotated, capture_switch, mixed_widgets, fast_compositor;
static int status_pressure = 1, status_scene_width, status_scene_height;
static int transition_old_x, transition_new_x;
static float transition_progress;
static int status_width;
static const char *snapshot_path;
static int snapshot_width, snapshot_height;
static int snapshot_taken;
static void snapshot_framebuffer(const char *path, int width, int height);
typedef struct {
    uint64_t total_us;
    uint64_t max_us;
    unsigned calls;
} timing_t;

static int kms_fd = -1;
static unsigned modesets;
static unsigned submissions;
static unsigned last_vblank;
static unsigned missed_vblanks;
static uint64_t first_flip_us;
static timing_t loop_wait, kms_pace, refresh, egl_swap, drm_wait, drm_submit, compositor_cpu;
static PFNEGLSWAPBUFFERSPROC original_egl_swap;
static unsigned page_flips;
static uint64_t previous_flip_us;
static uint64_t longest_flip_gap_us;
static void (*original_page_flip)(int, unsigned, unsigned, unsigned, void *);

int __real_drmModeSetCrtc(int fd, uint32_t crtc, uint32_t fb, uint32_t x, uint32_t y,
                          uint32_t *connectors, int count, drmModeModeInfoPtr mode);
int __real_drmHandleEvent(int fd, drmEventContextPtr context);
int __real_select(int nfds, fd_set *read, fd_set *write, fd_set *except, struct timeval *timeout);
int __real_drmModePageFlip(int fd, uint32_t crtc, uint32_t fb, uint32_t flags, void *data);
int __real_drmModeAtomicCommit(int fd, drmModeAtomicReqPtr req, uint32_t flags, void *user_data);

/* Keep stencil and color precision for NanoVG while removing multisampled
 * scanout resolves. The stock EGL config remains available for A/B tests. */
size_t __real_lv_opengles_egl_display_select_config(lv_display_t *display,
                                                    const lv_egl_config_t *configs, size_t count);
size_t __wrap_lv_opengles_egl_display_select_config(lv_display_t *display,
                                                    const lv_egl_config_t *configs, size_t count)
{
    size_t stock = __real_lv_opengles_egl_display_select_config(display, configs, count);
    if (stock == count || getenv("LVGL_TEST_STOCK_MSAA")) return stock;

    const lv_egl_config_t *reference = &configs[stock];
    for (size_t index = 0; index < count; index++) {
        const lv_egl_config_t *config = &configs[index];
        if (config->samples == 0 && config->stencil == reference->stencil &&
            config->depth == reference->depth &&
            config->r_bits == reference->r_bits && config->g_bits == reference->g_bits &&
            config->b_bits == reference->b_bits && config->a_bits == reference->a_bits &&
            (config->surface_type & EGL_WINDOW_BIT) &&
            (config->renderable_type & EGL_OPENGL_ES2_BIT) &&
            config->max_width >= lv_display_get_horizontal_resolution(display) &&
            config->max_height >= lv_display_get_vertical_resolution(display)) {
            return index;
        }
    }
    return stock;
}

static uint64_t monotonic_us(void)
{
    struct timespec now;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return (uint64_t)now.tv_sec * 1000000 + (uint64_t)now.tv_nsec / 1000;
}

static void measure(timing_t *timing, uint64_t start)
{
    uint64_t elapsed = monotonic_us() - start;
    timing->calls++;
    timing->total_us += elapsed;
    if (elapsed > timing->max_us) timing->max_us = elapsed;
}

static void report_timing(const char *name, const timing_t *timing)
{
    printf("TIMING %s calls=%u total_us=%" PRIu64 " avg_us=%.1f max_us=%" PRIu64 "\n",
           name, timing->calls, timing->total_us,
           timing->calls ? (double)timing->total_us / timing->calls : 0.0, timing->max_us);
}

static EGLBoolean GLAD_API_PTR measured_egl_swap(EGLDisplay display, EGLSurface surface)
{
    if (status_gpu_layers) {
        uint64_t draw_start = monotonic_us();
        transition_gl_draw(status_current,
                           status_switching ? transition_old_x : status_base_x,
                           status_switching ? transition_new_x : status_base_x,
                           status_base_y, status_switching ? transition_progress : 0.0f,
                           status_scene_width, status_scene_height, status_rotated);
        measure(&compositor_cpu, draw_start);
    }
    if(fading && !handoff_draw(monotonic_us()/1000)){
        fading=false;
        first_submit=true;
    }
    if (snapshot_path && (managed ? !fading : (binding_fd<0 || live_batches>=5)) && (!capture_switch || (status_switching && monotonic_us() / 1000 - status_switch_start >= 210)) && !snapshot_taken && snapshot_width > 0 && snapshot_height > 0) {
        snapshot_framebuffer(snapshot_path, snapshot_width, snapshot_height);
        printf("SNAPSHOT %s %dx%d\n", snapshot_path, snapshot_width, snapshot_height);
        snapshot_taken = 1;
    }
    uint64_t start = monotonic_us();
    EGLBoolean result = original_egl_swap(display, surface);
    if (in_measured_refresh) swap_finished_us = monotonic_us();
    measure(&egl_swap, start);
    return result;
}

int __wrap_select(int nfds, fd_set *read, fd_set *write, fd_set *except, struct timeval *timeout)
{
    if (kms_fd < 0 || nfds != kms_fd + 1 || !read || !FD_ISSET(kms_fd, read))
        return __real_select(nfds, read, write, except, timeout);
    if (measured_display) {
        unsigned held = lvgl_test_drm_held_buffers(measured_display);
        if (held > max_held_buffers) max_held_buffers = held;
    }
    uint64_t start = monotonic_us();
    int result = __real_select(nfds, read, write, except, timeout);
    if (in_measured_refresh && !timeout) refresh_wait_us += monotonic_us() - start;
    measure(&drm_wait, start);
    return result;
}

/* Sample on successful submission. A pending buffer can flip while the
 * next one is being drawn, after the finger has already moved or lifted. */
static void performance_submit(void)
{
    if(!perf.end || perf.synthetic || swap_finished_us<=refresh_started_us || refresh_started_us<perf.start)return;
    perf.pending_us=(uint32_t)(swap_finished_us-refresh_started_us);
    perf.pending_demand=perf.demand;
    if(perf.drag_v1){
        float yaw=0,pitch=0;
        unsigned draws=0;
        bool active=scene_model_dragging() && scene_touch_pose(&yaw,&pitch,&draws);
        perf_drag_submit(&perf.drag,refresh_started_us,active,yaw,pitch,draws);
    }
}

int __wrap_drmModePageFlip(int fd, uint32_t crtc, uint32_t fb, uint32_t flags, void *data)
{
    uint64_t start = monotonic_us();
    int result = __real_drmModePageFlip(fd, crtc, fb, flags, data);
    measure(&drm_submit, start);
    if (!result) {
        submissions++;
        timing_submit();
        if(first_submit){first_pending=true;first_submit=false;}
        if(binding_fd>=0) binding_submit();
        performance_submit();
        if (recording) {
            pending_sample = (frame_sample_t){
                .transition = status_switching || final_frame ? transition_id : 0,
                .fb = fb, .submit_us = start, .trigger_us = transition_trigger_us,
                .input_us = transition_input_us, .callback_us = transition_callback_us,
                .render_us = refresh_started_us, .swap_us = swap_finished_us, .drm_wait_us = refresh_wait_us,
                .motions = scene_active_motions(),
                .touch = transition_touch, .final = final_frame
            };
        }
    }
    return result;
}

int __wrap_drmModeAtomicCommit(int fd, drmModeAtomicReqPtr req, uint32_t flags, void *user_data)
{
    uint64_t start = monotonic_us();
    int result = __real_drmModeAtomicCommit(fd, req, flags, user_data);
    measure(&drm_submit, start);
    if (result == 0) {
        if (modesets == 0 && (flags & DRM_MODE_ATOMIC_ALLOW_MODESET)) {
            modesets = 1;
            printf("KMS_MODESET atomic=true hard_rotate=1\n");
        }
        if (flags & DRM_MODE_PAGE_FLIP_EVENT) {submissions++;timing_submit();performance_submit();}
    }
    return result;
}

int __wrap_drmModeSetCrtc(int fd, uint32_t crtc, uint32_t fb, uint32_t x, uint32_t y,
                          uint32_t *connectors, int count, drmModeModeInfoPtr mode)
{
    int result = __real_drmModeSetCrtc(fd, crtc, fb, x, y, connectors, count, mode);
    if (result == 0 && fb && mode) {
        uint64_t value = 0;
        kms_monotonic = drmGetCap(fd, DRM_CAP_TIMESTAMP_MONOTONIC, &value) == 0 && value;
        kms_fd = fd;
        if(mode->clock && mode->htotal && mode->vtotal)
            perf_period_ns=(uint32_t)(((uint64_t)mode->htotal*mode->vtotal*1000000+mode->clock/2)/mode->clock);
        modesets++;
        printf("KMS_MODESET crtc=%u connector=%u mode=%ux%u refresh=%u\n",
               crtc, count ? connectors[0] : 0, mode->hdisplay, mode->vdisplay, mode->vrefresh);
    }
    return result;
}

static void on_page_flip(int fd, unsigned frame, unsigned sec, unsigned usec, void *data)
{
    uint64_t now_us = (uint64_t)sec * 1000000 + usec;
    if (previous_flip_us && now_us > previous_flip_us &&
        now_us - previous_flip_us > longest_flip_gap_us) {
        longest_flip_gap_us = now_us - previous_flip_us;
    }
    if (page_flips) {
        unsigned delta = frame - last_vblank;
        if (delta > 1 && delta < 1000) missed_vblanks += delta - 1;
    } else {
        first_flip_us = now_us;
    }
    last_vblank = frame;
    previous_flip_us = now_us;
    page_flips++;
    if(trace_touch.out)timing_flip(frame,kms_monotonic?now_us:monotonic_us());
    if(first_pending && !first_presented){
        first_presented=true;
        puts("HMI_PRESENTED");
    }
    if(binding_fd>=0) binding_flip(now_us);
    if(perf.pending_us)perf_flip(frame,kms_monotonic?now_us:monotonic_us());
    if (recording && sample_count < sizeof(samples) / sizeof(samples[0])) {
        pending_sample.seq = frame;
        pending_sample.flip_us = now_us;
        samples[sample_count++] = pending_sample;
    }
    original_page_flip(fd, frame, sec, usec, data);
}

int __wrap_drmHandleEvent(int fd, drmEventContextPtr context)
{
    drmEventContext observed = *context;
    if (observed.page_flip_handler) {
        original_page_flip = observed.page_flip_handler;
        observed.page_flip_handler = on_page_flip;
    }
    return __real_drmHandleEvent(fd, &observed);
}

static void on_signal(int signum)
{
    (void)signum;
    stop_requested = 1;
}

static uint64_t monotonic_ms(void)
{
    struct timespec now;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return (uint64_t)now.tv_sec * 1000 + (uint64_t)now.tv_nsec / 1000000;
}

static uint32_t tick_ms(void)
{
    return (uint32_t)monotonic_ms();
}

static void pause_ms(long delay_ms)
{
    struct timespec wait = {.tv_nsec = delay_ms * 1000000};
    nanosleep(&wait, NULL);
}

static lv_obj_t *block(lv_obj_t *parent, int x, int y, int width, int height, uint32_t color)
{
    lv_obj_t *item = lv_obj_create(parent);
    lv_obj_remove_style_all(item);
    lv_obj_set_scrollable(item, false);
    lv_obj_set_pos(item, x, y);
    lv_obj_set_size(item, width, height);
    lv_obj_set_style_bg_color(item, lv_color_hex(color), 0);
    lv_obj_set_style_bg_opa(item, LV_OPA_COVER, 0);
    return item;
}

static void corner_clicked(lv_event_t *e)
{
    const char *name = (const char *)lv_event_get_user_data(e);
    printf("TOUCH_BUTTON=%s\n", name);
}

static void create_corner_buttons(lv_obj_t *screen, int width, int height)
{
    static const char *names[] = {"TL", "TR", "BL", "BR"};
    const int bw = 120, bh = 72, margin = 12;
    const int xs[] = {margin, width - margin - bw, margin, width - margin - bw};
    const int ys[] = {margin, margin, height - margin - bh, height - margin - bh};
    const uint32_t colors[] = {0x1f6feb, 0x2ea043, 0xbf8700, 0xcf222e};
    for (int i = 0; i < 4; i++) {
        lv_obj_t *button = lv_button_create(screen);
        lv_obj_set_pos(button, xs[i], ys[i]);
        lv_obj_set_size(button, bw, bh);
        lv_obj_set_style_radius(button, 10, 0);
        lv_obj_set_style_bg_color(button, lv_color_hex(colors[i]), 0);
        lv_obj_set_style_bg_opa(button, LV_OPA_COVER, 0);
        lv_obj_add_event_cb(button, corner_clicked, LV_EVENT_CLICKED, (void *)names[i]);
        lv_obj_t *label = lv_label_create(button);
        lv_label_set_text(label, names[i]);
        lv_obj_set_style_text_color(label, lv_color_hex(0xffffff), 0);
        lv_obj_center(label);
    }
}

static lv_obj_t *status_box(lv_obj_t *parent, int x, int y, int w, int h, uint32_t color, int radius)
{
    lv_obj_t *box = lv_obj_create(parent);
    lv_obj_remove_style_all(box);
    lv_obj_set_scrollable(box, false);
    lv_obj_set_pos(box, x, y);
    lv_obj_set_size(box, w, h);
    lv_obj_set_style_bg_color(box, lv_color_hex(color), 0);
    lv_obj_set_style_bg_opa(box, LV_OPA_COVER, 0);
    lv_obj_set_style_radius(box, radius, 0);
    return box;
}

static lv_obj_t *status_label(lv_obj_t *parent, const char *text, int x, int y, uint32_t color)
{
    lv_obj_t *label = lv_label_create(parent);
    lv_label_set_text(label, text);
    lv_obj_set_pos(label, x, y);
    lv_obj_set_style_text_color(label, lv_color_hex(color), 0);
    return label;
}

static void status_bar(lv_obj_t *parent, int x, int y, int w, int value, uint32_t color)
{
    lv_obj_t *bar = lv_bar_create(parent);
    lv_obj_set_pos(bar, x, y);
    lv_obj_set_size(bar, w, 10);
    lv_bar_set_range(bar, 0, 100);
    lv_bar_set_value(bar, value, LV_ANIM_OFF);
    lv_obj_set_style_bg_color(bar, lv_color_hex(0x263449), LV_PART_MAIN);
    lv_obj_set_style_bg_opa(bar, LV_OPA_COVER, LV_PART_MAIN);
    lv_obj_set_style_radius(bar, 5, LV_PART_MAIN);
    lv_obj_set_style_bg_color(bar, lv_color_hex(color), LV_PART_INDICATOR);
    lv_obj_set_style_bg_opa(bar, LV_OPA_COVER, LV_PART_INDICATOR);
    lv_obj_set_style_radius(bar, 5, LV_PART_INDICATOR);
}

static lv_obj_t *status_card(lv_obj_t *parent, int x, int y, int w, int h,
                             const char *title, const char *value, int percent, uint32_t color)
{
    lv_obj_t *card = status_box(parent, x, y, w, h, 0x162033, 12);
    lv_obj_set_style_border_width(card, 1, 0);
    lv_obj_set_style_border_color(card, lv_color_hex(0x2a3850), 0);
    lv_obj_t *dot = status_box(card, 14, 16, 28, 28, color, 14);
    lv_obj_t *glyph = status_label(dot, "●", 5, 1, 0xffffff);
    lv_obj_set_style_text_font(glyph, lv_font_get_default(), 0);
    status_label(card, title, 54, 14, 0x9fb2cc);
    lv_obj_t *v = status_label(card, value, 54, 36, 0xf2f7ff);
    lv_obj_set_style_text_font(v, lv_font_get_default(), 0);
    status_bar(card, 54, h - 28, w - 74, percent, color);
    return card;
}

static void status_ring(lv_obj_t *parent, int x, int y, int diameter,
                        int value, uint32_t color)
{
    lv_obj_t *arc = lv_arc_create(parent);
    lv_obj_set_pos(arc, x, y);
    lv_obj_set_size(arc, diameter, diameter);
    lv_arc_set_range(arc, 0, 100);
    lv_arc_set_value(arc, value);
    lv_obj_set_style_arc_width(arc, 4, LV_PART_MAIN);
    lv_obj_set_style_arc_width(arc, 4, LV_PART_INDICATOR);
    lv_obj_set_style_arc_color(arc, lv_color_hex(0x37445a), LV_PART_MAIN);
    lv_obj_set_style_arc_color(arc, lv_color_hex(color), LV_PART_INDICATOR);
    lv_obj_set_style_bg_opa(arc, LV_OPA_TRANSP, LV_PART_KNOB);
}

static void status_signal(lv_obj_t *parent, int x, int y, int value, uint32_t color)
{
    for (int col = 0; col < 5; col++) {
        int height = 3 + col * 3 + (value / 11 + col * 3) % 7;
        status_box(parent, x + col * 8, y - height, 5, height,
                   col * 20 < value ? color : 0x455568, 2);
    }
}

static bool status_item_layout_ok = true;

static void status_live_item(unsigned page, transition_item_type_t type, unsigned reading,
                             int x, int y, int width, int height, uint32_t color)
{
    if (!transition_gl_add_item(page, type, reading, x, y, width, height, color))
        status_item_layout_ok = false;
}

static void status_mixed_power(lv_obj_t *parent, int x, int y, int w, int h,
                               const char *title, const char *value, int level,
                               uint32_t color, int reading)
{
    int kind = reading % 4;
    const uint32_t fills[] = {0x18384a, 0x2b304e, 0x1c413a, 0x392d43};
    lv_obj_t *card = status_box(parent, x, y, w, h, fills[kind], kind == 2 ? 22 : 9);
    lv_obj_set_style_border_width(card, kind == 1 ? 2 : 1, 0);
    lv_obj_set_style_border_color(card, lv_color_hex(color), 0);
    status_label(card, title, 10, 8, 0xb7dbec);
    if (status_live) status_live_item(0, TRANSITION_VALUE, reading, x + 10, y + 28, 24, 15, 0xf5fbff);
    else status_label(card, value, 10, 28, 0xf5fbff);
    switch (kind) {
        case 0:
            if (status_motion) status_live_item(0, TRANSITION_RING, reading, x + w - 54, y + 12, 43, 43, color);
            else status_ring(card, w - 54, 12, 43, level, color);
            break;
        case 1:
            status_signal(card, w - 57, h - 12, level, color);
            break;
        case 2: {
            lv_obj_t *chip = status_box(card, w - 55, 24, 44, 25, color, 12);
            lv_obj_set_style_bg_opa(chip, LV_OPA_60, 0);
            status_label(chip, level > 55 ? "LIVE" : "IDLE", 7, 4, 0xffffff);
            break;
        }
        case 3:
            if (status_motion) status_live_item(0, TRANSITION_BAR, reading, x + 10, y + h - 17, w - 20, 10, color);
            else status_bar(card, 10, h - 17, w - 20, level, color);
            break;
    }
}

static void status_mixed_system(lv_obj_t *row, int x, int y, int width, int index,
                                const char *name, const char *value, uint32_t color)
{
    const uint32_t fills[] = {0x202d3a, 0x36312c, 0x282938, 0x173639};
    int kind = (index / 8 + index) % 4;
    int level = 25 + (index * 11) % 70;
    lv_obj_set_style_bg_color(row, lv_color_hex(fills[kind]), 0);
    lv_obj_set_style_bg_opa(row, kind == 2 ? LV_OPA_70 : LV_OPA_COVER, 0);
    lv_obj_set_style_border_width(row, kind == 3 ? 2 : 1, 0);
    lv_obj_set_style_radius(row, kind == 0 ? 4 : 14, 0);
    status_box(row, 8, 7, 3, 36, color, 2);
    status_label(row, name, 17, 7, 0xd2d8d9);
    if (status_live) status_live_item(1, TRANSITION_VALUE, 32 + index, x + 17, y + 28, 24, 15, 0xffffff);
    else status_label(row, value, 17, 28, 0xffffff);
    switch (kind) {
        case 0:
            if (status_motion) status_live_item(1, TRANSITION_BAR, 32 + index, x + 107, y + 21, width - 121, 10, color);
            else status_bar(row, 107, 21, width - 121, level, color);
            break;
        case 1:
            status_signal(row, width - 62, 39, level, color);
            break;
        case 2: {
            lv_obj_t *pill = status_box(row, width - 70, 13, 58, 25, color, 12);
            lv_obj_set_style_bg_opa(pill, LV_OPA_50, 0);
            status_label(pill, level > 55 ? "ACTIVE" : "READY", 5, 4, 0xffffff);
            break;
        }
        case 3:
            if (status_motion) status_live_item(1, TRANSITION_RING, 32 + index, x + width - 61, y + 7, 38, 38, color);
            else status_ring(row, width - 61, 7, 38, level, color);
            break;
    }
}

static void status_button_style(int index)
{
    if (!status_buttons[index]) return;
    bool active = (index == status_target);
    if(native_scene){lv_obj_set_checked(status_buttons[index],active);return;}
    lv_obj_set_style_bg_color(status_buttons[index], lv_color_hex(active ? 0x2f81f7 : 0x1b273a), 0);
    lv_obj_set_style_border_width(status_buttons[index], active ? 2 : 1, 0);
    lv_obj_set_style_border_color(status_buttons[index], lv_color_hex(active ? 0x79b8ff : 0x33445d), 0);
}

static void status_start_switch(int target, bool touch)
{
    if (target < 0 || target > 1 || target == status_current) return;
    if (status_switching) return;
    status_switching = true;
    transition_id++;
    final_frame = false;
    transition_touch = touch;
    transition_callback_us = monotonic_us();
    transition_trigger_us = touch && touch_release_us ? touch_release_us : transition_callback_us;
    transition_input_us = touch && touch_observed_us ? touch_observed_us : transition_callback_us;
    status_switch_start = monotonic_ms();
    status_target = target;
    lv_obj_clear_flag(status_containers[target], LV_OBJ_FLAG_HIDDEN);
    if (status_single_layer) {
        lv_obj_add_flag(status_containers[target], LV_OBJ_FLAG_HIDDEN);
        lv_obj_set_style_image_opa(status_containers[status_current], 255, 0);
        lv_obj_set_x(status_containers[status_current], status_base_x);
    }
    else {
        lv_obj_clear_flag(status_containers[target], LV_OBJ_FLAG_HIDDEN);
        lv_obj_set_style_image_opa(status_containers[target], 0, 0);
        lv_obj_set_x(status_containers[target], status_base_x + 100);
    }
    status_button_style(0);
    status_button_style(1);
    printf("STATUS_SWITCH target=%s\n", target == 0 ? "POWER" : "SYSTEM");
}

static bool action_navigate(unsigned target,bool touch,uint32_t hold)
{
    if(!scene.views[0] || target>1 || status_switching)return false;
    status_start_switch((int)target,touch);
    if(touch && hold && status_switching){
        // A hold fires before release. Measure from recognition, not the prior tap.
        uint64_t now=monotonic_ms();
        transition_trigger_us=transition_input_us=(now-((uint32_t)now-hold))*1000;
    }
    return true;
}
static void status_clicked(lv_event_t *e)
{
    int target = (int)(lv_uintptr_t)lv_event_get_user_data(e);
    status_start_switch(target, true);
}

static void status_tick(uint64_t now)
{
    if (status_auto && !status_switching && now - status_auto_last > 1600) {
        status_auto_last = now;
        status_start_switch(status_current == 0 ? 1 : 0, false);
    }
    if (!status_switching) return;

    uint64_t elapsed = now >= status_switch_start ? now - status_switch_start : 0;
    float p = elapsed > 450 ? 1.0f : (float)elapsed / 450.0f;
    if (capture_switch && snapshot_path && !snapshot_taken && elapsed >= 210) p = 0.5f;
    float ease = p * p * (3.0f - 2.0f * p);
    int old_index = status_current;
    int new_index = status_target;
    lv_obj_t *old = status_containers[old_index];
    lv_obj_t *next = status_containers[new_index];

    if (status_single_layer) {
        if (ease < 0.5f) {
            lv_obj_set_x(old, status_base_x - (int)(status_width * (ease * 2.0f)));
            lv_obj_set_style_image_opa(old, 255, 0);
            lv_obj_add_flag(next, LV_OBJ_FLAG_HIDDEN);
        }
        else {
            lv_obj_add_flag(old, LV_OBJ_FLAG_HIDDEN);
            lv_obj_clear_flag(next, LV_OBJ_FLAG_HIDDEN);
            lv_obj_set_style_image_opa(next, 255, 0);
            lv_obj_set_x(next, status_base_x + (int)(status_width * (1.0f - (ease - 0.5f) * 2.0f)));
        }
    }
    else {
        transition_old_x = status_base_x - (int)(110.0f * ease);
        transition_new_x = status_base_x + (int)(110.0f * (1.0f - ease));
        transition_progress = (float)(lv_opa_t)(255.0f * ease) / 255.0f;
        if (status_gpu_layers) {
            /* The cached layers change in the compositor, outside LVGL's
             * object geometry. Keep invalidation tied to animation ticks. */
            lv_obj_invalidate(status_screen);
        } else {
            lv_obj_set_x(old, transition_old_x);
            lv_obj_set_style_image_opa(old, (lv_opa_t)(255.0f * (1.0f - ease)), 0);
            lv_obj_set_x(next, transition_new_x);
            lv_obj_set_style_image_opa(next, (lv_opa_t)(255.0f * ease), 0);
        }
    }

    float fly = sinf(p * 3.1415926f);
    lv_obj_set_pos(status_buttons[0], status_btn_x[0] - (int)(58.0f * fly), status_btn_y - (int)(24.0f * fly));
    lv_obj_set_pos(status_buttons[1], status_btn_x[1] + (int)(58.0f * fly), status_btn_y - (int)(24.0f * fly));

    if (p >= 1.0f) {
        lv_obj_add_flag(old, LV_OBJ_FLAG_HIDDEN);
        lv_obj_set_style_image_opa(old, status_gpu_layers ? 0 : 255, 0);
        lv_obj_set_x(old, status_base_x);
        lv_obj_set_x(next, status_base_x);
        lv_obj_set_style_image_opa(next, status_gpu_layers ? 0 : 255, 0);
        lv_obj_clear_flag(next, LV_OBJ_FLAG_HIDDEN);
        status_current = status_target;
        status_switching = false;
        final_frame = true;
        lv_obj_set_pos(status_buttons[0], status_btn_x[0], status_btn_y);
        lv_obj_set_pos(status_buttons[1], status_btn_x[1], status_btn_y);
        status_button_style(0);
        status_button_style(1);
    }
}

static void create_status_scene(lv_display_t *display, int width, int height)
{
    int cw = width - 80;
    int ch = height - (status_pressure > 1 ? 200 : 150);
    lv_obj_t *screen = lv_display_get_screen_active(display);
    status_screen = screen;
    test_marker_count = 0;
    lv_obj_set_scrollable(screen, false);
    if(native_scene){
        uint64_t t=monotonic_us();
        if(!scene_load(screen,&scene,status_clicked)){fprintf(stderr,"SCENE load failed\n");exit(2);}
        lv_obj_update_layout(screen);
        resources_commit();
        printf("SCENE_BUILD elapsed_us=%"PRIu64"\n",monotonic_us()-t);
        if(!scene.views[0]){
            status_motion=false;
            status_auto=false;
            lv_obj_invalidate(screen);
            return;
        }
        for(int i=0;i<2;i++){
            status_containers[i]=scene.views[i];
            status_buttons[i]=scene.buttons[i];
            if(!status_buttons[i]){fprintf(stderr,"SCENE missing navigation button\n");exit(2);}
            status_btn_x[i]=lv_obj_get_x(status_buttons[i]);
            status_btn_y=lv_obj_get_y(status_buttons[i]);
            status_button_style(i);
        }
        status_base_x=lv_obj_get_x(scene.views[0]);
        status_base_y=lv_obj_get_y(scene.views[0]);
        cw=status_width=lv_obj_get_width(scene.views[0]);
        ch=lv_obj_get_height(scene.views[0]);
        if(cw!=lv_obj_get_width(scene.views[1])||ch!=lv_obj_get_height(scene.views[1]))exit(2);
        status_scene_width=width;
        status_scene_height=height;
        status_single_layer=false;
        goto cache_views;
    }
    lv_obj_set_style_bg_color(screen, lv_color_hex(0x0b1220), 0);
    lv_obj_set_style_bg_opa(screen, LV_OPA_COVER, 0);
    status_box(screen, 0, 0, width, height, 0x0b1220, 0);
    if(status_parts == -2) {
        block(screen, 100, 100, 300, 160, 0xff0000);
        lv_obj_invalidate(screen);
        return;
    }
    if(status_parts < 0) { lv_obj_invalidate(screen); return; }

    status_label(screen, "STATUS  /  ROCK 3C", 170, 26, 0xe7effc);
    status_summary=status_label(screen, "power & system overview", 170, 54, 0x7286a3);

    if (status_parts == 0) {
        create_corner_buttons(screen, width, height);
        status_label(screen, "tap corners to calibrate touch", 170, height - 28, 0x61718d);
        lv_obj_invalidate(screen);
        return;
    }

    status_btn_x[0] = width - 560;
    status_btn_x[1] = width - 390;
    const char *button_text[] = {"POWER", "SYSTEM"};
    for (int i = 0; i < 2; i++) {
        status_buttons[i] = lv_button_create(screen);
        lv_obj_set_pos(status_buttons[i], status_btn_x[i], status_btn_y);
        lv_obj_set_size(status_buttons[i], 150, 56);
        lv_obj_set_style_radius(status_buttons[i], 12, 0);
        lv_obj_set_style_border_width(status_buttons[i], 1, 0);
        lv_obj_t *label = lv_label_create(status_buttons[i]);
        lv_label_set_text(label, button_text[i]);
        lv_obj_set_style_text_color(label, lv_color_hex(0xffffff), 0);
        lv_obj_center(label);
        lv_obj_add_event_cb(status_buttons[i], status_clicked, LV_EVENT_CLICKED, (void *)(lv_uintptr_t)i);
    }
    status_button_style(0);
    status_button_style(1);

    status_scene_width = width;
    status_scene_height = height;
    status_base_x = 40;
    status_base_y = 110;
    status_width = cw;
    const char *layers = getenv("LVGL_TEST_STATUS_LAYERS");
    status_single_layer = layers ? strcmp(layers, "single") == 0 :
                          !status_live && (int64_t)cw * ch * 2 > (int64_t)width * height;
    for (int c = 0; c < 2; c++) {
        lv_obj_t *box = status_box(screen, status_base_x, status_base_y, cw, ch, 0x111b2d, 16);
        lv_obj_set_style_border_width(box, 1, 0);
        lv_obj_set_style_border_color(box, lv_color_hex(0x243454), 0);
        lv_obj_set_style_pad_all(box, 0, 0);
        status_containers[c] = box;
    }

    lv_obj_t *power = status_containers[0];
    status_label(power, "POWER", 24, 18, 0xf2f7ff);
    status_label(power, "input / output rail", 24, 44, 0x7286a3);
    if(status_parts >= 2) {
    const char *power_titles[] = {"MAIN", "12V", "5V", "3V3", "USB", "FAN", "AUX1", "AUX2", "AUX3", "AUX4", "AUX5", "AUX6"};
    const char *power_values[] = {"230 V", "12.1 V", "5.02 V", "3.31 V", "1.4 A", "42 %", "OK", "OK", "OK", "OK", "OK", "OK"};
    const uint32_t power_colors[] = {0x2f81f7, 0x3fb950, 0xd29922, 0xdb6d28, 0xa371f7, 0x39c5cf, 0x2f81f7, 0x3fb950, 0xd29922, 0xdb6d28, 0xa371f7, 0x39c5cf};
    int cols = status_pressure > 1 ? status_pressure + 2 : 3;
    int rows = status_pressure > 1 ? 5 : 4;
    int card_w = (cw - 48 - (cols - 1) * 12) / cols;
    int step_y = status_pressure > 1 ? (ch - 96) / rows : 122;
    for (int i = 0; i < cols * rows; i++) {
        int col = i % cols, row = i / cols, metric = i % 12;
        const int x = 24 + col * (card_w + 12), y = 78 + row * step_y;
        const int level = 35 + (i * 7) % 60;
        if (mixed_widgets)
            status_mixed_power(power, x, y, card_w, step_y - 14, power_titles[metric],
                               power_values[metric], level, power_colors[metric], i);
        else
            status_card(power, x, y, card_w, step_y - 14, power_titles[metric],
                        power_values[metric], level, power_colors[metric]);
    }
    printf("STATUS_POWER cards=%d\n", cols * rows);
    if (status_motion) {
        status_label(power, "MAIN", cw - 170, 30, 0xf2f7ff);
        status_live_item(0, TRANSITION_RING, 0, cw - 105, 16, 52, 52, 0x2f81f7);
    } else {
        lv_obj_t *arc = lv_arc_create(power);
        lv_obj_set_pos(arc, cw - 180, 18);
        lv_obj_set_size(arc, 96, 96);
        lv_arc_set_range(arc, 0, 100);
        lv_arc_set_value(arc, 68);
        lv_obj_set_style_arc_color(arc, lv_color_hex(0x22324a), LV_PART_MAIN);
        lv_obj_set_style_arc_color(arc, lv_color_hex(0x2f81f7), LV_PART_INDICATOR);
        lv_obj_set_style_bg_opa(arc, LV_OPA_TRANSP, LV_PART_KNOB);
        status_label(power, "68%", cw - 142, 55, 0xf2f7ff);
    }
    }

    lv_obj_t *system = status_containers[1];
    lv_obj_add_flag(system, LV_OBJ_FLAG_HIDDEN);
    status_label(system, "SYSTEM", 24, 18, 0xf2f7ff);
    status_label(system, "kernel / services / thermal", 24, 44, 0x7286a3);
    if(status_parts >= 3) {
    const char *sys_rows[] = {"CPU", "MEM", "GPU", "THERMAL", "STORAGE", "NETWORK", "SERVICES", "UPTIME"};
    const char *sys_values[] = {"34 %", "51 %", "22 %", "48 C", "61 %", "1.2 MB/s", "18 up", "04:21"};
    const uint32_t sys_colors[] = {0x2f81f7, 0x3fb950, 0xa371f7, 0xd29922, 0xdb6d28, 0x39c5cf, 0x2f81f7, 0x7286a3};
    int sys_cols = status_pressure;
    int sys_count = sys_cols * 8;
    int sys_width = (cw - 48 - (sys_cols - 1) * 12) / sys_cols;
    for (int i = 0; i < sys_count; i++) {
        int metric = i % 8, y = 84 + metric * 62;
        int x = 24 + i / 8 * (sys_width + 12);
        lv_obj_t *row = status_box(system, x, y, sys_width, 52, 0x162033, 10);
        lv_obj_set_style_border_width(row, 1, 0);
        lv_obj_set_style_border_color(row, lv_color_hex(0x2a3850), 0);
        if (mixed_widgets) {
            status_mixed_system(row, x, y, sys_width, i, sys_rows[metric], sys_values[metric], sys_colors[metric]);
            continue;
        }
        status_label(row, sys_rows[metric], 16, 15, 0x9fb2cc);
        status_label(row, sys_values[metric], sys_width - (sys_cols == 1 ? 122 : 106), 15, 0xf2f7ff);
        int bar_x = sys_cols == 1 ? 190 : 98;
        int bar_width = sys_width - (sys_cols == 1 ? 342 : 216);
        status_bar(row, bar_x, 21, bar_width, 25 + (i * 11) % 70, sys_colors[metric]);
    }
    for (int i = 0; i < 4; i++) {
        status_box(system, cw - 270 + (i % 2) * 120, 18 + (i / 2) * 30, 108, 24,
                   sys_colors[i], 7);
        status_label(system, "NOMINAL", cw - 260 + (i % 2) * 120, 22 + (i / 2) * 30, 0xffffff);
    }

    }
    /* Cache each heavy container as one texture. The switch animation then
     * moves/fades two images instead of re-tessellating ~100 NanoVG paths. */
cache_views: ;
    const lv_draw_buf_t *shots[2] = {0};
    for (int c = 0; c < 2; c++) {
        lv_obj_t *orig = status_containers[c];
        lv_obj_clear_flag(orig, LV_OBJ_FLAG_HIDDEN);
        lv_obj_update_layout(orig);
        uint64_t started_us = monotonic_us();
        lv_draw_buf_t *shot = lv_snapshot_take(orig, LV_COLOR_FORMAT_ARGB8888);
        printf("LAYER_PREPARE index=%d elapsed_us=%llu\n", c,
               (unsigned long long)(monotonic_us() - started_us));
        if (!shot) {
            printf("STATUS_SNAPSHOT_FAIL index=%d\n", c);
            continue;
        }
        shots[c] = shot;
        lv_obj_t *img = lv_image_create(screen);
        lv_image_set_src(img, shot);
        lv_image_set_inner_align(img, LV_IMAGE_ALIGN_TOP_LEFT);
        lv_obj_set_pos(img, status_base_x, status_base_y);
        lv_obj_set_size(img, cw, ch);
        lv_obj_set_style_clip_corner(img, true, 0);
        if (c == 1) lv_obj_add_flag(img, LV_OBJ_FLAG_HIDDEN);
        status_containers[c] = img;
        lv_obj_delete(orig);
        printf("STATUS_SNAPSHOT_OK index=%d size=%ux%u\n", c, (unsigned)cw, (unsigned)ch);
    }

    const char *compositor = getenv("LVGL_TEST_STATUS_COMPOSITOR");
    if (status_live && !compositor) compositor = "gpu";
    lv_display_rotation_t rotation = lv_display_get_rotation(display);
    status_rotated = rotation == LV_DISPLAY_ROTATION_270;
    fast_compositor = compositor && strcmp(compositor, "gpu-fast") == 0;
    if (status_pressure > 1 && !status_single_layer && compositor &&
        (fast_compositor || strcmp(compositor, "gpu") == 0) &&
        (status_rotated || rotation == LV_DISPLAY_ROTATION_0)) {
        status_gpu_layers = status_item_layout_ok && transition_gl_init(shots[0], shots[1], fast_compositor, status_live, status_motion);
        if (status_gpu_layers) {
            lv_obj_set_style_image_opa(status_containers[0], 0, 0);
            lv_obj_set_style_image_opa(status_containers[1], 0, 0);
        }
    }
    printf("STATUS_COMPOSITOR=%s pressure=%d system_rows=%d\n",
           status_gpu_layers ? compositor : "lvgl", status_pressure, status_pressure * 8);
    printf("STATUS_WIDGETS=%s\n", mixed_widgets ? "mixed" : "uniform");
    if(native_scene){lv_obj_invalidate(screen);return;}
    create_corner_buttons(screen, width, height);
    status_label(screen, "tap corners to calibrate touch", 170, height - 28, 0x61718d);
    lv_obj_invalidate(screen);
}

static void map_touch(int raw_x, int raw_y, int *x, int *y)
{
    /* Final installation: LV_DISPLAY_ROTATION_270, no flips.
     * Raw GT9271 is native 800x1280; inverse of the 270-degree transform. */
    int lx = (touch_logical_w - 1) - raw_y * (touch_logical_w - 1) / (touch_max_y > 0 ? touch_max_y : 1);
    int ly = raw_x * (touch_logical_h - 1) / (touch_max_x > 0 ? touch_max_x : 1);
    if (lx < 0) lx = 0;
    if (ly < 0) ly = 0;
    if (lx >= touch_logical_w) lx = touch_logical_w - 1;
    if (ly >= touch_logical_h) ly = touch_logical_h - 1;
    *x = lx;
    *y = ly;
}

static bool next_touch_frame(void)
{
    if (touch_fd >= 0) {
        struct input_event event;
        ssize_t got = 0;
        bool begin=false;
        while ((got = read(touch_fd, &event, sizeof(event))) == (ssize_t)sizeof(event)) {
            touch_frame_t frame = touch_feed(&touch_source, &event);
            if(event.type==EV_ABS && event.code==ABS_MT_TRACKING_ID && event.value>=0){
                uint64_t slots=touch_source.gate.slots;
                if(slots&(slots-1))scene_swipe_cancel();
            }
            begin=frame==TS_BEGIN;
            if(frame!=TS_WAIT){
                uint64_t now=monotonic_us();
                uint64_t when=(uint64_t)event.input_event_sec*1000000+event.input_event_usec;
                if(!when || when>now || now-when>=10000000)when=now;
                uint64_t slots=touch_source.gate.slots;
                scene_touch_clock(when,(slots&(slots-1))!=0);
                if(perf.drag_v1)perf_drag_input(&perf.drag,when,frame==TS_MOVE && !(slots&(slots-1)));
                timing_input(frame,now,when);
                if(frame==TS_END){touch_release_us=when;touch_observed_us=now;}
            }
            if (frame == TS_CANCEL) {
                scene_swipe_cancel();
                scene_touch_cancel();
                lv_indev_reset(touch_indev, NULL);
                // Feed RELEASED after clearing the target. LVGL retains
                // prev_state across reset and would swallow the next press.
                return true;
            }
            if (frame != TS_WAIT) break;
        }
        if (got < 0 && errno != EAGAIN && errno != EWOULDBLOCK) {
            fprintf(stderr, "touch read error: %s\n", strerror(errno));
        }
        if (got == (ssize_t)sizeof(event)) {
            lv_point_t logical = {.x = touch_source.x, .y = touch_source.y};
            lv_display_rotate_point(lv_indev_get_display(touch_indev), &logical);
            uint64_t slots=touch_source.gate.slots;
            if(scene_swipe_sample(logical.x,logical.y,begin,!touch_source.down,(slots&(slots-1))!=0)){
                scene_touch_cancel();
                lv_indev_reset(touch_indev,NULL);
            }
            if(!trace_touch.out && !scene_sensitive())printf("TOUCH_RAW=%d,%d LOGICAL=%d,%d %s\n", touch_source.x, touch_source.y,
                   (int)logical.x, (int)logical.y, touch_source.down ? "DOWN" : "UP");
            return true;
        }
    }
    return false;
}

static void touch_read(lv_indev_t *indev, lv_indev_data_t *data)
{
    if (lv_indev_get_mode(indev) != LV_INDEV_MODE_EVENT) next_touch_frame();
    /* LVGL applies the display rotation to these raw native coordinates. */
    data->point.x = touch_source.x;
    data->point.y = touch_source.y;
    data->state = touch_source.down ? LV_INDEV_STATE_PRESSED : LV_INDEV_STATE_RELEASED;
    data->continue_reading = false;
}

/* Event mode reads one SYN_REPORT at a time. Preserve motion and release
 * order, with a budget so continuous input cannot starve KMS dispatch. */
static void dispatch_touch(void)
{
    struct pollfd touch = {.fd = touch_fd, .events = POLLIN};
    for (int i = 0; i < 8; ++i) {
        if (next_touch_frame()) lv_indev_read(touch_indev);
        if (!touch_source.down || poll(&touch, 1, 0) <= 0 || !(touch.revents & POLLIN)) break;
    }
}

static void setup_touch(lv_display_t *display)
{
    const char *path = getenv("LVGL_TEST_TOUCH_DEV");
    if (!path || !*path) path = "/dev/input/event9";
    touch_logical_w = lv_display_get_horizontal_resolution(display);
    touch_logical_h = lv_display_get_vertical_resolution(display);
    touch_fd = open(path, O_RDONLY | O_NONBLOCK | O_CLOEXEC);
    if (touch_fd < 0) {
        fprintf(stderr, "TOUCH_DEV=%s open failed: %s\n", path, strerror(errno));
        return;
    }
    struct input_absinfo abs_x, abs_y;
    if (ioctl(touch_fd, EVIOCGABS(ABS_MT_POSITION_X), &abs_x) == 0 && abs_x.maximum > 0)
        touch_max_x = abs_x.maximum;
    if (ioctl(touch_fd, EVIOCGABS(ABS_MT_POSITION_Y), &abs_y) == 0 && abs_y.maximum > 0)
        touch_max_y = abs_y.maximum;
    printf("TOUCH_DEV=%s logical=%dx%d raw_max=%d,%d\n", path, touch_logical_w, touch_logical_h,
           touch_max_x, touch_max_y);
    if (!hmi_input_open(&touch_source.gate, touch_fd)) {
        perror("touch input gate");
        close(touch_fd);
        touch_fd = -1;
        return;
    }
    lv_indev_t *indev = lv_indev_create();
    touch_indev = indev;
    lv_indev_set_type(indev, LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(indev, touch_read);
    lv_indev_set_display(indev, display);
}

static lv_obj_t *create_scene(lv_display_t *display, int width, int height)
{
    lv_obj_t *screen = lv_display_get_screen_active(display);
    lv_obj_set_scrollable(screen, false);
    lv_obj_set_style_bg_color(screen, lv_color_hex(0x102030), 0);
    lv_obj_set_style_bg_opa(screen, LV_OPA_COVER, 0);

    lv_obj_t *label = lv_label_create(screen);
    lv_label_set_text(label, "LVGL 9.6  |  NanoVG / OpenGL ES");
    lv_obj_set_style_text_color(label, lv_color_hex(0xffffff), 0);
    lv_obj_align(label, LV_ALIGN_TOP_MID, 0, height / 16);

    const uint32_t colors[] = {0xef233c, 0x2dcc70, 0x2488ef};
    for (int index = 0; index < 3; index++) {
        int left = index * width / 3 + width / 24;
        lv_obj_t *swatch = block(screen, left, height / 5, width / 4,
                                 height / 4, colors[index]);
        lv_obj_set_style_radius(swatch, 20, 0);
    }

    const char *blocks = getenv("LVGL_TEST_BLOCKS");
    test_marker_count = (blocks && strcmp(blocks, "4") == 0) ? 4 : 1;
    for (int i = 0; i < test_marker_count; i++) {
        int y = test_marker_count == 1 ? height * 3 / 5 :
                height * (52 + i * 13) / 100;
        int marker_height = test_marker_count == 1 ? height / 10 : height / 13;
        test_markers[i] = block(screen, width / 12, y, width / 12,
                                marker_height, 0xffbe3b);
        lv_obj_set_style_radius(test_markers[i], 12, 0);
    }
    create_corner_buttons(screen, width, height);
    return test_markers[0];
}

static int pixel_matches(lv_draw_buf_t *pixels, int x, int y, uint32_t wanted)
{
    const uint8_t *pixel = lv_draw_buf_goto_xy(pixels, x, y);
    uint32_t rgb = ((uint32_t)pixel[2] << 16) | ((uint32_t)pixel[1] << 8) | pixel[0];
    printf("PIXEL x=%d y=%d rgb=%06" PRIx32 " expected=%06" PRIx32 "\n", x, y, rgb, wanted);
    return rgb == wanted;
}

static int edge_blend_count(lv_draw_buf_t *pixels, int x0, int y0, int x1, int y1,
                            uint32_t background, uint32_t foreground)
{
    int count = 0;
    for (int y = y0; y < y1; y++) {
        for (int x = x0; x < x1; x++) {
            const uint8_t *pixel = lv_draw_buf_goto_xy(pixels, x, y);
            uint32_t rgb = ((uint32_t)pixel[2] << 16) | ((uint32_t)pixel[1] << 8) | pixel[0];
            if (rgb != background && rgb != foreground) count++;
        }
    }
    return count;
}

static int verify_pixels(lv_display_t *display, lv_obj_t *marker, int width, int height)
{
    lv_draw_buf_t *pixels = lv_draw_buf_create(width, height, LV_COLOR_FORMAT_XRGB8888, LV_STRIDE_AUTO);
    if (!pixels) return 0;

    int passed = 0;
    lv_refr_now(display);
    if (lv_opengles_pbuffer_read_to_draw_buf(display, pixels) == LV_RESULT_OK) {
        passed = pixel_matches(pixels, width / 6, height / 3, 0xef233c);
        passed &= pixel_matches(pixels, width / 2, height / 3, 0x2dcc70);
        passed &= pixel_matches(pixels, width * 5 / 6, height / 3, 0x2488ef);
        passed &= pixel_matches(pixels, width / 8, height * 13 / 20, 0xffbe3b);
        int left = width / 24;
        int top = height / 5;
        printf("EDGE_BLEND corner_pixels=%d\n",
               edge_blend_count(pixels, left - 2, top - 2, left + 30, top + 30,
                                0x102030, 0xef233c));
    }
    lv_obj_set_x(marker, width * 3 / 4);
    lv_refr_now(display);
    if (lv_opengles_pbuffer_read_to_draw_buf(display, pixels) == LV_RESULT_OK) {
        passed &= pixel_matches(pixels, width / 8, height * 13 / 20, 0x102030);
        passed &= pixel_matches(pixels, width * 19 / 24, height * 13 / 20, 0xffbe3b);
    } else {
        passed = 0;
    }

    lv_draw_buf_destroy(pixels);
    return passed;
}

static int validate_egl(void)
{
    const GLubyte *renderer = glGetString(GL_RENDERER);
    const GLubyte *version = glGetString(GL_VERSION);
    if (!renderer || !version) {
        fputs("No active OpenGL ES context\n", stderr);
        return 0;
    }
    printf("LVGL=%d.%d.%d draw=NanoVG software_draw=disabled\n",
           LVGL_VERSION_MAJOR, LVGL_VERSION_MINOR, LVGL_VERSION_PATCH);
    const char * nvg_aa = getenv("LVGL_TEST_NVG_ANTIALIAS");
    const char * hard = getenv("LVGL_TEST_HARD_ROTATE");
    printf("NVG_ANTIALIAS=%d\n", nvg_aa && strcmp(nvg_aa, "1") == 0);
    printf("HARD_ROTATE=%d\n", hard && strcmp(hard, "1") == 0);
    printf("GPU_ROTATE=%s\n", getenv("LVGL_TEST_GPU_ROTATE") ? getenv("LVGL_TEST_GPU_ROTATE") : "0");
    printf("GL_RENDERER=%s\nGL_VERSION=%s\n", renderer, version);
    GLint samples = 0;
    glGetIntegerv(GL_SAMPLES, &samples);
    printf("GL_SAMPLES=%d\n", samples);
    return strstr((const char *)version, "OpenGL ES") != NULL;
}

static int wait_for_pending_flip(void)
{
    if (kms_fd < 0 || submissions == page_flips) return 1;
    struct pollfd descriptor = {.fd = kms_fd, .events = POLLIN};
    uint64_t start = monotonic_us();
    int ready = poll(&descriptor, 1, 250);
    measure(&kms_pace, start);
    if (stop_requested) return 0;
    if (ready <= 0 || !(descriptor.revents & POLLIN)) {
        fprintf(stderr, "Timed out or failed waiting for KMS page-flip event (poll=%d, revents=%d)\n",
                ready, descriptor.revents);
        return 0;
    }
    /* LVGL still owns event dispatch and GBM buffer release in its next flush. */
    return 1;
}

static void snapshot_framebuffer(const char *path, int width, int height)
{
    size_t row = (size_t)width * 4;
    uint8_t *pixels = malloc(row * (size_t)height);
    if (!pixels) return;
    glPixelStorei(GL_PACK_ALIGNMENT, 1);
    glReadPixels(0, 0, width, height, GL_RGBA, GL_UNSIGNED_BYTE, pixels);
    FILE *file = fopen(path, "wb");
    if (file) {
        fprintf(file, "P6\n%d %d\n255\n", width, height);
        for (int y = height - 1; y >= 0; y--) {
            const uint8_t *src = pixels + (size_t)y * row;
            for (int x = 0; x < width; x++) fwrite(src + x * 4, 1, 3, file);
        }
        fclose(file);
    }
    free(pixels);
}

/* Track recent draw+swap peaks, excluding the explicit KMS wait. Keep a
 * small input polling window even for expensive frames. */
static unsigned frame_cost_us = 5500;
static void refresh_once(lv_display_t *display)
{
    unsigned before = submissions;
    unsigned before_modesets = modesets;
    uint64_t start = monotonic_us();
    refresh_started_us = start;
    swap_finished_us = 0;
    refresh_wait_us = 0;
#ifdef HMI_MODEL_WIDGET
    models_frame();
#endif
    in_measured_refresh = true;
    lv_refr_now(display);
    in_measured_refresh = false;
    if(swap_finished_us>start){
        unsigned sample=(unsigned)LV_MIN(swap_finished_us-start,12500u);
        frame_cost_us=LV_MAX(sample,frame_cost_us-frame_cost_us/80);
    }
    measure(&refresh, start);
    if (before == submissions && before_modesets == modesets) empty_refreshes++;
    if (before != submissions || before_modesets != modesets) final_frame = false;
}

static void update_status_readings(uint64_t now)
{
    if (!status_live || (binding_fd<0 && now < live_due)) return;

    uint32_t values[64] = {0};
    binding_ready=false;
    if(binding_fd>=0 && !binding_take(values)) return;
    live_batches++;
    if(binding_fd<0) for (unsigned i = 0; i < 64; i++) {
        if (i == 30 || i == 31) continue;
        values[i] = (i * 53 + live_batches * (3 + i % 11)) % 1000;
    }
    for(unsigned i=0;i<64;i++) if(values[i]!=metric_to[i]) live_changes++;
    if (status_motion) {
        for (unsigned i = 0; i < 64; i++) {
            metric_from[i] = live_batches == 1 ? values[i] : metric_to[i];
            metric_to[i] = values[i];
        }
        motion_start = now;
        motion_due = now;
    } else transition_gl_set_values(values);
    if (status_switching) live_active_batches++;
    /* The active side and the incoming side share this generation. */
    live_due = now + LIVE_PERIOD_MS;
    lv_obj_invalidate(status_screen);
}

static void update_status_motion(uint64_t now, bool ahead)
{
    uint64_t sample = now + (ahead ? 16 : 0);
    if (!motion_due || sample < motion_due) return;

    uint64_t elapsed = sample - motion_start;
    float p = elapsed >= LIVE_MOTION_MS ? 1.0f : (float)elapsed / LIVE_MOTION_MS;
    float ease = p * p * (3.0f - 2.0f * p);
    uint32_t values[64];
    for (unsigned i = 0; i < 64; i++) {
        unsigned level = (unsigned)((float)metric_from[i] +
                         ((float)metric_to[i] - metric_from[i]) * ease + 0.5f);
        values[i] = metric_to[i] | (level << 10);
    }
    transition_gl_set_values(values);
    motion_frames++;
    motion_due = p < 1.0f ? now + 16 : 0;
    if (motion_due > motion_start + LIVE_MOTION_MS) motion_due = motion_start + LIVE_MOTION_MS;
    lv_obj_invalidate(status_screen);
}

static bool poll_status(lv_display_t *display, unsigned seconds)
{
    uint64_t stop_ms = managed ? UINT64_MAX : monotonic_ms() + seconds * 1000u;
    uint64_t animation_due = 0;
    uint64_t timer_due = 0;
    if (touch_indev) lv_indev_set_mode(touch_indev, LV_INDEV_MODE_EVENT);
    lv_display_add_event_cb(display, ui_request_refresh, LV_EVENT_REFR_REQUEST, &display_dirty);
    lv_timer_t *refr = lv_display_get_refr_timer(display);
    measured_display = display;
    live_due = 0;
    const char *input_mode = getenv("LVGL_TEST_INPUT_PRIORITY");
    input_priority = !input_mode || strcmp(input_mode, "0") != 0;
    const char *ahead_mode = getenv("LVGL_TEST_RENDER_AHEAD");
    render_ahead = !getenv("LVGL_TEST_HARD_ROTATE") &&
                   (!ahead_mode || strcmp(ahead_mode, "0") != 0);
    if (render_ahead) lvgl_test_drm_pipeline(display, true);

    bool prepare_images=managed;
    const char *perf_env=getenv("HMI_PERF_FD");
    if(perf_env && atoi(perf_env)>=3)perf_fd=atoi(perf_env);
    uint64_t perf_check=0;
    timing_open();
    while (!stop_requested) {
        uint64_t now = monotonic_ms();
        if(trace_touch.out)timing_flush(now*1000,false);
        if (now >= stop_ms) break;
        if(perf_fd>=0 && (now>=perf_check || perf.end)){
            perf_control(monotonic_us());
            perf_check=now+25;
        }
        if (input_priority && touch_indev) {
            struct pollfd touch = {.fd = touch_fd, .events = POLLIN};
            if (poll(&touch, 1, 0) > 0 && (touch.revents & POLLIN)) {
                poll_touch++;
                dispatch_touch();
                now = monotonic_ms();
            }
        }
        uint32_t action_delay=scene_action_tick((uint32_t)now,action_navigate);
        hmi_corner_commit();
        resources_commit();
        if(prepare_images && !fading && scene_prefetch_ready()){
            scene_prepare_gpu();
            resources_prepare_gpu();
            prepare_images=false;
        }
        uint32_t movie_delay=resources_tick((uint32_t)monotonic_ms());
        timer_due=ui_timer_deadline(refr,now,timer_due);

        bool pending = submissions != page_flips;
        /* Use the free back buffer for ongoing animations regardless of the
         * data source. Never force an idle repaint or queue past a gesture. */
        bool ahead = render_ahead && pending &&
                     (status_switching || motion_due || scene_active_motions() || binding_ready || scene_touch_pending() || (movie_delay!=UINT32_MAX && display_dirty));
        if (ahead && !input_priority && touch_indev) {
            struct pollfd touch = {.fd = touch_fd, .events = POLLIN};
            if (poll(&touch, 1, 0) > 0 && (touch.revents & POLLIN)) {
                poll_touch++;
                dispatch_touch();
            }
        }
        /* Budget from the last flip. A held pointer must not drain the
         * pipeline when measured rendering costs more than 6 ms. */
        uint64_t gesture_due = UINT64_MAX;
        uint32_t wait_ms = input_priority && ahead ? scene_action_wait_ms() : 0;
        if (wait_ms) {
            gesture_due = now + wait_ms;
            ahead = false;
        } else if (input_priority && touch_source.down && ahead) {
            if (previous_flip_us && (motion_due || status_switching || scene_active_motions() || scene_touch_pending() || movie_delay!=UINT32_MAX))
                gesture_due = previous_flip_us / 1000 + LV_MIN(10u,(15000u-frame_cost_us)/1000u);
            if (now < gesture_due) {
                ahead = false;
                pointer_deferrals++;
            } else gesture_due = UINT64_MAX;
        }
        if (ahead || (!pending && now >= animation_due)) {
            bool was_animating = status_switching;
            status_tick(now + (ahead ? 16 : 0));
            if (was_animating || status_switching) animation_due = now + 16;
        }
        if (!pending || ahead) {
            /* Sample on each drawable frame, even when continuously rendering
             * ahead without entering poll() to receive a binding wakeup. */
            if (scene_active_motions()) scene_tick_motions((uint32_t)now);
            update_status_readings(now);
            if (status_motion) update_status_motion(now, ahead);
            if(fading)lv_obj_invalidate(status_screen);
            if(scene_touch_pending())scene_touch_frame(monotonic_us());
            if(perf.end)perf_before_draw(display,monotonic_us(),display_dirty,
                display_dirty && (motion_due || status_switching || scene_animating(lv_tick_get()) ||
                (movie_delay!=UINT32_MAX && resources_full_rate(perf_period_ns))));
        }
        if ((!pending || ahead) && display_dirty) {
            display_dirty = false;
            if (ahead) ahead_frames++;
            refresh_once(display);
            continue;
        }

        // Binding updates below the timer pass can also arm native animations.
        uint64_t due = timer_due < stop_ms ? timer_due : stop_ms;
        if(trace_touch.out && trace_touch.stop_us){
            uint64_t next=trace_touch.flush_us?LV_MIN(trace_touch.flush_us,trace_touch.stop_us):trace_touch.stop_us;
            due=LV_MIN(due,(next+999)/1000);
        }
        if(perf.end && perf_deadline()<due)due=perf_deadline();
        if(lv_timer_get_time_until_next()==0 && due>now+1)due=now+1;
        if(action_delay!=UINT32_MAX && now+action_delay<due)due=now+action_delay;
        if(movie_delay!=UINT32_MAX && now+movie_delay<due)due=now+movie_delay;
        if (gesture_due < due) due = gesture_due;
        /* A clamped or quantized camera can stay clean even though the
         * current sample still has a bounded correction to settle. */
        if(!pending && scene_touch_pending())
            due=LV_MIN(due,now+(perf_period_ns+500000)/1000000);
        /* A quantized pose may still be clean just after drawing. Budget
         * the next tick from the last render, not from the end of its
         * flip wait. Allow a half-frame retry while pipelining. Long
         * delays and holds retain the normal 16 ms idle cadence. */
        if (scene_active_motions()) {
            uint64_t last = refresh_started_us / 1000;
            uint64_t next = last + (ahead ? 8 : 16);
            if (next <= now) next = last + 16;
            if (next <= now) next = now + 16;
            if (next < due) due = next;
        }
        if (!pending) {
            if (status_live && binding_fd<0 && live_due < due) due = live_due;
            if (motion_due && motion_due < due) due = motion_due;
            uint64_t status_due = status_switching ? animation_due :
                                  status_auto ? status_auto_last + 1601 : stop_ms;
            if (status_due < due) due = status_due;
        }
        struct pollfd fds[] = {{.fd = kms_fd, .events = POLLIN},
                               {.fd = touch_fd, .events = POLLIN},
                               {.fd = binding_ready ? -1 : binding_fd, .events = POLLIN},
                               {.fd = scene_action_fd(), .events = POLLIN},
                               {.fd = resources_fd(), .events = POLLIN},
                               {.fd = hmi_corner_fd(), .events = POLLIN},
                               {.fd = perf_fd, .events = POLLIN}};
        poll_calls++;
        int timeout=due==UINT64_MAX ? -1 : due<=now ? 0 : (int)LV_MIN(due-now,INT32_MAX);
        int ready = poll(fds, sizeof(fds)/sizeof(fds[0]), timeout);
        if (ready < 0 && errno == EINTR) continue;
        if (ready < 0 || ((fds[0].revents | fds[1].revents) & (POLLERR | POLLNVAL | POLLHUP))) {
            perror("status poll");
            return false;
        }
        if (!ready) poll_timeout++;
        if(fds[6].revents)perf_check=0;
        if(fds[2].revents & POLLIN) binding_ready=true;
        if (input_priority && (fds[1].revents & POLLIN)) {
            poll_touch++;
            dispatch_touch();
        }
        if (fds[0].revents & POLLIN) {
            poll_drm++;
            if (lvgl_test_drm_dispatch(display) <= 0) return false;
            animation_due = 0;
        }
        if (!input_priority && (fds[1].revents & POLLIN)) {
            poll_touch++;
            dispatch_touch();
        }
    }
    return true;
}

static void drain_final_flip(lv_display_t *display)
{
    if (kms_fd < 0 || submissions == page_flips) return;
    struct pollfd fd = {.fd = kms_fd, .events = POLLIN};
    if (poll(&fd, 1, 250) > 0 && (fd.revents & POLLIN))
        lvgl_test_drm_dispatch(display);
}

static void report_presented_frames(void)
{
    unsigned active = 0, missed = 0, groups = 0, final = 0;
    unsigned last_id = 0, last_seq = 0;
    uint64_t last_us = 0, max_gap = 0;
    if (status_live) {
        printf("STATUS_LIVE metrics=62 interval_ms=%u batches=%u active_batches=%u values_changed=%u\n",
               LIVE_PERIOD_MS, live_batches, live_active_batches, live_changes);
    }
    if (status_motion)
        printf("STATUS_MOTION duration_ms=%u frames=%u\n", LIVE_MOTION_MS, motion_frames);
    printf("INPUT_PRIORITY enabled=%d deferrals=%u\n", input_priority, pointer_deferrals);
    printf("BUFFER_PIPELINE ahead=%d ahead_frames=%u peak_held=%u\n",
           render_ahead, ahead_frames, max_held_buffers);
    printf("POLL_SUMMARY loop=%s calls=%u drm=%u touch=%u timeout=%u refresh=%u empty=%u\n",
           unified_poll ? "unified" : "old", poll_calls, poll_drm, poll_touch, poll_timeout,
           refresh.calls, empty_refreshes);
    const bool trace_frames = getenv("HMI_TRACE_FRAMES") != NULL;
    if(trace_frames){
        struct rusage usage;
        if(getrusage(RUSAGE_SELF,&usage)==0)
            printf("VIS_COST user_us=%ld sys_us=%ld rss_kb=%ld\n",
                usage.ru_utime.tv_sec*1000000L+usage.ru_utime.tv_usec,
                usage.ru_stime.tv_sec*1000000L+usage.ru_stime.tv_usec,usage.ru_maxrss);
    }
    for (unsigned i = 0; i < sample_count; i++) {
        const frame_sample_t *sample = &samples[i];
        if(trace_frames)printf("VIS_FRAME seq=%u flip=%" PRIu64 " submit=%" PRIu64 " render=%" PRIu64
                               " swap=%" PRIu64 " active=%u transition=%u\n",
                               sample->seq,sample->flip_us,sample->submit_us,sample->render_us,
                               sample->swap_us,sample->motions,sample->transition);
        if (!sample->transition) continue;
        active++;
        if (sample->final) final++;
        if (sample->transition != last_id) {
            groups++;
            if (kms_monotonic && sample->flip_us >= sample->trigger_us) {
                printf("FIRST_PRESENT id=%u source=%s latency_us=%" PRIu64 "\n",
                       sample->transition, sample->touch ? "touch" : "auto",
                       sample->flip_us - sample->trigger_us);
                if (sample->input_us >= sample->trigger_us && sample->callback_us >= sample->input_us &&
                    sample->render_us >= sample->callback_us && sample->swap_us >= sample->render_us &&
                    sample->submit_us >= sample->swap_us && sample->flip_us >= sample->submit_us) {
                    printf("FIRST_STAGES id=%u source=%s dispatch_us=%" PRIu64 " callback_us=%" PRIu64
                           " schedule_us=%" PRIu64 " render_swap_us=%" PRIu64
                           " swap_submit_us=%" PRIu64 " explicit_drm_wait_us=%" PRIu64
                           " submit_present_us=%" PRIu64 "\n",
                           sample->transition, sample->touch ? "touch" : "auto",
                           sample->input_us - sample->trigger_us,
                           sample->callback_us - sample->input_us,
                           sample->render_us - sample->callback_us,
                           sample->swap_us - sample->render_us,
                           sample->submit_us - sample->swap_us, sample->drm_wait_us,
                           sample->flip_us - sample->submit_us);
                }
            }
        } else {
            unsigned delta = sample->seq - last_seq;
            if (delta > 1) missed += delta - 1;
            if (sample->flip_us > last_us && sample->flip_us - last_us > max_gap)
                max_gap = sample->flip_us - last_us;
        }
        printf("FRAME_PRESENT id=%u fb=%u seq=%u submit_us=%" PRIu64 " flip_us=%" PRIu64 " final=%d\n",
               sample->transition, sample->fb, sample->seq, sample->submit_us,
               sample->flip_us, sample->final);
        last_id = sample->transition;
        last_seq = sample->seq;
        last_us = sample->flip_us;
    }
    printf("ACTIVE_KMS groups=%u final=%u frames=%u missed=%u max_gap_us=%" PRIu64
           " unmatched=%u monotonic=%d\n",
           groups, final, active, missed, max_gap, submissions - page_flips, kms_monotonic);
}

static int run_drm(lv_display_t *display, lv_obj_t *marker, int width, unsigned seconds, const char *pacing)
{
    LV_UNUSED(marker);
    int legacy = strcmp(pacing, "legacy") == 0;
    int paced = strcmp(pacing, "kms") == 0;
    uint64_t start = monotonic_ms();
    uint64_t next_frame = start;
    int ok = 1;

    unified_poll = status_mode && paced && !getenv("LVGL_TEST_STATUS_OLD_LOOP");
    // The legacy fixed trace is only for standalone benchmarks or explicit logging.
    recording = status_mode && (!managed || getenv("HMI_TRACE_FRAMES"));
    printf("FRAME_PACING=%s\n", pacing);
    original_egl_swap = glad_eglSwapBuffers;
    glad_eglSwapBuffers = measured_egl_swap;
    if (unified_poll) ok = poll_status(display, seconds);
    while (!unified_poll && !stop_requested && monotonic_ms() - start < seconds * 1000u) {
        hmi_corner_commit();
        resources_commit();
        if (touch_fd >= 0) lv_timer_handler();
        if (status_mode) {
            static bool status_first_frame = true;
            if (status_first_frame) {
                lv_obj_invalidate(status_screen);
                status_first_frame = false;
            }
            status_tick(monotonic_ms());
        }
        if (paced && !wait_for_pending_flip()) {
            ok = stop_requested;
            break;
        }
        uint64_t now = monotonic_ms();
        if (legacy && now < next_frame) {
            uint64_t sleep_start = monotonic_us();
            pause_ms(1);
            measure(&loop_wait, sleep_start);
            continue;
        }

        for (int i = 0; i < test_marker_count; i++) {
            unsigned phase = (unsigned)((now - start + (uint64_t)i * 500) % 2000);
            unsigned distance = phase <= 1000 ? phase : 2000 - phase;
            int marker_x = width / 12 + (int)(distance * (unsigned)(width * 3 / 4) / 1000);
            lv_obj_set_x(test_markers[i], marker_x);
        }
        refresh_once(display);
        if (status_mode) {
            bool anim = status_switching;
            if (anim) {
                if (!status_anim_was) {
                    status_anim_first = monotonic_us();
                    status_anim_frames = 0;
                }
                status_anim_last = monotonic_us();
                status_anim_frames++;
            }
            else if (status_anim_was) {
                double span = (double)(status_anim_last - status_anim_first) / 1e6;
                printf("STATUS_ANIM frames=%u span=%.3f fps=%.2f\n", status_anim_frames, span,
                       span > 0.0 ? (status_anim_frames - 1) / span : 0.0);
            }
            status_anim_was = anim;
        }
        next_frame = now + 16;
    }

    if (status_mode && status_anim_was) {
        double span = (double)(status_anim_last - status_anim_first) / 1e6;
        printf("STATUS_ANIM frames=%u span=%.3f fps=%.2f\n", status_anim_frames, span,
               span > 0.0 ? (status_anim_frames - 1) / span : 0.0);
    }
    if (status_mode) {
        drain_final_flip(display);
        timing_flush(0,true);
        report_presented_frames();
        resources_report();
        hmi_corner_report();
        measured_display = NULL;
    }
    glad_eglSwapBuffers = original_egl_swap;
    uint64_t run_ms = monotonic_ms() - start;
    uint64_t flip_span_us = previous_flip_us - first_flip_us;
    double flip_fps = flip_span_us ? (double)(page_flips - 1) * 1000000 / flip_span_us : 0.0;
    printf("KMS_SUMMARY modesets=%u submissions=%u page_flips=%u fps=%.2f missed_vblanks=%u "
           "max_flip_gap_us=%" PRIu64 " elapsed_ms=%" PRIu64 "\n",
           modesets, submissions, page_flips, flip_fps, missed_vblanks, longest_flip_gap_us, run_ms);
    report_timing("legacy_sleep", &loop_wait);
    report_timing("kms_pace", &kms_pace);
    report_timing("lv_refr_now", &refresh);
    report_timing("egl_swap", &egl_swap);
    report_timing("compositor_cpu", &compositor_cpu);
    report_timing("drm_select", &drm_wait);
    report_timing("drm_submit", &drm_submit);
    return ok && modesets > 0 && page_flips > 1;
}

int main(int argc, char **argv)
{
    int offscreen = argc == 2 && strcmp(argv[1], "--offscreen") == 0;
    unsigned seconds = 10;
    if (!offscreen && (argc == 4 || argc == 5) && strcmp(argv[1], "--drm") == 0) {
        char *end;
        errno = 0;
        unsigned long value = strtoul(argv[3], &end, 10);
        if (errno == 0 && end != argv[3] && *end == '\0' && value >= 1 && value <= 60)
            seconds = (unsigned)value;
        else
            argc = 0;
    }
    const char *pacing = argc == 5 ? argv[4] : "kms";
    if (!offscreen && (argc < 3 || argc > 5 || strcmp(argv[1], "--drm") != 0 ||
        (strcmp(pacing, "kms") && strcmp(pacing, "legacy") && strcmp(pacing, "uncapped")))) {
        fputs("Usage: lvgl96-drm-test --offscreen | --drm /dev/dri/cardN [seconds [kms|legacy|uncapped]]\n", stderr);
        return 2;
    }

    setvbuf(stdout, NULL, _IOLBF, 0);
    signal(SIGINT, on_signal);
    signal(SIGTERM, on_signal);
    lv_init();
    lv_tick_set_cb(tick_ms);

    lv_display_t *display = offscreen ? lv_opengles_pbuffer_create(1280, 800) : lv_linux_drm_create();
    if (!display) {
        fputs("Display initialization failed\n", stderr);
        return 1;
    }
    if (!offscreen && lv_linux_drm_set_file(display, argv[2], -1) != LV_RESULT_OK) {
        fputs("DRM initialization failed; check the connector and DRM master ownership\n", stderr);
        return 1;
    }
    if (getenv("LVGL_TEST_DIRECT_RENDER")) {
        lv_display_set_render_mode(display, LV_DISPLAY_RENDER_MODE_DIRECT);
        printf("RENDER_MODE=DIRECT\n");
    }
    const char *gpu_rotation = getenv("LVGL_TEST_GPU_ROTATE");
    if (gpu_rotation && (strcmp(gpu_rotation, "90") == 0 || strcmp(gpu_rotation, "270") == 0)) {
        lv_display_set_rotation(display, strcmp(gpu_rotation, "90") == 0 ? LV_DISPLAY_ROTATION_90 : LV_DISPLAY_ROTATION_270);
#if LV_DRAW_TRANSFORM_USE_MATRIX
        lv_display_set_matrix_rotation(display, true);
        const char *flip = getenv("LVGL_TEST_GPU_FLIP");
        if (flip && strcmp(flip, "both") == 0) {
            lv_display_set_matrix_flip(display, true, true);
            printf("MATRIX_FLIP=both\n");
        }
        printf("MATRIX_ROTATION=1\n");
#else
        printf("MATRIX_ROTATION=0\n");
#endif
    }
    if (!validate_egl()) return 1;

    int width = lv_display_get_horizontal_resolution(display);
    int height = lv_display_get_vertical_resolution(display);
    const char *status_env = getenv("LVGL_TEST_STATUS_SCENE");
    native_scene=getenv("HMI_NATIVE_SCENE")!=NULL;
    status_mode = native_scene || (status_env && strcmp(status_env, "1") == 0);
    status_auto = getenv("LVGL_TEST_STATUS_AUTO") != NULL;
    const char *pressure = getenv("LVGL_TEST_STATUS_PRESSURE");
    if (pressure) {
        int requested = atoi(pressure);
        if (requested >= 1 && requested <= 4) status_pressure = requested;
    }
    capture_switch = getenv("LVGL_TEST_SNAPSHOT_AT_SWITCH") != NULL;
    status_live = status_mode && getenv("LVGL_TEST_STATUS_LIVE");
    const char *motion = getenv("LVGL_TEST_STATUS_MOTION");
    status_motion = status_live && (!motion || strcmp(motion, "0") != 0);
    if (status_live) status_pressure = 4;
    mixed_widgets = status_live || (status_pressure > 1 && getenv("LVGL_TEST_STATUS_MIXED_WIDGETS"));
    const char *parts_env = getenv("LVGL_TEST_STATUS_PARTS");
    if(parts_env) status_parts = atoi(parts_env);
    lv_obj_t *marker = NULL;
    if (status_mode && getenv("LVGL_TEST_STATUS_USE_OLD")) {
        marker = create_scene(display, width, height);
    }
    else if (status_mode) {
        create_status_scene(display, width, height);
        status_auto_last = monotonic_ms();
        if(getenv("LVGL_TEST_STATUS_NOTICK")) status_mode = false;
        printf("STATUS_SCENE=1 AUTO=%d PARTS=%d SINGLE_LAYER=%d\n", status_auto ? 1 : 0, status_parts,
               status_single_layer ? 1 : 0);
    }
    else {
        marker = create_scene(display, width, height);
    }
    snapshot_path = getenv("LVGL_TEST_SNAPSHOT");
    snapshot_width = lv_display_get_original_horizontal_resolution(display);
    snapshot_height = lv_display_get_original_vertical_resolution(display);
    printf("BLOCKS=%d\n", test_marker_count);
    if (status_live && ((!status_gpu_layers && (!native_scene||scene.views[0])) || !status_mode || status_parts != 3 ||
                        strcmp(pacing, "kms") != 0 || getenv("LVGL_TEST_STATUS_OLD_LOOP"))) {
        fputs("STATUS_LIVE requires the full Status scene and unified KMS GLES compositor\n", stderr);
        if (status_gpu_layers) transition_gl_destroy();
        lv_display_delete(display);
        return 2;
    }
    if (!offscreen && getenv("LVGL_TEST_TOUCH")) setup_touch(display);
    if(getenv("HMI_BINDING_PIPE")){
        if(!status_live || (!native_scene&&!status_summary) || (binding_fd=binding_open(status_summary))<0) return 2;
    }
    managed=getenv("HMI_MANAGED_SCENE")!=NULL;
    if(managed){
        struct pollfd data={.fd=binding_fd,.events=POLLIN};
        if(binding_fd<0 || poll(&data,1,-1)<=0)return 4;
        if(resources_fd()>=0){
            update_status_readings(monotonic_ms());
            lv_obj_update_layout(lv_screen_active());
            resources_commit();
        }
        scene_prepare_gpu();
        resources_prepare_gpu();
        puts("HMI_PREPARED");
        char go;
        if(read(3,&go,1)!=1 || go!='g' || !handoff_begin())return 5;
        close(3);
        fading=true;
    }
    int passed =
#ifdef HMI_MODEL_WIDGET
                 offscreen && native_scene && getenv("HMI_MODEL_CHECK") ? models_check(display,snapshot_path) :
#endif
                 offscreen ? verify_pixels(display, marker, width, height) :
                 run_drm(display, marker, width, seconds, pacing);

#ifdef HMI_MODEL_WIDGET
    models_shutdown();
#endif
    if (offscreen) {
        lv_opengles_pbuffer_t *pbuffer = lv_opengles_pbuffer_get_handle(display);
        lv_display_delete(display);
        lv_opengles_pbuffer_destroy(pbuffer);
        printf("OFFSCREEN_RESULT %s\n", passed ? "PASS" : "FAIL");
    } else {
        if (status_gpu_layers) transition_gl_destroy();
        lv_display_delete(display);
        printf("DRM_RESULT %s\n", passed ? "PASS" : "FAIL");
    }
    if(binding_fd>=0) {
        binding_report();
        if(!live_batches) return 3;
    }
    return passed ? 0 : 1;
}
