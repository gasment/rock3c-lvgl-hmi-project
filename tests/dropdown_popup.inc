static void check_dropdown_popup(lv_display_t *d,lv_obj_t *top,int fd){
    lv_display_set_color_format(d,LV_COLOR_FORMAT_XRGB8888);
    lv_display_set_buffers(d,pixels,NULL,sizeof(pixels),LV_DISPLAY_RENDER_MODE_DIRECT);
    lv_display_set_flush_cb(d,matrix_flush);
    password_route(fd,4);
    slider_advance(400);
    lv_refr_now(d);
    lv_obj_t *dialog=lv_obj_get_child(top,-1),*box=lv_obj_get_child(dialog,0);
    assert(lv_obj_check_type(box,&lv_dropdown_class));
    lv_indev_t *p=lv_indev_create();
    lv_indev_set_type(p,LV_INDEV_TYPE_POINTER);
    lv_indev_set_read_cb(p,read_sample);
    lv_indev_set_mode(p,LV_INDEV_MODE_EVENT);
    lv_area_t a,rect,modal;
    lv_obj_get_coords(box,&a);
    lv_obj_get_coords(dialog,&modal);
    lv_obj_t *list=lv_dropdown_get_list(box);
    for(int i=0;i<2;i++){
        dropdown_click(p,a.x1+60,a.y1+24);
        slider_advance(260);
        lv_refr_now(d);
        assert(lv_dropdown_is_open(box) && !lv_obj_is_hidden(list));
        lv_obj_get_coords(list,&rect);
        assert(rect.y2>modal.y2);
        dropdown_click(p,100,100);
        slider_advance(200);
        assert(lv_dropdown_is_open(box) && !lv_obj_is_hidden(dialog));
        if(!i){
            dropdown_click(p,rect.x1+60,rect.y1+118);
            dropdown_packet(fd,2,2,UINT32_MAX,2);
            slider_advance(200);
            assert(!lv_dropdown_is_open(box) && lv_dropdown_get_selected(box)==2);
        }
    }
    password_route(fd,5);
    slider_advance(400);
    lv_refr_now(d);
    assert(lv_obj_is_hidden(list) && lv_obj_is_hidden(dialog));
    lv_indev_delete(p);
    puts("native dropdown popup overflow, placeholder, visibility and cleanup OK");
}
