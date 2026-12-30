#include "vector.h"
#include <unistd.h>

static int vector_info(int geometry) {
    RsvgHandle *r=rsvg_handle_new_from_data(input,length,NULL);
    if(!r)return 3;
    double w,h;
    if(!rsvg_handle_get_intrinsic_size_in_pixels(r,&w,&h)){
        gboolean has_box=FALSE;
        RsvgRectangle box;
        RsvgLength width,height;
        rsvg_handle_get_intrinsic_dimensions(r,NULL,&width,NULL,&height,&has_box,&box);
        if(!has_box||box.width<=0||box.height<=0)return 3;
        w=box.width;h=box.height;
        if(width.unit==RSVG_UNIT_PX){w=width.length;h=w*box.height/box.width;}
        else if(height.unit==RSVG_UNIT_PX){h=height.length;w=h*box.width/box.height;}
    }
    if(!(w>0&&w<=8192&&h>0&&h<=8192))return 3;
    uint32_t size[]={(uint32_t)ceil(w),(uint32_t)ceil(h)};
    if(fwrite(size,4,2,stdout)!=2)return 3;
    if(!geometry)return 0;
    RsvgRectangle viewport={0,0,size[0],size[1]},ink;
    if(!rsvg_handle_get_geometry_for_layer(r,NULL,&viewport,&ink,NULL,NULL))return 3;
    double bounds[]={ink.x,ink.y,ink.width,ink.height};
    return fwrite(bounds,sizeof(double),4,stdout)!=4;
}

static int vector_render(const char *args) {
    unsigned dw,dh,fit,pos;
    if(length<=32||sscanf(args,"%u,%u,%u,%u",&dw,&dh,&fit,&pos)!=4)return 3;
    uint32_t *header=(uint32_t*)input;
    unsigned w=header[1],h=header[2],frames=header[3],layers=header[4];
    unsigned alpha_bytes=header[6];
    vector_plan_t p=vector_plan(w,h,frames,layers,alpha_bytes,dw,dh,fit,pos);
    size_t offset=32+4*frames+24*(size_t)frames*layers+alpha_bytes;
    if(header[0]!=VECTOR_MAGIC||!p.bytes||p.bytes>LIMIT||offset>=length)return 3;
    if(layers){
        // Preserve logical animation coordinates. MOT1 layer textures may now
        // have their own resolution in words 6/7, independent of the viewport.
        header[0]=alpha_bytes?MOVIE_ALPHA_MAGIC:0x31544f4dU;header[6]=p.tw;header[7]=p.th;
        if(fwrite(input,1,offset,stdout)!=offset)return 3;
    }
    unsigned char *src=input+offset;
    size_t left=length-offset;
    for(unsigned i=0;i<(layers?layers:1);i++){
        size_t size=left;
        if(layers){
            uint32_t n;
            if(left<4)return 3;
            memcpy(&n,src,4);src+=4;left-=4;
            if(!n||n>left)return 3;
            size=n;
        }
        RsvgHandle *r=rsvg_handle_new_from_data(src,size,NULL);
        if(!r)return 3;
        src+=size;left-=size;
        cairo_surface_t *surface=cairo_image_surface_create(CAIRO_FORMAT_ARGB32,p.tw,p.th);
        cairo_t *cr=cairo_create(surface);
        cairo_translate(cr,p.x,p.y);
        cairo_scale(cr,p.sx,p.sy);
        cairo_rectangle(cr,0,0,w,h);
        cairo_clip(cr);
        RsvgRectangle viewport={0,0,w,h};
        if(!rsvg_handle_render_document(r,cr,&viewport,NULL)||cairo_status(cr))return 3;
        g_object_unref(r);
        cairo_destroy(cr);
        cairo_surface_flush(surface);
        unsigned char *pixels=cairo_image_surface_get_data(surface);
        for(size_t j=0;j<(size_t)p.tw*p.th*4;j+=4){
            unsigned alpha=pixels[j+3];
            if(alpha&&alpha<255)
                for(int c=0;c<3;c++)pixels[j+c]=(pixels[j+c]*255u+alpha/2)/alpha;
        }
        if(fwrite(pixels,4,p.tw*p.th,stdout)!=p.tw*p.th)return 3;
        cairo_surface_destroy(surface);
    }
    return left!=0;
}
