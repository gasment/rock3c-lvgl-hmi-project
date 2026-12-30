package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/dop251/goja"
	"rock3c_lvgl_hmi/backend/binding"
)

type actionExecution struct {
	g             *gateway
	ctx           context.Context
	job           *actionJob
	rt            *automationRuntime
	generation    uint64
	p             automationProgram
	trigger       automationTrigger
	vm            *goja.Runtime
	entityHelpers *goja.Object
	snapshotReady bool
	writes        map[string]*string
	subactions    []any
	checking      *actionObservation
	reads         actionReads
}

type actionHandler func(*actionExecution, object) error

var actionHandlers = map[string]actionHandler{
	"none":             func(*actionExecution, object) error { return nil },
	"js":               (*actionExecution).javascript,
	"delay":            (*actionExecution).delay,
	"set-css-variable": (*actionExecution).css,
	"toast":            (*actionExecution).ui,
	"toast-close":      (*actionExecution).ui,
	"widget-disabled":  (*actionExecution).ui,
	"show-keyboard":    (*actionExecution).ui,
	"hide-keyboard":    (*actionExecution).ui,
	"open-popup":       (*actionExecution).ui,
	"close-popup":      (*actionExecution).ui,
	"navigate":         (*actionExecution).ui,
	"animation":        (*actionExecution).ui,
	"model-set-view":   (*actionExecution).ui,
	"model-reset-view": (*actionExecution).ui,
	"toggle":           (*actionExecution).service,
	"call-service":     (*actionExecution).service,
	"perform-action":   (*actionExecution).service,
	"wifi-scan":        (*actionExecution).service,
}

func (g *gateway) runActionList(ctx context.Context, j *actionJob, rt *automationRuntime, generation uint64, p automationProgram, trigger automationTrigger) error {
	x := &actionExecution{g: g, ctx: ctx, job: j, rt: rt, generation: generation, p: p, trigger: trigger}
	err := x.runSteps(p.steps)
	if errors.Is(err, errActionStop) {
		return nil
	}
	return err
}

func (x *actionExecution) runSteps(queue []automationStep) error {
	j, p := x.job, x.p
	for len(queue) > 0 {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		if j.Step >= actionStepLimit {
			return errors.New("执行链超出 64 步")
		}
		step := queue[0]
		queue = queue[1:]
		j.Step++
		j.Action = step.action
		x.snapshotReady = false
		x.reads = step.reads
		x.subactions = nil
		if step.flow != nil {
			if err := x.runFlow(step); err != nil {
				return err
			}
			continue
		}
		if err := x.runStep(step); err != nil {
			return err
		}
		if len(x.subactions) > 0 {
			var nested = automationProgram{automationRule: p.automationRule, widget: p.widget}
			for _, raw := range x.subactions {
				if err := appendActions(&nested, raw, 0, true); err != nil {
					return err
				}
			}
			if j.Step+len(queue)+len(nested.steps) > actionStepLimit {
				return errors.New("动态动作超出 64 步")
			}
			queue = append(nested.steps, queue...)
		}
	}
	return nil
}

// Reserve the CSS read/modify/write interval, including template evaluation.
// JS can access arbitrary variables. A pure literal only reserves its own key.
// Never keep this reservation during delay, service calls or UI dispatch.
func (x *actionExecution) runStep(step automationStep) error {
	fields := step.fields
	prepare := func() error {
		if step.action == "template" {
			result, err := x.evalJS(step.code, false)
			if err != nil {
				return err
			}
			x.subactions = append(x.subactions, result)
			return nil
		}
		if step.templated && step.action != "js" {
			value, err := x.evaluate(fields)
			if err != nil {
				return err
			}
			fields = value.(object)
		}
		name := actionName(fields["action"])
		if name == "js" && step.action != "js" {
			return errors.New("不能动态执行未编译的 JS")
		}
		if err := validateAction(x.p, fields, false); err != nil {
			return err
		}
		x.job.Action = name
		if name == "js" || name == "set-css-variable" {
			return actionHandlers[name](x, fields)
		}
		return nil
	}
	var err error
	switch {
	case step.templated:
		err = x.g.actions.resources.with(x.ctx, []string{"css:*"}, prepare)
	case step.action == "set-css-variable":
		err = x.g.actions.resources.with(x.ctx, []string{"css:" + fields["variable"].(string)}, prepare)
	default:
		err = prepare()
	}
	if err != nil {
		return err
	}
	switch x.job.Action {
	case "template", "js", "set-css-variable":
		return nil
	default:
		return actionHandlers[x.job.Action](x, fields)
	}
}

func (x *actionExecution) delay(f object) error {
	duration, err := actionDuration(f["duration"])
	if err != nil {
		return err
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-x.ctx.Done():
		return x.ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (x *actionExecution) css(f object) error {
	name := f["variable"].(string)
	// A selected editor location takes precedence over startup navigation.
	if d := x.rt.draft; d != nil && x.trigger.initial {
		if _, seeded := d.seed.Values[name]; seeded {
			return nil
		}
	}
	value, err := automationCSSValue(f["value"])
	if err != nil {
		return err
	}
	persist, _ := f["persist"].(bool)
	p := x.p
	if scope, ok := f["scope"].(string); ok {
		p.Scope = scope
	}
	return x.g.writeAutomationCSS(x.ctx, x.rt, x.generation, p, name, value, persist)
}

func (x *actionExecution) ui(f object) error {
	b := x.rt.panel
	name := actionName(f["action"])
	if name == "close-popup" && x.trigger.Gesture != nil && x.trigger.Popup != "" && f["popup"] == nil && f["popup_id"] == nil {
		f = maps.Clone(f)
		f["popup"] = x.trigger.Popup
	}
	isToast := name == "toast" || name == "toast-close"
	if b == nil && !x.rt.preview && (isToast || name == "open-popup" || name == "close-popup" || name == "show-keyboard" || name == "hide-keyboard" || name == "widget-disabled" || modelCameraAction(name)) {
		x.g.automation.mu.Lock()
		if x.rt == x.g.automation.device && x.generation == x.rt.generation {
			panel := x.g.automation.panel
			x.g.mu.Lock()
			if panel != nil && x.g.panel.task == panel.task && x.g.project.Revision == panel.project.Revision {
				b = panel
			}
			x.g.mu.Unlock()
		}
		x.g.automation.mu.Unlock()
	}
	if b != nil {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		if isToast {
			return x.g.actions.resources.with(x.ctx, []string{"ui:panel"}, func() error {
				return b.toast.push(x.ctx, b.project, f)
			})
		}
		if modelCameraAction(name) {
			h, _, cmd, err := cameraTarget(b.project, f)
			if err != nil {
				return err
			}
			return x.g.actions.resources.with(x.ctx, []string{"ui:panel"}, func() error {
				return b.requestPayload(x.ctx, actionModelView, h, x.trigger.sequence, cameraPayload(cmd))
			})
		}
		op, h, id, err := uiTarget(b.project, f)
		if err != nil {
			return err
		}
		return x.g.actions.resources.with(x.ctx, []string{"ui:panel"}, func() error {
			if err := b.request(x.ctx, op, h, x.trigger.sequence); err != nil {
				return err
			}
			if op == actionNavigate || op == actionView {
				x.g.automation.mu.Lock()
				defer x.g.automation.mu.Unlock()
				if x.generation != x.rt.generation {
					return context.Canceled
				}
				x.rt.values[automationPage] = id
				x.g.publishSessionLocked(x.rt)
			}
			return nil
		})
	}
	a := &x.g.automation
	a.mu.Lock()
	if x.generation != x.rt.generation {
		a.mu.Unlock()
		return context.Canceled
	}
	if d := x.rt.draft; d != nil && isToast {
		a.mu.Unlock()
		return d.toast.push(x.ctx, d.project, f)
	}
	defer a.mu.Unlock()
	if x.rt.draft != nil {
		seed := x.rt.draft.seed
		if x.trigger.initial && ((name == "navigate" && seed.Page != "") ||
			((name == "open-popup" || name == "close-popup") && seed.Popup != nil)) {
			return nil
		}
		return x.rt.draft.ui(x.g, f)
	}
	if !x.rt.preview {
		return errors.New("面板未接入界面动作回执")
	}
	if len(x.rt.ui) >= 32 {
		return errors.New("预览界面动作队列已满")
	}
	x.rt.ui = append(x.rt.ui, f)
	return nil
}

// A JS target can return the CSS sentinel directly. Reject the whole
// request (including multi-targets) before simulation or device dispatch.
func unboundTarget(v any) bool {
	switch id := v.(type) {
	case string:
		s := strings.TrimSpace(id)
		return s == "" || s == binding.UnboundEntity
	case []any:
		for _, value := range id {
			if unboundTarget(value) {
				return true
			}
		}
		return len(id) == 0
	case []string:
		for _, value := range id {
			if unboundTarget(value) {
				return true
			}
		}
		return len(id) == 0
	}
	return v == nil
}

func (x *actionExecution) service(f object) error {
	op := actionName(f["action"])
	target := automationObject(f["target"])
	data := automationObject(f["data"])
	if data == nil {
		data = automationObject(f["service_data"])
	}
	// Match the JSON command API. YAML integers and JS integers otherwise
	// arrive as int/int64 instead of the float64 used by local number entities.
	if data != nil {
		raw, err := json.Marshal(data)
		if err != nil {
			return err
		}
		data = nil
		if err = json.Unmarshal(raw, &data); err != nil {
			return err
		}
	}
	if op != "wifi-scan" {
		for _, src := range []object{target, data} {
			if id, ok := src["entity_id"]; ok && unboundTarget(id) {
				return errors.New("动作目标 entity_id 未绑定")
			}
		}
		for _, key := range []string{"entity", "binding"} {
			if id, ok := f[key]; ok && unboundTarget(id) {
				return errors.New("动作目标实体未绑定")
			}
		}
	}
	bound := f["entity"]
	if bound == nil {
		bound = f["binding"]
	}
	if bound == nil {
		bound = target["entity_id"]
	}
	if bound == nil {
		bound = data["entity_id"]
	}
	if bound == nil && len(target) == 0 && x.p.Entity != "" {
		bound = x.p.Entity
	}
	if bound == nil && len(target) == 0 && x.p.unresolvedEntity && op != "wifi-scan" {
		return errors.New("控件动态 entity 未就绪，请指定动作目标")
	}
	switch op {
	case "call-service":
		op = f["service"].(string)
		if op == gpioOutputService {
			id, _ := bound.(string)
			if !strings.HasPrefix(id, "panel.output_gpio") || len(target) > 0 && (len(target) != 1 || target["entity_id"] != id) {
				return errors.New("gpio_output 需要指定单个本机 GPIO 输出实体")
			}
			data = object{"command": f["data"]}
		}
	case "perform-action":
		op = f["perform_action"].(string)
	case "wifi-scan":
		bound = wifiScanEntity
	case "toggle":
		if bound == nil && len(target) == 0 {
			return errors.New("toggle 缺少目标")
		}
	}
	a := &x.g.automation
	a.mu.Lock()
	if x.rt.generation != x.generation {
		a.mu.Unlock()
		return context.Canceled
	}
	simulate := x.rt.preview && !x.rt.real && x.trigger.device == nil
	if simulate {
		label := op
		if op == gpioOutputService {
			label += " " + data["command"].(string)
		}
		automationLog(x.rt, fmt.Sprintf("模拟 %s · %v", label, bound))
	}
	a.mu.Unlock()
	if simulate {
		return nil
	}
	return x.g.actionCommand(x.ctx, bound, op, data, target)
}

func commandKeys(bound any, data, target object) []string {
	if id, ok := bound.(string); ok && strings.HasPrefix(id, "panel.") {
		return []string{"local:" + id}
	}
	if len(target) > 1 || len(target) == 1 && target["entity_id"] == nil {
		return []string{"ha:*"}
	}
	var keys []string
	add := func(v any) {
		id, ok := v.(string)
		if !ok || !serviceID.MatchString(id) {
			keys = append(keys, "ha:*")
		} else {
			keys = append(keys, "ha:"+id)
		}
	}
	for _, raw := range []any{bound, target["entity_id"], data["entity_id"]} {
		switch v := raw.(type) {
		case nil:
		case []any:
			for _, id := range v {
				add(id)
			}
		case []string:
			for _, id := range v {
				add(id)
			}
		default:
			add(v)
		}
	}
	if len(keys) == 0 {
		return []string{"ha:*"}
	}
	return keys
}

func (g *gateway) actionCommand(ctx context.Context, bound any, op string, data, target object) error {
	return g.actions.resources.with(ctx, commandKeys(bound, data, target), func() error {
		call, cancel := context.WithTimeout(ctx, actionServiceTimeout)
		defer cancel()
		err := g.executeCommand(call, bound, op, data, target)
		if call.Err() != nil {
			return call.Err()
		}
		return err
	})
}

// Direct interactive commands also share the scheduler and target locks.
func (g *gateway) scheduleCommand(ctx context.Context, bound any, op string, data, target object) error {
	done := make(chan error, 1)
	id, _ := bound.(string)
	job := &actionJob{actionRecord: actionRecord{Source: "command:" + id, Event: "command", Step: 1, Action: "service"}, interactive: true, parent: ctx,
		run:  func(ctx context.Context, _ *actionJob) error { return g.actionCommand(ctx, bound, op, data, target) },
		done: func(err error) { done <- err }}
	g.automation.mu.Lock()
	err := g.submitActionLocked(job)
	g.automation.mu.Unlock()
	if err != nil {
		return err
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
