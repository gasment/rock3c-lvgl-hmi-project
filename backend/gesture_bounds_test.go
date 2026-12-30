package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/editor"
)

func TestSwipeEndInside(t *testing.T) {
	for _, bad := range []string{"require_end_inside: true", "within: inner, require_end_inside: null", "within: inner, require_end_inside: 'true'", "within: inner, require_end_inside: 1"} {
		_, err := compileSwipes(swipeDoc("gestures: [{id: nested, gesture: swipe_right, " + bad + ", action: {action: none}}]"))
		if err == nil || !strings.Contains(err.Error(), "require_end_inside") {
			t.Fatalf("%s: %v", bad, err)
		}
	}
	const src = `gestures:
  - id: outer
    gesture: swipe_right
    within: outer
    action: {action: set-css-variable, variable: --winner, value: outer}
  - id: inner
    priority: 10
    gesture: swipe_right
    within: inner
    require_end_inside: true
    action: {action: set-css-variable, variable: --winner, value: inner}
  - id: middle
    priority: 5
    gesture: swipe_right
    within: middle
    require_end_inside: true
    condition: {template: '[[[ return trigger.touch.end_x < 1000; ]]]'}
    action: {action: set-css-variable, variable: --winner, value: middle}
`
	c, err := compileSwipes(swipeDoc(src))
	if err != nil {
		t.Fatal(err)
	}
	v, _ := json.Marshal(c.view())
	if !c.Rules[0].RequireEndInside || c.Rules[2].RequireEndInside || strings.Count(string(v), "require_end_inside") != 2 {
		t.Fatal(string(v))
	}
	g := testGateway(t)
	interactiveFixture(t, g)
	g.project.swipeNodes["leaf"] = widgetTrigger{ID: "leaf", Ancestors: []string{"inner", "middle", "outer"}}
	g.automation.swipes = c
	for _, tc := range []struct {
		end, bits int
		want      string
	}{
		{694, 3, "inner"}, {695, 2, "middle"}, {950, 0, "outer"}, {1000, 2, "outer"},
	} {
		var s swipeSample
		if err := json.Unmarshal([]byte(fmt.Sprintf(`{"widget":"leaf","x":300,"y":215,"endX":%d,"endY":218,"duration":500,"endInside":[%d,0]}`, tc.end, tc.bits)), &s); err != nil {
			t.Fatal(err)
		}
		rt := newAutomationRuntime(nil, "session", true)
		done := make(chan error, 1)
		g.automation.mu.Lock()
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
			t.Fatal("timeout")
		}
		if got := rt.values["--winner"]; got != tc.want {
			t.Fatalf("end=%d winner=%q want=%q", tc.end, got, tc.want)
		}
	}
}

// Exercise signed-bit boundaries on both halves of the mask through the
// actual Unix socket. A disabled leaf may redirect the gesture to its parent.
func TestSwipeEndInsideWire(t *testing.T) {
	g := testGateway(t)
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "a", ID: "outer", Type: "blank", Children: []editor.Element{{UID: "b", ID: "inner", Type: "blank", Children: []editor.Element{{UID: "c", ID: "leaf", Type: "label"}}}}}}})
	g.project = project{Layout: raw, Revision: 1}
	if err := g.compileStyles(&g.project); err != nil {
		t.Fatal(err)
	}
	var doc strings.Builder
	doc.WriteString("gestures:\n")
	for i := 0; i < 64; i++ {
		fmt.Fprintf(&doc, "  - {id: r%d, gesture: swipe_right, within: inner, require_end_inside: true, action: {action: set-css-variable, scope: session, variable: --winner, value: r%d}}\n", i, i)
	}
	c, err := compileSwipes(swipeDoc(doc.String()))
	if err != nil {
		t.Fatal(err)
	}
	c.Epoch = 42
	g.automation.swipes = c
	host, client, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer g.detachActions(b)
	var packet [4 + 28*64]uint32
	if err = binary.Read(client, binary.LittleEndian, &packet); err != nil {
		t.Fatal(err)
	}
	inner := uint32(g.project.Scene.Handles["inner"])
	leaf := uint32(g.project.Scene.Handles["leaf"])
	if packet[2] != 64 || packet[4] != 0x80000002 || packet[14] != inner {
		t.Fatalf("bad filter: %v", packet[:15])
	}
	go g.serveActions(b)
	for j, i := range []int{0, 31, 32, 63} {
		msg := [16]uint32{31, inner, uint32(j + 1), 42, 100, 80, 240, 81, 180}
		if j%2 != 0 {
			msg[13] = leaf
		}
		msg[14+i/32] = 1 << uint(i%32)
		if err = binary.Write(client, binary.LittleEndian, msg); err != nil {
			t.Fatal(err)
		}
		awaitAutomation(t, func() bool {
			g.automation.mu.Lock()
			defer g.automation.mu.Unlock()
			return b.runtime.values["--winner"] == fmt.Sprintf("r%d", i)
		})
	}
}
