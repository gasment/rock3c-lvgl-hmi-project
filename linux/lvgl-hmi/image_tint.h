#pragma once
#include "lvgl.h"

/* USER1 is the immutable resource bit. USER2 belongs to still SVGs only. */
#define HMI_STATIC_SVG LV_IMAGE_FLAGS_USER2

/* csslv image_tint packs AARRGGBB. Zero restores original pixels, 1 is
 * transparent. Alpha modulates coverage, never the RGB replacement ratio. */
static inline void hmi_tint_image(lv_draw_image_dsc_t *d, int32_t tint) {
    if(!tint) return;
    uint32_t argb = (uint32_t)tint;
    d->recolor = lv_color_hex(argb & 0xffffffu);
    d->recolor_opa = LV_OPA_COVER;
    d->opa = (lv_opa_t)((d->opa * (argb >> 24) + 127) / 255);
}
