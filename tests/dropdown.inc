static void dropdown_click(lv_indev_t *p, int x, int y){
    slider_move(p,x,y,true);
    slider_advance(30);
    slider_move(p,x,y,false);
    slider_advance(20);
}
static void dropdown_packet(int fd,unsigned id,unsigned phase,unsigned from,unsigned to){
    uint32_t msg[350]={0};
    int n=recv(fd,msg,sizeof(msg),MSG_DONTWAIT);
    fprintf(stderr,"dropdown packet %d bytes id=%u phase=%u from=%u to=%u\n",n,msg[1],msg[3],msg[5],msg[6]);
    assert(n>=31 && msg[0]==32 && msg[1]==id && msg[3]==phase && msg[5]==from && msg[6]==to);
}
static void check_dropdown(lv_display_t *d,lv_obj_t *root,int fd,unsigned routes){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    slider_frame(routes);
    slider_advance(200);
    lv_refr_now(d);
    lv_obj_t *a=lv_obj_get_child(root,0),*b=lv_obj_get_child(root,1),*c=lv_obj_get_child(root,2);
    assert(lv_obj_check_type(a,&lv_dropdown_class));
    assert(lv_dropdown_get_option_count(a)==5 && lv_dropdown_get_selected(a)==0);
    assert(lv_dropdown_get_option_count(b)==27 && lv_dropdown_get_selected(b)==0);
    assert(lv_dropdown_get_option_count(c)==3 && lv_dropdown_get_selected(c)==0);
    lv_indev_t *p=lv_indev_create();
    lv_indev_set_type(p,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(p,read_sample);
    lv_indev_set_mode(p,LV_INDEV_MODE_EVENT);
    dropdown_click(p,110,70);
    lv_refr_now(d);
    dropdown_packet(fd,1,4,0,0);
    assert(lv_dropdown_is_open(a));
    lv_area_t rect;
    lv_obj_get_coords(lv_dropdown_get_list(a),&rect);
    assert(rect.y1==104 && lv_area_get_width(&rect)==220 && lv_area_get_height(&rect)>=176);
    dropdown_click(p,110,rect.y1+66);
    dropdown_packet(fd,1,2,0,1);
    dropdown_packet(fd,1,6,1,1);
    assert(!lv_dropdown_is_open(a) && lv_dropdown_get_selected(a)==1);
    dropdown_click(p,110,70);
    dropdown_packet(fd,1,4,1,1);
    lv_refr_now(d);
    // Outside click must not open the second dropdown underneath the shield.
    dropdown_click(p,360,720);
    dropdown_packet(fd,1,7,1,1);
    assert(!lv_dropdown_is_open(a) && !lv_dropdown_is_open(b));
    dropdown_click(p,360,720);
    dropdown_packet(fd,2,4,0,0);
    lv_refr_now(d);
    lv_obj_t *list=lv_dropdown_get_list(b);
    lv_obj_get_coords(list,&rect);
    assert(rect.y2<690 && rect.y1>=0);
    dropdown_click(p,360,rect.y1+66);
    dropdown_packet(fd,2,2,0,1);
    assert(lv_dropdown_is_open(b) && lv_dropdown_get_selected(b)==1);
    slider_move(p,360,rect.y2-20,true);
    for(int i=1;i<=12;i++){
        slider_advance(12);
        slider_move(p,360,rect.y2-20-i*8,true);
        lv_refr_now(d);
    }
    slider_move(p,360,rect.y2-116,false);
    assert(lv_obj_get_scroll_y(list)>0 && lv_dropdown_is_open(b));
    // Automatic dismissal is emitted while handling the disable command.
    uint32_t req[]={25,2,77,0},ack[4];
    assert(send(fd,req,sizeof(req),0)==16);
    scene_action_tick(lv_tick_get(),NULL);
    dropdown_packet(fd,2,8,1,1);
    assert(recv(fd,ack,sizeof(ack),MSG_DONTWAIT)==16);
    assert(ack[0]==7 && ack[1]==2 && ack[2]==77 && ack[3]==1);
    slider_advance(200);
    assert(!lv_dropdown_is_open(b));
    dropdown_click(p,360,720);
    assert(!lv_dropdown_is_open(b));
    dropdown_click(p,640,70);
    dropdown_packet(fd,3,4,0,0);
    lv_refr_now(d);
    lv_obj_get_coords(lv_dropdown_get_list(c),&rect);
    dropdown_click(p,640,rect.y1+66);
    dropdown_packet(fd,3,2,0,1);
    dropdown_packet(fd,3,6,1,1);
    assert(lv_dropdown_get_selected(c)==1);
    slider_advance(500);
    assert(lv_dropdown_get_selected(c)==0);
    slider_frame(routes);
    slider_advance(80);
    assert(lv_dropdown_get_option_count(c)==2 && lv_dropdown_get_selected(c)==1);
    dropdown_click(p,640,70);
    dropdown_packet(fd,3,4,1,1);
    slider_frame(routes);
    slider_advance(200);
    assert(!lv_dropdown_is_open(c));
    dropdown_packet(fd,3,8,UINT32_MAX,UINT32_MAX);
    assert(lv_dropdown_get_option_count(c)==0 && !strcmp(lv_dropdown_get_text(c),"Empty"));
    dropdown_click(p,640,70);
    assert(!lv_dropdown_is_open(c));
    lv_indev_delete(p);
    lv_obj_clean(root);
    puts("native dropdown selection, outside, scrolling, disabled, dynamic and rollback OK");
}
