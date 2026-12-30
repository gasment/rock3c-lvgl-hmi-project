//go:build !linux || !arm64 || !cgo

package npu

import "errors"

const compiled = false

func openModel() (predictor, error) {
	return nil, errors.New("当前程序未编入 RK3566 推理支持")
}
