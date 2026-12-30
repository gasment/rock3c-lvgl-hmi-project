//go:build pin_openssl && cgo

package main

/*
#cgo LDFLAGS: -lcrypto
#include <openssl/evp.h>
*/
import "C"

import (
	"errors"
	"unsafe"
)

// The library consumes the slices synchronously. The memory ceiling leaves
// space above the 32 MiB working set for OpenSSL's auxiliary buffers.
func pinScrypt(input, salt []byte) ([]byte, error) {
	out := make([]byte, pinBytes)
	if C.EVP_PBE_scrypt(
		(*C.char)(unsafe.Pointer(unsafe.SliceData(input))), C.size_t(len(input)),
		(*C.uchar)(unsafe.Pointer(unsafe.SliceData(salt))), C.size_t(len(salt)),
		pinN, pinR, pinP, 64<<20,
		(*C.uchar)(unsafe.Pointer(unsafe.SliceData(out))), pinBytes,
	) != 1 {
		clear(out)
		return nil, errors.New("PIN scrypt failed")
	}
	return out, nil
}
