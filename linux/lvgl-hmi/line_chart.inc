// One LVGL chart per widget. The scatter series keep explicit X positions
// and segment indices, including for gaps and non-auto point spacing.
#include <math.h>
#include <float.h>
#include "src/misc/lv_area_private.h"

typedef struct {
    uint32_t rgba;
    int width,opa;
} plot_pen_t;
typedef struct {
    char *text,*face;
    uint32_t rgba;
    int size,weight,spacing,left,right,top,dx,dy,opa;
    bool show,italic;
} plot_label_t;
typedef struct {
    double value;
    char *raw;
    plot_label_t state;
    plot_pen_t line,point,border;
    int x,y;
    bool custom_point;
} plot_cell_t;
typedef struct {
    double value;
    bool percent;
} plot_padding_t;
typedef struct line_plot {
    lv_obj_t *obj;
    unsigned count,series;
    int gap,axis_y,w,h,stroke_bound;
    bool dirty;
    double min,max,step;
    plot_padding_t pad_top,pad_bottom;
    plot_pen_t axis;
    plot_label_t *names;
    int32_t *xs[16],*ys[16];
    plot_cell_t cells[];
} plot_t;

enum { P_VALUE,P_MIN,P_MAX,P_PAD_TOP,P_PAD_BOTTOM,P_STEP,P_GAP,P_AXIS_COLOR,P_AXIS_WIDTH,P_AXIS_OPA,
       P_LINE_COLOR,P_LINE_WIDTH,P_LINE_OPA,P_DOT_COLOR,P_DOT_SIZE,P_DOT_OPA,P_BORDER,P_EDGE,
       P_NAME,P_STATE=P_NAME+13 };
#define P_LABEL_FIELDS(k) k,"show_" k,k "_color",k "_opacity",k "_font-family",k "_font-size",k "_font-weight",k "_font-style",k "_letter-spacing",k "_margin-left",k "_margin-right",k "_margin-top",k "_transform"
static const char *const plot_fields[]={
    "value","min","max","range_padding_top","range_padding_bottom","range_step","gap","axis_color","axis_width","axis_opacity",
    "line_color","line_width","line_opacity","point_color","point_size","point_opacity","point_border-width","point_border-color",
    P_LABEL_FIELDS("name"),P_LABEL_FIELDS("state")
};
#undef P_LABEL_FIELDS

static bool plot_route(plot_t *p,const char *key,uint32_t *route){
    char *end;
    unsigned long i=strtoul(key,&end,10);
    if(end==key||*end!='_'||i>=p->series*p->count)return false;
    for(unsigned f=0;f<sizeof(plot_fields)/sizeof(*plot_fields);f++){
        if(strcmp(end+1,plot_fields[f]))continue;
        if((f>=P_NAME&&f<P_STATE&&i>=p->count)||(f>=P_MIN&&f<=P_AXIS_OPA&&i))return false;
        *route=(uint32_t)i*256+f;
        return true;
    }
    return false;
}
static bool plot_copy(char **dst,const char *text){
    size_t n=strlen(text)+1;
    char *next=realloc(*dst,n);
    if(!next)return false;
    memcpy(next,text,n);
    *dst=next;
    return true;
}
static bool plot_apply(plot_t *p,uint32_t route,const char *text){
    unsigned i=route>>8,f=route&255;
    if(!text||i>=p->count*p->series)return false;
    plot_cell_t *v=p->cells+i;
    if(!p->dirty)lv_obj_invalidate(p->obj);
    p->dirty=true;
    if(f>=P_PAD_TOP&&f<=P_STEP){
        char *end;
        double value=strtod(text,&end);
        bool percent=f!=P_STEP&&*end=='%'&&end[1]=='\0';
        if(*text&&(end==text||(*end&&!percent)||!isfinite(value)||value<0||(f==P_STEP&&value==0)))return false;
        if(f==P_STEP)p->step=value;
        else {
            plot_padding_t *pad=f==P_PAD_TOP?&p->pad_top:&p->pad_bottom;
            *pad=(plot_padding_t){value,percent};
        }
        return true;
    }
    if(f<=P_MAX){
        char *end;
        double value=strtod(text,&end);
        if(*end||!*text||!isfinite(value))value=NAN;
        if(f==P_MIN)p->min=value;
        else if(f==P_MAX)p->max=value;
        else {
            v->value=value;
            if(!plot_copy(&v->raw,text))return false;
        }
        return true;
    }
    if(f==P_NAME||f==P_STATE)return plot_copy(f==P_NAME?&p->names[i].text:&v->state.text,text);
    if(f==P_NAME+4||f==P_STATE+4)return plot_copy(f==P_NAME+4?&p->names[i].face:&v->state.face,text);
    char *end;
    bool color=text[0]=='#';
    long x=strtol(text+color,&end,color?16:10);
    if(color && (strlen(text)!=9||*end))return false;
    if(!color && (x < -32767||x>32767))return false;
    unsigned rgba=(unsigned)x;
    int n=color?0:(int)x;
    switch(f){
        case P_GAP:p->gap=LV_MAX(n,0);lv_obj_refresh_self_size(p->obj);break;
        case P_AXIS_COLOR:p->axis.rgba=rgba;break;
        case P_AXIS_WIDTH:p->axis.width=LV_CLAMP(0,n,4096);break;
        case P_AXIS_OPA:p->axis.opa=LV_CLAMP(0,n,255);break;
        case P_LINE_COLOR:v->line.rgba=rgba;break;
        case P_LINE_WIDTH:
            v->line.width=LV_CLAMP(0,n,4096);
            // LVGL computes the draw task bounds before DRAW_TASK_ADDED.
            // Reserve space for the widest segment, then set its actual pen.
            if(v->line.width>p->stroke_bound){
                p->stroke_bound=v->line.width;
                lv_obj_set_style_line_width(p->obj,p->stroke_bound,LV_PART_ITEMS);
            }
            break;
        case P_LINE_OPA:v->line.opa=LV_CLAMP(0,n,255);break;
        case P_DOT_COLOR:v->point.rgba=rgba;v->custom_point=true;break;
        case P_DOT_SIZE:v->point.width=LV_CLAMP(0,n,4096);break;
        case P_DOT_OPA:v->point.opa=LV_CLAMP(0,n,255);break;
        case P_BORDER:v->border.width=LV_CLAMP(0,n,4096);break;
        case P_EDGE:v->border.rgba=rgba;break;
        default:{
            bool state=f>=P_STATE;
            plot_label_t *label=state?&v->state:p->names+i;
            switch(f-(state?P_STATE:P_NAME)){
                case 1:label->show=n!=0;break;
                case 2:label->rgba=rgba;break;
                case 3:label->opa=LV_CLAMP(0,n,255);break;
                case 5:label->size=LV_CLAMP(1,n,256);break;
                case 6:label->weight=LV_CLAMP(1,n,1000);break;
                case 7:label->italic=n!=0;break;
                case 8:label->spacing=n;break;
                case 9:label->left=n;break;
                case 10:label->right=n;break;
                case 11:label->top=n;break;
                case 12:{
                    if(*end!=',')return false;
                    long dy=strtol(end+1,&end,10);
                    if(*end||dy< -32767||dy>32767)return false;
                    label->dx=n;label->dy=(int)dy;break;
                }
                default:return false;
            }
        }
    }
    return true;
}

static const char *plot_state(const plot_cell_t *c){
    return c->state.text?c->state.text:c->raw;
}
#define PLOT_SCALE 16384
static int plot_scaled(int n,int span){
    return span<=0?0:(int)(((int64_t)n*PLOT_SCALE+span-1)/span);
}
// Match line-chart-geometry.js. Both ends use the same unpadded span.
// Snap almost-integral quotients first so 0.3 / 0.1 doesn't lose a step.
static double plot_bound(double limit,double span,plot_padding_t pad,double step,bool upper){
    double delta=pad.percent?span*(pad.value/100.0):pad.value;
    double value=upper?limit+delta:limit-delta;
    if(!isfinite(value))return limit;
    if(step<=0)return value;
    double units=value/step;
    if(!isfinite(units))return value;
    double nearest=round(units);
    if(fabs(units-nearest)<=4*DBL_EPSILON*fabs(units))units=nearest;
    double result=(upper?ceil(units):floor(units))*step;
    return isfinite(result)?result:value;
}
static void plot_layout(plot_t *p){
    int w=LV_MAX(0,lv_obj_get_content_width(p->obj)),h=LV_MAX(0,lv_obj_get_content_height(p->obj));
    if(!p->dirty && w==p->w && h==p->h)return;
    p->dirty=false;p->w=w;p->h=h;
    double lo=INFINITY,hi=-INFINITY;
    int names=0,states=0;
    for(unsigned i=0;i<p->count;i++){
        plot_label_t *name=p->names+i;
        if(name->show && name->text && *name->text)names=LV_MAX(names,name->size);
    }
    for(unsigned i=0;i<p->series*p->count;i++){
        plot_cell_t *v=p->cells+i;
        if(!isfinite(v->value))continue;
        lo=fmin(lo,v->value);hi=fmax(hi,v->value);
        if(v->state.show && *plot_state(v))states=LV_MAX(states,v->state.size);
    }
    bool has_data=isfinite(lo);
    if(!has_data){lo=0;hi=1;}
    if(isfinite(p->min))lo=p->min;
    if(isfinite(p->max))hi=p->max;
    if(hi<=lo){
        if(isfinite(p->max)&&!isfinite(p->min))lo=hi-fmax(fabs(hi)*0.1,1);
        else hi=lo+fmax(fabs(lo)*0.1,1);
    }
    if(has_data&&(p->step>0||p->pad_top.value>0||p->pad_bottom.value>0)){
        double span=hi-lo;
        double low=isfinite(p->min)?lo:plot_bound(lo,span,p->pad_bottom,p->step,false);
        double high=isfinite(p->max)?hi:plot_bound(hi,span,p->pad_top,p->step,true);
        if(high>low&&isfinite(high-low)){lo=low;hi=high;}
    }
    int axis=LV_MAX(0,h-(names?(int)lround(names*1.35)+10:0));
    int top=LV_MIN(axis,states?(int)lround(states*1.35)+12:0);
    p->axis_y=axis;
    double gap=p->gap?p->gap:(p->count>1?(double)w/(p->count-1):0);
    double first=(w-gap*(p->count-1))/2;
    for(unsigned col=0;col<p->series;col++){
        for(unsigned i=0;i<p->count;i++){
            plot_cell_t *v=p->cells+col*p->count+i;
            v->x=(int)lround(first+i*gap);
            p->xs[col][i]=plot_scaled(LV_CLAMP(0,v->x,w),w);
            p->ys[col][i]=LV_CHART_POINT_NONE;
            if(!isfinite(v->value))continue;
            double ratio=(v->value-lo)/(hi-lo);
            v->y=axis-(int)lround(fmax(0,fmin(1,ratio))*(axis-top));
            if(v->x>=0 && v->x<=w)p->ys[col][i]=plot_scaled(h-v->y,h);
        }
    }
}

static lv_opa_t plot_alpha(uint32_t rgba,int opacity,int host){
    return (lv_opa_t)(((rgba&255)*opacity*host+32512)/65025);
}
static void plot_pen(lv_draw_line_dsc_t *d,plot_pen_t pen,int host){
    d->color=lv_color_hex(pen.rgba>>8);
    d->opa=pen.width?plot_alpha(pen.rgba,pen.opa,host):0;
    d->width=LV_MAX(1,pen.width);
    d->round_start=d->round_end=1;
    d->raw_end=0;
}
static void plot_label(lv_layer_t *layer,plot_label_t *s,const char *text,int x,int y,bool above,int host){
    if(!s->show||!text||!*text)return;
    lv_draw_label_dsc_t d;
    lv_draw_label_dsc_init(&d);
    d.opa=plot_alpha(s->rgba,s->opa,host);
    if(!d.opa)return;
    const lv_font_t *font=resource_font_styled(NULL,s->face,s->size,s->weight,s->italic);
    d.font=font?font:LV_FONT_DEFAULT;
    d.text=text;
    d.letter_space=s->spacing;
    // Plot labels are intrinsically sized. LVGL can skip word wrapping
    // during measurement and drawing. Center multiline captions per line.
    d.flag=LV_TEXT_FLAG_FIT;
    d.align=strpbrk(text,"\r\n")?LV_TEXT_ALIGN_CENTER:LV_TEXT_ALIGN_LEFT;
    lv_point_t sz;
    lv_text_get_size(&sz,text,d.font,s->spacing,0,LV_COORD_MAX,d.flag);
    if(sz.x<=0||sz.y<=0)return;
    int left=x-sz.x/2+s->left-s->right+s->dx;
    int top=y-(above?sz.y:0)+s->top+s->dy;
    lv_area_t area={left,top,left+sz.x-1,top+sz.y-1};
    d.color=lv_color_hex(s->rgba>>8);
    lv_draw_label(layer,&d,&area);
}

static void plot_overlay(plot_t *p,lv_layer_t *layer){
    lv_area_t outer,content,saved=layer->_clip_area,clip;
    lv_obj_get_coords(p->obj,&outer);
    if(!lv_area_intersect(&clip,&saved,&outer))return;
    layer->_clip_area=clip;
    lv_obj_get_content_coords(p->obj,&content);
    int left=content.x1,top=content.y1,axis=top+p->axis_y;
    int host=lv_obj_get_style_opa_recursive(p->obj,LV_PART_MAIN);
    lv_draw_line_dsc_t line;
    lv_draw_line_dsc_init(&line);
    plot_pen(&line,p->axis,host);
    line.p1=(lv_point_precise_t){left,axis};
    line.p2=(lv_point_precise_t){left+p->w,axis};
    lv_draw_line(layer,&line);
    for(unsigned j=0;j<p->series*p->count;j++){
        plot_cell_t *v=p->cells+j;
        if(!isfinite(v->value))continue;
        int x=left+v->x,y=top+v->y;
        // lv_map clamps X to the chart. Clip overhanging fixed-gap
        // segments here instead of creating fictitious points at the edge.
        if(j%p->count+1<p->count && isfinite(v[1].value) && (v->x<0||v[1].x>p->w)){
            plot_pen(&line,v->line,host);
            line.p1=(lv_point_precise_t){x,y};
            line.p2=(lv_point_precise_t){left+v[1].x,top+v[1].y};
            lv_draw_line(layer,&line);
        }
        if(v->point.width>0){
            int size=v->point.width;
            int border=(v->border.rgba&255)?v->border.width:0;
            int extent=size+border;
            int l=x-extent/2,t=y-extent/2;
            lv_area_t box={l,t,l+extent-1,t+extent-1};
            lv_draw_rect_dsc_t d;
            lv_draw_rect_dsc_init(&d);
            uint32_t color=v->custom_point?v->point.rgba:v->line.rgba;
            d.radius=LV_RADIUS_CIRCLE;
            d.bg_color=lv_color_hex(color>>8);
            d.bg_opa=plot_alpha(color,v->point.opa,host);
            d.border_color=lv_color_hex(v->border.rgba>>8);
            d.border_width=border;
            d.border_opa=plot_alpha(v->border.rgba,v->point.opa,host);
            lv_draw_rect(layer,&d,&box);
        }
    }
    for(unsigned i=0;i<p->count;i++){
        plot_label(layer,p->names+i,p->names[i].text,left+p->cells[i].x,axis+10,false,host);
        for(unsigned col=0;col<p->series;col++){
            plot_cell_t *v=p->cells+col*p->count+i;
            if(isfinite(v->value))plot_label(layer,&v->state,plot_state(v),left+v->x,top+v->y-v->point.width/2-7,true,host);
        }
    }
    layer->_clip_area=saved;
}

static void plot_event(lv_event_t *ev){
    plot_t *p=lv_event_get_user_data(ev);
    switch(lv_event_get_code(ev)){
        case LV_EVENT_GET_SELF_SIZE:{
            lv_point_t *size=lv_event_get_self_size_info(ev);
            size->x=LV_MAX(size->x,p->gap && p->count>1?p->gap*((int)p->count-1):650);
            size->y=LV_MAX(size->y,250);
            break;
        }
        case LV_EVENT_DRAW_MAIN_BEGIN:plot_layout(p);break;
        case LV_EVENT_DRAW_TASK_ADDED:{
            lv_draw_line_dsc_t *line=lv_draw_task_get_line_dsc(lv_event_get_draw_task(ev));
            if(!line || line->base.part!=LV_PART_ITEMS)break;
            unsigned col=line->base.id1,i=line->base.id2;
            if(col>=p->series||i>=p->count)break;
            plot_pen(line,p->cells[col*p->count+i].line,line->opa);
            break;
        }
        case LV_EVENT_DRAW_MAIN_END:plot_overlay(p,lv_event_get_layer(ev));break;
        case LV_EVENT_DELETE:
            for(unsigned j=0;j<p->count*p->series;j++){
                free(p->cells[j].raw);
                free(p->cells[j].state.face);
                free(p->cells[j].state.text);
            }
            for(unsigned i=0;i<p->count;i++){
                free(p->names[i].text);free(p->names[i].face);
            }
            free(p->names);free(p);
            break;
        default:break;
    }
}

static bool plot_setup(element_t *e){
    unsigned n=(e->opts[0]>>16)&255,series=(uint32_t)e->opts[0]>>24;
    if(!n||n>128||!series||series>16)return false;
    lv_obj_t *o=e->obj;
    plot_t *p=calloc(1,sizeof(*p)+n*series*sizeof(plot_cell_t));
    if(!p)return false;
    p->names=calloc(n,sizeof(*p->names));
    if(!p->names){free(p);return false;}
    e->plot=p;
    p->obj=o;p->count=n;p->series=series;
    p->min=p->max=NAN;p->dirty=true;
    p->axis=(plot_pen_t){0xa0aec0ff,1,255};
    lv_obj_remove_style_all(o);
    lv_obj_set_clickable(o,false);
    lv_obj_set_scrollable(o,false);
    lv_chart_set_type(o,LV_CHART_TYPE_SCATTER);
    lv_chart_set_point_count(o,n);
    lv_chart_set_div_line_count(o,0,0);
    lv_chart_set_axis_range(o,LV_CHART_AXIS_PRIMARY_X,0,PLOT_SCALE);
    lv_chart_set_axis_range(o,LV_CHART_AXIS_PRIMARY_Y,0,PLOT_SCALE);
    lv_obj_set_style_bg_opa(o,LV_OPA_TRANSP,LV_PART_INDICATOR);
    lv_obj_set_style_size(o,0,0,LV_PART_INDICATOR);
    p->stroke_bound=3;
    lv_obj_set_style_line_width(o,p->stroke_bound,LV_PART_ITEMS);
    lv_obj_set_send_draw_task_events(o,true);
    lv_obj_add_event_cb(o,plot_event,LV_EVENT_ALL,p);
    for(unsigned i=0;i<n;i++){
        p->names[i]=(plot_label_t){.show=true,.rgba=0x53657aff,.size=16,.opa=255,.weight=400};
    }
    static const uint32_t colors[]={0x247addff,0xc4551fff,0x218467ff,0x8154cfff,0xba4769ff,0x157f91ff};
    // LVGL draws scatter series from the tail and assigns id1 in draw order.
    for(unsigned col=series;col-->0;){
        uint32_t color=colors[col%6];
        lv_chart_series_t *s=lv_chart_add_series(o,lv_color_hex(color>>8),LV_CHART_AXIS_PRIMARY_Y);
        if(!s)return false;
        p->xs[col]=lv_chart_get_series_x_array(o,s);
        p->ys[col]=lv_chart_get_series_y_array(o,s);
        for(unsigned i=0;i<n;i++){
            plot_cell_t *v=p->cells+col*n+i;
            v->value=NAN;
            v->state=(plot_label_t){.rgba=0x233a52ff,.size=15,.opa=255,.weight=400};
            v->line=(plot_pen_t){color,3,255};
            v->point=(plot_pen_t){0,9,255};
        }
    }
    return true;
}

