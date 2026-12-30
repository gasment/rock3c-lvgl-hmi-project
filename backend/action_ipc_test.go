package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"
)

func interactiveFixture(t *testing.T, g *gateway) {
	t.Helper()
	var children []object
	for i, c := range []string{
		`action_role: page
tap_action:
  - if:
      condition: {variable: --hmi-current-page, value: first}
      then:
        - action: open-popup
          popup: menu
        - set_css_variable: {scope: session, variable: --opened, value: true}
hold_action:
  - condition: {variable: --opened, value: true}
  - action: navigate
    navigation_path: /second`,
		"action_role: page\ntap_action: {action: open-popup, popup: dialog}",
		"top: true\naction_role: popup\ntap_action: {action: close-popup}",
	} {
		id := []string{"first", "second", "menu"}[i]
		children = append(children, object{"type": "blank", "id": id, "uid": id, "yaml": c})
	}
	dialog := object{"type": "popup", "id": "dialog", "uid": "dialog", "yaml": `mask: {color: '#112233', opacity: 0.5, blur: 8px}
close_on_mask: true
x: 50%
y: 50%
enterEffect: left
enterDuration: 100
enterDistance: 60
exitEffect: fade
exitDuration: 160
show_container: '[[[ return states["panel.backlight"]?.state === "on"; ]]]'`}
	mixed := object{"type": "popup", "id": "mixed", "uid": "mixed", "yaml": `x: 33%
y: 80
width: 501
height: 301
mask: {blur: 8px}
show_container: '[[[ return states["panel.backlight"]?.state === "off"; ]]]'`}
	raw, _ := json.Marshal(object{"version": 4, "children": children, "popups": []object{dialog, mixed}})
	p := project{Layout: raw, Revision: 1}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.project = p
	g.mu.Unlock()
}

func TestActionNative(t *testing.T) {
	bin := os.Getenv("HMI_ACTION_TEST")
	if bin == "" {
		t.Skip("run tests/actions/check.sh")
	}
	g := testGateway(t)
	interactiveFixture(t, g)
	c, err := compileSwipes(swipeDoc(`gestures:
  - {id: normal, gesture: swipe_right, edge: left, action: {action: none}}
  - {id: modal, gesture: swipe_down, popup: dialog, target: dialog, action: {action: none}}
`))
	if err != nil {
		t.Fatal(err)
	}
	c.Epoch = 2
	g.automation.swipes = c
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer g.detachActions(b)
	go g.serveActions(b)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.ExtraFiles = []*os.File{child}
	defer child.Close()
	cmd.Env = append(os.Environ(), "HMI_ACTION_FD=3")
	input := bytes.NewBuffer(bytes.Clone(g.project.Scene.Blob))
	for _, visible := range []uint32{0, 1, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0, 1, 0} {
		if err := binary.Write(input, binary.LittleEndian, [3]uint32{0, 0, visible}); err != nil {
			t.Fatal(err)
		}
	}
	for _, edge := range [][3]uint32{{0, 0, 1}, {1, 0, 1}, {1, 0, 0}} {
		if err := binary.Write(input, binary.LittleEndian, edge); err != nil {
			t.Fatal(err)
		}
	}
	cmd.Stdin = input
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Log(string(out))
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return len(g.actions.active) == 0 && len(g.actions.stats.Recent) == 7
	})
	g.automation.mu.Lock()
	defer g.automation.mu.Unlock()
	if g.actions.stats.Completed != 7 || b.runtime.values[automationPage] != "second" || b.runtime.values["--opened"] != "true" {
		t.Fatal(g.actions.stats)
	}
}

func TestDevicePopupAction(t *testing.T) {
	g := testGateway(t)
	interactiveFixture(t, g)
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
	p := automationProgram{automationRule: automationRule{ID: "auto_modal", Mode: "single", Scope: "device"}}
	if err := compileActionList(&p, []any{object{"action": "open-popup", "popup": "dialog"}, object{"action": "close-popup"}}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for _, want := range []actionPacket{{actionOpen, 4}, {actionClose, 0}} {
			var packet actionPacket
			if err := binary.Read(child, binary.LittleEndian, &packet); err != nil {
				done <- err
				return
			}
			if packet[0] != want[0] || packet[1] != want[1] {
				done <- os.ErrInvalid
				return
			}
			if err := binary.Write(child, binary.LittleEndian, actionPacket{actionAck, packet[1], packet[2], 1}); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	if err := actionTestRun(t, g, p); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestActionAckFailureAndStaleEvent(t *testing.T) {
	g := testGateway(t)
	interactiveFixture(t, g)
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
	send := func(m actionPacket) {
		if err := binary.Write(child, binary.LittleEndian, m); err != nil {
			t.Fatal(err)
		}
	}
	send(actionPacket{actionTap, 1, 1, 0})
	var cmd actionPacket
	if err = binary.Read(child, binary.LittleEndian, &cmd); err != nil || cmd[0] != actionOpen || cmd[1] != 3 {
		t.Fatal(cmd, err)
	}
	send(actionPacket{actionAck, 0, cmd[2], 0})
	send(actionPacket{actionTap, 1, 1, 0})
	g.mu.Lock()
	g.panel.task++
	g.mu.Unlock()
	send(actionPacket{actionTap, 1, 2, 0})
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return g.actions.stats.Failed == 1
	})
	child.Close()
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return g.automation.panel == nil && len(g.actions.active) == 0
	})
	if len(g.actions.stats.Recent) != 1 || b.runtime.values["--opened"] != "" {
		t.Fatal(g.actions.stats)
	}
}
