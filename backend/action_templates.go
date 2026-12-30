package main

import (
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/dop251/goja"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
)

// One VM per list, created only when a step needs JS. Copy the snapshots
// across the VM boundary so user code cannot mutate gateway or rule data.
func (x *actionExecution) setupJS() error {
	if x.snapshotReady {
		return nil
	}
	if x.vm == nil {
		vm := goja.New()
		x.vm = vm
		vm.SetMaxCallStackSize(128)
		helpers, err := binding.NewEntityHelpers(vm, goja.Undefined())
		if err != nil {
			return err
		}
		x.entityHelpers = helpers
		variables := object{}
		if x.p.Variables != nil {
			variables = x.p.Variables
		}
		config, err := json.Marshal(object{"variables": variables, "trigger": x.trigger})
		if err != nil {
			return err
		}
		var copy object
		if err = json.Unmarshal(config, &copy); err != nil {
			return err
		}
		_ = vm.Set("variables", copy["variables"])
		_ = vm.Set("trigger", copy["trigger"])
		if x.p.Variable != "" {
			_ = vm.Set("variable", automationObject(copy["trigger"])["to"])
		} else {
			_ = vm.Set("variable", goja.Undefined())
		}
	}
	vm := x.vm
	o := x.checking
	if o == nil {
		o = x.observe(x.reads)
	}
	snapshot, styles, overrides := o.snapshot, o.styles, o.overrides
	states := &actionStates{vm: vm, source: snapshot.States, remote: o.remote, watch: x.checking}
	if err := vm.Set("theme", maps.Clone(snapshot.Theme)); err != nil {
		return err
	}
	if err := vm.Set("states", vm.NewDynamicObject(states)); err != nil {
		return err
	}
	e, err := states.load(x.p.Entity)
	if err != nil {
		return err
	}
	if e == nil {
		e = goja.Undefined()
	}
	if err = vm.Set("entity", e); err != nil {
		return err
	}
	x.writes = map[string]*string{}
	read := func(name string, fallback goja.Value) goja.Value {
		if x.checking != nil {
			x.checking.css[name] = true
		}
		if v, ok := x.writes[name]; ok {
			return vm.ToValue(*v)
		}
		if v, ok := snapshot.CSS[name]; ok {
			return vm.ToValue(v)
		}
		if fallback == nil {
			return goja.Undefined()
		}
		return fallback
	}
	write := func(name string, value goja.Value) goja.Value {
		if x.checking != nil {
			panic(vm.NewTypeError("条件模板不能写入 CSS 变量"))
		}
		text, err := automationCSSValue(value.Export())
		if err != nil || text == nil || !validCSSVariable.MatchString(name) || name == automationPage {
			panic(vm.NewTypeError("setCssVar 需要可写变量名和字符串、有限数值或布尔值"))
		}
		if len(x.writes) >= actionStepLimit {
			panic(vm.NewTypeError("变量写入过多"))
		}
		x.writes[name] = text
		overrides[name] = *text
		if styles != nil && len(styles.Groups) > 0 && strings.HasPrefix(name, "--group-") {
			snapshot.CSS = styles.Variables(overrides)
		}
		return value
	}
	run := func(value goja.Value) {
		if x.checking != nil || x.job.Action != "js" || len(x.subactions) >= actionStepLimit {
			panic(vm.NewTypeError("runAction 仅可用于 JS 动作，最多 64 步"))
		}
		x.subactions = append(x.subactions, value.Export())
	}
	selectGroup := func(group, variant string) goja.Value {
		key, e := styles.GroupVariable(group, variant)
		if e != nil {
			panic(vm.NewTypeError(e.Error()))
		}
		return write(key, vm.ToValue(variant))
	}
	helpers := object{
		"css":       func(raw string) string { v, _ := csslv.Resolve(raw, snapshot.CSS, nil); return v },
		"available": func(id string) bool { return o.entity(id).Available },
		"cssVar":    read, "setCssVar": write, "setCssGroup": selectGroup, "runAction": run,
		"state": x.entityHelpers.Get("state"), "isLegal": x.entityHelpers.Get("isLegal"), "timeAgo": x.entityHelpers.Get("timeAgo"),
		"timerRemaining": x.entityHelpers.Get("timerRemaining"),
	}
	for k, v := range (object{"cssVar": read, "setCssVar": write, "setCssGroup": selectGroup, "runAction": run, "helpers": helpers}) {
		if err = vm.Set(k, v); err != nil {
			return err
		}
	}
	x.snapshotReady = true
	return nil
}

type actionObservation struct {
	remote        *actionRegistry
	theme         string
	snapshot      binding.Snapshot
	styles        *csslv.Program
	overrides     map[string]string
	entities, css map[string]bool
	keys          bool
}

func (x *actionExecution) javascript(f object) error {
	_, err := x.evalJS(x.p.codes[f["code"].(string)], true)
	return err
}

func (x *actionExecution) evalJS(code *goja.Program, discard bool) (any, error) {
	if err := x.setupJS(); err != nil {
		return nil, err
	}
	vm := x.vm
	clear(x.writes)
	var result any
	_, err := boundedJS(vm, func() (goja.Value, error) {
		fn, err := vm.RunProgram(code)
		if err != nil {
			return nil, err
		}
		call, ok := goja.AssertFunction(fn)
		if !ok {
			return nil, errors.New("无效动作模板")
		}
		value, err := call(goja.Undefined())
		if err == nil && !discard {
			if goja.IsUndefined(value) {
				return nil, errors.New("动作模板未返回值")
			}
			result = value.Export()
		}
		return value, err
	})
	if err != nil {
		return nil, err
	}
	for _, name := range slices.Sorted(maps.Keys(x.writes)) {
		if err = x.css(object{"variable": name, "value": *x.writes[name]}); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (x *actionExecution) evaluate(value any) (any, error) {
	switch v := value.(type) {
	case string:
		if code := x.p.codes[v]; code != nil {
			return x.evalJS(code, false)
		}
	case map[string]any:
		return x.evaluate(object(v))
	case object:
		out := make(object, len(v))
		for _, key := range slices.Sorted(maps.Keys(v)) {
			field, err := x.evaluate(v[key])
			if err != nil {
				return nil, err
			}
			out[key] = field
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, field := range v {
			result, err := x.evaluate(field)
			if err != nil {
				return nil, err
			}
			out[i] = result
		}
		return out, nil
	}
	return value, nil
}
