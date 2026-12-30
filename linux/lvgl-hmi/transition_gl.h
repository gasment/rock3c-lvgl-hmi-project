#ifndef TRANSITION_GL_H
#define TRANSITION_GL_H
#include "lvgl.h"
typedef enum {
    TRANSITION_VALUE, TRANSITION_RING, TRANSITION_BAR
} transition_item_type_t;

bool transition_gl_add_item(unsigned page, transition_item_type_t type, unsigned reading,
                            int x, int y, int width, int height, uint32_t rgb);
bool transition_gl_init(const lv_draw_buf_t *a, const lv_draw_buf_t *b, bool padded, bool live, bool motion);
void transition_gl_set_values(const uint32_t values[64]);
void transition_gl_draw(int old_index, int old_x, int new_x, int y, float progress,
                        int logical_width, int logical_height, bool rotated);
void transition_gl_destroy(void);
#endif
