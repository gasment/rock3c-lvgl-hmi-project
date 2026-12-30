package binding

import (
	"reflect"
	"testing"
)

func TestDraftTracksExecutedSources(t *testing.T) {
	var draft DraftEngine
	defs := document(
		js(`return new Date("2026-12-01").toISOString();`),
		js(`return String(Date.parse("2026-12-01") + Date.UTC(2026, 0, 1));`),
		js(`return String(new Date().getTime());`),
		js(`return Date();`),
		js(`const clock=Date.now; return String(clock());`),
		js(`return String(Math["ran"+"dom"]());`),
		js(`return String(states.clock.state ? Date.now() : new Date(0).getUTCDate());`),
		js(`return "random Date";`),
	).Bindings
	snapshot := func(clock bool) Snapshot {
		return Snapshot{States: map[string]Entity{"clock": {State: clock}}}
	}
	for i, clock := range []bool{false, true, false, false} {
		if i == 3 {
			// Rebuild the draft graph without changing the first seven expressions.
			defs = append([]Definition(nil), defs...)
			defs[7].Source = js(`return "Date";`)
		}
		got, err := draft.Evaluate(defs, nil, snapshot(clock))
		if err != nil {
			t.Fatal(err)
		}
		for j, want := range []bool{false, false, true, true, true, true, clock, false} {
			n := draft.engine.nodes[j]
			if got[j].Error != "" || n.volatile != want || n.expr.realm != nil {
				t.Fatalf("pass %d slot %d: volatile=%v want=%v result=%+v", i, j, n.volatile, want, got[j])
			}
			deps := got[j].Dependencies
			if (j == 6 && !reflect.DeepEqual(deps, []string{"clock"})) || (j != 6 && len(deps) != 0) {
				t.Fatal(j, deps)
			}
		}
	}
}

func TestDraftCalendarReuse(t *testing.T) {
	var draft DraftEngine
	src := js(`const day = new Date(entity.attributes.days[0].date + "T00:00:00Z");
		day.setUTCDate(day.getUTCDate() + 1);
		return day.toISOString().slice(0,10);`)
	src.Entity = "sensor.daily"
	defs := document(src, js(`return String(states.other.state);`)).Bindings
	eval := func(days *countedDays, other, want string) {
		t.Helper()
		s := Snapshot{States: map[string]Entity{"sensor.daily": {Attributes: map[string]any{"days": days}}, "other": {State: other}}}
		got, err := draft.Evaluate(defs, nil, s)
		if err != nil || got[0].Value != want || got[1].Value != other {
			t.Fatal(got, err)
		}
	}
	days := &countedDays{data: `[{"date":"2026-11-30"}]`}
	eval(days, "initial", "2026-12-01")
	eval(days, "edit", "2026-12-01")
	if days.calls.Load() != 1 {
		t.Fatal("unrelated edit reread date array", days.calls.Load())
	}
	eval(&countedDays{data: `[{"date":"2026-12-31"}]`}, "update", "2027-01-01")
}

// Compare each cached result (including dependencies, IDs and fallback errors)
// against a fresh engine across changes to inputs and anchor ordering.
func TestDraftAgainstFreshEngine(t *testing.T) {
	var d DraftEngine
	defs := []Definition{
		{ID: 1, Target: Anchor{Page: "root", Widget: "a", Property: "text"}, Source: Source{Mode: "template", Type: "string", Source: "[[[return computed.total + cssVar('--unit');]]]"}},
		{ID: 2, Target: Anchor{Page: "root", Widget: "b", Property: "value"}, Source: Source{Mode: "static", Type: "float", Value: 3}},
		{ID: 3, Target: Anchor{Page: "root", Widget: "b", Property: "label"}, Source: Source{Mode: "template", Type: "string", Input: "value", InputVariable: "v", Source: "[[[return String(variables.v);]]]"}},
	}
	public := []Computed{{ID: "total", Source: Source{Mode: "template", Type: "float", Source: "[[[return states['sensor.a'].state;]]]", Fallback: 0}}}
	snap := Snapshot{CSS: map[string]string{"--unit": "W"}}
	check := func() {
		t.Helper()
		e, err := Compile(Document{Version: Version, Bindings: defs}, public)
		if err != nil {
			t.Fatal(err)
		}
		expected := e.Evaluate(snap)
		got, err := d.Evaluate(defs, public, snap)
		if err != nil || !reflect.DeepEqual(expected, got) {
			t.Fatalf("fresh %v, draft %v, error %v", expected, got, err)
		}
	}
	check()
	snap.States = map[string]Entity{"sensor.a": {State: 12, Available: true}}
	check()
	snap.CSS = map[string]string{"--unit": "kW"}
	defs = append([]Definition(nil), defs...)
	defs[1].Value = 7
	check()
	defs = append([]Definition{{Target: Anchor{Page: "root", Widget: "c", Property: "text"}, Source: Source{Mode: "static", Type: "string", Value: "first"}}}, defs...)
	for i := range defs {
		defs[i].ID = uint32(i + 1)
	}
	check()
	public = append([]Computed(nil), public...)
	public[0].Source.Source = "[[[return 9;]]]"
	check()
	defs = defs[1:]
	check()
}
