package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/binding"
	"strings"
	"testing"
)

func styleFixture(css string) project {
	p := emptyProject()
	var doc object
	json.Unmarshal(p.Layout, &doc)
	doc["css"] = css
	doc["pages"].(map[string]any)["home"].(map[string]any)["containers"] = []object{{"id": "card", "type": "blank", "yaml": "", "class": "card"}}
	p.Layout, _ = json.Marshal(doc)
	return p
}
func TestCornerStyleBinding(t *testing.T) {
	g := testGateway(t)
	p := styleFixture(":root{--corners:5px 6px}.card{border-radius:var(--corners)}")
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Pages: []string{"home"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	d := streamData{delta: haDelta{reset: true}}
	f := plan.frame(d.collect(g))
	ids := map[string]uint32{}
	for id, a := range f.Routes {
		ids[a.Property] = id
	}
	if len(ids) != 4 || f.Values[ids["radius_br"]] != int32(5) {
		t.Fatal(f)
	}
	v := "5px 8px 20px"
	g.mu.Lock()
	_, err = g.storeCSSVariableLocked("--corners", &v)
	g.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	f = plan.frame(d.collect(g))
	if f == nil || len(f.Values) != 3 || f.Values[ids["radius_bl"]] != int32(8) || f.Values[ids["radius_br"]] != int32(20) {
		t.Fatal(f)
	}
}

func TestNativeStyles(t *testing.T) {
	g := testGateway(t)
	p := styleFixture(`:root{--accent:#12345680}
 .card{width:75%;padding:4px 8px;border-radius:12px;display:grid;grid-template-columns:1fr 2fr;grid-template-rows:repeat(2,32px);background-color:var(--accent);font-size:14px; border:1px solid #abcdef;gap:2px}
 .card:active{opacity:.25}`)
	write := func(p project, preview bool, want int) {
		t.Helper()
		payload, _ := json.Marshal(p)
		w := httptest.NewRecorder()
		r := httptest.NewRequest("PUT", "/api/layout", bytes.NewReader(payload))
		if preview {
			g.previewStyles(w, r)
		} else {
			g.layout(w, r)
		}
		if w.Code != want {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	write(p, true, 200)
	write(styleFixture(".card{box-shadow: inset 1px 1px 1px red}"), false, 400)
	if g.project.Revision != 0 {
		t.Fatal("preview or failure committed")
	}
	write(p, false, 200)
	var saved project
	if err := readJSON(filepath.Join(g.data, "layout.json"), &saved); err != nil || saved.Styles == nil {
		t.Fatal(saved, err)
	}
	g.project = saved
	plan, e := g.plan(subscription{Op: "subscribe", Pages: []string{"home"}, Generation: 1, Revision: 1})
	if e != nil {
		t.Fatal(e)
	}
	d := streamData{delta: haDelta{reset: true}}
	frame := plan.frame(d.collect(g))
	var output strings.Builder
	var color uint32
	for id, a := range frame.Routes {
		state := a.State
		if state == "" {
			state = "default"
		}
		fmt.Fprintln(&output, a.Property, state, frame.Values[id])
		if a.Property == "bg_color" {
			color = id
		}
	}
	if frame.Values[color] != uint32(0x123456) || len(frame.Errors) != 0 {
		t.Fatal(frame)
	}
	if file := os.Getenv("HMI_NATIVE_STYLE_TEST"); file != "" {
		if e := os.WriteFile(file, []byte(output.String()), 0600); e != nil {
			t.Fatal(e)
		}
	}
	update := func(key, value string) *wireFrame {
		g.mu.Lock()
		_, e := g.storeCSSVariableLocked(key, &value)
		g.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		return plan.frame(d.collect(g))
	}
	if f := update("--other", "red"); f != nil {
		t.Fatal(f)
	}
	if f := update("--accent", "#abcdef80"); f == nil || len(f.Values) != 1 || f.Values[color] != uint32(0xabcdef) {
		t.Fatal(f)
	}
}
func TestCSSBinding(t *testing.T) {
	var defs []binding.Definition
	for i, src := range []binding.Source{
		{Mode: "css", Type: "string", Source: "var(--a, missing)"},
		{Mode: "template", Type: "color", Source: "[[[return 'var(--color)']]]"},
		{Mode: "static", Type: "int", Value: "var(--num)"},
		{Mode: "template", Type: "string", Source: "[[[return computed.shared]]]"},
		{Mode: "template", Type: "int", Source: "[[[return Number(helpers.css('var(--num)'))*2]]]"},
	} {
		defs = append(defs, binding.Definition{ID: uint32(i + 1), Target: binding.Anchor{Page: "home", Widget: fmt.Sprint(i), Property: "value"}, Source: src})
	}
	engine, e := binding.Compile(binding.Document{Version: 1, Bindings: defs}, []binding.Computed{{ID: "shared", Source: binding.Source{Mode: "css", Source: "var(--a, missing)", Type: "string"}}})
	if e != nil {
		t.Fatal(e)
	}
	s := binding.Snapshot{CSS: map[string]string{"--color": "#0fa", "--num": "12"}}
	v := engine.Evaluate(s)
	if len(v) != 5 || v[4].Value != int32(24) || v[0].Value != "missing" || v[1].Value != uint32(0x00ffaa) || v[2].Value != int32(12) || v[3].Value != "missing" {
		t.Fatal(v)
	}
	s.CSS["--a"] = "var(--num)"
	v = engine.Evaluate(s, "css:--a")
	if len(v) != 2 || v[0].Value != "12" || v[1].Value != "12" {
		t.Fatal(v)
	}
}
