package main

import (
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
)

func TestBindingStreamTimeoutRecovery(t *testing.T) {
	const sensor = "sensor.energy"
	doc := binding.Document{Version: binding.Version, Bindings: []binding.Definition{
		{
			ID: 1, Target: binding.Anchor{Page: "root", Widget: "chart", Property: "chart_0_value"},
			Source: binding.Source{Mode: "template", Entity: sensor, Type: "string", Projection: "number", Fallback: "",
				Source: `[[[ if (entity.state === "busy") { for (;;) {} } return entity.state; ]]]`},
		},
		{
			ID: 2, Target: binding.Anchor{Page: "root", Widget: "chart", Property: "chart_0_state"},
			Source: binding.Source{Mode: "template", Type: "string", Input: "chart_0_value", InputVariable: "point_value",
				Source: `[[[ return variables.point_value?.toFixed(2) ?? ""; ]]]`},
		},
		{
			ID: 3, Target: binding.Anchor{Page: "root", Widget: "label", Property: "text"},
			Source: binding.Source{Mode: "template", Entity: sensor, Type: "string", Source: `[[[ return String(entity.state); ]]]`},
		},
	}}
	e, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	p := streamPlan{engine: e, values: map[uint32]any{}, errors: map[uint32]string{}}
	s := binding.Snapshot{States: map[string]binding.Entity{sensor: {State: "busy", Available: true}}}
	first := p.frame(s, nil)
	if first == nil || first.Op != "snapshot" || first.Errors[1] != "模板执行超时" ||
		first.Values[1] != "" || first.Values[2] != "" || first.Values[3] != "busy" {
		t.Fatalf("unexpected initial snapshot: %+v", first)
	}
	var clock secondClock
	defer clock.stop()
	clock.bindings(e, s, false)
	if clock.tick == nil || !clock.due.Equal(e.NextRetry()) {
		t.Fatalf("retry not scheduled: clock=%v retry=%v", clock.due, e.NextRetry())
	}
	select {
	case <-clock.tick:
		clock.tick = nil
	case <-time.After(2 * time.Second):
		t.Fatal("no retry wakeup without an HA event")
	}
	// Simulate a successful second attempt without notifying any observers.
	// The label on the same sensor must not be evaluated by this timer.
	s = binding.Snapshot{States: map[string]binding.Entity{sensor: {State: "14.1", Available: true}}}
	patch := p.frame(s, nil)
	if patch == nil || patch.Op != "patch" || patch.Seq != 2 || len(patch.Errors) != 0 ||
		len(patch.Values) != 2 || patch.Values[1] != "14.1" || patch.Values[2] != "14.10" {
		t.Fatalf("expected only the recovered value and its dependent: %+v", patch)
	}
	clock.bindings(e, s, false)
	if clock.tick != nil || !e.NextRetry().IsZero() || p.frame(s, nil) != nil {
		t.Fatal("recovered subscription did not return to idle")
	}
}
