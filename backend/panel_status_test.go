package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPanelAttempt(t *testing.T) {
	g := &gateway{panel: panelRuntime{change: make(chan struct{}, 1), timeout: panelTimeout, grace: panelGrace}}
	g.beginPanelLocked("startup")
	p := g.panel
	if p.warning.Sub(p.started) != 180*time.Second || p.release.Sub(p.warning) != 30*time.Second {
		t.Fatal(p)
	}
	if !p.protected(p.warning) || !p.protected(p.release.Add(-1)) || p.protected(p.release) {
		t.Fatal("wrong release boundary")
	}
	g.project.Revision++
	g.beginPanelLocked("save")
	if g.panelPhase(p.task, "ready") || g.panel.revision != 1 || g.panel.phase != "loading" {
		t.Fatal("stale first frame released a new save")
	}
	if !g.panelPhase(g.panel.task, "ready") || g.panel.protected(time.Now()) || g.backlightRuntime.lastActivity.IsZero() {
		t.Fatal("missing handoff")
	}
	t.Setenv("HMI_PANEL_ACCEPTANCE", "")
	t.Setenv("HMI_SPLASH_TIMEOUT", "5s")
	if testDuration("HMI_SPLASH_TIMEOUT", panelTimeout) != panelTimeout {
		t.Fatal("test override affected production")
	}
}

func TestPanelProtectionAndIdle(t *testing.T) {
	g := testGateway(t)
	board := t.TempDir()
	for k, v := range map[string]string{"max_brightness": "100", "brightness": "40", "bl_power": "0"} {
		if err := os.WriteFile(filepath.Join(board, k), []byte(v), 0600); err != nil {
			t.Fatal(err)
		}
	}
	prefs := g.backlightPrefs
	prefs.Device, prefs.IdleSeconds = board, 2
	if err := g.saveBacklight(prefs); err != nil {
		t.Fatal(err)
	}
	g.panel = panelRuntime{change: make(chan struct{}, 1), timeout: panelTimeout, grace: panelGrace}
	g.beginPanelLocked("startup")
	at := g.panel.warning
	g.tickBacklight(at.Add(-time.Millisecond))
	g.panelPhase(g.panel.task, "failed")
	g.tickBacklight(at.Add(29 * time.Second))
	if state, _ := readInt(filepath.Join(board, "bl_power")); state != 0 {
		t.Fatal("blanked while protected")
	}
	g.panel.release = time.Now()
	g.panelPhase(g.panel.task, "expired")
	resume := g.backlightRuntime.lastActivity
	g.tickBacklight(resume.Add(time.Second))
	if state, _ := readInt(filepath.Join(board, "bl_power")); state != 0 {
		t.Fatal("did not reset idle clock")
	}
	g.tickBacklight(resume.Add(3 * time.Second))
	if state, _ := readInt(filepath.Join(board, "bl_power")); state != 4 {
		t.Fatal("idle not restored")
	}
}

func TestPanelRestartButton(t *testing.T) {
	g := testGateway(t)
	const id = "panel.lvgl_restart"
	if got := g.nativeStates()[id].Attributes["type"]; got != "button" {
		t.Fatalf("missing panel button: %v", got)
	}
	if err := g.localCommand(id, "button.press", nil); err != errPanelUnavailable {
		t.Fatalf("disabled panel: %v", err)
	}
	g.panel = panelRuntime{change: make(chan struct{}, 1), timeout: panelTimeout, grace: panelGrace, phase: "ready"}
	if err := g.localCommand(id, "switch.turn_on", nil); err == nil || g.panel.task != 0 {
		t.Fatal("invalid service restarted panel")
	}
	p := automationProgram{automationRule: automationRule{Scope: "device"}}
	if err := compileActionList(&p, object{"action": "call-service", "service": "button.press", "target": object{"entity_id": id}}); err != nil {
		t.Fatal(err)
	}
	if err := actionTestRun(t, g, p); err != nil {
		t.Fatal(err)
	}
	if g.panel.task != 1 || g.panel.reason != "restart" || g.panel.phase != "loading" ||
		g.panel.revision != g.project.Revision || !g.panel.protected(time.Now()) || len(g.panel.change) != 1 {
		t.Fatalf("restart did not schedule protected reload: %+v", g.panelStatus())
	}
	if err := g.native.saveEntityExposure([]string{id}); err != nil {
		t.Fatal(err)
	}
	items := g.native.items
	if len(items) != 1 || items[0].list != listButton || items[0].state != 0 {
		t.Fatalf("wrong native button: %+v", items)
	}
	if err := g.controlPanel("stop"); err != nil {
		t.Fatal(err)
	}
	g.native.apply(packet{buttonCommand, proto(nil).fixed(1, items[0].key)}, items)
	if g.panel.paused || g.panel.task != 3 || g.panel.reason != "restart" {
		t.Fatal("native button did not restart the stopped panel")
	}
	g.setTemporaryConsole(true)
	if err := g.localCommand(id, "button.press", nil); err != errPanelUnavailable || g.panel.task != 3 {
		t.Fatalf("temporary console guard: %v", err)
	}
}

func TestPanelDefaults(t *testing.T) {
	p := statusFixture()
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	doc.Bindings = statusBindings(doc.Bindings[62:])
	if len(doc.Bindings) != 64 || doc.Bindings[62].ID != 201 || doc.Bindings[63].ID != 202 {
		t.Fatal("saved labels lost")
	}
}
