#ifndef LV_CONF_H
#define LV_CONF_H

#define LV_COLOR_DEPTH 32
#define LV_USE_STDLIB_MALLOC LV_STDLIB_CLIB
#define LV_USE_STDLIB_STRING LV_STDLIB_CLIB
#define LV_USE_STDLIB_SPRINTF LV_STDLIB_CLIB

#define LV_USE_LOG 1
#define LV_LOG_LEVEL LV_LOG_LEVEL_WARN
#define LV_LOG_PRINTF 1

#define LV_USE_MATRIX 1
#define LV_USE_FREETYPE 1
#define LV_DRAW_TRANSFORM_USE_MATRIX 1
#define LV_USE_FLOAT 1
#define LV_USE_NANOVG 1
#define LV_USE_3DTEXTURE 1
#define LV_USE_DRAW_NANOVG 1
/* Match the existing 32 x 32 atlas slots. Oversized glyphs also count. */
#ifndef LV_NANOVG_LETTER_CACHE_CNT
#define LV_NANOVG_LETTER_CACHE_CNT 1024
#endif
/* NanoVG renders simple layers to GPU framebuffers. Avoid replaying the
 * subtree once per small software-renderer strip. Cap at one panel in RGBA. */
#define LV_DRAW_LAYER_SIMPLE_BUF_SIZE (1280U * 800U * 4U)
#define LV_USE_SNAPSHOT 1
#define LV_USE_DRAW_SW 0
#define LV_USE_OPENGLES 1
#define LV_USE_OPENGLES_PBUFFER 1

#define LV_USE_LINUX_DRM 1
#define LV_LINUX_DRM_AUTO_BACKEND 0
#define LV_LINUX_DRM_BACKEND LV_LINUX_DRM_BACKEND_EGL

#endif
