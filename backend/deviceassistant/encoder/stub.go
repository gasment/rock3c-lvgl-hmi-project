//go:build !linux || !arm64 || !cgo

package encoder

import "errors"

func openNative(string) (model, error) {
	return nil, errors.New("语义推理需要 Linux ARM64 与 RKNN 运行库")
}
