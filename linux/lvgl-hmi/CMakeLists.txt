cmake_minimum_required(VERSION 3.18)
project(rock3c_lvgl_hmi LANGUAGES C CXX)

include(FetchContent)
if(POLICY CMP0135)
    cmake_policy(SET CMP0135 NEW)
endif()
set(LV_BUILD_CONF_PATH "${CMAKE_CURRENT_SOURCE_DIR}/lv_conf.h" CACHE FILEPATH "" FORCE)
set(LV_BUILD_INSTALL OFF CACHE BOOL "" FORCE)
set(CONFIG_LV_BUILD_DEMOS OFF CACHE BOOL "" FORCE)
set(CONFIG_LV_BUILD_EXAMPLES OFF CACHE BOOL "" FORCE)
set(CONFIG_LV_USE_THORVG OFF CACHE BOOL "" FORCE)
set(LV_FETCH_DEPENDENCIES OFF CACHE BOOL "" FORCE)
set(CONFIG_LV_USE_LINUX_DRM ON CACHE BOOL "" FORCE)
set(CONFIG_LV_LINUX_DRM_USE_EGL ON CACHE BOOL "" FORCE)
set(CONFIG_LV_LINUX_DRM_USE_GBM ON CACHE BOOL "" FORCE)
FetchContent_Declare(lvgl
    URL https://codeload.github.com/lvgl/lvgl/tar.gz/refs/tags/v9.6.0
    URL_HASH SHA256=b20ee3acc1bba13c62d854f9ebd62e4c51e0b443b1e0225892e86442defa84df
    PATCH_COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-antialias.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/drm-poll.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/matrix-flip.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-readback.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-motion.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-immutable.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-corners.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-layers.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-atlas.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-vertex.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-line.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-backdrop.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-nested-layers.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-batch.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/fit-layout.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/size-motion.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-masked-fill.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-layer-height.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-overlap.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-glyph-upload.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-gradient.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-crossfade.patch"
    COMMAND patch -p1 -i "${CMAKE_CURRENT_SOURCE_DIR}/nanovg-movie-mix.patch")
FetchContent_MakeAvailable(lvgl)
file(STRINGS "${lvgl_SOURCE_DIR}/src/core/lv_obj_pos.c" size_motion REGEX "if[(]hmi_resolved_size[)]")
if(NOT size_motion)
    message(FATAL_ERROR "Apply size-motion.patch in the independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_draw_nanovg_image.c" movie_mix REGEX "NVG_LIGHTER")
if(NOT movie_mix)
    message(FATAL_ERROR "Apply nanovg-movie-mix.patch after nanovg-crossfade.patch in the independent product copy.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/libs/nanovg/nanovg_gl.h" blend_image REGEX "NSVG_SHADER_BLENDIMG")
if(NOT blend_image)
    message(FATAL_ERROR "Apply nanovg-crossfade.patch after nanovg-gradient.patch in the independent product copy.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_draw_nanovg_fill.c" gradient_fill REGEX "hmi_gradient_paint")
if(NOT gradient_fill)
    message(FATAL_ERROR "Apply nanovg-gradient.patch in an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_nanovg_utils.c" glyph_upload REGEX "hmi_upload_glyph_rows\\(u\\);")
if(NOT glyph_upload)
    message(FATAL_ERROR "Apply nanovg-glyph-upload.patch after nanovg-overlap.patch in an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_draw_nanovg.c" overlap REGEX "void hmi_prefetch_layers")
if(NOT overlap)
    message(FATAL_ERROR "Apply nanovg-overlap.patch after nanovg-layer-height.patch in an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_draw_nanovg_image.c" layer_height REGEX "img_ofs_y -= tex_h")
if(NOT layer_height)
    message(FATAL_ERROR "Apply nanovg-masked-fill.patch and nanovg-layer-height.patch in order to an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_draw_nanovg.c" masked_fill REGEX "bool lv_nanovg_fold_masked_fill")
if(NOT masked_fill)
    message(FATAL_ERROR "Apply nanovg-masked-fill.patch to an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/libs/nanovg/nanovg_gl.h" nvg_batch REGEX "static void glnvg__drawBatch")
if(NOT nvg_batch)
    message(FATAL_ERROR "Apply nanovg-batch.patch to an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/core/lv_obj_pos.c" fit_layout REGEX "static int32_t layout_translation")
if(NOT fit_layout)
    message(FATAL_ERROR "Apply fit-layout.patch to an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_draw_nanovg.c" nested_layers REGEX "lv_nanovg_fbo_first_bind")
if(NOT nested_layers)
    message(FATAL_ERROR "Apply nanovg-nested-layers.patch to an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/core/lv_refr.c" backdrop_hook REGEX "hmi_backdrop_cover")
if(NOT backdrop_hook)
    message(FATAL_ERROR "Apply nanovg-backdrop.patch to an independent LVGL product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/libs/nanovg/nanovg_gl.h" vertex_decl
    REGEX "attribute highp vec2 vertex;")
if(NOT vertex_decl)
    message(FATAL_ERROR "Stale LVGL product source. Apply nanovg-vertex.patch to an independent product copy or use a fresh FetchContent build.")
endif()
file(STRINGS "${lvgl_SOURCE_DIR}/src/draw/nanovg/lv_draw_nanovg_line.c" line_snap
    REGEX "bool axial =")
if(NOT line_snap)
    message(FATAL_ERROR "Apply nanovg-line.patch to an independent LVGL product copy or use a fresh FetchContent build.")
endif()
target_include_directories(lvgl PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}" "${lvgl_SOURCE_DIR}")
target_sources(lvgl PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/corners.c" "${CMAKE_CURRENT_SOURCE_DIR}/style_native.c")
target_sources(lvgl PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/backdrop_cache.c")

find_package(PkgConfig REQUIRED)
pkg_check_modules(DRM REQUIRED IMPORTED_TARGET libdrm)
pkg_check_modules(GBM REQUIRED IMPORTED_TARGET gbm)
add_executable(lvgl96-drm-test main.c transition_gl.c binding_router.c scene.c buttonmatrix.c resources.c visibility.c handoff.c)
option(HMI_MODEL_WIDGET "Enable the editor's GLES model widget" ON)
if(HMI_MODEL_WIDGET)
    target_sources(lvgl96-drm-test PRIVATE model3d.c)
    target_compile_definitions(lvgl96-drm-test PRIVATE HMI_MODEL_WIDGET=1)
    target_link_options(lvgl96-drm-test PRIVATE -Wl,--wrap=lv_draw_nanovg_3d)
endif()
find_package(Freetype REQUIRED)
add_executable(hmi-resource-import resource_import.c)
find_path(RSVG_INCLUDE librsvg/rsvg.h PATH_SUFFIXES librsvg-2.0 REQUIRED)
find_path(PIXBUF_INCLUDE gdk-pixbuf/gdk-pixbuf.h PATH_SUFFIXES gdk-pixbuf-2.0 REQUIRED)
find_path(GLIB_INCLUDE glib.h PATH_SUFFIXES glib-2.0 REQUIRED)
find_path(GLIB_CONFIG glibconfig.h PATH_SUFFIXES lib/${CMAKE_LIBRARY_ARCHITECTURE}/glib-2.0/include REQUIRED)
find_path(CAIRO_INCLUDE cairo.h PATH_SUFFIXES cairo REQUIRED)
target_include_directories(hmi-resource-import PRIVATE ${RSVG_INCLUDE} ${PIXBUF_INCLUDE} ${GLIB_INCLUDE} ${GLIB_CONFIG} ${CAIRO_INCLUDE})
target_link_libraries(hmi-resource-import PRIVATE Freetype::Freetype -l:librsvg-2.so.2 -l:libgdk_pixbuf-2.0.so.0 -l:libwebp.so.7 -l:libwebpdemux.so.2 -l:libcairo.so.2 -l:libgobject-2.0.so.0 m)
target_link_libraries(lvgl PUBLIC Freetype::Freetype)
set(HMI_CORNER_TEST_SOURCE "${CMAKE_CURRENT_SOURCE_DIR}/../../tests/corners.c" CACHE FILEPATH "Offscreen corner test")
if(EXISTS "${HMI_CORNER_TEST_SOURCE}")
    add_executable(hmi-corners-test EXCLUDE_FROM_ALL "${HMI_CORNER_TEST_SOURCE}")
    target_compile_options(hmi-corners-test PRIVATE -UNDEBUG)
    target_include_directories(hmi-corners-test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}" "${lvgl_SOURCE_DIR}")
    target_link_libraries(hmi-corners-test PRIVATE lvgl PkgConfig::DRM PkgConfig::GBM m pthread ${CMAKE_DL_LIBS})
endif()
if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/../../tests/gradients.c")
    add_executable(hmi-gradients-test EXCLUDE_FROM_ALL ../../tests/gradients.c)
    target_compile_options(hmi-gradients-test PRIVATE -UNDEBUG)
    target_include_directories(hmi-gradients-test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}" "${lvgl_SOURCE_DIR}" "${lvgl_SOURCE_DIR}/src/drivers/opengles/glad/include")
    target_link_libraries(hmi-gradients-test PRIVATE lvgl PkgConfig::DRM PkgConfig::GBM m pthread ${CMAKE_DL_LIBS})
endif()
if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/../../tests/movie_restore.c")
    add_executable(hmi-movie-restore-test EXCLUDE_FROM_ALL
        ../../tests/movie_restore.c scene.c buttonmatrix.c visibility.c)
    target_compile_options(hmi-movie-restore-test PRIVATE -UNDEBUG)
    target_include_directories(hmi-movie-restore-test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}" "${lvgl_SOURCE_DIR}")
    target_link_libraries(hmi-movie-restore-test PRIVATE lvgl PkgConfig::DRM PkgConfig::GBM m pthread ${CMAKE_DL_LIBS})
endif()
if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/../../tests/slider_arc.c")
    add_executable(hmi-slider-arc-test EXCLUDE_FROM_ALL ../../tests/slider_arc.c buttonmatrix.c visibility.c resources.c)
    target_compile_options(hmi-slider-arc-test PRIVATE -UNDEBUG)
    target_include_directories(hmi-slider-arc-test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}" "${lvgl_SOURCE_DIR}" "${lvgl_SOURCE_DIR}/src/drivers/opengles/glad/include")
    target_link_libraries(hmi-slider-arc-test PRIVATE lvgl PkgConfig::DRM PkgConfig::GBM m pthread ${CMAKE_DL_LIBS})
endif()
foreach(kind IN ITEMS tint animation)
    if(EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/../../tests/image_${kind}.c")
        add_executable(hmi-image-${kind}-test EXCLUDE_FROM_ALL
            ../../tests/image_${kind}.c scene.c buttonmatrix.c visibility.c)
        target_compile_options(hmi-image-${kind}-test PRIVATE -UNDEBUG)
        target_include_directories(hmi-image-${kind}-test PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}" "${lvgl_SOURCE_DIR}" "${lvgl_SOURCE_DIR}/src/drivers/opengles/glad/include")
        target_link_libraries(hmi-image-${kind}-test PRIVATE lvgl PkgConfig::DRM PkgConfig::GBM m pthread ${CMAKE_DL_LIBS})
    endif()
endforeach()
add_executable(hmi-splash splash.c)
target_link_libraries(hmi-splash PRIVATE PkgConfig::DRM Freetype::Freetype m)
target_link_libraries(lvgl96-drm-test PRIVATE pthread)
set_target_properties(lvgl96-drm-test PROPERTIES OUTPUT_NAME rock3c-lvgl-hmi)
target_compile_features(lvgl96-drm-test PRIVATE c_std_11)
target_compile_options(lvgl96-drm-test PRIVATE -Wall -Wextra)
target_include_directories(lvgl96-drm-test PRIVATE
    "${lvgl_SOURCE_DIR}" "${lvgl_SOURCE_DIR}/src/drivers/opengles/glad/include")
target_link_libraries(lvgl96-drm-test PRIVATE lvgl PkgConfig::DRM PkgConfig::GBM m ${CMAKE_DL_LIBS})
target_link_options(lvgl96-drm-test PRIVATE
    -Wl,--wrap=drmModeSetCrtc -Wl,--wrap=drmHandleEvent
    -Wl,--wrap=drmModePageFlip -Wl,--wrap=select
    -Wl,--wrap=drmModeAtomicCommit
    -Wl,--wrap=lv_opengles_egl_display_select_config)
