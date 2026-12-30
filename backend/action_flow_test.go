package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gopkg.in/yaml.v3"
	"rock3c_lvgl_hmi/backend/editor"
)

func flowProgram(t *testing.T, source string) automationProgram {
	t.Helper()
	var raw any
	if err := yaml.Unmarshal([]byte(source), &raw); err != nil {
		t.Fatal(err)
	}
	p := automationProgram{automationRule: automationRule{Scope: "device"}}
	if err := compileActionList(&p, raw); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestActionFlowExamples(t *testing.T) {
	data, err := os.ReadFile("Actions.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, found := strings.Cut(string(data), "## 条件和执行链")
	if !found {
		t.Fatal("missing action examples")
	}
	section, _, _ = strings.Cut(section, "## 模板与子动作")
	examples := strings.Split(section, "```yaml\n")[1:]
	if len(examples) != 3 {
		t.Fatal("expected automation, tap and hold examples")
	}
	for i, example := range examples {
		source, _, _ := strings.Cut(example, "```")
		if i == 0 {
			doc, err := automationFromTabs([]editor.Tab{{Name: "示例", Text: source}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = compileAutomation(doc); err != nil {
				t.Fatal(err)
			}
			continue
		}
		var config map[string]any
		if err := yaml.Unmarshal([]byte(source), &config); err != nil {
			t.Fatal(err)
		}
		if _, err := compileWidgetActions(map[string]map[string]any{"demo": config}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestActionFlowTree(t *testing.T) {
	g := testGateway(t)
	g.mu.Lock()
	g.remote = map[string]entity{"light.desk": {State: "on", Attributes: object{"details": object{"brightness": 42}}}}
	g.mu.Unlock()
	doc, err := automationFromTabs([]editor.Tab{{Name: "条件", Text: `automations:
  - id: chain
    entity: light.desk
    on_value:
      - if:
          condition:
            and:
              - entity: light.desk
                state: "on"
              - entity: light.desk
                attribute: attributes.details.brightness
                state: 42
              - not: {variable: --skip, value: true}
              - or:
                  - template: '[[[ return entity.state === "on" && trigger.to === "after"; ]]]'
                  - template: '[[[ throw Error("not evaluated"); ]]]'
          then:
            - set_css_variable: {variable: --n, value: 0}
            - repeat:
                count: 2
                then:
                  - action: js
                    code: '[[[ runAction({action:"set_css_variable",variable:"--n",value:Number(cssVar("--n"))+1}); ]]]'
            - while:
                condition: '[[[ return Number(cssVar("--n")) < 4; ]]]'
                then:
                  - delay: 1ms
                  - set_css_variable: {variable: --n, value: '[[[ return Number(cssVar("--n"))+1; ]]]'}
          else:
            - action: js
              code: '[[[ throw Error("unused branch"); ]]]'
      - choose:
          - condition: {variable: --n, value: 4}
            then:
              - set_css_variable: {variable: --picked, value: first}
          - condition: true
            then:
              - set_css_variable: {variable: --picked, value: last}
        default:
          - stop:
      - action: if
        condition: false
        then: [{action: none}]
        else:
          - condition: false
      - set_css_variable: {variable: --tail, value: never}
`}})
	if err != nil {
		t.Fatal(err)
	}
	// Persisted JSON must recompile to the same program.
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var saved automationDocument
	if err = json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	programs, err := compileAutomation(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err = actionTestRun(t, g, programs[0]); err != nil {
		t.Fatal(err)
	}
	if v := g.automationValues; v["--picked"] != "first" || v["--n"] != "4" || v["--tail"] != "" {
		t.Fatal(v)
	}
	if g.actions.stats.Peak != 1 || g.actions.stats.Completed != 1 {
		t.Fatal(g.actions.stats)
	}
}

func TestActionFlowLimitsAndFailures(t *testing.T) {
	g := testGateway(t)
	for _, entry := range []struct{ source, reason string }{
		{`- condition: '[[[ return "false"; ]]]'`, "布尔值"},
		{`- condition: '[[[ setCssVar("--illegal",1);return true; ]]]'`, "不能写入"},
		{`- while: {condition: true, then: [{action: none}]}`, "64 步"},
		{`- repeat: {count: 2, then: [{action: js, code: '[[[ throw Error("nested failure"); ]]]'}]}`, "nested failure"},
		{`- wait_until: {condition: false, timeout: 5ms}`, "deadline"},
		{`- choose: {cases: [{condition: false, then: [{action: none}]}], default: [{stop: done}]}`, ""},
		{`- wait_until: {condition: false, timeout: 5, on_timeout: [{stop: timeout}]}`, ""},
	} {
		p := flowProgram(t, entry.source+"\n- set_css_variable: {variable: --tail, value: never}")
		err := actionTestRun(t, g, p)
		if (err == nil) != (entry.reason == "") || !strings.Contains(fmt.Sprint(err), entry.reason) {
			t.Fatal(entry.source, err)
		}
		if len(g.automationValues) != 0 {
			t.Fatal(g.automationValues)
		}
	}
	for _, raw := range []string{
		"if: {condition: true, then: [], else: []}",
		"if: {condition: true, then: [{action: none}], else: [{action: bad}]}",
		"if: {condition: {or: []}, then: [{action: none}]}",
		"condition: {entity: light.a, attribute: foo}",
		"condition: {variable: --a, value: ok, state: ok}",
		"condition: {template: '[[[ return (; ]]]'}",
		"repeat: {count: 1.2, then: [{action: none}]}",
		"while: {condition: true, then: [{action: none}], other: true}",
		"wait_until: {condition: true, timeout: 181s}",
		"choose: []", "stop: false", "delay: 31s",
		"if: {condition: true, then: [" + strings.Repeat("{action: none},", 32) + "], else: [" + strings.Repeat("{action: none},", 32) + "]}",
	} {
		var v any
		if err := yaml.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		if err := compileActionList(&automationProgram{}, v); err == nil {
			t.Error("accepted", raw)
		}
	}
}

func TestActionFlowWait(t *testing.T) {
	g := testGateway(t)
	wait := flowProgram(t, `- wait_until:
    condition:
      template: |
        [[[ variables.checks = (variables.checks || 0) + 1;
            return cssVar("--ready")==="yes" && states["sensor.ready"]?.state===true; ]]]
    timeout: 2s
- set_css_variable: {variable: --checks, value: '[[[ return variables.checks; ]]]'}`)
	synctest.Test(t, func(t *testing.T) {
		rt := newAutomationRuntime(nil, "session", true)
		result := make(chan error, 1)
		go func() { result <- g.runActionList(t.Context(), &actionJob{}, rt, 0, wait, automationTrigger{}) }()
		synctest.Wait()
		if len(rt.waiters) != 1 {
			t.Fatal("missing listener")
		}
		set := func(k string) {
			val := "yes"
			if err := g.writeAutomationCSS(t.Context(), rt, 0, wait, k, &val, false); err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
		}
		set("--unrelated")
		set("--ready")
		time.Sleep(time.Second)
		g.mu.Lock()
		g.remote = map[string]entity{"sensor.ready": {State: true}}
		g.pendingHA = map[string]struct{}{"sensor.ready": {}}
		g.mu.Unlock()
		g.flushHAUpdates()
		synctest.Wait()
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if rt.values["--checks"] != "3" || len(rt.waiters) != 0 || len(g.automationValues) != 0 {
			t.Fatal(rt.values)
		}
	})
}

func TestActionFlowCancel(t *testing.T) {
	for _, mode := range []string{"latest", "restart"} {
		t.Run(mode, func(t *testing.T) {
			g := testGateway(t)
			p := flowProgram(t, `- repeat:
    count: 2
    then:
      - wait_until: {condition: false, timeout: 1s, on_timeout: [{set_css_variable: {variable: --oops, value: 1}}]}`)
			p.Mode = mode
			next := flowProgram(t, "- set_css_variable: {variable: --done, value: 1}")
			next.Mode = mode
			rt := g.automation.device
			done := make(chan error, 2)
			submit := func(prog automationProgram) {
				g.automation.mu.Lock()
				defer g.automation.mu.Unlock()
				if err := g.submitProgramLocked(rt, prog, automationTrigger{}, "same", false, func(e error) { done <- e }); err != nil {
					t.Fatal(err)
				}
			}
			submit(p)
			awaitAutomation(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(rt.waiters) == 1 })
			submit(next)
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if len(rt.waiters) != 0 || g.automationValues["--done"] != "1" || g.automationValues["--oops"] != "" {
				t.Fatal(g.automationValues)
			}
		})
	}
}

func TestActionFlowDraftReload(t *testing.T) {
	g := testGateway(t)
	p := blankWorkspace()
	d := g.openActionDraft(httptest.NewRequest("POST", "/", nil), p, &streamData{draft: &p, delta: haDelta{reset: true}}, make(chan struct{}, 1))
	defer g.closeActionDraft(d)
	save := func(body string) {
		rec := httptest.NewRecorder()
		g.automationConfig(rec, httptest.NewRequest("PUT", "/api/automation", strings.NewReader(body)))
		if rec.Code != 200 {
			t.Fatal(rec.Body)
		}
	}
	save(`{"automations":[{"id":"test","scope":"session","entity":"panel.theme_current","trigger_on_initial_state":true,"on_value":[{"wait_until":{"condition":false,"timeout":"5s"}}]}]}`)
	collect := func() time.Time {
		d.stream.collect(g)
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return g.collectDraft(d)
	}
	collect()
	awaitAutomation(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(d.rt.waiters) == 1 })
	save(`{"interval":[{"id":"timer","interval":"100ms","then":[{"condition":true},{"set_css_variable":{"variable":"--timer","value":"ok","persist":true}}]}]}`)
	awaitAutomation(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return len(d.rt.waiters) == 0 })
	due := collect()
	if due.IsZero() {
		t.Fatal("missing interval")
	}
	time.Sleep(time.Until(due))
	collect()
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return d.rt.values["--timer"] == "ok"
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cssVariables.Values["--timer"] != "" || g.automationValues["--timer"] != "" {
		t.Fatal("preview escaped")
	}
}

func TestActionFlowWidgetEvents(t *testing.T) {
	g := testGateway(t)
	for _, event := range []string{"tap", "hold", "value_changed"} {
		config := map[string]any{event + "_action": []any{object{"if": object{
			"condition": object{"template": "[[[ return trigger.kind === '" + event + "' && trigger.button.id === 'a'; ]]]"},
			"then":      []any{object{"set_css_variable": object{"variable": "--event", "value": event}}},
		}}}}
		actions, err := compileWidgetActions(map[string]map[string]any{"matrix": config})
		if err != nil {
			t.Fatal(err)
		}
		key := actions["matrix"]
		key.Button = &buttonTrigger{ID: "a"}
		actions["matrix"] = widgetActions{Buttons: []widgetActions{key}}
		done := make(chan error, 1)
		g.automation.mu.Lock()
		err = g.triggerIndexedLocked(g.automation.device, project{Actions: actions}, "matrix", event, 1, 0, func(err error) { done <- err })
		g.automation.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if err = <-done; err != nil || g.automationValues["--event"] != event {
			t.Fatal(event, err, g.automationValues)
		}
	}
}
