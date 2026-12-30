package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const automationFixture = `{
 "automations":[
  {"id":"relock","scope":"session","variable":"--hmi-current-page","on_value":{"then":[
   {"action":"js","code":"[[[ if (trigger.from === 'home' && variable !== 'home') { setCssVar('--home-auth','lock'); if (cssVar('--home-auth') !== 'lock' || variable !== 'control' || variable !== trigger.to) throw Error('trigger snapshot'); } ]]]"},
   {"action":"call-service","service":"switch.toggle","target":{"entity_id":"[[[ return 'switch.simulated'; ]]]"}}
  ]}},
  {"id":"watch-attribute","entity":"sensor.demo","attribute":"attributes.watts","on_value":{"then":[
   {"action":"set-css-variable","variable":"--watts","value":"[[[ return trigger.to; ]]]"}
  ]}}
 ],
 "interval":[
  {"id":"sample-a","interval":"100ms","entity":"sensor.demo","then":[
   {"action":"set-css-variable","variable":"--sample-a","value":"[[[ return entity?.state ?? 'unknown'; ]]]"}
  ]},
  {"id":"sample-b","interval":"200ms","then":[
   {"action":"set-css-variable","variable":"--sample-b","value":"[[[ return states['sensor.demo']?.attributes?.watts; ]]]"}
  ]}
 ]
}`

func TestAutomationTabsPersistAndRun(t *testing.T) {
	g := testGateway(t)
	put := func(body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		g.automationConfig(rec, httptest.NewRequest("PUT", "/api/automation", strings.NewReader(body)))
		if rec.Code != want {
			t.Fatalf("got %d: %s", rec.Code, rec.Body)
		}
	}
	put(`{"tabs":[{"name":"事件","text":"# note\nautomations: []"},{"name":"定时","text":"interval:\n  - id: test\n    interval: 100ms\n    action: {action: set_css_variable, variable: --tabs, value: ready}"}]}`, 200)
	for _, bad := range []string{
		`{"tabs":[]}`,
		`{"tabs":[{"name":"a"},{"name":"a"}]}`,
		`{"tabs":[{"name":"a","text":"automation: []"}]}`,
		`{"tabs":[{"name":"a","text":"interval: []\n---\ninterval: []"}]}`,
		`{"tabs":[{"name":"a","text":"interval: [{invalid: 1}]"}]}`,
	} {
		put(bad, 400)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := g.initAutomation(ctx); err != nil {
		t.Fatal(err)
	}
	doc := g.automation.document
	if len(doc.Tabs) != 2 || doc.Tabs[0].Text != "# note\nautomations: []" || len(doc.Interval) != 1 {
		t.Fatal(doc)
	}
	go g.runAutomations(ctx)
	awaitAutomation(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.automationValues["--tabs"] == "ready"
	})
}

func TestAutomationSessionIsolationAndDeviceIntervals(t *testing.T) {
	g := testGateway(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := g.initAutomation(ctx); err != nil {
		t.Fatal(err)
	}
	config := httptest.NewRecorder()
	g.automationConfig(config, httptest.NewRequest("PUT", "/api/automation", strings.NewReader(automationFixture)))
	if config.Code != 200 {
		t.Fatalf("save: %d %s", config.Code, config.Body)
	}
	g.mu.Lock()
	g.remote = map[string]entity{"sensor.demo": {State: "on", Attributes: object{"watts": 12.0}}}
	g.mu.Unlock()
	go g.runAutomations(ctx)
	type response struct {
		Values  map[string]string
		Log     []string
		Pending bool
	}
	session := func(id, patch string) response {
		t.Helper()
		request := httptest.NewRequest("POST", "/api/automation/session", strings.NewReader("{\"id\":\""+id+"\""+patch+"}"))
		recorder := httptest.NewRecorder()
		g.automationSession(recorder, request)
		var state response
		if recorder.Code != 200 || json.Unmarshal(recorder.Body.Bytes(), &state) != nil {
			t.Fatalf("session: %d %s", recorder.Code, recorder.Body)
		}
		return state
	}
	session("one", `,"page":"home","values":{"--home-auth":"unlock"}`)
	session("two", `,"page":"home","values":{"--home-auth":"unlock"}`)
	session("one", `,"page":"control"`)
	session("one", `,"page":"home"`)
	awaitAutomation(t, func() bool {
		state := session("one", "")
		return !state.Pending && state.Values["--home-auth"] == "lock" &&
			strings.Contains(strings.Join(state.Log, "\n"), "模拟 switch.toggle")
	})
	if got := session("two", "").Values["--home-auth"]; got != "unlock" {
		t.Fatalf("preview variable leaked: %q", got)
	}
	session("one", `,"values":{"--home-auth":"unlock"}`)
	if got := session("one", "").Values["--home-auth"]; got != "unlock" {
		t.Fatalf("second unlock: %q", got)
	}
	awaitAutomation(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.automationValues["--sample-a"] == "on" && g.automationValues["--sample-b"] == "12"
	})
	g.mu.Lock()
	g.remote["sensor.demo"] = entity{State: "on", Attributes: object{"watts": 13.0}}
	g.notify()
	g.mu.Unlock()
	awaitAutomation(t, func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.automationValues["--watts"] == "13"
	})
}

func awaitAutomation(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ready() {
		if time.Now().After(deadline) {
			t.Fatal("automation did not reach expected state")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestAutomationBrowser(t *testing.T) {
	script := os.Getenv("HMI_TEST_AUTOMATION_BROWSER")
	if script == "" {
		t.Skip("browser integration disabled")
	}
	g := testGateway(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.runAutomations(ctx)
	server := httptest.NewServer(g.routes())
	defer server.Close()
	runCtx, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	command := exec.CommandContext(runCtx, "node", script, server.URL)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
