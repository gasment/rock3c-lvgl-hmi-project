#include "backdrop_cache.h"
#include "src/draw/nanovg/lv_draw_nanovg_private.h"
#include "src/draw/nanovg/lv_nanovg_utils.h"
#include "src/libs/nanovg/nanovg_gl_utils.h"

/* One retained GPU surface for the scene's single modal mask. All calls run
 * on the LVGL/GLES thread. Never capture the tint, popup or system layer. */
static struct {
    lv_draw_nanovg_unit_t *unit;
    lv_obj_t *mask;
    NVGLUframebuffer *fb;
    int width, height;
    lv_display_rotation_t rotation;
    bool valid;
} cache;

static volatile struct {
    unsigned builds, hits, covers, fallbacks, allocations, preheated;
} backdrop_stats;

void hmi_backdrop_init(lv_draw_nanovg_unit_t *unit)
{
    cache.unit = unit;
}

static bool reserve(NVGcontext *vg, int w, int h)
{
    if(cache.fb && cache.width == w && cache.height == h) return true;
    cache.valid = false;
    if(cache.fb) nvgluDeleteFramebuffer(cache.fb);
    cache.fb = nvgluCreateFramebuffer(vg, w, h, NVG_IMAGE_NEAREST, NVG_TEXTURE_RGBA);
    if(!cache.fb) return false;
    cache.width = w;
    cache.height = h;
    backdrop_stats.allocations++;
    return true;
}

/* Compile the blur shader and allocate the working surfaces before handoff.
 * Both passes are offscreen: cache -> scratch -> cache. Never mark these
 * throwaway pixels valid or sample the screen during scene construction. */
void hmi_backdrop_prepare(lv_display_t *display)
{
    lv_draw_nanovg_unit_t *u = cache.unit;
    if(!u || !u->blur_state || u->is_started || cache.valid) return;
    int w = lv_display_get_original_horizontal_resolution(display);
    int h = lv_display_get_original_vertical_resolution(display);
    if(!reserve(u->vg, w, h)) return;
    NVGLUblurParams params = {.radius = 1, .quality = NVGLU_BLUR_QUALITY_NORMAL};
    if(nvgluBlurRegion(u->blur_state, u->vg, cache.fb, 0, 0, w, h, &params, cache.fb) == 0)
        backdrop_stats.preheated++;
}

void hmi_backdrop_set(lv_obj_t *mask)
{
    cache.valid = false;
    cache.mask = mask;
}

void hmi_backdrop_destroy(void)
{
    hmi_backdrop_set(NULL);
    if(cache.fb) nvgluDeleteFramebuffer(cache.fb);
    cache.fb = NULL;
    cache.unit = NULL;
}

static bool full(const lv_area_t *a, int w, int h)
{
    return a->x1 == 0 && a->y1 == 0 && a->x2 == w - 1 && a->y2 == h - 1;
}

/* LVGL clips in logical coordinates, NanoVG filters the physical surface.
 * Only claim coverage for a complete, untransformed top-layer mask. */
static bool eligible(lv_display_t *display, lv_layer_t *layer, const lv_area_t *clip)
{
    if(layer->user_data || lv_obj_get_parent(cache.mask) != lv_display_get_layer_top(display) ||
       lv_obj_is_hidden(cache.mask)) return false;
    int w = lv_display_get_horizontal_resolution(display);
    int h = lv_display_get_vertical_resolution(display);
    lv_area_t a;
    lv_obj_get_coords(cache.mask, &a);
    return full(&a, w, h) && full(clip, w, h) &&
           full(&layer->buf_area, lv_display_get_original_horizontal_resolution(display),
                                 lv_display_get_original_vertical_resolution(display));
}

lv_obj_t *hmi_backdrop_cover(lv_display_t *display, lv_layer_t *layer)
{
    if(!cache.valid) return NULL;
    if(!eligible(display, layer, &layer->_clip_area) ||
       cache.rotation != lv_display_get_rotation(display) ||
       cache.width != lv_area_get_width(&layer->buf_area) ||
       cache.height != lv_area_get_height(&layer->buf_area)) {
        cache.valid = false;
        return NULL;
    }
    backdrop_stats.covers++;
    return cache.mask;
}

bool hmi_backdrop_draw(lv_draw_task_t *task, const lv_draw_blur_dsc_t *dsc, const lv_area_t *area)
{
    if(!cache.mask || dsc->base.obj != cache.mask || dsc->base.part != LV_PART_MAIN) return false;
    lv_display_t *display = lv_obj_get_display(cache.mask);
    lv_layer_t *layer = task->target_layer;
    if(!eligible(display, layer, &task->clip_area) ||
       !full(area, lv_display_get_horizontal_resolution(display), lv_display_get_vertical_resolution(display))) {
        cache.valid = false;
        backdrop_stats.fallbacks++;
        return false;
    }

    lv_draw_nanovg_unit_t *u = (lv_draw_nanovg_unit_t *)task->draw_unit;
    int w = lv_area_get_width(&layer->buf_area);
    int h = lv_area_get_height(&layer->buf_area);
    if(!cache.valid) {
        lv_nanovg_end_frame(u);
        if(!reserve(u->vg, w, h)) {
            backdrop_stats.fallbacks++;
            return false;
        }
        NVGLUblurParams params = {
            .radius = dsc->blur_radius,
            .quality = dsc->quality == LV_BLUR_QUALITY_SPEED ? NVGLU_BLUR_QUALITY_SPEED : NVGLU_BLUR_QUALITY_NORMAL
        };
        if(nvgluBlurRegion(u->blur_state, u->vg, NULL, 0, 0, w, h, &params, cache.fb) != 0) {
            backdrop_stats.fallbacks++;
            return false;
        }
        cache.rotation = lv_display_get_rotation(display);
        cache.valid = true;
        backdrop_stats.builds++;
        nvgBeginFrame(u->vg, w, h, 1.0f);
        u->is_started = true;
    } else {
        backdrop_stats.hits++;
    }

    /* The texture is already rotated. NVGLU sets FLIPY and premultiplied
     * alpha on framebuffer images. Replay at exactly one texel per pixel. */
    NVGcontext *vg = u->vg;
    nvgReset(vg);
    nvgShapeAntiAlias(vg, 0);
    nvgGlobalCompositeOperation(vg, NVG_COPY);
    nvgBeginPath(vg);
    nvgRect(vg, 0, 0, w, h);
    nvgFillPaint(vg, nvgImagePattern(vg, 0, 0, w, h, 0, lv_nanovg_fb_get_image_handle(cache.fb), 1));
    nvgFill(vg);
    return true;
}
