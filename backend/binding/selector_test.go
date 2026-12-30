package binding

import (
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestEntitySelector(t *testing.T) {
	for _, src := range []string{"var(--chosen, light.first)", "[[[return cssVar('--chosen', variables.fallback);]]]", "[[[return computed.chosen;]]]"} {
		t.Run(src, func(t *testing.T) {
			text := js("return entity?.entity_id ?? 'missing';")
			text.Entity = src
			text.Variables = map[string]any{"fallback": "light.first"}
			direct := Source{Mode: "entity", Entity: src, Type: "int", Path: "entity.attributes.brightness"}
			doc := document(text, direct)
			doc.Bindings[1].Target = Anchor{Page: "home", Widget: "0", Property: "value"}
			var public []Computed
			if strings.Contains(src, "computed") {
				public = []Computed{{"chosen", js("return cssVar('--chosen', 'light.first');")}}
			}
			e := must(t, doc, public...)
			if len(e.selectors) != 1 {
				t.Fatal("expected one shared selector")
			}
			s := Snapshot{CSS: map[string]string{}, States: map[string]Entity{"light.first": {Attributes: map[string]any{"brightness": 20}}}}
			got := e.Evaluate(s)
			if len(got) != 2 || got[0].Value != "light.first" || got[1].Value != int32(20) || !e.Observes("css:--chosen") {
				t.Fatal(got)
			}
			s.CSS["--chosen"] = "light.second"
			got = e.Evaluate(s, "css:--chosen")
			if len(got) != 2 || got[0].Value != "missing" || got[1].Error == "" || e.Observes("light.first") || !e.Observes("light.second") {
				t.Fatal(got)
			}
			if r := e.Evaluate(s, "light.first"); len(r) > 0 {
				t.Fatal(r)
			}
			s.States["light.second"] = Entity{Attributes: map[string]any{"brightness": 90}}
			got = e.Evaluate(s, "light.second")
			if len(got) != 2 || got[0].Value != "light.second" || got[1].Value != int32(90) {
				t.Fatal(got)
			}
			s.CSS["--chosen"] = "invalid"
			got = e.Evaluate(s, "css:--chosen")
			if len(got) != 2 || got[0].Error == "" || got[1].Error == "" || e.Observes("light.second") {
				t.Fatal(got)
			}
			delete(s.CSS, "--chosen")
			got = e.Evaluate(s, "css:--chosen")
			if len(got) != 2 || got[0].Value != "light.first" || got[1].Value != int32(20) {
				t.Fatal(got)
			}
		})
	}
}
func TestEntitySelectorDraft(t *testing.T) {
	x := js("return entity?.state ?? 'NA';")
	x.Entity = "[[[return states['panel.choice']?.state ? 'var(--room)' : 'light.b';]]]"
	d := document(x)
	var draft DraftEngine
	for i, flag := range []bool{true, false, true, true} {
		s := Snapshot{CSS: map[string]string{"--room": "light.a"}, States: map[string]Entity{"panel.choice": {State: flag}, "light.a": {State: "on"}, "light.b": {State: "off"}}}
		if i == 3 {
			d.Bindings = slices.Clone(d.Bindings)
			d.Bindings[0].Entity = "var(--room)"
		}
		got, err := draft.Evaluate(d.Bindings, nil, s)
		want := must(t, d).Evaluate(s)
		if err != nil || !reflect.DeepEqual(got, want) || slices.Contains(got[0].Dependencies, "css:--room") != flag {
			t.Fatalf("got %v %v want %v", got, err, want)
		}
	}
	for _, invalid := range []string{"var(--broken", "var(foo)", "[[[return ; +;]]]", "[[[return true"} {
		if err := draft.ValidateWidget(nil, "button", invalid); err == nil {
			t.Fatal("invalid action-only selector", invalid)
		}
		d.Bindings[0].Entity = invalid
		if _, err := Compile(d, nil); err == nil {
			t.Fatal(invalid)
		}
	}
}

func TestEntitySelectorNone(t *testing.T) {
	for _, selector := range []string{"var(--src, none)", "[[[return cssVar('--src','none');]]]"} {
		x := js("return entity === undefined ? cssVar('--hint','--') : entity.state;")
		x.Entity = selector
		d := document(x, Source{Mode: "entity", Entity: selector, Type: "string"}, Source{Mode: "entity", Entity: selector, Type: "bool"})
		e := must(t, d)
		var draft DraftEngine
		for i, id := range []string{"", "light.a", "none", "light.b", "no_src", "none"} {
			s := Snapshot{CSS: map[string]string{}, States: map[string]Entity{"light.a": {State: "on"}, "light.b": {State: "off"}}}
			if id != "" {
				s.CSS["--src"] = id
			}
			got := e.Evaluate(s, "css:--src")
			edit, err := draft.Evaluate(d.Bindings, nil, s)
			// Direct bindings omit unchanged scalars from incremental patches:
			// both none and light.b are false, but only light.b is subscribed.
			if err != nil || len(edit) != 3 || len(got) < 2 || !reflect.DeepEqual(got, edit[:len(got)]) {
				t.Fatalf("%d: %v / %v %v", i, got, edit, err)
			}
			if id == "light.b" && (len(got) != 2 || !e.Observes(id)) {
				t.Fatal(got)
			}
			got = edit
			if id == "no_src" {
				if got[0].Error == "" {
					t.Fatal("must reject malformed IDs")
				}
				continue
			}
			for _, r := range got {
				if r.Error != "" {
					t.Fatal(r)
				}
			}
			if id == "none" || id == "" {
				if got[0].Value != "--" || got[1].Value != "" || got[2].Value != false || !e.Observes("css:--hint") || e.Observes("") || e.Observes("none") || e.Observes("light.a") || e.Observes("light.b") {
					t.Fatal(got)
				}
			} else if got[0].Value != s.States[id].State || got[2].Value != (id == "light.a") || e.Observes("css:--hint") {
				t.Fatal(got)
			}
		}
	}
	x := js("return entity === undefined ? 'unbound' : 'bound';")
	x.Entity = "none"
	got := must(t, document(x)).Evaluate(Snapshot{})
	if got[0].Value != "unbound" || len(got[0].Dependencies) != 0 {
		t.Fatal(got)
	}
}
