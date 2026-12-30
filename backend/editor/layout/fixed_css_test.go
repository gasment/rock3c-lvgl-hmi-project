package layout_test

import (
	"encoding/json"
	"strings"
	"testing"

	"rock3c_lvgl_hmi/backend/csslv"
	"rock3c_lvgl_hmi/backend/editor"
)

func TestFixedSlotGlobalCSS(t *testing.T) {
	host := editor.Element{UID: "panel", ID: "panel", Type: "blank",
		YAML: "layoutMode: flex\nlayout: {slots: {rows: 2, columns: 3, compact: false}}"}
	for _, id := range []string{"left", "right"} {
		host.Children = append(host.Children, editor.Element{UID: id, ID: id, Type: "blank", YAML: "width: 60\nheight: 40\nlayout_item: {margin_left: 3, flex_grow: 1}"})
	}
	for _, css := range []string{
		"#panel {display:flex !important; flex-direction:column-reverse; justify-content:center; align-items:end}",
		"#panel {justify-content:end;align-items:center}",
	} {
		raw, err := json.Marshal(editor.Document{Version: 4, CSS: css, Children: []editor.Element{host}})
		if err != nil {
			t.Fatal(err)
		}
		result, err := editor.Lower(raw)
		if err != nil {
			t.Fatal(err)
		}
		n := result.Nodes[0]
		child := n.Children[0].Style
		if !strings.Contains(child, "justify-self:end;align-self:center") ||
			!strings.Contains(child, "margin-left:3px") || !strings.Contains(child, "width:60px") ||
			strings.Contains(child, "flex-grow") || (strings.Contains(css, "reverse") != strings.Contains(child, "grid-row:2")) {
			t.Fatal(css, n.Style, child)
		}
		compiled, err := csslv.Compile(result.Raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, slot := range compiled.Slots {
			if slot.Widget == "panel" && slot.Property == "layout" && slot.Value == 2 {
				found = true
			}
		}
		if !found {
			t.Fatal(compiled.Slots)
		}
	}
}
