#pragma once

#include "orbit.h"

/* Logical viewport pixels. Supersampling and panel rotation are handled below
 * LVGL, so neither the projection nor touch data uses the FBO dimensions. */
typedef struct {
    float world[3];
    int device;
    int x, y, ax, ay;
} m3_hotspot;

enum { M3_HIT_RADIUS = 22, M3_MIN_SPACING = 46 };

static inline int m3_hit(const m3_hotspot *spots, int count, int x, int y)
{
    if (!spots || x < 0 || y < 0) return -1;
    for (int i = 0; i < count; ++i) {
        if (spots[i].x < 0 || spots[i].y < 0) continue;
        int dx = x - spots[i].x, dy = y - spots[i].y;
        if (abs(dx) <= M3_HIT_RADIUS && abs(dy) <= M3_HIT_RADIUS &&
            dx*dx + dy*dy <= M3_HIT_RADIUS*M3_HIT_RADIUS) return i;
    }
    return -1;
}

static inline int m3_bound(int x, int extent)
{
    int end = extent - 1 - M3_HIT_RADIUS;
    return x < M3_HIT_RADIUS ? M3_HIT_RADIUS : x > end ? end : x;
}

/* Squared distance only matters inside the exclusion circle. */
static inline int m3_distance(int x, int y, const m3_hotspot *p)
{
    int dx = x - p->x, dy = y - p->y;
    return abs(dx) >= M3_MIN_SPACING || abs(dy) >= M3_MIN_SPACING ?
           M3_MIN_SPACING*M3_MIN_SPACING : dx*dx + dy*dy;
}

/* Rare dense clusters can trap a pin between its neighbours and the edge.
 * Choose the nearest free grid point. If even that fails, hide this pin,
 * never giving two actions the same hit area. */
static inline void m3_relocate(m3_hotspot *s, int n, int width, int height)
{
    int best_x = -1, best_y = -1;
    int64_t best = INT64_MAX;
    for (int y = M3_HIT_RADIUS; y < height-M3_HIT_RADIUS; y += M3_MIN_SPACING) {
        for (int x = M3_HIT_RADIUS; x < width-M3_HIT_RADIUS; x += M3_MIN_SPACING) {
            int64_t dx = x - s[n].x, dy = y - s[n].y;
            if (dx*dx + dy*dy >= best) continue;
            int j = 0;
            for (; j < n; ++j)
                if (s[j].x >= 0 && m3_distance(x,y,&s[j]) < M3_MIN_SPACING*M3_MIN_SPACING) break;
            if (j == n) {
                best = dx*dx + dy*dy;
                best_x = x; best_y = y;
            }
        }
    }
    s[n].x = best_x;
    s[n].y = best_y;
}

static inline void m3_place(m3_hotspot *s, int count, const m3_camera_t *camera,
                            const float pivot[3], int width, int height)
{
    if (!s) return;
    /* Project first, then split any overlap. This avoids a later pin
     * jumping a full diameter when two devices pass close to each other. */
    for (int i = 0; i < count; ++i) {
        m3_hotspot *p = &s[i];
        p->x = p->y = p->ax = p->ay = -1;
        if (!camera || !pivot || !(camera->zoom_x > 0) || !(camera->zoom_y > 0) ||
            width <= 2*M3_HIT_RADIUS || height <= 2*M3_HIT_RADIUS ||
            width > INT16_MAX || height > INT16_MAX) continue;
        float right = 0, up = 0;
        for (int k = 0; k < 3; ++k) {
            float d = p->world[k] - pivot[k];
            right += d*camera->right[k];
            up += d*camera->up[k];
        }
        float nx = right*camera->zoom_x, ny = up*camera->zoom_y;
        if (!(fabsf(nx) <= 1.f && fabsf(ny) <= 1.f)) continue;
        p->ax = (int)lroundf(.5f*(1.f+nx)*(float)width);
        p->ay = (int)lroundf(.5f*(1.f-ny)*(float)height);
        if (p->ax >= width) p->ax = width-1;
        if (p->ay >= height) p->ay = height-1;
        p->x = m3_bound(p->ax,width);
        p->y = m3_bound(p->ay-36,height);
    }

    for (int pass = 0; pass < 6; ++pass) {
        bool overlap = false;
        for (int i = 0; i < count; ++i) {
            m3_hotspot *p = &s[i];
            if (p->x < 0) continue;
            for (int j = 0; j < i; ++j) {
                m3_hotspot *q = &s[j];
                if (q->x < 0) continue;
                int d2 = m3_distance(p->x,p->y,q);
                if (d2 >= M3_MIN_SPACING*M3_MIN_SPACING) continue;
                overlap = true;
                float scale = d2 ? ((M3_MIN_SPACING + 1.5f)/sqrtf((float)d2)-1.f)*.5f : 0.f;
                int dx = d2 ? (int)lroundf((float)(p->x-q->x)*scale) : M3_MIN_SPACING/2;
                int dy = (int)lroundf((float)(p->y-q->y)*scale);
                p->x = m3_bound(p->x+dx,width); p->y = m3_bound(p->y+dy,height);
                q->x = m3_bound(q->x-dx,width); q->y = m3_bound(q->y-dy,height);
            }
        }
        if (!overlap) return;
    }
    for (int i = 0; i < count; ++i) {
        if (s[i].x < 0) continue;
        for (int j = 0; j < i; ++j) {
            if (s[j].x >= 0 && m3_distance(s[i].x,s[i].y,&s[j]) < M3_MIN_SPACING*M3_MIN_SPACING) {
                m3_relocate(s,i,width,height);
                break;
            }
        }
    }
}
