package main

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/dop251/goja"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

type widgetActions struct {
	Roller          *scene.RollerSpec
	Slider          *scene.SliderSpec
	Bubble          *automationProgram
	Slide           *automationProgram
	Input           *scene.InputSpec
	PIN             string
	Events          map[string]*automationProgram
	Buttons         []widgetActions
	Button          *buttonTrigger
	ValueChanged    *automationProgram
	Role            string
	GlobalPopup     bool
	Tap, Hold       *automationProgram
	MaskClose       *automationProgram
	HoldTriggerTime int
}

type buttonTrigger struct {
	Text    string         `json:"text"`
	Text2   string         `json:"text2"`
	Text3   string         `json:"text3"`
	Text4   string         `json:"text4"`
	Image   string         `json:"image"`
	Checked bool           `json:"checked"`
	Key     any            `json:"key,omitempty"`
	Item    any            `json:"item"`
	From    *buttonTrigger `json:"from"`
	To      *buttonTrigger `json:"to,omitempty"`
	ID      string         `json:"id"`
	Index   int            `json:"index"`
	Row     int            `json:"row"`
	Column  int            `json:"column"`
}

func compileButtonActions(out map[string]widgetActions, groups map[string][]widget.ButtonAction) error {
	for id, keys := range groups {
		w := out[id]
		w.Tap, w.Hold, w.ValueChanged = nil, nil, nil
		for _, key := range keys {
			progs, err := compileWidgetActions(map[string]map[string]any{id: key.Config})
			if err != nil {
				return fmt.Errorf("%s 按键 %s: %w", id, key.Item, err)
			}
			button := progs[id]
			button.Button = &buttonTrigger{ID: key.Item, Index: key.Index, Row: key.Row, Column: key.Column}
			w.Buttons = append(w.Buttons, button)
		}
		out[id] = w
	}
	return nil
}

func interactionTable(actions map[string]widgetActions) map[string]scene.Interaction {
	out := map[string]scene.Interaction{}
	for id, w := range actions {
		mask := 0
		if w.Tap != nil {
			mask |= 1
		}
		if w.Hold != nil {
			mask |= 2
		}
		switch w.Role {
		case "page":
			mask |= 4
		case "popup":
			mask |= 8
		}
		entry := scene.Interaction{Mask: mask, HoldMS: w.HoldTriggerTime}
		for _, key := range w.Buttons {
			m := 0
			if key.Tap != nil {
				m |= 1
			}
			if key.Hold != nil {
				m |= 2
			}
			if key.ValueChanged != nil {
				m |= 4
			}
			if m != 0 {
				entry.Buttons = append(entry.Buttons, scene.ButtonInteraction{ID: key.Button.ID, Mask: m, HoldMS: key.HoldTriggerTime})
			}
		}
		if mask != 0 || len(entry.Buttons) > 0 {
			out[id] = entry
		}
	}
	return out
}

func validActionMode(mode string) bool {
	switch mode {
	case "", "queued", "latest", "single", "restart":
		return true
	}
	return false
}

func compileWidgetActions(configs map[string]map[string]any) (map[string]widgetActions, error) {
	out := make(map[string]widgetActions, len(configs))
	for id, c := range configs {
		w := widgetActions{HoldTriggerTime: 500}
		w.Roller, _ = c["_roller"].(*scene.RollerSpec)
		w.Slider, _ = c["_slider"].(*scene.SliderSpec)
		if w.Slider != nil && w.Slider.BubbleTemplate {
			text, _ := c["_bubbleTemplate"].(string)
			var reads actionReads
			code, err := compileActionJS(text, &reads)
			if err != nil || code == nil {
				return nil, fmt.Errorf("%s.bubble.text: JS 模板无效 %v", id, err)
			}
			entityID, _ := c["entity"].(string)
			w.Bubble = &automationProgram{automationRule: automationRule{ID: id, Entity: entityID, Variables: automationObject(c["variables"])}, codes: map[string]*goja.Program{"bubble": code}}
			w.Bubble.bubbleReads = reads
		}
		w.Role, _ = c["action_role"].(string)
		if spec, ok := c["_input"].(*scene.InputSpec); ok {
			w.Input = spec
			w.Events = map[string]*automationProgram{}
			w.PIN, _ = c["password_id"].(string)
			if c["_pin"] != true {
				w.PIN = ""
			}
			for _, event := range []string{"focus", "blur", "change", "submit", "success", "error"} {
				raw, ok := c["on_"+event]
				if !ok || raw == nil {
					continue
				}
				if (w.PIN != "") != (event == "success" || event == "error") {
					return nil, fmt.Errorf("%s 不支持 on_%s", id, event)
				}
				if m := automationObject(raw); len(m) == 1 {
					if _, ok := m["action"].([]any); ok {
						raw = m["action"]
					}
				}
				mode, _ := c["action_mode"].(string)
				if mode == "" {
					mode = "queued"
				}
				entityID, _ := c["entity"].(string)
				prog := &automationProgram{automationRule: automationRule{ID: id, Mode: mode, Entity: entityID, Scope: "device", Variables: automationObject(c["variables"])}, widget: true}
				if err := compileActionList(prog, raw); err != nil {
					return nil, fmt.Errorf("%s.on_%s: %w", id, event, err)
				}
				w.Events[event] = prog
			}
		}
		if mask, ok := c["mask"].(*scene.PopupMask); ok && w.Role == "popup" {
			w.GlobalPopup = true
			if mask.Close {
				closeAction := object{"action": "close-popup", "popup": id}
				w.MaskClose = &automationProgram{widget: true, automationRule: automationRule{ID: id, Mode: "single", Scope: "session"}}
				if err := compileActionList(w.MaskClose, closeAction); err != nil {
					return nil, err
				}
			}
		}
		if raw, ok := c["hold_trigger_time"]; ok {
			ms, ok := raw.(int)
			if !ok || ms < 1 || ms > 2147483647 {
				return nil, fmt.Errorf("%s: hold_trigger_time 需要正整数毫秒", id)
			}
			w.HoldTriggerTime = ms
		}
		mode, ok := c["action_mode"].(string)
		if (!ok && c["action_mode"] != nil) || !validActionMode(mode) {
			return nil, fmt.Errorf("%s: action_mode 无效", id)
		}
		events := []string{"tap", "hold", "value_changed", "slide"}
		if w.Roller != nil && w.Roller.Dropdown != nil {
			events = append(events, "open", "close")
			w.Events = map[string]*automationProgram{}
		}
		for _, event := range events {
			field := event + "_action"
			if w.Roller != nil && (event == "value_changed" || event == "open" || event == "close") {
				field = "on_" + event
				if event == "value_changed" {
					field = "on_change"
				}
			}
			raw, ok := c[field]
			if !ok || (raw == nil && w.Roller != nil) {
				continue
			}
			if strings.HasPrefix(field, "on_") {
				if m := automationObject(raw); len(m) == 1 {
					if list, yes := m["action"].([]any); yes {
						raw = list
					}
				}
			}
			entityID, _ := c["entity"].(string)
			p := &automationProgram{automationRule: automationRule{ID: id, Mode: mode, Entity: entityID, Scope: "device", Variables: automationObject(c["variables"])}, widget: true}
			if p.Mode == "" {
				if event != "tap" && event != "open" && event != "close" {
					p.Mode = "single"
				} else {
					p.Mode = "queued"
				}
			}
			if err := compileActionList(p, raw); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", id, field, err)
			}
			if event == "slide" {
				if w.Slider == nil || !w.Slider.Writable {
					return nil, fmt.Errorf("%s: slide_action 需要读写滑条", id)
				}
				if w.Slider.Realtime {
					p.Mode = "latest"
				} else if mode == "" {
					p.Mode = "queued"
				}
				w.Slide = p
			} else if event == "value_changed" {
				if w.Roller != nil && mode == "" {
					p.Mode = "queued"
				}
				w.ValueChanged = p
			} else if event == "open" || event == "close" {
				w.Events[event] = p
			} else if event == "hold" {
				w.Hold = p
			} else {
				w.Tap = p
			}
		}
		out[id] = w
	}
	return out, nil
}

func actionName(v any) string {
	name, _ := v.(string)
	switch name = strings.ReplaceAll(name, "_", "-"); name {
	case "javascript":
		return "js"
	case "popup":
		return "open-popup"
	}
	return name
}
func actionTemplate(v any) bool {
	s, ok := v.(string)
	return ok && strings.HasPrefix(strings.TrimSpace(s), "[[[")
}
func actionDuration(v any) (time.Duration, error) {
	ms, err := actionTime(v)
	if err != nil || ms < 0 || ms > 30*time.Second || ms%time.Millisecond != 0 {
		return 0, errors.New("duration 须为 0 到 30000 整数毫秒")
	}
	return ms, nil
}

func actionTime(v any) (time.Duration, error) {
	s := strings.TrimSpace(fmt.Sprint(v))
	if strings.HasSuffix(s, "s") || strings.HasSuffix(s, "m") {
		return time.ParseDuration(s)
	}
	return time.ParseDuration(s + "ms")
}

// Flatten author lists and multi-actions into the same bounded program.
// Runtime-generated actions are data only: never compile generated JS.
func compileActionList(p *automationProgram, raw any) error {
	if !validActionMode(p.Mode) {
		return errors.New("action_mode 无效")
	}
	p.codes = map[string]*goja.Program{}
	p.steps = nil
	p.stepCount = 0
	return appendActions(p, raw, 0, false)
}
func appendActions(p *automationProgram, raw any, depth int, dynamic bool) error {
	if depth > 16 || p.stepCount >= actionStepLimit {
		return errors.New("动作列表最多 64 步，嵌套最多 16 层")
	}
	switch list := raw.(type) {
	case []object:
		if len(list) == 0 {
			return errors.New("动作列表为空")
		}
		for i, item := range list {
			if err := appendActions(p, item, depth+1, dynamic); err != nil {
				return fmt.Errorf("[%d] %w", i, err)
			}
		}
		return nil
	case []any:
		if len(list) == 0 {
			return errors.New("动作列表为空")
		}
		for i, item := range list {
			if err := appendActions(p, item, depth+1, dynamic); err != nil {
				return fmt.Errorf("[%d] %w", i, err)
			}
		}
		return nil
	case string:
		if !dynamic && actionTemplate(list) {
			var reads actionReads
			code, err := compileActionJS(list, &reads)
			if err != nil {
				return err
			}
			p.stepCount++
			p.steps = append(p.steps, automationStep{action: "template", code: code, templated: true, reads: reads})
			return nil
		}
	}
	fields := automationObject(raw)
	if fields == nil {
		return errors.New("需要动作对象、列表或动作模板")
	}
	if !dynamic {
		fields = expandAction(fields)
	}
	name := actionName(fields["action"])
	if name == "multi-actions" {
		return appendActions(p, fields["actions"], depth+1, dynamic)
	}
	p.stepCount++
	if !dynamic && flowAction(name) {
		flow, err := compileFlow(p, name, fields, depth)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		p.steps = append(p.steps, automationStep{action: name, flow: flow})
		return nil
	}
	if !dynamic && name == "toast" {
		if m := automationObject(fields["message"]); m != nil {
			code, ok, err := editor.CarouselTemplate(map[string]any(m))
			if err != nil {
				return err
			}
			if ok {
				fields = maps.Clone(fields)
				fields["message"] = code
			}
		}
	}
	step := automationStep{action: name, fields: maps.Clone(fields)}
	if !dynamic {
		codes := map[string]*goja.Program{}
		if err := compileAutomationTemplates(fields, codes, &step.reads); err != nil {
			return err
		}
		step.templated = len(codes) != 0
		maps.Copy(p.codes, codes)
	}
	if !dynamic && actionTemplate(fields["action"]) {
		step.action = "dynamic"
	} else {
		step.fields["action"] = name
		if err := validateAction(*p, step.fields, !dynamic); err != nil {
			return err
		}
	}
	if name == "js" {
		code, _ := fields["code"].(string)
		if dynamic || p.codes[code] == nil {
			return errors.New("JS 动作需要保存时编译的 [[[ ... ]]] code")
		}
		step.code = p.codes[code]
	}
	p.steps = append(p.steps, step)
	return nil
}

func validateAction(p automationProgram, f object, templates bool) error {
	name := actionName(f["action"])
	if _, ok := actionHandlers[name]; !ok {
		return fmt.Errorf("不支持动作 %q", name)
	}
	if modelCameraAction(name) {
		_, err := cameraCommand(f, templates)
		return err
	}
	deferred := func(v any) bool { return templates && actionTemplate(v) }
	gpioService := name == "call-service" && f["service"] == gpioOutputService
	if gpioService {
		command, _ := f["data"].(string)
		if !deferred(f["data"]) && !pulseName(command) {
			return errors.New("gpio_output 的 data 需要命令名字符串")
		}
		if _, ok := f["service_data"]; ok {
			return errors.New("gpio_output 仅接受 data 命令名")
		}
	}
	for _, key := range []string{"target", "data", "service_data"} {
		if gpioService && key == "data" {
			continue
		}
		if (name == "animation" || name == "show-keyboard" || name == "widget-disabled") && key == "target" {
			continue
		}
		if v, ok := f[key]; ok && !deferred(v) && automationObject(v) == nil {
			return fmt.Errorf("%s 需要对象", key)
		}
	}
	switch name {
	case "toast", "toast-close":
		return validateToast(f, templates)
	case "set-css-variable":
		key, _ := f["variable"].(string)
		if !deferred(key) && (!validCSSVariable.MatchString(key) || key == automationPage) {
			return errors.New("CSS 变量名无效或只读")
		}
		if _, ok := f["value"]; !ok {
			return errors.New("缺少 CSS value，清除请使用 null")
		}
		if !deferred(f["value"]) {
			if _, err := automationCSSValue(f["value"]); err != nil {
				return err
			}
		}
		scope := p.Scope
		if v, ok := f["scope"]; ok {
			scope, _ = v.(string)
			if !deferred(v) && scope != "session" && scope != "device" {
				return errors.New("无效 CSS scope")
			}
			if scope == "session" && p.Scope != "session" && !p.widget {
				return errors.New("设备规则没有目标会话")
			}
		}
		if v, ok := f["persist"]; ok && !deferred(v) {
			persist, ok := v.(bool)
			if !ok || persist && scope == "session" {
				return errors.New("persist 需要布尔值且会话变量不能持久化")
			}
		}
	case "delay":
		if !deferred(f["duration"]) {
			_, err := actionDuration(f["duration"])
			return err
		}
	case "call-service", "perform-action":
		key := "service"
		if name == "perform-action" {
			key = "perform_action"
		}
		value, _ := f[key].(string)
		if !deferred(value) && !gpioService && !serviceID.MatchString(value) && value != "toggle" && value != "wifi-scan" {
			return fmt.Errorf("%s 需要有效的服务名", key)
		}
	case "toggle":
		if f["entity"] == nil && f["binding"] == nil && f["target"] == nil && p.Entity == "" {
			return errors.New("toggle 需要实体")
		}
	case "widget-disabled":
		if id, _ := f["target"].(string); strings.TrimSpace(id) == "" {
			return errors.New("widget_disabled 需要目标控件 ID")
		}
		if _, ok := f["value"].(bool); !ok && !deferred(f["value"]) {
			return errors.New("widget_disabled 的 value 必须是布尔值或返回布尔值的模板")
		}
	case "show-keyboard":
		if id, _ := f["target"].(string); id == "" {
			return errors.New("show-keyboard 需要 target")
		}
	case "hide-keyboard":
	case "open-popup", "close-popup", "navigate":
		if name == "navigate" && p.Scope != "session" && !p.widget {
			return errors.New("界面动作需要会话")
		}
		if name == "open-popup" && f["popup"] == nil && f["popup_id"] == nil {
			return errors.New("缺少 popup")
		}
		if name == "navigate" && f["navigation_path"] == nil {
			return errors.New("缺少 navigation_path")
		}
	case "animation":
		if !deferred(f["operation"]) && !deferred(f["target"]) && !deferred(f["time_ms"]) {
			_, _, err := animationCommand(f)
			return err
		}
	}
	return nil
}
