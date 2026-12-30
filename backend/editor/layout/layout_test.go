package layout

import (
	"strings"
	"testing"
)

func TestFlexSlots(t *testing.T) {
	for _, tc := range []struct {
		rows, columns int
		style         map[string]any
		dir           string
	}{
		{2, 3, map[string]any{}, "row"},
		{2, 3, map[string]any{"flex-direction": "column"}, "column"},
		{2, 3, map[string]any{"flex-flow": "column-reverse wrap"}, "column-reverse"},
		{2, 0, map[string]any{"flex-direction": "row-reverse"}, "column-reverse"},
		{2, 0, map[string]any{}, "column"},
		{0, 3, map[string]any{"flex-flow": "wrap column-reverse"}, "row-reverse"},
		{0, 64, map[string]any{"flex-direction": "column"}, "row"},
	} {
		slots := map[string]any{"rows": tc.rows, "columns": tc.columns}
		cfg := map[string]any{"layoutMode": "flex", "layout": map[string]any{"slots": slots, "direction": "row", "wrap": "wrap", "gap": 6}}
		p, err := New(cfg, tc.style, false, false)
		if err != nil || p.Mode != Flex || p.SlotRows != tc.rows || p.SlotColumns != tc.columns ||
			p.Style["flex-direction"] != tc.dir || p.Style["flex-wrap"] != "nowrap" || p.Style["flex-flow"] != nil ||
			p.Style["gap"] != "6px" || p.Style["display"] != "flex" {
			t.Fatal(tc, p, err)
		}
	}
	for _, slots := range []any{nil, map[string]any{}, map[string]any{"rows": 0, "columns": ""}} {
		cfg := map[string]any{"layoutMode": "flex", "layout": map[string]any{"slots": slots}}
		p, err := New(cfg, map[string]any{}, false, false)
		if err != nil || p.SlotRows != 0 || p.SlotColumns != 0 || p.Style["flex-wrap"] != "wrap" {
			t.Fatal(slots, p, err)
		}
	}
	for _, slots := range []any{"2x3", map[string]any{"row": 2}, map[string]any{"rows": -1},
		map[string]any{"columns": 1.5}, map[string]any{"rows": 65}, map[string]any{"columns": true}} {
		cfg := map[string]any{"layout": map[string]any{"slots": slots}}
		if _, err := New(cfg, map[string]any{"display": "flex"}, false, false); err == nil {
			t.Fatal(slots)
		}
	}
}

func TestGridPlan(t *testing.T) {
	cfg := map[string]any{"layoutMode": "grid", "layout": map[string]any{"columns": "60px repeat(2, 1fr)", "gap": 8}}
	style := map[string]any{"row-gap": "12px"}
	p, err := New(cfg, style, false, true)
	if err != nil {
		t.Fatal(err)
	}
	cells, err := p.Place([]Item{
		{ID: "auto"},
		{ID: "pin", Absolute: true, Column: "1"},
		{ID: "span", Column: "1 / span 2", Row: "1 / 3"},
		{ID: "partial", Row: "2"},
		{ID: "last"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if cells[0].Column != 3 || cells[0].Row != 1 || cells[1].CSS() != "" || cells[2].Columns != 2 || cells[2].Rows != 2 || cells[3].Column != 3 || cells[4].Row != 3 {
		t.Fatal(cells)
	}
	if style["grid-template-rows"] != "repeat(3,auto)" || style["gap"] != "8px" || style["row-gap"] != "12px" {
		t.Fatal(style)
	}
	for _, bad := range [][]Item{
		{{Column: "1", Row: "1"}, {Column: "1", Row: "1"}},
		{{Column: "0"}}, {{Column: "3 / 5"}}, {{Row: "65"}}, {{XAlign: "bad"}}, {{Row: "1 / -1"}},
	} {
		if _, err := p.Place(bad); err == nil {
			t.Fatal(bad)
		}
	}
}

func TestFixedFlexSlots(t *testing.T) {
	for _, tc := range []struct {
		dir        string
		rows, cols int
		positions  [3][2]int
	}{
		{"row", 2, 3, [3][2]int{{1, 1}, {3, 1}, {1, 2}}},
		{"column", 2, 3, [3][2]int{{1, 1}, {1, 2}, {2, 2}}},
		{"row-reverse", 0, 3, [3][2]int{{1, 2}, {3, 1}, {1, 1}}},
		{"column-reverse", 2, 0, [3][2]int{{2, 2}, {1, 2}, {1, 1}}},
	} {
		raw := map[string]any{"slots": map[string]any{"rows": tc.rows, "columns": tc.cols, "compact": false},
			"direction": tc.dir, "justify_content": "center", "align_items": "end"}
		p, err := New(map[string]any{"layoutMode": "flex", "layout": raw}, map[string]any{}, true, false)
		if err != nil || p.Mode != Grid || p.FixedDirection != tc.dir || p.Style["display"] != "grid" ||
			p.Style["flex-direction"] != nil || p.Style["flex-wrap"] != nil {
			t.Fatal(tc, p, err)
		}
		cells, err := p.Place([]Item{{}, {}, {}, {Column: "2", Row: "1", XAlign: "start"}, {Column: "3", Row: "2"}, {Absolute: true}})
		if err != nil || len(cells) != 6 || cells[3].Column != 2 || cells[3].Row != 1 || cells[3].XAlign != "start" ||
			cells[5].CSS() != "" || p.Style["grid-template-columns"] != "repeat(3,auto)" || p.Style["grid-template-rows"] != "repeat(2,1fr)" {
			t.Fatal(tc, p, cells, err)
		}
		for i, pos := range tc.positions {
			c := cells[i]
			if c.Column != pos[0] || c.Row != pos[1] {
				t.Fatal(tc, cells)
			}
			if strings.HasPrefix(tc.dir, "column") {
				if c.XAlign != "end" || c.YAlign != "center" {
					t.Fatal(tc, c)
				}
			} else if c.XAlign != "center" || c.YAlign != "end" {
				t.Fatal(tc, c)
			}
		}
		// Reserve full rectangles even when automatic items appear first.
		wide := Item{Column: "1 / span 2", Row: "2", XAlign: "stretch", YAlign: "start"}
		tall := Item{Column: "3", Row: "1 / 3"}
		cells, err = p.Place([]Item{{}, {}, wide, tall})
		if err != nil || cells[2] != (Cell{1, 2, 2, 1, "stretch", "start"}) ||
			cells[3].Column != 3 || cells[3].Row != 1 || cells[3].Columns != 1 || cells[3].Rows != 2 {
			t.Fatal(tc, cells, err)
		}
		first, second := cells[0], cells[1]
		if strings.HasSuffix(tc.dir, "-reverse") {
			first, second = second, first
		}
		if first.Column != 1 || second.Column != 2 || first.Row != 1 || second.Row != 1 {
			t.Fatal(tc, cells)
		}
		for _, bad := range [][]Item{
			{wide, {Column: "2", Row: "2"}},
			{tall, {Column: "3", Row: "2"}},
			{wide, tall, {Column: "1 / 3", Row: "1 / 3"}},
			{{Column: "64 / span 2"}},
			{{Row: "64 / span 2"}},
		} {
			if _, err := p.Place(bad); err == nil {
				t.Fatal("invalid rectangle accepted", tc, bad)
			}
		}
	}
}

func TestFixedFlexSpanExpansion(t *testing.T) {
	for _, tc := range []struct {
		rows, cols int
		partial    Item
		want       Cell
	}{
		{0, 2, Item{Column: "1 / span 2"}, Cell{1, 3, 2, 1, "start", "start"}},
		{2, 0, Item{Row: "1 / span 2"}, Cell{3, 1, 1, 2, "start", "start"}},
		{2, 2, Item{}, Cell{}},
	} {
		raw := map[string]any{"slots": map[string]any{"rows": tc.rows, "columns": tc.cols, "compact": false}}
		p, err := New(map[string]any{"layoutMode": "flex", "layout": raw}, map[string]any{}, false, false)
		if err != nil {
			t.Fatal(err)
		}
		cells, err := p.Place([]Item{tc.partial, {Column: "1 / span 2", Row: "1 / span 2"}})
		if tc.rows != 0 && tc.cols != 0 {
			if err == nil {
				t.Fatal("2x2 span left a phantom slot")
			}
			continue
		}
		if err != nil || cells[0] != tc.want || p.Style["grid-template-columns"] != repeat(max(tc.cols, tc.want.Column), false) ||
			p.Style["grid-template-rows"] != repeat(max(tc.rows, tc.want.Row), false) {
			t.Fatal(tc, cells, p.Style, err)
		}
	}
}

func TestFixedSlotDimensions(t *testing.T) {
	build := func(rows, columns int, w, h any, compact bool) (Plan, error) {
		slots := map[string]any{"compact": compact, "rows": rows, "columns": columns, "column_width": w, "row_height": h}
		return New(map[string]any{"layoutMode": "flex", "layout": map[string]any{"slots": slots}}, map[string]any{}, false, false)
	}
	for _, tc := range []struct {
		rows, cols   int
		w, h         any
		x, y         string
		autoX, autoY bool
	}{
		{0, 3, []any{84, "218px", 99}, 40, "84px 218px 99px", "repeat(2,40px)", false, false},
		{2, 0, "90px", "32 48px", "repeat(3,90px)", "32px 48px", false, false},
		{2, 3, "84, 218, 99", "", "84px 218px 99px", "repeat(2,1fr)", false, true},
		{2, 3, nil, "40px", "repeat(3,1fr)", "repeat(2,40px)", true, false},
		{2, 3, []any{84, "1fr", 99}, "auto, 2fr", "84px 1fr 99px", "auto 2fr", false, false},
		{0, 3, "auto 2fr 99px", "1fr", "auto 2fr 99px", "repeat(2,1fr)", false, false},
		{2, 0, "auto", []any{"99fr", 20}, "repeat(3,auto)", "99fr 20px", false, false},
		{2, 3, "1fr", "auto", "repeat(3,1fr)", "repeat(2,auto)", false, false},
	} {
		p, err := build(tc.rows, tc.cols, tc.w, tc.h, false)
		if err != nil {
			t.Fatal(err)
		}
		_, err = p.Place([]Item{{Row: "2", Column: "3"}})
		autoX, autoY := p.AdaptiveSlots()
		if err != nil || p.Style["grid-template-columns"] != tc.x || p.Style["grid-template-rows"] != tc.y || autoX != tc.autoX || autoY != tc.autoY {
			t.Fatal(tc, p, err)
		}
	}
	for _, bad := range []any{0, -1, 1.5, "0fr", "-1fr", "1.5fr", "100fr", "autox", []any{"auto 2fr", 10, 20}, "80%", "84 218", "1 2 3 4", []any{}, []any{"1px", false, 20}} {
		if _, err := build(2, 3, bad, nil, false); err == nil {
			t.Fatal("invalid column_width accepted", bad)
		}
	}
	if _, err := build(0, 3, 99, "40 20", false); err == nil {
		t.Fatal("multiple sizes on an expanding axis")
	}
	p, err := build(2, 3, "84 218 99", 40, true)
	autoX, autoY := p.AdaptiveSlots()
	if err != nil || p.Mode != Flex || autoX || autoY || p.Style["grid-template-columns"] != nil {
		t.Fatal("compact must ignore stored fixed track sizes", p, err)
	}
}

func TestSlotCompactValidation(t *testing.T) {
	for _, v := range []any{"false", 1, nil, true, false} {
		slots := map[string]any{"compact": v, "columns": 3}
		cfg := map[string]any{"layoutMode": "flex", "layout": map[string]any{"slots": slots}}
		p, err := New(cfg, map[string]any{}, false, false)
		if _, ok := v.(bool); !ok {
			if err == nil {
				t.Fatal("accepted invalid compact", v)
			}
			continue
		}
		if err != nil || (p.Mode == Flex) != v {
			t.Fatal(v, p, err)
		}
		delete(slots, "columns")
		if p, err = New(cfg, map[string]any{}, false, false); err != nil || p.Mode != Flex || p.FixedDirection != "" {
			t.Fatal(v, p, err)
		}
	}
}
func TestLayoutBox(t *testing.T) {
	for _, mode := range []Mode{Flex, Grid} {
		for _, tc := range []struct {
			cfg, style map[string]any
			fixed      bool
		}{
			{map[string]any{}, map[string]any{}, false},
			{map[string]any{"x": 0}, map[string]any{}, true},
			{map[string]any{"y": "calc(50% - 5px)"}, map[string]any{}, true},
			{map[string]any{}, map[string]any{"position": "absolute"}, true},
			{map[string]any{}, map[string]any{"left": "0px"}, true},
		} {
			opts := make([]int32, 27)
			it, err := ResolveBox("example", tc.cfg, tc.style, mode, opts)
			if err != nil || it.Absolute != tc.fixed || (tc.style["position"] == "absolute") != tc.fixed {
				t.Fatal(it, tc, err)
			}
			if tc.cfg["y"] != nil && (opts[16] != 50 || opts[17] != -5) {
				t.Fatal(opts)
			}
			if !tc.fixed && (tc.style["left"] != nil || tc.style["top"] != nil) {
				t.Fatal(tc)
			}
		}
	}
}
func TestChildLayoutOverrides(t *testing.T) {
	item := map[string]any{"flex_grow": 3, "margin_left": -4, "margin_top": 8}
	cfg := map[string]any{"layout_item": item}
	for _, mode := range []Mode{Absolute, Flex, Grid} {
		style := map[string]any{"margin-top": "12px"}
		_, err := ResolveBox("tile", cfg, style, mode, make([]int32, 27))
		if err != nil || style["margin-top"] != "12px" ||
			(style["flex-grow"] == 3) != (mode == Flex) ||
			(style["margin-left"] == "-4px") != (mode != Absolute) {
			t.Fatal(mode, style, err)
		}
	}
	style := map[string]any{"flex-grow": 5, "margin": "1px 4px"}
	if _, err := ResolveBox("tile", cfg, style, Flex, make([]int32, 27)); err != nil ||
		style["flex-grow"] != 5 || style["margin-left"] != nil {
		t.Fatal(style, err)
	}
	for _, v := range []any{256, -1, 1.2, "invalid"} {
		item["flex_grow"] = v
		if _, err := ResolveBox("tile", cfg, map[string]any{}, Flex, make([]int32, 27)); err == nil {
			t.Fatal(v)
		}
	}
}

func TestGridLimits(t *testing.T) {
	for _, bad := range []string{"65", "-1", "repeat(65, 1fr)", "0fr", "1fr 100fr", "auto; color: red"} {
		if _, err := New(map[string]any{"layoutMode": "grid", "layout": map[string]any{"columns": bad}}, map[string]any{}, false, false); err == nil {
			t.Fatal(bad)
		}
	}
	p, err := New(map[string]any{"layoutMode": "grid", "layout": map[string]any{"rows": 2}}, map[string]any{}, false, false)
	if err != nil {
		t.Fatal(err)
	}
	cells, err := p.Place([]Item{{Column: "1 / 65", Row: "1"}, {}})
	if err != nil || cells[1].Row != 2 || !strings.Contains(cells[0].CSS(), "span 64") {
		t.Fatal(cells, err)
	}
}
