#pragma once
#include "lvgl.h"

#if LV_USE_DRAW_NANOVG
#include "src/draw/nanovg/lv_draw_nanovg_private.h"
#include "src/draw/nanovg/lv_nanovg_image_cache.h"
#include "src/draw/nanovg/lv_nanovg_utils.h"
#include "src/misc/lv_text_private.h"

lv_draw_nanovg_unit_t *hmi_prefetch_unit(void);
void hmi_prefetch_layers(int w, int h, bool pair);
void hmi_prefetch_glyph(lv_draw_nanovg_unit_t *u, const lv_font_t *font, uint32_t letter);
#endif
