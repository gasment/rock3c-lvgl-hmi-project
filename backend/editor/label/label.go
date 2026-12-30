// Package label declares a leaf with one native LVGL label.
package label

import "rock3c_lvgl_hmi/backend/editor/widget"

func Definition() widget.Definition {
	defaults := func(offset, width, height int) widget.Defaults {
		return widget.Defaults{X: offset, Y: offset, Width: width, Height: height, Style: map[string]string{"color": "#ffffff", "text-align": "left"}}
	}
	return widget.Definition{
		Type: "label", Label: "文本", Prefix: "label", Widget: "label",
		Root: defaults(32, 240, 40), Nested: defaults(8, 120, 32),
		TextStyles: []string{"color", "font-family", "font-size", "font-weight", "letter-spacing", "text-align", "text-decoration", "text-decoration-line", "-webkit-text-stroke-width", "-webkit-text-stroke-color", "white-space", "text-overflow", "overflow-wrap"},
		Fields: []widget.Field{
			{Property: "text", Label: "文本内容", Initial: "文本"},
			{Property: "long_mode", Label: "长文本处理", Initial: "wrap"},
		},
	}
}
