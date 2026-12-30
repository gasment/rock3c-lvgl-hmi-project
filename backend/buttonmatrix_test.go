package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

func TestOptimisticMatrixExamples(t *testing.T) {
	g := testGateway(t)
	for _, kind := range []string{"buttonmatrix", "dynamic_buttonmatrix"} {
		raw, err := os.ReadFile("editor/" + kind + "/README.md")
		if err != nil {
			t.Fatal(err)
		}
		_, section, ok := strings.Cut(string(raw), "## 乐观更新")
		section, _, _ = strings.Cut(section, "\n## ")
		blocks := strings.Split(section, "```yaml")
		if !ok || len(blocks) < 2 {
			t.Fatal(kind, "missing examples")
		}
		for _, block := range blocks[1:] {
			yaml, _, _ := strings.Cut(block, "```")
			layout, err := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
				{ID: "mode", UID: "mode", Type: kind, YAML: yaml},
			}})
			if err != nil {
				t.Fatal(err)
			}
			if err = g.compileStyles(&project{Layout: layout}); err != nil {
				t.Fatalf("%s: %v\n%s", kind, err, yaml)
			}
		}
	}
}

func TestButtonMatrixExamples(t *testing.T) {
	g := testGateway(t)
	for _, name := range []string{"mode", "theme", "keypad", "static", "dynamic", "multi"} {
		raw, err := os.ReadFile("testdata/buttonmatrix/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		p := project{Layout: raw}
		if err := g.compileStyles(&p); err != nil {
			t.Errorf("%s %v", name, err)
		}
	}
}

func TestFixedMatrixViewport(t *testing.T) {
	g := testGateway(t)
	const cfg = `width: 320
height: 140
row_height: 60
one_checked: true
styles:
  scrollbar: {width: 6px, padding: 4px 2px, border-radius: 3px, background-color: '#2376ab', opacity: 0.5}
  container: {padding: 6px, row-gap: 8px, column-gap: 8px}
  items:
    layout: {display: grid, grid-template-columns: 1fr 1fr, grid-template-rows: 1fr}
transition: {checked: {effect: [fade, scale], duration: 300}}
tap_action: {action: delay, duration: 1}
rows:
  - [{id: a, text: A, checkable: true, tap_action: {action: none}, value_changed_action: {action: delay, duration: 1}}, {id: b, text: B, checkable: true, width: 2}]
  - [{id: c, text: C, checkable: true}]
  - [{id: d, text: D, checkable: true}, {id: e, text: E, text2: extra, checkable: true}]
`
	const mixed = `x: 360
y: 220
width: 320
height: 140
row_height: [38, 96, 54]
column_width: [[80, 1fr], [1fr, 2fr, 60], [1fr]]
one_checked: true
transition: {checked: {effect: [move, scale, fade], duration: 300}}
tap_action: {action: delay, duration: 1}
styles:
  container: {padding: 6px, row-gap: 8px, column-gap: 8px}
  items:
    layout: {display: flex}
rows:
  - [{id: a, text: A, checkable: true}, {id: b, text: B, checkable: true}]
  - [{id: c, text: C, checkable: true}, {id: d, text: D, checkable: true}, {id: e, text: E, checkable: true}]
  - [{id: f, text: F, checkable: true}]
`
	const shared = `x: 720
y: 230
width: 320
height: 120
column_width: [80, 1fr]
styles: {container: {padding: 6px, row-gap: 8px, column-gap: 8px}}
rows:
  - [{id: a, text: A}, {id: b, text: B}]
  - [{id: c, text: C}, {id: d, text: D}]
`
	const plain = `width: 320
row_height: 60
styles: {container: {padding: 6px, row-gap: 8px}}
rows: [[{id: a, text: A}], [{id: b, text: B}]]
`
	raw, err := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		{ID: "fixed", UID: "fixed", Type: "buttonmatrix", YAML: cfg},
		{ID: "clipped", UID: "clipped", Type: "buttonmatrix", YAML: plain + "x: 350\nheight: 80\noverflow_y: hidden"},
		{ID: "fit", UID: "fit", Type: "buttonmatrix", YAML: plain + "x: 700\nfitHeight: true\noverflow_y: scroll"},
		{ID: "mixed", UID: "mixed", Type: "buttonmatrix", YAML: mixed},
		{ID: "shared", UID: "shared", Type: "buttonmatrix", YAML: shared},
		{ID: "fitted", UID: "fitted", Type: "buttonmatrix", YAML: strings.NewReplacer("y: 230", "y: 450", "1fr", "135").Replace(shared) + "fitWidth: true\nfitHeight: true\nrow_height: [32,66]"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.IDs) != 0 || len(p.Actions["fixed"].Buttons) != 5 {
		t.Fatal(p.Scene.IDs)
	}
	if path := os.Getenv("FIXED_MATRIX_SCENE"); path != "" {
		if err = os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestButtonMatrixScene(t *testing.T) {
	g := testGateway(t)
	const config = `width: 320
height: 120
one_checked: true
checked_button: b
transition:
  checked: {effect: [move, scale], duration: 300, easing: linear, scale: 0.85}
hold_trigger_time: 500
tap_action: {action: set_css_variable, variable: --key, value: '[[[ return trigger.button.id; ]]]'}
style: {row-gap: 4px, column-gap: 6px}
rows:
  - - {id: a, text: '[[[ return "A"; ]]]', checkable: true, hold_action: {action: delay, duration: 5}, styles: {container: {default: {background-color: '#404050'}, checked: {background-color: '#654321'}}}}
    - id: b
      text: B
      checkable: true
      width: 2
      styles:
        container:
          default: {background-color: '#404050', border-radius: 8px}
          checked: {background-color: '#123456'}
          checked_pressed: {background-color: '#345678'}
  - - {id: c, text: C, tap_action: {action: none}, value_changed_action: {action: delay, duration: 1}, no_repeat: true}
    - {id: d, text: D, disabled: true}
`
	const controlled = `y: 150
styles:
  items:
    layout: {display: grid, grid-template-areas: '"caption"'}
width: 320
height: 120
one_checked: true
checked_button: {entity: panel.theme_current}
transition: {checked: {effect: [fade, scale]}}
rows:
  - - {id: light, text: L, checkable: true}
    - {id: dark, text: D, checkable: true, width: '[[[ return 1; ]]]'}
`
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		{UID: "mx", ID: "mx", Type: "buttonmatrix", YAML: config},
		{UID: "ctrl", ID: "ctrl", Type: "buttonmatrix", YAML: controlled},
		{UID: "box", ID: "box", Type: "blank", YAML: "y: 350\noverflow_y: auto"},
	}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if string(p.Scene.Blob[:4]) != "SCN4" || len(p.Scene.IDs) != 3 || len(p.Scene.Handles) != 3 {
		t.Fatal(p.Scene.IDs)
	}
	actions := p.Actions["mx"]
	if p.Scene.ValidateMatrixValue("mx", "a", "text", "\x00") == nil ||
		p.Scene.ValidateMatrixValue("ctrl", "dark", "width", 16) == nil ||
		p.Scene.ValidateMatrixValue("ctrl", "", "checked_button", "missing") == nil ||
		p.Scene.ValidateMatrixValue("ctrl", "dark", "width", 2) != nil {
		t.Fatal("live patch validation")
	}
	if actions.Tap != nil || len(actions.Buttons) != 4 || actions.Buttons[2].ValueChanged == nil || actions.Buttons[2].Tap != nil || actions.Buttons[1].Button.Column != 1 {
		t.Fatal(actions)
	}
	for _, index := range []uint32{0, 5, 0xffffffff} {
		if err := g.triggerIndexedLocked(g.automation.device, p, "mx", "tap", index, 1, nil); err == nil {
			t.Fatal("invalid key", index)
		}
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	for _, text := range []string{"Updated", "Again"} {
		for i, id := range p.Scene.IDs {
			for _, d := range doc.Bindings {
				if d.ID != id {
					continue
				}
				v := text
				switch d.Target.Property {
				case "checked_button":
					v = "dark"
					if text == "Updated" {
						v = "light"
					}
				case "width":
					binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), 0, 2})
					continue
				case "text":
				default:
					t.Fatal(d)
				}
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), uint32(len(v) + 1)})
				out.WriteString(v)
			}
		}
	}
	if path := os.Getenv("MATRIX_SCENE"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMatrixPagesScene(t *testing.T) {
	g := testGateway(t)
	const config = `width: 420
height: 255
visibilityMode: exclusive
visibilityGroup: pages
enterEffect: left
exitEffect: left
enterDuration: 200
exitDuration: 200
enterDistance: 420
exitDistance: 420
mixDuration: 200
show_container: {variable: --nav, equals: `
	raw, err := json.Marshal(editor.Document{Version: 4, CSS: ":root{--nav:first;}", Children: []editor.Element{
		{ID: "two", UID: "two", Type: "blank", YAML: config + "last}"},
		{ID: "one", UID: "one", Type: "blank", YAML: config + "first}"},
		{ID: "nav", UID: "nav", Type: "buttonmatrix", YAML: `one_checked: true
page_group: pages
checked_button: var(--nav)
rows: [[{id: first, text: A, checkable: true}, {id: last, text: B, checkable: true}]]`},
	}})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	g.project = p
	plan, err := g.plan(subscription{Op: "subscribe", Native: true, Pages: []string{"root"}, Generation: 1, Revision: p.Revision})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	snap := binding.Snapshot{CSS: p.Styles.Variables()}
	for _, key := range []string{"first", "last", "first"} {
		snap.CSS["--nav"] = key
		f := plan.frame(snap, []string{"css:--nav"})
		if f == nil || len(f.Values) != 3 || len(f.Errors) != 0 {
			t.Fatal(key, f)
		}
		for i, id := range p.Scene.IDs {
			switch v := f.Values[id].(type) {
			case string:
				if v != key {
					t.Fatal(key, v)
				}
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), uint32(len(v) + 1)})
				out.WriteString(v)
			case bool:
				var n uint32
				if v {
					n = 1
				}
				binary.Write(&out, binary.LittleEndian, []uint32{uint32(i), 0, n})
			default:
				t.Fatal(id, v)
			}
		}
	}
	if path := os.Getenv("MATRIX_PAGES_SCENE"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
