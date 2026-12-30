//go:build js && wasm

package main

import (
	"encoding/json"
	"fmt"
	"github.com/dop251/goja"
	"maps"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"slices"
	"strings"
	"time"
)

// Only copy entities that the template reads, even for a large HA snapshot.
type actionStates struct {
	vm    *goja.Runtime
	cache map[string]goja.Value
}

func (a *actionStates) Get(k string) goja.Value {
	if v, ok := a.cache[k]; ok {
		return v
	}
	e, ok := live.snap.States[k]
	if !ok {
		return nil
	}
	var data object
	raw, err := json.Marshal(e)
	if err != nil {
		panic(a.vm.NewGoError(err))
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		panic(a.vm.NewGoError(err))
	}
	v := a.vm.ToValue(data)
	a.cache[k] = v
	return v
}
func (a *actionStates) Has(k string) bool           { _, ok := live.snap.States[k]; return ok }
func (a *actionStates) Keys() []string              { return slices.Sorted(maps.Keys(live.snap.States)) }
func (a *actionStates) Set(string, goja.Value) bool { return false }
func (a *actionStates) Delete(string) bool          { return false }

// Each action gets a disposable realm. Imported templates have no DOM,
// credentials, network or syscall/js bindings. Never expose live Go maps.
func evaluate(q request) (object, error) {
	if live.engine == nil {
		return nil, fmt.Errorf("预览会话已过期")
	}
	vm := goja.New()
	vm.SetMaxCallStackSize(128)
	helpers, err := binding.NewEntityHelpers(vm, goja.Undefined())
	if err != nil {
		return nil, err
	}
	table := &actionStates{vm, map[string]goja.Value{}}
	data := object{"states": vm.NewDynamicObject(table), "theme": maps.Clone(live.snap.Theme), "variables": q.Variables, "trigger": q.Trigger}
	for k, v := range data {
		if err = vm.Set(k, v); err != nil {
			return nil, err
		}
	}
	entity := goja.Undefined()
	if e := table.Get(q.Entity); e != nil {
		entity = e
	}
	vm.Set("entity", entity)
	vm.Set("variable", q.Trigger["to"])
	vm.Set("helpers", helpers)
	vm.Set("hass", object{"states": data["states"]})
	actions := []any{}
	writes := map[string]string{}
	read := func(name string, fallback goja.Value) goja.Value {
		if v, ok := writes[name]; ok {
			return vm.ToValue(v)
		}
		if v, ok := live.snap.CSS[name]; ok {
			return vm.ToValue(v)
		}
		if fallback == nil {
			return goja.Undefined()
		}
		return fallback
	}
	write := func(name string, v goja.Value) goja.Value {
		if !q.Effects || !strings.HasPrefix(name, "--") || len(writes) >= 64 {
			panic(vm.NewTypeError("此处不可写 CSS 变量"))
		}
		writes[name] = v.String()
		return v
	}
	for k, v := range (object{
		"available": func(id string) bool { return live.snap.States[id].Available },
		"css":       func(s string) string { v, _ := csslv.Resolve(s, live.snap.CSS, nil); return v },
		"cssVar":    read, "setCssVar": write,
		"setCssGroup": func(group, value string) goja.Value {
			key, e := live.program.GroupVariable(group, value)
			if e != nil {
				panic(vm.NewTypeError(e.Error()))
			}
			return write(key, vm.ToValue(value))
		},
		"runAction": func(v goja.Value) {
			if !q.Effects || len(actions) >= 64 {
				panic(vm.NewTypeError("此处不可执行子动作"))
			}
			actions = append(actions, v.Export())
		},
	}) {
		helpers.Set(k, v)
		vm.Set(k, v)
	}
	src := strings.TrimSpace(q.Source)
	if strings.HasPrefix(src, "[[[") && strings.HasSuffix(src, "]]]") {
		src = src[3 : len(src)-3]
	}
	timer := time.AfterFunc(100*time.Millisecond, func() { vm.Interrupt("timeout") })
	defer timer.Stop()
	v, err := vm.RunString("(function(){\n" + src + "\n})()")
	if err != nil {
		return nil, err
	}
	return object{"value": v.Export(), "writes": writes, "actions": actions, "variables": data["variables"]}, nil
}
