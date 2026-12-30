package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func dropdownProject(t *testing.T, g *gateway, configs ...string) project {
	t.Helper()
	layout := editor.Document{Version: 4}
	for i, c := range configs {
		id := fmt.Sprintf("dd%d", i)
		layout.Children = append(layout.Children, editor.Element{ID: id, UID: id, Type: "dropdown", YAML: c})
	}
	raw, err := json.Marshal(layout)
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestDropdownExamples(t *testing.T) {
	doc, err := os.ReadFile("editor/dropdown/README.md")
	if err != nil {
		t.Fatal(err)
	}
	examples := strings.Split(string(doc), "```yaml\n")[1:]
	if len(examples) < 4 {
		t.Fatal("missing examples")
	}
	g, dir := resourceTestGateway(t)
	for _, ex := range examples {
		cfg := strings.SplitN(ex, "```", 2)[0]
		if !strings.Contains(cfg, "font-family: mdi") {
			dropdownProject(t, g, cfg)
			continue
		}
		if os.Getenv("HMI_RESOURCE_IMPORT") == "" {
			continue
		}
		font, err := os.ReadFile("testdata/private/font/mdi.ttf")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(dir+"/mdi.ttf", font, 0600); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(editor.Document{Version: 4, Resources: "resources: {mdi: {path: mdi.ttf}}", Children: []editor.Element{{ID: "dd", UID: "dd", Type: "dropdown", YAML: cfg}}})
		if err != nil {
			t.Fatal(err)
		}
		p := project{Layout: raw}
		if err = g.compileStyles(&p); err != nil {
			t.Fatal(err)
		}
		keys := map[string]bool{}
		for _, b := range previewDefinitions(p.EditorBindings, p.Styles) {
			if b.Target.Property == "font_resource" {
				keys[previewAddress(b.Target)] = true
			}
		}
		if !keys["dd/font_resource"] || !keys["dd/font_resource:list:default"] {
			t.Fatalf("dropdown fonts: %v", keys)
		}
	}
}

func TestDropdownScene(t *testing.T) {
	g := testGateway(t)
	const cfg = `
width: 220
height: 60
row_height: 44
visible_rows: 4
list_gap: 4
list_animation: {enterEffect: none, exitEffect: none, enterDuration: 0, exitDuration: 0}
styles:
  container:
    default: {background: '#eef3ff', border-radius: 10px}
    opened: {background: '#daeaff'}
  items:
    default: {font-size: 16px}
    selected: {color: '#1677ee'}
on_change:
  - set_css_variable: {scope: session, variable: --dd-change, value: '[[[ return [trigger.kind,trigger.widget.id,trigger.dropdown.from.index,trigger.dropdown.id,trigger.dropdown.text,trigger.dropdown.to.index,typeof trigger.value,trigger.dropdown.source].join("|"); ]]]'}
on_open:
  - set_css_variable: {scope: session, variable: --dd-open, value: '[[[ return trigger.kind + "|" + trigger.dropdown.index; ]]]'}
on_close:
  - set_css_variable: {scope: session, variable: --dd-close, value: '[[[ return trigger.dropdown.source + "|" + trigger.dropdown.index; ]]]'}
`
	p := dropdownProject(t, g, cfg+`x: 20
y: 40
direction: bottom
options: [{id: auto, text: Auto}, Low, Mid, High, Turbo]
selected: auto
hold_action: {action: none}
`, cfg+`x: 280
y: 690
close_on_select: false
range: {min: 17, max: 30, step: 0.5, suffix: ' C'}
selected: 17
`, cfg+`x: 540
y: 40
entity: sensor.modes
items_path: entity.attributes.modes
max_options: 5
common_row:
  id: '[[[ return key; ]]]'
  text: '[[[ return item.name; ]]]'
selected: {entity: sensor.modes}
optimistic: true
sync_timeout: 400
placeholder: Choose
empty_text: Empty
`)
	w := p.Actions["dd0"]
	if w.Roller == nil || w.Roller.Dropdown == nil || w.ValueChanged == nil || w.Events["open"] == nil || w.Events["close"] == nil || w.Hold == nil {
		t.Fatal("dropdown actions")
	}
	e, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: p.EditorBindings}, nil)
	if err != nil {
		t.Fatal(err)
	}
	snap := binding.Snapshot{States: map[string]binding.Entity{}}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	values := map[uint32]string{}
	update := func(state string, names ...string) uint32 {
		rows := map[string]any{}
		for i, name := range names {
			rows[fmt.Sprintf("k%d", i)] = map[string]any{"name": name}
		}
		snap.States["sensor.modes"] = binding.Entity{State: state, Available: true, Attributes: map[string]any{"modes": rows}}
		rev := p.lists.capture(snap, nil, true)
		for _, v := range e.Evaluate(snap, "*") {
			if v.Error != "" {
				t.Fatal(v)
			}
			values[v.ID] = fmt.Sprint(v.Value)
		}
		for i, id := range p.Scene.IDs {
			v, ok := values[id]
			if !ok {
				t.Fatal(id)
			}
			binary.Write(&out, binary.LittleEndian, [2]uint32{uint32(i), uint32(len(v) + 1)})
			out.WriteString(v)
		}
		return rev
	}
	rev := update("k0", "North", "East", "South")
	e1 := rollerEvent{Revision: rev, Event: "change", Source: "tap", From: rollerChoice{Index: -1}, To: rollerChoice{ID: "k1", Index: 1}}
	tr, err := p.rollerContext("dd2", e1)
	if err != nil || tr.Roller != nil || tr.Dropdown == nil || tr.Dropdown.Key != "k1" || tr.Dropdown.Item.(map[string]any)["name"] != "East" || tr.From != nil {
		t.Fatal(tr, err)
	}
	e1.Source = "drag"
	if _, err = p.rollerContext("dd2", e1); err == nil {
		t.Fatal("accepted drag as selection")
	}
	e1.Source = "tap"
	e1.To = rollerChoice{Index: -1}
	if _, err = p.rollerContext("dd2", e1); err == nil {
		t.Fatal("changed to empty selection")
	}
	update("k1", "North", "West")
	update("k1")
	t.Log("dropdown routes", len(p.Scene.IDs))
	if path := os.Getenv("HMI_DROPDOWN_SCENE"); path != "" {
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
	var seq uint32
	send := func(phase, from, to uint32, fields, variable, want string) {
		t.Helper()
		seq++
		var msg bytes.Buffer
		binary.Write(&msg, binary.LittleEndian, [7]uint32{actionRoller, uint32(p.Scene.Handles["dd1"]), seq, phase, 0, from, to})
		msg.WriteString(fields)
		if _, err := child.Write(msg.Bytes()); err != nil {
			t.Fatal(err)
		}
		awaitAutomation(t, func() bool {
			g.automation.mu.Lock()
			defer g.automation.mu.Unlock()
			return b.runtime.values[variable] == want
		})
	}
	const none = ^uint32(0)
	send(4, none, none, "\x00\x00\x00", "--dd-open", "open|-1")
	send(2, none, 15, "\x00\x0024.5\x0024.5 C", "--dd-change", "change|dd1|-1|24.5|24.5 C|15|number|tap")
	for i, src := range []string{"tap", "select", "outside", "auto"} {
		send(5+uint32(i), 15, 15, "24.5\x0024.5 C\x0024.5\x0024.5 C", "--dd-close", src+"|15")
	}
}

func TestDropdownBench(t *testing.T) {
	path := os.Getenv("HMI_DROPDOWN_BENCH")
	if path == "" {
		t.Skip("isolated DRM fixture")
	}
	var list []string
	for i := 0; i < 20; i++ {
		src := fmt.Sprintf("options: [Auto, Low, Medium, High, Turbo]\nselected: %s", []string{"Auto", "Low", "Medium", "High", "Turbo"}[i%5])
		if i == 0 {
			src = "range: {min: 0, max: 255, step: 1}\nselected: 0"
		}
		list = append(list, fmt.Sprintf(`x: %d
y: %d
width: 220
height: 60
row_height: 50
visible_rows: 6
list_gap: 4
%s
styles:
  container:
    default: {background: '#e7f1ff', border-radius: 14px}
    opened: {background: '#cae3ff'}
  items:
    default: {color: '#314461'}
    selected: {color: '#165bc9', background: '#cbe2ff'}
on_open: {action: none}
on_close: {action: none}
on_change: {action: none}
`, 20+250*(i%5), 40+180*(i/5), src))
	}
	p := dropdownProject(t, testGateway(t), list...)
	if len(p.Scene.IDs) != 0 {
		t.Fatal("expected static fixture")
	}
	if err := os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".meta", []byte(fmt.Sprintf("%d 0", len(p.Scene.Blob))), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDropdownPopup(t *testing.T) {
	g := testGateway(t)
	drop := editor.Element{ID: "inside", UID: "inside", Type: "dropdown", YAML: `x: 20
y: 10
width: 188
height: 52
row_height: 48
visible_rows: 3
placeholder: Pick
options: [First, Second, Third, Fourth]
close_on_outside: false
list_animation: {enterEffect: zoom, enterDuration: 160, exitEffect: fade, exitDuration: 120}
on_change: {action: none}`}
	popup := editor.Element{ID: "dialog", UID: "dialog", Type: "popup", YAML: "width: 300\nheight: 120\nenterEffect: none\nexitEffect: none\nmask: {opacity: 0.4}", Children: []editor.Element{drop}}
	raw, err := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{}, Popups: []editor.Element{popup}})
	if err != nil {
		t.Fatal(err)
	}
	p := project{Layout: raw}
	if err = g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("HMI_DROPDOWN_SCENE"); path != "" {
		if err = os.WriteFile(path+".popup", p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
