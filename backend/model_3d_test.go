package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
)

func model3DTest(t *testing.T, data []byte, yaml string) (*gateway, editor.Document, project) {
	t.Helper()
	g, dir := resourceTestGateway(t)
	if err := os.WriteFile(filepath.Join(dir, "room.hmi3d"), data, 0600); err != nil {
		t.Fatal(err)
	}
	doc := editor.Document{Version: 4, Resources: "resources:\n  bedroom: {path: room.hmi3d}", Children: []editor.Element{{UID: "u", ID: "room", Type: "model_3d", YAML: yaml}}}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return g, doc, project{Layout: raw, Revision: 1}
}

func bedroom3DTest(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/private/Bedroom.live.hmi3d")
	if os.IsNotExist(err) && os.Getenv("HMI_MODEL3D_SCENE") == "" {
		t.Skip("optional M3–M5 bedroom fixture unavailable")
	}
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestModel3DScene(t *testing.T) {
	data := bedroom3DTest(t)
	g, doc, p := model3DTest(t, data, `src: bedroom
x: 50
y: 40
width: 700
height: 700
view: reverse
night: true
devices:
  ceiling:
    state: 'off'
    tap_action: &hit
      action: set-css-variable
      variable: --hit
      value: '[[[ return trigger.button.id + "-" + trigger.button.text; ]]]'
  bedside: {state: 'on', tap_action: *hit}
  ac: {state: cool, tap_action: *hit}
`)
	var nodes []scene.Node
	if err := g.compileScene(&p, &nodes); err != nil {
		t.Fatal(err)
	}
	m := nodes[0].Model3D
	if m == nil || m.Src != "bedroom" || m.View != "reverse" || !m.Hotspots || !slices.Equal(m.Devices, []string{"ac", "bedside", "ceiling"}) {
		t.Fatal(m)
	}
	hash := p.Scene.Resources[m.Src].Hash
	b, err := os.ReadFile(filepath.Join(g.resourceDir(), hash))
	if err != nil || !bytes.Equal(b, data) {
		t.Fatal("model cache", err)
	}
	if path := os.Getenv("HMI_MODEL3D_SCENE"); path != "" {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, hash), b, 0600); err != nil {
			t.Fatal(err)
		}
		t.Logf("scene %s, asset %s", path, hash)
	}
	saved, err := json.Marshal(p)
	if err != nil || len(saved) >= len(data) {
		t.Fatal("project persistence", err)
	}
	if err := json.Unmarshal(saved, &g.project); err != nil {
		t.Fatal(err)
	}
	if err := g.compileStyles(&g.project); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(p.Scene.Blob, g.project.Scene.Blob) {
		t.Fatal("scene changed on reload")
	}
	s := &editSession{}
	frame, err := s.build(context.Background(), g, doc)
	if err != nil || frame.Nodes[0].Model3D == nil || !slices.Equal(frame.Nodes[0].Model3D.Devices, m.Devices) {
		t.Fatal("preview differs", err)
	}
	done := make(chan error, 1)
	g.automation.mu.Lock()
	err = g.triggerButtonLocked(g.automation.device, p, "room", "tap", 2, 1, "left", func(err error) { done <- err })
	g.automation.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil || g.automationValues["--hit"] != "bedside-left" {
			t.Fatal(err, g.automationValues)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("tap timeout")
	}
}

func TestModel3DDynamic(t *testing.T) {
	data := bedroom3DTest(t)
	g, _, p := model3DTest(t, data, `src: bedroom
width: 700
height: 600
style: {padding: 12px}
night: var(--dark)
ambient_lux: {entity: panel.illuminance}
devices:
  ac:
    entity: var(--ac)
    tap_action: {action: toggle}
  bedside:
    entity: '[[[ return cssVar("--lamp"); ]]]'
    state: '[[[ return entity?.state === "on"; ]]]'
    tap_action: {action: toggle}
  ceiling:
    entity: var(--ceiling)
    state: var(--illumination)
    tap_action: {action: toggle}
`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	rt := &automationRuntime{panel: &panelActions{project: p}}
	snap := binding.Snapshot{CSS: map[string]string{"--dark": "true", "--ac": "climate.hvac", "--lamp": "light.a", "--ceiling": "light.b", "--illumination": "on"}, States: map[string]binding.Entity{
		illuminanceEntity: {State: 35.5, Available: true},
		"climate.hvac":    {State: "fan_only", Available: true},
		"light.a":         {State: "on", Available: true},
		"light.b":         {State: "off", Available: true},
	}}
	var frames []*wireFrame
	for i, keys := range [][]string{{"*"}, {"css:--lamp", "css:--ceiling", "css:--dark", "css:--illumination", illuminanceEntity}} {
		if i == 1 {
			snap.CSS["--lamp"], snap.CSS["--ceiling"] = "light.b", "light.a"
			snap.CSS["--dark"], snap.CSS["--illumination"] = "false", "off"
			snap.States[illuminanceEntity] = binding.Entity{State: 0, Available: true}
		}
		f := plan.frame(snap, keys)
		if f == nil || len(f.Errors) > 0 {
			t.Fatal(f)
		}
		frames = append(frames, f)
		values := map[string]string{}
		for id, a := range plan.routes {
			if a.Widget == "room" {
				values[a.Property] = fmt.Sprint(plan.values[id])
			}
		}
		if values["night"] != snap.CSS["--dark"] || values["model_state_0"] != "fan_only" || values["model_state_1"] != snap.CSS["--dark"] || values["model_state_2"] != snap.CSS["--illumination"] {
			t.Fatal(values)
		}
		for j, field := range []string{"--ac", "--lamp", "--ceiling"} {
			if got := rt.widgetProgram(*p.Actions["room"].Buttons[j].Tap).Entity; got != snap.CSS[field] {
				t.Errorf("item %d action target %q expected %q", j, got, snap.CSS[field])
			}
		}
	}
	// Export an optional fully simulated snapshot + deltas for the native
	// pbuffer regression. Each frame goes through the production panel-link codec.
	if path := os.Getenv("HMI_MODEL3D_FRAMES"); path != "" {
		snap.States["climate.hvac"] = binding.Entity{State: "off", Available: true}
		delete(snap.States, illuminanceEntity)
		last := plan.frame(snap, []string{"climate.hvac", illuminanceEntity})
		if last == nil || len(last.Errors) > 0 || len(last.Values) == 0 {
			t.Fatal("missing climate update", last)
		}
		frames = append(frames, last)
		buf, err := json.Marshal(frames)
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(path)
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, buf, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, p.Scene.Resources["bedroom"].Hash), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestModel3DAmbientLux(t *testing.T) {
	key := previewAddress(binding.Anchor{Widget: "room", Property: "ambient_level", Page: "root"})
	for _, tc := range []struct{ yaml, want string }{
		{"", ""},
		{"ambient_lux: 0", "0"},
		{"ambient_lux: 400", "100"},
		{"ambient_lux: 1000", "100"},
		{"ambient_lux: 2", "0"},
		{"ambient_level: 7.25", "7.25"},
		{"ambient_level: 155", "100"},
		{"ambient_level: {entity: panel.illuminance}", "18.125"},
		{"ambient_level: {entity: sensor.room, path: entity.attributes.lux}", "2.5"},
		{"ambient_level: var(--light-level, 0.25)", "0.25"},
		{"entity: sensor.room\nvariables: {gain: 2}\nambient_level: '[[[ return entity.attributes.lux * variables.gain; ]]]'", "5"},
		{"ambient_lux: '[[[ return null; ]]]'", "-1"},
		{"ambient_level: '[[[ return null; ]]]'", "-1"},
		{"ambient_level: '[[[ const id = \"panel.illuminance\"; if (!helpers.isLegal(id, float)) return null; const lux = Number(helpers.state(id)); return Math.max(0, Math.min(100, (lux - 2) * 100 / (131 - 2))); ]]]'", "12.5"},
	} {
		g, doc, p := model3DTest(t, tinyHMI3D(2), "src: bedroom\n"+tc.yaml)
		g.light = lightReadout{Filtered: new(18.125)}
		g.remote = map[string]entity{"sensor.room": {State: "on", Attributes: object{"lux": "2.50"}}}
		if err := g.compileStyles(&p); err != nil {
			t.Fatalf("%s: %v", tc.yaml, err)
		}
		f, err := (&editSession{}).build(t.Context(), g, doc)
		if err != nil {
			t.Fatalf("%s: %v", tc.yaml, err)
		}
		r, ok := f.Resolved[key]
		if ok != (tc.want != "") || ok && (r.Error != "" || r.Value != tc.want) {
			t.Errorf("%s: got %+v, want %q", tc.yaml, r, tc.want)
		}
		if bytes.Contains(p.Scene.Blob, []byte("ambient_level")) != ok {
			t.Fatalf("%s: native route differs from draft", tc.yaml)
		}
	}
}

func TestModel3DAmbientRecovery(t *testing.T) {
	g, _, p := model3DTest(t, tinyHMI3D(2), "src: bedroom\nnight: true\nambient_level: {entity: panel.illuminance}")
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: 1})
	if err != nil {
		t.Fatal(err)
	}
	var route uint32
	for id, a := range plan.routes {
		if a.Widget == "room" && a.Property == "ambient_level" {
			route = id
		}
	}
	snap := binding.Snapshot{States: map[string]binding.Entity{}}
	for i, tc := range []struct {
		state     any
		available bool
		want      string
	}{
		{nil, false, "-1"}, {0, true, "0"}, {0.25, true, "0.25"}, {0.25, false, "-1"},
		{"101.500", true, "100"}, {"unavailable", false, "-1"}, {30, true, "30"}, {-2, true, "-1"},
	} {
		key := illuminanceEntity
		if i == 0 {
			key = "*"
		} else {
			snap.States[key] = binding.Entity{State: tc.state, Available: tc.available}
		}
		frame := plan.frame(snap, []string{key})
		if frame == nil || frame.Values[route] != tc.want || len(frame.Errors) != 0 {
			t.Fatalf("step %d want %q, got %+v", i, tc.want, frame)
		}
	}
}

func TestModel3DValidation(t *testing.T) {
	for _, yaml := range []string{"src: none", "src: bedroom", "src: bedroom\nwidth: 90%\nheight: 300\nfitHeight: false", "src: bedroom\nhotspots: false\nview: default\ndevices: {test: {entity: none}}", "src: bedroom\ndevices: {test: {state: true}}"} {
		g, _, p := model3DTest(t, tinyHMI3D(2), yaml)
		if err := g.compileStyles(&p); err != nil {
			t.Errorf("unexpected rejection %s: %v", yaml, err)
		}
	}
	for _, yaml := range []string{
		"src: bedroom.hmi3d", "src: var(--src)", "src: missing", "src: none\nview: default",
		"src: bedroom\nview: reverse", "src: bedroom\nview: {yaw: 0}", "src: bedroom\nview: {yaw: 0, pitch: 16.99}",
		"src: none\nview: {yaw: 90, pitch: 60}", "src: bedroom\nreset_on_hide: 3",
		"src: bedroom\nauto_reset: {wrong: 1}", "src: bedroom\nauto_reset: {enabled: 1}",
		"src: bedroom\nauto_reset: {duration: 10001}", "src: bedroom\nauto_reset: {duration: -1}",
		"src: bedroom\nauto_reset: {delay: 3600001}", "src: bedroom\nauto_reset: {delay: 1.2}",
		"src: bedroom\nauto_reset: {easing: invalid}", "src: bedroom\nhotspots: 1", "src: bedroom\nnight: string",
		"src: bedroom\nambient_level: 0\nambient_lux: 0", "src: bedroom\nambient_level: -1",
		"src: bedroom\nambient_lux: -1", "src: bedroom\nambient_lux: true", "src: bedroom\nambient_lux: NaN",
		"src: bedroom\nambient_lux: {entity: not_an_id}", "src: bedroom\nambient_lux: 12lx",
		"src: bedroom\ndevices: {bad: {}}", "src: bedroom\ndevices: {test: {state: bogus}}",
		"src: bedroom\ndevices: {test: {entity: var(no), state: true}}",
		"src: bedroom\ndevices: {test: {hold_action: {action: toggle}}}", "src: bedroom\ntap_action: {action: toggle}",
		"src: bedroom\nwidth: auto", "src: bedroom\nheight: auto",
		"src: bedroom\nfitWidth: true", "src: bedroom\nfitHeight: true",
		"src: bedroom\nstyle: {width: auto}", "src: bedroom\nstyles: {container: {height: auto}}",
	} {
		g, doc, p := model3DTest(t, tinyHMI3D(2), yaml)
		if err := g.compileStyles(&p); err == nil {
			t.Errorf("saved invalid model: %s", yaml)
		}
		if _, err := (&editSession{}).build(context.Background(), g, doc); err == nil {
			t.Errorf("preview accepted invalid model: %s", yaml)
		}
	}
}

func TestModel3DRepeatedBudget(t *testing.T) {
	g, doc, _ := model3DTest(t, tinyHMI3D(2), "src: bedroom")
	for i := 1; i <= scene.MaxModelInstances; i++ {
		n := doc.Children[0]
		n.ID = fmt.Sprintf("room_%d", i)
		n.UID = n.ID
		doc.Children = append(doc.Children, n)
	}
	raw, _ := json.Marshal(doc)
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err == nil || !strings.Contains(err.Error(), "三维模型实例") {
		t.Fatal(err)
	}
	if _, err := (&editSession{}).build(context.Background(), g, doc); err == nil || !strings.Contains(err.Error(), "三维模型实例") {
		t.Fatal(err)
	}
}

func TestModel3DMatrixCoexistence(t *testing.T) {
	g, doc, _ := model3DTest(t, tinyHMI3D(2), `src: bedroom
night: '[[[ return false; ]]]'
disabled: true
devices:
  test:
    entity: light.a
    tap_action: {action: toggle}`)
	doc.Children = append(doc.Children, editor.Element{UID: "m", ID: "other", Type: "buttonmatrix", YAML: `rows:
  - - id: test
      text: switch
      tap_action: {action: toggle, entity: light.b}`})
	raw, _ := json.Marshal(doc)
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if string(p.Scene.Blob[:4]) != "SCN4" || p.Actions["other"].Buttons[0].Tap.Entity == p.Actions["room"].Buttons[0].Tap.Entity {
		t.Fatal("matrix and model actions collided")
	}
	var s editSession
	if _, err := s.build(t.Context(), g, doc); err != nil {
		t.Fatal(err)
	}
	if s.capacity.Usage["models"][0] != 1 || s.capacity.Usage["modelVertices"][0] != 3 || s.capacity.Usage["modelBytes"][0] != len(tinyHMI3D(2)) || s.capacity.Usage["bytes"][0] != len(p.Scene.Blob) {
		t.Fatal(s.capacity.Usage)
	}
}

func TestModel3DReadme(t *testing.T) {
	raw, err := os.ReadFile("editor/model_3d/README.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "```yaml\n")
	if len(examples) < 4 {
		t.Fatal("missing example")
	}
	snippet := func(i int) string {
		v, _, _ := strings.Cut(examples[i], "```")
		return v
	}
	g, doc, _ := model3DTest(t, bedroom3DTest(t), "")
	doc.Resources = strings.Replace(snippet(1), "model/Bedroom.live.hmi3d", "room.hmi3d", 1)
	if len(examples) < 8 {
		t.Fatal("missing ambient_level or camera examples")
	}
	g.light = lightReadout{Filtered: new(61.0)}
	for _, i := range []int{2, 3, 4, 6} {
		doc.Children[0].YAML = snippet(i)
		if i == 4 || i == 6 {
			doc.Children[0].YAML = "src: bedroom_3d\n" + snippet(i)
		}
		b, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		p := project{Layout: b}
		if err := g.compileStyles(&p); err != nil {
			t.Fatalf("example %d: %v", i, err)
		}
		frame, err := (&editSession{}).build(t.Context(), g, doc)
		if err != nil {
			t.Fatalf("example %d preview: %v", i, err)
		}
		if i == 4 {
			addr := previewAddress(binding.Anchor{Widget: "room", Property: "ambient_level", Page: "root"})
			if got := frame.Resolved[addr]; got.Value != "50" || got.Error != "" {
				t.Fatalf("expected 61 lx to produce 50%%, got %+v", got)
			}
		}
	}
}

func TestModel3DCamera(t *testing.T) {
	data := bedroom3DTest(t)
	g, doc, p := model3DTest(t, data, `src: bedroom
x: 50
y: 40
width: 700
height: 700
view: {yaw: -145, pitch: 34}
auto_reset: {enabled: true, delay: 500, duration: 600, easing: ease-in-out}
reset_on_hide: true
ambient_level: 50
devices:
  ceiling: {state: 'off', tap_action: &hit {action: set-css-variable, variable: --hit, value: ok}}
  bedside: {state: 'on', tap_action: *hit}
  ac: {state: 'off', tap_action: *hit}
`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	check := func(m *scene.ModelSpec) {
		t.Helper()
		if m == nil || m.Camera == nil || m.Camera.Yaw != -145 || m.Camera.Pitch != 34 || m.View != "" ||
			!m.ResetOnHide || m.AutoReset == nil || !m.AutoReset.Enabled || m.AutoReset.Delay != 500 ||
			m.AutoReset.Duration != 600 || m.AutoReset.Easing != "ease-in-out" {
			t.Fatalf("camera: %+v", m)
		}
	}
	check(p.Scene.Models["room"])
	if p.Scene.Handles["room"] != 1 {
		t.Fatal("missing room handle")
	}
	frame, err := (&editSession{}).build(t.Context(), g, doc)
	if err != nil {
		t.Fatal(err)
	}
	check(frame.Nodes[0].Model3D)
	saved, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(saved, &g.project); err != nil {
		t.Fatal(err)
	}
	if err = g.compileStyles(&g.project); err != nil {
		t.Fatal(err)
	}
	check(g.project.Scene.Models["room"])
	if !bytes.Equal(p.Scene.Blob, g.project.Scene.Blob) {
		t.Fatal("reloaded camera differs")
	}
	if path := os.Getenv("HMI_MODEL_CAMERA_SCENE"); path != "" {
		dir := filepath.Dir(path)
		if err = os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, p.Scene.Resources["bedroom"].Hash), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
