package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/editor"
)

// Keep the original two page containers, visibility bindings and motions.
func chartBenchPage(page *editor.Element, offset int) {
	palettes := [][4]string{
		{"#10243c", "#38bdf8", "#34d399", "#fbbf24"},
		{"#282344", "#c4b5fd", "#fb7185", "#67e8f9"},
		{"#0b3032", "#5eead4", "#a3e635", "#fdba74"},
		{"#352231", "#fda4af", "#fcd34d", "#d8b4fe"},
		{"#192c46", "#93c5fd", "#2dd4bf", "#fb923c"},
		{"#232d37", "#facc15", "#86efac", "#7dd3fc"},
		{"#f1f5ff", "#1d4ed8", "#7e22ce", "#b45309"},
		{"#fff6ea", "#b91c1c", "#047857", "#4338ca"},
		{"#e5f8f3", "#0369a1", "#9d174d", "#4d7c0f"},
		{"#f5edff", "#6d28d9", "#be123c", "#155e75"},
		{"#ffedf1", "#0f766e", "#9f1239", "#7c3aed"},
		{"#eef4f7", "#166534", "#1e40af", "#9a3412"},
	}
	page.Children = nil
	for i := 0; i < 6; i++ {
		n := i + offset
		p := palettes[n]
		id := fmt.Sprintf("trend_%02d", n)
		var y strings.Builder
		axis := "#bdd1e6"
		if offset > 0 {
			axis = "#42536b"
		}
		fmt.Fprintf(&y, `name: %s · %02d
x: %d
y: %d
width: 412
height: 384
point_count: 12
min: 0
max: 100
show_name: true
show_state: true
layout: {gap: auto}
styles:
  container: {background: '%s', padding: 20px, border-radius: %dpx}
  x_axis: {color: '%s', width: %dpx, opacity: 0.7}
  name: {color: '%s', font-size: %dpx}
  state: {font-size: %dpx}
  point: {size: %dpx, border-width: %dpx, border-color: '%s'}
  line:
`, page.ID, i+1, 12+422*(i%3), 10+396*(i/3), p[0], 6+4*(n%6), axis, 1+n%2, axis, 12+n%3, 13+n%4, 5+n%5, n%3, p[0])
		for k := 1; k <= 3; k++ {
			fmt.Fprintf(&y, "    line_%d: {color: '%s', width: %dpx}\n", k, p[k], 1+(k+n)%4)
		}
		y.WriteString("points:\n")
		for j := 0; j < 12; j++ {
			fmt.Fprintf(&y, "  - name: '%02d'\n", j+1)
			for k := 1; k <= 3; k++ {
				fmt.Fprintf(&y, "    value_line_%d: {entity: sensor.%s_%d_%02d}\n", k, id, k, j)
			}
			y.WriteString("    styles:\n")
			for k := 1; k <= 3; k++ {
				fmt.Fprintf(&y, "      state_line_%d: {color: '%s'}\n", k, p[k])
			}
		}
		page.Children = append(page.Children, editor.Element{UID: id, ID: id, Type: "line_chart", YAML: y.String()})
	}
}

func TestLineChartPages(t *testing.T) {
	dest := os.Getenv("HMI_CHART_PAGES")
	base, err := os.ReadFile("testdata/buttonmatrix/pages/pages.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"chart", "control"} {
		if mode == "control" && dest == "" {
			continue
		}
		g, dir := resourceTestGateway(t)
		var doc editor.Document
		if err := json.Unmarshal(base, &doc); err != nil || len(doc.Children) != 2 {
			t.Fatal(err)
		}
		if mode == "chart" {
			doc.Resources = ""
			for i := range doc.Children {
				chartBenchPage(&doc.Children[i], 6*i)
			}
		} else {
			files, err := filepath.Glob(filepath.Join(os.Getenv("HMI_MATRIX_ASSETS"), "*.svg"))
			if err != nil || len(files) != 25 {
				t.Fatal(err, len(files))
			}
			for _, path := range files {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, filepath.Base(path)), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for i, color := range []string{"#244263", "#35504B"} {
				m := &doc.Children[i].Children[0]
				m.YAML = strings.Replace(m.YAML, "    default: {background-color: '"+color+"', border-radius: 16px, color: '#ffffff'}",
					"    container: {default: {background-color: '"+color+"', border-radius: 16px}}\n    text: {default: {color: '#ffffff'}}\n    text2: {default: {color: '#ffffff'}}", 1)
			}
		}
		raw, err := json.MarshalIndent(doc, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		project := project{Layout: raw}
		if err = g.compileStyles(&project); err != nil {
			t.Fatal(err)
		}
		bd, err := layoutBindings(project)
		if err != nil {
			t.Fatal(err)
		}
		labels := 0
		for _, d := range bd.Bindings {
			if strings.HasSuffix(d.Target.Property, "_show_state") && d.Value == "1" {
				labels++
			}
		}
		var routes strings.Builder
		for _, id := range project.Scene.IDs {
			a := bd.Bindings[id-1].Target
			fmt.Fprintf(&routes, "%s %s%s\n", a.Widget, a.Property, strings.TrimRight(" "+a.Item, " "))
		}
		slots := routes.String()
		if strings.Count(slots, " visible\n") != 2 || (mode == "chart" && (len(project.Scene.IDs) != 434 || strings.Count(slots, "_value\n") != 432 || labels != 432)) || (mode == "control" && (len(project.Scene.IDs) != 52 || strings.Count(slots, " text2 ") != 50)) {
			t.Fatal(mode, len(project.Scene.IDs), labels)
		}
		t.Log(mode, len(project.Scene.IDs), labels, len(project.Scene.Blob))
		if dest == "" {
			continue
		}
		write := func(name string, data []byte) {
			if err := os.WriteFile(filepath.Join(dest, name), data, 0644); err != nil {
				t.Fatal(err)
			}
		}
		write(mode+".json", raw)
		write(mode+".routes", []byte(slots))
		write(mode+".bin", project.Scene.Blob)
		if mode == "control" {
			cache, err := os.ReadDir(g.resourceDir())
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range cache {
				if len(f.Name()) != 64 {
					continue
				}
				data, err := os.ReadFile(filepath.Join(g.resourceDir(), f.Name()))
				if err != nil {
					t.Fatal(err)
				}
				write(f.Name(), data)
			}
		}
	}
}
