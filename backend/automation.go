package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

const automationFile = "automations.json"
const automationPage = "--hmi-current-page"

type automationDocument struct {
	Tabs        []editor.Tab       `json:"tabs,omitempty"`
	Computed    []binding.Computed `json:"computed,omitempty"`
	Source      string             `json:"source"`
	Automations []automationRule   `json:"automations"`
	Interval    []automationRule   `json:"interval"`
}

type automationRule struct {
	TriggerOnInitialState bool               `json:"trigger_on_initial_state,omitempty"`
	ID                    string             `json:"id"`
	Mode                  string             `json:"action_mode,omitempty"`
	Action                any                `json:"action,omitempty"`
	Scope                 string             `json:"scope"`
	Entity                string             `json:"entity"`
	Variable              string             `json:"variable"`
	Attribute             string             `json:"attribute"`
	Interval              string             `json:"interval"`
	OnValue               *automationOnValue `json:"on_value"`
	Then                  []any              `json:"then,omitempty"`
	Variables             object             `json:"variables"`
}

type automationProgram struct {
	unresolvedEntity bool
	bubbleReads      actionReads
	widget           bool
	stepCount        int
	automationRule
	every time.Duration
	steps []automationStep
	codes map[string]*goja.Program
}

type automationStep struct {
	reads     actionReads
	flow      *actionFlow
	templated bool
	action    string
	fields    object
	code      *goja.Program
}

type automationRuleState struct {
	initialized bool
	value       any
	next        time.Time
	outstanding int
	burstStart  time.Time
	burstCount  int
}

type automationTrigger struct {
	Gesture  *swipeTrigger  `json:"gesture,omitempty"`
	Touch    *swipeMotion   `json:"touch,omitempty"`
	Page     string         `json:"page,omitempty"`
	Popup    string         `json:"popup,omitempty"`
	Value    any            `json:"value,omitempty"`
	Roller   *rollerTrigger `json:"roller,omitempty"`
	Dropdown *rollerTrigger `json:"dropdown,omitempty"`
	Slider   *sliderTrigger `json:"slider,omitempty"`
	initial  bool
	Text     *string `json:"text,omitempty"`
	device   context.Context
	Button   *buttonTrigger `json:"button,omitempty"`
	Widget   *widgetTrigger `json:"widget,omitempty"`
	sequence uint32
	Bound    *entity `json:"entity,omitempty"`
	Kind     string  `json:"kind"`
	From     any     `json:"from"`
	To       any     `json:"to"`
}

type automationRuntime struct {
	waiters     map[chan struct{}]struct{} // guarded by gateway.mu
	panel       *panelActions
	draft       *actionDraft
	sessionID   uint64
	programs    []automationProgram
	watched     []string
	state       []automationRuleState
	values      map[string]string
	ui          []object
	log         []string
	pagePending int
	generation  uint64
	seen        time.Time
	preview     bool
	real        bool
}

type automationEngine struct {
	swipes       swipeConfig
	panel        *panelActions
	drafts       map[string]*actionDraft
	sessionSeq   uint64
	bindingEpoch uint64
	mu           sync.Mutex
	document     automationDocument
	programs     []automationProgram
	device       *automationRuntime
	sessions     map[string]*automationRuntime
	wake         chan struct{}
	ctx          context.Context
}

var automationID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,64}$")

func compileAutomation(doc automationDocument) ([]automationProgram, error) {
	if _, err := binding.Compile(binding.Document{Version: binding.Version}, doc.Computed); err != nil {
		return nil, err
	}
	if len(doc.Source) > 128<<10 || len(doc.Automations)+len(doc.Interval) > 64 {
		return nil, errors.New("自动化脚本最多 128 KiB、64 条规则")
	}
	var programs []automationProgram
	ids := map[string]bool{}
	for group, rules := range [][]automationRule{doc.Automations, doc.Interval} {
		for index, rule := range rules {
			if rule.ID == "" {
				rule.ID = fmt.Sprintf("%s-%d", []string{"on-value", "interval"}[group], index+1)
			}
			if ids[rule.ID] || !automationID.MatchString(rule.ID) {
				return nil, fmt.Errorf("规则 ID 无效或重复：%s", rule.ID)
			}
			ids[rule.ID] = true
			if rule.TriggerOnInitialState && (group != 0 || rule.Entity == "" || rule.Variable != "") {
				return nil, fmt.Errorf("%s 的 trigger_on_initial_state 仅适用于实体 on_value", rule.ID)
			}
			if rule.Scope == "" {
				rule.Scope = "device"
			}
			if rule.Scope != "session" && rule.Scope != "device" {
				return nil, fmt.Errorf("%s 的 scope 须为 device 或 session", rule.ID)
			}
			if rule.Variable != "" && (!validCSSVariable.MatchString(rule.Variable) || rule.Variable == automationPage && rule.Scope != "session") {
				return nil, fmt.Errorf("%s 的变量名或作用范围无效", rule.ID)
			}
			if rule.Attribute != "" && (rule.Entity == "" || rule.Variable != "") {
				return nil, fmt.Errorf("%s 的 attribute 需要实体状态源", rule.ID)
			}
			p := automationProgram{automationRule: rule}
			raw, legacy := rule.Action, rule.Then
			if group == 0 {
				if rule.OnValue == nil || rule.Interval != "" || rule.Then != nil || rule.Action != nil || (rule.Entity == "") == (rule.Variable == "") {
					return nil, fmt.Errorf("%s 需要 on_value 动作列表和一个 entity 或 variable", rule.ID)
				}
				raw, legacy = rule.OnValue.Action, rule.OnValue.Then
			} else {
				var err error
				p.every, err = time.ParseDuration(rule.Interval)
				if err != nil || p.every < 100*time.Millisecond || p.every > 24*time.Hour || rule.OnValue != nil || rule.Variable != "" {
					return nil, fmt.Errorf("%s 的 interval 须为 100ms 到 24h", rule.ID)
				}
			}
			if legacy != nil {
				if raw != nil {
					return nil, fmt.Errorf("%s 不能同时配置 action 和 then", rule.ID)
				}
				raw = legacy
			}
			if err := compileActionList(&p, raw); err != nil {
				return nil, fmt.Errorf("%s: %w", rule.ID, err)
			}
			programs = append(programs, p)
		}
	}
	return programs, nil
}

func compileAutomationJS(value string) (*goja.Program, error) {
	return compileActionJS(value, nil)
}

func compileActionJS(value string, reads *actionReads) (*goja.Program, error) {
	text := strings.TrimSpace(value)
	if !strings.HasPrefix(text, "[[[") {
		return nil, nil
	}
	if !strings.HasSuffix(text, "]]]") {
		return nil, errors.New("模板缺少 ]]]")
	}
	tree, err := goja.Parse("automation", "(function(){\n"+text[3:len(text)-3]+"\n})", parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	if reads != nil {
		reads.add(tree)
	}
	return goja.CompileAST(tree, true)
}

func compileAutomationTemplates(value any, codes map[string]*goja.Program, reads *actionReads) error {
	switch v := value.(type) {
	case string:
		if _, cached := codes[v]; cached {
			return nil
		}
		code, err := compileActionJS(v, reads)
		if code != nil {
			codes[v] = code
		}
		return err
	case map[string]any:
		return compileAutomationTemplates(object(v), codes, reads)
	case object:
		for _, child := range v {
			if err := compileAutomationTemplates(child, codes, reads); err != nil {
				return err
			}
		}
	case []any:
		for _, child := range v {
			if err := compileAutomationTemplates(child, codes, reads); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *gateway) initAutomation(ctx context.Context) error {
	a := &g.automation
	a.ctx = ctx
	a.wake = make(chan struct{}, 1)
	a.sessions = map[string]*automationRuntime{}
	if err := optionalJSON(filepath.Join(g.data, automationFile), &a.document); err != nil {
		return err
	}
	if err := g.loadSwipes(); err != nil {
		return err
	}
	programs, err := compileAutomation(a.document)
	if err != nil {
		return err
	}
	a.programs = programs
	a.device = newAutomationRuntime(programs, "device", false)
	g.automationValues = map[string]string{}
	g.automationPanel = slices.ContainsFunc(programs, func(p automationProgram) bool { return p.Scope == "session" })
	return nil
}

func newAutomationRuntime(programs []automationProgram, scope string, preview bool) *automationRuntime {
	rt := &automationRuntime{values: map[string]string{}, preview: preview, seen: time.Now(), watched: []string{}}
	for _, p := range programs {
		if preview || p.Scope == scope {
			rt.programs = append(rt.programs, p)
			if p.Entity != "" {
				rt.watched = append(rt.watched, p.Entity)
			}
			rt.state = append(rt.state, automationRuleState{next: rt.seen.Add(p.every)})
		}
	}
	return rt
}

func (g *gateway) automationInputs(ids []string) (map[string]entity, map[string]string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snapshot := g.snapshotForLocked(ids)
	css := maps.Clone(g.cssVariables.Values)
	if css == nil {
		css = map[string]string{}
	}
	maps.Copy(css, g.automationValues)
	return snapshot["entities"].(map[string]entity), css
}

func automationValue(p automationProgram, entities map[string]entity, css map[string]string) any {
	if p.Variable != "" {
		if value, ok := css[p.Variable]; ok {
			return value
		}
		return nil
	}
	state, ok := entities[p.Entity]
	if !ok {
		return nil
	}
	if p.Attribute == "" {
		return state.State
	}
	return actionAttribute(state.Attributes, p.Attribute)
}

func actionAttribute(value any, path string) any {
	for _, part := range strings.Split(strings.TrimPrefix(path, "attributes."), ".") {
		switch fields := value.(type) {
		case object:
			value = fields[part]
		case map[string]any:
			value = fields[part]
		default:
			return nil
		}
	}
	return value
}

func (g *gateway) collectAutomation(rt *automationRuntime, now time.Time, entities map[string]entity, css map[string]string) {
	a := &g.automation
	if len(rt.values) > 0 {
		css = maps.Clone(css)
		maps.Copy(css, rt.values)
	}
	// Live drafts receive the stream's already resolved stylesheet.
	resolved := rt.draft != nil
	for index, p := range rt.programs {
		if p.Variable != "" && !resolved {
			g.mu.Lock()
			styles := g.project.Styles
			g.mu.Unlock()
			if styles != nil && (len(styles.Groups) > 0 || len(styles.Defaults) > 0) {
				css = styles.Variables(css)
			}
			resolved = true
		}
		state := &rt.state[index]
		var bound *entity
		if data, exists := entities[p.Entity]; exists {
			bound = &data
		}
		trigger := automationTrigger{Kind: "interval", Bound: bound}
		if p.every != 0 {
			if now.Before(state.next) {
				continue
			}
			state.next = now.Add(p.every)
			// Keep legacy interval coalescing unless the author chooses a mode.
			if p.Mode == "" && state.outstanding > 0 {
				continue
			}
		} else {
			// An absent or unavailable GPIO is not a logic level. Keep the
			// last stable baseline, including an uninitialized first trigger.
			if p.Attribute == "" && strings.HasPrefix(p.Entity, "panel.input_gpio") {
				if bound == nil {
					continue
				}
				if _, ok := bound.State.(bool); !ok {
					continue
				}
			}
			if p.Attribute == "" && strings.HasPrefix(p.Entity, "panel.output_gpio") &&
				(bound == nil || bound.Attributes["mode"] == "pulse" && bound.State != "on" && bound.State != "off") {
				continue
			}
			value := automationValue(p, entities, css)
			if !state.initialized {
				if !p.TriggerOnInitialState {
					state.initialized, state.value = true, value
					continue
				}
				// A remote entity or nested attribute can arrive after startup.
				if value == nil {
					continue
				}
				state.initialized = true
				trigger.initial = true
			} else if reflect.DeepEqual(value, state.value) {
				continue
			}
			trigger.Kind, trigger.From, trigger.To = "on_value", state.value, value
			state.value = value
			if now.Sub(state.burstStart) >= time.Second {
				state.burstStart, state.burstCount = now, 0
			}
			state.burstCount++
			if p.Variable != automationPage && state.burstCount > 16 {
				continue
			}
		}
		generation := rt.generation
		source := "automation:" + p.ID
		if rt != a.device {
			source = fmt.Sprintf("session:%d:%s", rt.sessionID, p.ID)
		}
		err := g.submitProgramLocked(rt, p, trigger, source, false, func(err error) {
			state.outstanding--
			if p.Variable == automationPage {
				rt.pagePending--
			}
			if generation == rt.generation && err != nil && !errors.Is(err, context.Canceled) {
				automationFailure(rt, p.ID+" · "+err.Error())
				if !rt.preview {
					log.Printf("自动化 %s: %v", p.ID, err)
				}
			}
		})
		if err != nil {
			automationFailure(rt, p.ID+" · "+err.Error())
			continue
		}
		state.outstanding++
		if p.Variable == automationPage {
			rt.pagePending++
		}
	}
}

func (g *gateway) runAutomations(ctx context.Context) {
	a := &g.automation
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.wake:
		}
		a.mu.Lock()
		now := time.Now()
		maps.DeleteFunc(a.sessions, func(_ string, rt *automationRuntime) bool {
			if now.Sub(rt.seen) < 8*time.Second {
				return false
			}
			g.invalidateActionsLocked(rt)
			return true
		})
		if len(a.programs) != 0 || len(a.sessions) != 0 {
			ids := slices.Clone(a.device.watched)
			if a.panel != nil {
				ids = append(ids, a.panel.runtime.watched...)
			}
			for _, rt := range a.sessions {
				ids = append(ids, rt.watched...)
			}
			entities, css := g.automationInputs(ids)
			g.collectAutomation(a.device, now, entities, css)
			if a.panel != nil {
				g.collectAutomation(a.panel.runtime, now, entities, css)
			}
			for _, rt := range a.sessions {
				g.collectAutomation(rt, now, entities, css)
			}
		}
		a.mu.Unlock()
	}
}

func automationFailure(rt *automationRuntime, text string) {
	automationLog(rt, text)
	if d := rt.draft; d != nil {
		d.lastError = text
		signalUpdate(d.wake)
	}
}

func automationLog(rt *automationRuntime, text string) {
	if len(rt.log) >= 16 {
		rt.log = rt.log[1:]
	}
	rt.log = append(rt.log, text)
}

func automationCSSValue(value any) (*string, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case string, bool, int64, int, uint64:
	case float64:
		if !finite(v) {
			return nil, errors.New("CSS 变量需要有限数值")
		}
	default:
		return nil, errors.New("CSS 变量需要字符串、数值、布尔值或 null")
	}
	text := fmt.Sprint(value)
	if len(text) > 4096 {
		return nil, errors.New("CSS 变量超过 4096 字节")
	}
	return &text, nil
}

func updateAutomationValues(values map[string]string, name string, value *string) bool {
	old, found := values[name]
	if value == nil {
		delete(values, name)
		return found
	}
	values[name] = *value
	return !found || old != *value
}

func (g *gateway) writeAutomationCSS(ctx context.Context, rt *automationRuntime, generation uint64, p automationProgram, name string, value *string, persist bool) error {
	if !validCSSVariable.MatchString(name) || name == automationPage {
		return errors.New("CSS 变量名无效或只读")
	}
	a := &g.automation
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if rt.generation != generation {
		return context.Canceled
	}
	if rt.preview || p.Scope == "session" {
		if persist {
			if p.Scope == "session" {
				return errors.New("session 变量仅在会话中有效")
			}
			if !rt.real {
				automationLog(rt, "模拟持久化 "+name)
			} else {
				g.mu.Lock()
				_, err := g.storeCSSVariableLocked(name, value)
				g.mu.Unlock()
				if err != nil {
					return err
				}
			}
		}
		if updateAutomationValues(rt.values, name, value) {
			g.publishSessionLocked(rt)
			signalUpdate(a.wake)
		}
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if persist {
		_, err := g.storeCSSVariableLocked(name, value)
		if err != nil {
			return err
		}
		value = nil
	}
	next := maps.Clone(g.automationValues)
	if updateAutomationValues(next, name, value) {
		g.automationValues = next
		g.automationStyleEpoch++
		g.notify()
	}
	return nil
}

func automationObject(value any) object {
	switch fields := value.(type) {
	case object:
		return fields
	case map[string]any:
		return object(fields)
	default:
		return nil
	}
}

func (g *gateway) automationConfig(w http.ResponseWriter, r *http.Request) {
	a := &g.automation
	if r.Method == "GET" {
		a.mu.Lock()
		defer a.mu.Unlock()
		jsonResponse(w, 200, a.document)
		return
	}
	var doc automationDocument
	if !decodeLimited(w, r, &doc, 256<<10) {
		return
	}
	if doc.Tabs != nil {
		compiled, err := automationFromTabs(doc.Tabs)
		if err != nil {
			failure(w, 400, err)
			return
		}
		doc = compiled
	}
	programs, err := compileAutomation(doc)
	if err != nil {
		failure(w, 400, err)
		return
	}
	if r.Method == http.MethodPost {
		// Import preflight compiles the rules without installing them.
		jsonResponse(w, 200, object{"valid": true})
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := writeJSON(filepath.Join(g.data, automationFile), doc); err != nil {
		failure(w, 500, "无法保存自动化脚本")
		return
	}
	a.document, a.programs = doc, programs
	a.bindingEpoch++
	g.invalidateActionsLocked(a.device)
	a.device = newAutomationRuntime(programs, "device", false)
	if a.panel != nil {
		g.invalidateActionsLocked(a.panel.runtime)
		a.panel.resetLocked(a)
		g.publishSessionLocked(a.panel.runtime)
	}
	for _, d := range a.drafts {
		rt := d.rt
		g.invalidateActionsLocked(rt)
		fresh := newAutomationRuntime(programs, "session", true)
		rt.programs, rt.state, rt.watched = fresh.programs, fresh.state, fresh.watched
		rt.values = fresh.values
		if d.page != "" {
			rt.values[automationPage] = d.page
		}
		d.lastError = ""
		g.publishSessionLocked(rt)
	}
	for id, rt := range a.sessions {
		if !rt.preview {
			g.invalidateActionsLocked(rt)
			delete(a.sessions, id)
		}
	}
	g.mu.Lock()
	g.automationValues = map[string]string{}
	g.automationStyleEpoch++
	g.automationPanel = slices.ContainsFunc(programs, func(p automationProgram) bool { return p.Scope == "session" })
	g.notify()
	g.mu.Unlock()
	signalUpdate(a.wake)
	jsonResponse(w, 200, object{"ok": true})
}

func (g *gateway) automationSession(w http.ResponseWriter, r *http.Request) {
	a := &g.automation
	var req struct {
		ID     string
		Page   string
		Values map[string]*string
		Draft  *automationDocument
		Real   bool
		Close  bool
	}
	if !decodeLimited(w, r, &req, 256<<10) {
		return
	}
	preview := r.URL.Path == "/api/automation/session"
	if !automationID.MatchString(req.ID) || len(req.Values) > 256 ||
		!preview && (req.Draft != nil || req.Real) || req.Page != "" && !slices.Contains(pages, req.Page) {
		failure(w, 400, "自动化会话参数无效")
		return
	}
	for key, value := range req.Values {
		if !validCSSVariable.MatchString(key) || key == automationPage || value != nil && len(*value) > 4096 {
			failure(w, 400, "会话 CSS 变量无效")
			return
		}
	}
	var programs []automationProgram
	if req.Draft != nil {
		var err error
		programs, err = compileAutomation(*req.Draft)
		if err != nil {
			failure(w, 400, err)
			return
		}
	}
	owner := "panel"
	if preview {
		owner = cookie(r, adminCookie)
	}
	key := owner + "/" + req.ID
	a.mu.Lock()
	defer a.mu.Unlock()
	rt := a.sessions[key]
	if req.Close {
		if rt != nil {
			g.invalidateActionsLocked(rt)
			delete(a.sessions, key)
		}
		jsonResponse(w, 200, object{"ok": true})
		return
	}
	if rt == nil || req.Draft != nil || rt.real != req.Real {
		if rt == nil && len(a.sessions) >= 24 {
			failure(w, 409, "自动化会话数量已达上限")
			return
		}
		if rt != nil {
			g.invalidateActionsLocked(rt)
		}
		if req.Draft == nil {
			programs = a.programs
			if rt != nil {
				programs = rt.programs
			}
		}
		rt = newAutomationRuntime(programs, "session", preview)
		a.sessionSeq++
		rt.sessionID = a.sessionSeq
		a.sessions[key] = rt
	}
	rt.real = req.Real
	rt.seen = time.Now()
	changed := false
	for key, value := range req.Values {
		changed = updateAutomationValues(rt.values, key, value) || changed
	}
	if req.Page != "" && req.Page != rt.values[automationPage] {
		changed = true
		rt.values[automationPage] = req.Page
	}
	if changed {
		g.publishSessionLocked(rt)
	}
	entities, css := g.automationInputs(rt.watched)
	g.collectAutomation(rt, rt.seen, entities, css)
	jsonResponse(w, 200, object{"values": rt.values, "pending": rt.pagePending > 0, "actions": rt.ui, "log": rt.log})
	rt.ui = nil
}
