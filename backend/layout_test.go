package main

import (
	"encoding/json"
	"os"
	"rock3c_lvgl_hmi/backend/editor"
	"strings"
	"testing"
)

func TestLayerScene(t *testing.T) {
	g := testGateway(t)
	raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{
		{UID: "a", ID: "overlay", Type: "blank", YAML: "layer: top\nz: -100\nx: 0\ny: 0\nwidth: 60\nheight: 100\nstyle: {background: '#ff0000'}"},
		{UID: "b", ID: "content", Type: "blank", YAML: "layer: main\nx: 0\ny: 0\nwidth: 120\nheight: 100\nstyle: {background: '#00ff00'}"},
		{UID: "c", ID: "wallpaper", Type: "blank", YAML: "layer: bottom\nz: 100\nx: 0\ny: 0\nwidth: 180\nheight: 100\noverflow_x: auto\nstyle: {background: '#0000ff'}", Children: []editor.Element{
			{UID: "d", ID: "child", Type: "blank", YAML: "width: 1\nheight: 1"},
		}},
	}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("LAYER_SCENE"); path != "" {
		if err := os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestUnifiedLayoutScene(t *testing.T) {
	g := testGateway(t)
	node := func(id, config string, children ...editor.Element) editor.Element {
		return editor.Element{UID: id, ID: id, Type: "blank", YAML: config, Children: children}
	}
	grid := node("grid", "layoutMode: grid\nwidth: 320\nheight: 200\nlayout: {columns: '60px 1fr 1fr', rows: '60px 1fr', gap: 10}\nstyle:\n  padding: 10px\n  grid-template-areas: |\n    \"banner banner .\"\n    \". . bottom\"",
		node("auto", "width: 25\nheight: 20"),
		node("overlay", "x: 0\ny: 45\nwidth: 12\nheight: 13"),
		node("span", "style: {grid-area: banner, justify-self: stretch, align-self: stretch}\nwidth: 20\nheight: 20"),
		node("bottom", "width: 20\nheight: 20\nlayout_item: {grid_row: 2, grid_column: 3, justify_self: end, align_self: end}"))
	flow := node("flow", "layoutMode: flex\ny: 250\nwidth: 140\nheight: 110\nlayout: {direction: row, wrap: wrap, gap: 20, column_gap: 10, row_gap: 7}",
		node("a", "width: 60\nheight: 25"),
		node("b", "width: 60\nheight: 25"),
		node("c", "width: 60\nheight: 25"),
		node("pin", "y: 12\nwidth: 12\nheight: 12"))
	weighted := node("weighted", "y: 380\nwidth: 450\nheight: 150\nlayout: {gap: 10, wrap: nowrap}\nstyle: {padding: 10px}",
		node("large", "width: 75\nheight: 40\nlayout_item: {order: 3, flex_grow: 2}"),
		node("fixed", "width: 80\nheight: 40\nlayout_item: {order: 1, margin_left: 10, margin_right: 5, margin_top: 4, margin_bottom: 3}"),
		node("small", "width: 80\nheight: 40\nlayout_item: {order: 2, flex_grow: 1}"))
	inset := node("inset_grid", "y: 550\nwidth: 140\nheight: 100\nlayoutMode: grid",
		node("inset_item", "layout_item: {margin_top: 3, margin_left: 4, margin_bottom: 5, margin_right: 6, justify_self: stretch, align_self: stretch}"))
	slots := func(id, layout string) editor.Element {
		parent := node(id, "x: 500\nwidth: 320\nheight: 150\nlayoutMode: flex\nlayout: {gap: 5, "+layout+"}")
		for _, suffix := range []string{"a", "b", "c", "d", "e", "f"} {
			parent.Children = append(parent.Children, node(id+suffix, "width: 40\nheight: 20"))
		}
		parent.Children = append(parent.Children, node(id+"pin", "x: 180\ny: 12\nwidth: 12\nheight: 12"))
		return parent
	}
	rows := slots("slot_row", "slots: {rows: 2, columns: 3}")
	cols := slots("slot_column", "slots: {rows: 2}")
	reverse := slots("slot_reverse", "direction: row-reverse, slots: {columns: 2}")
	fixedSlots := node("fixed_slots", "layoutMode: flex\nwidth: 340\nheight: 170\nlayout: {slots: {rows: 2, columns: 3, compact: false}, gap: 10}\nstyle: {padding: 10px}",
		node("slotA", "width: 60\nheight: 30\nlayout_item: {grid_row: 2, grid_column: 3, flex_grow: 1}"),
		node("slotB", "width: 45\nheight: 24\nlayout_item: {grid_row: 1, grid_column: 2}"),
		node("slotC", "width: 20\nheight: 20\nx: 8\ny: 9"))
	fixedCols := node("fixed_cols", "layoutMode: flex\nwidth: 320\nheight: 150\nlayout: {slots: {rows: 2, compact: false}, gap: 10}",
		node("slotD", "width: 60\nheight: 30\nlayout_item: {grid_row: 1, grid_column: 3}"),
		node("slotE", "width: 35\nheight: 22"),
		node("slotF", "width: 35\nheight: 22"))
	fixedSpans := node("fixed_spans", "layoutMode: flex\nwidth: 320\nheight: 150\nlayout: {direction: column, slots: {rows: 2, columns: 3, compact: false}, gap: 10}",
		node("slotWide", "width: 20\nheight: 20\nlayout_item: {grid_row: 2, grid_column: 1 / span 2, justify_self: stretch, align_self: stretch}"),
		node("slotTall", "width: 20\nheight: 20\nlayout_item: {grid_row: 1 / 3, grid_column: 3, justify_self: stretch, align_self: stretch}"))
	ranked := editor.Element{UID: "rank", ID: "rank", Type: "blank", YAML: "x: 0\ny: 281\nwidth: 421\nheight: 393\nstyles: {container: {padding: 10px, border-radius: 20px}}\nlayoutMode: flex\nlayout: {slots: {columns: 3, rows: 9, compact: false}, columns: '3', rows: '5', justify_content: center, align_items: center}"}
	ranked.Children = []editor.Element{
		{UID: "name1", ID: "name1", Type: "label", YAML: "width: 84\nheight: 35\ntext: 'name'\nstyle: {text: {text-align: left}, container: {align-content: center, justify-content: center}}\nlayout_item: {grid_column: 1, grid_row: 2}"},
		{UID: "meter", ID: "meter", Type: "slider", YAML: "width: 218\nheight: 37\nmode: readonly\nvalue: 45\nlayout_item: {grid_column: 2, grid_row: 2}"},
		{UID: "value1", ID: "value1", Type: "label", YAML: "width: 99\nheight: 40\ntext: '8.88kwh'\nstyle: {text: {text-align: right}, container: {align-content: center, justify-content: center}}\nlayout_item: {grid_column: 3, grid_row: 2}"},
		{UID: "meter2", ID: "meter2", Type: "slider", YAML: "width: 218\nheight: 37\nmode: readonly\nvalue: 45\nlayout_item: {grid_column: 2, grid_row: 3}"},
	}
	pixels := node("fixed_pixels", "width: 460\nheight: 160\nlayoutMode: flex\nlayout: {slots: {columns: 3, compact: false, column_width: [84, 218, 99], row_height: 40}, column_gap: 6, row_gap: 5, align_items: center, justify_content: center}",
		node("wide_fixed", "width: 240\nheight: 30\nlayout_item: {grid_column: 2, grid_row: 1}"),
		node("last_fixed", "width: 79\nheight: 20\nlayout_item: {grid_column: 3, grid_row: 2}"),
		node("span_fixed", "layout_item: {grid_column: 1 / span 2, grid_row: 3, justify_self: stretch, align_self: stretch}"))
	mixed := node("mixed", "width: 421\nheight: 240\nstyles: {container: {padding: 10px}}\nlayoutMode: flex\nlayout: {slots: {columns: 3, rows: 3, compact: false, column_width: [84, 1fr, 99], row_height: [auto, 1fr, 2fr]}, row_gap: 5}",
		node("mix_top", "width: 60\nheight: 30\nlayout_item: {grid_column: 1, grid_row: 1}"),
		node("mix_wide", "width: 300\nheight: 20\nlayout_item: {grid_column: 2, grid_row: 1}"),
		node("mix_fill", "layout_item: {grid_column: 2, grid_row: 2, justify_self: stretch, align_self: stretch}"),
		node("mix_last", "width: 79\nheight: 20\nlayout_item: {grid_column: 3, grid_row: 3}"))
	weightedSlots := node("mix_second", "width: 400\nheight: 180\nlayoutMode: flex\nlayout: {slots: {columns: 4, rows: 3, compact: false, column_width: [auto, 2fr, 1fr, 40px], row_height: [30, auto, 1fr]}, column_gap: 10}",
		node("mix_measure", "width: 60\nheight: 33\nlayout_item: {grid_column: 1, grid_row: 2}"),
		node("mix_part", "layout_item: {grid_column: 3, grid_row: 3, justify_self: stretch, align_self: stretch}"),
		node("mix_span", "width: 250\nheight: 20\nlayout_item: {grid_column: 1 / span 2, grid_row: 1}"))
	adaptiveRows := node("adaptive_rows", "width: 421\nheight: 393\nstyles: {container: {padding: 10px}}\nlayoutMode: flex\nlayout: {slots: {columns: 3, rows: 9, compact: false, column_width: '60 1fr 60'}, align_items: center, justify_content: center}",
		node("title_bar", "width: 406\nheight: 70\nlayout_item: {grid_column: 1 / span 3, grid_row: 1}"),
		node("rank_meter", "width: 275\nheight: 30\nlayout_item: {grid_column: 2, grid_row: 2}"),
		node("rank_value", "width: 60\nheight: 40\nlayout_item: {grid_column: 3, grid_row: 2}"),
		node("row_span", "width: 10\nheight: 170\nlayout_item: {grid_column: 1, grid_row: 2 / span 2}"),
		node("row_fill", "height: 100\nlayout_item: {grid_column: 2, grid_row: 3, align_self: stretch}"),
		node("excluded", "x: 10\ny: 5\nheight: 300"))
	raw, _ := json.Marshal(editor.Document{Version: 4, CSS: "#weighted { display:flex; }", Children: []editor.Element{grid, flow, weighted, inset, rows, cols, reverse, fixedSlots, fixedCols, fixedSpans, ranked, pixels, mixed, weightedSlots, adaptiveRows}})
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("LAYOUT_SCENE"); path != "" {
		if err := os.WriteFile(path, p.Scene.Blob, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestFlexSlotCapacity(t *testing.T) {
	panel := editor.Element{UID: "dialog", ID: "dialog", Type: "popup",
		YAML: "layoutMode: flex\nlayout: {slots: {rows: 1, columns: 2}}\nlayer: top",
		Children: []editor.Element{
			{UID: "first", ID: "first", Type: "blank", YAML: "layout_item: {order: 2}"},
			{UID: "second", ID: "second", Type: "blank", YAML: "layout_item: {order: 1}"},
			{UID: "overlay", ID: "overlay", Type: "blank", YAML: "x: 0"},
		},
	}
	lower := func() (editor.Result, error) {
		raw, err := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{}, Popups: []editor.Element{panel}})
		if err != nil {
			t.Fatal(err)
		}
		return editor.Lower(raw)
	}
	result, err := lower()
	if err != nil {
		t.Fatal(err)
	}
	n := result.Nodes[0]
	if n.Popup == nil || n.Options[0]>>16 != 0x0201 || n.Options[0]&1 == 0 || len(n.Children) != 3 || n.Children[0].ID != "second" {
		t.Fatal("Flex popup lost slot counts, layer, or order", n)
	}
	panel.Children[2].YAML = "show_container: false"
	if _, err := lower(); err == nil || !strings.Contains(err.Error(), "槽位不足") {
		t.Fatal("hidden items still need capacity when shown", err)
	}
}

func TestFixedFlexSlots(t *testing.T) {
	g := testGateway(t)
	item := func(id, yaml string) editor.Element {
		return editor.Element{UID: id, ID: id, Type: "blank", YAML: yaml}
	}
	parent := item("panel", "layoutMode: flex\nlayout: {slots: {rows: 2, columns: 3, compact: false}}")
	parent.Children = []editor.Element{
		item("moved", "width: 70\nheight: 45\nlayout_item: {grid_column: 3, grid_row: 2}"),
		item("normal", "width: 70\nheight: 45"),
		item("floating", "x: 0\ny: 10"),
	}
	lower := func() (editor.Result, error) {
		raw, err := json.Marshal(editor.Document{Version: 4, CSS: "#panel {display:flex !important}", Children: []editor.Element{parent}})
		if err != nil {
			t.Fatal(err)
		}
		p := project{Layout: raw}
		if err := g.compileStyles(&p); err != nil {
			return editor.Result{}, err
		}
		return editor.Lower(raw)
	}
	r, err := lower()
	if err != nil {
		t.Fatal(err)
	}
	n := r.Nodes[0]
	if n.Attrs["data-flex-fixed"] != "row" || n.Attrs["data-grid-fixed"] != "1" || n.Options[0]>>16 != 0x0302 ||
		!strings.Contains(n.Style, "display:grid") || !strings.Contains(n.Children[0].Style, "grid-row:2") ||
		!strings.Contains(n.Children[0].Style, "grid-column:3") || !strings.Contains(n.Children[1].Style, "grid-column:1") ||
		strings.Contains(n.Children[2].Style, "grid-row") {
		t.Fatalf("wrong fixed slot lowering: %+v", n)
	}
	parent.Children[1].YAML = "layout_item: {grid_column: 3, grid_row: 2}"
	if _, err := lower(); err == nil {
		t.Fatal("duplicate fixed slot accepted")
	}
	parent.Children[1].YAML = "layout_item: {grid_column: 1 / span 2, grid_row: 1 / 3}"
	r, err = lower()
	if err != nil || !strings.Contains(r.Nodes[0].Children[1].Style, "grid-column:1 / span 2;grid-row:1 / span 2") {
		t.Fatal("fixed flex lost child span", err)
	}
	parent.Children[1].YAML = "layout_item: {grid_column: 2 / span 2, grid_row: 1 / 3}"
	if _, err := lower(); err == nil {
		t.Fatal("span overlaps pinned slot")
	}
	parent.YAML = strings.Replace(parent.YAML, "false", "true", 1)
	r, err = lower()
	if err != nil {
		t.Fatal(err)
	}
	n = r.Nodes[0]
	if n.Attrs["data-flex-fixed"] != "" || n.Options[0]>>16 != 0x0302 ||
		strings.Contains(n.Children[0].Style, "grid-column") || strings.Contains(n.Children[1].Style, "grid-column") {
		t.Fatal("compact mode must ignore stored grid positions", n)
	}
}

func TestFixedFlexAdaptiveAxes(t *testing.T) {
	for _, tc := range []struct {
		slots, size string
		want        int32
	}{
		{"columns: 3, column_width: 1fr", "", 0x0005},
		{"rows: 6, row_height: 1fr", "", 0x0200},
		{"rows: 6, columns: 3", "height: auto", 0x0300},
		{"rows: 6, columns: 3", "width: auto", 0x0006},
		{"rows: 6, columns: 3, column_width: 1fr, row_height: auto", "", 0},
		{"columns: 3", "", 0x0305},
	} {
		p := editor.Element{UID: "host", ID: "host", Type: "blank",
			YAML:     "layoutMode: flex\nlayout: {slots: {compact: false, " + tc.slots + "}}\n" + tc.size,
			Children: []editor.Element{{UID: "item", ID: "item", Type: "blank", YAML: "layout_item: {grid_column: 2, grid_row: 4 / span 2}"}}}
		raw, _ := json.Marshal(editor.Document{Version: 4, Children: []editor.Element{p}})
		r, err := editor.Lower(raw)
		if err != nil {
			t.Fatal(tc, err)
		}
		if got := r.Nodes[0].Options[0] >> 16; got != tc.want {
			t.Errorf("%v: got %04x, want %04x", tc, got, tc.want)
		}
	}
}

func TestGridAreasGlobal(t *testing.T) {
	g := testGateway(t)
	d := editor.Document{Version: 4, CSS: `.card { display:grid; grid-template-columns:64px 1fr; grid-template-areas:
 "icon title"
 "icon value"; }
 .card > .slot { grid-area: title }
 #icon { grid-area: icon }
 #pinned {grid-area: icon}`, Children: []editor.Element{
		{UID: "card", ID: "card", Type: "blank", YAML: "class: card", Children: []editor.Element{
			{UID: "icon", ID: "icon", Type: "blank", YAML: "class: slot"},
			{UID: "value", ID: "value", Type: "blank", YAML: "class: slot\nstyles: {container: {grid-area: value}}"},
			{UID: "pinned", ID: "pinned", Type: "blank", YAML: "x: 0"},
		}},
	}}
	raw, _ := json.Marshal(d)
	p := project{Layout: raw}
	if err := g.compileStyles(&p); err != nil {
		t.Fatal(err)
	}
	result, err := editor.Lower(raw)
	if err != nil {
		t.Fatal(err)
	}
	children := result.Nodes[0].Children
	if !strings.Contains(children[0].Style, "grid-row:1 / span 2") || !strings.Contains(children[1].Style, "grid-column:2 / span 1;grid-row:2") || strings.Contains(children[2].Style, "grid-") {
		t.Fatal(children)
	}
}
