#pragma once
#include <stddef.h>
#include <stdint.h>
#include <stdbool.h>

enum { CONTENT_TEXTS=4, CONTENT_LINE=1+CONTENT_TEXTS, CONTENT_SLOTS=CONTENT_LINE+1 };

/* Native matrix items have no child objects. Resolve the compiled layout
 * against the current button rectangle and measured text at draw time. */
typedef struct {
    uint32_t direction, align[3], gap[2], count[2];
    int32_t tracks[2][64];
} content_layout_t;

typedef struct {
    uint8_t start, span, align;
} content_cell_t;

typedef struct {
    content_cell_t cells[CONTENT_SLOTS][2];
    uint8_t before[CONTENT_SLOTS], mask, cross[CONTENT_SLOTS];
    int16_t padding[4], margin[CONTENT_SLOTS][4], offset[CONTENT_SLOTS][2];
} content_position_t;

static inline int content_space(int free_px, unsigned align, int count, int index) {
    switch (align) {
        case 1: return free_px / 2;
        case 2: return free_px;
        case 3: return count > 1 && free_px > 0 ? free_px * index / (count-1) : 0;
        case 4: return free_px > 0 ? free_px * (2*index+1) / (2*count) : free_px/2;
        case 5: return free_px > 0 ? free_px * (index+1) / (count+1) : free_px/2;
        default: return 0;
    }
}

// CSS centers a line box before snapping its baseline to a device pixel.
// Ties round toward +Y even when the line is taller than the available room.
static inline int content_vertical(int free_px, unsigned align) {
    if (align == 1 && free_px > 0) return free_px / 2 + free_px % 2;
    return content_space(free_px, align, 1, 0);
}

static inline void content_grid_rooms(const content_layout_t *l, const content_position_t *p,
                                     int a, int available, int size[CONTENT_SLOTS][2], int pos[CONTENT_SLOTS][2],int *rooms) {
    int n=l->count[a], gap=l->gap[a], free_px=available-(n-1)*gap;
    int tracks[64], start[64], weights=0;
    for(int i=0;i<n;i++) {
        int t=l->tracks[a][i];
        if(t==-100) {
            t=0;
            for(int j=0;j<CONTENT_SLOTS;j++) {
                content_cell_t c=p->cells[j][a];
                if(c.start==i && c.span==1 && size[j][a]>t) t=size[j][a];
            }
        }
        if(t<0) weights-=t;
        else free_px-=t;
        tracks[i]=t;
    }
    int cursor=0;
    for(int i=0;i<n;i++) {
        if(tracks[i]<0) {
            int weight=-tracks[i];
            tracks[i]=free_px>0 ? free_px*weight/weights : 0;
            weights-=weight;
            free_px-=tracks[i];
        }
        start[i]=cursor;
        cursor+=tracks[i]+gap;
    }
    // Center the whole row group with the same half-pixel rule as text.
    // All rows share the offset so gaps and spanning cells stay intact.
    for(int i=0;i<n;i++) {
        start[i]+=a==1 && l->align[a]==1 ? content_vertical(free_px,1)
                                         : content_space(free_px,l->align[a],n,i);
    }
    for(int j=0;j<CONTENT_SLOTS;j++) {
        content_cell_t c=p->cells[j][a];
        if(!c.span) continue;
        int end=c.start+c.span-1;
        int room=start[end]+tracks[end]-start[c.start];
        if(rooms)rooms[j]=room;
        int remaining=room-size[j][a];
        pos[j][a]=start[c.start]+(a==1 && j ? content_vertical(remaining,c.align)
                                            : content_space(remaining,c.align,1,0));
    }
}

static inline void content_grid_axis(const content_layout_t *l,const content_position_t *p,
                                    int a,int available,int size[CONTENT_SLOTS][2],int pos[CONTENT_SLOTS][2]) {
    content_grid_rooms(l,p,a,available,size,pos,NULL);
}

/* Shared by intrinsic measurement and drawing. One line per visible slot
 * is the worst case. Keep ordering stable when a dynamic slot is empty. */
static inline void content_flex(const content_layout_t *l,const content_position_t *p,
                                int w,int h,int size[CONTENT_SLOTS][2],int pos[CONTENT_SLOTS][2],const bool present[CONTENT_SLOTS],int fit[2]) {
    int a=l->direction&1, b=1-a, main=a?h:w, cross=a?w:h;
    int gap=l->gap[a], line_gap=l->gap[b];
    bool wrap=(l->direction&8)!=0, rev=(l->direction&2)!=0;
    int order[CONTENT_SLOTS];
    for(int i=0;i<CONTENT_SLOTS;i++) {
        int at=i-p->before[i];
        for(int j=i;j>at;j--)order[j]=order[j-1];
        order[at]=i;
    }
    int slots[CONTENT_SLOTS], start[CONTENT_SLOTS+1]={0}, used[CONTENT_SLOTS]={0}, tallest[CONTENT_SLOTS]={0};
    int n=0,row=0,intrinsic=0;
    for(int i=0;i<CONTENT_SLOTS;i++) {
        int j=order[i];
        if(!present[j])continue;
        if(wrap && n>start[row] && used[row]+gap+size[j][a]>main) {
            row++;
            start[row]=n;
        }
        intrinsic+=(n?gap:0)+size[j][a];
        used[row]+=(n>start[row]?gap:0)+size[j][a];
        if(size[j][b]>tallest[row])tallest[row]=size[j][b];
        slots[n++]=j;
    }
    start[row+1]=n;
    int total=row*line_gap;
    for(int i=0;i<=row;i++)total+=tallest[i];
    if(fit) {
        fit[a]=intrinsic;
        fit[b]=total;
        return;
    }
    int y=0;
    for(int i=0;i<=row;i++) {
        int height=wrap?tallest[i]:cross;
        int top=wrap?y+content_space(cross-total,l->align[1],row+1,i):0;
        int x=0;
        for(int k=start[i];k<start[i+1];k++) {
            int j=slots[k];
            unsigned align=p->cross[j] ? (unsigned)p->cross[j]-1 : l->align[2];
            int at=x+content_space(main-used[i],l->align[0],start[i+1]-start[i],k-start[i]);
            pos[j][a]=rev ? main-size[j][a]-at : at;
            int remaining=height-size[j][b];
            pos[j][b]=top+(b==1 && j ? content_vertical(remaining,align)
                                    : content_space(remaining,align,1,0));
            x+=size[j][a]+gap;
        }
        y+=height+line_gap;
    }
}

static inline void content_place_boxes(const content_layout_t *l,const content_position_t *p,
                                 int w,int h,int size[CONTENT_SLOTS][2],int pos[CONTENT_SLOTS][2],const bool present[CONTENT_SLOTS]) {
    if(l->direction==4) {
        content_grid_axis(l,p,0,w,size,pos);
        content_grid_axis(l,p,1,h,size,pos);
        return;
    }
    content_flex(l,p,w,h,size,pos,present,NULL);
}

static inline void content_place(const content_layout_t *l,const content_position_t *p,
                                 int w,int h,int size[CONTENT_SLOTS][2],int pos[CONTENT_SLOTS][2]) {
    int box[CONTENT_SLOTS][2]={{0}};
    bool present[CONTENT_SLOTS];
    for(int j=0;j<CONTENT_SLOTS;j++) {
        const int16_t *m=p->margin[j];
        present[j]=size[j][0]>0 && size[j][1]>0;
        if(!present[j]) continue;
        box[j][0]=size[j][0]+m[3]+m[1];
        box[j][1]=size[j][1]+m[0]+m[2];
    }
    content_place_boxes(l,p,w,h,box,pos,present);
    for(int j=0;j<CONTENT_SLOTS;j++) {
        pos[j][0]+=p->margin[j][3]+p->offset[j][0];
        pos[j][1]+=p->margin[j][0]+p->offset[j][1];
    }
}
