/* Single-threaded diagnostic, explicitly enabled for one short capture.
 * No raw coordinates, widget names, text or action data. Defer formatting
 * until after the drag. The DRM callback may consume the *previous* frame
 * during the next swap, so snapshot only on successful submission. */
typedef struct {
    uint64_t time_us, source_us;
    unsigned drag, seq, draws, kind;
    float yaw, pitch;
} touch_record_t;

enum { TOUCH_TRACE_CAP = 16384, TRACE_FLIP = TS_CANCEL + 1 };
static struct {
    touch_record_t *records, pending;
    unsigned count, id, drag, submits, unscheduled;
    uint64_t source_us, stop_us, flush_us;
    FILE *out;
} trace_touch;

static void timing_open(void)
{
    const char *path=getenv("HMI_TOUCH_TIMING_CSV");
    if(!path || !*path)return;
    int fd=open(path,O_CLOEXEC|O_CREAT|O_EXCL|O_WRONLY|O_NOFOLLOW,0600);
    if(fd<0){perror("touch timing");return;}
    trace_touch.out=fdopen(fd,"w");
    if(!trace_touch.out){close(fd);return;}
    trace_touch.records=calloc(TOUCH_TRACE_CAP,sizeof(touch_record_t));
    if(!trace_touch.records){fclose(trace_touch.out);trace_touch.out=NULL;return;}
    fputs("kind,drag,t_us,source_us,seq,yaw,pitch,draws\n",trace_touch.out);
    fflush(trace_touch.out);
}

static void timing_input(touch_frame_t kind,uint64_t now,uint64_t source)
{
    if(!trace_touch.out || trace_touch.count==TOUCH_TRACE_CAP)return;
    if(kind==TS_BEGIN){
        trace_touch.drag=++trace_touch.id;
        if(!trace_touch.stop_us)trace_touch.stop_us=now+60000000;
    }
    if(!trace_touch.drag)return;
    trace_touch.records[trace_touch.count++]=(touch_record_t){
        .time_us=now,.source_us=source,.drag=trace_touch.drag,.kind=kind};
    trace_touch.source_us=source;
    trace_touch.flush_us=0;
    if(kind==TS_END || kind==TS_CANCEL){
        trace_touch.drag=0;
        trace_touch.source_us=0;
        trace_touch.flush_us=now+500000;
    }
}

static void timing_submit(void)
{
    if(!trace_touch.out || !trace_touch.stop_us)return;
    trace_touch.submits++;
    if(!in_measured_refresh)trace_touch.unscheduled++;
    touch_record_t *p=&trace_touch.pending;
    *p=(touch_record_t){.kind=TRACE_FLIP,.drag=trace_touch.drag,.source_us=trace_touch.source_us};
    if(p->drag)scene_touch_pose(&p->yaw,&p->pitch,&p->draws);
}

static void timing_flip(unsigned seq,uint64_t us)
{
    if(!trace_touch.pending.kind || trace_touch.count==TOUCH_TRACE_CAP)return;
    trace_touch.pending.time_us=us;
    trace_touch.pending.seq=seq;
    trace_touch.records[trace_touch.count++]=trace_touch.pending;
    trace_touch.pending.kind=0;
}

static void timing_flush(uint64_t now,bool closing)
{
    FILE *out=trace_touch.out;
    if(!out)return;
    bool done=closing || (trace_touch.stop_us && now>=trace_touch.stop_us) ||
              trace_touch.count==TOUCH_TRACE_CAP;
    if(!done && (!trace_touch.flush_us || now<trace_touch.flush_us))return;
    static const char *const names[]={"","begin","move","end","cancel","flip"};
    for(unsigned i=0;i<trace_touch.count;i++){
        const touch_record_t *p=trace_touch.records+i;
        fprintf(out,"%s,%u,%"PRIu64",%"PRIu64",%u,",names[p->kind],p->drag,p->time_us,p->source_us,p->seq);
        if(p->draws)fprintf(out,"%.6f,%.6f,%u\n",p->yaw,p->pitch,p->draws);
        else fputs(",,0\n",out);
    }
    if(fflush(out) || ferror(out)){perror("touch timing write");done=true;}
    trace_touch.flush_us=0;
    trace_touch.count=0;
    if(done){
        fprintf(stderr,"TOUCH_PRESENT submits=%u unscheduled=%u\n",
                trace_touch.submits,trace_touch.unscheduled);
        fclose(out);
        free(trace_touch.records);
        trace_touch.records=NULL;
        trace_touch.out=NULL;
        trace_touch.pending.kind=0;
    }
}
