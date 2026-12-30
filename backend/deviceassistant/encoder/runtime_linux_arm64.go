//go:build cgo

package encoder

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// Linux ARM64 RKNN 2.3 ABI. Resolve the BSP runtime at use, not gateway start.
typedef struct {
    uint32_t index;
    void *buf;
    uint32_t size;
    uint8_t pass;
    int type, fmt;
} bge_input;
typedef struct {
    uint8_t want_float, preallocated;
    uint32_t index;
    void *buf;
    uint32_t size;
} bge_output;
typedef struct {
    uint64_t frame_id;
    int32_t non_block, timeout_ms, fence_fd;
} bge_run;
_Static_assert(sizeof(bge_input)==32 && sizeof(bge_output)==24 && sizeof(bge_run)==24, "RKNN ABI");

typedef struct {
    void *lib;
    uint64_t context;
    int (*init)(uint64_t*, void*, uint32_t, uint32_t, void*);
    int (*destroy)(uint64_t);
    int (*inputs_set)(uint64_t, uint32_t, bge_input*);
    int (*run)(uint64_t, bge_run*);
    int (*outputs_get)(uint64_t, uint32_t, bge_output*, void*);
    int (*outputs_release)(uint64_t, uint32_t, bge_output*);
} bge_model;

static void bge_close(bge_model *m) {
    if(m->context) m->destroy(m->context);
    if(m->lib) dlclose(m->lib);
    free(m);
}

static int bge_open(char *model, bge_model **out) {
    bge_model *m = calloc(1,sizeof(*m));
    if (!m) return -101;
    m->lib=dlopen("/lib/aarch64-linux-gnu/librknnrt.so", RTLD_NOW|RTLD_LOCAL);
    if (!m->lib) {free(m); return -102;}
#define LOAD(name) if(!(m->name=dlsym(m->lib, "rknn_" #name))){bge_close(m);return -103;}
    LOAD(init)
    LOAD(destroy)
    LOAD(inputs_set)
    LOAD(run)
    LOAD(outputs_get)
    LOAD(outputs_release)
#undef LOAD
    uint64_t ctx=0;
    // A zero byte count asks the loader to read the model from this path.
    int rc=m->init(&ctx,model,0,0,NULL);
    if(rc!=0){bge_close(m);return rc;}
    m->context=ctx;
    *out=m;
    return 0;
}

static int bge_infer(bge_model *m, float *x, float *mask, float *cls) {
    // Exact FP32 formats used in the reference probe. Outputs are owned by
    // RKNN until release. The synchronous call does not retain Go pointers.
    bge_input inputs[2]={
        {.index=0,.buf=x,.size=32*512*sizeof(float),.type=0,.fmt=0},
        {.index=1,.buf=mask,.size=32*sizeof(float),.type=0,.fmt=1}
    };
    bge_run opts={.timeout_ms=500,.fence_fd=-1};
    bge_output out={.want_float=1};
    int rc=m->inputs_set(m->context,2,inputs);
    if(rc==0) rc=m->run(m->context,&opts);
    if(rc==0) rc=m->outputs_get(m->context,1,&out,NULL);
    if(rc!=0) return rc;
    if(!out.buf || out.size!=512*sizeof(float)) rc=-104;
    else memcpy(cls,out.buf,out.size);
    int done=m->outputs_release(m->context,1,&out);
    return rc==0 ? done : rc;
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

type native struct{ ptr *C.bge_model }

func openNative(file string) (model, error) {
	path := C.CString(file)
	defer C.free(unsafe.Pointer(path))
	m := new(native)
	if rc := C.bge_open(path, &m.ptr); rc != 0 {
		return nil, fmt.Errorf("RKNN 中文编码器初始化失败 (%d)", rc)
	}
	return m, nil
}

func (m *native) run(x *[length][Dimension]float32, mask *[length]float32, out *[Dimension]float32) error {
	if rc := C.bge_infer(m.ptr, (*C.float)(unsafe.Pointer(x)), (*C.float)(unsafe.Pointer(mask)), (*C.float)(unsafe.Pointer(out))); rc != 0 {
		return fmt.Errorf("RKNN 中文编码失败 (%d)", rc)
	}
	return nil
}
func (m *native) close() { C.bge_close(m.ptr) }
