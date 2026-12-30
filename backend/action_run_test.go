package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func actionTestRun(t *testing.T, g *gateway, p automationProgram) error {
	t.Helper()
	result := make(chan error, 1)
	g.automation.mu.Lock()
	err := g.submitProgramLocked(g.automation.device, p, automationTrigger{Kind: "tap", From: "before", To: "after"}, "widget:test", true, func(err error) { result <- err })
	g.automation.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-result:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("action timed out")
	}
	return nil
}

func TestActionWidgetCompilationAndExecution(t *testing.T) {
	g := testGateway(t)
	config := `hold_trigger_time: 750
entity: panel.theme_current
variables: {step: 2}
tap_action:
  - action: multi-actions
    actions:
      - action: set_css_variable
        variable: --count
        value: 10
      - action: delay
        duration: 1
  - action: javascript
    code: |
      [[[
        if (!entity.available || !entity.last_updated || trigger.from !== "before") throw Error("snapshot");
        variables.next = Number(helpers.cssVar("--count")) + variables.step;
        runAction({action: "set_css_variable", variable: "--count", value: variables.next});
      ]]]
  - |
    [[[
      return [{action: "set-css-variable",variable: "--computed",value: Number(cssVar("--count"))+1}];
    ]]]
  - action: set-css-variable
    variable: --last
    value: "[[[ return cssVar('--computed') + ':' + variables.next; ]]]"
hold_action: {action: none}
`
	raw, err := json.Marshal(object{"version": 4, "children": []object{{"type": "blank", "id": "box", "uid": "a", "yaml": config}}})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	w := p.Actions["box"]
	if w.HoldTriggerTime != 750 || w.Hold.Mode != "single" || w.Tap.Mode != "queued" || len(w.Tap.steps) != 5 {
		t.Fatalf("%+v", w)
	}
	if err = actionTestRun(t, g, *w.Tap); err != nil {
		t.Fatal(err)
	}
	if g.automationValues["--last"] != "13:12" {
		t.Fatal(g.automationValues)
	}
	if _, ok := w.Tap.Variables["next"]; ok {
		t.Fatal("mutable program")
	}
	other, err := compileWidgetActions(map[string]map[string]any{"default": {"tap_action": object{"action": "none"}}})
	if err != nil || other["default"].HoldTriggerTime != 500 {
		t.Fatal(other, err)
	}
}

func TestActionWidgetDisabled(t *testing.T) {
	g := testGateway(t)
	raw, _ := json.Marshal(object{"version": 4, "children": []object{
		{"type": "button", "id": "login_button", "uid": "a", "yaml": "text: 登录"},
	}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	f := object{"action": "widget_disabled", "target": "login_button", "value": true}
	for _, want := range []uint32{actionDisableWidget, actionEnableWidget} {
		f["value"] = want == actionDisableWidget
		op, h, id, err := uiTarget(p, f)
		if err != nil || op != want || h != 1 || id != "login_button" {
			t.Fatal(op, h, id, err)
		}
	}
	f["target"] = "missing"
	if _, _, _, err := uiTarget(p, f); err == nil {
		t.Fatal("accepted unknown widget")
	}
	f["target"], f["value"] = "login_button", "[[[ return 1; ]]]"
	var prog automationProgram
	if err := compileActionList(&prog, f); err != nil {
		t.Fatal(err)
	}
	if err := actionTestRun(t, g, prog); err == nil || !strings.Contains(err.Error(), "布尔") {
		t.Fatal(err)
	}
}

func TestActionValidation(t *testing.T) {
	for _, ms := range []any{-1, 0, 1.5, "500", true} {
		if _, err := compileWidgetActions(map[string]map[string]any{"w": {"hold_trigger_time": ms}}); err == nil {
			t.Fatal(ms)
		}
	}
	for _, invalid := range []any{
		object{"action": "more-info"}, object{"action": "delay", "duration": -1}, object{"action": "delay", "duration": 30001},
		object{"action": "widget_disabled", "value": true},
		object{"action": "widget_disabled", "target": "login_button"},
		object{"action": "widget_disabled", "target": "login_button", "value": "false"},
		object{"action": "set-css-variable", "variable": automationPage, "value": 1},
		object{"action": "perform-action"}, object{"action": "js", "code": "[[[ bad ( ]]]"},
		object{"action": "multi-actions", "actions": []any{}}, object{"action": "set-css-variable", "variable": "--x", "value": 1, "scope": "session", "persist": true},
	} {
		if err := compileActionList(&automationProgram{}, invalid); err == nil {
			t.Fatalf("accepted %v", invalid)
		}
	}
	many := make([]object, 65)
	for i := range many {
		many[i] = object{"action": "none"}
	}
	if compileActionList(&automationProgram{}, many[:64]) != nil || compileActionList(&automationProgram{}, many) == nil {
		t.Fatal("step limit")
	}
	var doc automationDocument
	if err := json.Unmarshal([]byte(`{"interval":[{"interval":"1s","then":[{"action":"none"}],"action":{"action":"none"}}]}`), &doc); err != nil {
		t.Fatal(err)
	}
	if _, err := compileAutomation(doc); err == nil {
		t.Fatal("accepted both syntaxes")
	}
}

func TestActionLocalCommandAndPersistence(t *testing.T) {
	g := testGateway(t)
	prog := automationProgram{automationRule: automationRule{Scope: "device", Entity: darkThresholdEntity}}
	steps := []object{
		{"action": "perform-action", "perform_action": "number.set_value", "data": object{"value": "[[[ return 37; ]]]"}},
		{"action": "set_css_variable", "variable": "--number", "value": "[[[ return entity.state; ]]]"},
		{"action": "set_css_variable", "variable": "--number", "value": "saved", "persist": true},
		{"action": "set_css_variable", "variable": "--number", "value": "override"},
		{"action": "set_css_variable", "variable": "--number", "value": nil},
		{"action": "set_css_variable", "variable": "--result", "value": "[[[ return cssVar('--number') + ':' + entity.state; ]]]"},
	}
	if err := compileActionList(&prog, steps); err != nil {
		t.Fatal(err)
	}
	if err := actionTestRun(t, g, prog); err != nil {
		t.Fatal(err)
	}
	if g.automationValues["--result"] != "saved:37" {
		t.Fatal(g.automationValues)
	}
	var disk cssVariableState
	if err := optionalJSON(filepath.Join(g.data, cssVariablesFile), &disk); err != nil || disk.Values["--number"] != "saved" {
		t.Fatal(disk, err)
	}
}

func TestActionAtomicCSSIncrement(t *testing.T) {
	g := testGateway(t)
	p := automationProgram{automationRule: automationRule{Scope: "device"}}
	if err := compileActionList(&p, object{"action": "set_css_variable", "variable": "--counter", "value": "[[[ return Number(cssVar('--counter',0))+1; ]]]"}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 16)
	g.automation.mu.Lock()
	for i := 0; i < 16; i++ {
		err := g.submitProgramLocked(g.automation.device, p, automationTrigger{}, fmt.Sprint(i), i%2 == 0, func(err error) { done <- err })
		if err != nil {
			g.automation.mu.Unlock()
			t.Fatal(err)
		}
	}
	g.automation.mu.Unlock()
	for i := 0; i < 16; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("CSS deadlock")
		}
	}
	if v := g.automationValues["--counter"]; v != "16" {
		t.Fatalf("lost update: %s", v)
	}
}

func TestActionFailFast(t *testing.T) {
	g := testGateway(t)
	for _, step := range []any{
		object{"action": "toggle", "entity": "panel.theme_current"},
		object{"action": "perform_action", "perform_action": "light.turn_on", "target": object{"entity_id": "light.not_connected"}},
		object{"action": "js", "code": "[[[ throw Error('stop'); ]]]"},
		object{"action": "js", "code": "[[[ while(true){} ]]]"},
		object{"action": "js", "code": "[[[ runAction({action:'unsupported'}); ]]]"},
		"[[[ return {action:'delay',duration:-1}; ]]]",
		object{"action": "navigate", "navigation_path": "home"},
	} {
		p := automationProgram{widget: true}
		if err := compileActionList(&p, []any{object{"action": "set_css_variable", "variable": "--first", "value": 1}, step, object{"action": "set_css_variable", "variable": "--last", "value": 2}}); err != nil {
			t.Fatal(err)
		}
		if err := actionTestRun(t, g, p); err == nil {
			t.Fatalf("expected failure: %v", step)
		}
		if g.automationValues["--first"] != "1" || g.automationValues["--last"] != "" {
			t.Fatal(g.automationValues)
		}
	}
	rec := httptest.NewRecorder()
	g.actionDiagnostics(rec, nil)
	var stats actionStats
	if json.Unmarshal(rec.Body.Bytes(), &stats) != nil || stats.Failed != 7 || stats.Running != 0 || stats.Recent[0].Step != 2 {
		t.Fatal(rec.Body)
	}
}

func TestActionAutomationReload(t *testing.T) {
	g := testGateway(t)
	save := func(doc string) {
		w := httptest.NewRecorder()
		g.automationConfig(w, httptest.NewRequest("PUT", "/api/automation", strings.NewReader(doc)))
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	save(`{"automations":[{"id":"watch","entity":"sensor.demo","on_value":{"action":[{"action":"delay","duration":30000},{"action":"set-css-variable","variable":"--late","value":1}]}}]}`)
	a := &g.automation
	a.mu.Lock()
	old := a.device
	for i := 0; i < 4; i++ {
		g.collectAutomation(old, time.Now(), map[string]entity{"sensor.demo": {State: i}}, nil)
	}
	active, waiting := len(g.actions.active), len(g.actions.queue)
	a.mu.Unlock()
	if active != 1 || waiting != 2 {
		t.Fatalf("%d %d", active, waiting)
	}
	save(`{"interval":[{"id":"fresh","interval":"100ms","action":{"action":"set-css-variable","variable":"--fresh","value":true}}]}`)
	a.mu.Lock()
	g.collectAutomation(a.device, time.Now().Add(time.Second), nil, nil)
	a.mu.Unlock()
	awaitAutomation(t, func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		return len(g.actions.active) == 0 && len(g.actions.queue) == 0 && g.actions.stats.Cancelled == 3 && old.state[0].outstanding == 0
	})
	if g.automationValues["--fresh"] != "true" || g.automationValues["--late"] != "" {
		t.Fatal(g.automationValues)
	}
}

func TestActionDelaysShareSlots(t *testing.T) {
	g := testGateway(t)
	p := automationProgram{}
	if err := compileActionList(&p, object{"action": "delay", "duration": 30000}); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 16)
	a := &g.automation
	a.mu.Lock()
	for i := 0; i < 16; i++ {
		if err := g.submitProgramLocked(a.device, p, automationTrigger{}, fmt.Sprint(i), i%2 == 0, func(err error) { results <- err }); err != nil {
			a.mu.Unlock()
			t.Fatal(err)
		}
	}
	active, queued := len(g.actions.active), len(g.actions.queue)
	g.invalidateActionsLocked(a.device)
	a.mu.Unlock()
	if active != 4 || queued != 12 {
		t.Fatal(active, queued)
	}
	for i := 0; i < 16; i++ {
		select {
		case err := <-results:
			if !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("did not cancel delay")
		}
	}
}
