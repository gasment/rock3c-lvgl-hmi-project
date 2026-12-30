package main

import (
	"fmt"
	"net"
	"rock3c_lvgl_hmi/backend/scene"
	"testing"
	"time"
)

// Keep the original 385 nodes and all 66 routes. Navigation is now only
// possible after the renderer event has gone through the real scheduler.
func actionBoardScene(t *testing.T, g *gateway) {
	t.Helper()
	cfg := map[string]map[string]any{}
	for i, id := range []string{"power", "system"} {
		c := map[string]any{}
		for _, event := range []string{"tap", "hold"} {
			c[event+"_action"] = []any{
				object{"action": "navigate", "navigation_path": id},
				object{"action": "set-css-variable", "variable": "--action-count", "scope": "session", "value": "[[[ return Number(cssVar('--action-count',0))+1; ]]]"},
				object{"action": "delay", "duration": 10},
				object{"action": "javascript", "code": "[[[ setCssVar('--last-event',trigger.kind); ]]]"},
			}
		}
		cfg[fmt.Sprintf("nav%d", i)] = c
	}
	var err error
	g.project.Actions, err = compileWidgetActions(cfg)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(g.project)
	if err != nil {
		t.Fatal(err)
	}
	g.project.Scene, err = scene.CompileInteractive(g.project.Layout, doc, interactionTable(g.project.Actions))
	if err != nil {
		t.Fatal(err)
	}
	if len(g.project.Scene.Views) != 2 || len(g.project.Scene.Handles) != 385 {
		t.Fatal("unexpected P6 layout")
	}
}

func setupActionBoard(t *testing.T, g *gateway, path string) {
	t.Helper()
	if err := g.initAutomation(t.Context()); err != nil {
		t.Fatal(err)
	}
	actionBoardScene(t, g)
	addMovieFixture(t,g)
	listener, err := net.Listen("unixpacket", path)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer listener.Close()
		b, err := g.attachActions(conn, 0)
		if err != nil {
			fmt.Println("ACTION_ATTACH", err)
			conn.Close()
			return
		}
		go g.serveActions(b)
		for n := 0; n < 30; {
			time.Sleep(25 * time.Millisecond)
			g.automation.mu.Lock()
			for n < len(g.actions.stats.Recent) {
				rec := g.actions.stats.Recent[n]
				n++
				g.mu.Lock()
				fmt.Printf("ACTION_RESULT n=%d source=%s event=%s steps=%d status=%s wait_ms=%d run_us=%d count=%s last=%s\n", n, rec.Source, rec.Event, rec.Step, rec.Status, rec.WaitMS, rec.RunUS, b.runtime.values["--action-count"], g.automationValues["--last-event"])
				g.mu.Unlock()
			}
			g.automation.mu.Unlock()
		}
	}()
}

func TestActionBoardCompile(t *testing.T) {
	g := testGateway(t)
	g.automation.document.Computed = statusVariables()
	saveTestScene(t, g, "../tests/p6", "0")
	actionBoardScene(t, g)
	if len(g.project.Scene.IDs) != 66 {
		t.Fatal("routes changed")
	}
}
