package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"rock3c_lvgl_hmi/backend/editor"
)

// A persistent message and a queued one must not hold the execution chain.
func TestToastDeviceChain(t *testing.T) {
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
	p := automationProgram{automationRule: automationRule{ID: "notify", Mode: "single", Scope: "device"}}
	err = compileActionList(&p, []any{
		object{"action": "toast", "message": `[[[ return "OK"; ]]]`, "duration": 0, "type": "success", "offset_x": `[[[ return -35; ]]]`, "offset_y": 24},
		object{"action": "toast", "message": "Next", "mode": "queue"},
		object{"action": "open-popup", "popup": "dialog"},
		object{"action": "toast_close", "clear": true},
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for i, op := range []uint32{toastOp, actionOpen, toastOp} {
			var buf [1200]byte
			n, err := child.Read(buf[:])
			if err != nil {
				done <- err
				return
			}
			if n < 16 || binary.LittleEndian.Uint32(buf[:]) != op || i == 0 && string(buf[16:n]) != "\x00OK" || i == 2 && n != 16 {
				done <- fmt.Errorf("unexpected packet %d: %x", i, buf[:n])
				return
			}
			if i == 0 && binary.LittleEndian.Uint32(buf[12:]) != 0x0018ffdd {
				done <- fmt.Errorf("bad toast offset %x", buf[12:16])
				return
			}
			binary.LittleEndian.PutUint32(buf[:], actionAck)
			binary.LittleEndian.PutUint32(buf[12:], 1)
			if _, err := child.Write(buf[:16]); err != nil {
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

func TestToastQueue(t *testing.T) {
	p := project{toast: &editor.ToastConfig{Position: "bottom", Mode: "queue", Exit: 10}}
	frames := make(chan toastMessage, 32)
	q := toastQueue{send: func(ctx context.Context, m toastMessage) error { frames <- m; return nil }}
	defer q.stop()
	push := func(f object) {
		t.Helper()
		if err := q.push(context.Background(), p, f); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(text string) {
		t.Helper()
		select {
		case m := <-frames:
			if m.Message != text || text != "" && m.Position != 2 {
				t.Fatal(m)
			}
		case <-time.After(time.Second):
			t.Fatal("missing", text)
		}
	}
	a := object{"action": "toast", "message": "中文"}
	b := object{"action": "toast", "message": "B", "duration": 20}
	push(a)
	push(a)
	push(b)
	push(b)
	expect("中文")
	if len(q.pending) != 1 || len(frames) != 0 {
		t.Fatal("duplicate not merged")
	}
	push(object{"action": "toast_close"})
	expect("")
	expect("B")
	expect("")
	push(a)
	expect("中文")
	for i := 0; i < toastLimit; i++ {
		push(object{"action": "toast", "message": fmt.Sprint(i)})
	}
	if q.push(context.Background(), p, b) == nil {
		t.Fatal("unbounded queue")
	}
	b["mode"] = "replace"
	push(b)
	expect("B")
	push(a)
	push(object{"action": "toast_close", "clear": true})
	expect("")
	select {
	case m := <-frames:
		t.Fatal(m)
	case <-time.After(60 * time.Millisecond):
	}
	q.stop()
	if q.push(context.Background(), p, a) == nil {
		t.Fatal("closed queue accepted")
	}
}

func TestToastStyles(t *testing.T) {
	g := testGateway(t)
	compile := func(y string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{}, CSS: ":root { --ok: #123456; }", Toast: y})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	p, err := compile(`toast:
  position: top
  offset_x: 68
  offset_y: -40
  duration: 0
  mode: queue
  styles:
    text: {color: '[[[ return "#ffffff"; ]]]'}
  types:
    success:
      styles:
        container: {background-color: var(--ok)}
        text: {color: '#abcdef'}`)
	if err != nil {
		t.Fatal(err)
	}
	if p.toast.Mode != "queue" || p.toast.Duration != 0 || p.toast.Position != "top" || p.toast.Enter != 180 || p.toast.Exit != 140 || p.Scene.Handles[editor.ToastID] != 0 || len(p.Scene.IDs) == 0 {
		t.Fatal(p.toast)
	}
	var frames []toastMessage
	q := toastQueue{send: func(_ context.Context, m toastMessage) error { frames = append(frames, m); return nil }}
	defer q.stop()
	for i, delta := range []object{{}, {"offset_y": 0}, {"offset_x": -95}, {"offset_x": 0, "offset_y": 75}} {
		delta["action"], delta["message"], delta["mode"] = "toast", "Move", "replace"
		if err := q.push(context.Background(), p, delta); err != nil {
			t.Fatal(err)
		}
		want := [][2]int{{68, -40}, {68, 0}, {-95, -40}, {0, 75}}[i]
		if len(frames) != i+1 || frames[i].OffsetX != want[0] || frames[i].OffsetY != want[1] {
			t.Fatal(frames)
		}
	}
	for _, bad := range []object{{"offset_x": 1281}, {"offset_y": -801}, {"offset_x": 2.5}, {"offset_y": "auto"}} {
		bad["action"], bad["message"] = "toast", "invalid"
		if validateToast(bad, false) == nil {
			t.Fatal(bad)
		}
	}
	for _, y := range []string{"width: auto", "height: auto", "width: 300\nmax_width: 210"} {
		if _, err := compile(y); err != nil {
			t.Fatal(y, err)
		}
	}
	auto, err := compile("width: auto\nheight: auto\nmin_width: 120\nmax_width: 240\nmin_height: 48\nmax_height: 96\nicon_size: 35\nstyles: {container: {padding: 8px 20px, align-content: center}, text: {align-self: center}}")
	if err != nil {
		t.Fatal(err)
	}
	if file := os.Getenv("TOAST_AUTO_SCENE"); file != "" {
		if err = os.WriteFile(file, auto.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"width: auto\nmin_width: 200\nmax_width: 100", "height: auto\nmax_height: 801", "min_height: 0", "width: bad", "offset_x: -1281", "offset_y: 801", "duration: -1", "position: left", "types: {success: {icon: missing}}", "styles: {container: {display: none}}", "enterEffect: invalid"} {
		if _, err := compile(bad); err == nil {
			t.Fatal(bad)
		}
	}
	for _, f := range []object{{"action": "toast"}, {"action": "toast", "message": " "}, {"action": "toast", "message": "hi", "duration": -1}, {"action": "toast", "message": "hi", "icon": "a.svg"}, {"action": "toast_close", "clear": 1}} {
		if err := validateToast(f, false); err == nil {
			t.Fatal(f)
		}
	}
}
