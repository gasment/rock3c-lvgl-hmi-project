#include "style_motion.h"
#include "carousel.h"
#include "scene.h"
#include "model3d.h"
#include "gpu_prepare.h"
#include "touch.h"
#include "touch_resample.h"
#include "buttonmatrix.h"
#include "resources.h"
#include "visibility.h"
#include "style_native.h"
#include "transition_gl.h"
#include <stdio.h>
#include <string.h>
#include <stdlib.h>
#include <sys/socket.h>
#include <errno.h>
#include "overflow.inc"
#include "label_align.inc"
#include "text_flow.h"
#include "switch.inc"

// Process lifetime is one immutable scene revision. The reader thread only
// touches the bounded input mailbox. LVGL calls stay on the display thread.
typedef struct {
    uint32_t rgba, flags;
    bool initialized, condition, center_x, center_y;
} popup_spec_t;
typedef struct {
    popup_spec_t *popup;
    struct input_spec *input;
    lv_obj_t *obj, *caption;
    matrix_t *matrix;
    lv_chart_series_t *series;
    struct line_plot *plot;
    label_align_t *label_align;
    int legacy_mode;
    bool flow, updating_text, watching_scroll;
    bool bound_disabled, action_disabled;
    char *full_text;
    switch_state_t *toggle;
    struct slider_state *slider;
    struct hmi_model *model3d;
    struct roller_state *roller;
    unsigned view, link, channel;
    unsigned parent;
    unsigned next_dirty_line;
    uint32_t mask, hold_ms;
    int32_t opts[27]; // SCN3 adds coordination and delay to the SCN2 prefix
    int32_t *columns, *rows;
    char kind[20];
} element_t;
#include "label_flow.inc"
typedef enum { STYLE, TEXT, VALUE, CHECKED, DISABLED, VISIBLE, IMAGE, FONT, FIT, POSITION, LONG_MODE, FONT_WEIGHT, POINT, PLAYING=14,LOOP,SPEED,START_FRAME,HIDDEN_BEHAVIOR,ENABLED,SWITCH_DURATION,SWITCH_TIMEOUT,SHOW_SCROLLBAR,MODEL_NIGHT } op_t;
typedef struct { element_t *el; bool bubble,dropdown_list; op_t op; hmi_style_slot_t style; uint32_t item; bm_field_t field; bm_style_route_t typography; } route_t;
static bool scn4;
typedef struct { int32_t n; char *text; bool dirty; } change_t;
static element_t *tree;
static unsigned dirty_line;
static route_t *routes;
static change_t *incoming, *queued, *active;
static uint32_t n_routes,list_revision;
static vis_ctx_t *visibility;
static touch_contact_t contact;
static touch_resample_t visual_pointer;
static void touch_forget(element_t *e){
    if(contact.owner==e){
        touch_rs_cancel(&visual_pointer);
        contact=(touch_contact_t){0};
    }
}
static void swipe_hidden(unsigned id);
static void touch_hidden(unsigned id){
    sm_cancel(tree[id].obj,false);
    swipe_hidden(id);
    if(contact.owner==tree+id)scene_touch_cancel();
}
static void matrix_hide(unsigned id){
    touch_hidden(id);
    bm_hide(tree[id].matrix);
}
static void matrix_empty(unsigned id,bool show){
    vis_set(visibility,id,VIS_ROUTE,show);
}
enum { TAP=1, HOLD=2, NAVIGATE=3, OPEN=4, CLOSE=5, VIEW=6, ACK=7 };
static int action_fd=-1;
static unsigned node_count, page_id, popup_id;
static uint32_t event_sequence;
static bool awaiting_ui;
static uint32_t sent_at;

/* Bound speculative frame deferral even for actions without a UI command. */
uint32_t scene_action_wait_ms(void){
    if(!awaiting_ui || action_fd<0)return 0;
    uint32_t elapsed=lv_tick_elaps(sent_at);
    if(elapsed<2)return 2-elapsed;
    awaiting_ui=false;
    return 0;
}
static uint32_t last_hold;
int scene_action_fd(void){return action_fd;}
static void send_action(uint32_t op,uint32_t handle,uint32_t seq,uint32_t arg){
    if(op==HOLD)last_hold=lv_tick_get();
    if(op==TAP)last_hold=0;
    uint32_t packet[]={op,handle,seq,arg};
    if(action_fd<0)return;
    // A rescan may reorder the list before the gateway receives the event.
    char snapshot[BM_EVENT_MAX];
    size_t len=(arg && (op==TAP || op==HOLD || op==14) && tree[handle].matrix)?
        bm_action_snapshot(tree[handle].matrix,arg,list_revision,snapshot,op!=HOLD):0;
#ifdef HMI_MODEL_WIDGET
    if(op==TAP && arg && tree[handle].model3d){
        const char *anchor=model_anchor(tree[handle].model3d);
        len=strlen(anchor);
        memcpy(snapshot,anchor,len);
    }
#endif
    struct iovec parts[]={{packet,sizeof(packet)},{snapshot,len}};
    struct msghdr msg={.msg_iov=parts,.msg_iovlen=len?2:1};
    if(sendmsg(action_fd,&msg,MSG_DONTWAIT|MSG_NOSIGNAL)!=(ssize_t)(sizeof(packet)+parts[1].iov_len))
        fprintf(stderr,"ACTION send failed %d\n",errno);
    else if(op==TAP || op==HOLD){
        sent_at=lv_tick_get();
        awaiting_ui=true;
    }
}
static bool enabled(element_t *e){
    if(!e || !lv_obj_is_clickable(e->obj) || lv_obj_is_disabled(e->obj))return false;
    for(lv_obj_t *o=e->obj;o;o=lv_obj_get_parent(o))if(lv_obj_is_hidden(o))return false;
    return true;
}
static bool string(char *out,size_t size);
#include "roller.inc"
#include "slider.inc"
#include "line_chart.inc"
static void touch_native_bind(lv_obj_t *obj,element_t *e);
#include "popup.inc"
#include "keyboard.inc"
#include "dropdown.inc"
#include "swipe.inc"
#include "touch_manager.inc"
#include "toast.inc"

enum { DISABLE_WIDGET=25, ENABLE_WIDGET=26 };
static void sync_disabled(element_t *e){
    bool off=e->bound_disabled||e->action_disabled;
    if(off!=lv_obj_is_disabled(e->obj))swipe_hidden(e-tree);
    if(off && e->roller)roller_reset(e);
    if(off && contact.owner==e)scene_touch_cancel();
    if(e->matrix){
        bm_disable(e->matrix,off);
        if(bm_obj(e->matrix)!=e->obj)lv_obj_set_disabled(bm_obj(e->matrix),off);
    }
    lv_obj_set_disabled(e->obj,off);
}

static bool widget_disabled(unsigned id,bool off){
    if(!id||id>node_count||!tree[id].obj||input.kb==tree+id)return false;
    element_t *e=tree+id;
    e->action_disabled=off;
    sync_disabled(e);
    if(e->matrix)bm_flush();
    if(e->input)input_sync();
    return true;
}

static bool select_route(uint32_t op,uint32_t id){
    if(!visibility||id>node_count)return false;
    unsigned *active=op==NAVIGATE?&page_id:&popup_id;
    if(op==CLOSE){
        if(id && id!=popup_id)return tree[id].popup!=NULL;
        id=0;
    }else if((op!=NAVIGATE&&op!=OPEN)||!id||!(tree[id].mask&(op==NAVIGATE?4:8)))return false;
    if(*active==id)return true;
    dropdown_close(8);
    scene_swipe_cancel();
    scene_touch_cancel();
    input.pending=NULL;
    if(input.focus)input_focus(NULL,false);
    if(input.pad)pad_reset(input.pad);
    if(*active)vis_set(visibility,*active,VIS_ROUTE,false);
    if(id)vis_set(visibility,id,VIS_ROUTE,true);
    *active=id;
    if(op==OPEN && !tree[id].popup)mask_legacy(id);
    return true;
}
static bool set_route(uint32_t op,uint32_t id,uint32_t now){
    if(!select_route(op,id))return false;
    vis_commit(visibility,now);
    mask_sync(now);
    return true;
}

// Called on the LVGL thread, including during render-ahead. Keep work bounded.
uint32_t scene_action_tick(uint32_t now,bool (*navigate)(unsigned,bool,uint32_t)){
    uint32_t input_wait=roller_poll(now,slider_poll(now,input_tick(now)));
    input_wait=tc_poll(now,bm_poll(now,input_wait));
    if(action_fd<0)return touch_tick(now,models_poll(input_wait));
    for(unsigned i=0;i<8;i++){
        struct {uint32_t head[4];char body[sizeof(gestures.rules)];} packet;
        uint32_t *msg=packet.head;
        ssize_t n=recv(action_fd,&packet,sizeof(packet),MSG_DONTWAIT|MSG_TRUNC);
        if(n<0 && (errno==EAGAIN||errno==EINTR))break;
#ifdef HMI_MODEL_WIDGET
        if(n>=16 && msg[0]==MODEL_CAMERA_OP){
            if(msg[3] && msg[3]==event_sequence)awaiting_ui=false;
            bool ok=msg[1]>0 && msg[1]<=node_count && n<=67 &&
                    model_command(tree[msg[1]].model3d,packet.body,(size_t)n-16,now);
            send_action(ACK,msg[1],msg[2],ok);
            continue;
        }
#endif
        if(n>=16 && msg[0]==30){
            swipe_config(msg,packet.body,n-16);
            continue;
        }
        if(n>=16 && msg[0]==SL_BUBBLE_OP){
            if(n<=1040){
                packet.body[n-16]=0;
                slider_reply(msg,packet.body);
            }
            continue;
        }
        if(n>=16 && n<=1137 && msg[0]==27){
            send_action(ACK,msg[1],msg[2],toast_command(msg[1],msg[3],packet.body,n-16,now));
            continue;
        }
        if(n!=16){action_fd=-1;scene_touch_cancel();break;}
        bool touch=msg[3] && msg[3]==event_sequence;
        if(touch)awaiting_ui=false;
        bool ok=(msg[0]==DISABLE_WIDGET||msg[0]==ENABLE_WIDGET)?widget_disabled(msg[1],msg[0]==DISABLE_WIDGET)
                            : (msg[0]==K_SHOW||msg[0]==K_HIDE||msg[0]==K_OK||msg[0]==K_FAIL)?input_command(msg[0],msg[1],msg[3])
                            : msg[0]>=8 ? msg[1]>0&&msg[1]<=node_count&&(msg[0]&255)<=13&&resource_control(tree[msg[1]].obj,msg[0]&255,msg[0]>>8)
                            : msg[0]==VIEW ? navigate && msg[1]>=1 && msg[1]<=2 && navigate(msg[1]-1,touch,last_hold)
                            : set_route(msg[0],msg[1],now);
        send_action(ACK,msg[1],msg[2],ok);
    }
    return touch_tick(now,models_poll(input_wait));
}
unsigned scene_active_motions(void){return models_active()+sm_active()+value_count+vis_active(visibility)+vis_active(dropdown_vis())+indicator_active()+bm_scrolling()+mask_fade.running;}
bool scene_prefetch_ready(void){return scene_active_motions()==sm_repeating()+models_active();}
bool scene_animating(uint32_t now){
    return models_active() || sm_active() || value_count || indicator_active() || bm_scrolling() || mask_fade.running || vis_animating(visibility,now) || vis_animating(dropdown_vis(),now);
}
void scene_tick_motions(uint32_t now){models_tick();if(visibility)vis_tick(visibility,now);sm_tick(now);value_tick(now);mask_sync(now);indicator_tick(now);bm_scroll_tick(now);if(input.pending)input_sync();dropdown_tick(now);}
static uint32_t last_values[64];

static bool word(uint32_t *out){return fread(out,4,1,stdin)==1;}
static bool string(char *out,size_t size){
    uint32_t n;
    if(!word(&n)||n>=size||fread(out,1,n,stdin)!=n)return false;
    out[n]=0;
    return true;
}
static bool is(const element_t *e,const char *name){return !strcmp(e->kind,name);}
static void free_line_points(lv_event_t *ev){
    free(lv_event_get_user_data(ev));
}
// Publish all coordinates of a line together. UINT32_MAX marks the list tail.
static void flush_lines(void){
    while(dirty_line!=UINT32_MAX){
        element_t *e=tree+dirty_line;
        dirty_line=e->next_dirty_line;
        e->next_dirty_line=0;
        lv_line_set_points_mutable(e->obj,lv_line_get_points_mutable(e->obj),lv_line_get_point_count(e->obj));
    }
}
// Match LVGL's traversal and exclusion rules. A change to a break flag
// dirties the parent, so do not write flags that are already correct.
static void flex_slots_sync(element_t *e){
    lv_obj_t *host=e->obj;
    uint32_t slots=(uint32_t)e->opts[0]>>16;
    lv_flex_flow_t flow=lv_obj_get_style_flex_flow(host,0);
    uint32_t per=(flow&LV_FLEX_COLUMN)?(slots&255):(slots>>8);
    if(!per)return;
    uint32_t count=lv_obj_get_child_count(host),used=0;
    for(uint32_t i=0;i<count;i++){
        lv_obj_t *child=lv_obj_get_child(host,(flow&LV_FLEX_REVERSE)?count-1-i:i);
        if(lv_obj_is_ignore_layout(child)||lv_obj_is_hidden(child)||lv_obj_is_floating(child))continue;
        bool start=used && used%per==0;
        if(lv_obj_is_flex_in_new_track(child)!=start)lv_obj_set_flex_in_new_track(child,start);
        used++;
    }
}
static void flex_slots_layout(lv_event_t *ev){
    element_t *e=lv_event_get_user_data(ev);
    if(lv_event_get_target(ev)==e->obj)flex_slots_sync(e);
}
// Fixed Flex slots share free space after satisfying single-track minima.
// A stretched or spanning item consumes the resolved size on that axis.
static bool distribute_slots(int32_t *tracks,int n,int32_t *sizes,int32_t space){
    int remaining=n;
    // Lock oversized tracks first. The average can only fall as we remove them.
    for(;;){
        int last=remaining;
        for(int i=0;i<n;i++){
            if(sizes[i]<=0 || (int64_t)sizes[i]*remaining<=space)continue;
            space-=sizes[i];
            sizes[i]=-sizes[i];
            remaining--;
        }
        if(last==remaining || !remaining)break;
    }
    bool changed=false;
    for(int i=0;i<n;i++){
        int32_t size=sizes[i]<0 ? -sizes[i] : LV_GRID_FR(1);
        if(size!=tracks[i]){
            tracks[i]=size;
            changed=true;
        }
    }
    return changed;
}
static void fixed_slots_layout(lv_event_t *ev){
    element_t *e=lv_event_get_user_data(ev);
    lv_obj_t *host=e->obj;
    if(lv_event_get_target(ev)!=host)return;
    uint32_t slots=(uint32_t)e->opts[0]>>16;
    int cols=slots>>8,rows=slots&255;
    int32_t widths[64]={0},heights[64]={0};
    uint32_t count=lv_obj_get_child_count(host);
    for(uint32_t i=0;i<count;i++){
        lv_obj_t *child=lv_obj_get_child(host,i);
        if(lv_obj_is_ignore_layout(child)||lv_obj_is_hidden(child)||lv_obj_is_floating(child))continue;
        if(cols && lv_obj_get_style_grid_cell_column_span(child,0)==1 &&
           lv_obj_get_style_grid_cell_x_align(child,0)!=LV_GRID_ALIGN_STRETCH){
            int col=lv_obj_get_style_grid_cell_column_pos(child,0);
            if(col>=0 && col<cols){
                int32_t w=lv_obj_get_width(child)+lv_obj_get_style_margin_left(child,0)+lv_obj_get_style_margin_right(child,0);
                widths[col]=LV_MAX(widths[col],w);
            }
        }
        if(rows && lv_obj_get_style_grid_cell_row_span(child,0)==1 &&
           lv_obj_get_style_grid_cell_y_align(child,0)!=LV_GRID_ALIGN_STRETCH){
            int row=lv_obj_get_style_grid_cell_row_pos(child,0);
            if(row>=0 && row<rows){
                int32_t h=lv_obj_get_height(child)+lv_obj_get_style_margin_top(child,0)+lv_obj_get_style_margin_bottom(child,0);
                heights[row]=LV_MAX(heights[row],h);
            }
        }
    }
    bool changed=false;
    if(cols)changed=distribute_slots(e->columns,cols,widths,lv_obj_get_content_width(host)-(cols-1)*lv_obj_get_style_pad_column(host,0));
    if(rows)changed|=distribute_slots(e->rows,rows,heights,lv_obj_get_content_height(host)-(rows-1)*lv_obj_get_style_pad_row(host,0));
    if(changed)lv_obj_mark_layout_as_dirty(host);
}
static bool make(element_t *e,lv_obj_t *parent,const char *text){
    if(is(e,"label")){e->obj=lv_label_create(parent);e->caption=e->obj;}
    else if(is(e,"line")){
        e->obj=lv_line_create(parent);
        unsigned count=(uint32_t)e->opts[0]>>16;
        if(!count)count=4; // Legacy four-point scene
        if(count<2 || count>18432)return false;
        lv_point_precise_t *points=calloc(count,sizeof(*points));
        if(!points)return false;
        lv_obj_add_event_cb(e->obj,free_line_points,LV_EVENT_DELETE,points);
        lv_line_set_points_mutable(e->obj,points,count);
        lv_obj_set_style_line_color(e->obj,lv_color_white(),0);
        lv_obj_set_style_line_width(e->obj,3,0);
        lv_obj_set_style_line_rounded(e->obj,false,0);
    }
    else if(is(e,"image")){
        e->obj=lv_image_create(parent);
        lv_obj_set_adv_hittest(e->obj,false);
    }
    else if(is(e,"button")){
        e->obj=lv_button_create(parent);
        if(*text){e->caption=lv_label_create(e->obj);lv_obj_center(e->caption);}
    }
    else if(e->slider && slider_circular(e->slider)) e->obj=lv_arc_create(parent);
    else if(is(e,"bar")) e->obj=lv_bar_create(parent);
    else if(is(e,"arc")) e->obj=lv_arc_create(parent);
#ifdef HMI_MODEL_WIDGET
    else if(is(e,"model_3d")) e->obj=model_create(e->model3d,parent);
#endif
    else if(e->roller)return roller_create(e,parent);
    else if(is(e,"slider")) e->obj=lv_slider_create(parent);
    else if(is(e,"switch")) e->obj=lv_switch_create(parent);
    else if(is(e,"checkbox")){e->obj=lv_checkbox_create(parent);lv_checkbox_set_text(e->obj,text);}
    else if(is(e,"input")){e->obj=lv_textarea_create(parent);lv_textarea_set_text(e->obj,text);}
    else if(is(e,"keyboard")) e->obj=lv_keyboard_create(parent);
    else if(is(e,"spinner")) e->obj=lv_spinner_create(parent);
    else if(is(e,"led")) e->obj=lv_led_create(parent);
    else if(is(e,"chart")){
        e->obj=lv_chart_create(parent);
        if(e->opts[0]>>16)return plot_setup(e);
        e->series=lv_chart_add_series(e->obj,lv_color_hex(0x2388ff),LV_CHART_AXIS_PRIMARY_Y);
    }
    else if(is(e,"box")||is(e,"view")||e->channel){
        e->obj=lv_obj_create(parent);
        lv_obj_remove_style_all(e->obj);
        lv_obj_set_scrollable(e->obj,false);
        lv_obj_set_clickable(e->obj,false);
        if(is(e,"box") && !overflow_setup(e->obj,(uint32_t)e->opts[0]))return false;
        if(e->channel) lv_obj_set_hidden(e->obj,true);
    }else return false;
    if(e->caption)lv_label_set_text(e->caption,text);
    return true;
}
static bool route(route_t *r,unsigned count){
    uint32_t i;
    char key[48],state[32];
    if(!word(&i)||!i||i>count||!string(key,sizeof(key))||!string(state,sizeof(state)))return false;
    r->el=tree+i;
    if(scn4&&!word(&r->item))return false;
    if((!strncmp(state,"text",4) && strchr(state,':'))||!strncmp(state,"container:",10)||!strncmp(state,"image:",6)||!strncmp(state,"line:",5)){
        char *suffix=strchr(state,':');
        *suffix++=0;
        r->op=!strcmp(key,"font_resource")?FONT:STYLE;
        return r->el->matrix && bm_style_route(r->el->matrix,r->item,state,suffix,key,&r->typography);
    }
#ifdef HMI_MODEL_WIDGET
    if(is(r->el,"model_3d") && !*state && !r->item){
        if(!strcmp(key,"night")){r->op=MODEL_NIGHT;return true;}
        if(!strcmp(key,"ambient_level")){r->op=TEXT;r->item=MODEL_AMBIENT_LEVEL;return true;}
        if(!strncmp(key,"model_state_",12) && key[12]>='0' && key[12]<='7' && !key[13]){
            r->op=TEXT;r->item=1+key[12]-'0';return r->el->model3d!=NULL;
        }
    }
#endif
    if(!strncmp(key,"roller_",7)){
        r->op=TEXT;
        return r->el->roller && !*state && !r->item && roller_route(r->el->roller,key+7,&r->item);
    }
    if(!strncmp(key,"chart_",6)){
        if(!r->el->plot||r->item||*state)return false;
        r->op=TEXT;
        return plot_route(r->el->plot,key+6,&r->item);
    }
    if(r->item||!strcmp(key,"checked_button")||!strcmp(key,"selected_button")){
        if(!r->el->matrix||*state)return false;
        r->field=bm_route(r->el->matrix,r->item,key);
        if(!r->field)return false;
        if(bm_text_index(r->field)>=0||r->field==BM_SELECTED||r->field==BM_GROUP||(r->field>=BM_SRC&&r->field<=BM_OFF))r->op=TEXT;
        if(r->field==BM_ENABLE||r->field==BM_PLAY)r->op=(op_t)r->field;
        return true;
    }
    if(r->el->matrix&&(!strcmp(key,"text")||!strcmp(key,"checked")))return false;
    if(is(r->el,"line") && !strncmp(key,"point",5)){
        int coord=line_coordinate(key,lv_line_get_point_count(r->el->obj));
        if(*state || coord<0)return false;
        r->op=POINT;
        r->item=(uint32_t)coord;
        return true;
    }
    if(!strncmp(state,"bubble:",7)){
        if(!r->el->slider || !r->el->slider->writable)return false;
        r->bubble=true;
        memmove(state,state+7,strlen(state+7)+1);
    }
    if(r->el->roller && r->el->roller->dd){
        r->dropdown_list=!strncmp(state,"list:",5)||!strncmp(state,"selected:",9)||!strncmp(state,"scrollbar:",10);
        if(!strncmp(state,"list:",5))memmove(state,state+5,strlen(state+5)+1);
        if(!strncmp(state,"indicator:",10) && (!strcmp(key,"font_resource")||!strcmp(key,"font_weight")))
            r->style.selector=LV_PART_INDICATOR;
    }
    if(r->el->roller && !strncmp(state,"selected:",9) &&
       (!strcmp(key,"font_resource")||!strcmp(key,"font_weight")))r->style.selector=LV_PART_SELECTED;
    if(!strcmp(key,"input_hint") && is(r->el,"input") && !*state){r->op=TEXT;r->item=1;}
    else if(!strcmp(key,"text")) r->op=TEXT;
    else if(!strcmp(key,"long_mode")&&is(r->el,"label"))r->op=LONG_MODE;
    else if(is(r->el,"label") && (!strcmp(key,"white_space") || !strcmp(key,"text_overflow") || !strcmp(key,"overflow_wrap"))){
        if(!r->el->flow)label_flow_attach(r->el);
        r->op=STYLE;
        return hmi_style_resolve(&r->style,key,state);
    }
    else if(!strcmp(key,"bg_resource"))r->op=IMAGE;
    else if(!strcmp(key,"font_resource"))r->op=FONT;
    else if(!strcmp(key,"font_weight"))r->op=FONT_WEIGHT;
    else if(!strcmp(key,"image_fit"))r->op=FIT;
    else if(!strcmp(key,"image_position"))r->op=POSITION;
    else if(!strcmp(key,"animation_enabled"))r->op=ENABLED;
    else if(!strcmp(key,"animation_playing"))r->op=PLAYING;
    else if(!strcmp(key,"animation_loop"))r->op=LOOP;
    else if(!strcmp(key,"animation_speed"))r->op=SPEED;
    else if(!strcmp(key,"animation_start_frame"))r->op=START_FRAME;
    else if(!strcmp(key,"animation_hidden_behavior"))r->op=HIDDEN_BEHAVIOR;
    else if(!strcmp(key,"value")) r->op=VALUE;
    else if(!strcmp(key,"checked")) r->op=CHECKED;
    else if(r->el->toggle&&!strcmp(key,"anim_duration"))r->op=SWITCH_DURATION;
    else if(r->el->toggle&&!strcmp(key,"sync_timeout"))r->op=SWITCH_TIMEOUT;
    else if(!strcmp(key,"disabled")) r->op=DISABLED;
    else if(!strcmp(key,"visible")) r->op=VISIBLE;
    else if(!strcmp(key,"show_scrollbar") && !*state && (is(r->el,"box") || r->el->matrix || is(r->el,"dropdown")))r->op=SHOW_SCROLLBAR;
    else {
        char *suffix=strchr(state,':');
        if(!hmi_style_resolve(&r->style,key,suffix?suffix+1:state))return false;
        if(suffix){
            *suffix=0;
            if(!strcmp(state,"selected") && r->el->roller)r->style.selector|=LV_PART_SELECTED;
            else if(!strcmp(state,"indicator"))r->style.selector|=LV_PART_INDICATOR;
            else if(!strcmp(state,"knob"))r->style.selector|=LV_PART_KNOB;
            else if(!strcmp(state,"scrollbar"))r->style.selector|=LV_PART_SCROLLBAR;
            else if(!strcmp(state,"cursor"))r->style.selector|=LV_PART_CURSOR;
            else if(!strcmp(state,"items")){
                r->style.selector|=LV_PART_ITEMS;
            }
            else if(!strcmp(state,"placeholder"))r->style.selector|=LV_PART_TEXTAREA_PLACEHOLDER;
            else return false;
        }
        if(r->el->slider && slider_circular(r->el->slider) && !r->bubble)hmi_style_arc(&r->style);
    }
    return true;
}
static bool watch_motion(lv_obj_t *o,const route_t *r,lv_part_t part,unsigned code){
    if(r->style.motion==SM_ARC_LOOP)
        return sm_arc_loop_watch(o,part|(r->style.selector&LV_STATE_ANY),code);
    if(r->style.motion==SM_LOOP)
        return sm_loop_watch(o,part|(r->style.selector&LV_STATE_ANY),code);
    if(r->style.motion==SM_IMAGE_LOOP)
        return resource_image_loop(o,part|(r->style.selector&LV_STATE_ANY),code);
    return sm_watch(o,part,r->style.motion,code);
}
static void tc_scene_replace(tc_track_t *t){
    element_t *e=t->host;
    const char *text=tc_current(t);
    if(e->flow){
        char *copy=malloc(strlen(text)+1);
        if(!copy)return;
        strcpy(copy,text);
        free(e->full_text);
        e->full_text=copy;
        label_flow_update(e);
    }else lv_label_set_text(e->caption,text);
    if(e->label_align)label_align_update(e->obj,e->label_align);
}
static bool apply(const route_t *r,int32_t n,const char *text){
    element_t *e=r->el;
    lv_obj_t *o=e->obj;
    if(r->dropdown_list)o=lv_dropdown_get_list(o);
    if(r->bubble){
        if(!(e->slider->flags&SL_BUBBLE))return true;
        o=slider_bubble(e->slider);
    }
    if(e->slider && slider_circular(e->slider) && (e->slider->flags&SL_NO_KNOB) &&
       (r->style.selector&LV_PART_ANY)==LV_PART_KNOB)return true;
    if(r->style.motion==SM_IMAGE)return resource_transition(o,NULL,n);
    if(r->style.motion){
        lv_part_t part=r->style.selector&LV_PART_ANY;
        if(e->input&&is(e,"pinpad")&&part==LV_PART_INDICATOR){
            for(unsigned i=0;i<e->input->limit;i++)
                if(!watch_motion(e->input->dots[i],r,LV_PART_MAIN,n))return false;
            return true;
        }
        if(e->matrix&&part==LV_PART_ITEMS)o=bm_obj(e->matrix);
        return watch_motion(o,r,part,n);
    }
    if(e->roller){
        if(r->op==TEXT)return roller_set(e,r->item,text);
        if(r->op==FONT || r->op==FONT_WEIGHT || (r->op==STYLE && r->style.prop==LV_STYLE_TEXT_FONT)){
            e->roller->font_dirty=true;
            if(e->roller->dd)return dropdown_font(e->roller,r,n,text);
            if((r->style.selector&LV_PART_ANY)==LV_PART_SELECTED)return roller_font(e->roller,r,n,text);
#if !LV_USE_FREETYPE
            return true;
#endif
        }
    }
#ifdef HMI_MODEL_WIDGET
    if(r->op==TEXT && r->item && is(e,"model_3d"))return model_update(e->model3d,r->item,text);
#endif
    if(e->plot&&r->op==TEXT)return plot_apply(e->plot,r->item,text);
    if(r->typography.part)return bm_style_apply(e->matrix,r->item,r->typography,n,text);
    if(r->field)return bm_set(e->matrix,r->item,r->field,n,text);
    switch(r->op){
    case ENABLED:case PLAYING:case LOOP:case SPEED:case START_FRAME:case HIDDEN_BEHAVIOR:return resource_control(o,r->op,n);
    case IMAGE:return resource_set(o,"bg_resource",text,n);
    case FONT:return resource_set(o,"font_resource",text,n);
    case FONT_WEIGHT:return resource_set(o,"font_weight",NULL,n);
    case FIT:return resource_set(o,"image_fit",NULL,n);
    case POSITION:return resource_set(o,"image_position",NULL,n);
    case MODEL_NIGHT:
#ifdef HMI_MODEL_WIDGET
        return model_update(e->model3d,0,n?"on":"off");
#else
        return false;
#endif
    case SHOW_SCROLLBAR:{
        if(e->roller && e->roller->dd){
            lv_obj_set_scrollbar_mode(lv_dropdown_get_list(o),n?LV_SCROLLBAR_MODE_AUTO:LV_SCROLLBAR_MODE_OFF);
            return true;
        }
        uint32_t axes=e->matrix ? bm_scroll(e->matrix)<<10 : (uint32_t)e->opts[0];
        if(lv_obj_is_scrollable(o))overflow_scrollbar(o,axes,n!=0);
        return true;
    }
    case VISIBLE:
        // A condition edge is an open/close intent, not a permanent veto.
        // Repeated snapshots cannot undo a manual dismissal.
        if(e->popup){
            popup_spec_t *m=e->popup;
            if(!m->initialized || m->condition!=(n!=0)){
                m->initialized=true;
                m->condition=n!=0;
                unsigned id=(unsigned)(e-tree);
                if(n || id==popup_id)return select_route(n?OPEN:CLOSE,id);
            }
            return true;
        }
        vis_set(visibility,(unsigned)(e-tree),VIS_CONDITION,n!=0);
        break;
    case POINT: {
        lv_point_precise_t *points=lv_line_get_points_mutable(o);
        unsigned count=lv_line_get_point_count(o);
        if(!points || r->item/2>=count)return false;
        lv_point_precise_t *p=points+r->item/2;
        n=LV_CLAMP(INT16_MIN,n,INT16_MAX);
        if(r->item&1){if(p->y==n)break;p->y=n;}
        else {if(p->x==n)break;p->x=n;}
        if(!e->next_dirty_line){
            e->next_dirty_line=dirty_line;
            dirty_line=(unsigned)(e-tree);
        }
        break;
    }
    case LONG_MODE: {
        static const lv_label_long_mode_t long_modes[] = {
            LV_LABEL_LONG_MODE_WRAP, LV_LABEL_LONG_MODE_DOTS, LV_LABEL_LONG_MODE_SCROLL,
            LV_LABEL_LONG_MODE_SCROLL_CIRCULAR, LV_LABEL_LONG_MODE_CLIP
        };
        if((uint32_t)n >= sizeof(long_modes)/sizeof(long_modes[0]))return false;
        e->legacy_mode=n;
        if(e->flow)label_flow_update(e);
        else lv_label_set_long_mode(o,long_modes[n]);
        break;
    }
    case TEXT:
        if(!text)return false;
        if(is(e,"input") && r->item)lv_textarea_set_placeholder_text(o,tc_bind(o,text,TC_HINT,NULL,NULL));
        else if(is(e,"input"))input_set_text(e,text);
        else if(is(e,"checkbox"))lv_checkbox_set_text(o,text);
        else{
            if(!e->caption){e->caption=lv_label_create(o);lv_obj_center(e->caption);}
            bool playlist=tc_encoded(text);
            text=tc_bind(e->caption,text,TC_LABEL,tc_scene_replace,e);
            if(e->flow){
                char *copy=malloc(strlen(text)+1);
                if(!copy)return false;
                strcpy(copy,text);
                free(e->full_text);
                e->full_text=copy;
                label_flow_update(e);
            } else lv_label_set_text(e->caption,text);
            if(e->label_align)label_align_update(o,e->label_align);
            if(tree[e->parent].matrix)vis_set(visibility,(unsigned)(e-tree),VIS_CONDITION,playlist||*text!=0);
        }
        break;
    case SWITCH_DURATION:
        if(n<0||n>10000)return false;
        lv_obj_set_style_anim_duration(o,(uint32_t)n,0);
        break;
    case SWITCH_TIMEOUT:
        if(n<1||n>600000)return false;
        e->toggle->timeout=(uint32_t)n;
        break;
    case CHECKED:
        if(e->toggle)switch_confirm(e->toggle,n!=0);
        else lv_obj_set_checked(o,n!=0);
        break;
    case DISABLED:
        e->bound_disabled=n!=0;
        sync_disabled(e);
        break;
    case VALUE:
        if(e->channel)last_values[e->channel-1]=(uint32_t)LV_CLAMP(0,n,999);
        else if(e->slider)slider_confirm(e->slider,n);
        else if(is(e,"bar"))lv_bar_set_value(o,n,LV_ANIM_OFF);
        else if(is(e,"slider"))lv_slider_set_value(o,n,LV_ANIM_OFF);
        else if(is(e,"arc"))lv_arc_set_value(o,n);
        else if(is(e,"led"))lv_led_set_brightness(o,(uint8_t)LV_CLAMP(0,n,255));
        else if(e->series)lv_chart_set_next_value(o,e->series,n);
        else return false;
        break;
    case STYLE:
        if(e->input&&is(e,"pinpad")){
            if((r->style.selector&LV_PART_ANY)==LV_PART_INDICATOR){
                hmi_style_slot_t dot=r->style;
                dot.selector&=~LV_PART_ANY;
                if(dot.prop==LV_STYLE_TEXT_FONT)return true;
                for(unsigned i=0;i<e->input->limit;i++)
                    if(!hmi_style_apply(e->input->dots[i],&dot,n))return false;
                return true;
            }
            if(!r->style.selector&&r->style.prop==LV_STYLE_PAD_TOP)n+=40;
        }
        if(input.pan==e&&!r->style.selector&&r->style.prop==LV_STYLE_TRANSLATE_Y)input_pan(e,0);
        if(e->matrix && (r->style.selector&LV_PART_ANY)==LV_PART_ITEMS)o=bm_obj(e->matrix);
        if(r->style.prop==LV_STYLE_GRID_COLUMN_DSC_ARRAY||r->style.prop==LV_STYLE_GRID_ROW_DSC_ARRAY){
            int32_t **ptr=r->style.prop==LV_STYLE_GRID_COLUMN_DSC_ARRAY?&e->columns:&e->rows;
            if(!*ptr)*ptr=calloc(65,sizeof(int32_t));
            return hmi_style_grid(o,&r->style,text,*ptr);
        }
        if(r->style.prop==LV_STYLE_TEXT_FONT){
            return resource_font_size(o,n,r->style.selector);
        }
        if(visibility&&!e->view&&r->style.flag==LV_OBJ_FLAG_HIDDEN){
            vis_set(visibility,(unsigned)(e-tree),VIS_DISPLAY,n==0);
            return true;
        }
        bool overlay=!r->bubble&&!r->dropdown_list&&visibility&&!e->view&&r->style.selector==0&&
            (r->style.prop==LV_STYLE_TRANSLATE_X||r->style.prop==LV_STYLE_TRANSLATE_Y||
             r->style.prop==LV_STYLE_TRANSFORM_SCALE_X||r->style.prop==LV_STYLE_TRANSFORM_SCALE_Y||
             r->style.prop==LV_STYLE_OPA_LAYERED||r->style.prop==LV_STYLE_OPA||
             r->style.prop==LV_STYLE_BG_OPA||r->style.prop==LV_STYLE_SHADOW_WIDTH||
             r->style.prop==LV_STYLE_OUTLINE_WIDTH||r->style.prop==LV_STYLE_BORDER_WIDTH);
        if(overlay)vis_style_begin(visibility,(unsigned)(e-tree));
        bool label_pad=e->label_align && !r->style.selector &&
            (r->style.prop==LV_STYLE_PAD_TOP || r->style.prop==LV_STYLE_PAD_BOTTOM);
        if(label_pad){
            if(r->style.prop==LV_STYLE_PAD_TOP)e->label_align->authored_top=n;
            else e->label_align->authored_bottom=n;
        }
        if(r->dropdown_list && !r->style.selector){
            if(r->style.prop==LV_STYLE_PAD_TOP)e->roller->dd->top=n;
            if(r->style.prop==LV_STYLE_PAD_BOTTOM)e->roller->dd->bottom=n;
            e->roller->font_dirty=true;
        }
        bool ok=hmi_style_apply(o,&r->style,n);
        if(e->flow)label_flow_update(e);
        if(ok && e->popup && !r->style.selector && (r->style.prop==LV_STYLE_X || r->style.prop==LV_STYLE_Y)){
            bool y=r->style.prop==LV_STYLE_Y;
            // An in-flight transition exposes interpolated pixels. Center
            // the authored target, never the overlay's current coordinate.
            lv_style_value_t local;
            if(lv_obj_get_local_style_prop(o,r->style.prop,&local,0)!=LV_STYLE_RES_FOUND)return false;
            popup_position(e,y,local.num,LV_COORD_IS_PCT(local.num));
        }
        if(e->popup && !r->style.selector && e==tree+backdrop_owner &&
           (r->style.prop==LV_STYLE_X || r->style.prop==LV_STYLE_Y ||
            r->style.prop==LV_STYLE_WIDTH || r->style.prop==LV_STYLE_HEIGHT))mask_dirty=true;
        if(label_pad)label_align_update(o,e->label_align);
        if(overlay)vis_style_end(visibility,(unsigned)(e-tree));
        return ok;
    }
    return true;
}
static void relative_size(element_t *e){
    lv_obj_t *parent=lv_obj_get_parent(e->obj);
    for(int i=0;i<4;i++)if(e->opts[0]&(8<<i)){
        int32_t d=i%2?lv_obj_get_content_height(parent):lv_obj_get_content_width(parent);
        int32_t v=(int32_t)((int64_t)d*e->opts[14+i*2]/100)+e->opts[15+i*2];
        if(i<2 && e->popup)popup_position(e,i==1,v,true);
        else if(i==0)lv_obj_set_x(e->obj,v);
        else if(i==1)lv_obj_set_y(e->obj,v);
        if(i==2)lv_obj_set_width(e->obj,LV_MAX(0,v));
        if(i==3)lv_obj_set_height(e->obj,LV_MAX(0,v));
    }
}
static void relative_layout(lv_event_t *ev){relative_size(lv_event_get_user_data(ev));}
static vis_motion_t motion(const int32_t *m){
    return (vis_motion_t){m[0],m[1],m[2],m[3],m[4]};
}
bool scene_load(lv_obj_t *root,hmi_scene_t *s,lv_event_cb_t navigate){
    uint32_t magic,count,fixed;
    if(!word(&magic)||(magic!=0x314e4353&&magic!=0x324e4353&&magic!=0x334e4353&&magic!=0x344e4353)||!word(&count))return false;
    scn4=magic==0x344e4353;
    bool actions=(count>>31)!=0;
    if(count&(1u<<30)){
        uint32_t len;
        if(!word(&len)||!resources_load(len))return false;
    }
    count&=0x3fffffff;
    if(count>2048+3)return false; // includes the system Toast subtree
    node_count=count;
    gestures.count=0;
    scene_swipe_cancel();
    dirty_line=UINT32_MAX;
    page_id=popup_id=0;
    memset(&input,0,sizeof(input));
    list_revision=0;
    toast_id=0;
    toast_has_icon=false;
    hmi_backdrop_set(NULL);
    backdrop=NULL;
    backdrop_owner=0;
    mask_full=mask_dirty=mask_overlap=false;
    mask_fade=(mask_fade_t){0};
    contact=(touch_contact_t){0};
    const char *fd=getenv("HMI_ACTION_FD");
    action_fd=fd && atoi(fd)>=3 ? atoi(fd):-1;
    bool workspace=magic!=0x314e4353;
    size_t words=(scn4||magic==0x334e4353)?27:22;
    if(workspace&&!(visibility=vis_create(count)))return false;
    lv_display_t *display=lv_obj_get_display(root);
    lv_obj_t *bottom=NULL;
    if(workspace){
        lv_obj_set_style_bg_color(root,lv_color_hex(0x10151f),0);
        lv_obj_set_style_bg_opa(root,LV_OPA_COVER,0);
    }
    tree=calloc(count+1,sizeof(*tree));
    if(!tree)return false;
    tree[0].obj=root;
    for(unsigned i=1;i<=count;i++){
        element_t *e=tree+i;
        char text[4097];
        uint32_t parent;
        if(!word(&parent)||parent>=i||!word(&e->view)||e->view>2||!word(&e->link)||e->link>count||
           !word(&e->channel)||e->channel>64||!string(e->kind,sizeof(e->kind))||!string(text,sizeof(text)))return false;
        if(workspace&&fread(e->opts,4,words,stdin)!=words)return false;
        if(actions&&(!word(&e->mask)||!word(&e->hold_ms)||e->mask>95||
            ((e->mask&HOLD)&&!e->hold_ms)||(e->mask&&e->view)))return false;
        e->parent=parent;
        enum { LAYER_TOP=1, LAYER_BOTTOM=1<<13 };
        unsigned layer=e->opts[0] & (LAYER_TOP|LAYER_BOTTOM);
        if((parent && layer) || layer==(LAYER_TOP|LAYER_BOTTOM))return false;
        if(e->mask&POPUP_ROOT){
            if(!workspace || layer!=LAYER_TOP || (e->mask&12)!=8 || !is(e,"box"))return false;
            e->popup=calloc(1,sizeof(*e->popup));
            if(!e->popup || !word(&e->popup->rgba) || !word(&e->popup->flags) ||
               (e->popup->flags&511)>256 || e->popup->flags>=1024)return false;
        }
#ifdef HMI_MODEL_WIDGET
        if(is(e,"model_3d")){
            char src[97],view[32],ids[8][32];
            uint32_t flags,config[5]={0},devices,actions[8];
            // Legacy layouts only wrote the hotspot flag. Extra camera words
            // are present iff any of bits 1..3 is set.
            if(!workspace || !string(src,sizeof src) || !string(view,sizeof view) ||
               !word(&flags) || flags>15 ||
               (flags>1 && fread(config,4,5,stdin)!=5) ||
               !word(&devices) || devices>8)return false;
            for(unsigned k=0;k<devices;k++)
                if(!string(ids[k],sizeof ids[k]) || !word(actions+k) || actions[k]>1)return false;
            if(strcmp(src,"none")){
                e->model3d=model_load(resource_model_path(src),view,flags,config,devices,ids,actions);
                if(!e->model3d)return false;
            }else if(devices || *view)return false;
        }
#endif
        if((is(e,"roller")||is(e,"dropdown")) && (!workspace || !roller_read(e,is(e,"dropdown"))))return false;
        if(workspace && (is(e,"bar")||is(e,"slider")) && (e->opts[0]>>16)){
            if((e->opts[0]>>16)>5 || !slider_read(e,is(e,"slider")))return false;
        }
        if(workspace&&(e->opts[0]&(1<<14))){
            input_spec_t *s=e->input=calloc(1,sizeof(*s));
            if(!s||!word(&s->flags)||!word(&s->limit)||!string(s->hint,sizeof(s->hint))||
               !word(&s->delay)||!word(&s->interval))return false;
        }
        lv_obj_t *host=tree[parent].obj;
        if(layer==LAYER_TOP)host=lv_display_get_layer_top(display);
        if(workspace && (e->opts[0]&(1<<15))){
            if(parent||toast_id||i+2!=count||!is(e,"box"))return false;
            toast_id=i;
            host=lv_display_get_layer_sys(display);
        }else if(toast_id && (parent!=toast_id||!is(e,i==toast_id+1?"image":"label")))return false;
        if(layer==LAYER_BOTTOM){
            if(!bottom){
                bottom=lv_display_get_layer_bottom(display);
                if(!bottom)return false;
                // Preserve an opaque clear under the transparent screen, including on partial redraws.
                lv_obj_set_style_bg_color(bottom,lv_obj_get_style_bg_color(root,0),0);
                lv_obj_set_style_bg_opa(bottom,LV_OPA_COVER,0);
                lv_obj_set_scrollable(bottom,false);
                lv_obj_set_style_bg_opa(root,LV_OPA_TRANSP,0);
                lv_obj_set_clickable(root,false);
            }
            host=bottom;
        }
        uint32_t ext=0;
        if(scn4&&!word(&ext))return false;
        if(tree[parent].matrix && (!is(e,"label")||e->mask||e->input||e->view||e->channel))return false;
        if(e->input){if(ext||!input_setup(e,host))return false;}
        else if(is(e,"buttonmatrix")){
            if(!ext||*text||e->view||e->channel||(e->mask&3))return false;
            e->matrix=bm_create(host,stdin,ext);
            if(!e->matrix)return false;
            e->obj=bm_host(e->matrix);
            if(bm_scroll(e->matrix) && !overflow_setup(e->obj,bm_scroll(e->matrix)<<10))return false;
        }else if(ext||!make(e,host,text))return false;
        if(e->popup && !mask_attach(e))return false;
        if(workspace && is(e,"switch") && !(e->toggle=switch_init(e->obj)))return false;
        if(e->slider)slider_setup(e);
        lv_obj_set_user_data(e->obj,(void *)(uintptr_t)i);
        touch_bind(e);
        // Cached views own their hidden flags and are composited independently.
        if(workspace&&!e->view){
            const int32_t *v=e->opts;
            vis_spec_t spec={
                .before_enter=e->popup?mask_enter:NULL,
                .modal=e->popup!=NULL,
                .on_modal_enter=e->slider?slider_modal_enter:NULL,
                .on_show=e->slider?slider_show:
                    e->input && is(e,"input") && !(e->input->flags&PASSWORD)?input_shown:NULL,
                .on_hide=e->roller?roller_hide:e->slider?slider_hide:e->matrix?matrix_hide:
                    e->input && is(e,"pinpad")?pad_hidden:
                    e->input && is(e,"input") && (e->input->flags&PASSWORD)?password_hide:
                    touch_hidden,
                .enter=motion(v+1),.exit=motion(v+6),.mix=v[11],.grow=v[12],.shrink=v[13],
                .fit=(v[0]&6)!=0,.group=v[22],.mode=v[23],.enter_delay=v[24],.exit_delay=v[25],.stagger=v[26]
            };
            // Persisted SCN2 layouts shared one exit wait across all elements.
            if(words==22){spec.group=1;spec.mode=1;}
            if(tree[parent].matrix){
                lv_obj_set_clickable(e->obj,false);
                lv_obj_set_scrollable(e->obj,false);
#if LV_USE_FREETYPE
                if(!resource_font_size(e->obj,16,0))return false;
#endif
            }
            if(!vis_register(visibility,i,parent,e->obj,&spec))return false;
            if(tree[parent].matrix && !bm_bind_empty(tree[parent].matrix,i,matrix_empty))return false;
            if(e==input.kb)vis_set(visibility,i,VIS_ROUTE,false);
            if(toast_id){
                lv_obj_set_clickable(e->obj,false);
                lv_obj_set_scrollable(e->obj,false);
                if(i==toast_id){
                    // Also applies to saved scenes without explicit align-content.
                    lv_obj_set_style_flex_track_place(e->obj,LV_FLEX_ALIGN_CENTER,0);
                    lv_obj_add_event_cb(e->obj,toast_center_line,LV_EVENT_LAYOUT_CHANGED,NULL);
                }
                if(i<=toast_id+1){
                    lv_obj_set_hidden(e->obj,true);
                    vis_set(visibility,i,VIS_ROUTE,false);
                }
#if LV_USE_FREETYPE
                else if(!resource_font_size(e->obj,22,0))return false;
#endif
            }
            if((e->mask&4)&&!page_id)page_id=i;
            if(e->mask&12)vis_set(visibility,i,VIS_ROUTE,page_id==i);
        }
        if(is(e,"view")&&e->view)s->views[e->view-1]=e->obj;
        if(is(e,"button")&&e->link){
            if(e->link>2)return false;
            s->buttons[e->link-1]=e->obj;
            if(!(e->mask&3))lv_obj_add_event_cb(e->obj,navigate,LV_EVENT_CLICKED,(void *)(uintptr_t)(e->link-1));
        }
        if(e->channel>s->channels)s->channels=e->channel;
    }
    if(!word(&fixed)||fixed>HMI_MAX_STATIC_ROUTES||!word(&n_routes)||n_routes>HMI_MAX_DYNAMIC_ROUTES)return false;
    for(unsigned i=0;i<fixed;i++){
        route_t r={0};uint32_t v=0;char text[4097]={0};
        if(!route(&r,count))return false;
        if(r.op==TEXT||r.op==IMAGE||r.op==FONT||r.style.prop==LV_STYLE_GRID_COLUMN_DSC_ARRAY||r.style.prop==LV_STYLE_GRID_ROW_DSC_ARRAY){
            if(!string(text,sizeof(text)))return false;
        }else if(!word(&v))return false;
        if(!apply(&r,(int32_t)v,text))return false;
    }
    flush_lines();
    bm_flush();
    routes=calloc(n_routes+1,sizeof(*routes));
    incoming=calloc(n_routes+2,sizeof(*incoming));
    queued=calloc(n_routes+2,sizeof(*queued));
    active=calloc(n_routes+2,sizeof(*active));
    if(!routes||!incoming||!queued||!active)return false;
    for(unsigned i=0;i<n_routes;i++){
        if(!route(routes+i,count))return false;
        if(routes[i].op==VALUE && routes[i].el->slider)routes[i].el->slider->bound=true;
        if(routes[i].op==CHECKED && routes[i].el->toggle)routes[i].el->toggle->bound=true;
        if(routes[i].op==SWITCH_DURATION||routes[i].op==SWITCH_TIMEOUT)return false;
        if(routes[i].op==DISABLED && routes[i].el->matrix && !apply(routes+i,1,NULL))return false;
        if((routes[i].op==ENABLED||routes[i].op==PLAYING)&&!apply(routes+i,0,NULL))return false;
        if(routes[i].el->view&&(!routes[i].el->channel||routes[i].op!=VALUE))return false;
    }
    bm_flush();
    if(!roller_flush())return false;
    unsigned shapes=0;
    bool needs_blur=false;
    for(unsigned i=1;i<=count;i++){
        element_t *e=tree+i;
        if(e->popup && (e->popup->flags & 511))needs_blur=true;
        if(workspace){
            if(is(e,"box") && ((uint32_t)e->opts[0]>>16)){
                uint32_t slots=(uint32_t)e->opts[0]>>16;
                if((slots&255)>64 || (slots>>8)>64)return false;
                if(lv_obj_get_style_layout(e->obj,0)==LV_LAYOUT_GRID){
                    if(!e->columns || !e->rows)return false;
                    if(((slots>>8) && e->columns[slots>>8]!=LV_GRID_TEMPLATE_LAST) ||
                       ((slots&255) && e->rows[slots&255]!=LV_GRID_TEMPLATE_LAST))return false;
                    lv_obj_add_event_cb(e->obj,fixed_slots_layout,LV_EVENT_LAYOUT_CHANGED,e);
                }else{
                    flex_slots_sync(e);
                    lv_obj_add_event_cb(e->obj,flex_slots_layout,LV_EVENT_LAYOUT_CHANGED,e);
                }
            }
            if(is(e,"image")&&(e->opts[0]&6)){
                if(!resource_auto_size(e->obj,e->opts[0]&6))return false;
            }else if(i!=toast_id){
                if(e->matrix && (e->opts[0]&6))bm_fit(e->matrix,e->opts[0]&6);
                if(e->opts[0]&2)lv_obj_set_width(e->obj,LV_SIZE_CONTENT);
                if((e->opts[0]&4)&&(!e->roller||e->roller->dd))lv_obj_set_height(e->obj,LV_SIZE_CONTENT);
            }
            if(e->opts[0]&120){
                lv_obj_t *host=lv_obj_get_parent(e->obj);
                lv_obj_add_event_cb(host,relative_layout,LV_EVENT_SIZE_CHANGED,e);
                relative_size(e);
            }
        }
        if(is(e,"label") && !(e->opts[0]&4)){
            lv_flex_align_t align=lv_obj_get_style_flex_track_place(e->obj,0);
            if(align==LV_FLEX_ALIGN_CENTER || align==LV_FLEX_ALIGN_END){
                e->label_align=label_align_attach(e->obj);
                if(!e->label_align)return false;
            }
        }
        if(is(e,"keyboard"))lv_keyboard_set_textarea(e->obj,tree[e->link].obj);
        if(!e->channel)continue;
        lv_obj_t *o=e->obj;
        transition_item_type_t type=is(e,"digits")?TRANSITION_VALUE:is(e,"ring")?TRANSITION_RING:TRANSITION_BAR;
        lv_color_t c=lv_obj_get_style_text_color(o,0);
        if(!transition_gl_add_item(e->view-1,type,e->channel-1,lv_obj_get_style_x(o,0),lv_obj_get_style_y(o,0),
           lv_obj_get_style_width(o,0),lv_obj_get_style_height(o,0),((uint32_t)c.red<<16)|((uint32_t)c.green<<8)|c.blue))return false;
        shapes++;
    }
    if(bottom){
        // Empty space must also deliver pointer presses for keyboard dismissal.
        if(input.kb)lv_obj_set_clickable(bottom,true);
        lv_obj_update_layout(bottom);
    }
    if(workspace)lv_obj_update_layout(lv_display_get_layer_top(display));
    if(needs_blur)hmi_backdrop_prepare(display);
    s->objects=count;s->routes=n_routes;
    printf("SCENE objects=%u static=%u routes=%u channels=%u shapes=%u\n",count,fixed,n_routes,s->channels,shapes);
    return true;
}

// Two non-addressable slots preserve refresh intent and list revision
// independently when the mailbox coalesces multiple frames.
bool scene_receive(uint32_t count){
    bool refresh=(count>>31)!=0;
    if(count&(1u<<30)){
        uint32_t rev;
        if(!word(&rev)||!rev)return false;
        incoming[n_routes+1]=(change_t){.dirty=true,.n=(int32_t)rev};
    }
    count &= 0x3fffffffu;
    if(count>n_routes)return false;
    incoming[n_routes].dirty=refresh;
    uint32_t remaining=HMI_MAX_BATCH_TEXT;
    for(unsigned i=0;i<count;i++){
        uint32_t idx,size;
        if(!word(&idx)||idx>=n_routes||!word(&size))return false;
        if(size==UINT32_MAX)continue;
        change_t *c=incoming+idx;
        op_t op=routes[idx].op;
        if(c->dirty||(op==TEXT||op==IMAGE||op==FONT)!=(size!=0))return false;
        if(size){
            if(size>4097 || size-1>remaining)return false;
            remaining-=size-1;
            c->text=malloc(size);
            if(!c->text||fread(c->text,1,size-1,stdin)!=size-1)return false;
            c->text[size-1]=0;
            if(routes[idx].field && memchr(c->text,0,size-1)){
                free(c->text);c->text=NULL;continue;
            }
        }else{
            uint32_t n;
            if(!word(&n))return false;
            c->n=(int32_t)n;
        }
        c->dirty=true;
    }
    return true;
}
void scene_publish(void){
    for(unsigned i=0;i<n_routes+2;i++)if(incoming[i].dirty){
        free(queued[i].text);
        queued[i]=incoming[i];
        incoming[i]=(change_t){0};
    }
}
void scene_swap(void){change_t *prev=active;active=queued;queued=prev;}
void scene_apply(uint32_t readings[64]){
    bool measure=false;
    for(unsigned i=0;i<n_routes;i++)if(active[i].dirty){
        if(toast_id && routes[i].el>=tree+toast_id && toast_metric(routes+i))measure=true;
        if(!apply(routes+i,active[i].n,active[i].text))fprintf(stderr,"SCENE apply error %u\n",i);
        // Only live routes reach this mailbox. Transfer the owned string so
        // reopening can recover even when a rejected write produces no echo.
        element_t *e=routes[i].el;
        if(routes[i].op==TEXT && !routes[i].item && active[i].text && e->input && is(e,"input") && !(e->input->flags&PASSWORD)){
            free(e->input->bound_text);
            e->input->bound_text=active[i].text;
        }else free(active[i].text);
        active[i]=(change_t){0};
    }
    flush_lines();
    bm_flush();
    if(measure && !lv_obj_is_hidden(tree[toast_id].obj))toast_measure();
    if(active[n_routes+1].dirty){
        list_revision=(uint32_t)active[n_routes+1].n;
        active[n_routes+1].dirty=false;
    }
    if(!roller_flush())fprintf(stderr,"roller update failed\n");
    if(active[n_routes].dirty){
        active[n_routes].dirty=false;
        if(backdrop_owner && mask_fade.value.blur && !lv_obj_is_hidden(backdrop)){
            hmi_backdrop_set(backdrop);
            lv_obj_invalidate(backdrop);
        }
    }
    memcpy(readings,last_values,sizeof(last_values));
    uint32_t now=lv_tick_get();
    if(visibility)vis_commit(visibility,now);
    static bool motion_seeded;
    if(!motion_seeded){sm_seed_transparent();motion_seeded=true;}
    if(sm_active())sm_tick(now);
    mask_sync(now);
    input_sync();
}

#if LV_USE_DRAW_NANOVG
static void prepare_text(const lv_font_t *font,const char *text,unsigned *budget){
    lv_draw_nanovg_unit_t *u=hmi_prefetch_unit();
    if(!u || !font || !text)return;
    uint32_t offset=0;
    for(unsigned j=0;j<96 && *budget && text[offset];j++,(*budget)--){
        if(lv_cache_get_free_size(u->letter_cache,NULL)<LV_NANOVG_LETTER_CACHE_CNT/8){
            *budget=0;
            break;
        }
        uint32_t ch=lv_text_encoded_next(text,&offset);
        if(ch>32)hmi_prefetch_glyph(u,font,ch);
    }
    lv_nanovg_clean_up(u);
}
#endif

/* Warm the most expensive animated layer size and a bounded set of glyphs
 * before handoff. No visibility changes, draw events, or animation ticks. */
void scene_prepare_gpu(void){
#if LV_USE_DRAW_NANOVG
    lv_draw_nanovg_unit_t *u=hmi_prefetch_unit();
    if(!visibility || !u)return;
    unsigned limit=4096;
    int w=0,h=0;
    int area=0;
    bool pair=false;
    for(unsigned i=1;i<=node_count;i++){
        element_t *e=tree+i;
        if(!e->obj)continue;
        if((e->opts[1] || e->opts[6]) && lv_obj_get_child_count(e->obj)){
            int x=lv_obj_get_style_width(e->obj,0),y=lv_obj_get_style_height(e->obj,0);
            /* Prefer a pair for overlapping transitions. Ignore unresolved
             * percentage/auto values and dimensions outside the FBO pool. */
            bool overlap=e->opts[11]>0;
            if(x>=128 && x<=1280 && y>=128 && y<=1280 &&
               (overlap!=pair ? overlap : x*y>area)){
                w=x;h=y;area=x*y;pair=overlap;
            }
        }
        if(limit && e->matrix)bm_visit_text(e->matrix,prepare_text,&limit);
        if(limit && e->caption && lv_obj_check_type(e->caption,&lv_label_class))
            prepare_text(lv_obj_get_style_text_font(e->caption,0),lv_label_get_text(e->caption),&limit);
    }
    if(w)hmi_prefetch_layers(w,h,pair);
#endif
}
