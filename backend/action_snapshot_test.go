package main

import (
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
)

func TestActionPanelSelection(t *testing.T) {
	g := testGateway(t)
	g.mu.Lock()
	defer g.mu.Unlock()
	all := map[string]entity{}
	g.addPanelEntitiesLocked(all, "")
	for id, want := range all {
		o := &actionObservation{theme: g.resolvedTheme}
		g.actionEntitiesLocked(o, actionReads{ids: []string{id}}, "")
		got := o.entity(id)
		if got.ID != id || !reflect.DeepEqual(got.State, want.State) || !reflect.DeepEqual(got.Attributes, map[string]any(want.Attributes)) {
			t.Errorf("%s differs from live", id)
		}
	}
}

func TestActionReadPlans(t *testing.T) {
	for _, tc := range []struct {
		code            string
		all, alias, css bool
		ids             []string
	}{
		{`return cssVar("--page") === "one";`, false, false, true, nil},
		{`if(trigger.touch.dx>0){return variables.page} return theme.name;`, false, false, false, nil},
		{`return entity?.attributes?.name;`, false, true, false, nil},
		{`return helpers.timeAgo(entity?.last_changed);`, false, true, false, nil},
		{`return helpers.timerRemaining(entity);`, false, true, false, nil},
		{`return helpers.timerRemaining("timer.fan", cssVar("--empty"));`, false, false, true, []string{"timer.fan"}},
		{`return helpers.timerRemaining(states["timer.ac"]);`, false, false, false, []string{"timer.ac"}},
		{`return helpers.timerRemaining(variables.timer);`, true, false, false, nil},
		{`return states["sensor.a"]?.state + Number(helpers.state("sensor.b.attributes.levels.0"));`, false, false, false, []string{"sensor.a", "sensor.b"}},
		{`return helpers.isLegal("panel.runtime",float) && helpers.cssVar("--x");`, false, false, true, []string{"panel.runtime"}},
		{"return states?.[`sensor.test`]?.state;", false, false, false, []string{"sensor.test"}},
		{`return states[variables.id];`, true, false, false, nil},
		{`return Object.keys(states);`, true, false, false, nil},
		{`const alias=states; return alias["sensor.a"];`, true, false, false, nil},
		{`return helpers.state(trigger.text);`, true, false, false, nil},
		{`return globalThis["sta"+"tes"]["sensor.a"];`, true, false, false, nil},
		{`return eval("states['sensor.a']");`, true, false, false, nil},
		{`return "states['sensor.a']" /* helpers.state('x') */;`, false, false, false, nil},
	} {
		var r actionReads
		_, err := compileActionJS("[[["+tc.code+"]]]", &r)
		if err != nil || !r.js || r.all != tc.all || r.alias != tc.alias || r.usesCSS != tc.css || !slices.Equal(r.ids, tc.ids) {
			t.Errorf("%s: %+v %v", tc.code, r, err)
		}
	}
}

func TestActionObservationVersions(t *testing.T) {
	g := testGateway(t)
	rt := newAutomationRuntime(nil, "session", true)
	rt.draft = &actionDraft{theme: "dark"}
	rt.values["--page"] = "preview"
	x := actionExecution{g: g, rt: rt}
	x.p.Entity = "sensor.a"
	g.setHAStates("online", []haState{{EntityID: "sensor.a", entity: entity{State: "one"}, entityTimes: entityTimes{Changed: "c", Updated: "u"}}})
	css := x.observe(actionReads{js: true, usesCSS: true})
	if css.remote != nil || css.snapshot.States != nil || css.snapshot.CSS["--page"] != "preview" || css.snapshot.Theme["name"] != "dark" {
		t.Fatal(css)
	}
	single := x.observe(actionReads{js: true, alias: true})
	if len(single.snapshot.States) != 1 || single.remote != nil || single.entity("sensor.a").Updated != "u" || !single.entity("sensor.a").Available {
		t.Fatal(single)
	}
	view := func() *actionObservation { return x.observe(actionReads{js: true, all: true}) }
	first := view()
	if first.remote != view().remote || first.entity(themeCurrentEntity).State != "dark" {
		t.Fatal("view or overlay")
	}
	g.updateHAState("sensor.a", &haState{entity: entity{State: "two"}, entityTimes: entityTimes{Changed: "c2", Updated: "u2"}})
	second := view()
	if first.remote == second.remote || first.entity("sensor.a").State != "one" || second.entity("sensor.a").State != "two" {
		t.Fatal("snapshot changed in place")
	}
	g.updateHAState("sensor.a", nil)
	if view().entity("sensor.a").ID != "" {
		t.Fatal("stale deletion")
	}
	g.updateHAState("sensor.a", &haState{entity: entity{State: "unavailable"}})
	third := view()
	if third.entity("sensor.a").Available || third.entity("sensor.a").Updated == "" {
		t.Fatal("missing timestamps")
	}
	g.setHAStates("online", []haState{{EntityID: "sensor.b", entity: entity{State: "other"}}})
	if view().entity("sensor.a").ID != "" || view().entity("sensor.b").State != "other" {
		t.Fatal("same size reset")
	}
	g.setHAStates("offline", nil)
	if view().remote.size != 0 || first.entity("sensor.a").Changed != "c" {
		t.Fatal("disconnect")
	}
}

func TestActionCompositeSnapshot(t *testing.T) {
	g := testGateway(t)
	g.setHAStates("online", []haState{{EntityID: "sensor.a", entity: entity{State: 1}}, {EntityID: "sensor.b", entity: entity{State: 2}}})
	p := flowProgram(t, `- choose:
    - condition: '[[[ return states["sensor.a"].state === 2; ]]]'
      then: [{action: none}]
    - condition:
        and:
          - entity: sensor.a
            state: 1
          - template: '[[[ return helpers.state("sensor.b") === 2; ]]]'
      then:
        - set_css_variable:
            variable: --answer
            value: '[[[ return states["sensor.a"].state + states["sensor.b"].state; ]]]'`)
	if err := actionTestRun(t, g, p); err != nil || g.automationValues["--answer"] != "3" {
		t.Fatal(err, g.automationValues)
	}
	var a automationProgram
	if err := compileActionList(&a, object{"action": "call-service", "service": "light.turn_on", "target": object{"entity_id": `[[[return states["sensor.a"].state]]]`}, "data": object{"x": `[[[return helpers.state("sensor.b")]]]`}}); err != nil {
		t.Fatal(err)
	}
	if len(a.steps[0].reads.ids) != 2 || a.steps[0].reads.all {
		t.Fatal(a.steps[0].reads)
	}
}

func TestActionConcurrentViews(t *testing.T) {
	g := testGateway(t)
	g.setHAStates("online", []haState{{EntityID: "sensor.a", entity: entity{State: 0}}})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			x := actionExecution{g: g, rt: newAutomationRuntime(nil, "session", true)}
			for range 80 {
				o := x.observe(actionReads{all: true, js: true})
				s := actionStates{source: o.snapshot.States, remote: o.remote}
				if !slices.Contains(s.Keys(), "sensor.a") || o.count() != len(s.Keys()) {
					t.Error("inconsistent keys")
					return
				}
			}
		})
	}
	for i := range 80 {
		g.updateHAState("sensor.a", &haState{entity: entity{State: i}})
	}
	wg.Wait()
}

func BenchmarkActionObservation(b *testing.B) {
	g := &gateway{remote: make(map[string]entity), haTimes: make(map[string]entityTimes)}
	for i := range 4000 {
		id := fmt.Sprintf("sensor.test%d", i)
		g.remote[id] = entity{State: "ok"}
		g.haTimes[id] = entityTimes{Changed: "c", Updated: "u"}
	}
	x := actionExecution{g: g, rt: newAutomationRuntime(nil, "device", false)}
	b.Run("legacyFull", func(b *testing.B) {
		for b.Loop() {
			g.bindingSnapshot()
		}
	})
	for _, tc := range []struct {
		name string
		r    actionReads
	}{
		{"css", actionReads{js: true, usesCSS: true}},
		{"fixed", actionReads{js: true, ids: []string{"sensor.test1"}}},
		{"dynamic", actionReads{js: true, all: true}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			x.observe(tc.r)
			for b.Loop() {
				x.observe(tc.r)
			}
		})
	}
}
