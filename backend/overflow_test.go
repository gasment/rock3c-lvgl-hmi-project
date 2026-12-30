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

func TestOverflowScene(t *testing.T) {
	g := testGateway(t)
	var boxes []editor.Element
	for i, config := range []string{
		"overflow_x: auto\noverflow_y: hidden\nshow_scrollbar: false",
		"overflow_y: scroll\noverflow_x: clip\nstyles: {scrollbar: {width: 6px, border-radius: 3px, padding: 5px 2px, background: '#123456', opacity: 0.5}}",
		"overflow_x: visible\noverflow_y: auto",
		"style: {overflow: visible}",
		"overflow_x: scroll\nstyle: {overflow-x: auto}\nstyles: {container: {overflow: hidden scroll}}",
		"class: mixed",
		"overflow_x: auto\noverflow_y: auto",
		"",
	} {
		id := string(rune('a' + i))
		dims := "width: 100\nheight: 80\n"
		child := "width: 250\nheight: 200"
		if i == 6 {
			dims = "width: var(--w)\nheight: var(--h)\n"
			child = "width: 200%\nheight: calc(200% + 10px)"
		}
		boxes = append(boxes, editor.Element{UID: id, ID: id, Type: "blank", YAML: dims + config, Children: []editor.Element{
			{UID: id + "c", ID: id + "c", Type: "blank", YAML: child},
		}})
	}
	compile := func(nodes []editor.Element) (project, error) {
		raw, err := json.Marshal(editor.Document{Version: 4, CSS: ":root {--w: 100px; --h: 80px;} .mixed {overflow: scroll auto}", Children: nodes})
		if err != nil {
			t.Fatal(err)
		}
		p := project{Layout: raw}
		err = g.compileStyles(&p)
		return p, err
	}
	for _, y := range []string{"overflow_x: invalid", "overflow_x: true", "overflow_y: clip\noverflow_x: visible", "style: {overflow: clip visible}", "style: {overflow: scroll auto hidden}"} {
		if _, err := compile([]editor.Element{{UID: "bad", ID: "bad", Type: "blank", YAML: y}}); err == nil || strings.Contains(y, "visible") && !strings.Contains(err.Error(), "visible") {
			t.Errorf("invalid combination %q: %v", y, err)
		}
	}
	p, err := compile(boxes)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.IDs) != 2 {
		t.Fatal(p.Scene.IDs)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	var data bytes.Buffer
	data.Write(p.Scene.Blob)
	for _, wh := range [][2]uint32{{100, 80}, {240, 210}, {40, 30}, {100, 80}} {
		for i, id := range p.Scene.IDs {
			prop := ""
			for _, d := range doc.Bindings {
				if d.ID == id {
					prop = d.Target.Property
				}
			}
			v := wh[0]
			if prop == "height" {
				v = wh[1]
			} else if prop != "width" {
				t.Fatal(prop)
			}
			if err := binary.Write(&data, binary.LittleEndian, []uint32{uint32(i), 0, v}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if file := os.Getenv("OVERFLOW_SCENE"); file != "" {
		if err := os.WriteFile(file, data.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScrollbarBindings(t *testing.T) {
	g := testGateway(t)
	const config = `overflow_y: auto
variables: {thickness: 7}
show_scrollbar: var(--show)
styles:
  scrollbar:
    width: '[[[ return variables.thickness; ]]]'
    border-radius: 3px
    border: '1px solid #fff'
    padding: var(--space)
    background: var(--ink)
    opacity: '[[[ return 0.8; ]]]'
`
	p := dynamicProject(t, "blank", config)
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	doc, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, defs := range [][]binding.Definition{doc.Bindings, previewDefinitions(p.EditorBindings, p.Styles)} {
		engine, err := binding.Compile(binding.Document{Version: binding.Version, Bindings: defs}, nil)
		if err != nil {
			t.Fatal(err)
		}
		snap := binding.Snapshot{CSS: p.Styles.Variables()}
		snap.CSS["--show"] = "true"
		get := func(changes ...string) map[string]any {
			out := map[string]any{}
			for _, r := range engine.Evaluate(snap, changes...) {
				if r.Error != "" {
					t.Fatal(r)
				}
				a := defs[r.ID-1].Target
				if a.Part == "scrollbar" || a.Property == "show_scrollbar" {
					out[a.Property] = r.Value
				}
			}
			return out
		}
		got := get("*")
		if got["width"] != int32(7) || got["opa"] != int32(204) || got["bg_color"] != uint32(0x123456) || got["bg_opa"] != int32(128) || got["pad_left"] != int32(4) || got["border_width"] != int32(1) || got["show_scrollbar"] != true {
			t.Fatal(got)
		}
		snap.CSS["--show"] = "false"
		snap.CSS["--ink"] = "#123"
		got = get("css:--show", "css:--ink")
		if len(got) != 3 || got["show_scrollbar"] != false || got["bg_color"] != uint32(0x112233) || got["bg_opa"] != int32(255) {
			t.Fatal(got)
		}
	}
	for _, bad := range []string{"show_scrollbar: 1", "show_scrollbar: 'false'", "styles: {scrollbar: {width: 2%}}", "styles: {scrollbar: {height: 10px}}", "styles: {scrollbar: {border-radius: 4px 0}}", "styles: {scrollbar: {background: 'linear-gradient(red, blue)'}}"} {
		p := dynamicProject(t, "blank", bad)
		if err := g.compileStyles(&p); err == nil {
			t.Errorf("accepted invalid scrollbar %s", bad)
		}
	}
	raw, err := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{}, Popups: []editor.Element{{ID: "popup1", UID: "popup1", Type: "popup", YAML: "overflow_y: scroll\nshow_scrollbar: true\nstyles: {scrollbar: {opacity: 0.4}}"}}})
	if err != nil {
		t.Fatal(err)
	}
	p = project{Layout: raw}
	if err := g.compileStyles(&p); err != nil || !bytes.Contains(p.Scene.Blob, []byte("scrollbar:default")) {
		t.Fatal(err)
	}
}
