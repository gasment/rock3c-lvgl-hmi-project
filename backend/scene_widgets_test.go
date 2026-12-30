package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/binding"
	"testing"
)

func TestWidgetRouting(t *testing.T) {
	g := testGateway(t)
	p := emptyProject()
	var d object
	json.Unmarshal(p.Layout, &d)
	d["scene_page"] = "home"
	d["html"] = `<div id="group"><span id="message">old</span><input id="range" type="range"><input id="toggle" type="checkbox"><progress id="meter"></progress><button id="go">Start</button><div id="arc" data-widget="arc"></div><div id="led" data-widget="led"></div><div id="trend" data-widget="chart"></div><input id="field"><div id="kb" data-widget="keyboard" data-input="field"></div></div>`
	d["css"] = `:root{--accent:#123456} #group{width:300px;height:240px}#message{color:var(--accent)} #go:active{background:red}`
	var defs []binding.Definition
	for i, entry := range [][4]string{{"message", "text", "string", "a"}, {"range", "value", "int", "b"}, {"toggle", "checked", "bool", "c"}, {"meter", "value", "int", "b"}, {"go", "disabled", "bool", "c"}, {"arc", "value", "int", "b"}, {"led", "value", "int", "b"}, {"trend", "value", "int", "b"}} {
		defs = append(defs, binding.Definition{ID: uint32(i + 1), Target: binding.Anchor{Page: "home", Widget: entry[0], Property: entry[1]}, Source: binding.Source{Mode: "entity", Entity: "panel." + entry[3], Type: entry[2]}})
	}
	d["bindings"] = defs
	p.Layout, _ = json.Marshal(d)
	if e := g.compileStyles(&p); e != nil {
		t.Fatal(e)
	}
	g.project = p
	plan, e := g.plan(subscription{Op: "subscribe", Generation: 1, Pages: []string{"home"}, Native: true})
	if e != nil {
		t.Fatal(e)
	}
	snap := binding.Snapshot{CSS: g.styleVariablesLocked(p), States: map[string]binding.Entity{"panel.a": {State: "Hello"}, "panel.b": {State: 32}, "panel.c": {State: true}}}
	f := plan.frame(snap, []string{"*"})
	if len(f.Values) != 10 || len(f.Errors) != 0 {
		t.Fatal(f)
	}
	snap.States["panel.a"] = binding.Entity{State: "Ready"}
	snap.CSS["--accent"] = "#aabbcc"
	g2 := plan.frame(snap, []string{"panel.a", "css:--accent"})
	if len(g2.Values) != 2 || g2.Scene != nil {
		t.Fatal(g2)
	}
	if dir := os.Getenv("HMI_SCENE_OUTPUT"); dir != "" {
		if e := writeJSON(filepath.Join(dir, "widgets.json"), []*wireFrame{f, g2}); e != nil {
			t.Fatal(e)
		}
	}
}
