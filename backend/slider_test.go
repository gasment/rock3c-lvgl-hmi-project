package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"golang.org/x/sys/unix"
	"maps"
	"os"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"testing"
	"time"
)

func TestSliderPopup(t *testing.T) {
	g := testGateway(t)
	children := []editor.Element{
		{ID: "level", UID: "level", Type: "slider", YAML: "mode: readwrite\nknob: {inside: true}\nvalue: 60"},
		{ID: "meter", UID: "meter", Type: "slider", YAML: "y: 60\nvalue: 80\ngrow: {duration: 400, interval: 0, easing: linear}"},
		{ID: "choices", UID: "choices", Type: "buttonmatrix", YAML: "y: 145\nwidth: 300\nheight: 50\ncheckable: true\nrows: [[{id: a, text: A}, {id: b, text: B}]]"},
	}
	popup := editor.Element{ID: "dialog", UID: "dialog", Type: "popup", YAML: "enterEffect: fade\nenterDuration: 200\nexitEffect: fade\nexitDuration: 200\nmask: {opacity: 0.4}", Children: []editor.Element{
		{ID: "group", UID: "group", Type: "blank", YAML: "width: 400\nheight: 200", Children: children},
	}}
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{}, Popups: []editor.Element{popup}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("SLIDER_POPUP_SCENE"); path != "" {
		if err := os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSliderScene(t *testing.T) {
	g := testGateway(t)
	build := func(children ...editor.Element) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: children})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	control := func(id, y string) editor.Element { return editor.Element{ID: id, UID: id, Type: "slider", YAML: y} }
	for _, bad := range []string{"mode: wrong", "mode: readwrite\nknob: {enabled: abc}", "mode: readwrite\nbubble: {text: 3}", "mode: readwrite\nbubble: {text: '[[[ return +; ]]]'}", "knob: {}", "mode: readwrite\nknob: {inside: true, inset: -1}", "mode: readwrite\nknob: {left: 2}", "min: 100", "step: 0", "step: 0.0001", "max: 2147483647\nstep: 0.1", "grow: {interval: -1}", "mode: readwrite\ngrow: {}", "write_mode: release", "styles: {knob: {}}", "slide_action: {action: none}", "value: true", "anim_easing: bad", "styles: {fill: {invalid: {}}}"} {
		if _, err := build(control("test", bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	for _, v := range []string{"var(--temp)", "'[[[ return Number(entity.state); ]]]'", "{entity: sensor.temp}"} {
		p, err := build(control("test", "entity: sensor.temp\nmin: -5\nstep: 0.125\nvalue: "+v))
		if err != nil {
			t.Fatal(err)
		}
		engine, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: p.EditorBindings}, nil)
		if err != nil {
			t.Fatal(err)
		}
		results := engine.Evaluate(binding.Snapshot{CSS: map[string]string{"--temp": "-1.125"}, States: map[string]binding.Entity{"sensor.temp": {State: "-1.125"}}}, "*")
		if len(results) != 1 || results[0].Value != int32(-1125) {
			t.Fatal(results)
		}
	}
	parent := editor.Element{ID: "box", UID: "box", Type: "blank", YAML: "x: 0\ny: 0\nwidth: 400\nheight: 70\nshow_container: {entity: panel.backlight, equals: on}", Children: []editor.Element{control("meter", `x: 10
y: 10
width: 301
height: 18
value: 80
grow: {duration: 400, interval: 1000, easing: linear}
styles:
  track:
    default: {background: '#334455'}
  fill:
    default: {background: '#123456'}`)}}
	p, err := build(parent, control("level", `mode: readwrite
x: 10
y: 100
width: 201
height: 20
min: 16
max: 30
step: 0.5
entity: sensor.temp
anim_duration: 200
anim_easing: linear
sync_timeout: 500
tap_action: {action: none}
hold_action: {action: none}
hold_trigger_time: 300
slide_action:
  - set_css_variable: {scope: session, variable: --drag, value: '[[[ return [trigger.kind,trigger.widget.id,trigger.from,trigger.value,trigger.slider.step,trigger.slider.phase].join("-"); ]]]'}
styles:
  bubble:
    default: {background: '#112233', color: '#ffffff', padding: 6px}
    pressed: {background-color: '#443322'}
  knob:
    pressed: {background: '#111222'}
  fill:
    disabled: {background: '#334455'}`), control("live", `mode: readwrite
x: 450
y: 10
width: 20
height: 201
reverse: true
orientation: vertical
knob: {enabled: false, inside: true, inset: 35}
styles:
  knob:
    default: {background: '#ff0000', padding: 7px}
write_mode: realtime
write_interval: 100
slide_action: {action: none}`), control("binary", `x: 10
y: 240
width: 300
height: 12
max: 1
value: 1
grow: {duration: 400, easing: linear}`), control("inside", `mode: readwrite
x: 100
y: 330
width: 300
height: 30
knob: {inside: true, inset: 8}
bubble: {gap: 7, text: '[[[ return trigger.value + "%"; ]]]'}
styles:
  track:
    default: {border-radius: 15px, background: '#555555'}
  fill:
    default: {border-radius: 0px, background: '#1234ab'}
  knob:
    default: {border-radius: 0px, background: '#ff0000', padding: -3px -10px}
    pressed: {padding: -2px -5px}`), control("vinside", `mode: readwrite
x: 500
y: 300
width: 20
height: 200
reverse: true
knob: {inside: true, inset: 10}
bubble: {text: "Fixed"}
styles:
  knob:
    default: {border-radius: 0px, background: '#ff0000', padding: 0px}`))
	if err != nil {
		t.Fatal(err)
	}
	if p.Actions["live"].Slide.Mode != "latest" || p.Actions["level"].Slide.Mode != "queued" {
		t.Fatal("slide scheduling")
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	slots := map[string]uint32{}
	for i, id := range p.Scene.IDs {
		slots[p.EditorBindings[id-1].Target.Widget] = uint32(i)
	}
	if len(slots) != 2 {
		t.Fatal(slots)
	}
	for _, a := range []struct {
		k string
		n int32
	}{{"box", 1}, {"level", 200}, {"box", 0}, {"box", 1}, {"box", 0}, {"box", 1}, {"level", 210}, {"level", 260}, {"level", 240}, {"level", 185}} {
		binary.Write(&out, binary.LittleEndian, [3]uint32{slots[a.k], 0, uint32(a.n)})
	}
	if path := os.Getenv("SLIDER_SCENE"); path != "" {
		if err = os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	g.mu.Lock()
	g.project = p
	g.mu.Unlock()
	host, child, err := actionSocket()
	if err != nil {
		t.Fatal(err)
	}
	b, err := g.attachActions(host, 0)
	if err != nil {
		t.Fatal(err)
	}
	stopped := make(chan struct{})
	go func() { defer close(stopped); g.serveActions(b) }()
	defer func() { child.Close(); <-stopped }()
	for _, expr := range []string{"throw Error('test')", "return null", "return setCssVar('--drag', 'bad')", "return 'x'.repeat(1025)"} {
		widget := p.Actions["inside"]
		prog := *widget.Bubble
		prog.codes = maps.Clone(prog.codes)
		prog.codes["bubble"], err = compileAutomationJS("[[[ " + expr + " ]]]")
		if err != nil {
			t.Fatal(err)
		}
		widget.Bubble = &prog
		if got := g.sliderBubble(b.runtime, widget, "inside", sliderEvent{Phase: 2, Value: 25}); got != "" {
			t.Fatal(expr, got)
		}
	}
	handle := uint32(p.Scene.Handles["inside"])
	if err = binary.Write(child, binary.LittleEndian, [6]uint32{actionBubble, handle, 77, 2, 0, 75}); err != nil {
		t.Fatal(err)
	}
	fds := []unix.PollFd{{Fd: int32(child.Fd()), Events: unix.POLLIN}}
	if n, err := unix.Poll(fds, int((2 * time.Second).Milliseconds())); n != 1 || err != nil {
		t.Fatal("bubble timeout", err)
	}
	var reply [64]byte
	n, err := child.Read(reply[:])
	if err != nil || n != 19 || binary.LittleEndian.Uint32(reply[8:]) != 77 || string(reply[16:n]) != "75%" {
		t.Fatal(n, reply, err)
	}
	if err = binary.Write(child, binary.LittleEndian, [6]uint32{actionSlider, uint32(p.Scene.Handles["level"]), 1, 3, 200, 245}); err != nil {
		t.Fatal(err)
	}
	awaitAutomation(t, func() bool {
		g.automation.mu.Lock()
		defer g.automation.mu.Unlock()
		return b.runtime.values["--drag"] == "slide-level-20-24.5-0.5-release"
	})
}
