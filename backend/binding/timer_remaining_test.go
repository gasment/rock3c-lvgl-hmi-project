package binding

import (
	"slices"
	"testing"
	"time"

	"github.com/dop251/goja"
)

func TestTimerRemainingFormats(t *testing.T) {
	vm := goja.New()
	at := time.Date(2026, 12, 31, 23, 59, 0, 250000000, time.UTC)
	var watching bool
	helpers, err := newEntityHelpers(vm, vm.NewObject(), func() time.Time { return at }, func() { watching = true })
	if err != nil {
		t.Fatal(err)
	}
	fn, ok := goja.AssertFunction(helpers.Get("timerRemaining"))
	if !ok {
		t.Fatal("missing timerRemaining")
	}
	for _, c := range []struct {
		state string
		raw   any
		want  string
		watch bool
	}{
		{"active", "2027-01-01T08:00:00.25+08:00", "00:01", true},
		{"active", "2027-01-01T00:00:00.250000001Z", "00:02", true},
		{"active", "2026-12-31T23:59:00.250000001Z", "00:01", true},
		{"active", "2026-12-31T23:59:00.25Z", "00:00", false},
		{"active", "2026-12-01T00:00:00Z", "00:00", false},
		{"active", "2027-01-02T00:01:00Z", "24:02", true},
		{"active", "invalid", "--:--", false},
		{"active", nil, "--:--", false},
		{"paused", "0:59:01", "01:00", false},
		{"paused", "01:20:00.000", "01:20", false},
		{"paused", "1 day, 0:00:00.1", "24:01", false},
		{"paused", "100:59:59", "101:00", false},
		{"paused", "02:60:00", "--:--", false},
		{"paused", "00:00:60", "--:--", false},
		{"paused", "-1:00:00", "--:--", false},
		{"paused", 42, "--:--", false},
		{"idle", nil, "00:00", false},
		{"unknown", nil, "--:--", false},
	} {
		watching = false
		e := map[string]any{"available": true, "state": c.state, "attributes": map[string]any{"finishes_at": c.raw, "remaining": c.raw}}
		got, err := fn(goja.Undefined(), vm.ToValue(e))
		if err != nil || got.String() != c.want || watching != c.watch {
			t.Fatalf("%s %v: got %v, watch=%v, err=%v", c.state, c.raw, got, watching, err)
		}
	}
}

func TestTimerRemainingDependencies(t *testing.T) {
	const id = "timer.fan"
	alias := js(`return helpers.timerRemaining(entity);`)
	alias.Entity = id
	byID := js(`return helpers.timerRemaining("timer.fan","missing");`)
	public := Computed{ID: "countdown", Source: byID}
	doc := document(alias, js(`return computed.countdown;`), js(`return helpers.timerRemaining(states["timer.ac"]);`))
	e := must(t, doc, public)
	s := Snapshot{States: map[string]Entity{"timer.ac": {State: "idle", Available: true}}}
	if a := e.Evaluate(s); len(a) != 3 || a[0].Value != "--:--" || a[1].Value != "missing" || a[2].Value != "00:00" || !e.Observes(id) || !e.NextMinute().IsZero() {
		t.Fatal(a)
	}
	set := func(state string, end time.Time) {
		s.States[id] = Entity{ID: id, State: state, Available: true, Attributes: map[string]any{"finishes_at": end.Format(time.RFC3339Nano), "remaining": "00:29:01"}}
	}
	at := time.Now()
	set("active", at.Add(90*time.Second))
	if a := e.Evaluate(s, id); len(a) != 2 || a[0].Value != "00:02" || a[1].Value != "00:02" || !slices.Contains(a[0].Dependencies, minuteKey) || e.Observes("panel.datetime") || e.NextMinute().IsZero() {
		t.Fatal(a)
	}
	if e.Observes("@keys") {
		t.Fatal("unexpected full-entity subscription")
	}
	// A restarted timer may still be active, with only finishes_at changing.
	set("active", at.Add(150*time.Second))
	if a := e.Evaluate(s, id); len(a) != 2 || a[0].Value != "00:03" || a[1].Value != "00:03" {
		t.Fatal(a)
	}
	set("active", at.Add(30*time.Second))
	e.minute = e.minute.Add(-time.Minute)
	if a := e.Evaluate(s); len(a) != 2 || a[0].Value != "00:01" || a[1].Value != "00:01" {
		t.Fatal(a)
	}
	set("paused", at)
	if a := e.Evaluate(s, id); len(a) != 2 || a[0].Value != "00:30" || !e.NextMinute().IsZero() {
		t.Fatal(a)
	}
	set("active", at.Add(-time.Second))
	if a := e.Evaluate(s, id); len(a) != 2 || a[0].Value != "00:00" || !e.NextMinute().IsZero() {
		t.Fatal(a)
	}
	s.States[id] = Entity{State: "active", Available: false, Attributes: map[string]any{"finishes_at": at.Add(time.Hour).Format(time.RFC3339Nano)}}
	if a := e.Evaluate(s, id); len(a) != 2 || a[1].Value != "missing" || !e.NextMinute().IsZero() {
		t.Fatal(a)
	}
}

func TestTimerRemainingDraft(t *testing.T) {
	var d DraftEngine
	src := js(`return helpers.timerRemaining(variables.id);`)
	src.Variables = map[string]any{"id": "timer.light"}
	doc := document(src)
	s := Snapshot{States: map[string]Entity{"timer.light": {State: "active", Available: true, Attributes: map[string]any{"finishes_at": time.Now().Add(90 * time.Second).Format(time.RFC3339Nano)}}}}
	if a, err := d.Evaluate(doc.Bindings, nil, s); err != nil || a[0].Value != "00:02" || d.NextMinute().IsZero() {
		t.Fatal(a, err)
	}
	d.engine.nodes[0].last = "stale"
	d.engine.minute = d.engine.minute.Add(-time.Minute)
	if a, err := d.Evaluate(doc.Bindings, nil, s); err != nil || a[0].Value != "00:02" {
		t.Fatal(a, err)
	}
	if a, err := d.Evaluate(doc.Bindings, nil, Snapshot{}); err != nil || a[0].Value != "--:--" || !d.NextMinute().IsZero() {
		t.Fatal(a, err)
	}
}
