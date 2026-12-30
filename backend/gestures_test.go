package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/editor"
)

func swipeDoc(text string) swipeDocument {
	return swipeDocument{Tabs: []editor.Tab{{Name: "测试", Text: text}}}
}
func TestSwipeRules(t *testing.T) {
	doc := swipeDoc(`defaults: {edge_width: 24}
gestures:
  - id: fallback
    gesture: swipe_right
    action: {action: set-css-variable, variable: --winner, value: fallback}
  - id: selected
    page: first
    priority: 5
    gesture: swipe_right
    edge: left
    within: first
    exclude: [blocked]
    condition: {template: '[[[ return trigger.widget.id === "inner" && trigger.page === "first" && trigger.touch.dx === 90 && trigger.widget.ancestors[0] === "first"; ]]]'}
    action:
      - action: set-css-variable
        variable: --winner
        value: '[[[ return trigger.gesture.id + "-" + trigger.gesture.edge; ]]]'`)
	g := testGateway(t)
	interactiveFixture(t, g)
	g.project.swipeNodes["inner"] = widgetTrigger{ID: "inner", Type: "label", Ancestors: []string{"first"}}
	save := func(doc swipeDocument, method string, want int) {
		raw, _ := json.Marshal(doc)
		w := httptest.NewRecorder()
		g.gestureConfig(w, httptest.NewRequest(method, "/api/gestures", bytes.NewReader(raw)))
		if w.Code != want {
			t.Fatalf("save %d %s", w.Code, w.Body.String())
		}
	}
	save(doc, "POST", 200)
	if len(g.automation.swipes.Rules) > 0 {
		t.Fatal("validation applied")
	}
	save(doc, "PUT", 200)
	before := g.automation.swipes.Epoch
	bad := doc
	bad.Tabs = append(bad.Tabs, editor.Tab{Name: "重复", Text: doc.Tabs[0].Text})
	save(bad, "PUT", 400)
	if g.automation.swipes.Epoch != before {
		t.Fatal("invalid save applied")
	}
	for _, row := range []string{"gesture: left", "gesture: swipe_right, extra: 1", "gesture: swipe_right, min_distance: 12", "gesture: swipe_up, direction_ratio: 0", "gesture: swipe_up, condition: {entity: sensor.foo}", "gesture: swipe_right, edge: anywhere"} {
		save(swipeDoc("gestures: [{id: test, "+row+", action: {action: none}}]"), "POST", 400)
	}
	if err := g.loadSwipes(); err != nil {
		t.Fatal(err)
	}
	c := g.automation.swipes
	if len(c.Rules) != 2 || c.Rules[0].Width != 24 || c.Rules[0].ID != "selected" {
		t.Fatal("lost defaults or order")
	}
	v, _ := json.Marshal(c.view())
	if bytes.Contains(v, []byte("--winner")) || !bytes.Contains(v, []byte("min_distance")) {
		t.Fatal(string(v))
	}
	rt := newAutomationRuntime(nil, "session", true)
	s := swipeSample{Epoch: c.Epoch, X: 12, Y: 100, EndX: 102, EndY: 101, Duration: 200, Page: "first", Widget: "inner"}
	check := func(s swipeSample, want string) {
		done := make(chan error, 1)
		g.automation.mu.Lock()
		delete(rt.values, "--winner")
		err := g.swipeLocked(rt, g.project, s, 0, nil, func(err error) { done <- err })
		g.automation.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("scheduler timeout")
		}
		if rt.values["--winner"] != want {
			t.Fatalf("got %v want %s", rt.values, want)
		}
	}
	check(s, "selected-left")
	g.project.swipeNodes["blocked"] = widgetTrigger{ID: "blocked", Ancestors: []string{"inner", "first"}}
	s.Hit = "blocked"
	check(s, "fallback")
	s.Hit = ""
	s.EndX++
	check(s, "fallback")
	s.EndX--
	s.X = 24
	check(s, "fallback")
	s.Popup = "dialog"
	check(s, "")
	s.Popup = ""
	s.Duration = 700
	check(s, "")
	s.Duration = 300
	s.EndY = 200
	check(s, "")
}

func swipeFixture(t *testing.T) *gateway {
	g := &gateway{data: t.TempDir(), backlightPrefs: defaultBacklightSettings("")}
	if err := g.initAutomation(t.Context()); err != nil {
		t.Fatal(err)
	}
	var pages []editor.Element
	for i, id := range []string{"first", "second"} {
		page := editor.Element{UID: id, ID: id, Type: "blank", YAML: fmt.Sprintf("action_role: page\nwidth: 1280\nheight: 800\nenterEffect: fade\nenterDuration: 200\nexitEffect: fade\nexitDuration: 200\nstyles: {container: {background: '%s', padding: 0px}}", []string{"#0b4166", "#146645"}[i])}
		area := id + "_area"
		page.YAML += "\ntouch: {gesture: block}"
		page.Children = []editor.Element{{UID: area, ID: area, Type: "blank", YAML: "touch: {gesture: allow}\nx: 60\ny: 120\nwidth: 1160\nheight: 560\nstyles: {container: {background: '#264578', border-radius: 30px}}\ntap_action: {action: none}\nhold_action: {action: none}"}}
		pages = append(pages, page)
	}
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: pages})
	g.project = project{Revision: 1, Layout: raw}
	if err := g.compileStyles(&g.project); err != nil {
		t.Fatal(err)
	}
	c, err := compileSwipes(swipeDoc(`gestures:
  - id: next
    gesture: swipe_left
    page: first
    within: first
    target: first_area
    condition: true
    action: {action: navigate, navigation_path: /second}
  - id: prev
    gesture: swipe_right
    page: second
    target: second_area
    action: {action: navigate, navigation_path: /first}
`))
	if err != nil {
		t.Fatal(err)
	}
	c.Epoch = 2
	g.automation.swipes = c
	return g
}
func TestSwipeFixture(t *testing.T) {
	g := swipeFixture(t)
	if g.project.swipeNodes["first"].policy != "block" || g.project.swipeNodes["first_area"].policy != "allow" {
		t.Fatal("lost child policy")
	}
}

// Opt-in isolated DRM harness. No production gateway, layout, hardware
// controllers or HA clients. Feed monotonic evdev frames on a private pipe.
func TestSwipeBoard(t *testing.T) {
	renderer := os.Getenv("T6_RENDERER")
	if renderer == "" {
		t.Skip("manual board fixture")
	}
	g := swipeFixture(t)
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer child.Close()
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer g.detachActions(b)
	go g.serveActions(b)
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer rd.Close()
	defer wr.Close()
	cmd := exec.CommandContext(t.Context(), renderer, "--drm", os.Getenv("T6_CARD"), "60")
	cmd.ExtraFiles = []*os.File{child, rd}
	cmd.Env = append(os.Environ(), "HMI_BINDING_PIPE=1", "HMI_ACTION_FD=3", "LVGL_TEST_TOUCH=1", "LVGL_TEST_TOUCH_DEV=/proc/self/fd/4", "HMI_TRACE_FRAMES=1", "HMI_NATIVE_SCENE=1", "LVGL_TEST_GPU_ROTATE=270", "LVGL_TEST_NVG_ANTIALIAS=1", "LVGL_TEST_STATUS_LIVE=1", "LVGL_TEST_STATUS_LAYERS=double")
	// Commit initial visibility using the same zero-route binding frame as the gateway.
	stream, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if _, err = stream.Write(g.project.Scene.Blob); err != nil {
		t.Fatal(err)
	}
	if _, err = stream.Write(make([]byte, 20)); err != nil {
		t.Fatal(err)
	}
	child.Close()
	rd.Close()
	start := time.Now()
	emit := func(kind, code uint16, value int) {
		var event [24]byte
		binary.LittleEndian.PutUint16(event[16:], kind)
		binary.LittleEndian.PutUint16(event[18:], code)
		binary.LittleEndian.PutUint32(event[20:], uint32(value))
		if _, err := wr.Write(event[:]); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 30; i++ {
		time.Sleep(time.Until(start.Add(time.Duration(1+i*2) * time.Second)))
		for j := 0; j <= 8; j++ {
			x := 880 - 60*j
			if i%2 == 1 {
				x = 1280 - x
			}
			emit(3, 53, 399)
			emit(3, 54, x)
			if j == 0 {
				emit(1, 330, 1)
			}
			emit(0, 0, 0)
			time.Sleep(16 * time.Millisecond)
		}
		emit(1, 330, 0)
		emit(0, 0, 0)
		time.Sleep(350 * time.Millisecond)
		g.automation.mu.Lock()
		page := b.runtime.values[automationPage]
		fmt.Printf("T6 step=%d page=%s completed=%d failed=%d\n", i+1, page, g.actions.stats.Completed, g.actions.stats.Failed)
		g.automation.mu.Unlock()
		if page != []string{"second", "first"}[i%2] {
			t.Errorf("navigation failed at %d", i+1)
			if i == 0 {
				return
			}
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	g.automation.mu.Lock()
	defer g.automation.mu.Unlock()
	count := 0
	for _, r := range g.actions.stats.Recent {
		if strings.HasPrefix(r.Source, "gesture:") {
			count++
			fmt.Printf("T6_ACTION source=%s us=%d status=%s\n", r.Source, r.RunUS, r.Status)
		}
	}
	if count != 30 || g.actions.stats.Failed != 0 || g.actions.stats.Completed != 45 {
		t.Fatal(g.actions.stats)
	}
}
