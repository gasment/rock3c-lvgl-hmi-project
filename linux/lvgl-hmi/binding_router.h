#pragma once
#include <stdint.h>
#include <stdbool.h>
#include "lvgl.h"

int binding_open(lv_obj_t *summary);
bool binding_take(uint32_t values[64]);
void binding_submit(void);
void binding_flip(uint64_t flip_us);
void binding_report(void);
