package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestSwitchScene(t *testing.T) {
	g := testGateway(t)
	build := func(y string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "s", ID: "s", Type: "switch", YAML: y}}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	doc, err := os.ReadFile("editor/switch/README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, sample, ok := bytes.Cut(doc, []byte("```yaml\n"))
	yaml, _, closed := bytes.Cut(sample, []byte("```"))
	if !ok || !closed {
		t.Fatal("missing switch YAML example")
	}
	if _, err = build(string(yaml)); err != nil {
		t.Fatal(err)
	}
	const target = "switch.demo_relay"
	auto, err := build(`name: 无线网开关
x: 580
y: 26
width: 128
height: 54
anim_duration: 200
checked: false
disabled: false
sync_timeout: 3000
styles:
  container:
    default: {background: transparent, border-radius: 999px}
  knob:
    default: {background: '#E9EFFB', border-radius: 999px, padding: -4px}
    disabled: {background: transparent}
    pressed: {padding: 3px}
  track:
    checked: {background: '#247ADE'}
    default: {background: '#64748b', border-radius: 999px}
    disabled: {background: transparent}
tap_action: {action: toggle, entity: switch.demo_relay}
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(auto.Scene.IDs) != 1 {
		t.Fatal(auto.Scene.IDs)
	}
	g.project = auto
	plan, err := g.plan(subscription{Op: "subscribe", Generation: 1, Native: true, Pages: []string{auto.Scene.Page}, Revision: auto.Revision})
	if err != nil {
		t.Fatal(err)
	}
	id := auto.Scene.IDs[0]
	if plan.routes[id].Property != "checked" {
		t.Fatal(plan.routes)
	}
	for _, state := range []string{"on", "off", "on", "unavailable", "off"} {
		snap := binding.Snapshot{States: map[string]binding.Entity{target: {State: state, Available: state != "unavailable"}}}
		f := plan.frame(snap, []string{target})
		if f == nil {
			t.Fatal(state)
		}
		if state == "unavailable" {
			if f.Values[id] != nil || f.Errors[id] == "" {
				t.Fatal(f)
			}
		} else if f.Values[id] != (state == "on") {
			t.Fatal(f)
		}
	}
	if file := os.Getenv("SWITCH_SCENE"); file != "" {
		var raw bytes.Buffer
		raw.Write(auto.Scene.Blob)
		for _, v := range []uint32{0, 1, 0} {
			binary.Write(&raw, binary.LittleEndian, []uint32{0, 0, v})
		}
		if err = os.WriteFile(file+".toggle", raw.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for y, want := range map[string]string{
		"entity: switch.desk\ntap_action: {action: toggle}":                                     "switch.desk",
		"checked: true\ntap_action: {action: toggle, target: {entity_id: switch.fan}}":          "switch.fan",
		"checked: {entity: switch.override}\ntap_action: {action: toggle, entity: switch.desk}": "switch.override",
		"checked: false": "",
		"checked: false\ntap_action: {action: toggle, target: {entity_id: [switch.a, switch.b]}}": "",
	} {
		p, err := build(y)
		if err != nil {
			t.Fatal(y, err)
		}
		if want == "" && len(p.Scene.IDs) != 0 || want != "" && len(p.Scene.IDs) != 1 {
			t.Fatal(y, p.Scene.IDs)
		}
		for _, b := range p.EditorBindings {
			if b.Target.Property == "checked" && b.Source.Entity != want {
				t.Fatal(y, b)
			}
		}
	}
	for _, bad := range []string{"sync_timeout: 0", "anim_duration: -1", "checked: wrong", "styles: {track: {unknown: {}}}", "styles: {knob: {default: {width: 1px}}}", "styles: {track: {default: {padding: 4px}}}"} {
		if _, err := build(bad); err == nil {
			t.Fatal(bad)
		}
	}
	p, err := build(`width: 80
height: 40
checked: {entity: panel.backlight}
disabled: false
anim_duration: 160
sync_timeout: 500
tap_action: {action: set_css_variable, variable: --switch-tap, value: 'yes'}
hold_action: {action: set_css_variable, variable: --switch-hold, value: 'yes'}
hold_trigger_time: 250
styles:
  container:
    default: {background: '#112233', padding: 2px}
    checked: {background: '#223344'}
  track:
    default: {background: '#ff0000', border-radius: 18px}
    checked: {background: '#00ff00'}
    checked_disabled: {background: '#0000ff'}
  knob:
    default: {padding: -4px, background: '#ffffff', border-radius: 16px}
    pressed: {padding: -2px}
    checked: {background: '#ffff00'}
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.IDs) != 1 {
		t.Fatal(p.Scene.IDs)
	}
	engine, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: p.EditorBindings}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	for _, v := range []string{"off", "on", "off"} {
		r := engine.Evaluate(binding.Snapshot{States: map[string]binding.Entity{"panel.backlight": {State: v, Available: true}}}, "panel.backlight")
		if len(r) == 0 || r[0].Value != (v == "on") {
			t.Fatal(r)
		}
	}
	for _, v := range []uint32{0, 0, 1, 0, 1} {
		binary.Write(&out, binary.LittleEndian, []uint32{0, 0, v})
	}
	if file := os.Getenv("SWITCH_SCENE"); file != "" {
		if err := os.WriteFile(file, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
