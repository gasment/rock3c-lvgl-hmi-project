package main

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"time"

	"github.com/dop251/goja"
)

type lightFilter func(float64) (float64, bool, error)

func finite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func boundedJS(vm *goja.Runtime, run func() (goja.Value, error)) (goja.Value, error) {
	interrupted := make(chan struct{})
	timer := time.AfterFunc(25*time.Millisecond, func() {
		vm.Interrupt("JS 过滤器执行超时")
		close(interrupted)
	})
	defer func() {
		if !timer.Stop() {
			<-interrupted
		}
		vm.ClearInterrupt()
	}()
	return run()
}

func jsLightFilter(source string) (lightFilter, error) {
	program, err := goja.Compile("light-filter", "(function(x) {\n"+source+"\n})", true)
	if err != nil {
		return nil, err
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	function, err := boundedJS(vm, func() (goja.Value, error) { return vm.RunProgram(program) })
	if err != nil {
		return nil, err
	}
	call, ok := goja.AssertFunction(function)
	if !ok {
		return nil, errors.New("需要可执行的过滤代码")
	}
	return func(x float64) (float64, bool, error) {
		result, err := boundedJS(vm, func() (goja.Value, error) {
			return call(goja.Undefined(), vm.ToValue(x))
		})
		if err != nil {
			return 0, false, fmt.Errorf("JS 过滤器执行失败：%w", err)
		}
		if goja.IsNull(result) || goja.IsUndefined(result) {
			return 0, false, nil
		}
		if kind := result.ExportType(); kind != reflect.TypeFor[int64]() && kind != reflect.TypeFor[float64]() {
			return 0, false, errors.New("JS 过滤器须返回数值或 null")
		}
		return result.ToFloat(), true, nil
	}, nil
}
