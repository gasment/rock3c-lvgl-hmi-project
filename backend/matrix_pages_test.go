package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

// TestMatrixPages emits a real editor-compiled scene and its ordered route table.
func TestMatrixPages(t *testing.T) {
	dest := os.Getenv("HMI_MATRIX_PAGES")
	if dest == "" {
		t.Skip("set HMI_MATRIX_PAGES to a directory containing the panel SVGs")
	}
	g, dir := resourceTestGateway(t)
	files, err := filepath.Glob(filepath.Join(dest, "*.svg"))
	if err != nil {
		t.Fatal(err)
	}
	resources := "resources:\n"
	n := 0
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "<!DOCTYPE") || strings.Contains(string(data), "animate") || strings.Contains(path, "relic") || strings.Contains(path, "webkit") || strings.Contains(path, "cam_logo") {
			continue
		}
		name := filepath.Base(path)
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		resources += fmt.Sprintf("  icon%d: {path: %s}\n", n, name)
		n++
		if n == 25 {
			break
		}
	}
	if n != 25 {
		t.Fatal(n)
	}
	doc := editor.Document{Version: 4, Resources: resources}
	for i, id := range []string{"A", "B"} {
		page := fmt.Sprintf(`width: 1280
height: 800
show_container: '[[[ return states["panel.theme_current"]?.state === "%s"; ]]]'
enterEffect: %s
exitEffect: %s
enterDistance: 1280
exitDistance: 1280
enterDuration: 400
exitDuration: 400
style: {background-color: '#101826'}`, []string{"light", "dark"}[i], []string{"left", "right"}[i], []string{"left", "right"}[i])
		matrix := `x: 12
'y': 10
width: 1256
height: 780
styles:
  container: {gap: 10px, background-color: transparent}
  items:
    layout:
      display: grid
      grid-template-columns: 88px 132px
      grid-template-rows: 36px 36px
      grid-template-areas: |
        "icon title"
        "icon value"
      gap: 4px
rows:
`
		if os.Getenv("HMI_MATRIX_BOXES") == "1" {
			matrix = strings.Replace(matrix, "    layout:", `    text2:
      default:
        background-color: '#245590'
        border-radius: 12px
        padding: 3px 10px
        border: '1px solid #519ADC'
        box-shadow: '0 2px 4px #00000055'
    layout:`, 1)
		}
		for j := 0; j < 25; j++ {
			prefix := "    "
			if j%5 == 0 {
				prefix = "  - "
			}
			matrix += fmt.Sprintf("%s- id: key%d\n      styles: {container: {default: {background-color: '%s', border-radius: 16px}}}\n      text: '%s Sensor %02d'\n      text2: {entity: panel.runtime}\n      image: {src: icon%d, width: 64, height: 64}\n      layout_item: {image: icon, text: {grid-area: title, justify-self: start}, text2: {grid-area: value, justify-self: start}}\n", prefix, j, []string{"#244263", "#35504B"}[i], id, j+1, (j+i*7)%25)
		}
		doc.Children = append(doc.Children, editor.Element{UID: id, ID: id, Type: "blank", YAML: page, Children: []editor.Element{{UID: "matrix" + id, ID: "matrix" + id, Type: "buttonmatrix", YAML: matrix}}})
	}
	raw, _ := json.MarshalIndent(doc, "", "  ")
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	bd, err := layoutBindings(p)
	if err != nil {
		t.Fatal(err)
	}
	routes := ""
	for _, id := range p.Scene.IDs {
		for _, d := range bd.Bindings {
			if d.ID == id {
				routes += fmt.Sprintf("%s %s %s\n", d.Target.Widget, d.Target.Property, d.Target.Item)
			}
		}
	}
	if len(p.Scene.IDs) != 52 || strings.Count(routes, "text2") != 50 || strings.Count(routes, "visible") != 2 {
		t.Fatal(routes)
	}
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dest, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("pages.bin", p.Scene.Blob)
	write("pages.routes", []byte(routes))
	write("pages.json", raw)
	cache, err := os.ReadDir(g.resourceDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range cache {
		if len(f.Name()) == 64 {
			data, err := os.ReadFile(filepath.Join(g.resourceDir(), f.Name()))
			if err != nil {
				t.Fatal(err)
			}
			write(f.Name(), data)
		}
	}
}
