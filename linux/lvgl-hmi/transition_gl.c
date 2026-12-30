#include "transition_gl.h"
#include "glad/gles2.h"
#include "glad/egl.h"

#include <stdio.h>
#include <math.h>
#include <stdlib.h>

static PFNGLGENVERTEXARRAYSOESPROC gen_vao;
static PFNGLBINDVERTEXARRAYOESPROC bind_vao;
static PFNGLDELETEVERTEXARRAYSOESPROC delete_vao;

typedef void (GLAD_API_PTR *uniform_values_proc)(GLint, GLsizei, const GLuint *);
static uniform_values_proc uniform_values;
typedef void (GLAD_API_PTR *draw_instances_proc)(GLenum, GLint, GLsizei, GLsizei);
static draw_instances_proc draw_instances;
#define SHAPE_PATCH_LIMIT 96
#define LOOKUP_TILE 8
static struct {
    GLuint program, vao, textures[2], shape_atlas, lookup;
    GLint screen, geometry, blend_params, values, pages, shape_mode, shape_patches, descriptors, tile_rows;
    GLuint readings[64];
    bool live, values_dirty;
    int width, height;
    bool premultiplied[2];
} layer;

typedef struct {
    unsigned page, reading, type, color;
    int x, y, width, height;
} transition_item_t;

static transition_item_t items[SHAPE_PATCH_LIMIT];
static unsigned item_count;

bool transition_gl_add_item(unsigned page, transition_item_type_t type, unsigned reading,
                            int x, int y, int width, int height, uint32_t rgb_color)
{
    if (item_count == SHAPE_PATCH_LIMIT || page > 1 || reading >= 64 ||
        x < 0 || y < 0 || width <= 0 || height <= 0) return false;
    items[item_count++] = (transition_item_t){page, reading, type, rgb_color, x, y, width, height};
    return true;
}

static const char vertex[] =
    "#ifdef LIVE_SHAPES\n"
    "uniform vec3 screen; uniform highp int shape_mode; uniform vec4 shape_patches[96];\n"
    "#endif\n"
    "void main(){\n"
    "#ifdef LIVE_SHAPES\n"
    " if(shape_mode==1){"
    "  vec4 box=shape_patches[gl_InstanceID];"
    "  vec2 corner=vec2(gl_VertexID&1,gl_VertexID>>1);"
    "  vec2 p=(box.xy+corner*box.zw)/screen.xy;"
    "  vec2 q=screen.z>0.5?vec2(1.0-p.y,1.0-p.x):vec2(p.x,1.0-p.y);"
    "  gl_Position=vec4(q*2.0-1.0,0.0,1.0); return;"
    " }\n"
    "#endif\n"
    " vec2 p=vec2((gl_VertexID<<1)&2,gl_VertexID&2);"
    " gl_Position=vec4(p*2.0-1.0,0.0,1.0);"
    "}";

static const char fragment[] =
    "precision highp float;\n"
    "uniform sampler2D old_img,new_img;\n"
    "uniform vec3 screen;\n"
    "uniform vec4 geometry;\n"
    "uniform vec4 blend_params;\n"
    "out vec4 result;\n"
    "#ifdef LIVE_VALUES\n"
    "uniform highp uvec4 values[16]; uniform highp int old_page;\n"
    "uniform highp uvec4 descriptors[192]; uniform highp usampler2D lookup; uniform highp int tile_rows;\n"
    "const uint digits[10]=uint[10](31599u,11415u,29671u,29647u,23497u,31183u,31215u,29257u,31727u,31695u);\n"
    "#ifdef LIVE_SHAPES\n"
    "vec3 rgb(uint color){return vec3(float(color>>16),float((color>>8)&255u),float(color&255u))/255.0;}\n"
    "uniform sampler2D shape_atlas; uniform highp int shape_mode;\n"
    "vec3 shape_mask(vec3 base,vec2 p,int shape,float value,vec3 track,vec3 color){"
    " const ivec2 extent[5]=ivec2[5](ivec2(43),ivec2(38),ivec2(52),ivec2(162,10),ivec2(158,10));"
    " const int offsets[5]=int[5](0,52,104,156,168);"
    " if(any(lessThan(p,vec2(0.0)))||any(greaterThanEqual(p,vec2(extent[shape]))))return base;"
    " int step=int(value*63.0+0.5);"
    " ivec2 at=ivec2((step&7)*164,(step>>3)*180+offsets[shape])+ivec2(p);"
    " vec2 masks=texelFetch(shape_atlas,at,0).rg;"
    " return base*(1.0-masks.r)+track*(masks.r-masks.g)+color*masks.g;"
    "}\n"
    "vec3 ring(vec3 base,vec2 p,int shape,float value,vec3 color){"
    " return shape_mask(base,p,shape,value,vec3(0.216,0.267,0.353),color);"
    "}\n"
    "vec3 bar(vec3 base,vec2 p,int shape,float value,vec3 color){"
    " return shape_mask(base,p,shape,value,vec3(0.149,0.204,0.286),color);"
    "}\n"
    "#endif\n"
    "vec3 readings(vec3 base,vec2 p,int page){\n"
    "#ifdef LIVE_SHAPES\n"
    " if(shape_mode==0)return base;\n"
    "#endif\n"
    " ivec2 key=ivec2(p)/8+ivec2(0,page*tile_rows);"
    " uvec4 entries=texelFetch(lookup,key,0);"
    " for(int j=0;j<4;j++){"
    "  if(entries[j]==0u)break;"
    "  int id=(int(entries[j])-1)*2;"
    "  vec4 rect=vec4(descriptors[id]); uvec4 style=descriptors[id+1];"
    "  vec2 local=p-rect.xy;"
    "  if(any(lessThan(local,vec2(0.0)))||any(greaterThanEqual(local,rect.zw)))continue;"
    "  int idx=int(style.x); uint packed_value=values[idx/4][idx%4];\n"
    "#ifdef LIVE_SHAPES\n"
    "  if(style.y!=0u){"
    "   int stamp=int(style.z);"
    "   const vec2 ext[5]=vec2[5](vec2(43),vec2(38),vec2(52),vec2(162,10),vec2(158,10));"
    "   float value=float(packed_value>>10)/1000.0;"
    "   vec2 p0=local*ext[stamp]/rect.zw;"
    "   if(style.y==1u)base=ring(base,p0,stamp,value,rgb(style.w));"
    "   else base=bar(base,p0,stamp,value,rgb(style.w));"
    "   continue;"
    "  }\n"
    "#endif\n"
    "  int col=int(local.x); int gx=(col%8)/2;"
    "  if(gx>=3)continue;"
    "  uint v=packed_value&1023u;"
    "  uint n=col<8?v/100u:col<16?(v/10u)%10u:v%10u;"
    "  uint mask=1u<<uint(14-(int(local.y)/3*3+gx));"
    "  if((digits[n]&mask)!=0u)base=vec3(0.94,0.98,1.0);"
    " }"
    " return base;"
    "}\n"
    "#endif\n"
    "vec4 source(sampler2D img,vec2 uv,float premul,float opacity,int page){"
    "  if(opacity<=0.0||any(lessThan(uv,vec2(0.0)))||any(greaterThanEqual(uv,vec2(1.0))))return vec4(0.0);"
    "  vec4 c=texture(img,uv).bgra;\n"
    "#ifdef LIVE_VALUES\n"
    "  vec3 painted=readings(c.rgb,uv*vec2(blend_params.x,geometry.w),page);"
    "  c.rgb=painted;\n"
    "#endif\n"
    "  c.rgb*=mix(c.a,1.0,premul); return c*opacity;"
    "}\n"
    "void main(){\n"
    "#ifdef LIVE_SHAPES\n"
    " if(shape_mode==1){result=vec4(0.0);return;}\n"
    "#endif\n"
    " vec2 p=screen.z>0.5?vec2(screen.x-gl_FragCoord.y,screen.y-gl_FragCoord.x):"
    " vec2(gl_FragCoord.x,screen.y-gl_FragCoord.y);"
    " vec2 uv=vec2(0.0,(p.y-geometry.z)/geometry.w);"
    " uv.x=(p.x-geometry.x)/blend_params.x;\n"
    " int page=0;\n"
    "#ifdef LIVE_VALUES\n"
    " page=old_page;\n"
    "#endif\n"
    " vec4 a=source(old_img,uv,blend_params.z,1.0-blend_params.y,page);"
    " uv.x=(p.x-geometry.y)/blend_params.x;"
    " vec4 b=source(new_img,uv,blend_params.w,blend_params.y,1-page);"
    " result=b+a*(1.0-b.a);\n"
    "}";

/* A transparent texel at each edge makes clamp-to-edge equivalent to
 * an out-of-bounds test. Rotation/coordinate math stays in the vertex stage. */
static const char padded_vertex[] =
    "uniform vec3 screen; uniform vec4 geometry; uniform vec4 blend_params;\n"
    "out highp vec2 old_uv,new_uv;\n"
    "void main(){"
    " vec2 v=vec2((gl_VertexID<<1)&2,gl_VertexID&2);"
    " gl_Position=vec4(v*2.0-1.0,0.0,1.0);"
    " vec2 p=screen.z>0.5?vec2(screen.x*(1.0-v.y),screen.y*(1.0-v.x)):"
    "                     vec2(screen.x*v.x,screen.y*(1.0-v.y));"
    " vec2 span=vec2(blend_params.x+2.0,geometry.w+2.0);"
    " old_uv=(p-vec2(geometry.x,geometry.z)+1.0)/span;"
    " new_uv=(p-vec2(geometry.y,geometry.z)+1.0)/span;"
    "}";

static const char padded_fragment[] =
    "precision highp float;\n"
    "uniform sampler2D old_img,new_img; uniform vec4 blend_params;\n"
    "in highp vec2 old_uv,new_uv; out vec4 result;\n"
    "void main(){"
    " float t=blend_params.y;"
    " if(t<=0.0){result=texture(old_img,old_uv).bgra;return;}"
    " if(t>=1.0){result=texture(new_img,new_uv).bgra;return;}"
    " vec4 a=texture(old_img,old_uv).bgra*(1.0-t);"
    " vec4 b=texture(new_img,new_uv).bgra*t;"
    " result=b+a*(1.0-b.a);\n"
    "}";

static uint8_t *pad_source(const lv_draw_buf_t *image, bool premultiplied)
{
    size_t stride = ((size_t)image->header.w + 2) * 4;
    uint8_t *pixels = calloc((size_t)image->header.h + 2, stride);
    if (!pixels) return NULL;

    for (uint32_t y = 0; y < image->header.h; y++) {
        const uint8_t *src = image->data + (size_t)y * image->header.stride;
        uint8_t *dst = pixels + (y + 1) * stride + 4;
        for (uint32_t x = 0; x < image->header.w; x++, src += 4, dst += 4) {
            unsigned alpha = src[3];
            for (unsigned channel = 0; channel < 3; channel++) {
                dst[channel] = premultiplied ? src[channel] : (src[channel] * alpha + 127) / 255;
            }
            dst[3] = src[3];
        }
    }
    return pixels;
}

enum { SHAPE_TILE_W = 164, SHAPE_TILE_H = 180, SHAPE_STEPS = 64, SHAPE_COLS = 8,
       SHAPE_ATLAS_W = SHAPE_TILE_W * SHAPE_COLS, SHAPE_ATLAS_H = SHAPE_TILE_H * SHAPE_COLS };

static float coverage_step(float lo, float hi, float value)
{
    float p = fminf(1.0f, fmaxf(0.0f, (value - lo) / (hi - lo)));
    return p * p * (3.0f - 2.0f * p);
}

static float pill_mask(float x, float y, float width)
{
    if (width <= 0.0f) return 0.0f;
    float half_width = width * 0.5f;
    float r = fminf(5.0f, half_width);
    float dx = fabsf(x - half_width) - half_width + r;
    float dy = fabsf(y - 5.0f) - 5.0f + r;
    float distance = hypotf(fmaxf(dx, 0.0f), fmaxf(dy, 0.0f)) + fminf(fmaxf(dx, dy), 0.0f) - r;
    return 1.0f - coverage_step(-0.5f, 0.5f, distance);
}

static bool create_shape_atlas(void)
{
    static const int width[] = {43, 38, 52, 162, 158};
    static const int height[] = {43, 38, 52, 10, 10};
    static const int offset[] = {0, 52, 104, 156, 168};
    uint8_t *pixels = calloc((size_t)SHAPE_ATLAS_W * SHAPE_ATLAS_H, 2);
    if (!pixels) return false;

    for (int shape = 0; shape < 5; shape++) {
        int w = width[shape], h = height[shape];
        for (int row = 0; row < h; row++) {
            for (int col = 0; col < w; col++) {
                float x = col + 0.5f, y = row + 0.5f;
                float angle = 0.0f;
                float track;
                if (shape < 3) {
                    float dx = x - w * 0.5f, dy = y - h * 0.5f;
                    track = 1.0f - coverage_step(1.5f, 2.5f, fabsf(hypotf(dx, dy) - (w * 0.5f - 3.0f)));
                    if (track <= 0.0f) continue;
                    angle = fmodf(atan2f(dy, dx) + 3.926991f, 6.283185f);
                    if (angle > 4.712389f) continue;
                } else track = pill_mask(x, y, (float)w);
                for (int step = 0; step < SHAPE_STEPS; step++) {
                    float value = (float)step / (SHAPE_STEPS - 1);
                    float fill;
                    if (shape < 3) {
                        float edge = value * 4.712389f;
                        fill = track * (1.0f - coverage_step(edge - 0.027f, edge + 0.027f, angle));
                    } else fill = fminf(track, pill_mask(x, y, w * value));
                    size_t atlas_y = step / SHAPE_COLS * SHAPE_TILE_H + offset[shape] + row;
                    size_t atlas_x = step % SHAPE_COLS * SHAPE_TILE_W + col;
                    size_t pixel = (atlas_y * SHAPE_ATLAS_W + atlas_x) * 2;
                    pixels[pixel] = (uint8_t)(track * 255.0f + 0.5f);
                    pixels[pixel + 1] = (uint8_t)(fill * 255.0f + 0.5f);
                }
            }
        }
    }
    glGenTextures(1, &layer.shape_atlas);
    glBindTexture(GL_TEXTURE_2D, layer.shape_atlas);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
    glPixelStorei(GL_UNPACK_ROW_LENGTH_EXT, 0);
    glTexImage2D(GL_TEXTURE_2D, 0, GL_RG8_EXT, SHAPE_ATLAS_W, SHAPE_ATLAS_H, 0,
                 0x8227 /* GL_RG */, GL_UNSIGNED_BYTE, pixels);
    free(pixels);
    return true;
}

static unsigned shape_stamp(const transition_item_t *item)
{
    if (item->type == TRANSITION_BAR) return item->width >= 160 ? 3 : 4;
    if (item->width >= 48) return 2;
    return item->width >= 41 ? 0 : 1;
}

static bool create_lookup(void)
{
    unsigned cols = (layer.width + LOOKUP_TILE - 1) / LOOKUP_TILE;
    unsigned rows = (layer.height + LOOKUP_TILE - 1) / LOOKUP_TILE;
    uint8_t *pixels = calloc((size_t)cols * rows * 2, 4);
    if (!pixels) return false;
    GLuint descriptors[SHAPE_PATCH_LIMIT * 8] = {0};
    for (unsigned i = 0; i < item_count; i++) {
        const transition_item_t *item = &items[i];
        if (item->x + item->width > layer.width || item->y + item->height > layer.height) {
            free(pixels);
            return false;
        }
        GLuint *dest = descriptors + i * 8;
        dest[0] = item->x; dest[1] = item->y; dest[2] = item->width; dest[3] = item->height;
        dest[4] = item->reading; dest[5] = item->type; dest[6] = shape_stamp(item); dest[7] = item->color;
        for (int y = item->y / LOOKUP_TILE; y <= (item->y + item->height - 1) / LOOKUP_TILE; y++) {
            for (int x = item->x / LOOKUP_TILE; x <= (item->x + item->width - 1) / LOOKUP_TILE; x++) {
                uint8_t *tile = pixels + ((item->page * rows + y) * cols + x) * 4;
                int j = 0;
                while (j < 4 && tile[j]) j++;
                if (j == 4) {
                    free(pixels);
                    return false;
                }
                tile[j] = i + 1;
            }
        }
    }
    glGenTextures(1, &layer.lookup);
    glBindTexture(GL_TEXTURE_2D, layer.lookup);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
    glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
    glPixelStorei(GL_UNPACK_ROW_LENGTH_EXT, 0);
    glTexImage2D(GL_TEXTURE_2D, 0, 0x8D7C /* GL_RGBA8UI */, cols, rows * 2, 0,
                 0x8D99 /* GL_RGBA_INTEGER */, GL_UNSIGNED_BYTE, pixels);
    free(pixels);
    glUniform1i(layer.tile_rows, (GLint)rows);
    uniform_values(layer.descriptors, SHAPE_PATCH_LIMIT * 2, descriptors);
    return true;
}

static GLuint shader(GLenum type, const char *source, bool live, bool motion)
{
    GLuint id = glCreateShader(type);
    const char *lines[] = {"#version 300 es\n", live ? "#define LIVE_VALUES\n" : "",
                           motion ? "#define LIVE_SHAPES\n" : "", source};
    glShaderSource(id, 4, lines, NULL);
    glCompileShader(id);
    GLint ok = 0;
    glGetShaderiv(id, GL_COMPILE_STATUS, &ok);
    if (ok) return id;
    char log[512];
    glGetShaderInfoLog(id, sizeof(log), NULL, log);
    fprintf(stderr, "TRANSITION_SHADER %s\n", log);
    glDeleteShader(id);
    return 0;
}

void transition_gl_destroy(void)
{
    if (layer.program) glDeleteProgram(layer.program);
    if (layer.vao) delete_vao(1, &layer.vao);
    glDeleteTextures(2, layer.textures);
    if (layer.shape_atlas) glDeleteTextures(1, &layer.shape_atlas);
    layer.shape_atlas = 0;
    if (layer.lookup) glDeleteTextures(1, &layer.lookup);
    layer.lookup = 0;
    layer.program = 0;
}

bool transition_gl_init(const lv_draw_buf_t *a, const lv_draw_buf_t *b, bool padded, bool live, bool motion)
{
    if (!a || !b || a->header.w != b->header.w || a->header.h != b->header.h) return false;
    gen_vao = (PFNGLGENVERTEXARRAYSOESPROC)eglGetProcAddress("glGenVertexArrays");
    bind_vao = (PFNGLBINDVERTEXARRAYOESPROC)eglGetProcAddress("glBindVertexArray");
    delete_vao = (PFNGLDELETEVERTEXARRAYSOESPROC)eglGetProcAddress("glDeleteVertexArrays");
    uniform_values = (uniform_values_proc)eglGetProcAddress("glUniform4uiv");
    draw_instances = (draw_instances_proc)eglGetProcAddress("glDrawArraysInstanced");
    if (motion && !draw_instances) return false;
    if (!gen_vao || !bind_vao || !delete_vao || (live && (!uniform_values || padded))) return false;
    layer.live = live;
    GLuint vs = shader(GL_VERTEX_SHADER, padded ? padded_vertex : vertex, false, motion);
    GLuint fs = shader(GL_FRAGMENT_SHADER, padded ? padded_fragment : fragment, live, motion);
    if (vs && fs) {
        layer.program = glCreateProgram();
        glAttachShader(layer.program, vs);
        glAttachShader(layer.program, fs);
        glLinkProgram(layer.program);
    }
    if (vs) glDeleteShader(vs);
    if (fs) glDeleteShader(fs);
    GLint linked = 0;
    if (layer.program) glGetProgramiv(layer.program, GL_LINK_STATUS, &linked);
    if (!linked) {
        if (layer.program) {
            char log[512];
            glGetProgramInfoLog(layer.program, sizeof(log), NULL, log);
            fprintf(stderr, "TRANSITION_LINK %s\n", log);
        }
        transition_gl_destroy();
        return false;
    }

    GLint program, texture, unpack;
    glGetIntegerv(GL_CURRENT_PROGRAM, &program);
    glGetIntegerv(GL_TEXTURE_BINDING_2D, &texture);
    glGetIntegerv(GL_UNPACK_ROW_LENGTH_EXT, &unpack);
    glUseProgram(layer.program);
    glUniform1i(glGetUniformLocation(layer.program, "old_img"), 0);
    glUniform1i(glGetUniformLocation(layer.program, "new_img"), 1);
    layer.screen = glGetUniformLocation(layer.program, "screen");
    layer.geometry = glGetUniformLocation(layer.program, "geometry");
    layer.blend_params = glGetUniformLocation(layer.program, "blend_params");
    if (live) {
        layer.values = glGetUniformLocation(layer.program, "values[0]");
        layer.pages = glGetUniformLocation(layer.program, "old_page");
        layer.descriptors = glGetUniformLocation(layer.program, "descriptors[0]");
        layer.tile_rows = glGetUniformLocation(layer.program, "tile_rows");
        glUniform1i(glGetUniformLocation(layer.program, "lookup"), 3);
    }
    gen_vao(1, &layer.vao);
    glGenTextures(2, layer.textures);
    layer.width = a->header.w;
    layer.height = a->header.h;
    const lv_draw_buf_t *images[] = {a, b};
    for (int index = 0; index < 2; index++) {
        const lv_draw_buf_t *image = images[index];
        layer.premultiplied[index] = lv_draw_buf_has_flag(image, LV_IMAGE_FLAGS_PREMULTIPLIED);
        glBindTexture(GL_TEXTURE_2D, layer.textures[index]);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
        uint8_t *padded_pixels = padded ? pad_source(image, layer.premultiplied[index]) : NULL;
        if (padded && !padded_pixels) {
            glPixelStorei(GL_UNPACK_ROW_LENGTH_EXT, unpack);
            glBindTexture(GL_TEXTURE_2D, (GLuint)texture);
            glUseProgram((GLuint)program);
            transition_gl_destroy();
            return false;
        }
        int border = padded ? 2 : 0;
        glPixelStorei(GL_UNPACK_ROW_LENGTH_EXT, padded ? layer.width + border : (int)image->header.stride / 4);
        glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA, layer.width + border, layer.height + border, 0,
                     GL_RGBA, GL_UNSIGNED_BYTE, padded ? padded_pixels : image->data);
        free(padded_pixels);
    }
    bool atlas_ready = (!motion || create_shape_atlas()) && (!live || create_lookup());
    if (atlas_ready && motion) {
        glUniform1i(glGetUniformLocation(layer.program, "shape_atlas"), 2);
        layer.shape_mode = glGetUniformLocation(layer.program, "shape_mode");
        layer.shape_patches = glGetUniformLocation(layer.program, "shape_patches[0]");
    }
    GLenum error = glGetError();
    glPixelStorei(GL_UNPACK_ROW_LENGTH_EXT, unpack);
    glBindTexture(GL_TEXTURE_2D, (GLuint)texture);
    glUseProgram((GLuint)program);
    if (!atlas_ready || error) {
        fprintf(stderr, "TRANSITION_UPLOAD gl_error=0x%x\n", error);
        transition_gl_destroy();
        return false;
    }
    return true;
}

void transition_gl_set_values(const uint32_t values[64])
{
    for (unsigned i = 0; i < 64; i++) layer.readings[i] = values[i];
    layer.values_dirty = true;
}

static unsigned build_patches(GLfloat (*patches)[4], int old_page, int old_x, int new_x,
                              int y, float progress)
{
    unsigned count = 0;
    for (unsigned i = 0; i < item_count; i++) {
        const transition_item_t *item = &items[i];
        bool old = item->page == (unsigned)old_page;
        if ((old && progress >= 1.0f) || (!old && progress <= 0.0f)) continue;
        patches[count][0] = (old ? old_x : new_x) + item->x;
        patches[count][1] = y + item->y;
        patches[count][2] = item->width;
        patches[count++][3] = item->height;
    }
    return count;
}

typedef struct {
    GLint func, ref, read_mask, write_mask, fail, depth_fail, pass;
} stencil_state_t;

static void save_stencil(stencil_state_t *state, bool back)
{
    glGetIntegerv(back ? GL_STENCIL_BACK_FUNC : GL_STENCIL_FUNC, &state->func);
    glGetIntegerv(back ? GL_STENCIL_BACK_REF : GL_STENCIL_REF, &state->ref);
    glGetIntegerv(back ? GL_STENCIL_BACK_VALUE_MASK : GL_STENCIL_VALUE_MASK, &state->read_mask);
    glGetIntegerv(back ? GL_STENCIL_BACK_WRITEMASK : GL_STENCIL_WRITEMASK, &state->write_mask);
    glGetIntegerv(back ? GL_STENCIL_BACK_FAIL : GL_STENCIL_FAIL, &state->fail);
    glGetIntegerv(back ? GL_STENCIL_BACK_PASS_DEPTH_FAIL : GL_STENCIL_PASS_DEPTH_FAIL, &state->depth_fail);
    glGetIntegerv(back ? GL_STENCIL_BACK_PASS_DEPTH_PASS : GL_STENCIL_PASS_DEPTH_PASS, &state->pass);
}

static void restore_stencil(const stencil_state_t *state, GLenum side)
{
    glStencilFuncSeparate(side,state->func,state->ref,state->read_mask);
    glStencilMaskSeparate(side,state->write_mask);
    glStencilOpSeparate(side,state->fail,state->depth_fail,state->pass);
}

void transition_gl_draw(int old_index, int old_x, int new_x, int y, float progress,
                        int logical_width, int logical_height, bool rotated)
{
    if (!layer.program) return;
    int left = old_x < new_x ? old_x : new_x;
    int right = (old_x > new_x ? old_x : new_x) + layer.width;
    if (left < 0) left = 0;
    if (right > logical_width) right = logical_width;
    if (left >= right) return;

    GLint program, vao, active, src_rgb, dst_rgb, src_a, dst_a, eq_rgb, eq_a, scissor[4];
    GLint bindings[4];
    int texture_count = layer.live ? 4 : 2;
    glGetIntegerv(GL_CURRENT_PROGRAM, &program);
    glGetIntegerv(GL_VERTEX_ARRAY_BINDING_OES, &vao);
    glGetIntegerv(GL_ACTIVE_TEXTURE, &active);
    glGetIntegerv(GL_BLEND_SRC_RGB, &src_rgb);
    glGetIntegerv(GL_BLEND_DST_RGB, &dst_rgb);
    glGetIntegerv(GL_BLEND_SRC_ALPHA, &src_a);
    glGetIntegerv(GL_BLEND_DST_ALPHA, &dst_a);
    glGetIntegerv(GL_BLEND_EQUATION_RGB, &eq_rgb);
    glGetIntegerv(GL_BLEND_EQUATION_ALPHA, &eq_a);
    glGetIntegerv(GL_SCISSOR_BOX, scissor);
    const GLenum caps[] = {GL_DEPTH_TEST, GL_STENCIL_TEST, GL_CULL_FACE, GL_BLEND, GL_SCISSOR_TEST};
    GLboolean enabled[5];
    for (int i = 0; i < 5; i++) {
        enabled[i] = glIsEnabled(caps[i]);
        if (i < 3) glDisable(caps[i]);
        else glEnable(caps[i]);
    }

    glUseProgram(layer.program);
    bind_vao(layer.vao);
    if (layer.live) {
        glUniform1i(layer.pages, old_index);
        if (layer.values_dirty) {
            uniform_values(layer.values, 16, layer.readings);
            layer.values_dirty = false;
        }
    }
    for (int index = 0; index < texture_count; index++) {
        glActiveTexture(GL_TEXTURE0 + index);
        glGetIntegerv(GL_TEXTURE_BINDING_2D, &bindings[index]);
        GLuint texture = index < 2 ? layer.textures[old_index ^ index] :
                         index == 2 ? layer.shape_atlas : layer.lookup;
        glBindTexture(GL_TEXTURE_2D, texture);
    }
    glBlendEquation(GL_FUNC_ADD);
    glBlendFunc(GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
    if (rotated) glScissor(logical_height - y - layer.height, logical_width - right, layer.height, right - left);
    else glScissor(left, logical_height - y - layer.height, right - left, layer.height);
    glUniform3f(layer.screen, logical_width, logical_height, rotated);
    glUniform4f(layer.geometry, old_x, new_x, y, layer.height);
    glUniform4f(layer.blend_params, layer.width, progress,
                layer.premultiplied[old_index], layer.premultiplied[old_index ^ 1]);
    if (layer.shape_atlas) {
        GLfloat patches[SHAPE_PATCH_LIMIT][4];
        unsigned count = build_patches(patches, old_index, old_x, new_x, y, progress);
        glUniform4fv(layer.shape_patches, (GLsizei)count, &patches[0][0]);

        stencil_state_t front, back;
        save_stencil(&front, false);
        save_stencil(&back, true);
        GLint clear_stencil;
        GLboolean mask[4];
        glGetIntegerv(GL_STENCIL_CLEAR_VALUE, &clear_stencil);
        glGetBooleanv(GL_COLOR_WRITEMASK, mask);
        glEnable(GL_STENCIL_TEST);
        glStencilMask(1);
        glClearStencil(0);
        glClear(GL_STENCIL_BUFFER_BIT);
        glColorMask(GL_FALSE, GL_FALSE, GL_FALSE, GL_FALSE);
        glStencilFunc(GL_ALWAYS, 1, 1);
        glStencilOp(GL_KEEP, GL_KEEP, GL_REPLACE);
        glUniform1i(layer.shape_mode, 1);
        draw_instances(GL_TRIANGLE_STRIP, 0, 4, (GLsizei)count);

        glColorMask(mask[0], mask[1], mask[2], mask[3]);
        glStencilFunc(GL_EQUAL, 0, 1);
        glStencilOp(GL_KEEP, GL_KEEP, GL_KEEP);
        glUniform1i(layer.shape_mode, 0);
        glDrawArrays(GL_TRIANGLES, 0, 3);
        glStencilFunc(GL_EQUAL, 1, 1);
        glStencilOp(GL_KEEP, GL_KEEP, GL_ZERO);
        glUniform1i(layer.shape_mode, 2);
        glDrawArrays(GL_TRIANGLES, 0, 3);
        glClearStencil(clear_stencil);
        restore_stencil(&front, GL_FRONT);
        restore_stencil(&back, GL_BACK);
    } else glDrawArrays(GL_TRIANGLES, 0, 3);

    for (int index = 0; index < texture_count; index++) {
        glActiveTexture(GL_TEXTURE0 + index);
        glBindTexture(GL_TEXTURE_2D, (GLuint)bindings[index]);
    }
    glActiveTexture((GLenum)active);
    glScissor(scissor[0], scissor[1], scissor[2], scissor[3]);
    glBlendEquationSeparate(eq_rgb, eq_a);
    glBlendFuncSeparate(src_rgb, dst_rgb, src_a, dst_a);
    for (int i = 0; i < 5; i++) {
        if (enabled[i]) glEnable(caps[i]);
        else glDisable(caps[i]);
    }
    bind_vao((GLuint)vao);
    glUseProgram((GLuint)program);
}
