// Package line declares a native LVGL polyline.
package line

import (
	"fmt"
	"strconv"

	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

func Definition() widget.Definition {
	defaults := func(offset int) widget.Defaults {
		return widget.Defaults{X: offset, Y: offset, Width: 120, Height: 60,
			Style: map[string]string{"stroke": "#ffffff", "stroke-width": "3px"}}
	}
	return widget.Definition{
		Type: "line", Label: "折线", Prefix: "line", Widget: "line", Preview: "line",
		Root: defaults(32), Nested: defaults(8),
		StyleGroup: "line", GroupStyles: []string{"stroke", "stroke-width", "stroke-linecap"},
		Structures: []widget.Structure{{
			Property: "points", Label: "折线坐标", Editor: "points", Compile: compilePoints,
			Default: []any{
				map[string]any{"x": 4, "y": 48}, map[string]any{"x": 40, "y": 12},
				map[string]any{"x": 80, "y": 42}, map[string]any{"x": 116, "y": 6},
			},
		}},
	}
}

type pointCount int

func (count pointCount) Extend(n *scene.Node) {
	n.Options[0] |= int32(count) << 16
}

func compilePoints(ctx widget.Context) error {
	count, err := BindPoints(ctx, "", ctx.Config()["points"])
	if err == nil {
		ctx.SetExtension(pointCount(count))
	}
	return err
}

// BindPoints shares coordinate validation and binding between lv_line and virtual key contents.
func BindPoints(ctx widget.Context, item string, rawPoints any) (int, error) {
	points, ok := rawPoints.([]any)
	if !ok || len(points) < 2 || len(points) > scene.MaxLinePoints {
		return 0, fmt.Errorf("points 需要 2 至 %d 个坐标点", scene.MaxLinePoints)
	}
	for i, raw := range points {
		p, ok := raw.(map[string]any)
		if !ok || len(p) != 2 || p["x"] == nil || p["y"] == nil {
			return 0, fmt.Errorf("points[%d] 需要 x 和 y 两个坐标", i)
		}
		for _, axis := range []string{"x", "y"} {
			s, err := ctx.Source("int", p[axis])
			if err != nil {
				return 0, fmt.Errorf("points[%d].%s: %w", i, axis, err)
			}
			if s.Mode == "static" {
				n, err := strconv.ParseInt(fmt.Sprint(s.Value), 10, 16)
				if err != nil {
					return 0, fmt.Errorf("points[%d].%s 需要 -32768 到 32767 的整数", i, axis)
				}
				s.Value = int(n)
			}
			if err := ctx.BindItem(item, fmt.Sprintf("point%d_%s", i, axis), s); err != nil {
				return 0, err
			}
		}
	}
	return len(points), nil
}
