// Package button exposes one native matrix key as a standalone editor widget.
package button

import (
	"fmt"
	"rock3c_lvgl_hmi/backend/editor/buttonmatrix"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/internal/matrixtext"
)

func Definition() widget.Definition {
	matrix := buttonmatrix.Definition()
	return widget.Definition{
		Type: "button", Widget: matrix.Widget, Preview: "button", Prefix: "button", Label: "按钮",
		Root:    widget.Defaults{X: 32, Y: 32, Width: 180, Height: 64},
		Nested:  widget.Defaults{X: 8, Y: 8, Width: 180, Height: 64},
		Prepare: prepare,
		Initial: map[string]any{"styles": map[string]any{
			"layout":    map[string]any{"display": "flex", "gap": "8px"},
			"container": map[string]any{"default": map[string]any{"background-color": "#334155", "border-radius": "12px"}},
		}},
		Structures: []widget.Structure{{Property: "text", Label: "按钮文字", Editor: "button", Default: "按钮", Compile: buttonmatrix.Compile}},
	}
}

func prepare(c map[string]any, id string) error {
	for _, k := range []string{"rows", "row_height", "column_width", "one_checked", "checked_button", "selected_button", "transition"} {
		if _, ok := c[k]; ok {
			return fmt.Errorf("独立按钮不支持 %s", k)
		}
	}
	key := map[string]any{"id": id}
	for _, k := range append([]string{"image", "line", "checkable", "checked", "disabled", "hidden", "no_repeat", "click_trig", "popover", "recolor"}, matrixtext.Names[:]...) {
		if v, ok := c[k]; ok {
			key[k] = v
			delete(c, k)
		}
	}
	if key["text"] == nil && key["image"] == nil && (matrixtext.HasExtra(key) || key["line"] != nil) {
		key["text"] = " "
	}
	styles, ok := c["styles"].(map[string]any)
	if !ok && c["styles"] != nil {
		return fmt.Errorf("styles 需要映射")
	}
	if styles == nil {
		styles = map[string]any{}
	}
	layout := styles["layout"]
	delete(styles, "layout")
	if layout == nil {
		layout = map[string]any{"display": "flex", "gap": "8px"}
	}
	key["styles"] = styles
	c["styles"] = map[string]any{"items": map[string]any{"layout": layout}}
	// The same layout_item also carries the button's position in its parent.
	if items, ok := c["layout_item"].(map[string]any); ok {
		inner := map[string]any{}
		for _, k := range append([]string{"image", "line", "padding", "padding-top", "padding-bottom", "padding-left", "padding-right"}, matrixtext.Names[:]...) {
			if v, ok := items[k]; ok {
				inner[k] = v
				delete(items, k)
			}
		}
		key["layout_item"] = inner
	}
	c["rows"] = []any{[]any{key}}
	return nil
}
