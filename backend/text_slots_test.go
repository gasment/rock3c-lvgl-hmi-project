package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

func TestTextSlots(t *testing.T) {
	g := testGateway(t)
	build := func(kind, y string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{ID: "test", UID: "test", Type: kind, YAML: y}}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	for _, y := range []string{"text4: Unit", "text4: {entity: panel.runtime}", "text4: var(--unit)\nstyles: {text4: {default: {color: 'var(--ink, #ffffff)'}}}", "text3: Unit", "text: Name\ntext3: {entity: panel.runtime}", "text3: var(--unit)\nstyles: {text3: {default: {color: 'var(--ink, #ffffff)'}}}"} {
		if _, err := build("button", y); err != nil {
			t.Fatal(err)
		}
	}
	for _, y := range []string{"text4: " + strings.Repeat("a", 1025), "text4: A\nstyles: {text4: {wrong: {color: red}}}", "text: A\nlayout_item: {text4: missing}", "text3: " + strings.Repeat("a", 1025), "text3: A\nstyles: {text3: {wrong: {color: red}}}", "text: A\nlayout_item: {text3: missing}"} {
		if _, err := build("button", y); err == nil {
			t.Fatal(y)
		}
	}
	const config = `width: 480
height: 64
one_checked: true
tap_action: {action: delay, duration: 1}
styles:
  items:
    layout:
      display: grid
      grid-template-columns: 1fr 1fr 1fr
      grid-template-rows: 1fr
      grid-template-areas: '"first second third"'
    text:
      default: {color: '#ff0000'}
    text2:
      default: {color: '#00ff00'}
    text3:
      default: {color: '#0000ff', margin-left: 4px, text-overflow: ellipsis, background-color: '#223344', padding: 3px 8px, width: 112px, height: 34px, border: '1px solid #116633'}
rows:
  - - id: temp
      checkable: true
      text: Room
      text2: "23"
      text3: {entity: panel.runtime}
      styles:
        text3: {checked: {color: '#ff00ff', background-color: '#783421'}}
      layout_item: {text: first, text2: second, text3: third}
`
	p, err := build("buttonmatrix", config)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.IDs) != 1 || !bytes.Contains(p.Scene.Blob, []byte("text3:checked")) {
		t.Fatal("missing third slot")
	}
	if file := os.Getenv("TEXT_SLOTS_SCENE"); file != "" {
		var b bytes.Buffer
		b.Write(p.Scene.Blob)
		for _, v := range []string{"Unit", "Updated"} {
			binary.Write(&b, binary.LittleEndian, []uint32{0, uint32(len(v) + 1)})
			b.WriteString(v)
		}
		if err = os.WriteFile(file, b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Exercise new Grid and Flex scenes alongside the original three-text wire format.
	grid := strings.NewReplacer(
		"width: 480", "width: 640",
		"1fr 1fr 1fr", "1fr 1fr 1fr 1fr",
		"first second third", "first second third fourth",
		"    text3:\n", "    text4:\n      default: {color: '#00ffff', text-overflow: ellipsis}\n    text3:\n",
		"      text3: {entity: panel.runtime}", "      text3: Third\n      text4: {entity: panel.runtime}",
		"        text3: {checked:", "        text4: {checked: {color: '#ffff00'}}\n        text3: {checked:",
		"text3: third}", "text3: third, text4: fourth}",
	).Replace(config)
	flex := grid[:strings.Index(grid, "      display: grid")] + "      display: flex\n      justify-content: start\n" + grid[strings.Index(grid, "    text:\n"):]
	flex = strings.Replace(flex, "text: first, text2: second, text3: third, text4: fourth", "text4: {order: -1}", 1)
	for kind, cfg := range map[string]string{"grid": grid, "flex": flex} {
		latest, err := build("buttonmatrix", cfg)
		if err != nil {
			t.Fatal(kind, err)
		}
		if !bytes.Contains(latest.Scene.Blob, []byte("text4:checked")) {
			t.Fatal("missing text4 style")
		}
		if file := os.Getenv("TEXT_SLOTS_SCENE"); file != "" {
			var b bytes.Buffer
			b.Write(latest.Scene.Blob)
			for _, v := range []string{"Unit", "Updated"} {
				binary.Write(&b, binary.LittleEndian, []uint32{0, uint32(len(v) + 1)})
				b.WriteString(v)
			}
			if err = os.WriteFile(file+"."+kind, b.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := build("buttonmatrix", "styles: {items: {layout: {display: flex}}}\nrows: [[{id: a, text3: old}, {id: b, text4: new}]]"); err != nil {
		t.Fatal(err)
	}
	if _, err := build("buttonmatrix", "rows: [[{id: b, text4: new}]]"); err == nil {
		t.Fatal("text4 without layout")
	}
	raw := "\x00BM2\x00\x00\x00\x00\x01\x00\x00\x00\x03" + strings.Join([]string{"Room", "23", "Updated", "", "Room", "23", "Unit", ""}, "\x00")
	event, err := parseMatrixGesture(raw)
	if err != nil {
		t.Fatal(err)
	}
	b, err := p.matrixEvent("test", 1, event)
	if err != nil || b.Text3 != "Updated" || b.To.Text3 != "Updated" || b.From.Text3 != "Unit" {
		t.Fatal(b, err)
	}
	four := "\x00BM3" + raw[4:13] + strings.Join([]string{"Room", "23", "Third", "Updated", "now", "Room", "23", "Third", "Unit", "old"}, "\x00")
	event, err = parseMatrixGesture(four)
	if err != nil {
		t.Fatal(err)
	}
	b, err = p.matrixEvent("test", 1, event)
	if err != nil || b.Text4 != "Updated" || b.To.Text4 != "Updated" || b.From.Text4 != "Unit" || b.Image != "now" || b.From.Image != "old" {
		t.Fatal(b, err)
	}
	event.Current.Text4 = strings.Repeat("x", 1025)
	if _, err = p.matrixEvent("test", 1, event); err == nil {
		t.Fatal("oversize text4")
	}
	for _, bad := range []string{four[:len(four)-4], four + "\x00bad", raw[:len(raw)-1], raw + "\x00bad"} {
		if _, err = parseMatrixGesture(bad); err == nil {
			t.Fatal("bad snapshot")
		}
	}
}
