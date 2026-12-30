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

// TestSliderPages keeps the original matrix A, transitions and 25 resources.
func TestSliderPages(t *testing.T) {
	dest := os.Getenv("HMI_SLIDER_PAGES")
	if dest == "" {
		t.Skip("set HMI_SLIDER_PAGES to the fixture directory")
	}
	g, dir := resourceTestGateway(t)
	base, err := os.ReadFile("testdata/buttonmatrix/pages/pages.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc editor.Document
	if err = json.Unmarshal(base, &doc); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(dest, "*.svg"))
	if err != nil || len(files) != 25 {
		t.Fatal(err, len(files))
	}
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, filepath.Base(file)), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Migrate the archived common style to the current grouped schema.
	matrix := &doc.Children[0].Children[0]
	matrix.YAML = strings.Replace(matrix.YAML, "    default: {background-color: '#244263', border-radius: 16px, color: '#ffffff'}", `    container: {default: {background-color: '#244263', border-radius: 16px}}
    text: {default: {color: '#ffffff'}}
    text2: {default: {color: '#ffffff'}}`, 1)
	page := &doc.Children[1]
	page.Children = nil
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("slider_%02d", i)
		y := fmt.Sprintf("x: %d\ny: %d\nwidth: 544\nheight: 14\n", 48+640*(i/20), 22+39*(i%20))
		if i < 20 {
			y += fmt.Sprintf("mode: readonly\nvalue: %d\ngrow: {enabled: true, interval: 0, duration: 400}\nstyles:\n  fill:\n    default: {background-color: '#2dd4bf'}\n", 25+(i*17)%76)
		} else {
			y += "mode: readwrite\nentity: panel." + id + "\nanim_duration: 300\ntouch_extend: 10\n"
		}
		page.Children = append(page.Children, editor.Element{UID: id, ID: id, Type: "slider", YAML: y})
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
	if len(p.Scene.IDs) != 47 || strings.Count(routes, "text2") != 25 || strings.Count(routes, "value") != 20 || strings.Count(routes, "visible") != 2 {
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
