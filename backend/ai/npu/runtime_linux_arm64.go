//go:build cgo

package npu

/*
#cgo LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// ARM64 subset of RKNN 2.3 rknn_api.h. No link-time dependency on the BSP.
typedef struct {
    uint32_t index;
    void *buf;
    uint32_t size;
    uint8_t pass;
    int type, fmt;
} rk_input;
typedef struct {
    uint8_t want_float, preallocated;
    uint32_t index;
    void *buf;
    uint32_t size;
} rk_output;
typedef struct {
    uint64_t frame_id;
    int32_t non_block, timeout_ms, fence_fd;
} rk_run;
_Static_assert(sizeof(rk_input)==32 && sizeof(rk_output)==24 && sizeof(rk_run)==24, "RKNN ABI");

typedef struct {
    void *lib;
    uint64_t context;
    int (*init)(uint64_t*, void*, uint32_t, uint32_t, void*);
    int (*destroy)(uint64_t);
    int (*inputs_set)(uint64_t, uint32_t, rk_input*);
    int (*run)(uint64_t, rk_run*);
    int (*outputs_get)(uint64_t, uint32_t, rk_output*, void*);
    int (*outputs_release)(uint64_t, uint32_t, rk_output*);
} rknn_model;

static void model_close(rknn_model *m) {
    if(m->context) m->destroy(m->context);
    if(m->lib) dlclose(m->lib);
    free(m);
}

static int model_open(const char *path, void *model, uint32_t bytes, rknn_model **out) {
    rknn_model *m = calloc(1,sizeof(*m));
    if (!m) return -101;
    m->lib=dlopen(path, RTLD_NOW|RTLD_LOCAL);
    if (!m->lib) {free(m); return -102;}
#define LOAD(name) if(!(m->name=dlsym(m->lib, "rknn_" #name))){model_close(m);return -103;}
    LOAD(init)
    LOAD(destroy)
    LOAD(inputs_set)
    LOAD(run)
    LOAD(outputs_get)
    LOAD(outputs_release)
#undef LOAD
    uint64_t ctx=0;
    int rc=m->init(&ctx,model,bytes,0,NULL);
    if(rc!=0){model_close(m);return rc;}
    m->context=ctx;
    *out=m;
    return 0;
}

static int model_predict(rknn_model *m, float *x, float *y) {
    // Float32 NHWC 1x8x24x1. No Go memory remains in the runtime after return.
    rk_input in={.buf=x,.size=8*24*sizeof(float),.type=0,.fmt=1};
    rk_run opts={.timeout_ms=250,.fence_fd=-1};
    rk_output out={.want_float=1};
    int rc=m->inputs_set(m->context,1,&in);
    if(rc==0) rc=m->run(m->context,&opts);
    if(rc==0) rc=m->outputs_get(m->context,1,&out,NULL);
    if(rc!=0) return rc;
    if(!out.buf || out.size!=8*8*sizeof(float)) rc=-104;
    else memcpy(y,out.buf,out.size);
    int done=m->outputs_release(m->context,1,&out);
    return rc==0 ? done : rc;
}
*/
import "C"

import (
	_ "embed"
	"errors"
	"fmt"
	"unsafe"
)

const compiled = true

//go:embed forecast.rknn
var graph []byte

type native struct{ ptr *C.rknn_model }

func openModel() (predictor, error) {
	if status := Detect(); !status.Available {
		return nil, errors.New(status.Detail)
	}
	path := C.CString(library)
	defer C.free(unsafe.Pointer(path))
	raw := C.CBytes(graph)
	defer C.free(raw)
	m := new(native)
	if rc := C.model_open(path, raw, C.uint32_t(len(graph)), &m.ptr); rc != 0 {
		return nil, fmt.Errorf("RKNN 初始化失败 (%d)", rc)
	}
	return m, nil
}
func (m *native) predict(x *inputBatch, y *outputBatch) error {
	if rc := C.model_predict(m.ptr, (*C.float)(unsafe.Pointer(x)), (*C.float)(unsafe.Pointer(y))); rc != 0 {
		return fmt.Errorf("RKNN 预测失败 (%d)", rc)
	}
	return nil
}
func (m *native) close() { C.model_close(m.ptr) }
