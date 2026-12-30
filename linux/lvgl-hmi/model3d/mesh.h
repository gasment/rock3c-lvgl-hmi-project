#pragma once
#include "orbit.h"
typedef struct {
    char magic[8];
    uint32_t vertices, indices, groups, views;
    float pivot[3], radius;
    uint32_t initial;
} m3_header;
typedef struct { uint32_t offset, count; float outward[3]; } m3_group;
typedef struct { char name[32]; m3_orbit_t angle; } m3_preset;
typedef struct { float pos[3]; int8_t normal[4]; uint8_t color[4]; } m3_vertex;
typedef struct { float pos[3]; uint8_t color[4]; } m3_gpu;
_Static_assert(sizeof(m3_header)==44 && sizeof(m3_group)==20 && sizeof(m3_preset)==40 &&
               sizeof(m3_vertex)==20 && sizeof(m3_gpu)==16, "hmi3d-001 layout");

typedef struct {
    m3_header h;
    m3_group groups[256];
    uint32_t solid[256];
    uint32_t *staging;
    unsigned index_width;
    void (GLAD_API_PTR *discard)(GLenum,GLsizei,const GLenum *);
    m3_preset views[64];
    m3_orbit_t orbit, last;
    m3_drag_t drag;
    GLuint fbo, depth, color, vbo, ibo, shader;
    GLint mat, alpha;
    int size;
    unsigned draws, hits, passes, changes;
    lv_obj_t *mode;
} m3_mesh;

#include "hotspots.h"

typedef struct {float pos[3],rgb[3],gain;} m3_light;
typedef struct {char id[32];float start[3],control[3],end[3],across[3],width[2];uint32_t lanes;} m3_flow;
typedef struct {char id[32];uint32_t lights,anchors,flows;} m3_device_info;
typedef struct {char id[32];float world[3];} m3_anchor;
_Static_assert(sizeof(m3_device_info)==44 && sizeof(m3_anchor)==44 && sizeof(m3_light)==28 &&
               sizeof(m3_flow)==92,"device layout");
typedef struct {
    m3_device_info info;
    m3_light lights[4];
    m3_flow flow;
    unsigned state;
    float phase;
    lv_obj_t *button,*status;
} m3_device;

static const struct { const char *name; float speed, rgb[3]; } climates[]={
    {"Off",0,{.27f,.37f,.49f}},{"Cool",.92f,{.12f,.66f,1}},
    {"Heat",.67f,{1,.41f,.13f}},{"Fan",1.13f,{.08f,.81f,.58f}},
    {"Auto",.76f,{.60f,.45f,.99f}},{"Dry",.52f,{.01f,.75f,.83f}}
};

typedef struct {
    uint32_t count,nspots,nlights;
    m3_device devices[8];
    m3_hotspot spots[32];
    char anchor_id[32][32];
    uint8_t *vis;
    float *terms;
    m3_gpu *vertices;
    unsigned stride;
    bool night,dirty;
    unsigned ambient; // 0 = follow night, 1..101 = ambient percentage + 1
    int pressed;
    lv_obj_t *sheet,*sky;
    uint64_t last;
    unsigned air_frames,day_frames,modes,actions,mask,spots_seen;
} m3_room;

static unsigned marker_tint(const m3_device *d,bool night)
{
    static const unsigned palette[2][7]={
        {0x4d5d68,0x326baa,0xd76b39,0x168571,0x7065c5,0x168498,0xe59929},
        {0x546775,0x92c6ff,0xffbd91,0x89e4bc,0xc1b5ff,0x83e5e4,0xffcf87}
    };
    return palette[night][d->state && !d->info.flows?6:d->state];
}

