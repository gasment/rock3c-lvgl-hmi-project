package binding

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func js(body string) Source {
	return Source{Mode: "template", Type: "string", Source: "[[[\n" + body + "\n]]]"}
}
func document(ss ...Source) Document {
	d := Document{Version: Version}
	for i, s := range ss {
		d.Bindings = append(d.Bindings, Definition{uint32(i + 1), Anchor{Page: "home", Widget: fmt.Sprint(i), Property: "text"}, s})
	}
	return d
}
func must(t testing.TB, d Document, c ...Computed) *Engine {
	t.Helper()
	e, err := Compile(d, c)
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func TestDynamic(t *testing.T) {
	x := js(`const id=states["panel.local"].state ? "panel.t" : "sensor."+variables.room;
 return hass.states[id]?.state ?? "--";`)
	x.Variables = map[string]any{"room": "bed"}
	e := must(t, document(x, Source{Mode: "static", Type: "color", Value: "#ff453a"}))
	s := Snapshot{States: map[string]Entity{"panel.local": {State: true}, "panel.t": {State: "22"}}}
	check := func(value string, change ...string) {
		t.Helper()
		r := e.Evaluate(s, change...)
		if len(r) == 0 || r[0].Value != value || r[0].Error != "" {
			t.Fatalf("%+v", r)
		}
		if len(change) == 0 && r[1].Value != uint32(0xff453a) {
			t.Fatal(r)
		}
	}
	check("22")
	s.States["panel.local"] = Entity{State: false}
	check("--", "panel.local")
	if r := e.Evaluate(s, "panel.t"); len(r) != 0 {
		t.Fatal(r)
	}
	s.States["sensor.bed"] = Entity{State: "23"}
	check("23", "sensor.bed")
	delete(s.States, "sensor.bed")
	check("--", "sensor.bed")
}

func TestRepeatedRealm(t *testing.T) {
	x := js("return [entity?.state,entity?.attributes.a?.[1],states.b?.state,theme.name].join('/');")
	x.Entity = "a"
	e := must(t, document(x, js("return typeof globalThis.privateValue;")))
	s := Snapshot{States: map[string]Entity{"a": {State: 1, Attributes: map[string]any{"a": []any{1, 2}}}, "b": {State: "ok"}}, Theme: map[string]any{"name": "dark"}}
	if got := e.Evaluate(s); got[0].Value != "1/2/ok/dark" || got[1].Value != "undefined" {
		t.Fatal(got)
	}
	delete(s.States, "a")
	s.Theme["name"] = "light"
	if got := e.Evaluate(s, "a", "@theme"); len(got) != 1 || got[0].Value != "//ok/light" {
		t.Fatal(got)
	}
	s.States["a"] = Entity{State: 3}
	if got := e.Evaluate(s, "a"); got[0].Value != "3//ok/light" {
		t.Fatal(got)
	}
}
func TestDirectAndJS(t *testing.T) {
	x := js("const {brightness:b}=entity.attributes; return `${b}` + ':' + helpers.state('panel.x') + ':' + config.tag + ':' + theme.name;")
	x.Entity = "light.test"
	x.Config = map[string]any{"tag": "ok"}
	d := Source{Mode: "entity", Type: "int", Entity: x.Entity, Path: "entity.attributes.rgb.1"}
	e := must(t, document(d, x, x, js(`return helpers.colorMix("#000000","#ffffff",0.5)`)))
	if e.nodes[1].expr.code != e.nodes[2].expr.code {
		t.Fatal("compiled twice")
	}
	s := Snapshot{States: map[string]Entity{x.Entity: {Attributes: map[string]any{"brightness": 23, "rgb": []any{0, 12, 34}}}, "panel.x": {State: "on"}}, Theme: map[string]any{"name": "dark"}}
	r := e.Evaluate(s)
	if r[0].Value != int32(12) || r[1].Value != "23:on:ok:dark" || r[3].Value != "#808080" {
		t.Fatalf("%+v", r)
	}
	if len(e.Evaluate(s, "@theme")) != 2 {
		t.Fatal("theme")
	}
	if r := e.Evaluate(s, "light.test"); len(r) != 2 || r[0].ID != 2 {
		t.Fatal(r)
	}
}
func TestComputed(t *testing.T) {
	c := Computed{"total_power", js(`return ["a","b"].map(id=>helpers.number(states[id]?.state)).reduce((a,b)=>a+b,0);`)}
	c.Type = "float"
	e := must(t, document(js("return computed.total_power.toFixed(1)"), js("return String(computed.total_power)")), c)
	s := Snapshot{States: map[string]Entity{"a": {State: "3"}, "b": {State: 2}}}
	r := e.Evaluate(s)
	if r[0].Value != "5.0" || r[1].Value != "5" {
		t.Fatal(r, e.ComputedErrors())
	}
	if len(e.Evaluate(s, "a")) > 0 {
		t.Fatal("unchanged computed")
	}
	s.States["b"] = Entity{State: 3}
	if r = e.Evaluate(s, "b"); len(r) != 2 || r[0].Value != "6.0" {
		t.Fatal(r)
	}
}
func TestIsolationAndTimeout(t *testing.T) {
	s := Snapshot{States: map[string]Entity{"a": {Attributes: map[string]any{"b": "ok"}}}}
	x := js("while(true){}")
	x.Fallback = "--"
	e := must(t, document(x, js(`states.a.attributes.b="bad";return "oops"`), js("return states.a.attributes.b"), js("return {};"), js("return Promise.resolve(1)"), js("return Object.keys(states).join(',')")))
	r := e.Evaluate(s)
	if !strings.Contains(r[0].Error, "超时") || r[0].Value != "--" || r[1].Error == "" || r[2].Value != "ok" || r[3].Error == "" || r[4].Error == "" || r[5].Value != "a" {
		t.Fatalf("%+v", r)
	}
	if !slices.Contains(r[5].Dependencies, "@keys") {
		t.Fatal(r)
	}
}
func TestErrors(t *testing.T) {
	for _, src := range []Source{js("return )"), {Mode: "entity", Type: "int", Entity: "a", Path: "entity.state()"}, {Mode: "template", Type: "bool", Source: "[[[ invalid"}, {Mode: "static", Type: "float", Value: math.NaN()}} {
		if _, err := Compile(document(src), nil); err == nil {
			t.Fatal(src)
		}
	}
	d := document(js("return 'a'"), js("return 'b'"))
	d.Bindings[1].Target = d.Bindings[0].Target
	if _, err := Compile(d, nil); err == nil {
		t.Fatal("duplicate")
	}
	e := must(t, document(js("return states.a.state ? states.b.state : states.c.state")))
	s := Snapshot{States: map[string]Entity{"a": {State: true}, "b": {State: "b"}}}
	e.Evaluate(s)
	s.States["a"] = Entity{State: false}
	r := e.Evaluate(s, "a")
	if r[0].Error == "" || !slices.Equal(r[0].Dependencies, []string{"a", "b", "c"}) {
		t.Fatal(r)
	}
	s.States["c"] = Entity{State: "c"}
	if r = e.Evaluate(s, "c"); r[0].Value != "c" || slices.Contains(r[0].Dependencies, "b") {
		t.Fatal(r)
	}
}
