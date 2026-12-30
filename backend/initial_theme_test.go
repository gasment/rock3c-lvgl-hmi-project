package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
	"time"
)

func TestEntityInitialTrigger(t *testing.T) {
	g := testGateway(t)
	for _, initial := range []bool{false, true} {
		doc, err := automationFromTabs([]editor.Tab{{Name: "theme", Text: fmt.Sprintf(`automations:
  - id: initial
    entity: sensor.test
    attribute: nested.level
    trigger_on_initial_state: %t
    on_value:
      action:
        action: js
        code: |
          [[[
            setCssVar("--events",cssVar("--events","")+trigger.from+"->"+trigger.to+"|");
          ]]]`, initial)}})
		if err != nil {
			t.Fatal(err)
		}
		progs, err := compileAutomation(doc)
		if err != nil {
			t.Fatal(err)
		}
		rt := newAutomationRuntime(progs, "session", true)
		input := map[string]entity{}
		collect := func() {
			g.automation.mu.Lock()
			g.collectAutomation(rt, time.Now(), input, map[string]string{})
			g.automation.mu.Unlock()
		}
		if initial {
			collect()
			input["sensor.test"] = entity{State: "on"}
			collect()
		}
		set := func(v int) {
			input["sensor.test"] = entity{State: "on", Attributes: object{"nested": object{"level": v}}}
			collect()
			collect()
		}
		set(0)
		set(1)
		set(1)
		awaitAutomation(t, func() bool {
			g.automation.mu.Lock()
			defer g.automation.mu.Unlock()
			return rt.state[0].outstanding == 0
		})
		want := "0->1|"
		if initial {
			want = "null->0|" + want
		}
		if rt.values["--events"] != want {
			t.Fatal(initial, rt.values, rt.log)
		}
	}
	for _, raw := range []string{
		`{"automations":[{"variable":"--x","trigger_on_initial_state":true,"on_value":{"action":{"action":"delay","duration":1}}}]}`,
		`{"interval":[{"entity":"panel.theme_current","trigger_on_initial_state":true,"interval":"1s","action":{"action":"delay","duration":1}}]}`,
	} {
		var d automationDocument
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		if _, err := compileAutomation(d); err == nil {
			t.Fatal("invalid source accepted", raw)
		}
	}
}

func TestThemeDraftIsolation(t *testing.T) {
	g := testGateway(t)
	p := blankWorkspace()
	var err error
	p.Styles, err = csslv.Compile(json.RawMessage(`{"css":":root[data-theme=light]{--ink:#111;--bg:#fff}:root[data-theme=dark]{--ink:#fff;--bg:#111}","pages":{"home":{}}}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.project.Styles = p.Styles
	g.mu.Unlock()
	rec := httptest.NewRecorder()
	g.automationConfig(rec, httptest.NewRequest("PUT", "/api/automation", strings.NewReader(`{"automations":[{"id":"sync","entity":"panel.theme_current","trigger_on_initial_state":true,"on_value":{"action":{"action":"js","code":"[[[ setCssGroup('theme',trigger.to); setCssVar('--check',[theme.name,entity.state,states['panel.theme_current'].state,trigger.to].join('/') + cssVar('--ink')); ]]]"}}}]}`)))
	if rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	device := g.automation.device
	g.automation.mu.Lock()
	entities, css := g.automationInputs(device.watched)
	g.collectAutomation(device, time.Now(), entities, css)
	g.automation.mu.Unlock()
	real := entities[themeCurrentEntity].State.(string)
	opposite := map[string]string{"light": "dark", "dark": "light"}[real]
	ink := map[string]string{"light": "#111", "dark": "#fff"}
	expected := func(v string) string { return strings.TrimSuffix(strings.Repeat(v+"/", 4), "/") + ink[v] }
	awaitAutomation(t, func() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.automationValues["--check"] == expected(real) })
	newDraft := func() *actionDraft {
		r := httptest.NewRequest("POST", "/", nil)
		r.AddCookie(&http.Cookie{Name: adminCookie, Value: "owner"})
		s := &streamData{draft: &p, delta: haDelta{reset: true}}
		d := g.openActionDraft(r, p, s, make(chan struct{}, 1))
		t.Cleanup(func() { g.closeActionDraft(d) })
		return d
	}
	a, b := newDraft(), newDraft()
	check := func(d *actionDraft, want string) {
		snap, _ := d.stream.collect(g)
		if snap.Theme["name"] != want || snap.States[themeCurrentEntity].State != want {
			t.Fatal(snap.Theme)
		}
		g.automation.mu.Lock()
		g.collectDraft(d)
		g.automation.mu.Unlock()
		awaitAutomation(t, func() bool {
			g.automation.mu.Lock()
			defer g.automation.mu.Unlock()
			return d.rt.values["--check"] == expected(want)
		})
		snap, _ = d.stream.collect(g)
		if snap.CSS["--ink"] != ink[want] || snap.CSS["--bg"] == ink[want] || snap.CSS["--group-theme"] != want {
			t.Fatal(snap.CSS)
		}
	}
	check(a, real)
	check(b, real)
	post := func(owner, theme string, want int) {
		r := httptest.NewRequest("POST", "/", strings.NewReader(fmt.Sprintf(`{"draft":%q,"theme":%q}`, a.id, theme)))
		r.AddCookie(&http.Cookie{Name: adminCookie, Value: owner})
		w := httptest.NewRecorder()
		g.previewTheme(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body)
		}
	}
	post("other", opposite, 409)
	post("owner", "auto", 400)
	post("owner", opposite, 200)
	check(a, opposite)
	check(b, real)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.styleVariablesLocked(g.project)["--ink"] != ink[real] || g.automationValues["--ink"] != "" || g.resolvedTheme != real || g.automationValues["--check"] != expected(real) || g.panelCSS["--check"] != "" {
		t.Fatal("preview leaked to device")
	}
}
