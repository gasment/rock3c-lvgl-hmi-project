/* Standalone: cc -std=c11 -Wall -Wextra -Werror test_camera.c -lm */
#include "camera.h"
#include <assert.h>

int main(void)
{
    m3_orbit_t pose;
    assert(!m3_custom_view(-18001,1700,&pose));
    assert(!m3_custom_view(18001,1700,&pose));
    assert(!m3_custom_view(0,1699,&pose));
    assert(!m3_custom_view(0,9001,&pose));
    assert(m3_custom_view(-18000,1700,&pose));
    assert(m3_custom_view(18000,9000,&pose));
    assert(m3_custom_view(-17025,3750,&pose));
    assert(pose.yaw==-170.25f && pose.pitch==37.5f);
    m3_camera_motion m={.home=pose,.delay=500,.reset_ms=600,.reset_ease=3};
    const m3_orbit_t target={170.25f,62.5f};
    m3_target(&m,&pose,target,0,0,0);
    assert(m3_same_view(pose,target) && !m.waiting && !m.moving);
    m.automatic=true;
    uint32_t begin=UINT32_MAX-123;
    m3_arm(&m,pose,begin);
    assert(m3_wait(&m,&pose,begin+499)==1);
    assert(m3_wait(&m,&pose,begin+500)==0 && m.moving && !m.waiting);
    m3_advance(&m,&pose,begin+800);
    assert(pose.yaw==180 && pose.pitch==50);
    m3_advance(&m,&pose,begin+950);
    assert(pose.yaw>-180 && pose.yaw<-170.25f);
    m3_advance(&m,&pose,begin+1100);
    assert(m3_same_view(pose,m.home) && !m.moving && !m.waiting);
    const float factors[]={.25f,.0625f,.4375f,.15625f};
    for(unsigned i=0;i<4;i++){
        pose=m.home;
        m3_target(&m,&pose,target,400,i,begin);
        m3_advance(&m,&pose,begin+100);
        assert(pose.yaw==m.home.yaw-19.5f*factors[i]);
        assert(pose.pitch==m.home.pitch+25*factors[i]);
        m3_stop(&m);
        m3_orbit_t stopped=pose;
        m3_advance(&m,&pose,begin+400);
        assert(m3_same_view(pose,stopped) && !m.waiting && !m.moving);
    }
    m3_target(&m,&pose,target,400,2,0);
    m3_advance(&m,&pose,400);
    assert(m.waiting && m.start==400 && !m.moving);
    m.reset_ms=0;
    assert(m3_wait(&m,&pose,899)==1);
    assert(m3_wait(&m,&pose,900)==0 && m3_same_view(pose,m.home));
    assert(m3_wait(&m,&pose,900)==UINT32_MAX);
    assert(m3_same_view((m3_orbit_t){180,90},(m3_orbit_t){-180,90}));
    return 0;
}
