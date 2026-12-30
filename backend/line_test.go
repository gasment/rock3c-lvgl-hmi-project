package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/editor"
)

func TestLineScene(t *testing.T) {
	g := testGateway(t)
	const config = `x: 0
y: 0
fitWidth: true
fitHeight: true
points:
  - {x: 4, y: 10}
  - {x: 40, y: 10}
  - {x: 40, y: 50}
  - {x: {entity: panel.runtime}, y: 50}
styles:
  line: {stroke: '#ff2200', stroke-width: 4px, stroke-linecap: round}
  container: {background: transparent}
`
	build := func(y string) (project, error) {
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{{UID: "l", ID: "l", Type: "line", YAML: y}}})
		p := project{Layout: raw}
		err := g.compileStyles(&p)
		return p, err
	}
	for _, bad := range []string{"points: []", "points: [{x: 1, y: 1}]", "points: [{x: 0}, {}, {}, {}]", strings.Replace(config, "x: 4,", "x: 99999,", 1), strings.Replace(config, "round", "square", 1)} {
		if _, err := build(bad); err == nil {
			t.Fatal(bad)
		}
	}
	two := "width: 710\nheight: 3\npoints: [{x: 0, y: 1}, {x: 710, y: 1}]\nstyles: {line: {stroke-width: 1px}}"
	many := "fitWidth: true\npoints:\n" + strings.Repeat("  - {x: 1, y: 1}\n", 10) + "  - {x: {entity: panel.runtime}, y: 5}\n"
	for suffix, source := range map[string]string{".two": two, ".many": many} {
		project, err := build(source)
		if err != nil {
			t.Fatal(err)
		}
		if path := os.Getenv("LINE_SCENE"); path != "" {
			var buf bytes.Buffer
			buf.Write(project.Scene.Blob)
			if suffix == ".many" {
				binary.Write(&buf, binary.LittleEndian, []uint32{0, 0, 80})
			}
			if err := os.WriteFile(path+suffix, buf.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	p, err := build(config)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Scene.Handles) != 1 || len(p.Scene.IDs) != 1 {
		t.Fatal(p.Scene.Handles, p.Scene.IDs)
	}
	var out bytes.Buffer
	out.Write(p.Scene.Blob)
	for _, x := range []uint32{100, 60} {
		binary.Write(&out, binary.LittleEndian, []uint32{0, 0, x})
	}
	if path := os.Getenv("LINE_SCENE"); path != "" {
		if err := os.WriteFile(path, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
