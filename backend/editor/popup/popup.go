// Package popup declares global modal roots. Content uses the blank box pipeline.
package popup

import (
	"fmt"
	"strconv"
	"strings"

	"rock3c_lvgl_hmi/backend/editor/blank"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

const (
	defaultX       = 390
	defaultY       = 250
	defaultWidth   = 500
	defaultHeight  = 300
	defaultOpacity = 0.45
)

func Definition() widget.Definition {
	d := blank.Definition()
	d.Type, d.Label, d.Prefix, d.GlobalPopup = "popup", "弹窗容器", "popup", true
	d.Root.X, d.Root.Y, d.Root.Width, d.Root.Height = defaultX, defaultY, defaultWidth, defaultHeight
	d.Nested = d.Root
	d.Initial = map[string]any{"layer": "top", "close_on_mask": false}
	d.Prepare = prepare
	d.Structures = []widget.Structure{{
		Property: "mask", Label: "遮罩", Editor: "mask",
		Default: map[string]any{"color": "#000000", "opacity": defaultOpacity, "blur": 0},
		Compile: compile,
	}}
	return d
}

func prepare(c map[string]any, _ string) error {
	if layer, ok := c["layer"]; ok && layer != "top" || c["top"] == false {
		return fmt.Errorf("弹窗固定在 top 图层")
	}
	if role, ok := c["action_role"]; ok && role != "popup" {
		return fmt.Errorf("弹窗不能设置其他导航用途")
	}
	c["layer"], c["action_role"] = "top", "popup"
	for k, v := range map[string]int{"x": defaultX, "y": defaultY, "width": defaultWidth, "height": defaultHeight} {
		if _, ok := c[k]; !ok {
			c[k] = v
		}
	}
	return nil
}

type extension scene.PopupMask

func (m extension) Extend(n *scene.Node) { n.Popup = (*scene.PopupMask)(&m) }

func compile(ctx widget.Context) error {
	c := ctx.Config()
	m := extension{Opacity: alpha(defaultOpacity)}
	if v, ok := c["close_on_mask"]; ok {
		if m.Close, ok = v.(bool); !ok {
			return fmt.Errorf("close_on_mask 需要布尔值")
		}
	}
	if raw, ok := c["mask"]; ok {
		fields, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("mask 需要属性映射")
		}
		for k, v := range fields {
			switch k {
			case "color":
				s, _ := v.(string)
				rgb, err := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 24)
				if err != nil || len(s) != 7 || s[0] != '#' {
					return fmt.Errorf("mask.color 需要 '#RRGGBB'")
				}
				m.Color = uint32(rgb)
			case "opacity":
				a, err := strconv.ParseFloat(fmt.Sprint(v), 64)
				if err != nil || !(a >= 0 && a <= 1) {
					return fmt.Errorf("mask.opacity 需要 0～1")
				}
				m.Opacity = alpha(a)
			case "blur":
				r, err := strconv.Atoi(strings.TrimSuffix(fmt.Sprint(v), "px"))
				if err != nil || r < 0 || r > 256 {
					return fmt.Errorf("mask.blur 需要 0～256 整数像素")
				}
				m.Blur = uint16(r)
			default:
				return fmt.Errorf("未支持的遮罩字段 mask.%s", k)
			}
		}
	}
	ctx.SetExtension(m)
	return nil
}

func alpha(v float64) uint8 { return uint8(v*255 + 0.5) }
