package blank

import "rock3c_lvgl_hmi/backend/editor/widget"

func Definition() widget.Definition {
	return widget.Definition{
		Type: "blank", Label: "空白容器", Children: true, Scrollbar: true, Widget: "box", Prefix: "box",
		Root:   widget.Defaults{X: 32, Y: 32, Width: 320, Height: 180, Style: map[string]string{"background-color": "#28415c", "border-radius": "12px"}},
		Nested: widget.Defaults{X: 8, Y: 8, Width: 140, Height: 80, Style: map[string]string{"background-color": "#387f83", "border-radius": "12px"}},
	}
}
