#pragma once
static void draw_markers(NVGcontext *vg,float x,float y)
{
    NVGcolor paper=room.night?nvgRGBA(233,239,251,245):nvgRGBA(255,255,255,245);
    nvgSave(vg);
    nvgTranslate(vg,x,y);
    for(unsigned i=0;i<room.nspots;i++){
        const m3_hotspot *s=room.spots+i;
        if(s->x<0)continue;
        const m3_device *d=room.devices+s->device;
        unsigned col=marker_tint(d,room.night);
        nvgStrokeWidth(vg,1.7f);nvgStrokeColor(vg,paper);
        nvgBeginPath(vg);
        nvgMoveTo(vg,s->ax,s->ay);
        nvgLineTo(vg,s->x,s->y);
        nvgStroke(vg);
        nvgBeginPath(vg);
        nvgCircle(vg,s->ax,s->ay,2.5f);
        nvgFillColor(vg,paper);nvgFill(vg);
        nvgSave(vg);
        nvgTranslate(vg,s->x,s->y);
        nvgBeginPath(vg);
        nvgCircle(vg,0,1,21);
        nvgFillColor(vg,nvgRGBA(12,27,50,40));nvgFill(vg);
        nvgBeginPath(vg);nvgCircle(vg,0,0,18);
        nvgFillColor(vg,nvgRGBA(col>>16,col>>8,col,246));nvgFill(vg);nvgStroke(vg);
        if(room.night && d->state)nvgStrokeColor(vg,nvgRGBA(50,78,112,255));
        nvgStrokeWidth(vg,2);
        nvgLineCap(vg,NVG_ROUND);
        nvgBeginPath(vg);
        if(d->info.flows){
            nvgMoveTo(vg,-8,-3);nvgLineTo(vg,2,-3);
            nvgBezierTo(vg,7,-3,6,-10,1,-7);
            nvgMoveTo(vg,-9,1);nvgLineTo(vg,7,1);
            nvgMoveTo(vg,-6,5);nvgLineTo(vg,1,5);
            nvgBezierTo(vg,5,5,4,11,0,9);
        }else{
            nvgCircle(vg,0,-3,6);
            nvgMoveTo(vg,-3,6);nvgLineTo(vg,3,6);
            nvgMoveTo(vg,-1,9);nvgLineTo(vg,1,9);
        }
        nvgStroke(vg);
        nvgRestore(vg);
    }
    nvgRestore(vg);
}
