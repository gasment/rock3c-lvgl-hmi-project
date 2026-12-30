// The normal control map remains the only drawing and gesture state. Keep
// authoritative readings separately, only for matrices opting into prediction.
static void show_check(matrix_t *m,unsigned slot,unsigned value){
    bool group=m->sync->single;
    for(unsigned i=group?0:slot;i<(group?m->count:slot+1);i++){
        bool on=group ? value==i+1 : value!=0;
        if(on)m->ctrl[i]|=CTRL(CHECKED);
        else m->ctrl[i]&=~CTRL(CHECKED);
        if(on)m->last_checked=i+1;
    }
    m->controls=true;
    mark(m);
}

static void start_check(matrix_t *m,unsigned i){
    check_sync_t *s=m->sync;
    unsigned slot=s->single?0:i;
    check_slot_t *p=s->slots+slot;
    // Tapping the confirmed selection again may just open a details popup.
    if(s->single && !p->waiting && p->confirmed==i+1)return;
    if(!p->waiting){
        if(!s->waiting++){
            s->next=waiting_checks;
            waiting_checks=m;
        }
        p->waiting=true;
    }
    // Even when returning to the original value, a previous request may
    // still be in flight. Only a subsequent report can acknowledge this tap.
    p->desired=s->single?i+1:!(m->ctrl[i]&CTRL(CHECKED));
    p->deadline=lv_tick_get()+s->timeout;
    show_check(m,slot,p->desired);
}

static void finish_check(matrix_t *m,check_slot_t *p){
    p->waiting=false;
    if(!--m->sync->waiting)unlink_checks(m);
}

static bool check_feedback(matrix_t *m,unsigned slot,unsigned value){
    check_slot_t *p=m->sync->slots+slot;
    p->confirmed=value;
    if(!p->waiting)return true;
    if(value==p->desired)finish_check(m,p);
    // The target is already visible. Don't restart the checked transition.
    return false;
}

static void cancel_checks(matrix_t *m,unsigned i){
    check_sync_t *s=m->sync;
    if(!s || !s->waiting)return;
    for(unsigned j=0;j<s->count;j++){
        check_slot_t *p=s->slots+j;
        if(!p->waiting || (i!=NONE && (s->single?p->desired!=i+1:j!=i)))continue;
        finish_check(m,p);
        show_check(m,j,p->confirmed);
    }
}

// Share the scene deadline with inputs. Idle matrices never enter this list.
uint32_t bm_poll(uint32_t now,uint32_t wait){
    bool changed=false;
    for(matrix_t *m=waiting_checks,*next;m;m=next){
        check_sync_t *s=m->sync;
        next=s->next;
        for(unsigned j=0;j<s->count;j++){
            check_slot_t *p=s->slots+j;
            if(!p->waiting)continue;
            int32_t left=(int32_t)(p->deadline-now);
            if(left>0){
                if((uint32_t)left<wait)wait=(uint32_t)left;
                continue;
            }
            finish_check(m,p);
            if(p->desired!=p->confirmed){
                show_check(m,j,p->confirmed);
                changed=true;
            }
        }
    }
    if(changed)bm_flush();
    return wait;
}
