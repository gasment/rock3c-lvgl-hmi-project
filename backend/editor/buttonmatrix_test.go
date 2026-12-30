package editor

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/binding"
	"rock3c_lvgl_hmi/backend/scene"
)

func TestMatrixOptimistic(t *testing.T) {
	const controlled = "one_checked: true\nchecked_button: {entity: panel.theme_current}\nrows: [[{id: light, text: L}, {id: dark, text: D, checkable: false}]]"
	for _, bad := range []string{"optimistic: 1", "sync_timeout: 0", "sync_timeout: 600001", "sync_timeout: 1.5", "sync_timeout: true"} {
		if _, err := lowerButtonMatrix(t, bad+"\n"+controlled); err == nil {
			t.Fatal(bad)
		}
	}
	for _, tc := range []struct {
		prefix string
		ms     int
	}{
		{"", 0}, {"optimistic: false\nsync_timeout: 100\n", 0}, {"optimistic: true\n", 3000}, {"optimistic: true\nsync_timeout: 600000\n", 600000},
	} {
		result, err := lowerButtonMatrix(t, tc.prefix+controlled)
		if err != nil {
			t.Fatal(err)
		}
		m := result.Nodes[0].ButtonMatrix
		if m.SyncTimeout != tc.ms || (m.Keys[0].Ctrl&scene.ButtonMatrixCheckable != 0) != (tc.ms != 0) || m.Keys[1].Ctrl&scene.ButtonMatrixCheckable != 0 {
			t.Fatalf("%+v", m)
		}
	}
}

func TestMatrixSharedLayout(t *testing.T) {
	const config = `styles:
  items:
    layout:
      display: grid
      grid-template-areas: |
        "icon label"
        "icon ."
      gap: 2px 7px
rows:
  - - id: first
      text: {entity: panel.runtime}
      image: {src: fan}
      styles: {container: {checked: {background-color: red}}}
      layout_item: {image: icon, text: {grid-area: label, justify-self: end}}
    - id: next
      text: Hello
      layout_item: {text: icon}
`
	r, err := lowerButtonMatrix(t, config)
	if err != nil {
		t.Fatal(err)
	}
	node := r.Nodes[0]
	bm := node.ButtonMatrix
	if len(node.PartStyles) != 1 || bm.Layout.Gap != [2]int{7, 2} || bm.Keys[0].Slots[0].Span[1] != 2 || bm.Keys[0].Slots[1].Align[0] != 2 || bm.Keys[1].Slots[1].Span[1] != 2 || bm.Keys[0].Controlled&scene.ButtonMatrixControlledText == 0 {
		t.Fatal(bm)
	}
	for _, pair := range [][2]string{{"    layout:", "    checked: {background: red}\n    layout:"}, {"    layout:", "    text: {unknown: {color: red}}\n    layout:"}, {"grid-area: label", "grid-area: missing"}, {"grid-area: label", "grid-area: icon"}, {"image: icon", "image: {order: 1}"}, {"gap: 2px 7px", "gap: -3px"}, {"display: grid", "display: flex"}, {"text: icon", "image: icon"}, {"icon .", "label ."}} {
		if _, err := lowerButtonMatrix(t, strings.Replace(config, pair[0], pair[1], 1)); err == nil {
			t.Fatal(pair)
		}
	}
}

func lowerButtonMatrix(t *testing.T, yaml string) (Result, error) {
	t.Helper()
	return lowerSelectionWidget(t, "buttonmatrix", yaml)
}

func lowerSelectionWidget(t *testing.T, kind, yaml string) (Result, error) {
	t.Helper()
	raw, err := json.Marshal(Document{Version: 4, Children: []Element{{
		UID: "u", ID: "matrix_1", Type: kind, YAML: yaml,
	}}})
	if err != nil {
		t.Fatal(err)
	}
	return Lower(raw)
}

func TestButtonMatrixRowHeight(t *testing.T) {
	const rows = "\nrows: [[{id: a, text: A}, {id: b, text: B}], [{id: c, text: C}]]"
	for _, tc := range []struct {
		yaml           string
		height, scroll int
	}{
		{"", 0, 0}, {"row_height: 1", 1, 2}, {"row_height: 80\noverflow_y: auto", 80, 2},
		{"row_height: 4096\noverflow_y: scroll", 4096, 3}, {"row_height: 62\noverflow_y: hidden", 62, 0},
	} {
		r, err := lowerButtonMatrix(t, tc.yaml+rows)
		if err != nil {
			t.Fatal(err)
		}
		m := r.Nodes[0].ButtonMatrix
		if m.Dynamic || m.VisibleRows != 0 || m.RowHeight != tc.height || m.ScrollY != tc.scroll {
			t.Fatalf("%s: %+v", tc.yaml, m)
		}
		for _, k := range m.Keys {
			const flags = scene.ButtonMatrixClickTrig | scene.ButtonMatrixNoRepeat
			if (k.Ctrl&flags == flags) != (tc.scroll != 0) {
				t.Fatal(k)
			}
		}
	}
	for _, bad := range []string{"row_height: 0", "row_height: 4097", "row_height: 2.5", "row_height: 10px", "overflow_y: visible", "overflow_x: auto"} {
		if _, err := lowerButtonMatrix(t, bad+rows); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestButtonMatrixTracks(t *testing.T) {
	const rows = "\nrows: [[{id: a, text: A},{id: b, text: B}], [{id: c, text: C},{id: d, text: D}]]"
	for _, tc := range []struct {
		yaml            string
		heights, widths []int
		scroll          int
	}{
		{"column_width: [80, 1fr]", nil, []int{80, -1, 80, -1}, 0},
		{"row_height: [1,4096]", []int{1, 4096}, nil, 2},
		{"row_height: [48,80]\ncolumn_width: [[80px, 1fr],[2fr,60]]\noverflow_y: scroll", []int{48, 80}, []int{80, -1, -2, 60}, 3},
		{"row_height: [48,80]\noverflow_y: hidden", []int{48, 80}, nil, 0},
	} {
		r, err := lowerButtonMatrix(t, tc.yaml+rows)
		if err != nil {
			t.Fatal(err)
		}
		m := r.Nodes[0].ButtonMatrix
		if m.RowHeight != 0 || m.ScrollY != tc.scroll || !slices.Equal(m.RowHeights, tc.heights) || !slices.Equal(m.ColumnWidths, tc.widths) {
			t.Fatal(m)
		}
	}
	for _, bad := range []string{"row_height: []", "row_height: [0, 1]", "row_height: [42]", "row_height: [1, 4097]", "row_height: [2, 2.5]", "row_height: [44, auto]", "column_width: 30", "column_width: []", "column_width: [1fr]", "column_width: [80, 0fr]", "column_width: [1, 100fr]", "column_width: [1, 4097]", "column_width: [[1,2],[3]]", "column_width: [[1,2]]", "column_width: [[1,2],3]", "column_width: [1,[2]]"} {
		if _, err := lowerButtonMatrix(t, bad+rows); err == nil {
			t.Error(bad)
		}
	}
}

func TestButtonMatrixLowerStatic(t *testing.T) {
	yaml := `one_checked: true
selected_button: a
checked_button: a
rows:
  - - {id: a, text: A, checkable: true}
    - {id: b, text: B, checkable: true}
  - - {id: c, text: C, checkable: true}
`
	result, err := lowerButtonMatrix(t, yaml)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Nodes) != 1 || result.Nodes[0].ButtonMatrix == nil {
		t.Fatal(result.Nodes)
	}
	matrix := result.Nodes[0].ButtonMatrix
	if !matrix.OneChecked || matrix.Selected != 0 || len(matrix.Keys) != 3 {
		t.Fatalf("%+v", matrix)
	}
	if matrix.Rows[0] != 2 || matrix.Rows[1] != 1 {
		t.Fatal(matrix.Rows)
	}
	if matrix.Keys[0].Ctrl&scene.ButtonMatrixChecked == 0 || matrix.Keys[1].Ctrl&scene.ButtonMatrixChecked != 0 {
		t.Fatal(matrix.Keys)
	}
	if len(result.Bindings) != 2 {
		t.Fatal(result.Bindings)
	}
	for _, d := range result.Bindings {
		if d.Target.Property != "selected_button" && d.Target.Property != "checked_button" {
			t.Fatal(d)
		}
	}
	doc := binding.Document{Version: binding.Version, Bindings: result.Bindings}
	if _, err := binding.Compile(doc, nil); err != nil {
		t.Fatal(err)
	}
	program, err := scene.Compile(result.Raw, doc)
	if err != nil {
		t.Fatal(err)
	}
	if len(program.Blob) < 4 || string(program.Blob[:4]) != "SCN4" {
		t.Fatalf("magic %q", program.Blob[:4])
	}
}

func TestButtonMatrixLowerItemBindings(t *testing.T) {
	yaml := `entity: panel.demo
rows:
  - - {id: a, text: "[[[ return entity.state; ]]]", width: "[[[ return 2; ]]]"}
    - {id: b, text: B, hidden: "[[[ return true; ]]]"}
`
	result, err := lowerButtonMatrix(t, yaml)
	if err != nil {
		t.Fatal(err)
	}
	matrix := result.Nodes[0].ButtonMatrix
	if matrix == nil || len(matrix.Keys) != 2 {
		t.Fatal(result.Nodes)
	}
	if matrix.Keys[0].Text != " " || matrix.Keys[0].Controlled&scene.ButtonMatrixControlledText == 0 ||
		matrix.Keys[0].Controlled&scene.ButtonMatrixControlledWidth == 0 ||
		matrix.Keys[1].Controlled&scene.ButtonMatrixControlledHidden == 0 {
		t.Fatal(matrix.Keys)
	}
	found := map[string]bool{}
	for _, d := range result.Bindings {
		if d.Target.Item != "" {
			found[d.Target.Item+"/"+d.Target.Property] = true
		}
	}
	for _, key := range []string{"a/text", "a/width", "b/hidden"} {
		if !found[key] {
			t.Fatalf("missing item binding %s in %+v", key, result.Bindings)
		}
	}
	doc := binding.Document{Version: binding.Version, Bindings: result.Bindings}
	if _, err := binding.Compile(doc, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := scene.Compile(result.Raw, doc); err != nil {
		t.Fatal(err)
	}
}

func TestButtonMatrixLowerActions(t *testing.T) {
	yaml := `tap_action: {action: none}
rows:
  - - {id: a, text: A, hold_action: {action: none}, value_changed_action: {action: none}}
    - {id: b, text: B, tap_action: {action: none}}
`
	result, err := lowerButtonMatrix(t, yaml)
	if err != nil {
		t.Fatal(err)
	}
	actions := result.ButtonActions["matrix_1"]
	if len(actions) != 2 || actions[0].Item != "a" || actions[0].Index != 0 ||
		actions[1].Item != "b" || actions[1].Index != 1 {
		t.Fatalf("%+v", actions)
	}
	if result.Actions["matrix_1"] == nil {
		t.Fatal(result.Actions)
	}
}

func TestButtonMatrixLowerRejects(t *testing.T) {
	cases := map[string]string{
		"missing rows":                   "one_checked: true",
		"empty text":                     "rows:\n  - - {id: a, text: ''}",
		"duplicate id":                   "rows:\n  - - {id: a, text: A}\n    - {id: a, text: B}",
		"width range":                    "rows:\n  - - {id: a, text: A, width: 16}",
		"unknown field":                  "rows:\n  - - {id: a, text: A, unknown: true}",
		"checked button without single":  "checked_button: a\nrows:\n  - - {id: a, text: A}",
		"checked button and key checked": "one_checked: true\nchecked_button: a\nrows:\n  - - {id: a, text: A, checked: true}",
		"multiple checked":               "one_checked: true\nrows:\n  - - {id: a, text: A, checked: true}\n    - {id: b, text: B, checked: true}",
		"selected missing":               "selected_button: nope\nrows:\n  - - {id: a, text: A}",
		"native tap conflict":            "tap_action: {action: x}\nvalue_changed_action: {action: y}\nrows:\n  - - {id: a, text: A}",
	}
	for name, yaml := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := lowerButtonMatrix(t, yaml); err == nil {
				t.Fatal("expected error")
			} else if !strings.Contains(err.Error(), "buttonmatrix") && !strings.Contains(err.Error(), "按键") && !strings.Contains(err.Error(), "rows") &&
				!strings.Contains(err.Error(), "checked") && !strings.Contains(err.Error(), "selected_button") && !strings.Contains(err.Error(), "value_changed") {
				t.Logf("error: %v", err)
			}
		})
	}
}
