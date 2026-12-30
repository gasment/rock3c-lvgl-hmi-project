/* Use the production scheduler with a deterministic LVGL clock. */
#include "../linux/lvgl-hmi/resources.c"
#include <assert.h>

static uint32_t now;
static uint32_t clock_ms(void) { return now; }

int main(void) {
    lv_init();
    lv_tick_set_cb(clock_ms);
    lv_display_create(128, 128);
    lv_obj_t *parent = lv_obj_create(lv_screen_active());
    lv_obj_t *o = lv_obj_create(parent);
    const uint32_t ends[] = {100, 200, 300};
    movie_t m = {.frames = 3, .ends = ends, .loops = 1};
    asset_t asset = {.movie_bytes = 236};
    slot_t *s = slot(o);
    s->wanted.asset = &asset;
    player_t *p = &s->player;
    p->movie = &m;
    assert(movie_tick(p, o, now = 105) == 95 && p->frame == 1);
    assert(resource_control(o, 9, 0));
    assert(movie_tick(p, o, now = 500) == UINT32_MAX && p->time == 105);
    assert(resource_control(o, 13, 245));
    movie_tick(p, o, now);
    assert(p->frame == 2 && !p->playing);
    assert(resource_control(o, 8, 0));
    movie_tick(p, o, now = 555);
    assert(p->finished && !p->playing && p->frame == 2);
    assert(resource_control(o, 12, 0));
    assert(p->playing && p->time == 0);
    assert(resource_control(o, 17, 1));
    assert(resource_control(o, 10, 0));
    assert(!p->playing && p->time == 100);
    assert(resource_control(o, 11, 0));
    assert(resource_control(o, 15, 0));
    assert(resource_control(o, 16, 2000));
    assert(!resource_control(o, 16, 16001));
    lv_obj_set_hidden(parent, true);
    movie_tick(p, o, now = 580);
    lv_obj_set_hidden(parent, false);
    movie_tick(p, o, now = 1050);
    assert(p->time == 150 && p->frame == 1);
    assert(resource_control(o, 18, 2));
    lv_obj_set_hidden(parent, true);
    movie_tick(p, o, now);
    lv_obj_set_hidden(parent, false);
    movie_tick(p, o, now = 1300);
    assert(p->time == 650 && p->frame == 0);
    assert(resource_control(o, 18, 1));
    lv_obj_set_hidden(parent, true);
    movie_tick(p, o, now);
    lv_obj_set_hidden(parent, false);
    movie_tick(p, o, now = 1950);
    assert(p->time == 100 && p->frame == 1);
    assert(resource_control(o,19,0));
    assert(resource_control(o,11,0));
    assert(movie_tick(p,o,now=2950)==UINT32_MAX && p->frame==1 && p->time==100);
    assert(resource_control(o,19,1));
    assert(movie_tick(p,o,now=3000)==50 && p->frame==2);
    assert(resource_control(o,19,0));
    assert(resource_control(o,9,0));
    assert(resource_control(o,19,1));
    assert(movie_tick(p,o,now=4000)==UINT32_MAX && p->frame==2);
    // Two aliases of the same cached movie can have different viewport sizes.
    // Crossfade eligibility belongs to the slot, not the first cache user.
    asset_t aa={.movie_bytes=236},bb={.movie_bytes=236},cc={.movie_bytes=236};
    entry_t a={.movie=m,.key={.asset=&aa,.w=12,.h=12}},
            b={.movie=m,.key={.asset=&bb,.w=32,.h=32}},
            c={.movie=m,.key={.asset=&cc,.w=32,.h=32}};
    slot_t *key=resource_part_create(o,32,32,0);
    assert(resource_transition(o,key,200));
    key->wanted.asset=&aa;
    attach(key,&a);
    assert(!key->previous&&a.refs==1);
    key->painted=true;
    resources_tick(now+=60);
    key->wanted.asset=&bb;
    attach(key,&b);
    assert(key->outgoing&&key->previous==&a&&a.refs==1&&b.refs==1);
    resources_tick(now+=50);sm_tick(now);
    assert(key->player.time==50&&key->outgoing->time==110&&key->progress==64);
    assert(resource_part_control(key,19,0));
    resources_tick(now+=20);
    assert(key->player.time==50&&key->outgoing->time==110);
    assert(resource_part_control(key,19,1));
    key->wanted.asset=&aa;
    attach(key,&a);
    assert(key->player.time==110&&key->outgoing->time==50&&key->progress==192);
    key->wanted.asset=&cc;
    request(key);
    assert(key->queued&&!c.refs&&!outstanding);
    sm_tick(now+=201);
    assert(key->shown==&a&&!key->outgoing&&!key->previous&&!b.refs&&!sm_active());
    attach(key,&c);
    resource_part_hidden(key,true);
    assert(!key->outgoing&&!a.refs&&c.refs==1&&!sm_active());
    resource_part_hidden(key,false);
    key->painted=true;
    key->wanted.asset=&bb;
    attach(key,&b);
    resource_part_destroy(key);
    assert(!a.refs&&!b.refs&&!c.refs&&!sm_active());
    puts("Native playback controls, double clocks, reversal, queue and cleanup OK");
}
