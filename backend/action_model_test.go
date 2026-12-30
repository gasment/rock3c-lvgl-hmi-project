package main

import (
	"encoding/binary"
	"net"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/scene"
)

func cameraTestProject() project {
	return project{Revision: 1, Scene: &scene.Program{
		Handles:   map[string]int{"room": 1, "title": 2, "empty": 3},
		Models:    map[string]*scene.ModelSpec{"room": {Src: "bedroom"}, "empty": {Src: "none"}},
		Resources: map[string]scene.Asset{"bedroom": {Model: &scene.ModelAsset{Views: []string{"top"}}}},
	}}
}

func cameraTestProgram(t *testing.T) automationProgram {
	t.Helper()
	p := automationProgram{automationRule: automationRule{ID: "camera", Scope: "device"}}
	err := compileActionList(&p, []object{
		{"action": "model-set-view", "target": "room", "view": object{"yaw": "[[[ return -170.25; ]]]", "pitch": 37.5}, "duration": "240"},
		{"action": "model_set_view", "target": "room", "view": "top", "duration": 0},
		{"action": "model-reset-view", "target": "room"},
		{"action": "model-reset-view", "target": "room"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestModelCameraIPC(t *testing.T) {
	g := testGateway(t)
	g.mu.Lock()
	g.project = cameraTestProject()
	g.mu.Unlock()
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	client, err := net.FileConn(child)
	child.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if err := client.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	go g.serveActions(b)
	p := cameraTestProgram(t)
	run := func(rt *automationRuntime) <-chan error {
		done := make(chan error, 1)
		go func() {
			done <- g.runActionList(t.Context(), &actionJob{}, rt, rt.generation, p, automationTrigger{Kind: "tap", sequence: 17})
		}()
		return done
	}
	done := run(g.automation.device)
	var trace []byte
	var buf [128]byte
	for i, want := range [][9]int32{
		{34, 1, 1, 17, 1, -17025, 3750, 240, 3},
		{34, 1, 2, 17, 2, 0, 0, 0, 3},
		{34, 1, 3, 17, 0, 0, 0, 500, 3},
		{34, 1, 4, 17, 0, 0, 0, 500, 3},
	} {
		n, err := client.Read(buf[:])
		if err != nil {
			select {
			case err := <-done:
				t.Fatalf("command %d: action returned early: %v", i, err)
			default:
				t.Fatal(err)
			}
		}
		var got [9]int32
		view := ""
		if i == 1 {
			view = "top"
		}
		if _, err := binary.Decode(buf[:n], binary.LittleEndian, &got); err != nil || got != want || string(buf[36:n]) != view {
			t.Fatalf("command %d: %v (%x) %v", i, got, buf[:n], err)
		}
		trace = binary.LittleEndian.AppendUint32(trace, uint32(n))
		trace = append(trace, buf[:n]...)
		if err := binary.Write(client, binary.LittleEndian, actionPacket{actionAck, 1, uint32(got[2]), 1}); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// A rejected action stops the remainder of a widget action list.
	done = run(b.runtime)
	if n, err := client.Read(buf[:]); err != nil || n != 36 {
		t.Fatalf("rejected command: %d %v", n, err)
	}
	if err := binary.Write(client, binary.LittleEndian, actionPacket{actionAck, 1, 5, 0}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil || !strings.Contains(err.Error(), "拒绝") {
		t.Fatalf("expected renderer rejection: %v", err)
	}
	if path := os.Getenv("HMI_MODEL_COMMANDS"); path != "" {
		if err := os.WriteFile(path, trace, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestModelCameraPreview(t *testing.T) {
	g := testGateway(t)
	rt := newAutomationRuntime(nil, "session", true)
	d := &actionDraft{project: cameraTestProject(), stream: &streamData{}, rt: rt, wake: make(chan struct{}, 1)}
	rt.draft = d
	if err := g.runActionList(t.Context(), &actionJob{}, rt, rt.generation, cameraTestProgram(t), automationTrigger{Kind: "tap"}); err != nil {
		t.Fatal(err)
	}
	reset := object{"id": "room", "op": uint32(34), "kind": 0, "yaw": 0.0, "pitch": 0.0, "view": "", "ms": 500, "easing": 3}
	want := []object{
		{"id": "room", "op": uint32(34), "kind": 1, "yaw": -170.25, "pitch": 37.5, "view": "", "ms": 240, "easing": 3},
		{"id": "room", "op": uint32(34), "kind": 2, "yaw": 0.0, "pitch": 0.0, "view": "top", "ms": 0, "easing": 3},
		reset, reset,
	}
	if !reflect.DeepEqual(d.animation, want) || len(d.wake) != 1 {
		t.Fatal(d.animation)
	}
}

func TestModelCameraValidation(t *testing.T) {
	for _, bad := range []object{
		{"action": "model-reset-view"},
		{"action": "model-reset-view", "target": "room", "view": "top"},
		{"action": "model-set-view", "target": "room"},
		{"action": "model-set-view", "target": "room", "view": object{"yaw": "[[[ return 20 ]]]", "pitch": -1}},
		{"action": "model-reset-view", "target": "room", "duration": "250ms"},
		{"action": "model-reset-view", "target": "room", "easing": "bounce"},
	} {
		if err := compileActionList(&automationProgram{}, bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
	for _, bad := range []object{
		{"action": "model-reset-view", "target": "missing"},
		{"action": "model-reset-view", "target": "title"},
		{"action": "model-reset-view", "target": "empty"},
		{"action": "model-set-view", "target": "room", "view": "absent"},
	} {
		if _, _, _, err := cameraTarget(cameraTestProject(), bad); err == nil {
			t.Fatalf("accepted %v", bad)
		}
	}
}

func TestModelCameraActionYAML(t *testing.T) {
	g, _, p := model3DTest(t, bedroom3DTest(t), `src: bedroom
view: {yaw: -60, pitch: 35}
devices:
  ceiling:
    state: 'off'
    tap_action:
      - action: model-set-view
        target: room
        view: reverse
        duration: 225
        easing: ease-out
      - action: model-set-view
        target: '[[[ return "room"; ]]]'
        view: '[[[ return {yaw: -55.123, pitch: 30}; ]]]'
        duration: '[[[ return 90; ]]]'
        easing: linear
      - action: model-reset-view
        target: room
`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	rt := newAutomationRuntime(nil, "session", true)
	d := &actionDraft{project: p, stream: &streamData{}, rt: rt, wake: make(chan struct{}, 1)}
	rt.draft = d
	w := p.Actions["room"]
	if len(w.Buttons) == 0 {
		t.Fatal("missing device targets")
	}
	for _, dev := range w.Buttons {
		if dev.Tap == nil {
			continue
		}
		if err := g.runActionList(t.Context(), &actionJob{}, rt, rt.generation, *dev.Tap, automationTrigger{Kind: "tap"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(d.animation) != 3 || d.animation[0]["view"] != "reverse" || d.animation[1]["yaw"] != -55.12 || d.animation[1]["ms"] != 90 || d.animation[2]["kind"] != 0 {
		t.Fatal(d.animation)
	}
}
