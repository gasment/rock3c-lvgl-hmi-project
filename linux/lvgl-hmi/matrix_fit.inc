/* Intrinsic track sizes for virtual key contents. Fixed tracks retain their
 * dimensions. Fractional tracks share the smallest unit that fits all runs. */
static int fit_grid(const content_layout_t *l,const content_position_t *p,
                    int axis,int size[CONTENT_SLOTS][2]){
    int tracks[64]={0}, gap=l->gap[axis], n=l->count[axis], unit=0;
    for(int i=0;i<n;i++)tracks[i]=LV_MAX(0,l->tracks[axis][i]);
    for(int pass=0;pass<2;pass++)for(int j=0;j<CONTENT_SLOTS;j++){
        content_cell_t cell=p->cells[j][axis];
        if(!cell.span || (cell.span>1)!=pass || !size[j][axis])continue;
        int need=size[j][axis]-(cell.span-1)*gap, weight=0, autos=0;
        for(int k=cell.start;k<cell.start+cell.span;k++){
            int t=l->tracks[axis][k];
            need-=tracks[k];
            if(t==-100)autos++;
            else if(t<0)weight-=t;
        }
        if(need<=0)continue;
        if(weight)unit=LV_MAX(unit,(need+weight-1)/weight);
        else if(autos)for(int k=cell.start;k<cell.start+cell.span;k++){
            if(l->tracks[axis][k]!=-100)continue;
            int share=need/autos--;
            tracks[k]+=share;
            need-=share;
        }
    }
    int64_t total=(n-1)*gap;
    for(int i=0;i<n;i++){
        int t=l->tracks[axis][i];
        total+=t<0 && t!=-100 ? -(int64_t)t*unit : tracks[i];
    }
    return LV_CLAMP(0,total,LV_COORD_MAX/256);
}

static void fit_key(const content_layout_t *l,const content_position_t *p,const icon_t *icon,
                    int size[CONTENT_SLOTS][2],int w,int h,int out[2]){
    for(int j=0;j<CONTENT_SLOTS;j++){
        if(!size[j][0] || !size[j][1])continue;
        size[j][0]=LV_MAX(0,size[j][0]+p->margin[j][1]+p->margin[j][3]);
        size[j][1]=LV_MAX(0,size[j][1]+p->margin[j][0]+p->margin[j][2]);
    }
    if(l && l->direction==4){
        for(int a=0;a<2;a++)out[a]=fit_grid(l,p,a,size);
        return;
    }
    if(l){
        bool present[CONTENT_SLOTS];
        for(int i=0;i<CONTENT_SLOTS;i++)present[i]=size[i][0]>0 && size[i][1]>0;
        content_flex(l,p,w,h,size,NULL,present,out);
        return;
    }
    int main=icon->layout<2, cross=1-main;
    bool pair=size[0][main] && size[1][main];
    int gap=pair?(int)icon->gap:0;
    out[main]=size[0][main]+size[1][main]+gap;
    out[cross]=LV_MAX(size[0][cross],size[1][cross]);
    if(icon->layout==4)out[main]=LV_MAX(size[0][main],size[1][main]);
}

static void fit_matrix(matrix_t *m,lv_point_t *point,int sizes[][2]){
    int col=lv_obj_get_style_pad_column(m->obj,0),row=lv_obj_get_style_pad_row(m->obj,0);
    int64_t width=0,height=0;
    int rows=0;
    for(unsigned i=0;i<m->active;){
        unsigned start=i,units=0;
        int32_t fixed=0;
        do {
            if(!m->column_widths)units+=m->ctrl[i]&15;
            else if(m->column_widths[i]>0)fixed+=m->column_widths[i];
            else units-=m->column_widths[i];
            height=LV_MAX(height,sizes[i][1]);
            i++;
        }while(i<m->active && m->keys[i].slot==m->keys[i-1].slot+1);
        int64_t line=0;
        for(unsigned j=start;j<i;j++){
            int weight=m->column_widths ? -m->column_widths[j] : (int)(m->ctrl[j]&15);
            if(weight<=0)continue;
            int64_t required=((int64_t)sizes[j][0]*units+weight-1)/weight;
            line=LV_MAX(line,required);
        }
        width=LV_MAX(width,fixed+line+(int64_t)(i-start-1)*col);
        rows++;
    }
    if(point->x!=LV_COORD_MIN)point->x=LV_MAX(point->x,LV_MIN(width,LV_COORD_MAX/4096));
    if(point->y!=LV_COORD_MIN)point->y=LV_MAX(point->y,LV_MIN(height*rows+(rows-1)*row,LV_COORD_MAX/64));
}
