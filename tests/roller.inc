static void roller_packet(int fd,unsigned id,unsigned phase,unsigned from,unsigned to){
    uint32_t msg[350]={0};
    int n=recv(fd,msg,sizeof(msg),MSG_DONTWAIT);
    fprintf(stderr,"roller packet %d bytes id=%u phase=%u from=%u to=%u\n",n,msg[1],msg[3],msg[5],msg[6]);
    assert(n>31 && msg[0]==32 && msg[1]==id && msg[3]==phase && msg[5]==from && msg[6]==to);
    assert(recv(fd,msg,sizeof(msg),MSG_DONTWAIT)<0);
}
static void check_roller(lv_display_t *d,lv_obj_t *root,int fd){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    slider_frame(17);
    slider_advance(200);
    lv_refr_now(d);
    lv_obj_t *a=lv_obj_get_child(root,0),*b=lv_obj_get_child(root,1),*c=lv_obj_get_child(root,2);
    assert(lv_obj_check_type(a,&lv_roller_class));
    assert(lv_roller_get_option_count(a)==5 && lv_roller_get_selected(a)==1);
    assert(lv_roller_get_option_count(b)==27 && lv_roller_get_selected(b)==14);
    assert(lv_roller_get_option_count(c)==5 && lv_roller_get_selected(c)==1);
    assert(lv_obj_get_style_radius(a,LV_PART_SELECTED)==12);
    lv_indev_t *p=lv_indev_create();
    lv_indev_set_type(p,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(p,read_sample);
    lv_indev_set_mode(p,LV_INDEV_MODE_EVENT);
    slider_move(p,100,160,true);
    slider_move(p,100,160,false);
    roller_packet(fd,1,0,1,1);
    slider_move(p,100,160,true);
    slider_advance(550);
    slider_move(p,100,160,false);
    roller_packet(fd,1,1,1,1);
    slider_move(p,100,72,true);
    slider_move(p,100,72,false);
    roller_packet(fd,1,2,1,4);
    assert(lv_roller_get_selected(a)==4);
    slider_move(p,100,160,true);
    slider_move(p,170,158,true);
    slider_move(p,170,158,false);
    char buf[48];
    assert(recv(fd,buf,sizeof(buf),MSG_DONTWAIT)<0 && lv_roller_get_selected(a)==4);
    slider_move(p,540,204,true);
    slider_move(p,540,204,false);
    roller_packet(fd,3,2,1,2);
    assert(lv_roller_get_selected(c)==2);
    slider_advance(500);
    assert(lv_roller_get_selected(c)==1);
    slider_move(p,340,170,true);
    for(int y=165;y>=110;y-=5){slider_advance(12);slider_move(p,340,y,true);lv_refr_now(d);}
    slider_move(p,340,110,false);
    assert(lv_roller_get_selected(b)>14);
    uint32_t tick[4];
    assert(recv(fd,tick,sizeof(tick),MSG_DONTWAIT)==16);
    assert(tick[0]==33 && tick[1]==2 && tick[3]==15);
    roller_packet(fd,2,3,14,lv_roller_get_selected(b));
    // Native inertia continues moving the label after release. Only the
    // manually initiated throw emits ticks, never a second selection action.
    int coast=0;
    for(int frame=0;frame<17;frame++){
        slider_advance(17);lv_timer_handler();lv_refr_now(d);
        int bytes=recv(fd,tick,sizeof(tick),MSG_DONTWAIT);
        if(bytes<0)continue;
        assert(bytes==16 && tick[0]==33 && tick[1]==2);
        coast++;
    }
    assert(coast>0);
    // Cross one row per display frame in alternating directions.
    slider_move(p,340,170,true);
    for(unsigned i=0;i<60;i++){
        slider_advance(17);slider_move(p,340,(i%2)?170:126,true);lv_refr_now(d);
        assert(recv(fd,tick,sizeof(tick),MSG_DONTWAIT)==16);
        assert(tick[0]==33 && tick[1]==2);
    }
    scene_touch_cancel();
    slider_move(p,340,170,false);
    assert(recv(fd,buf,sizeof(buf),MSG_DONTWAIT)<0);
    fprintf(stderr,"roller rapid ticks 60/60, coast=%d\n",coast);
    puts("native roller OK");
}
