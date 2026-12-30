package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestLineChartScene(t *testing.T) {
	g := testGateway(t)
	build := func(config string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "chart", ID: "trend", Type: "line_chart", YAML: config}}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	const config = `width: 240
height: 140
min: 0
max: 10
range:
  padding_top: '[[[ return "15%"; ]]]'
  padding_bottom: var(--bottom)
  step: '[[[ return entity.state == null ? null : 3; ]]]'
binding: panel.runtime
variables: {offset: 1}
layout: {gap: auto}
styles:
  container: {padding: 20px, background: '#ffffff'}
  x_axis: {color: '#000000', width: 2}
  line:
    color: '#dd0000'
    width: 4
    line_3: {color: '#0000dd'}
  point: {size: 8}
  state: {font-size: 14px, transform: translateX(2px)}
points:
  - value: 5
    value_line_3: 8
    state_display: '[[[ return variables.point_value.toFixed(1); ]]]'
  - value: '[[[ return entity.state == null ? null : Number(entity.state)+variables.offset; ]]]'
    value_line_3: 8
    styles:
      point_line_1:
        color: '[[[ return variables.point_value === 5 ? "var(--accent)" : "black"; ]]]'
      line_3: {color: '#ff00dd'}
    state_display_line_1: '[[[ return variables.point_value?.toFixed(1); ]]]'
  - {value: 5, value_line_3: 8}
  - {value: 3, value_line_1: null, value_line_3: null}
  - {value: 1, value_line_3: 2}
`
	p, err := build(config)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	engine, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.project = p
	g.mu.Unlock()
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Generation: 1, Pages: []string{p.Scene.Page}, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: map[string]string{"--accent": "#00dd00", "--bottom": "2.5"}, States: map[string]binding.Entity{}}
	var packet bytes.Buffer
	packet.Write(p.Scene.Blob)
	for i, v := range []any{4, nil, 0} {
		snap.States["panel.runtime"] = binding.Entity{State: v}
		frame := plan.frame(snap, []string{"panel.runtime"})
		if frame == nil || len(frame.Errors) > 0 {
			t.Fatalf("native subscription %v", frame)
		}
		got := map[string]any{}
		values := map[uint32]string{}
		for _, r := range engine.Evaluate(snap, "panel.runtime") {
			key := doc.Bindings[r.ID-1].Target.Property
			if r.Error != "" {
				t.Fatalf("%s %s", key, r.Error)
			}
			got[key] = r.Value
			if strings.HasPrefix(key, "chart_") {
				values[r.ID], _ = r.Value.(string)
			}
		}
		for id, raw := range frame.Values {
			if key := plan.routes[id].Property; strings.HasPrefix(key, "chart_") && raw != values[id] {
				t.Errorf("native %s %v, editor %v", key, raw, values[id])
			}
		}
		if i == 0 && (got["chart_0_range_padding_top"] != "15%" || got["chart_0_range_padding_bottom"] != "2.5") {
			t.Fatal(got)
		}
		if got["chart_0_range_step"] != []string{"3", "", "3"}[i] {
			t.Fatal(got)
		}
		if i == 0 && (got["chart_0_state"] != "5.0" || got["chart_5_state"] != "8.0") {
			t.Fatal(got)
		}
		if got["chart_1_value"] != []string{"5", "", "1"}[i] || got["chart_1_state"] != []string{"5.0", "", "1.0"}[i] || got["chart_1_point_color"] != []string{"#00dd00ff", "#000000ff", "#000000ff"}[i] {
			t.Fatal(got)
		}
		var body bytes.Buffer
		count := uint32(0)
		for slot, id := range p.Scene.IDs {
			if text, ok := frame.Values[id].(string); ok {
				binary.Write(&body, binary.LittleEndian, []uint32{uint32(slot), uint32(len(text) + 1)})
				body.WriteString(text)
				count++
			}
		}
		binary.Write(&packet, binary.LittleEndian, count)
		packet.Write(body.Bytes())
	}
	single, err := build(`width: 200
height: 160
min: 0
max: 10
layout: {gap: 100px}
show_state: true
styles:
  container: {background: white, padding: 16px}
  x_axis: {width: 0}
  point: {color: '#ff0000'}
  name: {color: black, transform: translateX(30px)}
  state: {color: black}
points:
  - {name: Day, value: 5, state_display: "25"}`)
	if err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("CHART_SCENE"); out != "" {
		if err := os.WriteFile(out, packet.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out+".single", single.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"range: 1", "range: {foo: 1}", "range: {padding_top: -1%}", "range: {padding_bottom: 1px}", "range: {step: 0}", "range: {step: -1}", "range: {step: 10%}", "range: {step: NaN}", "point_count: 0", "point_count: 129", "points: [0]", "points: [{value_line_0: 2}]", "min: 2\nmax: 1", "layout: {gap: -3}", "styles: {line: {size: 3}}", "points: [{value: 3,styles: {state: {font: unknown_font}}}]", "points: [{value: '[[[ return (; ]]]'}]", "point_count: 1\npoints: [null,null]"} {
		if _, err := build(bad); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	series := "points:\n  - &p\n"
	for i := 1; i <= 16; i++ {
		series += fmt.Sprintf("    value_line_%d: %d\n", i, i)
	}
	if _, err := build(series + strings.Repeat("  - *p\n", 127)); err != nil {
		t.Fatal(err)
	}
	if _, err := build(series + "    value_line_17: 0"); err == nil {
		t.Fatal("17 lines")
	}
}

// Check the actual YAML published with the Qt editor, including the
// multiline Object.keys(...).sort().slice(...).at(...) example.
func TestLineChartQtExamples(t *testing.T) {
	g, dir := resourceTestGateway(t)
	md, err := os.ReadFile("testdata/line-chart.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(strings.ReplaceAll(string(md), "\r", ""), "```yaml\n")
	if len(blocks) != 4 {
		t.Fatalf("expected three Qt examples, found %d", len(blocks)-1)
	}
	for i, block := range blocks[1:] {
		config, _, _ := strings.Cut(block, "\n```")
		resources := ""
		if strings.Contains(config, "font: ha_light") {
			if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
				continue
			}
			font, e := os.ReadFile("testdata/private/font/HarmonyOS_Sans_SC_Regular.ttf")
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(dir+"/ha.ttf", font, 0600); e != nil {
				t.Fatal(e)
			}
			resources = "resources: {ha_light: {path: ha.ttf}}"
		}
		raw, _ := json.Marshal(editor.Document{Version: 4, Resources: resources, Children: []editor.Element{{UID: "qt", ID: "qt", Type: "line_chart", YAML: config}}})
		p := project{Layout: raw}
		if err := g.compileStyles(&p); err != nil {
			t.Fatalf("Qt %d: %v", i, err)
		}
		doc, err := layoutBindings(p)
		if err != nil {
			t.Fatal(err)
		}
		e, err := binding.Compile(doc, nil)
		if err != nil {
			t.Fatal(err)
		}
		values := map[string]any{}
		for _, r := range e.Evaluate(binding.Snapshot{States: map[string]binding.Entity{"sensor.daily_power": {Attributes: map[string]any{"detail": map[string]any{"2026-01-02": 21.25}}}}}) {
			if r.Error != "" {
				t.Fatalf("Qt %d: %s", i, r.Error)
			}
			values[doc.Bindings[r.ID-1].Target.Property] = r.Value
		}
		if i == 2 && (values["chart_5_name"] != "01-02" || values["chart_5_state"] != "21.25" || values["chart_0_value"] != "") {
			t.Fatal(values)
		}
	}
}

func TestLineChartRange(t *testing.T) {
	g := testGateway(t)
	var charts []editor.Element
	// The same geometry is checked in tests/editor.c and tests/editor.mjs.
	for i, tc := range []struct{ bounds, options, low, high string }{
		{"", "padding_top: 15%, padding_bottom: 3, step: 5", "12", "22"},
		{"min: 2", "padding_top: 15%, padding_bottom: 3, step: 5", "12", "22"},
		{"max: 23", "padding_top: 10, padding_bottom: 10%, step: 5", "12", "22"},
		{"", "step: 5", "-12", "-2"},
		{"", "step: 0.1", "0.3", "0.6"},
		{"", "padding_top: 50%, padding_bottom: 50%", "20", "20"},
	} {
		id := fmt.Sprintf("range_%d", i)
		config := fmt.Sprintf(`x: %d
y: 0
width: 200
height: 240
%s
range: {%s}
styles:
  container: {padding: 20px, background: white}
  x_axis: {width: 0}
  line: {width: 4, color: '#dd0000', line_2: {color: '#0000dd'}}
points:
  - &day {value: %s, value_line_2: %s}
  - *day`, i*210, tc.bounds, tc.options, tc.low, tc.high)
		charts = append(charts, editor.Element{UID: id, ID: id, Type: "line_chart", YAML: config})
	}
	raw, err := json.Marshal(editor.Document{Version: 4, Children: charts})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("CHART_SCENE"); out != "" {
		if err := os.WriteFile(out+".range", p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLineChartPlacement(t *testing.T) {
	config := func(parent, child string) (editor.Result, error) {
		chart := editor.Element{UID: "chart", ID: "chart", Type: "line_chart", YAML: child}
		other := editor.Element{UID: "box", ID: "box", Type: "blank"}
		box := editor.Element{UID: "parent", ID: "parent", Type: "blank", YAML: parent, Children: []editor.Element{other, chart}}
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{box}})
		return editor.Lower(raw)
	}
	result, err := config("layoutMode: flex", "styles: {flex_item: {order: -2}}")
	if err != nil {
		t.Fatal(err)
	}
	if result.Nodes[0].Children[0].ID != "chart" {
		t.Fatal("unexpected flex order")
	}
	child := "styles: {flex_item: {order: -2, align-self: center, justify-self: flex-end}}"
	if _, err := config("layoutMode: flex", child); err == nil || !strings.Contains(err.Error(), "Grid") {
		t.Fatal(err)
	}
	result, err = config("layoutMode: grid\nlayout: {columns: 2}", child)
	if err != nil {
		t.Fatal(err)
	}
	style := result.Nodes[0].Children[0].Style
	if !strings.Contains(style, "justify-self:end") || !strings.Contains(style, "align-self:center") {
		t.Fatal(style)
	}
}

func TestLineChartExamples(t *testing.T) {
	md, err := os.ReadFile("editor/line_chart/README.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(strings.ReplaceAll(string(md), "\r", ""), "```yaml\n")
	if len(blocks) != 3 {
		t.Fatal(len(blocks))
	}
	g := testGateway(t)
	for _, block := range blocks[1:] {
		cfg, _, _ := strings.Cut(block, "\n```")
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "example", ID: "chart", Type: "line_chart", YAML: cfg}}})
		p := project{Layout: raw}
		if err := g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		doc, err := layoutBindings(p)
		if err != nil {
			t.Fatal(err)
		}
		e, err := binding.Compile(doc, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range e.Evaluate(binding.Snapshot{States: map[string]binding.Entity{"sensor.daily_readings": {Attributes: map[string]any{"detail": []any{map[string]any{"date": "Mon", "value": 22}}}}}}) {
			if r.Error != "" {
				t.Fatal(r.Error)
			}
		}
	}
}

func TestLineChartQtTemplates(t *testing.T) {
	g := testGateway(t)
	config := `entity: sensor.power
variables: {days: 3}
show_state: true
show_container: '[[[ return variables.days === 3 && entity.attributes.detail.length === 3; ]]]'
styles:
  container:
    padding: '[[[ return variables.days + "px"; ]]]'
  line:
    - color: '#555'
    - line_9: {color: var(--accent)}
points:
  - &daily
    name: '[[[ return variables.point_index + "-" + variables.line_index; ]]]'
    value_line_9: '[[[ return entity?.attributes?.detail?.[variables.point_index] ?? null; ]]]'
    state_display: '[[[ return variables.point_value?.toFixed(2); ]]]'
    show_state_line_9: '[[[ return variables.point_index < variables.days; ]]]'
  - *daily
  - *daily
`
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "c", ID: "chart", Type: "line_chart", YAML: config}}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	e, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: map[string]string{"--accent": "rgba(100,0,0,0.5)"}, States: map[string]binding.Entity{"sensor.power": {Attributes: map[string]any{"detail": []any{0, 12.345, "unavailable"}}}}}
	got := map[string]any{}
	for _, r := range e.Evaluate(snap) {
		if r.Error != "" {
			t.Fatal(r)
		}
		if a := doc.Bindings[r.ID-1].Target; a.Widget == "chart" {
			got[a.Property] = r.Value
		}
	}
	if fmt.Sprint(got["pad_top"]) != "3" || got["visible"] != true || got["chart_0_state"] != "0.00" || got["chart_1_state"] != "12.35" || got["chart_2_value"] != "" || got["chart_1_name"] != "1-9" || got["chart_0_line_color"] != "#64000080" {
		t.Fatal(got)
	}
	snap.CSS["--accent"] = "#ff0000"
	if out := e.Evaluate(snap, "css:--accent"); len(out) != 3 || out[0].Value != "#ff0000ff" {
		t.Fatal(out)
	}
}
