package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/binding"
	"testing"
	"time"
)

func saveTestScene(t *testing.T, g *gateway, dir, layers string) {
	t.Helper()
	load := func(name string) string {
		b, e := os.ReadFile(filepath.Join(dir, name))
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	p := statusFixture()
	p.Revision = 0
	var d object
	json.Unmarshal(p.Layout, &d)
	d["scene_page"] = "status"
	d["html"] = load("status-" + layers + ".html")
	d["css"] = load("status.css")
	p.Layout, _ = json.Marshal(d)
	payload, _ := json.Marshal(p)
	w := httptest.NewRecorder()
	start := time.Now()
	g.layout(w, httptest.NewRequest("PUT", "/api/layout", bytes.NewReader(payload)))
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if err := readJSON(filepath.Join(g.data, "layout.json"), &g.project); err != nil {
		t.Fatal(err)
	}
	s := g.project.Scene
	if s == nil || len(s.IDs) != 66 {
		t.Fatalf("bad scene %v", s != nil)
	}
	fmt.Printf("SCENE_SAVE layers=%s bytes=%d routes=%d elapsed_us=%d\n", layers, len(s.Blob), len(s.IDs), time.Since(start).Microseconds())
}
func TestSceneFixture(t *testing.T) {
	for _, l := range []string{"0", "1", "2"} {
		g := testGateway(t)
		g.automation.document.Computed = statusVariables()
		saveTestScene(t, g, "../tests/p6", l)
		plan, err := g.plan(subscription{Op: "subscribe", Generation: 1, Revision: 1, Pages: []string{"status"}, Native: true})
		if err != nil {
			t.Fatal(err)
		}
		f := plan.frame(binding.Snapshot{CSS: g.styleVariablesLocked(g.project)}, []string{"*"})
		if f.Scene == nil || len(f.Values) != 66 {
			t.Fatal(len(f.Values))
		}
		if dir := os.Getenv("HMI_SCENE_OUTPUT"); dir != "" {
			if err := writeJSON(filepath.Join(dir, "frame-"+l+".json"), f); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// This layout uses only built-in panel entities. Unlike the 10 Hz benchmark,
// it also works in an installation with no test feeder or computed variables.
func TestPanelLayoutExample(t *testing.T) {
	p := emptyProject()
	var doc object
	if e := json.Unmarshal(p.Layout, &doc); e != nil {
		t.Fatal(e)
	}
	doc["scene_page"] = "status"
	for k, name := range map[string]string{"html": "status-0.html", "css": "status.css"} {
		b, e := os.ReadFile(filepath.Join("../tests/p6", name))
		if e != nil {
			t.Fatal(e)
		}
		doc[k] = string(b)
	}
	doc["bindings"] = statusBindings(nil)
	p.Layout, _ = json.Marshal(doc)
	g := testGateway(t)
	compiled := p
	if e := g.compileStyles(&compiled); e != nil {
		t.Fatal(e)
	}
	if compiled.Scene == nil || len(compiled.Scene.IDs) != 65 {
		t.Fatal("invalid example")
	}
	if path := os.Getenv("HMI_EXPORT_PANEL_LAYOUT"); path != "" {
		if e := writeJSON(path, p); e != nil {
			t.Fatal(e)
		}
	}
}
