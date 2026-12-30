#include "style_motion.h"
#include "carousel.h"
#include "buttonmatrix.h"
#include "resources.h"
#include "text_flow.h"
#include <stdlib.h>
#include <string.h>
#define NONE LV_BUTTONMATRIX_BUTTON_NONE
#define CTRL(x) LV_BUTTONMATRIX_CTRL_##x
typedef struct {
    resource_part_t *part;
    uint32_t w, h, fit, layout, gap, align, justify;
    char *text;
    char sources[4][97];
    int active;
    bool picture;
} icon_t;
typedef struct {
    uint16_t count, width, height, extent[2];
    bool dirty;
    int16_t xy[];
} key_line_t;
typedef struct text_rules text_rules_t;
typedef struct {
    uint32_t deadline;
    uint16_t confirmed, desired; // one-based key (zero = empty), or a per-key boolean
    bool waiting;
} check_slot_t;
typedef struct {
    matrix_t *next;
    unsigned timeout, count, waiting;
    bool single;
    check_slot_t slots[];
} check_sync_t;
typedef struct {
    text_rules_t *styles;
    icon_t *icon;
    key_line_t *line;
    char *id, *label, *extra[CONTENT_TEXTS-1];
    tc_track_t **playlists;
    unsigned slot, mask, hold, controlled;
} bm_key_t;
struct matrix {
    text_rules_t *shared;
    unsigned previous, last_checked;
    int extra;
    lv_obj_t *obj;
    lv_obj_t *viewport;
    uint32_t row_height, rows, visible_rows, scroll;
    uint16_t *row_heights;
    int16_t *column_widths; // Flattened keys: positive px, negative fr.
    int32_t rows_height;
    bm_key_t *keys;
    char **map;
    lv_buttonmatrix_ctrl_t *ctrl;
    uint32_t count, bytes, selection;
    unsigned active, empty_id;
    void (*show_empty)(unsigned,bool);
    bool dynamic, reset_on_hide;
    bool pending, controls, repaint, select, down, disabled;
    bool icons, custom_labels, boxes, has_motion;
    unsigned fit;
    indicator_t *indicator;
    content_layout_t *layout;
    content_position_t *positions;
    matrix_t *next;
    check_sync_t *sync;
};
static matrix_t *dirty;
static matrix_t *waiting_checks;
static void unlink_checks(matrix_t *m) {
    matrix_t **p=&waiting_checks;
    while(*p && *p!=m)p=&(*p)->sync->next;
    if(*p)*p=m->sync->next;
}
static unsigned scene_keys, scene_bytes;
#include "matrix_text.inc"
#include "matrix_box.inc"
#include "matrix_fit.inc"
#include "matrix_flow.inc"
#include "matrix_content.inc"
#include "matrix_indicator.inc"

// LVGL rebuilds button_areas on map/control, size and style changes.
// Override only the configured axes in that same table. Native painting,
// input, focus and the checked indicator all use these bounds.
static void apply_tracks(matrix_t *m) {
    if(!m->row_heights && !m->column_widths)return;
    lv_buttonmatrix_t *bm=(lv_buttonmatrix_t *)m->obj;
    if(!bm->button_areas || bm->btn_cnt!=m->count)return;
    int32_t y=lv_obj_get_style_space_top(m->obj,0);
    int32_t left=lv_obj_get_style_space_left(m->obj,0);
    int32_t width=lv_obj_get_content_width(m->obj);
    int32_t row_gap=lv_obj_get_style_pad_row(m->obj,0);
    int32_t gap=lv_obj_get_style_pad_column(m->obj,0);
    bool rtl=lv_obj_get_style_base_dir(m->obj,0)==LV_BASE_DIR_RTL;
    unsigned i=0;
    for(unsigned row=0;row<m->rows;row++){
        unsigned start=i;
        int32_t fixed=0,units=0;
        // slot includes the map's row separators.
        while(i<m->count && m->keys[i].slot==i+row){
            if(m->column_widths){
                int w=m->column_widths[i];
                if(w>0)fixed+=w;
                else units-=w;
            }
            i++;
        }
        int32_t space=LV_MAX(0,width-gap*((int32_t)(i-start)-1));
        int32_t flex=LV_MAX(0,space-fixed);
        int32_t used=0,px=0,x=0;
        for(unsigned j=start;j<i;j++){
            lv_area_t *a=bm->button_areas+j;
            if(m->row_heights){
                a->y1=y;
                a->y2=y+m->row_heights[row]-1;
            }
            if(!m->column_widths)continue;
            int w=m->column_widths[j];
            if(w>0)px+=w;
            else used-=w;
            // Round cumulative boundaries to avoid losing pixels to fractions.
            int32_t end=fixed>space ? (int32_t)((int64_t)space*px/fixed) : px;
            if(units)end+=(int32_t)((int64_t)flex*used/units);
            end+=(int32_t)(j-start)*gap;
            a->x1=left+(rtl?width-end:x);
            a->x2=left+(rtl?width-x:end)-1;
            x=end+gap;
        }
        if(m->row_heights)y+=m->row_heights[row]+row_gap;
    }
}

static void tracks_changed(lv_event_t *ev) {
    matrix_t *m=lv_event_get_user_data(ev);
    if(lv_event_get_target(ev)!=m->obj)return;
    if(lv_event_get_code(ev)==LV_EVENT_REFR_EXT_DRAW_SIZE){
        // A tall pressed key can extend above the matrix even in later rows.
        int32_t y=0,extent=0;
        unsigned row=0;
        for(unsigned i=0;i<m->count;i++){
            if(m->keys[i].slot!=i+row)y+=m->row_heights[row++]+lv_obj_get_style_pad_row(m->obj,0);
            if(m->ctrl[i]&CTRL(POPOVER))extent=LV_MAX(extent,m->row_heights[row]-y);
        }
        lv_event_set_ext_draw_size(ev,extent);
        return;
    }
    apply_tracks(m);
}

static void apply_controls(matrix_t *m) {
    lv_buttonmatrix_set_ctrl_map(m->obj,m->ctrl);
    apply_tracks(m);
}

// The viewport owns placement, container styles and scroll state. The child
// owns LVGL's button areas, so drawing and hit testing use the same offsets.
static void resize_rows(matrix_t *m) {
    if(!m->viewport)return;
    int32_t gap=LV_MAX(0,lv_obj_get_style_pad_row(m->viewport,0));
    int32_t column=LV_MAX(0,lv_obj_get_style_pad_column(m->viewport,0));
    int32_t h=LV_MAX(0,lv_obj_get_content_height(m->viewport));
    // Only dynamic matrices have one key per row. Hidden fixed keys keep their cell.
    int32_t count=m->dynamic?m->active:m->rows;
    if(lv_obj_get_style_pad_row(m->obj,0)!=gap)
        lv_obj_set_style_pad_row(m->obj,gap,0);
    if(lv_obj_get_style_pad_column(m->obj,0)!=column)
        lv_obj_set_style_pad_column(m->obj,column,0);
    int32_t total=0;
    if(count) {
        if(m->row_heights)total=m->rows_height+(count-1)*gap;
        else if(m->row_height)total=count*(int32_t)m->row_height+(count-1)*gap;
        else if(!(m->fit&4)){
            int32_t visible=LV_MIN(count,(int32_t)m->visible_rows);
            total=LV_MAX(count*(gap+1)-gap,((h+gap)*count)/visible-gap);
        }
    }
    if(m->row_heights || m->row_height || !(m->fit&4)) {
        if(lv_obj_get_style_height(m->obj,0)!=total)lv_obj_set_height(m->obj,total);
    }
}

static void viewport_changed(lv_event_t *ev) {
    matrix_t *m=lv_event_get_user_data(ev);
    if(lv_event_get_target(ev)==m->viewport)resize_rows(m);
}

static void dispose(matrix_t *m) {
    if(m->sync){
        if(m->sync->waiting)unlink_checks(m);
        free(m->sync);
    }
    matrix_t **link = &dirty;
    while (*link && *link != m)
        link = &(*link)->next;
    if (*link)
        *link = m->next;
    if (m->obj) {
        scene_keys -= m->count;
        scene_bytes -= m->bytes;
    }
    if (m->keys)
        for (unsigned i = 0; i < m->count; i++) {
            tc_track_t **slots=m->keys[i].playlists;
            if(slots){
                for(int j=0;j<CONTENT_TEXTS;j++){tc_clear(slots[j]);free(slots[j]);}
                free(slots);
            }
            icon_t *icon = m->keys[i].icon;
            if (icon) {
                if (icon->part) resource_part_destroy(icon->part);
                free(icon->text);
                free(icon);
            } else if (m->keys[i].label)
                free(m->keys[i].label);
            else if (m->map && m->keys[i].id)
                free(m->map[m->keys[i].slot]);
            free(m->keys[i].line);
            free_text_rules(m->keys[i].styles);
            for(int j=0;j<CONTENT_TEXTS-1;j++)free(m->keys[i].extra[j]);
            free(m->keys[i].id);
        }

    indicator_stop(m->indicator);
    free(m->indicator);
    free(m->positions);
    free(m->layout);
    free(m->row_heights);
    free(m->column_widths);
    free(m->ctrl);
    free(m->map);
    free(m->keys);
    free_text_rules(m->shared);
    free(m);
}
static void deleted(lv_event_t *ev) { dispose(lv_event_get_user_data(ev)); }
static bool utf8_ok(const unsigned char *s) {
    while (*s) {
        unsigned c = *s++;
        if (c < 128)
            continue;
        if (c < 194 || c > 244)
            return false;
        if ((c == 224 && *s < 160) || (c == 237 && *s >= 160) || (c == 240 && *s < 144) ||
            (c == 244 && *s >= 144))
            return false;
        for (int n = c < 224 ? 1 : c < 240 ? 2 : 3; n; n--)
            if ((*s++ & 192) != 128)
                return false;
    }
    return true;
}
static bool text_ok(const char *s) {
    return s && *s && strcmp(s, "\n") && strlen(s) <= 1024 && utf8_ok((const unsigned char *)s);
}
typedef struct {
    FILE *file;
    unsigned left;
} reader_t;
static bool take(reader_t *r, uint32_t *v) {
    if (r->left < 4 || fread(v, 4, 1, r->file) != 1)
        return false;
    r->left -= 4;
    return true;
}
static char *read_string(reader_t *r, unsigned max) {
    uint32_t n;
    if (!take(r, &n) || !n || n > max || n > r->left)
        return NULL;
    char *s = malloc(n + 1);
    if (!s)
        return NULL;
    if (fread(s, 1, n, r->file) != n || memchr(s, 0, n)) {
        free(s);
        return NULL;
    }
    s[n] = 0;
    r->left -= n;
    return s;
}
static bool read_layout(reader_t *r, content_layout_t *l) {
    if (!take(r,&l->direction) || (l->direction>4 && (l->direction<8 || l->direction>11))) return false;
    for(int i=0;i<3;i++)
        if(!take(r,&l->align[i]) || l->align[i]>(i==2?2u:5u)) return false;
    for(int a=0;a<2;a++) {
        if(!take(r,&l->gap[a]) || l->gap[a]>1024 || !take(r,&l->count[a]) ||
           l->count[a]>64 || !!l->count[a]!=(l->direction==4)) return false;
        for(unsigned i=0;i<l->count[a];i++) {
            uint32_t v;
            if(!take(r,&v) || (int32_t)v < -100 || (int32_t)v>100000) return false;
            l->tracks[a][i]=(int32_t)v;
        }
    }
    return true;
}
static bool read_edges(reader_t *r, int16_t *dst, int count, int min) {
    for (int i=0;i<count;i+=2) {
        uint32_t pair;
        if (!take(r,&pair)) return false;
        for (int j=0;j<2;j++) {
            int v=(int16_t)(pair>>(16*j));
            if (v<min || v>4096) return false;
            dst[i+j]=v;
        }
    }
    return true;
}
static bool read_spacing(reader_t *r,content_position_t *p,int slots) {
    uint32_t flags;
    if (!take(r,&flags) || flags>>(4+2*slots) || !read_edges(r,p->padding,4,0)) return false;
    p->mask=flags&15;
    for(int i=0;i<slots;i++)p->cross[i]=(flags>>(4+2*i))&3;
    for(int i=0;i<slots;i++)
        if(!read_edges(r,p->margin[i],4,-4096) || !read_edges(r,p->offset[i],2,-4096)) return false;
    return true;
}
static bool read_position(reader_t *r, const content_layout_t *l,content_position_t *p,int slots,unsigned present) {
    uint32_t v;
    if(l->direction!=4) {
        if(!take(r,&v))return false;
        if(slots<4){
            if(v>5)return false;
            p->before[1]=v&1;
            p->before[2]=v>>1;
            return true;
        }
        unsigned bits=slots>=5?3:2, mask=(1u<<bits)-1;
        for(int j=1;j<slots;j++,v>>=bits){
            if((int)(v&mask)>j)return false;
            p->before[j]=v&mask;
        }
        return v==0;
    }
    for(int i=0;i<slots;i++) {
        for(int a=0;a<2;a++) {
            if(!take(r,&v) || (v>>16)>2) return false;
            content_cell_t c={(uint8_t)v,(uint8_t)(v>>8),(uint8_t)(v>>16)};
            if(c.start+c.span>l->count[a] || (!c.span && (present&(1u<<i)))) return false;
            p->cells[i][a]=c;
        }
        if(!!p->cells[i][0].span!=!!p->cells[i][1].span) return false;
    }
    return true;
}
matrix_t *bm_create(lv_obj_t *parent, FILE *input, uint32_t length) {
    enum { ROW_HEIGHTS = 1u << 6, COLUMN_WIDTHS = 1u << 7, OPTIMISTIC = 1u << 8 };
    reader_t r = {input, length};
    uint32_t version, flags, selected, rows, count, sizes[64], total = 0;
    // Includes up to 256 IDs, image records and six layout slots, plus 64 KiB of text.
    if (length > 160u*1024u || !take(&r, &version) || (version < 1 || version > 9) || !take(&r, &flags) ||
        (flags & ~((version>=4?63u:51u) | ROW_HEIGHTS | COLUMN_WIDTHS | OPTIMISTIC)) || (flags&3)==2 || !take(&r, &selected) || !take(&r, &rows) || !rows || rows > 64 ||
        !take(&r, &count) || !count || count > 256 || selected > count || scene_keys + count > 4096)
        return NULL;
    int slots=version>=9?CONTENT_SLOTS:version>=8?5:version>=7?4:version>=5?3:2;
    uint32_t height=0,visible=0,scroll=0,timeout=0;
    if((flags&OPTIMISTIC) && (!take(&r,&timeout) || !timeout || timeout>600000))return NULL;
    if ((flags & 8) && (flags & (ROW_HEIGHTS | COLUMN_WIDTHS))) return NULL;
    if ((flags & ROW_HEIGHTS) && !(flags & 16)) return NULL;
    if (flags & 16) {
        if (!take(&r,&height) || height>4096 || !take(&r,&visible) || visible>64 ||
            !take(&r,&scroll) || (scroll && scroll!=2 && scroll!=3)) return NULL;
        if (flags & 8) {
            if (!visible) return NULL;
        } else if (visible || ((flags & ROW_HEIGHTS) ? height!=0 : height==0)) return NULL;
    }
    indicator_t motion = {0};
    bool animated=version==3 || (flags&4);
    if (animated && (!(flags & 1) || !take(&r,&motion.effects) || !motion.effects || motion.effects > 7 ||
        !take(&r,&motion.duration) || !motion.duration || motion.duration > 5000 ||
        !take(&r,&motion.easing) || motion.easing > 3 ||
        !take(&r,&motion.scale) || !motion.scale || motion.scale > 1000)) return NULL;
    content_layout_t layout={0};
    if(version>=4 && !read_layout(&r,&layout)) return NULL;
    for (unsigned i = 0; i < rows; i++) {
        if (!take(&r, sizes + i) || !sizes[i] || sizes[i] > count)
            return NULL;
        total += sizes[i];
    }
    if (total != count || ((flags&8) && count!=rows))
        return NULL;
    matrix_t *m = calloc(1, sizeof(*m));
    if (!m)
        return NULL;
    m->count = count;
    m->rows = rows;
    m->dynamic = (flags & 8) != 0;
    m->reset_on_hide = (flags & 32) != 0;
    m->active = m->dynamic ? 0 : count;
    if(timeout){
        unsigned n=(flags&1)?1:count;
        m->sync=calloc(1,sizeof(check_sync_t)+n*sizeof(check_slot_t));
        if(!m->sync)goto fail;
        m->sync->count=n;
        m->sync->single=flags&1;
        m->sync->timeout=timeout;
    }
    if (flags & ROW_HEIGHTS) {
        m->row_heights=malloc(rows*sizeof(*m->row_heights));
        if(!m->row_heights)goto fail;
        for(unsigned i=0;i<rows;i++){
            uint32_t h;
            if(!take(&r,&h) || h<1 || h>4096)goto fail;
            m->row_heights[i]=(uint16_t)h;
            m->rows_height+=(int32_t)h;
        }
    }
    if (flags & COLUMN_WIDTHS) {
        m->column_widths=malloc(count*sizeof(*m->column_widths));
        if(!m->column_widths)goto fail;
        for(unsigned i=0;i<count;i++){
            uint32_t w;
            if(!take(&r,&w) || !w || (int32_t)w < -99 || (int32_t)w>4096)goto fail;
            m->column_widths[i]=(int16_t)(int32_t)w;
        }
    }
    if(version>=4) {
        m->layout=malloc(sizeof(layout));
        m->positions=calloc(count,sizeof(*m->positions));
        if(!m->layout || !m->positions) goto fail;
        *m->layout=layout;
    }
    m->keys = calloc(count, sizeof(bm_key_t));
    m->map = calloc(count + rows, sizeof(char *));
    m->ctrl = calloc(count, sizeof(*m->ctrl));
    if (!m->keys || !m->map || !m->ctrl)
        goto fail;
    unsigned row = 0, last = sizes[0], checks = 0, points_left=(32768+4096)/2;
    static const unsigned bits[] = {CTRL(HIDDEN),     CTRL(DISABLED),  CTRL(CHECKABLE), CTRL(CHECKED),
                                    CTRL(CLICK_TRIG), CTRL(NO_REPEAT), CTRL(POPOVER),   CTRL(RECOLOR)};
    for (unsigned i = 0; i < count; i++) {
        if (i == last) {
            m->map[i + row] = "\n";
            last += sizes[++row];
        }
        bm_key_t *k = m->keys + i;
        k->slot = i + row;
        k->id = read_string(&r, 96);
        if (!k->id || strspn(k->id, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-") !=
                          strlen(k->id))
            goto fail;
        for (unsigned j = 0; j < i; j++)
            if (!strcmp(k->id, m->keys[j].id))
                goto fail;
        char *s = m->map[k->slot] = read_string(&r, 1024);
        if (!text_ok(s))
            goto fail;
        m->bytes += strlen(s);
        unsigned present_slots=0;
        for(int j=0;j<LV_MIN(slots-2,CONTENT_TEXTS-1);j++){
            uint32_t present;
            if(!take(&r,&present)||present>1)goto fail;
            if(present){
                k->extra[j]=read_string(&r,1024);
                if(!text_ok(k->extra[j]))goto fail;
                m->bytes+=strlen(k->extra[j]);
                present_slots|=4u<<j;
            }
        }
        uint32_t width, ctrl;
        if (!take(&r, &width) || !width || width > 15 || !take(&r, &ctrl) || ctrl > 255 ||
            !take(&r, &k->controlled) || ((k->controlled>>6)&~(present_slots>>2)) || !take(&r, &k->mask) || k->mask > 4 ||
            !take(&r, &k->hold) || k->hold > INT32_MAX || ((k->mask & 2) && !k->hold))
            goto fail;
        if ((flags & 1) && !!(flags & 2) != !!(k->controlled & 32))
            goto fail;
        if (version >= 2) {
            uint32_t w;
            if (!take(&r, &w) || w > 4096)
                goto fail;
            if (w) {
                icon_t *v = k->icon = calloc(1, sizeof(*v));
                if (!v)
                    goto fail;
                v->active = -1;
                v->w = w;
                v->text = s;
                m->map[k->slot] = " ";
                m->icons = true;
                if (!take(&r, &v->h) || !v->h || v->h > 4096 || !take(&r, &v->fit) || v->fit > 4 ||
                    !take(&r, &v->layout) || v->layout > 4 || !take(&r, &v->gap) || v->gap > 1024 ||
                    !take(&r, &v->align) || v->align > 2 || !take(&r, &v->justify) || v->justify > 2)
                    goto fail;
            }
        }
        if (version>=9) {
            uint32_t record,w,h;
            if(!take(&r,&record) || record==2 || record>points_left+1)goto fail;
            if(record){
                unsigned count_points=record-1;
                points_left-=count_points;
                if(!take(&r,&w) || !take(&r,&h) || w>32767 || h>32767 ||
                   (!count_points && ((w==0)==(h==0))))goto fail;
                k->line=calloc(1,sizeof(key_line_t)+2*count_points*sizeof(int16_t));
                if(!k->line)goto fail;
                k->line->count=count_points;
                k->line->width=w;
                k->line->height=h;
                k->line->dirty=true;
                present_slots|=1u<<CONTENT_LINE;
            }
        }
        if (version>=4) {
            if (version>=6 && !read_spacing(&r,&m->positions[i],slots)) goto fail;
            if(k->icon)present_slots|=1;
            if(strcmp(s," ") || (k->controlled&1))present_slots|=2;
            if(!read_position(&r,m->layout,&m->positions[i],slots,present_slots))goto fail;
            if (!k->icon) {
                // Route plain labels through the same measured content pass.
                k->label=s;
                m->map[k->slot]=" ";
            }
        }
        if(m->dynamic && !(k->controlled&4))goto fail;
        m->ctrl[i] = width;
        if (k->controlled & 4)
            ctrl |= 1;
        if (k->controlled & 8)
            ctrl |= 2;
        if (ctrl & 8)
            checks++;
        if(m->sync && (ctrl&8) && (k->controlled&32)){
            if(m->sync->single)m->sync->slots[0].confirmed=i+1;
            else m->sync->slots[i].confirmed=1;
        }
        for (unsigned b = 0; b < 8; b++)
            if (ctrl & (1u << b))
                m->ctrl[i] |= bits[b];
    }
    if (r.left || m->bytes > 65536 || scene_bytes + m->bytes > 524288 || ((flags & 1) && checks > 1))
        goto fail;
    m->map[count + rows - 1] = "";
    if(m->dynamic)m->map[1]=""; // Empty list keeps one hidden native sentinel.
    if(flags&16) {
        m->row_height=height;
        m->visible_rows=visible;
        m->scroll=scroll;
        m->viewport=lv_obj_create(parent);
        if(!m->viewport)goto fail;
        lv_obj_remove_style_all(m->viewport);
        lv_obj_set_scrollable(m->viewport,false);
        lv_obj_set_clickable(m->viewport,true);
        lv_obj_set_style_pad_row(m->viewport,4,0);
        lv_obj_set_style_pad_column(m->viewport,4,0);
        parent=m->viewport;
    }
    m->obj = lv_buttonmatrix_create(parent);
    if (!m->obj)
        goto fail;
    scene_keys += count;
    scene_bytes += m->bytes;
    lv_obj_add_event_cb(m->obj, deleted, LV_EVENT_DELETE, m);
    lv_obj_remove_style_all(m->obj);
    if(m->viewport) {
        lv_obj_set_size(m->obj,lv_pct(100),0);
        lv_obj_add_event_cb(m->viewport,viewport_changed,LV_EVENT_SIZE_CHANGED,m);
        lv_obj_add_event_cb(m->viewport,viewport_changed,LV_EVENT_STYLE_CHANGED,m);
    }
    lv_obj_set_clickable(m->obj, true);
    lv_obj_set_scrollable(m->obj, false);
    lv_obj_set_style_pad_row(m->obj, 4, 0);
    lv_obj_set_style_pad_column(m->obj, 4, 0);
    lv_obj_set_style_bg_color(m->obj, lv_color_hex(0x334155), LV_PART_ITEMS);
    lv_obj_set_style_bg_opa(m->obj, LV_OPA_COVER, LV_PART_ITEMS);
    lv_obj_set_style_radius(m->obj, 6, LV_PART_ITEMS);
    lv_obj_set_style_text_color(bm_host(m), lv_color_white(), 0);
    lv_obj_set_style_bg_color(m->obj, lv_color_hex(0x2563eb), LV_PART_ITEMS | LV_STATE_CHECKED);
    lv_obj_set_style_bg_color(m->obj, lv_color_hex(0x64748b), LV_PART_ITEMS | LV_STATE_PRESSED);
    lv_obj_set_style_bg_color(m->obj, lv_color_hex(0x475569), LV_PART_ITEMS | LV_STATE_DISABLED);
    lv_obj_set_style_text_color(m->obj, lv_color_hex(0x94a3b8), LV_PART_ITEMS | LV_STATE_DISABLED);
    lv_buttonmatrix_set_map(m->obj, (const char *const *)m->map);
    lv_buttonmatrix_set_one_checked(m->obj, flags & 1);
    if(m->row_heights || m->column_widths){
        lv_obj_add_event_cb(m->obj,tracks_changed,LV_EVENT_SIZE_CHANGED,m);
        lv_obj_add_event_cb(m->obj,tracks_changed,LV_EVENT_STYLE_CHANGED,m);
        if(m->row_heights)lv_obj_add_event_cb(m->obj,tracks_changed,LV_EVENT_REFR_EXT_DRAW_SIZE,m);
    }
    apply_controls(m);
    resize_rows(m);
    lv_obj_refresh_ext_draw_size(m->obj);
    lv_buttonmatrix_set_selected_button(m->obj, selected && selected<=m->active ? selected - 1 : NONE);
    if (m->dynamic && selected) {
        m->selection = selected - 1;
        m->select = true;
    }
    if (m->icons || m->layout) {
        for (unsigned i = 0; i < count; i++) {
            icon_t *v = m->keys[i].icon;
            if (v && v->w && !(v->part = resource_part_create(m->obj, v->w, v->h, v->fit))) {
                lv_obj_delete(m->obj);
                return NULL;
            }
        }
        lv_obj_add_event_cb(m->obj, content_event, LV_EVENT_ALL, m);
    }
    if (animated) {
        m->indicator = malloc(sizeof(motion));
        if (!m->indicator) {
            lv_obj_delete(m->obj);
            return NULL;
        }
        motion.owner = m->obj;
        motion.target = checked_index(m);
        *m->indicator = motion;
        lv_obj_add_event_cb(m->obj,indicator_event,LV_EVENT_DRAW_MAIN | LV_EVENT_PREPROCESS,m);
        lv_obj_add_event_cb(m->obj,indicator_event,LV_EVENT_SIZE_CHANGED,m);
    }
    return m;
fail:
    dispose(m);
    return NULL;
}
lv_obj_t *bm_obj(matrix_t *m) { return m->obj; }
lv_obj_t *bm_host(matrix_t *m) { return m->viewport ? m->viewport : m->obj; }
unsigned bm_scroll(matrix_t *m) { return m->scroll; }
bool bm_bind_empty(matrix_t *m,unsigned id,void (*show)(unsigned,bool)){
    if(!m->dynamic || !m->viewport || m->show_empty)return false;
    m->empty_id=id;
    m->show_empty=show;
    show(id,!m->active);
    return true;
}
// m->ctrl still contains the committed state until bm_release. LVGL may
// already have toggled its private control map in the release handler.
static unsigned prior_checked(matrix_t *m){
    unsigned n=m->last_checked;
    if(n && n<=m->active && (m->ctrl[n-1]&(CTRL(CHECKED)|CTRL(HIDDEN)))==CTRL(CHECKED))return n;
    unsigned i=checked_index(m);
    return i<m->active?i+1:0;
}
static void event_fields(bm_key_t *k,matrix_t *m,bool checked,const char **s,unsigned texts){
    icon_t *v=k->icon;
    s[0]=v?v->text:k->label?k->label:m->map[k->slot];
    for(unsigned j=1;j<texts;j++)s[j]=k->extra[j-1]?k->extra[j-1]:"";
    if(k->playlists)for(unsigned j=0;j<texts;j++)if(k->playlists[j])s[j]=tc_current(k->playlists[j]);
    s[texts]=v?v->sources[checked&&v->sources[1][0]?1:0]:"";
}
static bool optimistic_key(matrix_t *m,unsigned i){
    return m->sync && !m->disabled && i<m->active && (m->keys[i].controlled&32) &&
           (m->ctrl[i]&(CTRL(CHECKABLE)|CTRL(DISABLED)|CTRL(HIDDEN)))==CTRL(CHECKABLE);
}
size_t bm_action_snapshot(matrix_t *m,unsigned item,uint32_t revision,char out[BM_EVENT_MAX],bool released){
    if(!m || !item || item>m->active)return 0;
    uint32_t prev=prior_checked(m);
    bm_key_t *key=m->keys+item-1;
    bool checked=(key->controlled&32)?!!(m->ctrl[item-1]&CTRL(CHECKED)):
        lv_buttonmatrix_has_button_ctrl(m->obj,item-1,CTRL(CHECKED));
    if(released && optimistic_key(m,item-1))checked=m->sync->single || !checked;
    unsigned texts=2;
    for(unsigned j=1;j<CONTENT_TEXTS-1;j++)
        if(key->extra[j] || (prev && m->keys[prev-1].extra[j]))texts=j+2;
    memcpy(out,"\0BM",3);
    out[3]=(char)('0'+texts-1);
    memcpy(out+4,&revision,4);
    memcpy(out+8,&prev,4);
    out[12]=checked|(prev?2:0);
    const char *fields[2*CONTENT_SLOTS]={0};
    unsigned count=2*(texts+1);
    event_fields(key,m,checked,fields,texts);
    if(prev)event_fields(m->keys+prev-1,m,true,fields+texts+1,texts);
    size_t n=13;
    for(unsigned i=0;i<count;i++){
        if(!fields[i])fields[i]="";
        size_t len=strlen(fields[i])+(i+1<count);
        memcpy(out+n,fields[i],len);
        n+=len;
    }
    return n;
}
static void mark(matrix_t *m) {
    if (!m->pending) {
        m->next = dirty;
        dirty = m;
        m->pending = true;
    }
}
#include "matrix_sync.inc"
bm_field_t bm_route(matrix_t *m, uint32_t item, const char *key) {
    if (!item) {
        if (!strcmp(key, "selected_button"))
            return BM_SELECTED;
        if (!strcmp(key, "checked_button") && lv_buttonmatrix_get_one_checked(m->obj))
            return BM_GROUP;
        return BM_INVALID;
    }
    if (item > m->count)
        return BM_INVALID;
    key_line_t *line=m->keys[item-1].line;
    if(line && !strncmp(key,"point",5)){
        int coord=line_coordinate(key,line->count);
        return coord<0 ? BM_INVALID : (bm_field_t)(BM_POINT+coord);
    }
    if (m->keys[item - 1].icon && m->keys[item - 1].icon->part) {
        static const char *props[] = {
            "bg_resource",      "icon_checked",          "icon_pressed",
            "icon_disabled",    "animation_playing",     "animation_loop",
            "animation_speed",  "animation_start_frame", "animation_hidden_behavior",
            "animation_enabled"};
        for (unsigned i = 0; i < 10; i++)
            if (!strcmp(key, props[i]))
                return (bm_field_t)(i < 4 ? BM_SRC + i : BM_PLAY + i - 4);
    }
    if (lv_buttonmatrix_get_one_checked(m->obj) && !strcmp(key, "checked"))
        return BM_INVALID;
    static const bm_field_t extra_fields[CONTENT_TEXTS-1]={BM_TEXT2,BM_TEXT3,BM_TEXT4};
    for(unsigned j=0;j<CONTENT_TEXTS-1;j++)
        if((m->keys[item-1].controlled & (64u<<j)) && !strcmp(key,text_parts[j+1]))return extra_fields[j];
    static const char *fields[] = {"text", "width", "hidden", "disabled", "checkable", "checked"};
    for (unsigned i = 0; i < 6; i++)
        if ((m->keys[item - 1].controlled & (1u << i)) && !strcmp(fields[i], key))
            return (bm_field_t)(BM_TEXT + i);
    return BM_INVALID;
}
void bm_cancel(matrix_t *m) {
    lv_buttonmatrix_set_selected_button(m->obj, NONE);
    m->down = false;
    m->select = false;
}
void bm_hide(matrix_t *m) {
    if(m->has_motion)for(unsigned i=0;i<m->count;i++){
        text_rules_t *r=m->keys[i].styles;
        if(!r)continue;
        for(unsigned p=0;p<PARTS;p++)reset_part_motion(r->cache[p]);
    }
    if (m->sync && m->sync->waiting) {
        cancel_checks(m,NONE);
        bm_flush();
    }
    if (!m->reset_on_hide) return;
    m->last_checked=0;
    bool changed = m->down;
    if (m->down) bm_cancel(m);
    for (unsigned i = 0; i < m->count; i++) {
        if ((m->keys[i].controlled & 32) || !(m->ctrl[i] & CTRL(CHECKED))) continue;
        m->ctrl[i] &= ~CTRL(CHECKED);
        changed = true;
    }
    if (!changed) return;
    m->controls = true;
    mark(m);
    bm_flush();
}
void bm_disable(matrix_t *m, bool disabled) {
    if (m->disabled == disabled)
        return;
    m->disabled = disabled;
    if (disabled) {
        bm_cancel(m);
        cancel_checks(m,NONE);
    }
    m->controls = true;
    mark(m);
}
bool bm_set(matrix_t *m, uint32_t item, bm_field_t field, int32_t n, const char *text) {
    if (!item) {
        if (!text)
            return false;
        unsigned index = NONE;
        if (*text) {
            for (index = 0; index < m->count; index++)
                if (!strcmp(m->keys[index].id, text))
                    break;
            if (index == m->count)
                return false;
        }
        if (field == BM_SELECTED) {
            m->selection = index;
            m->select = true;
        } else {
            if(m->sync && (!m->sync->single || field!=BM_GROUP))return false;
            if(m->sync && !check_feedback(m,0,index==NONE?0:index+1))return true;
            for (unsigned i = 0; i < m->count; i++)
                m->ctrl[i] = (m->ctrl[i] & ~CTRL(CHECKED)) | (i == index ? CTRL(CHECKED) : 0);
            m->controls = true;
        }
    } else {
        unsigned i = item - 1;
        if (i >= m->count)
            return false;
        icon_t *icon = m->keys[i].icon;
        if(field>=BM_POINT){
            key_line_t *line=m->keys[i].line;
            unsigned coord=field-BM_POINT;
            if(!line || coord>=2u*line->count)return false;
            n=LV_CLAMP(INT16_MIN,n,INT16_MAX);
            if(line->xy[coord]==n)return true;
            line->xy[coord]=n;
            line->dirty=m->repaint=true;
            mark(m);
            return true;
        }
        if (icon && field >= BM_PLAY && field<=BM_ENABLE)
            return resource_part_control(icon->part, field, n);
        if (icon && field >= BM_SRC && field <= BM_OFF) {
            if (!resource_part_valid(text) || strlen(text) > 96)
                return false;
            int which = field - BM_SRC;
            strcpy(icon->sources[which], text);
            if (icon->active == which)
                icon->active = -1;
            mark(m);
            return true;
        }
        int run=bm_text_index(field);
        if (run>=0) {
            bool playlist=tc_encoded(text);
            if (playlist)enable_content(m);
            if (!text_ok(text))
                return false;
            char **s = run ? &m->keys[i].extra[run-1] : icon ? &icon->text : m->keys[i].label ? &m->keys[i].label : &m->map[m->keys[i].slot];
            if(!*s)return false;
            if (!strcmp(*s, text))
                return true;
            int diff = (int)strlen(text) - (int)strlen(*s);
            if (m->bytes + diff > 65536 || scene_bytes + diff > 524288)
                return false;
            char *copy = malloc(strlen(text) + 1);
            if (!copy)
                return false;
            strcpy(copy, text);
            bm_key_t *key=m->keys+i;
            if(playlist){
                if(!key->playlists)key->playlists=calloc(CONTENT_TEXTS,sizeof(tc_track_t *));
                if(!key->playlists){free(copy);return false;}
                tc_track_t *t=key->playlists[run];
                if(!t){
                    t=key->playlists[run]=calloc(1,sizeof(*t));
                    if(!t){free(copy);return false;}
                    t->job.obj=m->obj;t->kind=TC_KEY;t->host=m;t->change=tc_matrix_changed;
                }
                if(!tc_update(t,text)){free(copy);return false;}
            }else if(key->playlists && key->playlists[run]){
                tc_clear(key->playlists[run]);free(key->playlists[run]);key->playlists[run]=NULL;
            }
            if(m->dynamic && field==BM_TEXT && i<m->active && !(playlist && tc_encoded(*s))) {
                cancel_checks(m,i);
                if(m->down && lv_buttonmatrix_get_selected_button(m->obj)==i)bm_cancel(m);
                if(!(m->keys[i].controlled&32) && (m->ctrl[i]&CTRL(CHECKED))) {
                    m->ctrl[i]&=~CTRL(CHECKED);
                    m->controls=true;
                }
            }
            free(*s);
            if(m->keys[i].styles){
                text_cache_t *cache=m->keys[i].styles->cache[run];
                if(cache){run_stop(&cache->motion);cache->motion.elapsed=0;}
            }
            *s = copy;
            m->bytes += diff;
            scene_bytes += diff;
            m->repaint = true;
        } else {
            if(field==BM_CHECKED && m->sync){
                if(m->sync->single || (n!=0 && n!=1))return false;
                if(!check_feedback(m,i,n))return true;
            }
            if(((field==BM_HIDDEN || field==BM_DISABLED) && n==1) || (field==BM_CHECKABLE && !n))
                cancel_checks(m,i);
            unsigned before = m->ctrl[i];
            if (field == BM_WIDTH) {
                if (n < 1 || n > 15)
                    return false;
                m->ctrl[i] = (before & ~15u) | n;
            } else {
                static const unsigned bits[] = {CTRL(HIDDEN), CTRL(DISABLED), CTRL(CHECKABLE), CTRL(CHECKED)};
                if (field < BM_HIDDEN || field > BM_CHECKED || (n != 0 && n != 1))
                    return false;
                unsigned bit = bits[field - BM_HIDDEN];
                m->ctrl[i] = n ? before | bit : before & ~bit;
                if(field==BM_CHECKED && n && !(before&bit))m->last_checked=i+1;
            }
            if (m->ctrl[i] == before)
                return true;
            if(field==BM_HIDDEN && n && m->has_motion && m->keys[i].styles)
                for(unsigned p=0;p<PARTS;p++)reset_part_motion(m->keys[i].styles->cache[p]);
            m->controls = true;
        }
    }
    mark(m);
    return true;
}
void bm_flush(void) {
    while (dirty) {
        matrix_t *m = dirty;
        dirty = m->next;
        m->pending = false;
        if (m->controls) {
            if(scrolling_count)for(unsigned i=0;i<m->active;i++){
                text_rules_t *rules=m->keys[i].styles;
                if(rules && (m->ctrl[i]&CTRL(HIDDEN)))for(int j=0;j<CONTENT_TEXTS;j++)
                    if(rules->cache[j])run_stop(&rules->cache[j]->motion);
            }
            if(m->dynamic) {
                unsigned n=m->count;
                while(n && (m->ctrl[n-1]&CTRL(HIDDEN)))n--;
                if(n!=m->active) {
                    // One map update after all changes in this binding batch.
                    bool requested=m->select;
                    bm_cancel(m);
                    m->select=requested;
                    for(unsigned i=n;i<m->active;i++)
                        if(!(m->keys[i].controlled&32))m->ctrl[i]&=~CTRL(CHECKED);
                    unsigned old=LV_MAX(1u,m->active), rows=LV_MAX(1u,n);
                    if(old<m->count)m->map[2*old-1]="\n";
                    m->map[2*rows-1]="";
                    if(m->show_empty && (n==0 || m->active==0))
                        m->show_empty(m->empty_id,!n);
                    m->active=n;
                    lv_buttonmatrix_set_map(m->obj,(const char *const *)m->map);
                    resize_rows(m);
                }
            }
            unsigned sel = lv_buttonmatrix_get_selected_button(m->obj);
            if (sel < m->count && (m->ctrl[sel] & (CTRL(DISABLED) | CTRL(HIDDEN))))
                bm_cancel(m);
            apply_controls(m);
            if (m->disabled)
                lv_buttonmatrix_set_button_ctrl_all(m->obj, CTRL(DISABLED));
        }
        if (!m->down && m->select && (!m->dynamic || m->active)) {
            lv_buttonmatrix_set_selected_button(m->obj, m->selection<m->active?m->selection:NONE);
            m->select = false;
        }
        if (m->icons)
            sync_icons(m);
        if (m->controls) {
            m->last_checked=prior_checked(m);
            sync_indicator(m);
        }
        if (m->repaint || m->controls)
            lv_obj_invalidate(m->obj);
        if(m->fit)lv_obj_refresh_self_size(m->obj);
        m->controls = m->repaint = false;
    }
}
uint32_t bm_action(matrix_t *m, uint32_t i, uint32_t *hold) {
    if (m->disabled || i >= m->active || (m->ctrl[i] & (CTRL(HIDDEN) | CTRL(DISABLED))))
        return 0;
    m->down = true;
    if (m->icons && m->keys[i].icon)
        sync_icons(m);
    if(m->fit)lv_obj_refresh_self_size(m->obj);
    *hold = m->keys[i].hold;
    return m->keys[i].mask;
}
void bm_release(matrix_t *m, unsigned tapped) {
    m->down = false;
    if(tapped && optimistic_key(m,tapped-1))start_check(m,tapped-1);
    if(m->fit)lv_obj_refresh_self_size(m->obj);
    for (unsigned i = 0; i < m->active; i++) {
        bool actual = lv_buttonmatrix_has_button_ctrl(m->obj, i, CTRL(CHECKED));
        if (actual == !!(m->ctrl[i] & CTRL(CHECKED)))
            continue;
        if (m->keys[i].controlled & 32)
            m->controls = true;
        else
            m->ctrl[i] ^= CTRL(CHECKED);
    }
    unsigned sel=lv_buttonmatrix_get_selected_button(m->obj);
    if(sel<m->active && (m->ctrl[sel]&CTRL(CHECKED)))m->last_checked=sel+1;
    else m->last_checked=prior_checked(m);
    if (m->select || m->controls) {
        mark(m);
        bm_flush();
    } else {
        sync_indicator(m);
        if (m->icons) sync_icons(m);
    }
}

/* Walk the same text slots and resolved font variants used by layout_content.
 * No synthetic draw events, input, or visibility changes during preparation. */
void bm_visit_text(matrix_t *m, bm_text_visitor_t visit, unsigned *budget) {
    const lv_font_t *font=lv_obj_get_style_text_font(m->obj,LV_PART_ITEMS);
    for(unsigned i=0;i<m->active && *budget;i++){
        unsigned c=m->ctrl[i];
        if(c & CTRL(HIDDEN))continue;
        lv_state_t state=(c & CTRL(CHECKED) ? LV_STATE_CHECKED : 0) |
                         (c & CTRL(DISABLED) ? LV_STATE_DISABLED : 0);
        const icon_t *v=m->keys[i].icon;
        const char *first=v?v->text:(m->keys[i].label?m->keys[i].label:m->map[m->keys[i].slot]);
        for(unsigned j=0;j<CONTENT_TEXTS && *budget;j++){
            const char *text=j?m->keys[i].extra[j-1]:first;
            if(m->keys[i].playlists&&m->keys[i].playlists[j])text=tc_current(m->keys[i].playlists[j]);
            if(!text || !*text || !strcmp(text," "))continue;
            text_cache_t *tc=resolve_part(m,i,j,state,font);
            visit(tc && tc->font ? tc->font : font,text,budget);
        }
    }
}
