package main

import (
	"encoding/json"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
	"testing"
	"time"
)

// Keep P6 HTML, 62 live readings, both cached views and their original anchors.
// Add the editor nodes only to the test gateway's in-memory compiled copy.
func visibilityFixture(t *testing.T, g *gateway, mode string) {
	t.Helper()
	if mode == "base" {
		return
	}
	gaps := map[string]int{"static": 0, "sync": 0, "step30": 30, "step80": 80}
	gap, ok := gaps[mode]
	if !ok {
		t.Fatal(mode)
	}
	var l scene.Layout
	if err := json.Unmarshal(g.project.Layout, &l); err != nil {
		t.Fatal(err)
	}
	page := l.Pages["status"]
	var initNodes func([]scene.Node)
	initNodes = func(nodes []scene.Node) {
		for i := range nodes {
			nodes[i].Options = make([]int32, 27)
			initNodes(nodes[i].Children)
		}
	}
	initNodes(page.Containers)
	doc := editor.Document{Version: 4}
	for i := 0; i < 64; i++ {
		id := fmt.Sprintf("vis_%d", i)
		cfg := fmt.Sprintf("x: %d\ny: %d\nwidth: 24\nheight: 14\nstyle: {background-color: '#38bdb1', border-radius: 4px}\nenterEffect: rise\nenterDistance: 8\nenterDuration: 320\nexitEffect: fade\nexitDuration: 280\nshow_container: {entity: panel.%s, equals: true}\n", 163+i%32*30, 728+i/32*24, id)
		if gap > 0 {
			cfg += fmt.Sprintf("visibilityMode: stagger\nvisibilityGroup: row%d\nstaggerMs: %d\n", i/8, gap)
		}
		doc.Children = append(doc.Children, editor.Element{UID: id, ID: id, Type: "blank", YAML: cfg})
	}
	raw, _ := json.Marshal(doc)
	add, err := editor.Lower(raw)
	if err != nil {
		t.Fatal(err)
	}
	page.Containers = append(page.Containers, add.Nodes...)
	var old struct{ CSS string }
	json.Unmarshal(g.project.Layout, &old)
	raw, _ = json.Marshal(object{"version": 4, "scene_page": "status", "pages": object{"status": page}, "css": old.CSS})
	g.project.Styles, err = csslv.Compile(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := range add.Bindings {
		add.Bindings[i].ID += 1000
		add.Bindings[i].Target.Page = "status"
	}
	g.project.EditorBindings = add.Bindings
	bindings, err := layoutBindings(g.project)
	if err != nil {
		t.Fatal(err)
	}
	g.project.Scene, err = scene.Compile(raw, bindings)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.project.Scene.IDs) != 130 {
		t.Fatal("visibility routes", len(g.project.Scene.IDs))
	}
}

// Keep original V4 loads by default. The sweep leaves 2.4s for startup,
// then hides and re-enters every population from one through sixteen.
func visSource(g *gateway, mode string, elapsed time.Duration) int {
	ms := int(elapsed.Milliseconds())
	stage := min(ms/12000, 4)
	count := []int{1, 8, 32, 64, 64}[stage]
	on := (ms%12000)/1200%2 == 0
	if stage == 4 {
		on = (ms/50)%2 == 0
	}
	switch os.Getenv("HMI_VIS_PROFILE") {
	case "limit16":
		count = []int{1, 4, 8, 16, 16}[stage]
	case "hold16":
		count = 16
	case "sweep":
		stage = min(ms/2400, 17)
		count = stage
		on = stage == 0 || stage == 17 || ms%2400 >= 1200
	}
	for i := 0; i < 64; i++ {
		g.system[fmt.Sprintf("panel.vis_%d", i)] = entity{mode == "static" || i >= count || on, object{}}
	}
	return stage
}
func traceStage(stage int) {
	var ts unix.Timespec
	unix.ClockGettime(unix.CLOCK_MONOTONIC, &ts)
	fmt.Printf("VIS_STAGE stage=%d at=%d\n", stage, ts.Nano()/1000)
}
func TestVisibilityFixture(t *testing.T) {
	g := testGateway(t)
	g.automation.document.Computed = statusVariables()
	saveTestScene(t, g, "../tests/p6", "0")
	visibilityFixture(t, g, "step30")
	p, err := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"status"}, Native: true})
	if err != nil {
		t.Fatal(err)
	}
	s := binding.Snapshot{CSS: g.styleVariablesLocked(g.project), States: map[string]binding.Entity{"panel.vis_0": {State: true}}}
	f := p.frame(s, []string{"*"})
	if f.Values[1001] != true || f.Values[1002] != false || len(f.Values) != 130 {
		t.Fatalf("missing values %v %v %d", f.Values[1001], f.Values[1002], len(f.Values))
	}
}
