package main

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

func TestEntityHistoryConsumers(t *testing.T) {
	g := testGateway(t)
	const hw, sys, gpio, ha = "panel.hw_test", "panel.sys_test", "panel.input_gpio104", "sensor.ha_test"
	g.mu.Lock()
	g.local[hw] = entity{State: 42}
	g.system = map[string]entity{sys: {State: "on", Attributes: object{"level": 1}}}
	g.gpioEntities = map[string]entity{gpio: {State: true}}
	g.mu.Unlock()
	g.startEntityHistory()
	t.Cleanup(func() {
		if err := g.stopEntityHistory(); err != nil {
			t.Error(err)
		}
	})
	source := haState{EntityID: ha, entity: entity{State: "active"}, entityTimes: entityTimes{
		Changed: "2026-10-10T02:00:00+08:00", Updated: "2026-11-11T03:00:00+08:00",
	}}
	g.setHAStates("online", []haState{source})
	x := actionExecution{g: g, rt: newAutomationRuntime(nil, "device", false)}
	x.p.Entity = gpio
	ids := []string{hw, sys, themeCurrentEntity, ha}
	fixed := x.observe(actionReads{js: true, ids: ids, alias: true})
	stream := streamData{delta: haDelta{reset: true}}
	first, _ := stream.collect(g)
	preview := g.bindingSnapshot()
	full := x.observe(actionReads{js: true, all: true})
	for _, id := range append(ids, gpio) {
		want := fixed.entity(id)
		for _, stamp := range []string{want.Changed, want.Updated} {
			if _, err := time.Parse(time.RFC3339Nano, stamp); err != nil {
				t.Fatal(id, err)
			}
		}
		if !reflect.DeepEqual(first.States[id], want) || !reflect.DeepEqual(preview.States[id], want) || !reflect.DeepEqual(full.entity(id), want) {
			t.Fatalf("%s: fixed=%+v stream=%+v preview=%+v all=%+v", id, want, first.States[id], preview.States[id], full.entity(id))
		}
	}
	if v := fixed.entity(ha); v.Changed != source.Changed || v.Updated != source.Updated {
		t.Fatal("HA timestamps replaced", v)
	}
	if _, changed := stream.collect(g); slices.Contains(changed, sys) {
		t.Fatal("unchanged local entity invalidated", changed)
	}
	g.setHAStates("offline", nil)
	stream.delta.reset = true
	again, _ := stream.collect(g)
	if again.States[ha].ID != "" || !reflect.DeepEqual(again.States[sys], fixed.entity(sys)) {
		t.Fatal("HA disconnect changed local history or retained HA entity", again.States[sys], again.States[ha])
	}
	g.mu.Lock()
	g.system[sys] = entity{State: "on", Attributes: object{"level": 2}}
	g.publishLocalLocked(g.system)
	g.mu.Unlock()
	update := x.observe(actionReads{js: true, ids: []string{sys}}).entity(sys)
	next, changed := stream.collect(g)
	if !slices.Contains(changed, sys) || !reflect.DeepEqual(next.States[sys], update) || update.Changed != fixed.entity(sys).Changed || update.Updated == fixed.entity(sys).Updated {
		t.Fatal("attribute change", fixed.entity(sys), update, next.States[sys])
	}
	if fixed.entity(sys).Attributes["level"] != 1 || full.entity(sys).Attributes["level"] != 1 {
		t.Fatal("published action snapshot mutated")
	}
	g.mu.Lock()
	delete(g.gpioEntities, gpio)
	g.notify()
	g.mu.Unlock()
	next, changed = stream.collect(g)
	if next.States[gpio].ID != "" || !slices.Contains(changed, gpio) || !slices.Contains(changed, "@keys") {
		t.Fatal("removed local entity retained", changed, next.States[gpio])
	}
}

func TestEntityHistoryDraftThemeIsolation(t *testing.T) {
	g := testGateway(t)
	real := g.bindingSnapshot().States[themeCurrentEntity]
	theme := "dark"
	if real.State == theme {
		theme = "light"
	}
	p := blankWorkspace()
	d := streamData{delta: haDelta{reset: true}, draft: &p, themeOverride: theme}
	snap, _ := d.collect(g)
	x := actionExecution{g: g, rt: newAutomationRuntime(nil, "preview", true)}
	x.rt.draft = &actionDraft{project: p, theme: theme}
	action := x.observe(actionReads{js: true, ids: []string{themeCurrentEntity}})
	want := real
	want.State = theme
	if !reflect.DeepEqual(snap.States[themeCurrentEntity], want) || !reflect.DeepEqual(action.entity(themeCurrentEntity), want) {
		t.Fatal("theme overlay changed source timestamps", snap.States[themeCurrentEntity], action.entity(themeCurrentEntity), want)
	}
	if after := g.bindingSnapshot().States[themeCurrentEntity]; !reflect.DeepEqual(after, real) {
		t.Fatal("draft polluted device history", after, real)
	}
}
