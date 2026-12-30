package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"rock3c_lvgl_hmi/backend/scene"
)

func TestSliderCircularValidation(t *testing.T) {
	g := testGateway(t)
	for _, cfg := range []string{
		"arc: {thickness: 10}", "orientation: vertical\narc: {}",
		"orientation: circular\narc: wrong",
		"orientation: circular\narc: {start_angle: -1}",
		"orientation: circular\narc: {start_angle: 360}",
		"orientation: circular\narc: {start_angle: 0.5}",
		"orientation: circular\narc: {sweep_angle: 0}",
		"orientation: circular\narc: {sweep_angle: 361}",
		"orientation: circular\narc: {thickness: 4097}",
		"orientation: circular\narc: {thickness: 0}",
		"orientation: circular\narc: {rounded: 1}",
		"orientation: circular\narc: {clockwise: false}",
		"orientation: circular\nmode: readwrite\nknob: {inside: true}",
		"orientation: circular\nmode: readwrite\nknob: {inset: 8}",
		"orientation: circular\nstyles: {track: {default: {border-radius: 12px}}}",
		"orientation: circular\nstyles: {track: {disabled: {padding: 2px}}}",
		"orientation: circular\nstyles: {fill: {default: {box-shadow: none}}}",
		"orientation: circular\nstyles: {track: {default: {background: 'linear-gradient(90deg,red,blue)'}}}",
		"orientation: circular\nstyles: {fill: {default: {background: 'linear-gradient(90deg,red,blue)'}}}",
		"orientation: circular\nstyles: {fill: {default: {transition: border-color 1s}}}",
	} {
		p := dynamicProject(t, "slider", cfg)
		if err := g.compileStyles(&p); err == nil {
			t.Errorf("unexpected success: %s", cfg)
		}
	}
}

func TestSliderCircularBindings(t *testing.T) {
	g := testGateway(t)
	p := dynamicProject(t, "slider", `mode: readwrite
orientation: circular
arc: {start_angle: 0, sweep_angle: 180}
entity: sensor.ring
min: -5
step: 0.125
write_mode: realtime
slide_action: {action: none}
bubble: {text: '[[[ return trigger.value + "%"; ]]]'}
styles:
  track:
    default: {background: var(--ink), transition: background 100ms}
  fill:
    default:
      background: '[[[ return entity?.state < 0 ? "var(--ink)" : "red"; ]]]'
      animation: '[[[ return entity?.state < 0 ? "pulse 2s linear infinite" : "none"; ]]]'
      transition: 'background 200ms linear, opacity 300ms linear'
    pressed: {background-color: blue, opacity: 0.7}
  knob:
    default: {padding: 3px, border-radius: 50%}
    disabled: {background: transparent}
  bubble:
    default: {color: white, background: '#112233'}`)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	sw := p.Actions["target"]
	if !sw.Slider.Bound || sw.Slide.Mode != "latest" || sw.Bubble == nil || sw.Slider.Scale != 1000 {
		t.Fatal(sw.Slider)
	}
	for _, slot := range p.Styles.Slots {
		if strings.HasPrefix(slot.Property, "bg_grad") && (slot.Part == "" || slot.Part == "main" || slot.Part == "indicator") {
			t.Fatal(slot)
		}
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{CSS: p.Styles.Variables(), States: map[string]binding.Entity{}}
	for _, sample := range []struct {
		value     float64
		color     uint32
		opa, loop int32
	}{
		{-1.125, 0x123456, 128, 2000 | 2<<19},
		{12, 0xff0000, 255, 0},
	} {
		snap.States["sensor.ring"] = binding.Entity{Available: true, State: sample.value}
		f := plan.frame(snap, []string{"sensor.ring"})
		if f == nil || len(f.Errors) > 0 {
			t.Fatal(f)
		}
		v := map[string]any{}
		for id, a := range plan.routes {
			v[a.Part+"/"+a.Property] = plan.values[id]
		}
		if v["/value"] != int32(sample.value*1000) || v["indicator/bg_color"] != sample.color || v["indicator/bg_opa"] != sample.opa || v["indicator/anim_bg"] != sample.loop || v["/bg_color"] != uint32(0x123456) {
			t.Fatal(v)
		}
	}
	snap.CSS["--ink"] = "linear-gradient(90deg,red,blue)"
	if f := plan.frame(snap, []string{"css:--ink"}); f == nil || len(f.Errors) == 0 {
		t.Fatal("unexpected dynamic gradient", f)
	}
}

func TestSliderCircularScene(t *testing.T) {
	g := testGateway(t)
	control := func(id, cfg string) editor.Element {
		return editor.Element{ID: id, UID: id, Type: "slider", YAML: "orientation: circular\ny: 20\nwidth: 200\nheight: 200\n" + cfg}
	}
	children := []editor.Element{
		control("ring", `x: 20
mode: readwrite
min: 17
max: 30
step: 0.5
value: 23.5
arc: {thickness: 20}
anim_easing: linear
tap_action: {action: none}
hold_action: {action: none}
slide_action: {action: none}
styles:
  track:
    default: {background: '#334455'}
  fill:
    default: {background: '#247ade'}
  knob:
    default: {background: white, padding: 4px, border-radius: 50%}`),
		control("meter", `x: 260
value: 75
arc: {start_angle: 270, sweep_angle: 360, rounded: false}
reverse: true
anim_easing: linear
grow: {duration: 400, interval: 0, easing: linear}
styles:
  track:
    default: {background: '#334455'}
  fill:
    default: {background: '#69cb91'}`),
		control("seam", `x: 500
mode: readwrite
value: 100
arc: {start_angle: 270, sweep_angle: 360}
knob: {enabled: false}
slide_action: {action: none}
styles:
  track:
    default: {background: '#334455'}
  fill:
    default: {background: '#247ade'}`),
	}
	raw, err := json.Marshal(editor.Document{Version: 4, Children: children})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.IDs) != 0 {
		t.Fatal(p.Scene.IDs)
	}
	w := p.Actions["ring"]
	s := w.Slider
	if s == nil || s.Orientation != scene.Circular || s.ArcStart != 135 || s.ArcSweep != 270 || s.ArcThickness != 20 || !s.ArcRounded || !s.Writable || s.Scale != 10 || !s.Bubble || w.Slide == nil {
		t.Fatal(s)
	}
	if s = p.Actions["meter"].Slider; s == nil || s.ArcThickness != 16 || s.ArcRounded || !s.Reverse || s.Writable || !s.Grow || s.ArcSweep != 360 {
		t.Fatal(s)
	}
	ctx, err := sliderContext("ring", w, sliderEvent{Phase: 3, From: 235, Value: 240}, "release", "slide")
	if err != nil || ctx.Slider.Value != 24 || ctx.Slider.Step != 0.5 || ctx.Slider.Phase != "release" {
		t.Fatal(ctx, err)
	}
	if path := os.Getenv("HMI_ARC_SCENE"); path != "" {
		if err = os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, orientation := range []string{"circular", "horizontal"} {
		t.Run(orientation, func(t *testing.T) {
			// Matched workloads. Only the shape and the track geometry differ.
			meters := make([]editor.Element, 3)
			for i, original := range children {
				height := 20
				geometry := ""
				if orientation == "circular" {
					height = 200
					geometry = []string{
						"arc: {thickness: 20}",
						"arc: {start_angle: 270, sweep_angle: 360, rounded: false}",
						"arc: {start_angle: 270, sweep_angle: 360}",
					}[i]
				}
				cfg := fmt.Sprintf(`orientation: %s
x: %d
y: 20
width: 200
height: %d
value: 100
reverse: %t
%s
grow: {duration: 1000, interval: 0, easing: linear}
styles:
  track:
    default: {background: '#334455'}
  fill:
    default: {background: '#247ade'}`, orientation, 20+240*i, height, i == 1, geometry)
				meters[i] = editor.Element{ID: original.ID, UID: original.UID, Type: "slider", YAML: cfg}
			}
			raw, err := json.Marshal(editor.Document{Version: 4, Children: meters})
			if err != nil {
				t.Fatal(err)
			}
			p := project{Layout: raw}
			if err = g.compileStyles(&p); err != nil {
				t.Fatal(err)
			}
			if len(p.Scene.IDs) != 0 {
				t.Fatal(p.Scene.IDs)
			}
			if dir := os.Getenv("HMI_ARC_BENCH"); dir != "" {
				if err = os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, orientation+".bin"), p.Scene.Blob, 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
