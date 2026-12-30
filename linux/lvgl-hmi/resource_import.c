/* Standalone process. Input is an already confined file on stdin. Output is
 * one standalone SFNT face or a little-endian width/height and BGRA pixels. */
#include <ft2build.h>
#include FT_FREETYPE_H
#include FT_TRUETYPE_TABLES_H
#include <librsvg/rsvg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/resource.h>
#include <webp/decode.h>
#include <webp/demux.h>

#define LIMIT (64u << 20)
static unsigned char *input;
static size_t length;
#include "vector_render.inc"
static void be16(unsigned char *p, unsigned v) {
    p[0] = v >> 8;
    p[1] = v;
}
static void be32(unsigned char *p, unsigned v) {
    be16(p, v >> 16);
    be16(p + 2, v);
}
static unsigned checksum(unsigned char *p, size_t size) {
    unsigned v = 0;
    for (size_t i = 0; i < size; i += 4)
        v += ((unsigned)p[i] << 24) | (p[i + 1] << 16) | (p[i + 2] << 8) | p[i + 3];
    return v;
}
/* FreeType expands WOFF/WOFF2 and selects collection faces. Rebuild offsets
 * and checksums so browser and LVGL see exactly the same face at index zero. */
static int font(int index) {
    FT_Library lib;
    FT_Face face;
    FT_ULong count;
    if (FT_Init_FreeType(&lib) || FT_New_Memory_Face(lib, input, length, index, &face) ||
        index >= face->num_faces || !FT_IS_SCALABLE(face) || FT_Sfnt_Table_Info(face, 0, NULL, &count) ||
        !count || count > 512)
        return 2;
    unsigned char *out = calloc(1, LIMIT), *head = NULL;
    if (!out)
        return 2;
    unsigned pos = 12 + count * 16, power = 1, exp = 0;
    while (power * 2 <= count) {
        power *= 2;
        exp++;
    }
    be32(out, 0x10000);
    be16(out + 4, count);
    be16(out + 6, power * 16);
    be16(out + 8, exp);
    be16(out + 10, (count - power) * 16);
    for (unsigned i = 0; i < count; i++) {
        FT_ULong tag, n;
        unsigned char *entry = out + 12 + 16 * i;
        if (FT_Sfnt_Table_Info(face, i, &tag, &n) || n > LIMIT - pos ||
            FT_Load_Sfnt_Table(face, tag, 0, out + pos, &n))
            return 2;
        if (tag == 0x43464620 || tag == 0x43464632)
            be32(out, 0x4f54544f);
        if (tag == 0x68656164 && n >= 12) {
            head = out + pos;
            be32(head + 8, 0);
        }
        be32(entry, tag);
        be32(entry + 4, checksum(out + pos, n));
        be32(entry + 8, pos);
        be32(entry + 12, n);
        pos += (n + 3) & ~3u;
    }
    if (!head)
        return 2;
    be32(head + 8, 0xb1b0afbaU - checksum(out, pos));
    FT_Face check;
    if (FT_New_Memory_Face(lib, out, pos, 0, &check) || FT_Set_Pixel_Sizes(check, 0, 24) ||
        FT_Load_Glyph(check, 0, FT_LOAD_DEFAULT))
        return 2;
    return fwrite(out, 1, pos, stdout) != pos;
}
static int dimensions(int w, int h) {
    return w > 0 && h > 0 && w <= 8192 && h <= 8192 && (unsigned)w * h <= 8388608;
}
int main(int argc, char **argv) {
    struct rlimit limit = {512u << 20, 512u << 20};
    if (argc != 3 || setrlimit(RLIMIT_AS, &limit))
        return 1;
    input = malloc(LIMIT + 1);
    if (!input || !(length = fread(input, 1, LIMIT + 1, stdin)) || length > LIMIT)
        return 1;
    const char *type = argv[1];
    if (!strcmp(type,"svg-info")) return vector_info(0);
    if (!strcmp(type,"svg-geometry")) return vector_info(1);
    if (!strcmp(type,"svg-render")) { alarm(12); return vector_render(argv[2]); }
    if (!strcmp(type, "font"))
        return font(atoi(argv[2]));
    int w, h;
    if (!strcmp(type, "webp")) {
        WebPBitstreamFeatures f;
        if (WebPGetFeatures(input, length, &f) != VP8_STATUS_OK ||
            !dimensions(w = f.width, h = f.height))
            return 3;
        if(f.has_animation){
            WebPData data={input,length};
            WebPAnimDecoderOptions opts;
            if(!WebPAnimDecoderOptionsInit(&opts))return 3;
            opts.color_mode=MODE_BGRA;
            WebPAnimDecoder *decoder=WebPAnimDecoderNew(&data,&opts);
            WebPAnimInfo info;
            if(!decoder||!WebPAnimDecoderGetInfo(decoder,&info)||!info.frame_count||info.frame_count>3600||
               ((uint64_t)w*h*4+4)*info.frame_count+32>LIMIT)return 3;
            uint32_t header[]={0x31544f4d,w,h,info.frame_count,0,info.loop_count,0,0};
            uint32_t ends[3600]={0};
            fwrite(header,4,8,stdout);
            fwrite(ends,4,info.frame_count,stdout);
            for(unsigned i=0;i<info.frame_count;i++){
                uint8_t *p;int ms;
                if(!WebPAnimDecoderGetNext(decoder,&p,&ms)||ms<0||fwrite(p,4,w*h,stdout)!=(unsigned)w*h)return 3;
                ends[i]=(uint32_t)ms;
                if(ends[i]<=(i?ends[i-1]:0))ends[i]=(i?ends[i-1]:0)+10;
            }
            if(fseek(stdout,32,SEEK_SET))return 3;
            return fwrite(ends,4,info.frame_count,stdout)!=info.frame_count;
        }
        unsigned char *pixels = WebPDecodeBGRA(input, length, &w, &h);
        if (!pixels)
            return 3;
        fwrite(&w, 4, 1, stdout);
        fwrite(&h, 4, 1, stdout);
        return fwrite(pixels, 4, w * h, stdout) != (unsigned)w * h;
    }
    GdkPixbuf *pix = NULL;
    {
        GdkPixbufLoader *l = gdk_pixbuf_loader_new_with_type(type, NULL);
        if (!l || !gdk_pixbuf_loader_write(l, input, length, NULL) || !gdk_pixbuf_loader_close(l, NULL))
            return 3;
        pix = gdk_pixbuf_loader_get_pixbuf(l);
    }
    if (!pix || !dimensions(w = gdk_pixbuf_get_width(pix), h = gdk_pixbuf_get_height(pix)))
        return 3;
    int stride = gdk_pixbuf_get_rowstride(pix), channels = gdk_pixbuf_get_n_channels(pix);
    if (channels != 3 && channels != 4)
        return 3;
    fwrite(&w, 4, 1, stdout);
    fwrite(&h, 4, 1, stdout);
    for (int y = 0; y < h; y++) {
        unsigned char *p = gdk_pixbuf_get_pixels(pix) + stride * y, row[8192 * 4];
        for (int x = 0; x < w; x++, p += channels) {
            row[4 * x] = p[2];
            row[4 * x + 1] = p[1];
            row[4 * x + 2] = p[0];
            row[4 * x + 3] = channels == 4 ? p[3] : 255;
        }
        if (fwrite(row, 4, w, stdout) != (unsigned)w)
            return 3;
    }
    return 0;
}
