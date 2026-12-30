// Package roller compiles fixed, numeric and live lists to one LVGL roller.
package roller

import (
	"fmt"
	"strings"

	"rock3c_lvgl_hmi/backend/editor/choice"
	"rock3c_lvgl_hmi/backend/editor/widget"
	"rock3c_lvgl_hmi/backend/scene"
)

type obj = map[string]any

func Definition() widget.Definition {
	return widget.Definition{
		Type: "roller", Widget: "roller", Prefix: "roller", Label: "滚动选项", Preview: "roller", Prepare: prepare,
		Root: widget.Defaults{X: 32, Y: 32, Width: 180, Height: 220}, Nested: widget.Defaults{X: 8, Y: 8, Width: 160, Height: 200},
		Initial: obj{"visible_rows": 5, "anim_duration": 200, "styles": obj{
			"container": obj{"background": "transparent", "border-radius": "14px"},
			"items":     obj{"default": obj{"font-size": "20px", "text-align": "center", "color": "#8293AA"}, "selected": obj{"color": "#247ADE", "font-size": "24px"}},
			"indicator": obj{"default": obj{"background": "#247ADE20", "border-radius": "12px"}},
		}},
		Fields:     []widget.Field{{Property: "disabled", Label: "禁用"}},
		Structures: []widget.Structure{{Property: "options", Label: "选项", Editor: "roller", Default: []any{"自动", "低风", "中风", "高风", "强劲"}, Compile: compile}},
		Parts: []widget.Part{{Name: "items", Native: "main", Label: "选项文字", States: []string{"default", "pressed", "disabled", "focused"}},
			{Name: "indicator", Native: "selected", Label: "选中区域", States: []string{"default", "pressed", "disabled", "focused"}}},
	}
}

// Translate author-facing groups once, before the ordinary part CSS pass.
func prepare(c obj, _ string) error {
	styles, err := choice.Mapping(c, "styles")
	if err != nil {
		return err
	}
	if err = choice.Keys(styles, "styles", "container", "items", "indicator"); err != nil {
		return err
	}
	items, err := choice.Mapping(styles, "items")
	if err != nil {
		return err
	}
	indicator, err := choice.Mapping(styles, "indicator")
	if err != nil {
		return err
	}
	main, err := choice.Mapping(styles, "container")
	if err != nil {
		return err
	}
	if _, ok := main["padding"]; !ok && c["style"] == nil {
		main["padding"] = "0px"
	}
	for _, state := range []string{"default", "pressed", "disabled", "focused", "selected", "selected_disabled", "selected_pressed", "selected_focused"} {
		raw, ok := items[state]
		if !ok {
			continue
		}
		m, ok := raw.(obj)
		if !ok {
			return fmt.Errorf("styles.items.%s 需要样式映射", state)
		}
		if state != "default" && state != "selected" {
			for _, key := range []string{"font-size", "font-weight", "font-family"} {
				if m[key] != nil {
					return fmt.Errorf("styles.items.%s.%s 请在 default 或 selected 中设置，避免按压时改变行高", state, key)
				}
			}
		}
		if err = choice.Keys(m, "styles.items."+state, "font-family", "font-size", "font-weight", "color", "text-align", "letter-spacing", "text-decoration", "transition"); err != nil {
			return err
		}
		if state == "default" {
			for k, v := range m {
				main[k] = v
			}
		}
		if strings.HasPrefix(state, "selected") {
			target := strings.TrimPrefix(state, "selected_")
			if state == "selected" {
				target = "default"
			}
			dst, e := choice.Mapping(indicator, target)
			if e != nil {
				return e
			}
			for k, v := range m {
				dst[k] = v
			}
			indicator[target] = dst
			delete(items, state)
		}
	}
	for state, raw := range indicator {
		m, ok := raw.(obj)
		if !ok {
			return fmt.Errorf("styles.indicator.%s 需要状态样式映射", state)
		}
		if err = choice.Keys(m, "styles.indicator."+state, "background", "background-color", "border", "border-radius", "border-width", "border-color", "border-style", "opacity", "color", "font-family", "font-size", "font-weight", "letter-spacing", "text-align", "text-decoration", "transition", "animation"); err != nil {
			return err
		}
		if state != "default" && (m["font-size"] != nil || m["font-family"] != nil || m["font-weight"] != nil) {
			return fmt.Errorf("选中区字体请设置在 styles.items.selected")
		}
	}
	items["default"] = main
	styles["items"], styles["indicator"] = items, indicator
	c["styles"] = styles
	return nil
}

func compile(ctx widget.Context) error {
	c := ctx.Config()
	s := &scene.RollerSpec{}
	switch c["tick_sound"] {
	case nil, false:
	case true, "touch":
		s.TickSound = 1
	case "ratchet":
		s.TickSound = 2
	default:
		return fmt.Errorf("tick_sound 需要 false、true、touch 或 ratchet")
	}

	if v, ok := c["infinite"]; ok {
		if s.Infinite, ok = v.(bool); !ok {
			return fmt.Errorf("infinite 需要布尔值")
		}
	}
	var err error
	if s.Duration, err = choice.Integer(c, "anim_duration", 200, 0, 10000); err != nil {
		return err
	}
	return choice.Compile(ctx, s)
}
