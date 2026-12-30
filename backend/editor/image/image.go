// Package image declares a native image with the shared container properties.
package image

import "rock3c_lvgl_hmi/backend/editor/widget"

func Definition() widget.Definition {
	return widget.Definition{
		Type: "image", Label: "图像", Prefix: "image", Widget: "image",
		Root:   widget.Defaults{X: 32, Y: 32, Width: 160, Height: 160},
		Nested: widget.Defaults{X: 8, Y: 8, Width: 80, Height: 80},
	}
}
