package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestKeyLine(t *testing.T) {
	g := testGateway(t)
	build := func(kind, y string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "test", UID: "test", Type: kind, YAML: y}}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	for _, bad := range []string{
		"line: true",
		"line: {direction: wrong}",
		"line: {length: 0}",
		"line: {points: []}",
		"line: {points: [{x: 1,y: 2}]}",
		"line: {points: [{x: 0,y: 2},{x: 65536,y: 1}]}",
		"line: {points: [{x: 0, y: 2}, {x: 5, y: 8}], length: 3}",
		"text: A\nstyles: {line: {default: {stroke: red}}}",
		"line: {}\nstyles: {line: {default: {color: red}}}",
	} {
		if _, err := build("button", bad); err == nil {
			t.Fatal(bad)
		}
	}
	for _, y := range []string{
		"text3: tag\nstyles: {text3: {default: {background-color: red, width: 70, height: 32px, min-width: 30px, max-width: 90px, min-height: 20px, max-height: 50px, border-radius: 10px, padding: 2px 6px, border: '1px solid white', box-shadow: '0 1px 3px #0004'}}}",
		"line: {direction: horizontal, length: 45}",
		"line: {points: [{x: 0, y: 4}, {x: 20, y: 4}]}\nstyles: {line: {default: {stroke: 'var(--line-color, #ff0000)', stroke-width: 2px, stroke-linecap: round}}}",
		"text4: fourth\nline: {direction: vertical, length: 30}\nlayout_item: {line: {order: -1}}",
	} {
		if _, err := build("button", y); err != nil {
			t.Fatal(err)
		}
	}
	readme, err := os.ReadFile("editor/buttonmatrix/README.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(readme), "## 键内线条")
	blocks := strings.Split(section, "```")
	if !ok || len(blocks) < 5 {
		t.Fatal("missing key line examples")
	}
	config := strings.TrimPrefix(blocks[1], "yaml")
	for _, y := range []string{config, strings.Replace(config, "line: {direction: vertical, length: 28}", strings.ReplaceAll(strings.TrimSpace(strings.TrimPrefix(blocks[3], "yaml")), "\n", "\n      "), 1)} {
		if _, err := build("buttonmatrix", y); err != nil {
			t.Fatal(err)
		}
	}
	p, err := build("buttonmatrix", `width: 320
height: 64
one_checked: true
tap_action: {action: delay, duration: 1}
styles:
  container: {padding: 0px, column-gap: 0px}
  items:
    layout: {display: grid, grid-template-columns: 1fr, grid-template-rows: 1fr, grid-template-areas: '"mark"'}
    line:
      default: {stroke: '#ff2200', stroke-width: 4px, stroke-linecap: round, padding: 3px, background: '#284169', border: '1px solid #bada55'}
      checked: {stroke: '#00ff00', background-color: '#449977'}
rows:
  - - id: first
      checkable: true
      layout_item: {line: mark}
      line:
        width: 120
        height: 40
        points: [{x: 0, y: 10}, {x: {entity: panel.runtime}, y: 10}, {x: 100, y: 30}]
    - id: second
      line: {direction: vertical, length: 36}
      layout_item: {line: mark}
      styles: {line: {default: {stroke: '#00ffff', margin-left: 4px, background: '#556677'}}}
`)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.IDs) != 1 || !bytes.Contains(p.Scene.Blob, []byte("line:checked")) {
		t.Fatal("missing key line routes")
	}
	if path := os.Getenv("KEY_LINE_SCENE"); path != "" {
		var b bytes.Buffer
		b.Write(p.Scene.Blob)
		for _, v := range []uint32{30, 100} {
			if err := binary.Write(&b, binary.LittleEndian, []uint32{0, 0, v}); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(path, b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p, err = build("dynamic_buttonmatrix", `entity: panel.wifi_scan
items_path: entity.attributes.networks
common_row:
  text: '[[[ return item.ssid; ]]]'
  line:
    points: [{x: 0, y: 0}, {x: '[[[ return item.signal + index; ]]]', y: 0}]
styles:
  items:
    layout: {display: flex}
    line:
      default:
        background-color: '[[[ return item.signal > 50 ? "#abcdef" : "#654321"; ]]]'
        width: '[[[ return (item.signal+20)+"px"; ]]]'
        stroke: '[[[ return item.signal > 50 ? "#00ff00" : "#ff0000"; ]]]'
        stroke-width: '[[[ return index === 0 ? "3px" : "1px"; ]]]'
`)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	eng, err := binding.Compile(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	for _, r := range eng.Evaluate(binding.Snapshot{States: map[string]binding.Entity{wifiScanEntity: {State: "idle", Available: true, Attributes: object{"networks": wifiNetworks("A:70\nB:20")}}}}, "*") {
		if r.Error != "" {
			t.Fatal(r)
		}
		a := doc.Bindings[r.ID-1].Target
		if a.Item == "0" || a.Item == "1" || a.Item == "2" {
			got[a.Property+a.Item] = r.Value
		}
	}
	for name, want := range map[string]any{"point1_x0": int32(70), "point1_x1": int32(21), "point1_x2": int32(0), "line_width0": int32(3), "line_width1": int32(1), "line_color0": uint32(0x00ff00), "line_color1": uint32(0xff0000), "bg_color0": uint32(0xabcdef), "bg_color1": uint32(0x654321), "width0": int32(90), "width1": int32(40)} {
		if got[name] != want {
			t.Errorf("%s got %#v (%T), want %#v", name, got[name], got[name], want)
		}
	}
}
